"""Read-only extractor for Dagor Engine RIGz vegetation & 2D Canopy Height Grids."""

from __future__ import annotations

import gzip
import math
import struct
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import numpy as np
import ooz
import zstandard

if __package__ in (None, ""):
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from missile_sim.vromfs_loader import ReadOnlyVromfsArchive
from terrain_extract.dbld_parser import _read_dbld_blocks

CANOPY_SCALE_M = 0.25
CANOPY_MAX_M = 63.75

_NON_TREE_KEYWORDS = (
    "stone", "rock", "cliff", "boulder", "pebble", "gravel", "sandbag",
    "house", "building", "village", "cottage", "hut", "barn", "shed",
    "tower", "church", "mosque", "ruin", "wall", "fence", "gate",
    "bridge", "pier", "dock", "bunker", "pillbox", "trench", "barricade",
    "hangar", "runway", "airfield", "tent", "kitchen", "depot", "station",
    "factory", "mill", "silo", "chimney", "pipe", "tank_wreck", "wreck",
    "crate", "box", "barrel", "drum", "pallet", "cart", "wagon", "well",
    "bench", "table", "chair", "lamp", "pole", "pylon", "wire", "sign",
    "debris", "rubble", "trash", "junk", "scrap", "pile", "heap",
    "stump", "burnt_stump", "_log_", "log_", "plank", "board", "branch", "twig",
    "grass", "wheat", "corn", "reed", "crop", "clover", "moss", "fern",
    "flower", "sunflower", "rice", "hay", "straw", "vine", "weed",
    "_car_", "car_", "truck", "_bus_", "bus_", "tractor", "train", "locomotive", "ship", "boat",
    "cannon", "artillery", "aa_gun", "vehicle", "prop_", "decal",
    "snowdrift", "ice_", "water", "seabed", "pond", "canal",
)

_CONIFER_KEYWORDS = (
    "pine", "pinus", "spruce", "picea", "fir", "abies", "cypress",
    "cupressus", "cedar", "cedrus", "larch", "larix", "cryptomeria",
    "sequoia", "conifer", "hemlock", "juniper", "redwood",
)

_PALM_KEYWORDS = (
    "palm", "coconut", "washingtonia", "phoenix", "banana",
)

_BROADLEAF_KEYWORDS = (
    "oak", "quercus", "liveoak", "birch", "betula", "maple", "acer",
    "poplar", "populus", "aspen", "euraspen", "beech", "fagus", "elm",
    "ulmus", "alder", "alnus", "willow", "salix", "ash", "fraxinus",
    "linden", "tilia", "sakura", "cherry", "apple", "chestnut", "walnut",
    "plane", "platanus", "sycamore", "acacia", "akacia", "vachellia",
    "eucalyptus", "baobab", "dinizia", "maesopsis", "mangrove", "banyan",
    "ficus", "jungle", "tropic", "forest", "tree",
)

_BUSH_KEYWORDS = (
    "bush", "shrub", "haloxylon", "ulex", "larrea", "dryopteris",
    "cactus", "joshua", "hedge", "scrub", "thicket",
)


@dataclass(slots=True)
class CanopyGridResult:
    """Extracted 2D canopy height grid aligned north-up with bare terrain."""

    width: int
    height: int
    scale_m: float
    gz_bytes: bytes
    max_m: float
    mean_forest_m: float
    forest_pct: float
    status: str  # "ok" | "no_forest" | "fallback_zero"
    layers_parsed: int
    pregen_trees: int
    lcls_matched: int
    error: str = ""


def classify_vegetation_asset(name: str) -> tuple[str, float]:
    """Classify a Dagor vegetation asset name into (category, fallback_height_m).

    Returns ("", 0.0) for non-tree props, rocks, buildings, grass, stumps, etc.
    """
    low = (name or "").strip().lower()
    if not low:
        return "", 0.0
    if low.endswith("_collision"):
        low = low[:-10]

    for bad in _NON_TREE_KEYWORDS:
        if bad in low:
            return "", 0.0

    for kw in _CONIFER_KEYWORDS:
        if kw in low:
            return "conifer", 22.0
    for kw in _PALM_KEYWORDS:
        if kw in low:
            return "palm", 13.0
    for kw in _BUSH_KEYWORDS:
        if kw in low:
            return "bush", 3.5
    for kw in _BROADLEAF_KEYWORDS:
        if kw in low:
            return "broadleaf", 15.0
    return "", 0.0


