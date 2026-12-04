"""8111 map_info.json coordinate alignment and level/*.bin matching via aces.vromfs.bin."""

from __future__ import annotations

import sys
from pathlib import Path
from typing import Any

_MISSILE_SIM_DIR = Path(__file__).resolve().parent.parent / "missile_sim"
if str(_MISSILE_SIM_DIR) not in sys.path:
    sys.path.insert(0, str(_MISSILE_SIM_DIR))

from vromfs_loader import ReadOnlyVromfsArchive  # noqa: E402


def _pair(val: Any) -> list[float] | None:
    if isinstance(val, (list, tuple)) and len(val) >= 2:
        try:
            return [float(val[0]), float(val[1])]
        except (TypeError, ValueError):
            return None
    return None


def _scalar_float(val: Any, default: float | None = None) -> float | None:
    if isinstance(val, (list, tuple)) and val:
        val = val[-1]
    if val is None:
        return default
    try:
        return float(val)
    except (TypeError, ValueError):
        return default


def normalized_to_world(nx: float, ny: float, map_info: dict[str, Any]) -> tuple[float, float]:
    """Convert 8111 normalized minimap coords (nx, ny in [0,1]) to world (X, Z) meters.

    In War Thunder 8111 minimap space:
      - nx = 0 -> map_min[0] (west), nx = 1 -> map_max[0] (east)
      - ny = 0 -> map_max[1] (north/top), ny = 1 -> map_min[1] (south/bottom)
    """
    mmin = _pair(map_info.get("map_min"))
    mmax = _pair(map_info.get("map_max"))
    if mmin is None or mmax is None:
        raise ValueError("map_info missing valid map_min / map_max")
    wx = mmin[0] + float(nx) * (mmax[0] - mmin[0])
    wz = mmax[1] - float(ny) * (mmax[1] - mmin[1])
    return wx, wz


def world_to_normalized(world_x: float, world_z: float, map_info: dict[str, Any]) -> tuple[float, float]:
    """Convert world (X, Z) meters to 8111 normalized minimap coords (nx, ny)."""
    mmin = _pair(map_info.get("map_min"))
    mmax = _pair(map_info.get("map_max"))
    if mmin is None or mmax is None:
        raise ValueError("map_info missing valid map_min / map_max")
    dx = mmax[0] - mmin[0]
    dz = mmax[1] - mmin[1]
    if abs(dx) < 1e-6 or abs(dz) < 1e-6:
        raise ValueError("Degenerate map_min / map_max bounds")
    nx = (float(world_x) - mmin[0]) / dx
    ny = (mmax[1] - float(world_z)) / dz
    return nx, ny


def load_level_blk_catalog(wt_dir: Path, only_existing_bins: bool = True) -> dict[str, dict[str, Any]]:
    """Load levels/*.blk metadata from aces.vromfs.bin (read-only)."""
    vrom_path = wt_dir / "aces.vromfs.bin"
    arch = ReadOnlyVromfsArchive(vrom_path)
    levels_dir = wt_dir / "levels"
    existing_stems = {p.stem.lower() for p in levels_dir.glob("*.bin")} if only_existing_bins else None

    catalog: dict[str, dict[str, Any]] = {}
    for rel_path, blob in arch.iter_prefix("levels/", ".blk"):
        stem = Path(rel_path).stem.lower()
        if existing_stems is not None and stem not in existing_stems:
            continue
        try:
            obj = arch.parse_blk_bytes(blob)
        except Exception:
            continue
        if not isinstance(obj, dict):
            continue

        entry: dict[str, Any] = {
            "map_id": stem,
            "blk_path": rel_path,
            "bin_file": f"{stem}.bin",
            "mapCoord0": _pair(obj.get("mapCoord0")),
            "mapCoord1": _pair(obj.get("mapCoord1")),
            "tankMapCoord0": _pair(obj.get("tankMapCoord0")),
            "tankMapCoord1": _pair(obj.get("tankMapCoord1")),
            "gridSteps": _pair(obj.get("gridSteps")),
            "gridZeroPoint": _pair(obj.get("gridZeroPoint")),
            "tankGridSteps": _pair(obj.get("tankGridSteps")),
            "tankGridZeroPoint": _pair(obj.get("tankGridZeroPoint")),
            "tankGridSize": _pair(obj.get("tankGridSize")),
            "water_level": _scalar_float(obj.get("water_level"), 0.0),
            "average_ground_level": _scalar_float(obj.get("average_ground_level"), None),
            "customLevelMap": obj.get("customLevelMap") if isinstance(obj.get("customLevelMap"), str) else None,
            "customLevelTankMap": obj.get("customLevelTankMap") if isinstance(obj.get("customLevelTankMap"), str) else None,
        }
        catalog[stem] = entry
    return catalog


