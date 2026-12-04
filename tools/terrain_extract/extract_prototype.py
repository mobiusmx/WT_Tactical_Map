"""CLI prototype for extracting 3 representative War Thunder HM2 heightmaps."""

from __future__ import annotations

import argparse
import json
import sys
from pathlib import Path
from typing import Any

import numpy as np
from PIL import Image, ImageDraw

if __package__ in (None, ""):
    sys.path.insert(0, str(Path(__file__).resolve().parent.parent))

from terrain_extract.dbld_parser import HM2Heightmap, parse_level_bin, scan_levels
from terrain_extract.map_align import audit_blk_fingerprints, load_level_blk_catalog

DEFAULT_WT_DIR = Path(r"D:\steam\steamapps\common\War Thunder")
DEFAULT_MAPS = ["avg_rheinland", "avg_karelia_forest_a", "air_afghan"]
DEFAULT_OUT_DIR = Path(__file__).resolve().parent / "debug"

# Hypsometric color ramp (t in [0, 1]): deep green -> grass -> yellow-ochre -> brown -> rock -> snow
_LAND_STOPS = np.array(
    [
        [0.00, 42, 110, 62],
        [0.20, 96, 152, 74],
        [0.45, 198, 186, 102],
        [0.70, 166, 118, 72],
        [0.88, 136, 128, 124],
        [1.00, 242, 244, 248],
    ],
    dtype=np.float32,
)


def downsample_grid(grid: np.ndarray, target_size: int) -> np.ndarray:
    """Bilinearly downsample a 2D float32 grid to (target_size, target_size)."""
    h, w = grid.shape
    if h == target_size and w == target_size:
        return grid.astype(np.float32, copy=True)
    img = Image.fromarray(grid.astype(np.float32), mode="F")
    resized = img.resize((target_size, target_size), resample=Image.Resampling.BILINEAR)
    return np.asarray(resized, dtype=np.float32)


def _compute_hillshade(elev_north_up: np.ndarray, cell_m: float) -> np.ndarray:
    """Compute simple NW-lit hillshade factor in [0.55, 1.15]."""
    dy, dx = np.gradient(elev_north_up, cell_m, cell_m)
    slope = np.arctan(np.hypot(dx, dy))
    aspect = np.arctan2(-dx, dy)
    azimuth = np.deg2rad(315.0)
    altitude = np.deg2rad(45.0)
    hs = np.sin(altitude) * np.cos(slope) + np.cos(altitude) * np.sin(slope) * np.cos(
        azimuth - aspect
    )
    return np.clip(0.65 + 0.45 * hs, 0.55, 1.15)


