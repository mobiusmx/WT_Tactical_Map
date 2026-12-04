"""Read-only Dagor Engine lmap (lndm ver 4) parser and vectorized triangle rasterizer."""

from __future__ import annotations

import struct
from dataclasses import dataclass

import numpy as np
import ooz


@dataclass(slots=True)
class LmapHeightmap:
    """Rasterized lmap (lndm v4) terrain heightmap in world coordinates."""

    map_id: str
    width: int
    height: int
    cell_size_m: float
    world_ofs_x: float
    world_ofs_z: float
    world_max_x: float
    world_max_z: float
    elevations_m: np.ndarray  # shape (height, width), float32, row 0 = world_ofs_z


def _rasterize_cell_triangles(
    wx: np.ndarray,
    wy: np.ndarray,
    wz: np.ndarray,
    tris: np.ndarray,
    world_min_x: float,
    world_min_z: float,
    span_x: float,
    span_z: float,
    grid: np.ndarray,
    hit_mask: np.ndarray,
) -> None:
    """Vectorized barycentric triangle rasterization onto (H, W) grid."""
    if tris.size == 0:
        return

    gh, gw = grid.shape
    px = (wx - world_min_x) / span_x * float(gw - 1)
    pz = (wz - world_min_z) / span_z * float(gh - 1)

    i0, i1, i2 = tris[:, 0], tris[:, 1], tris[:, 2]
    x0, x1, x2 = px[i0], px[i1], px[i2]
    z0, z1, z2 = pz[i0], pz[i1], pz[i2]
    y0, y1, y2 = wy[i0], wy[i1], wy[i2]

    denom = (z1 - z2) * (x0 - x2) + (x2 - x1) * (z0 - z2)
    valid = np.abs(denom) > 1e-8
    if not np.any(valid):
        return

    x0, x1, x2 = x0[valid], x1[valid], x2[valid]
    z0, z1, z2 = z0[valid], z1[valid], z2[valid]
    y0, y1, y2 = y0[valid], y1[valid], y2[valid]
    denom = denom[valid]

    bx0 = np.maximum(0, np.floor(np.minimum(np.minimum(x0, x1), x2)).astype(np.int32))
    bx1 = np.minimum(gw - 1, np.ceil(np.maximum(np.maximum(x0, x1), x2)).astype(np.int32))
    bz0 = np.maximum(0, np.floor(np.minimum(np.minimum(z0, z1), z2)).astype(np.int32))
    bz1 = np.minimum(gh - 1, np.ceil(np.maximum(np.maximum(z0, z1), z2)).astype(np.int32))

    # Process triangles in small batches if needed, or per-triangle bounding boxes via vectorized repeat
    dx = bx1 - bx0 + 1
    dz = bz1 - bz0 + 1
    nonempty = (dx > 0) & (dz > 0)
    if not np.any(nonempty):
        return

    bx0, bx1, bz0, bz1 = bx0[nonempty], bx1[nonempty], bz0[nonempty], bz1[nonempty]
    dx, dz = dx[nonempty], dz[nonempty]
    x0, x1, x2 = x0[nonempty], x1[nonempty], x2[nonempty]
    z0, z1, z2 = z0[nonempty], z1[nonempty], z2[nonempty]
    y0, y1, y2 = y0[nonempty], y1[nonempty], y2[nonempty]
    denom = denom[nonempty]

    # Most lmap triangles cover a tiny bbox (e.g. 2x2..8x8); expand in chunks of 4096 tris
    n_tri = len(bx0)
    chunk_size = 4096
    for start in range(0, n_tri, chunk_size):
        end = min(start + chunk_size, n_tri)
        c_dx = dx[start:end]
        c_dz = dz[start:end]
        counts = c_dx * c_dz
        tot = int(counts.sum())
        if tot == 0:
            continue

        tri_idx = np.repeat(np.arange(start, end, dtype=np.int32), counts)
        # Local linear offset inside each triangle's bbox
        cum = np.cumsum(counts) - counts
        local_idx = np.arange(tot, dtype=np.int32) - np.repeat(cum, counts)
        w_tri = c_dx[tri_idx - start]
        lx = local_idx % w_tri
        lz = local_idx // w_tri

        gx = bx0[tri_idx] + lx
        gz = bz0[tri_idx] + lz
        fx = gx.astype(np.float32)
        fz = gz.astype(np.float32)

        inv_d = 1.0 / denom[tri_idx]
        w0 = ((z1[tri_idx] - z2[tri_idx]) * (fx - x2[tri_idx]) + (x2[tri_idx] - x1[tri_idx]) * (fz - z2[tri_idx])) * inv_d
        w1 = ((z2[tri_idx] - z0[tri_idx]) * (fx - x2[tri_idx]) + (x0[tri_idx] - x2[tri_idx]) * (fz - z2[tri_idx])) * inv_d
        w2 = 1.0 - w0 - w1

        inside = (w0 >= -1e-3) & (w1 >= -1e-3) & (w2 >= -1e-3)
        if not np.any(inside):
            continue

        gx_in = gx[inside]
        gz_in = gz[inside]
        val_in = (w0[inside] * y0[tri_idx[inside]] + w1[inside] * y1[tri_idx[inside]] + w2[inside] * y2[tri_idx[inside]]).astype(np.float32)

        grid[gz_in, gx_in] = val_in
        hit_mask[gz_in, gx_in] = True


