"""Read-only parser for Dagor Engine DBLD3x64 level binaries and HM2 heightmaps."""

from __future__ import annotations

import struct
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import numpy as np
import ooz


@dataclass(slots=True)
class HM2Heightmap:
    """Decoded HM2 heightmap grid and world-space georeferencing."""

    map_id: str
    width: int
    height: int
    cell_size_m: float
    h_min_m: float
    h_scale_m: float
    world_ofs_x: float
    world_ofs_z: float
    world_max_x: float
    world_max_z: float
    cell_bounds: tuple[int, int, int, int]
    block_shift: int
    sub_flag: int
    n_blocks: int
    elevations_m: np.ndarray  # shape (height, width), float32, row 0 = world_ofs_z


@dataclass(slots=True)
class LevelSummary:
    """Summary of a single DBLD .bin file."""

    filename: str
    map_id: str
    size_bytes: int
    magic: str
    version: str
    ever: str
    tags: list[str]
    has_hm2: bool
    has_lmap: bool
    wbbx: tuple[float, float, float, float, float, float] | None
    hm2_header: dict[str, Any] | None
    lmap_header: dict[str, Any] | None


def _read_dbld_blocks(path: Path) -> tuple[str, str, str, dict[bytes, bytes], list[bytes]]:
    """Read DBLD3x64 header and top-level chunks without modifying the file."""
    data = path.read_bytes()
    if len(data) < 16:
        raise ValueError(f"File too small for DBLD: {path}")
    magic_b, ver_b, _tex_cnt, hdr_sz = struct.unpack_from("<4s4sII", data, 0)
    magic = magic_b.decode("ascii", errors="replace")
    version = ver_b.decode("ascii", errors="replace")
    if magic != "DBLD":
        raise ValueError(f"Unsupported container magic {magic!r} in {path}")

    ever = ""
    if data[16:20] == b"eVER":
        slen = struct.unpack_from("<I", data, 20)[0]
        ever = data[24 : 24 + slen].decode("ascii", errors="replace")

    pos = 16 + hdr_sz
    blocks: dict[bytes, bytes] = {}
    tag_order: list[bytes] = []
    while pos + 8 <= len(data):
        raw_sz = struct.unpack_from("<I", data, pos)[0]
        if raw_sz == 0:
            break
        sz = raw_sz & 0x3FFFFFFF
        tag = data[pos + 4 : pos + 8]
        if sz == 0 or pos + 4 + sz > len(data):
            break
        payload = data[pos + 8 : pos + 4 + sz]
        if tag not in blocks:
            blocks[tag] = payload
        tag_order.append(tag)
        pos += 4 + sz

    return magic, version, ever, blocks, tag_order


def _decompress_oodle_with_probe(comp: bytes, candidates: list[int], base_hint: int = 0) -> bytes:
    """Decompress an Oodle stream by trying known exact sizes, then 16KB-aligned probe."""
    seen: set[int] = set()
    for cand in candidates:
        if cand <= 0 or cand in seen:
            continue
        seen.add(cand)
        try:
            return ooz.decompress(comp, cand)
        except Exception:
            continue

    if base_hint > 0:
        for k in range(0, 256):
            cand = base_hint + k * 16384
            if cand in seen:
                continue
            seen.add(cand)
            try:
                return ooz.decompress(comp, cand)
            except Exception:
                continue

    raise RuntimeError(f"Failed to Oodle-decompress {len(comp)} bytes with candidates")