def render_elevation_preview(
    elev: np.ndarray,
    cell_m: float,
    water_level_m: float,
    world_min_x: float,
    world_min_z: float,
    world_max_x: float,
    world_max_z: float,
    title: str,
    out_png: Path,
    tank_rect: tuple[float, float, float, float] | None = None,
) -> None:
    """Render a north-up hypsometric + hillshade PNG with water mask and legend."""
    # row 0 in HM2 is world_min_z (south); flip vertically so north is at top
    north_up = np.flipud(elev)
    h, w = north_up.shape

    water_mask = north_up <= water_level_m + 0.05
    land_vals = north_up[~water_mask]
    if land_vals.size > 0:
        vmin = float(np.percentile(land_vals, 1.0))
        vmax = float(np.percentile(land_vals, 99.5))
    else:
        vmin, vmax = float(north_up.min()), float(north_up.max())
    if vmax <= vmin + 1e-3:
        vmax = vmin + 1.0

    t = np.clip((north_up - vmin) / (vmax - vmin), 0.0, 1.0)
    r = np.interp(t, _LAND_STOPS[:, 0], _LAND_STOPS[:, 1])
    g = np.interp(t, _LAND_STOPS[:, 0], _LAND_STOPS[:, 2])
    b = np.interp(t, _LAND_STOPS[:, 0], _LAND_STOPS[:, 3])

    hs = _compute_hillshade(north_up, cell_m)
    rgb = np.stack([r * hs, g * hs, b * hs], axis=-1)

    # Color water pixels distinctly in deep/shallow blue
    if np.any(water_mask):
        depth = np.clip((water_level_m - north_up) / max(10.0, water_level_m - float(north_up.min()) + 1.0), 0.0, 1.0)
        rgb[water_mask, 0] = 28.0 - 16.0 * depth[water_mask]
        rgb[water_mask, 1] = 88.0 - 38.0 * depth[water_mask]
        rgb[water_mask, 2] = 168.0 - 30.0 * depth[water_mask]

    rgb_u8 = np.clip(rgb, 0, 255).astype(np.uint8)
    map_img = Image.fromarray(rgb_u8, mode="RGB")
    if w != 512 or h != 512:
        map_img = map_img.resize((512, 512), resample=Image.Resampling.BILINEAR)

    # Compose canvas with header/footer legend
    canvas = Image.new("RGB", (560, 600), (20, 24, 30))
    canvas.paste(map_img, (24, 48))
    draw = ImageDraw.Draw(canvas)

    # Optional tank combat area rectangle
    if tank_rect is not None:
        tx0, tz0, tx1, tz1 = tank_rect
        px0 = 24 + (tx0 - world_min_x) / (world_max_x - world_min_x) * 512.0
        px1 = 24 + (tx1 - world_min_x) / (world_max_x - world_min_x) * 512.0
        py0 = 48 + (world_max_z - tz1) / (world_max_z - world_min_z) * 512.0
        py1 = 48 + (world_max_z - tz0) / (world_max_z - world_min_z) * 512.0
        draw.rectangle([px0, py0, px1, py1], outline=(255, 64, 64), width=2)

    draw.text((24, 12), title, fill=(240, 244, 248))
    draw.text((24, 28), f"X:[{world_min_x:.0f}, {world_max_x:.0f}]m  Z:[{world_min_z:.0f}, {world_max_z:.0f}]m  Water:{water_level_m:.1f}m", fill=(175, 190, 205))
    draw.text((512, 54), "N ^", fill=(255, 230, 120))

    # Colorbar at bottom
    bar_x0, bar_y0, bar_w, bar_h = 24, 570, 320, 14
    for i in range(bar_w):
        ti = i / (bar_w - 1)
        cr = int(np.interp(ti, _LAND_STOPS[:, 0], _LAND_STOPS[:, 1]))
        cg = int(np.interp(ti, _LAND_STOPS[:, 0], _LAND_STOPS[:, 2]))
        cb = int(np.interp(ti, _LAND_STOPS[:, 0], _LAND_STOPS[:, 3]))
        draw.line([(bar_x0 + i, bar_y0), (bar_x0 + i, bar_y0 + bar_h)], fill=(cr, cg, cb))
    draw.rectangle([bar_x0, bar_y0, bar_x0 + bar_w, bar_y0 + bar_h], outline=(110, 120, 130))
    draw.text((bar_x0 + bar_w + 10, bar_y0 + 1), f"{elev.min():.1f}m .. {elev.max():.1f}m", fill=(220, 228, 235))

    out_png.parent.mkdir(parents=True, exist_ok=True)
    canvas.save(out_png)


