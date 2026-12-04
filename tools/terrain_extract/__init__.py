"""Offline War Thunder Dagor terrain heightmap extractor and query prototype."""

from .dbld_parser import HM2Heightmap, LevelSummary, parse_level_bin, scan_levels
from .map_align import (
    load_level_blk_catalog,
    match_level_from_map_info,
    normalized_to_world,
    world_to_normalized,
)
from .query import query_elevation, query_elevation_normalized

__all__ = [
    "HM2Heightmap",
    "LevelSummary",
    "load_level_blk_catalog",
    "match_level_from_map_info",
    "normalized_to_world",
    "parse_level_bin",
    "query_elevation",
    "query_elevation_normalized",
    "scan_levels",
]
