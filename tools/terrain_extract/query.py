"""O(1) bilinear terrain elevation query prototype."""

from __future__ import annotations

import gzip
import json
from pathlib import Path
from typing import Any

import numpy as np

from .map_align import normalized_to_world

_DEFAULT_DATA_DIR = Path(__file__).resolve().parent / "debug"
_DEFAULT_TERRAIN_DIR = Path(__file__).resolve().parent.parent.parent / "data" / "terrain"
_CACHE: dict[tuple[str, str], tuple[np.ndarray, dict[str, Any]]] = {}
_HMAP_INDEX_CACHE: dict[str, dict[str, dict[str, Any]]] = {}
_HMAP_GRID_CACHE: dict[tuple[str, str], tuple[np.ndarray, dict[str, Any]]] = {}


def _load_map_grid(map_id: str, data_dir: Path | None = None) -> tuple[np.ndarray, dict[str, Any]]:
    base = Path(data_dir) if data_dir is not None else _DEFAULT_DATA_DIR
    key = (str(base.resolve()), map_id.lower())
    if key in _CACHE:
        return _CACHE[key]

    npz_path = base / f"{map_id}_heightmap.npz"
    meta_path = base / f"{map_id}_meta.json"
    if not npz_path.is_file() or not meta_path.is_file():
        raise FileNotFoundError(f"Heightmap prototype files not found for {map_id!r} in {base}")

    meta = json.loads(meta_path.read_text(encoding="utf-8"))
    with np.load(npz_path) as zf:
        grid = zf["elevations_m"].astype(np.float32, copy=False)

    _CACHE[key] = (grid, meta)
    return grid, meta


def query_elevation_from_grid(
    grid: np.ndarray,
    world_min_x: float,
    world_min_z: float,
    world_max_x: float,
    world_max_z: float,
    world_x: float,
    world_z: float,
) -> float:
    """O(1) bilinear interpolation on a (H, W) grid where row 0=world_min_z, col 0=world_min_x."""
    h, w = grid.shape
    span_x = world_max_x - world_min_x
    span_z = world_max_z - world_min_z
    if span_x <= 0.0 or span_z <= 0.0:
        raise ValueError("Invalid world bounds")

    u = (float(world_x) - world_min_x) / span_x * (w - 1)
    v = (float(world_z) - world_min_z) / span_z * (h - 1)

    u = max(0.0, min(float(w - 1), u))
    v = max(0.0, min(float(h - 1), v))

    x0 = int(u)
    z0 = int(v)
    x1 = min(x0 + 1, w - 1)
    z1 = min(z0 + 1, h - 1)

    fx = u - x0
    fz = v - z0

    e00 = float(grid[z0, x0])
    e10 = float(grid[z0, x1])
    e01 = float(grid[z1, x0])
    e11 = float(grid[z1, x1])

    e0 = e00 + (e10 - e00) * fx
    e1 = e01 + (e11 - e01) * fx
    return float(e0 + (e1 - e0) * fz)


def query_elevation(
    map_id: str,
    world_x: float,
    world_z: float,
    data_dir: Path | None = None,
) -> float:
    """Query ground elevation (meters) at (world_x, world_z) via O(1) bilinear interpolation."""
    grid, meta = _load_map_grid(map_id, data_dir=data_dir)
    return query_elevation_from_grid(
        grid,
        world_min_x=float(meta["world_min_x"]),
        world_min_z=float(meta["world_min_z"]),
        world_max_x=float(meta["world_max_x"]),
        world_max_z=float(meta["world_max_z"]),
        world_x=world_x,
        world_z=world_z,
    )


def query_elevation_normalized(
    map_id: str,
    nx: float,
    ny: float,
    map_info: dict[str, Any],
    data_dir: Path | None = None,
) -> float:
    """Query ground elevation (meters) at 8111 normalized minimap coords (nx, ny)."""
    wx, wz = normalized_to_world(nx, ny, map_info)
    return query_elevation(map_id, wx, wz, data_dir=data_dir)


def _load_hmap_gz(level_id: str, terrain_dir: Path | None = None) -> tuple[np.ndarray, dict[str, Any]]:
    base = Path(terrain_dir) if terrain_dir is not None else _DEFAULT_TERRAIN_DIR
    base_key = str(base.resolve())
    lid = level_id.lower()
    if (base_key, lid) in _HMAP_GRID_CACHE:
        return _HMAP_GRID_CACHE[(base_key, lid)]

    if base_key not in _HMAP_INDEX_CACHE:
        idx_path = base / "terrain_index.json"
        raw_idx = json.loads(idx_path.read_text(encoding="utf-8"))
        _HMAP_INDEX_CACHE[base_key] = {m["level_id"].lower(): m for m in raw_idx["maps"]}

    meta = _HMAP_INDEX_CACHE[base_key][lid]
    gz_path = base / meta["file"]
    raw_bytes = gzip.decompress(gz_path.read_bytes())
    w = int(meta["grid_w"])
    h = int(meta["grid_h"])
    u16 = np.frombuffer(raw_bytes, dtype="<u2").reshape(h, w)
    min_h = float(meta["min_h_m"])
    max_h = float(meta["max_h_m"])
    elev = (min_h + (u16.astype(np.float32) / 65535.0) * (max_h - min_h)).astype(np.float32)
    _HMAP_GRID_CACHE[(base_key, lid)] = (elev, meta)
    return elev, meta


def query_hmap_gz(
    level_id: str,
    world_x: float,
    world_z: float,
    terrain_dir: Path | None = None,
) -> float:
    """Query ground elevation (meters) from production <level_id>.hmap.gz (row 0 = world_max_z north)."""
    grid, meta = _load_hmap_gz(level_id, terrain_dir=terrain_dir)
    h, w = grid.shape
    min_x = float(meta["world_min_x"])
    max_x = float(meta["world_max_x"])
    min_z = float(meta["world_min_z"])
    max_z = float(meta["world_max_z"])
    span_x = max_x - min_x
    span_z = max_z - min_z

    u = max(0.0, min(float(w - 1), (float(world_x) - min_x) / span_x * (w - 1)))
    # row 0 = world_max_z (north), row h-1 = world_min_z (south)
    v = max(0.0, min(float(h - 1), (max_z - float(world_z)) / span_z * (h - 1)))

    x0 = int(u)
    y0 = int(v)
    x1 = min(x0 + 1, w - 1)
    y1 = min(y0 + 1, h - 1)
    fx = u - x0
    fy = v - y0

    e00 = float(grid[y0, x0])
    e10 = float(grid[y0, x1])
    e01 = float(grid[y1, x0])
    e11 = float(grid[y1, x1])
    e0 = e00 + (e10 - e00) * fx
    e1 = e01 + (e11 - e01) * fx
    return float(e0 + (e1 - e0) * fy)