def _read_cstr(buf: bytes, off: int) -> str:
    if off < 0 or off >= len(buf):
        return ""
    end = buf.find(b"\x00", off)
    if end == -1:
        return ""
    return buf[off:end].decode("ascii", errors="replace")


def _weighted_quantile(values: list[float], weights: list[float], q: float) -> float:
    if not values:
        return 0.0
    if len(values) == 1:
        return float(values[0])
    pairs = sorted(zip(values, weights), key=lambda x: x[0])
    tot = sum(max(1e-6, w) for _, w in pairs)
    target = tot * q
    acc = 0.0
    for val, w in pairs:
        acc += max(1e-6, w)
        if acc >= target:
            return float(val)
    return float(pairs[-1][0])


def _parse_ro_datablock_plants(dec: bytes, non_coll_refs: list[str]) -> list[tuple[str, float, float]]:
    """Parse RoDataBlock inside an LCLS chunk and return [(ri_name, weight, scale_y)]."""
    if len(dec) < 48:
        return []
    ro_sz = struct.unpack_from("<I", dec, 0)[0]
    if ro_sz < 44 or 4 + ro_sz > len(dec):
        return []
    ro = dec[4 : 4 + ro_sz]
    nm_p = struct.unpack_from("<I", ro, 0x20)[0]
    if nm_p + 8 > len(ro):
        return []
    ns_p, ns_c = struct.unpack_from("<II", ro, nm_p)
    if ns_p + ns_c * 8 > len(ro):
        return []
    bnames = [
        _read_cstr(ro, struct.unpack_from("<Q", ro, ns_p + k * 8)[0])
        for k in range(ns_c)
    ]

    def read_block(boff: int, depth: int = 0) -> tuple[str, dict[str, Any], list[Any]]:
        if depth > 4 or boff + 48 > len(ro):
            return "", {}, []
        pp, pc = struct.unpack_from("<II", ro, boff)
        bp, bc = struct.unpack_from("<II", ro, boff + 16)
        nid = struct.unpack_from("<i", ro, boff + 40)[0]
        bn = bnames[nid] if 0 <= nid < len(bnames) else ""
        ps: dict[str, Any] = {}
        if pp + pc * 8 <= len(ro):
            for k in range(pc):
                val, pnid, pt = struct.unpack_from("<IHH", ro, pp + k * 8)
                pn = bnames[pnid] if 0 <= pnid < len(bnames) else ""
                if not pn:
                    continue
                if pt == 2:
                    ps[pn] = struct.unpack("<i", struct.pack("<I", val))[0]
                elif pt == 3:
                    ps[pn] = struct.unpack("<f", struct.pack("<I", val))[0]
                elif pt == 4 and 0x30 + val + 8 <= len(ro):
                    ps[pn] = struct.unpack_from("<2f", ro, 0x30 + val)
        children = []
        if bp + bc * 48 <= len(ro):
            for k in range(bc):
                children.append(read_block(bp + k * 48, depth + 1))
        return bn, ps, children

    _, _, root_children = read_block(0)
    out: list[tuple[str, float, float]] = []
    for bn, ps, objs in root_children:
        if bn != "obj_plant_generate":
            continue
        density = float(ps.get("density", 1.0) or 0.0)
        if density < 0.02:
            continue
        for ob_name, ops, _ in objs:
            if ob_name != "object":
                continue
            rid_o = ops.get("riResId")
            if not isinstance(rid_o, int) or rid_o < 0 or rid_o >= len(non_coll_refs):
                continue
            ri_name = non_coll_refs[rid_o]
            weight = float(ops.get("weight", 1.0) or 0.0)
            if weight <= 0.0:
                continue
            sc_pair = ops.get("scale")
            sc_base = float(sc_pair[0]) if isinstance(sc_pair, tuple) and len(sc_pair) >= 1 else 1.0
            y_pair = ops.get("yScale")
            y_base = float(y_pair[0]) if isinstance(y_pair, tuple) and len(y_pair) >= 1 else 1.0
            if sc_base <= 0.0:
                sc_base = 1.0
            if y_base <= 0.0:
                y_base = 1.0
            eff_w = density * weight
            out.append((ri_name, eff_w, sc_base * y_base))
    return out