def _fill_unhit_pixels(grid: np.ndarray, hit_mask: np.ndarray, fallback_val: float) -> None:
    """Fill any small unhit gaps via neighbor averaging, then fallback constant."""
    if np.all(hit_mask):
        return
    h, w = grid.shape
    for _ in range(8):
        missing = ~hit_mask
        if not np.any(missing):
            return
        acc = np.zeros_like(grid)
        cnt = np.zeros(grid.shape, dtype=np.int32)
        for dy, dx in ((-1, 0), (1, 0), (0, -1), (0, 1)):
            y_src = slice(max(0, -dy), h - max(0, dy))
            x_src = slice(max(0, -dx), w - max(0, dx))
            y_dst = slice(max(0, dy), h - max(0, -dy))
            x_dst = slice(max(0, dx), w - max(0, -dx))
            m = hit_mask[y_src, x_src]
            acc[y_dst, x_dst] += np.where(m, grid[y_src, x_src], 0.0)
            cnt[y_dst, x_dst] += m.astype(np.int32)
        fillable = missing & (cnt > 0)
        if not np.any(fillable):
            break
        grid[fillable] = acc[fillable] / cnt[fillable]
        hit_mask[fillable] = True

    if not np.all(hit_mask):
        grid[~hit_mask] = float(fallback_val)