def _parse_hm2(map_id: str, hm: bytes) -> HM2Heightmap:
    """Parse and decode a \\x00HM2 chunk into a float32 elevation array."""
    cell_sz, h_min, h_scale, ofs_x, ofs_z = struct.unpack_from("<5f", hm, 0)
    w_u16, _f16, h_u32 = struct.unpack_from("<HHI", hm, 20)
    height = h_u32 & 0x7FFFFFFF
    width = int(w_u16)
    c0, c1, c2, c3 = struct.unpack_from("<4i", hm, 28)
    _method, block_shift, sub_flag = struct.unpack_from("<BBH", hm, 44)

    if block_shift != 3 and block_shift != 4:
        raise ValueError(f"Unexpected HM2 block_shift={block_shift} in {map_id}")

    # Collect Oodle sub-blocks starting at offset 48
    comp_blocks: list[bytes] = []
    pos = 48
    while pos + 4 <= len(hm):
        raw_sz = struct.unpack_from("<I", hm, pos)[0]
        bsz = raw_sz & 0x3FFFFFFF
        if bsz == 0 or pos + 4 + bsz > len(hm):
            break
        comp_blocks.append(hm[pos + 4 : pos + 4 + bsz])
        pos += 4 + bsz

    if not comp_blocks:
        raise ValueError(f"No compressed sub-blocks in HM2 for {map_id}")

    # In Dagor HM2, each block is 8x8 pixels (64 bytes variance, 4 bytes block_info)
    blk_dim = 8
    bw = width // blk_dim
    bh = height // blk_dim
    bi_bytes = bw * bh * 4
    var_bytes = width * height

    if len(comp_blocks) == 1:
        raw_all = _decompress_oodle_with_probe(
            comp_blocks[0],
            candidates=[
                bi_bytes + var_bytes + 65536,
                bi_bytes + var_bytes + 98304,
                bi_bytes + var_bytes,
                bi_bytes + var_bytes + 32768,
                bi_bytes + var_bytes + 131072,
            ],
            base_hint=bi_bytes + var_bytes,
        )
        bi_raw = raw_all[:bi_bytes]
        var_raw = raw_all[bi_bytes : bi_bytes + var_bytes]
    elif len(comp_blocks) == 5:
        b0 = _decompress_oodle_with_probe(
            comp_blocks[0],
            candidates=[
                bi_bytes + 360448,
                bi_bytes + 98304,
                bi_bytes + 65536,
                bi_bytes,
            ],
            base_hint=bi_bytes,
        )
        bi_raw = b0[:bi_bytes]
        strip_sz = var_bytes // 4
        strips = [
            _decompress_oodle_with_probe(cb, [strip_sz]) for cb in comp_blocks[1:]
        ]
        var_raw = b"".join(strips)
    else:
        raise ValueError(f"Unsupported HM2 sub-block count {len(comp_blocks)} in {map_id}")

    bi = np.frombuffer(bi_raw, dtype=np.uint16).reshape(bh, bw, 2)
    mn = bi[:, :, 0].astype(np.float32)
    dl = bi[:, :, 1].astype(np.float32)

    vb = np.frombuffer(var_raw, dtype=np.uint8).reshape(bh, bw, 64)
    v_1d = (
        (np.cumsum(vb, axis=2, dtype=np.uint32) & 0xFF)
        .reshape(bh, bw, blk_dim, blk_dim)
        .astype(np.float32)
    )
    q16 = mn[:, :, None, None] + dl[:, :, None, None] * (v_1d / 255.0)
    grid = q16.transpose(0, 2, 1, 3).reshape(height, width)
    elev = (h_min + h_scale * (grid / 65535.0)).astype(np.float32)

    return HM2Heightmap(
        map_id=map_id,
        width=width,
        height=height,
        cell_size_m=float(cell_sz),
        h_min_m=float(h_min),
        h_scale_m=float(h_scale),
        world_ofs_x=float(ofs_x),
        world_ofs_z=float(ofs_z),
        world_max_x=float(ofs_x + width * cell_sz),
        world_max_z=float(ofs_z + height * cell_sz),
        cell_bounds=(c0, c1, c2, c3),
        block_shift=block_shift,
        sub_flag=sub_flag,
        n_blocks=len(comp_blocks),
        elevations_m=elev,
    )