def build_vegetation_catalog(wt_dir: Path) -> dict[str, Any]:
    """Read-only scan of GRP2 LCLS and RendInst 3D BBox heights from War Thunder res/."""
    asset_heights: dict[str, float] = {}
    lcls_plants: dict[str, list[tuple[str, float, float]]] = {}
    needed_ri: set[str] = set()

    dctx = zstandard.ZstdDecompressor()
    res_roots = [
        wt_dir / "content" / "base" / "res",
        wt_dir / "content" / "pkg_infantry" / "res",
    ]

    grp_candidates: dict[Path, tuple[set[str], set[str]]] = {}

    for res_dir in res_roots:
        hdr_path = res_dir / "grp_hdr.vromfs.bin"
        if not hdr_path.is_file():
            continue
        try:
            vr = ReadOnlyVromfsArchive(hdr_path)
        except Exception:
            continue

        for entry in vr.files:
            if not entry.endswith(".grpcache.bin"):
                continue
            raw = vr.get_bytes(entry)
            if len(raw) < 64 or raw[:4] != b"GRP2":
                continue
            nm_ptr, nm_cnt = struct.unpack_from("<II", raw, 16)
            rt_ptr, rt_cnt = struct.unpack_from("<II", raw, 32)
            if nm_ptr + nm_cnt * 4 > len(raw) or rt_ptr + rt_cnt * 12 > len(raw):
                continue
            names = [
                _read_cstr(raw, struct.unpack_from("<I", raw, nm_ptr + i * 4)[0])
                for i in range(nm_cnt)
            ]
            grp_p = res_dir / entry.replace(".grpcache.bin", ".grp")
            if not grp_p.is_file():
                continue

            lcls_targets: set[str] = set()
            ri_targets: set[str] = set()
            for i in range(rt_cnt):
                cid, _, rid = struct.unpack_from("<III", raw, rt_ptr + i * 12)
                if rid >= len(names):
                    continue
                nm = names[rid]
                if cid == 0x03FB59C4:
                    lcls_targets.add(nm)
                elif cid == 0x77F8232F:
                    cat, _ = classify_vegetation_asset(nm)
                    if cat:
                        ri_targets.add(nm)
            if lcls_targets or ri_targets:
                grp_candidates[grp_p] = (lcls_targets, ri_targets)

    # First pass: parse LCLS plant recipes and collect RendInst BBoxes from matching GRPs
    for grp_p, (lcls_targets, ri_targets) in grp_candidates.items():
        if not lcls_targets and not ri_targets:
            continue
        try:
            with grp_p.open("rb") as fh:
                head = fh.read(64)
                if len(head) < 64 or head[:4] != b"GRP2":
                    continue
                _, rest_sz, full_hdr_sz, _ = struct.unpack_from("<4sIII", head, 0)
                nm_ptr, nm_cnt = struct.unpack_from("<II", head, 16)
                rt_ptr, rt_cnt = struct.unpack_from("<II", head, 32)
                rd_ptr, rd_cnt = struct.unpack_from("<II", head, 48)
                fh.seek(0)
                hdr_bytes = fh.read(16 + full_hdr_sz)
                names = [
                    _read_cstr(hdr_bytes, struct.unpack_from("<I", hdr_bytes, nm_ptr + i * 4)[0])
                    for i in range(nm_cnt)
                ]
                rd_map: dict[int, tuple[int, int]] = {}
                for i in range(rd_cnt):
                    _, rpack, rptr, rcnt, _, _ = struct.unpack_from("<6I", hdr_bytes, rd_ptr + i * 24)
                    rd_map[rpack & 0xFFFF] = (rptr, rcnt)

                for i in range(rt_cnt):
                    cid, off, rid = struct.unpack_from("<III", hdr_bytes, rt_ptr + i * 12)
                    if rid >= len(names):
                        continue
                    rname = names[rid]

                    if cid == 0x03FB59C4 and rname in lcls_targets:
                        fh.seek(off)
                        w0_b = fh.read(4)
                        if len(w0_b) < 4:
                            continue
                        w0 = struct.unpack_from("<I", w0_b, 0)[0]
                        fl, sz = w0 >> 30, w0 & 0x3FFFFFFF
                        if sz == 0 or sz > 32 * 1024 * 1024:
                            continue
                        payload = fh.read(sz)
                        if len(payload) < sz:
                            continue
                        dec = dctx.decompress(payload) if fl == 1 else payload
                        rptr, rcnt = rd_map.get(rid, (0, 0))
                        non_coll: list[str] = []
                        if rptr > 0 and rcnt > 0 and rptr + rcnt * 2 <= len(hdr_bytes):
                            for k in range(rcnt):
                                ref_id = struct.unpack_from("<H", hdr_bytes, rptr + k * 2)[0]
                                if ref_id < len(names):
                                    rn = names[ref_id]
                                    if not rn.endswith("_collision"):
                                        non_coll.append(rn)
                        plants = _parse_ro_datablock_plants(dec, non_coll)
                        if plants:
                            lcls_plants[rname] = plants
                            for rn, _, _ in plants:
                                needed_ri.add(rn)

                    elif cid == 0x77F8232F and rname in ri_targets and rname not in asset_heights:
                        fh.seek(off + 0x14)
                        w_b = fh.read(4)
                        if len(w_b) < 4:
                            continue
                        csz = struct.unpack_from("<I", w_b, 0)[0] & 0x3FFFFFFF
                        fh.seek(off + 0x18 + csz)
                        hdr2 = fh.read(160)
                        for bo in range(0, max(0, len(hdr2) - 24), 4):
                            vals = struct.unpack_from("<6f", hdr2, bo)
                            if not all(math.isfinite(v) and abs(v) < 200.0 for v in vals):
                                continue
                            minx, miny, minz, maxx, maxy, maxz = vals
                            if (
                                -80.0 < minx < -0.1
                                and 0.1 < maxx < 80.0
                                and -80.0 < minz < -0.1
                                and 0.1 < maxz < 80.0
                                and -8.0 < miny < 5.0
                                and 0.8 <= maxy <= 90.0
                            ):
                                asset_heights[rname] = float(maxy)
                                break
        except Exception:
            continue

    # Resolve effective P75 canopy height per landClass
    lcls_heights: dict[str, float] = {}
    for lc_name, plants in lcls_plants.items():
        tall_vals: list[float] = []
        tall_w: list[float] = []
        bush_vals: list[float] = []
        bush_w: list[float] = []
        for ri_name, w, sc_y in plants:
            cat, fallback_h = classify_vegetation_asset(ri_name)
            if not cat:
                continue
            if ri_name in asset_heights:
                h = asset_heights[ri_name] * sc_y
            else:
                h = fallback_h * max(0.5, min(1.8, sc_y))
            h = max(1.0, min(48.0, h))
            if cat == "bush":
                bush_vals.append(h)
                bush_w.append(w)
            else:
                tall_vals.append(h)
                tall_w.append(w)

        if tall_vals:
            lcls_heights[lc_name] = round(_weighted_quantile(tall_vals, tall_w, 0.75), 2)
        elif bush_vals:
            lcls_heights[lc_name] = round(_weighted_quantile(bush_vals, bush_w, 0.75), 2)

    return {
        "asset_heights": asset_heights,
        "lcls_heights": lcls_heights,
    }