def parse_lmap_to_grid(
    map_id: str,
    lm: bytes,
    target_size: int | None = None,
    water_level_m: float = 0.0,
) -> LmapHeightmap:
    """Decode Dagor lmap (lndm v4) mesh and rasterize LOD0 terrain to a regular 2D grid."""
    magic, ver, _grid_cell, land_cell, sx, sy, ox, oy = struct.unpack_from("<4sIffiiii", lm, 0)
    if magic != b"lndm" or ver != 4:
        raise ValueError(f"Unsupported lmap header {magic!r} v{ver} in {map_id}")

    world_min_x = float(ox * land_cell)
    world_min_z = float(oy * land_cell)
    world_max_x = float((ox + sx) * land_cell)
    world_max_z = float((oy + sy) * land_cell)
    span_x = world_max_x - world_min_x
    span_z = world_max_z - world_min_z

    if target_size is None:
        target_size = 512 if max(span_x, span_z) <= 32768.0 else 1024

    ro_sz = struct.unpack_from("<I", lm, 0x40)[0] & 0x3FFFFFFF
    sz44 = struct.unpack_from("<I", lm, 0x44)[0]
    p0 = 0x48 + sz44
    raw_sz0, uncomp_sz0 = struct.unpack_from("<II", lm, p0)
    blk_sz0 = raw_sz0 & 0x3FFFFFFF
    fl0 = raw_sz0 >> 30
    if fl0 == 2:
        b0 = ooz.decompress(lm[p0 + 8 : p0 + 4 + blk_sz0], uncomp_sz0)
    elif fl0 == 0:
        b0 = lm[p0 + 4 : p0 + 4 + blk_sz0]
    else:
        raise ValueError(f"Unsupported lmap b0 compression flag {fl0} in {map_id}")

    p1 = p0 + 4 + blk_sz0
    sz1 = struct.unpack_from("<I", lm, p1)[0] & 0x3FFFFFFF
    b1 = lm[p1 + 4 : p1 + 4 + sz1]

    _ptr0, _cnt0, _, _, ptr1, cnt1, _, _ = struct.unpack_from("<8I", b0, 0)
    vdatas: list[tuple[int, int, int, int, int, int]] = []
    cur = ro_sz
    for i in range(cnt1):
        nv, stride, ib_sz, flags, _vdecl_p, _vdecl_c, _, _ = struct.unpack_from(
            "<8I", b0, ptr1 + i * 32
        )
        vdatas.append((cur, nv, stride, cur + nv * stride, ib_sz, flags))
        cur += nv * stride + ib_sz

    n_cells = sx * sy
    pos = 0
    cells: list[bytes] = []
    for _ in range(n_cells):
        csz = struct.unpack_from("<I", b1, pos)[0]
        cells.append(b1[pos + 4 : pos + 4 + csz])
        pos += 4 + csz

    bboxes = np.frombuffer(b1[pos + 4 : pos + 4 + n_cells * 24], dtype=np.float32).reshape(
        n_cells, 6
    )
    g_ymin = float(bboxes[:, 1].min())
    g_ymax = float(bboxes[:, 4].max())
    y_span = g_ymax - g_ymin

    grid = np.zeros((target_size, target_size), dtype=np.float32)
    hit_mask = np.zeros((target_size, target_size), dtype=bool)

    for ci in range(n_cells):
        cd = cells[ci]
        if len(cd) < 16:
            continue
        sub0_sz = struct.unpack_from("<I", cd, 4)[0]
        if sub0_sz < 40:
            continue
        elem_off, elem_cnt = struct.unpack_from("<II", cd, 8)
        bb = bboxes[ci]
        bx_span = float(bb[3] - bb[0])
        bz_span = float(bb[5] - bb[2])
        if bx_span <= 0.0 or bz_span <= 0.0:
            continue

        for e in range(elem_cnt):
            eoff = 4 + elem_off + e * 48
            if eoff + 48 > 4 + sub0_sz:
                break
            vd_idx, _base_v, _mat, sv, numv, si, numf = struct.unpack_from("<7I", cd, eoff + 20)
            if numv == 0 or numf == 0 or vd_idx >= len(vdatas):
                continue
            vb_off, _nv_tot, stride, ib_off, _ib_sz, _flags = vdatas[vd_idx]
            if stride != 8:
                continue

            verts = np.frombuffer(
                b0[vb_off + sv * stride : vb_off + (sv + numv) * stride], dtype=np.int16
            ).reshape(numv, 4)
            inds = np.frombuffer(
                b0[ib_off + si * 2 : ib_off + (si + numf * 3) * 2], dtype=np.uint16
            )
            if inds.size != numf * 3:
                continue
            local_inds = inds.astype(np.int32) - sv if inds.min() >= sv else inds.astype(np.int32)
            tris = local_inds.reshape(numf, 3)
            valid_t = (tris[:, 0] >= 0) & (tris[:, 0] < numv) & (tris[:, 1] >= 0) & (tris[:, 1] < numv) & (tris[:, 2] >= 0) & (tris[:, 2] < numv)
            tris = tris[valid_t]
            if tris.size == 0:
                continue

            tx = (verts[:, 0].astype(np.float32) + 32767.0) / 65534.0
            ty = (verts[:, 1].astype(np.float32) + 32767.0) / 65534.0
            tz = (verts[:, 2].astype(np.float32) + 32767.0) / 65534.0

            wx = float(bb[0]) + tx * bx_span
            wy = g_ymin + ty * y_span
            wz = float(bb[2]) + tz * bz_span

            _rasterize_cell_triangles(
                wx, wy, wz, tris,
                world_min_x, world_min_z, span_x, span_z,
                grid, hit_mask,
            )

    _fill_unhit_pixels(grid, hit_mask, water_level_m)

    cell_m = span_x / float(target_size)
    return LmapHeightmap(
        map_id=map_id,
        width=target_size,
        height=target_size,
        cell_size_m=float(cell_m),
        world_ofs_x=world_min_x,
        world_ofs_z=world_min_z,
        world_max_x=world_max_x,
        world_max_z=world_max_z,
        elevations_m=grid,
    )