def export_map_prototype(
    hm2: HM2Heightmap,
    blk_entry: dict[str, Any] | None,
    grid_size: int,
    out_dir: Path,
) -> dict[str, Any]:
    """Downsample, export .npz + .json metadata, and render preview PNGs."""
    water_level = float(blk_entry["water_level"]) if blk_entry else 0.0
    ds_grid = downsample_grid(hm2.elevations_m, grid_size)
    ds_cell_m = (hm2.world_max_x - hm2.world_ofs_x) / float(grid_size)

    npz_path = out_dir / f"{hm2.map_id}_heightmap.npz"
    meta_path = out_dir / f"{hm2.map_id}_meta.json"
    png_path = out_dir / f"{hm2.map_id}_preview.png"

    np.savez_compressed(npz_path, elevations_m=ds_grid.astype(np.float32))

    tank_rect = None
    if blk_entry and blk_entry.get("tankMapCoord0") and blk_entry.get("tankMapCoord1"):
        t0 = blk_entry["tankMapCoord0"]
        t1 = blk_entry["tankMapCoord1"]
        # Only draw red box if tank area is strictly smaller than HM2 extent
        if (
            abs(t0[0] - hm2.world_ofs_x) > 10
            or abs(t1[0] - hm2.world_max_x) > 10
            or abs(t0[1] - hm2.world_ofs_z) > 10
            or abs(t1[1] - hm2.world_max_z) > 10
        ):
            tank_rect = (t0[0], t0[1], t1[0], t1[1])

    render_elevation_preview(
        ds_grid,
        cell_m=ds_cell_m,
        water_level_m=water_level,
        world_min_x=hm2.world_ofs_x,
        world_min_z=hm2.world_ofs_z,
        world_max_x=hm2.world_max_x,
        world_max_z=hm2.world_max_z,
        title=f"{hm2.map_id} ({hm2.width}x{hm2.height} -> {grid_size}x{grid_size})",
        out_png=png_path,
        tank_rect=tank_rect,
    )

    # Optional tank-area crop for visual 1:1 comparison with minimap webp
    crop_png_path = None
    if tank_rect is not None:
        tx0, tz0, tx1, tz1 = tank_rect
        c0 = max(0, int((tx0 - hm2.world_ofs_x) / hm2.cell_size_m))
        c1 = min(hm2.width, int((tx1 - hm2.world_ofs_x) / hm2.cell_size_m) + 1)
        r0 = max(0, int((tz0 - hm2.world_ofs_z) / hm2.cell_size_m))
        r1 = min(hm2.height, int((tz1 - hm2.world_ofs_z) / hm2.cell_size_m) + 1)
        if c1 > c0 + 16 and r1 > r0 + 16:
            crop_png_path = out_dir / f"{hm2.map_id}_tank_crop.png"
            render_elevation_preview(
                hm2.elevations_m[r0:r1, c0:c1],
                cell_m=hm2.cell_size_m,
                water_level_m=water_level,
                world_min_x=tx0,
                world_min_z=tz0,
                world_max_x=tx1,
                world_max_z=tz1,
                title=f"{hm2.map_id} tankMapCoord crop ({c1-c0}x{r1-r0})",
                out_png=crop_png_path,
                tank_rect=None,
            )

    raw_elev = hm2.elevations_m
    meta: dict[str, Any] = {
        "map_id": hm2.map_id,
        "bin_file": f"{hm2.map_id}.bin",
        "raw_resolution": [hm2.width, hm2.height],
        "export_resolution": [grid_size, grid_size],
        "raw_cell_size_m": hm2.cell_size_m,
        "export_cell_size_m": ds_cell_m,
        "world_min_x": hm2.world_ofs_x,
        "world_min_z": hm2.world_ofs_z,
        "world_max_x": hm2.world_max_x,
        "world_max_z": hm2.world_max_z,
        "raw_min_height_m": round(float(raw_elev.min()), 3),
        "raw_max_height_m": round(float(raw_elev.max()), 3),
        "raw_mean_height_m": round(float(raw_elev.mean()), 3),
        "export_min_height_m": round(float(ds_grid.min()), 3),
        "export_max_height_m": round(float(ds_grid.max()), 3),
        "water_level_m": water_level,
        "hm2_n_blocks": hm2.n_blocks,
        "blk_coords": blk_entry,
        "npz_path": str(npz_path),
        "preview_png_path": str(png_path),
        "tank_crop_png_path": str(crop_png_path) if crop_png_path else None,
    }
    meta_path.write_text(json.dumps(meta, indent=2, ensure_ascii=False), encoding="utf-8")
    return meta


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description="Extract prototype HM2 heightmaps (read-only).")
    parser.add_argument("--wt-dir", type=Path, default=DEFAULT_WT_DIR, help="War Thunder directory")
    parser.add_argument("--maps", nargs="+", default=DEFAULT_MAPS, help="Map stems to extract")
    parser.add_argument("--grid-size", type=int, default=512, help="Downsampled grid size (256 or 512)")
    parser.add_argument("--out-dir", type=Path, default=DEFAULT_OUT_DIR, help="Output debug directory")
    args = parser.parse_args(argv)

    args.out_dir.mkdir(parents=True, exist_ok=True)
    scan_stats = scan_levels(args.wt_dir)
    blk_catalog = load_level_blk_catalog(args.wt_dir, only_existing_bins=True)
    fp_audit = audit_blk_fingerprints(blk_catalog)

    exported: list[dict[str, Any]] = []
    for map_id in args.maps:
        bin_path = args.wt_dir / "levels" / f"{map_id}.bin"
        if not bin_path.is_file():
            raise FileNotFoundError(f"Level binary not found: {bin_path}")
        summary, hm2 = parse_level_bin(bin_path)
        if hm2 is None:
            raise RuntimeError(f"{bin_path.name} does not contain \\x00HM2 chunk")
        meta = export_map_prototype(hm2, blk_catalog.get(map_id.lower()), args.grid_size, args.out_dir)
        meta["dbld_version"] = f"{summary.magic}{summary.version}"
        meta["ever"] = summary.ever
        exported.append(meta)
        print(
            f"[OK] {map_id}: raw={hm2.width}x{hm2.height}@{hm2.cell_size_m}m "
            f"elev=[{meta['raw_min_height_m']}, {meta['raw_max_height_m']}]m "
            f"mean={meta['raw_mean_height_m']}m -> {meta['preview_png_path']}"
        )

    summary_out = {
        "scan_stats": scan_stats,
        "blk_fingerprint_audit": fp_audit,
        "exported_maps": exported,
    }
    summary_path = args.out_dir / "prototype_summary.json"
    summary_path.write_text(json.dumps(summary_out, indent=2, ensure_ascii=False), encoding="utf-8")
    print(f"[DONE] Summary saved to {summary_path}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
