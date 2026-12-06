"""Batch exporter for all War Thunder level heightmaps -> D:\\WT_Tactical_Map\\data\\terrain\\."""

from __future__ import annotations

import argparse
import gzip
import json
import os
import sys
import time
from concurrent.futures import ProcessPoolExecutor, as_completed
from datetime import datetime, timezone
from pathlib import Path
from typing import Any

import numpy as np
from PIL import Image

if __package__ in (None, ""):
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from terrain_extract.canopy_parser import build_vegetation_catalog, extract_canopy_grid
from terrain_extract.dbld_parser import parse_level_terrain
from terrain_extract.map_align import load_level_blk_catalog
from terrain_extract.map_meta import load_location_names, load_minimap_dhashes

DEFAULT_WT_DIR = Path(r"D:\steam\steamapps\common\War Thunder")
DEFAULT_OUT_DIR = Path(__file__).resolve().parent.parent.parent / "data" / "terrain"


def _downsample_f32(grid: np.ndarray, target_size: int) -> np.ndarray:
    h, w = grid.shape
    if h == target_size and w == target_size:
        return grid.astype(np.float32, copy=False)
    img = Image.fromarray(grid.astype(np.float32))
    resized = img.resize((target_size, target_size), resample=Image.Resampling.BILINEAR)
    return np.asarray(resized, dtype=np.float32)


def _export_one_worker(task: tuple[str, str, dict[str, Any], tuple[str, str] | None, dict[str, str | None], dict[str, Any]]) -> dict[str, Any]:
    bin_path_str, out_dir_str, blk_entry, names_pair, dhash_info, canopy_catalog = task
    bin_path = Path(bin_path_str)
    out_dir = Path(out_dir_str)
    level_id = bin_path.stem.lower()
    water_level = float(blk_entry.get("water_level") or 0.0)

    src, terrain = parse_level_terrain(bin_path, target_size=None, water_level_m=water_level)
    span_x = float(terrain.world_max_x - terrain.world_ofs_x)
    span_z = float(terrain.world_max_z - terrain.world_ofs_z)
    target_size = 512 if max(span_x, span_z) <= 32768.0 else 1024

    ds = _downsample_f32(terrain.elevations_m, target_size)
    # Convert row 0 = world_ofs_z (south) -> row 0 = world_max_z (north)
    north_up = np.flipud(ds)

    min_h = float(north_up.min())
    max_h = float(north_up.max())
    span_h = max_h - min_h
    if span_h < 1e-6:
        u16 = np.zeros_like(north_up, dtype="<u2")
    else:
        norm = np.clip((north_up - min_h) / span_h, 0.0, 1.0)
        u16 = np.round(norm * 65535.0).astype("<u2")

    out_file = f"{level_id}.hmap.gz"
    out_path = out_dir / out_file
    gz_bytes = gzip.compress(u16.tobytes(), compresslevel=6)
    out_path.write_bytes(gz_bytes)

    canopy_res = extract_canopy_grid(
        bin_path,
        float(terrain.world_ofs_x),
        float(terrain.world_ofs_z),
        float(terrain.world_max_x),
        float(terrain.world_max_z),
        north_up,
        water_level,
        canopy_catalog,
    )
    canopy_file = f"{level_id}.canopy.gz"
    (out_dir / canopy_file).write_bytes(canopy_res.gz_bytes)

    name_zh, name_en = names_pair if names_pair else (level_id, level_id)
    return {
        "level_id": level_id,
        "name_zh": name_zh,
        "name_en": name_en,
        "source": src,
        "file": out_file,
        "file_size_bytes": len(gz_bytes),
        "grid_w": target_size,
        "grid_h": target_size,
        "world_min_x": float(terrain.world_ofs_x),
        "world_min_z": float(terrain.world_ofs_z),
        "world_max_x": float(terrain.world_max_x),
        "world_max_z": float(terrain.world_max_z),
        "min_h_m": round(min_h, 3),
        "max_h_m": round(max_h, 3),
        "water_level_m": round(water_level, 3),
        "canopy_file": canopy_file,
        "canopy_file_size_bytes": len(canopy_res.gz_bytes),
        "canopy_w": canopy_res.width,
        "canopy_h": canopy_res.height,
        "canopy_scale_m": canopy_res.scale_m,
        "canopy_max_m": canopy_res.max_m,
        "canopy_mean_forest_m": canopy_res.mean_forest_m,
        "canopy_forest_pct": canopy_res.forest_pct,
        "canopy_status": canopy_res.status,
        "tankMapCoord": (
            [blk_entry["tankMapCoord0"], blk_entry["tankMapCoord1"]]
            if blk_entry.get("tankMapCoord0") and blk_entry.get("tankMapCoord1")
            else None
        ),
        "tankGridSteps": blk_entry.get("tankGridSteps"),
        "tankGridZero": blk_entry.get("tankGridZeroPoint"),
        "mapCoord": (
            [blk_entry["mapCoord0"], blk_entry["mapCoord1"]]
            if blk_entry.get("mapCoord0") and blk_entry.get("mapCoord1")
            else None
        ),
        "gridSteps": blk_entry.get("gridSteps"),
        "gridZero": blk_entry.get("gridZeroPoint"),
        "minimap_dhash": dhash_info.get("minimap_dhash"),
        "tank_minimap_dhash": dhash_info.get("tank_minimap_dhash"),
        "air_minimap_dhash": dhash_info.get("air_minimap_dhash"),
    }