def _close_pair(a: list[float] | None, b: list[float] | None, tol: float = 2.0) -> bool:
    if a is None or b is None:
        return False
    return abs(a[0] - b[0]) <= tol and abs(a[1] - b[1]) <= tol


def match_level_from_map_info(
    map_info: dict[str, Any],
    catalog: dict[str, dict[str, Any]],
) -> list[dict[str, Any]]:
    """Match an 8111 map_info.json payload to candidate levels/*.bin entries."""
    mmin = _pair(map_info.get("map_min"))
    mmax = _pair(map_info.get("map_max"))
    gsize = _pair(map_info.get("grid_size"))
    gsteps = _pair(map_info.get("grid_steps"))
    gzero = _pair(map_info.get("grid_zero"))

    if mmin is None or mmax is None:
        return []

    hits: list[dict[str, Any]] = []
    for map_id, entry in catalog.items():
        # Check tankMapCoord0/1 (ground battles) and mapCoord0/1 (air/naval/full)
        mode = None
        score = 0
        if _close_pair(mmin, entry.get("tankMapCoord0")) and _close_pair(mmax, entry.get("tankMapCoord1")):
            mode = "tank"
            score = 10
            if _close_pair(gsize, entry.get("tankGridSize")):
                score += 4
            if _close_pair(gsteps, entry.get("tankGridSteps")):
                score += 2
            if _close_pair(gzero, entry.get("tankGridZeroPoint")):
                score += 2
        elif _close_pair(mmin, entry.get("mapCoord0")) and _close_pair(mmax, entry.get("mapCoord1")):
            mode = "air"
            score = 10
            if _close_pair(gsteps, entry.get("gridSteps")):
                score += 2
            if _close_pair(gzero, entry.get("gridZeroPoint")):
                score += 2

        if mode is not None:
            hits.append(
                {
                    "map_id": map_id,
                    "bin_file": entry["bin_file"],
                    "mode": mode,
                    "score": score,
                }
            )

    hits.sort(key=lambda x: (-x["score"], x["map_id"]))
    return hits


def audit_blk_fingerprints(catalog: dict[str, dict[str, Any]]) -> dict[str, Any]:
    """Audit how many levels share identical (coord0, coord1) fingerprints."""
    tank_groups: dict[tuple[float, ...], list[str]] = {}
    air_groups: dict[tuple[float, ...], list[str]] = {}

    for map_id, e in catalog.items():
        if e["tankMapCoord0"] and e["tankMapCoord1"]:
            key = (
                round(e["tankMapCoord0"][0], 1),
                round(e["tankMapCoord0"][1], 1),
                round(e["tankMapCoord1"][0], 1),
                round(e["tankMapCoord1"][1], 1),
            )
            tank_groups.setdefault(key, []).append(map_id)
        if e["mapCoord0"] and e["mapCoord1"]:
            key = (
                round(e["mapCoord0"][0], 1),
                round(e["mapCoord0"][1], 1),
                round(e["mapCoord1"][0], 1),
                round(e["mapCoord1"][1], 1),
            )
            air_groups.setdefault(key, []).append(map_id)

    tank_collisions = {str(k): v for k, v in tank_groups.items() if len(v) > 1}
    air_collisions = {str(k): v for k, v in air_groups.items() if len(v) > 1}
    return {
        "catalog_count": len(catalog),
        "tank_bounds_count": sum(len(v) for v in tank_groups.values()),
        "tank_unique_keys": len(tank_groups),
        "tank_collision_groups": len(tank_collisions),
        "tank_collision_samples": dict(list(tank_collisions.items())[:5]),
        "air_bounds_count": sum(len(v) for v in air_groups.values()),
        "air_unique_keys": len(air_groups),
        "air_collision_groups": len(air_collisions),
        "air_collision_samples": dict(list(air_collisions.items())[:5]),
    }