def parse_level_bin(path: Path) -> tuple[LevelSummary, HM2Heightmap | None]:
    """Parse a single levels/*.bin file and decode its HM2 heightmap if present."""
    magic, version, ever, blocks, tag_order = _read_dbld_blocks(path)
    map_id = path.stem

    wbbx = None
    if b"WBBX" in blocks and len(blocks[b"WBBX"]) >= 24:
        wbbx = struct.unpack_from("<6f", blocks[b"WBBX"], 0)

    lmap_hdr = None
    if b"lmap" in blocks and len(blocks[b"lmap"]) >= 32:
        lm = blocks[b"lmap"]
        lm_magic, lm_ver, grid_cell, land_cell, sx, sy, ox, oy = struct.unpack_from(
            "<4sIffiiii", lm, 0
        )
        lmap_hdr = {
            "magic": lm_magic.decode("ascii", errors="replace"),
            "version": lm_ver,
            "grid_cell_m": float(grid_cell),
            "land_cell_m": float(land_cell),
            "cells_x": sx,
            "cells_y": sy,
            "origin_cell_x": ox,
            "origin_cell_y": oy,
            "world_min_x": float(ox * land_cell),
            "world_min_z": float(oy * land_cell),
            "world_max_x": float((ox + sx) * land_cell),
            "world_max_z": float((oy + sy) * land_cell),
        }

    hm2_obj: HM2Heightmap | None = None
    hm2_hdr: dict[str, Any] | None = None
    if b"\x00HM2" in blocks:
        hm2_obj = _parse_hm2(map_id, blocks[b"\x00HM2"])
        hm2_hdr = {
            "width": hm2_obj.width,
            "height": hm2_obj.height,
            "cell_size_m": hm2_obj.cell_size_m,
            "h_min_m": hm2_obj.h_min_m,
            "h_scale_m": hm2_obj.h_scale_m,
            "world_ofs_x": hm2_obj.world_ofs_x,
            "world_ofs_z": hm2_obj.world_ofs_z,
            "world_max_x": hm2_obj.world_max_x,
            "world_max_z": hm2_obj.world_max_z,
            "n_blocks": hm2_obj.n_blocks,
        }

    summary = LevelSummary(
        filename=path.name,
        map_id=map_id,
        size_bytes=path.stat().st_size,
        magic=magic,
        version=version,
        ever=ever,
        tags=[t.decode("latin1") for t in tag_order],
        has_hm2=b"\x00HM2" in blocks,
        has_lmap=b"lmap" in blocks,
        wbbx=wbbx,
        hm2_header=hm2_hdr,
        lmap_header=lmap_hdr,
    )
    return summary, hm2_obj


def parse_level_terrain(
    path: Path,
    target_size: int | None = None,
    water_level_m: float = 0.0,
) -> tuple[str, Any]:
    """Parse terrain heightmap from a level .bin file (prefer HM2, fallback to lmap)."""
    from .lmap_parser import parse_lmap_to_grid

    _magic, _version, _ever, blocks, _tag_order = _read_dbld_blocks(path)
    map_id = path.stem
    if b"\x00HM2" in blocks:
        return "hm2", _parse_hm2(map_id, blocks[b"\x00HM2"])
    if b"lmap" in blocks:
        return "lmap", parse_lmap_to_grid(
            map_id, blocks[b"lmap"], target_size=target_size, water_level_m=water_level_m
        )
    raise RuntimeError(f"Neither HM2 nor lmap chunk found in {path.name}")


def scan_levels(wt_dir: Path) -> dict[str, Any]:
    """Scan all levels/*.bin files (headers only, fast) and return aggregate stats."""
    levels_dir = wt_dir / "levels"
    bins = sorted(levels_dir.glob("*.bin"))
    versions: dict[str, int] = {}
    evers: dict[str, int] = {}
    tag_counts: dict[str, int] = {}
    hm2_count = 0
    lmap_count = 0
    hm2_maps: list[str] = []
    lmap_only_maps: list[str] = []

    for p in bins:
        magic, ver, ever, blocks, _ = _read_dbld_blocks(p)
        key = f"{magic}{ver}"
        versions[key] = versions.get(key, 0) + 1
        evers[ever] = evers.get(ever, 0) + 1
        for t in blocks:
            ts = repr(t)
            tag_counts[ts] = tag_counts.get(ts, 0) + 1
        if b"lmap" in blocks:
            lmap_count += 1
        if b"\x00HM2" in blocks:
            hm2_count += 1
            hm2_maps.append(p.stem)
        else:
            lmap_only_maps.append(p.stem)

    return {
        "levels_dir": str(levels_dir),
        "total_bin_files": len(bins),
        "container_versions": versions,
        "editor_versions": evers,
        "hm2_count": hm2_count,
        "lmap_count": lmap_count,
        "hm2_maps_sample": hm2_maps[:15],
        "lmap_only_maps_sample": lmap_only_maps[:15],
        "tag_counts": dict(sorted(tag_counts.items(), key=lambda kv: -kv[1])),
    }