def _sample_hier_bitmap_grid(
    bm: bytes,
    src_min_x: float,
    src_min_z: float,
    src_span_x: float,
    src_span_z: float,
    out_min_x: float,
    out_min_z: float,
    out_max_x: float,
    out_max_z: float,
    out_w: int,
    out_h: int,
) -> np.ndarray:
    """Sample a Dagor RoHugeHierBitMap2d<4, 3> onto a north-up float32 coverage grid [0..1]."""
    cov = np.zeros((out_h, out_w), dtype=np.float32)
    if len(bm) < 16 or src_span_x <= 0.0 or src_span_z <= 0.0:
        return cov

    wl1, hl1, l1_ofs = struct.unpack_from("<3I", bm, 0)
    if wl1 == 0 or hl1 == 0 or l1_ofs + wl1 * hl1 * 4 > len(bm):
        return cov

    l1_tab = np.frombuffer(bm, dtype="<u4", count=wl1 * hl1, offset=l1_ofs).reshape(hl1, wl1)
    if not np.any(l1_tab):
        return cov

    bw = wl1 * 128
    bh = hl1 * 128
    out_span_x = out_max_x - out_min_x
    out_span_z = out_max_z - out_min_z
    if out_span_x <= 0.0 or out_span_z <= 0.0:
        return cov

    # 2x2 sub-cell offsets inside each output pixel
    sub_offsets = (0.25, 0.75)
    xs_pix = np.arange(out_w, dtype=np.float64)
    ys_pix = np.arange(out_h, dtype=np.float64)

    hits_acc = np.zeros((out_h, out_w), dtype=np.float32)
    for oy in sub_offsets:
        wz = out_max_z - (ys_pix + oy) / float(out_h) * out_span_z
        by = np.floor((wz - src_min_z) / src_span_z * float(bh)).astype(np.int32)
        valid_y = (by >= 0) & (by < bh)
        by_clip = np.clip(by, 0, bh - 1)
        l1_y = by_clip >> 7
        l2_y = (by_clip >> 4) & 7
        leaf_y = by_clip & 15

        for ox in sub_offsets:
            wx = out_min_x + (xs_pix + ox) / float(out_w) * out_span_x
            bx = np.floor((wx - src_min_x) / src_span_x * float(bw)).astype(np.int32)
            valid_x = (bx >= 0) & (bx < bw)
            bx_clip = np.clip(bx, 0, bw - 1)
            l1_x = bx_clip >> 7
            l2_x = (bx_clip >> 4) & 7
            leaf_x = bx_clip & 15

            l1_vals = l1_tab[np.ix_(l1_y, l1_x)]
            active = valid_y[:, None] & valid_x[None, :] & (l1_vals != 0)
            if not np.any(active):
                continue

            sub_hit = np.zeros((out_h, out_w), dtype=np.bool_)
            full_l1 = active & (l1_vals == 1)
            if np.any(full_l1):
                sub_hit |= full_l1

            ptr_mask = active & (l1_vals > 1)
            if np.any(ptr_mask):
                ys_idx, xs_idx = np.nonzero(ptr_mask)
                ptrs = l1_vals[ys_idx, xs_idx].astype(np.int64)
                l2_idx = (l2_y[ys_idx] << 3) | l2_x[xs_idx]
                l2_byte_ofs = ptrs + l2_idx * 4
                valid_l2 = l2_byte_ofs + 4 <= len(bm)
                ys_idx = ys_idx[valid_l2]
                xs_idx = xs_idx[valid_l2]
                l2_byte_ofs = l2_byte_ofs[valid_l2]
                if ys_idx.size > 0:
                    bm_u32 = np.frombuffer(bm[: (len(bm) // 4) * 4], dtype="<u4")
                    l2_vals = bm_u32[l2_byte_ofs >> 2]

                    l2_full = l2_vals == 1
                    if np.any(l2_full):
                        sub_hit[ys_idx[l2_full], xs_idx[l2_full]] = True

                    l2_leaf = l2_vals > 1
                    if np.any(l2_leaf):
                        ly = ys_idx[l2_leaf]
                        lx = xs_idx[l2_leaf]
                        lptrs = l2_vals[l2_leaf].astype(np.int64)
                        bit_pos = (leaf_y[ly] << 4) | leaf_x[lx]
                        byte_ofs = lptrs + (bit_pos >> 3)
                        valid_b = byte_ofs < len(bm)
                        if np.any(valid_b):
                            ly = ly[valid_b]
                            lx = lx[valid_b]
                            byte_ofs = byte_ofs[valid_b]
                            bit_pos = bit_pos[valid_b]
                            bm_u8 = np.frombuffer(bm, dtype=np.uint8)
                            bits_set = ((bm_u8[byte_ofs] >> (bit_pos & 7)) & 1) != 0
                            sub_hit[ly[bits_set], lx[bits_set]] = True

            hits_acc += sub_hit.astype(np.float32)

    return hits_acc * 0.25


def _resize_f32_bilinear(src: np.ndarray, out_h: int, out_w: int) -> np.ndarray:
    sh, sw = src.shape
    if sh == out_h and sw == out_w:
        return src
    from PIL import Image

    img = Image.fromarray(src.astype(np.float32, copy=False))
    resized = img.resize((out_w, out_h), resample=Image.Resampling.BILINEAR)
    return np.asarray(resized, dtype=np.float32)


def extract_canopy_grid(
    bin_path: Path,
    world_min_x: float,
    world_min_z: float,
    world_max_x: float,
    world_max_z: float,
    bare_elev_north_up: np.ndarray,
    water_level_m: float,
    catalog: dict[str, Any],
    target_size: int | None = None,
) -> CanopyGridResult:
    """Extract 2D Canopy Height Grid (north-up) from a level .bin's RIGz chunk."""
    span_x = float(world_max_x - world_min_x)
    span_z = float(world_max_z - world_min_z)
    if target_size is None:
        target_size = 256 if max(span_x, span_z) <= 32768.0 else 512

    def make_zero(status: str, err: str = "", layers: int = 0, pg_trees: int = 0, lc_hits: int = 0) -> CanopyGridResult:
        zeros = np.zeros((target_size, target_size), dtype=np.uint8)
        return CanopyGridResult(
            width=target_size,
            height=target_size,
            scale_m=CANOPY_SCALE_M,
            gz_bytes=gzip.compress(zeros.tobytes(), compresslevel=6),
            max_m=0.0,
            mean_forest_m=0.0,
            forest_pct=0.0,
            status=status,
            layers_parsed=layers,
            pregen_trees=pg_trees,
            lcls_matched=lc_hits,
            error=err,
        )

    try:
        _, _, _, blocks, _ = _read_dbld_blocks(bin_path)
    except Exception as exc:
        return make_zero("fallback_zero", f"read_dbld: {exc}")

    rig = blocks.get(b"RIGz")
    if not rig or len(rig) < 16:
        return make_zero("fallback_zero", "missing RIGz")

    asset_heights: dict[str, float] = catalog.get("asset_heights", {})
    lcls_heights: dict[str, float] = catalog.get("lcls_heights", {})

    canopy = np.zeros((target_size, target_size), dtype=np.float32)
    cell_tall_heights: dict[tuple[int, int], list[float]] = {}
    cell_bush_heights: dict[tuple[int, int], list[float]] = {}

    dctx = zstandard.ZstdDecompressor()
    pos = 0
    layers_parsed = 0
    pregen_trees = 0
    lcls_matched = 0

    try:
        while pos + 4 <= len(rig):
            w0 = struct.unpack_from("<I", rig, pos)[0]
            csz = w0 & 0x3FFFFFFF
            fl = w0 >> 30
            if csz == 0 and fl == 0:
                pos += 4
                continue
            if fl != 2 or pos + 4 + csz > len(rig):
                break
            usz = struct.unpack_from("<I", rig, pos + 4)[0]
            raw = ooz.decompress(rig[pos + 8 : pos + 4 + csz], usz)
            pos += 4 + csz

            c1 = b""
            if pos + 4 <= len(rig):
                w1 = struct.unpack_from("<I", rig, pos)[0]
                csz1 = w1 & 0x3FFFFFFF
                if csz1 > 0 and pos + 4 + csz1 <= len(rig):
                    c1 = rig[pos + 4 : pos + 4 + csz1]
                pos += 4 + csz1

            if len(raw) < 0x90:
                continue
            ro_sz = struct.unpack_from("<I", raw, 0)[0]
            if ro_sz < 0x88 or 4 + ro_sz > len(raw):
                continue
            ro = raw[4 : 4 + ro_sz]
            tail = raw[4 + ro_sz :]

            cells_ptr, cells_cnt = struct.unpack_from("<II", ro, 0x08)
            cell_num_w, cell_num_h = struct.unpack_from("<II", ro, 0x18)
            cell_sz, _data_flags, per_inst_dwords = struct.unpack_from("<HBB", ro, 0x20)
            lc_ptr, lc_cnt = struct.unpack_from("<II", ro, 0x30)
            grid2world, world0x, world0z = struct.unpack_from("<fff", ro, 0x70)
            pregen_ptr, pregen_cnt = struct.unpack_from("<II", ro, 0x80)

            cell_m = float(cell_sz) * float(grid2world)
            if cell_num_w == 0 or cell_num_h == 0 or cell_m <= 0.0:
                continue
            rig_span_x = float(cell_num_w) * cell_m
            rig_span_z = float(cell_num_h) * cell_m

            # 1. Decode sweepMask + landClass bitmaps in tail
            tpos = 0
            sweep_cov: np.ndarray | None = None
            for bi in range(lc_cnt + 1):
                if tpos + 12 > len(tail):
                    break
                _, _, dsz = struct.unpack_from("<3I", tail, tpos)
                if dsz == 0 or tpos + 12 + dsz > len(tail):
                    break
                bm = tail[tpos + 12 : tpos + 12 + dsz]
                tpos += 12 + dsz

                if bi == 0:
                    sweep_cov = _sample_hier_bitmap_grid(
                        bm,
                        world0x, world0z, rig_span_x, rig_span_z,
                        world_min_x, world_min_z, world_max_x, world_max_z,
                        target_size, target_size,
                    )
                    continue

                lc_idx = bi - 1
                if lc_ptr + lc_idx * 32 + 4 > len(ro):
                    continue
                lc_nm_off = struct.unpack_from("<I", ro, lc_ptr + lc_idx * 32)[0]
                lc_name = _read_cstr(ro, lc_nm_off)
                lc_h = lcls_heights.get(lc_name, 0.0)
                if lc_h <= 0.0:
                    continue
                lcls_matched += 1
                lc_cov = _sample_hier_bitmap_grid(
                    bm,
                    world0x, world0z, rig_span_x, rig_span_z,
                    world_min_x, world_min_z, world_max_x, world_max_z,
                    target_size, target_size,
                )
                if sweep_cov is not None:
                    # Bit=1 in sweepMask means excluded (runway, road, river, clearing)
                    mask = (lc_cov >= 0.5) & (sweep_cov < 0.5)
                else:
                    mask = lc_cov >= 0.5
                if np.any(mask):
                    canopy[mask] = np.maximum(canopy[mask], np.float32(lc_h))

            # 2. Decode pregen instances in chunk1
            if pregen_cnt > 0 and len(c1) > 0 and cells_cnt > 0:
                pg_ents: list[tuple[str, float, bool, bool]] = []
                for i in range(pregen_cnt):
                    if pregen_ptr + i * 32 + 32 > len(ro):
                        break
                    _, _, nm_off, _, _, _, fa, _ = struct.unpack_from("<8I", ro, pregen_ptr + i * 32)
                    nm = _read_cstr(ro, nm_off)
                    cat, fb_h = classify_vegetation_asset(nm)
                    base_h = asset_heights.get(nm, fb_h) if cat else 0.0
                    pg_ents.append((cat, base_h, bool(fa & 1), bool(fa & 4)))

                for ci in range(cells_cnt):
                    coff = cells_ptr + ci * 0x228
                    if coff + 0x228 > len(ro):
                        break
                    ri_ofs = struct.unpack_from("<i", ro, coff + 0x1C)[0]
                    if ri_ofs < 0 or ri_ofs + 4 > len(c1):
                        continue
                    sub_ptrs = struct.unpack_from("<65Q", ro, coff + 0x20)
                    zw = struct.unpack_from("<I", c1, ri_ofs)[0]
                    zfl, zsz = zw >> 30, zw & 0x3FFFFFFF
                    if zsz == 0 or ri_ofs + 4 + zsz > len(c1):
                        continue
                    dec = dctx.decompress(c1[ri_ofs + 4 : ri_ofs + 4 + zsz]) if zfl == 1 else c1[ri_ofs + 4 : ri_ofs + 4 + zsz]

                    cx_idx = ci % cell_num_w
                    cz_idx = ci // cell_num_w
                    cell_wx0 = world0x + float(cx_idx) * cell_m
                    cell_wz0 = world0z + float(cz_idx) * cell_m
                    pos_scale = cell_m / 32768.0

                    pdec = 0
                    for s in range(64):
                        a, b = sub_ptrs[s], sub_ptrs[s + 1]
                        if a < 0 or b > len(ro) or b <= a:
                            continue
                        for off in range(a, b, 8):
                            pool_idx, _, cnt, _ = struct.unpack_from("<4H", ro, off)
                            if pool_idx >= len(pg_ents) or cnt == 0:
                                continue
                            cat, base_h, is_pos, zero_seeds = pg_ents[pool_idx]
                            stride = (8 if is_pos else 24) + (0 if zero_seeds else 4 * per_inst_dwords)
                            need = cnt * stride
                            if pdec + need > len(dec):
                                pdec = len(dec)
                                break
                            if cat and base_h > 0.0:
                                for k in range(cnt):
                                    ioff = pdec + k * stride
                                    if is_pos:
                                        ix, _, iz, sc_i16 = struct.unpack_from("<4h", dec, ioff)
                                        sc = abs(sc_i16) / 256.0
                                        if sc < 0.05 or sc > 4.0:
                                            sc = 1.0
                                        wx = cell_wx0 + float(ix) * pos_scale
                                        wz = cell_wz0 + float(iz) * pos_scale
                                    else:
                                        m = struct.unpack_from("<12h", dec, ioff)
                                        # 3x4 int16 matrix: row1 = (m[4],m[5],m[6])/256, trans = (m[3],m[7],m[11])
                                        sc = math.sqrt(m[4] * m[4] + m[5] * m[5] + m[6] * m[6]) / 256.0
                                        if sc < 0.05 or sc > 4.0:
                                            sc = 1.0
                                        wx = cell_wx0 + float(m[3]) * pos_scale
                                        wz = cell_wz0 + float(m[7]) * pos_scale

                                    gx = int((wx - world_min_x) / span_x * float(target_size))
                                    gy = int((world_max_z - wz) / span_z * float(target_size))
                                    if 0 <= gx < target_size and 0 <= gy < target_size:
                                        h_eff = max(1.0, min(48.0, base_h * sc))
                                        key = (gy, gx)
                                        if cat == "bush":
                                            cell_bush_heights.setdefault(key, []).append(h_eff)
                                        else:
                                            cell_tall_heights.setdefault(key, []).append(h_eff)
                                        pregen_trees += 1
                            pdec += need

            layers_parsed += 1
    except Exception as exc:
        if layers_parsed == 0:
            return make_zero("fallback_zero", f"parse_rigz: {exc}")

    # Merge pregen cell aggregates (require >= 2 trees per cell, or >= 3 for coarse cells, to avoid lone-tree bias)
    cell_width_m = span_x / float(target_size)
    min_trees_per_cell = 3 if cell_width_m > 80.0 else 2
    for (gy, gx), vals in cell_tall_heights.items():
        if len(vals) >= min_trees_per_cell:
            vals.sort()
            p75 = vals[int(0.75 * (len(vals) - 1))]
            if p75 > canopy[gy, gx]:
                canopy[gy, gx] = np.float32(p75)
    for (gy, gx), vals in cell_bush_heights.items():
        if canopy[gy, gx] <= 0.0 and len(vals) >= min_trees_per_cell + 1:
            vals.sort()
            p75 = vals[int(0.75 * (len(vals) - 1))]
            canopy[gy, gx] = np.float32(p75)

    # Strictly zero out water / seabed pixels
    if bare_elev_north_up is not None and bare_elev_north_up.size > 0:
        elev_ds = _resize_f32_bilinear(bare_elev_north_up, target_size, target_size)
        canopy[elev_ds <= float(water_level_m) + 0.25] = 0.0

    canopy = np.clip(canopy, 0.0, CANOPY_MAX_M)
    u8 = np.round(canopy / CANOPY_SCALE_M).astype(np.uint8)
    gz_bytes = gzip.compress(u8.tobytes(), compresslevel=6)

    q_m = u8.astype(np.float32) * CANOPY_SCALE_M
    forest_mask = q_m > 0.0
    forest_cnt = int(np.count_nonzero(forest_mask))
    total_cnt = int(target_size * target_size)
    max_m = float(q_m.max()) if forest_cnt > 0 else 0.0
    mean_m = float(q_m[forest_mask].mean()) if forest_cnt > 0 else 0.0
    forest_pct = round(100.0 * forest_cnt / max(1, total_cnt), 2)
    status = "ok" if forest_cnt > 0 else "no_forest"

    return CanopyGridResult(
        width=target_size,
        height=target_size,
        scale_m=CANOPY_SCALE_M,
        gz_bytes=gz_bytes,
        max_m=round(max_m, 2),
        mean_forest_m=round(mean_m, 2),
        forest_pct=forest_pct,
        status=status,
        layers_parsed=layers_parsed,
        pregen_trees=pregen_trees,
        lcls_matched=lcls_matched,
    )