def _export_canopy_only_worker(task: tuple[str, str, dict[str, Any], dict[str, Any]]) -> dict[str, Any]:
    bin_path_str, out_dir_str, entry, canopy_catalog = task
    bin_path = Path(bin_path_str)
    out_dir = Path(out_dir_str)
    level_id = entry["level_id"]

    hmap_path = out_dir / entry["file"]
    raw_u16 = gzip.decompress(hmap_path.read_bytes())
    gw = int(entry["grid_w"])
    gh = int(entry["grid_h"])
    u16 = np.frombuffer(raw_u16, dtype="<u2", count=gw * gh).reshape(gh, gw)
    min_h = float(entry["min_h_m"])
    max_h = float(entry["max_h_m"])
    north_up = (min_h + (u16.astype(np.float32) / 65535.0) * (max_h - min_h)).astype(np.float32)

    canopy_res = extract_canopy_grid(
        bin_path,
        float(entry["world_min_x"]),
        float(entry["world_min_z"]),
        float(entry["world_max_x"]),
        float(entry["world_max_z"]),
        north_up,
        float(entry.get("water_level_m") or 0.0),
        canopy_catalog,
    )
    canopy_file = f"{level_id}.canopy.gz"
    (out_dir / canopy_file).write_bytes(canopy_res.gz_bytes)

    updated = dict(entry)
    updated["canopy_file"] = canopy_file
    updated["canopy_file_size_bytes"] = len(canopy_res.gz_bytes)
    updated["canopy_w"] = canopy_res.width
    updated["canopy_h"] = canopy_res.height
    updated["canopy_scale_m"] = canopy_res.scale_m
    updated["canopy_max_m"] = canopy_res.max_m
    updated["canopy_mean_forest_m"] = canopy_res.mean_forest_m
    updated["canopy_forest_pct"] = canopy_res.forest_pct
    updated["canopy_status"] = canopy_res.status
    return updated


