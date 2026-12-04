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


def _export_one_worker(task: tuple[str, str, dict[str, Any], tuple[str, str] | None, dict[str, str | None]]) -> dict[str, Any]:
    bin_path_str, out_dir_str, blk_entry, names_pair, dhash_info = task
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
    args = parser.parse_args(argv)

    t_start = time.perf_counter()
    args.out_dir.mkdir(parents=True, exist_ok=True)

    print("[1/4] Loading aces.vromfs.bin levels/*.blk & lang.vromfs.bin names...")
    blk_catalog = load_level_blk_catalog(args.wt_dir, only_existing_bins=True)
    loc_names = load_location_names(args.wt_dir)

    print("[2/4] Decoding official minimap textures from locations_maps.dxp.bin...")
    dhashes = load_minimap_dhashes(args.wt_dir, blk_catalog)

    bins = sorted((args.wt_dir / "levels").glob("*.bin"))
    tasks = [
        (
            str(p),
            str(args.out_dir),
            blk_catalog.get(p.stem.lower(), {}),
            loc_names.get(p.stem.lower()),
            dhashes.get(p.stem.lower(), {}),
        )
        for p in bins
    ]

    print(f"[3/4] Exporting {len(tasks)} levels with {args.workers} workers...")
    entries: list[dict[str, Any]] = []
    failures: list[dict[str, str]] = []

    with ProcessPoolExecutor(max_workers=args.workers) as pool:
        fut_map = {pool.submit(_export_one_worker, t): Path(t[0]).name for t in tasks}
        for idx, fut in enumerate(as_completed(fut_map), 1):
            fname = fut_map[fut]
            try:
                res = fut.result()
                entries.append(res)
                if idx % 25 == 0 or idx == len(tasks):
                    print(f"  progress: {idx}/{len(tasks)} (last: {res['level_id']} [{res['source']}])")
            except Exception as exc:
                failures.append({"file": fname, "error": str(exc)})
                print(f"  [FAIL] {fname}: {exc}")

    entries.sort(key=lambda e: e["level_id"])
    elapsed = time.perf_counter() - t_start

    hm2_cnt = sum(1 for e in entries if e["source"] == "hm2")
    lmap_cnt = sum(1 for e in entries if e["source"] == "lmap")
    total_gz_bytes = sum(int(e["file_size_bytes"]) for e in entries)
    disambig = _audit_0_4096_disambiguation(entries)

    index_obj = {
        "schema_version": 1,
        "generated_at": datetime.now(timezone.utc).isoformat(),
        "total_bins_scanned": len(bins),
        "total_exported": len(entries),
        "hm2_count": hm2_cnt,
        "lmap_count": lmap_cnt,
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
        f"[4/4] DONE in {elapsed:.2f}s: {len(entries)}/{len(bins)} OK "
        f"(hm2={hm2_cnt}, lmap={lmap_cnt}, fail={len(failures)}), "
        f"dir_size={total_dir_bytes / (1024 * 1024):.2f} MB -> {idx_path}"
    )
    return 0 if not failures else 1


if __name__ == "__main__":
    raise SystemExit(main())