def _audit_0_4096_disambiguation(entries: list[dict[str, Any]]) -> dict[str, Any]:
    coll_group = [
        e for e in entries
        if e.get("tankMapCoord") == [[0.0, 0.0], [4096.0, 4096.0]]
    ]
    with_dhash = [e for e in coll_group if e.get("tank_minimap_dhash") or e.get("minimap_dhash")]
    hashes = [
        (e["level_id"], int(e.get("tank_minimap_dhash") or e["minimap_dhash"], 16))
        for e in with_dhash
    ]
    min_hamming = 64
    min_pair = None
    for i in range(len(hashes)):
        for j in range(i + 1, len(hashes)):
            d = (hashes[i][1] ^ hashes[j][1]).bit_count()
            if d < min_hamming:
                min_hamming = d
                min_pair = [hashes[i][0], hashes[j][0]]

    # Also check how many are distinguished by (tankGridSteps, tankGridZero) alone
    coord_keys = {}
    for e in coll_group:
        k = (tuple(e.get("tankGridSteps") or ()), tuple(e.get("tankGridZero") or ()))
        coord_keys.setdefault(k, []).append(e["level_id"])

    return {
        "group_size": len(coll_group),
        "with_minimap_dhash": len(with_dhash),
        "missing_dhash": [e["level_id"] for e in coll_group if e not in with_dhash],
        "min_pairwise_hamming_bits": min_hamming if len(hashes) >= 2 else None,
        "closest_pair": min_pair,
        "unique_steps_zero_groups": len(coord_keys),
    }


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Batch export all War Thunder terrain heightmaps.")
    parser.add_argument("--wt-dir", type=Path, default=DEFAULT_WT_DIR, help="War Thunder directory")
    parser.add_argument("--out-dir", type=Path, default=DEFAULT_OUT_DIR, help="Output terrain directory")
    parser.add_argument("--workers", type=int, default=min(8, max(2, (os.cpu_count() or 4) // 2)))
    parser.add_argument("--canopy-only", action="store_true", help="Reuse existing .hmap.gz and only extract .canopy.gz")
    args = parser.parse_args(argv)

    t_start = time.perf_counter()
    args.out_dir.mkdir(parents=True, exist_ok=True)

    print("[1/5] Indexing GRP2 LCLS/RendInst vegetation heights...")
    canopy_catalog = build_vegetation_catalog(args.wt_dir)
    print(
        f"  vegetation catalog: assets={len(canopy_catalog['asset_heights'])}, "
        f"lcls={len(canopy_catalog['lcls_heights'])}"
    )

    bins = sorted((args.wt_dir / "levels").glob("*.bin"))
    entries: list[dict[str, Any]] = []
    failures: list[dict[str, str]] = []

    if args.canopy_only:
        idx_path = args.out_dir / "terrain_index.json"
        old_idx = json.loads(idx_path.read_text(encoding="utf-8"))
        old_maps = old_idx.get("maps", [])
        bin_by_id = {p.stem.lower(): p for p in bins}
        c_tasks = [
            (str(bin_by_id[e["level_id"]]), str(args.out_dir), e, canopy_catalog)
            for e in old_maps
            if e.get("level_id") in bin_by_id
        ]
        print(f"[2/5] Extracting canopy grids for {len(c_tasks)} existing maps with {args.workers} workers...")
        with ProcessPoolExecutor(max_workers=args.workers) as pool:
            fut_map = {pool.submit(_export_canopy_only_worker, t): t[2]["level_id"] for t in c_tasks}
            for idx, fut in enumerate(as_completed(fut_map), 1):
                lid = fut_map[fut]
                try:
                    res = fut.result()
                    entries.append(res)
                    if idx % 25 == 0 or idx == len(c_tasks):
                        print(f"  progress: {idx}/{len(c_tasks)} (last: {lid} [{res['canopy_status']}])")
                except Exception as exc:
                    failures.append({"file": f"{lid}.bin", "error": str(exc)})
                    print(f"  [FAIL] {lid}: {exc}")
        disambig = old_idx.get("disambiguation_0_4096", {})
    else:
        print("[2/5] Loading aces.vromfs.bin levels/*.blk & lang.vromfs.bin names...")
        blk_catalog = load_level_blk_catalog(args.wt_dir, only_existing_bins=True)
        loc_names = load_location_names(args.wt_dir)

        print("[3/5] Decoding official minimap textures from locations_maps.dxp.bin...")
        dhashes = load_minimap_dhashes(args.wt_dir, blk_catalog)

        tasks = [
            (
                str(p),
                str(args.out_dir),
                blk_catalog.get(p.stem.lower(), {}),
                loc_names.get(p.stem.lower()),
                dhashes.get(p.stem.lower(), {}),
                canopy_catalog,
            )
            for p in bins
        ]

        print(f"[4/5] Exporting {len(tasks)} levels (terrain + canopy) with {args.workers} workers...")
        with ProcessPoolExecutor(max_workers=args.workers) as pool:
            fut_map = {pool.submit(_export_one_worker, t): Path(t[0]).name for t in tasks}
            for idx, fut in enumerate(as_completed(fut_map), 1):
                fname = fut_map[fut]
                try:
                    res = fut.result()
                    entries.append(res)
                    if idx % 25 == 0 or idx == len(tasks):
                        print(f"  progress: {idx}/{len(tasks)} (last: {res['level_id']} [{res['source']} / {res['canopy_status']}])")
                except Exception as exc:
                    failures.append({"file": fname, "error": str(exc)})
                    print(f"  [FAIL] {fname}: {exc}")
        disambig = _audit_0_4096_disambiguation(entries)

    entries.sort(key=lambda e: e["level_id"])
    elapsed = time.perf_counter() - t_start

    hm2_cnt = sum(1 for e in entries if e["source"] == "hm2")
    lmap_cnt = sum(1 for e in entries if e["source"] == "lmap")
    total_gz_bytes = sum(int(e["file_size_bytes"]) for e in entries)
    canopy_ok_cnt = sum(1 for e in entries if e.get("canopy_status") in ("ok", "no_forest"))
    canopy_forest_cnt = sum(1 for e in entries if e.get("canopy_status") == "ok")
    canopy_fallback_cnt = sum(1 for e in entries if e.get("canopy_status") == "fallback_zero")
    total_canopy_gz_bytes = sum(int(e.get("canopy_file_size_bytes") or 0) for e in entries)

    index_obj = {
        "schema_version": 2,
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "total_bins_scanned": len(bins),
        "total_exported": len(entries),
        "hm2_count": hm2_cnt,
        "lmap_count": lmap_cnt,
        "canopy_ok_count": canopy_ok_cnt,
        "canopy_forest_maps_count": canopy_forest_cnt,
        "canopy_fallback_count": canopy_fallback_cnt,
        "total_canopy_gz_bytes": total_canopy_gz_bytes,
        "total_canopy_gz_mb": round(total_canopy_gz_bytes / (1024 * 1024), 2),
        "failed_count": len(failures),
        "failures": failures,
        "total_hmap_gz_bytes": total_gz_bytes,
        "total_hmap_gz_mb": round(total_gz_bytes / (1024 * 1024), 2),
        "elapsed_sec": round(elapsed, 2),
        "disambiguation_0_4096": disambig,
        "maps": entries,
    }
    idx_path = args.out_dir / "terrain_index.json"
    idx_path.write_text(json.dumps(index_obj, indent=2, ensure_ascii=False), encoding="utf-8")

    total_dir_bytes = sum(p.stat().st_size for p in args.out_dir.iterdir() if p.is_file())
    print(
        f"[5/5] DONE in {elapsed:.2f}s: {len(entries)}/{len(bins)} OK "
        f"(hm2={hm2_cnt}, lmap={lmap_cnt}, canopy={canopy_ok_cnt}/{len(entries)} [forest={canopy_forest_cnt}, fallback={canopy_fallback_cnt}], fail={len(failures)}), "
        f"dir_size={total_dir_bytes / (1024 * 1024):.2f} MB -> {idx_path}"
    )
    return 0 if not failures else 1


if __name__ == "__main__":
    raise SystemExit(main())
