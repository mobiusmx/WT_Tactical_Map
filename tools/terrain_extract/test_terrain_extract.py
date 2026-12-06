"""Unit tests for terrain_extract prototype, bilinear query, and 8111 alignment."""

from __future__ import annotations

import json
import sys
import unittest
from pathlib import Path

import numpy as np

_TOOLS_DIR = Path(__file__).resolve().parent.parent
if str(_TOOLS_DIR) not in sys.path:
    sys.path.insert(0, str(_TOOLS_DIR))

from terrain_extract.dbld_parser import parse_level_bin, parse_level_terrain
from terrain_extract.map_align import (
    load_level_blk_catalog,
    match_level_from_map_info,
    normalized_to_world,
    world_to_normalized,
)
from terrain_extract.map_meta import compute_dhash
from terrain_extract.query import (
    query_elevation,
    query_elevation_from_grid,
    query_elevation_normalized,
    query_hmap_gz,
)

DEFAULT_WT_DIR = Path(r"D:\steam\steamapps\common\War Thunder")
DEBUG_DIR = Path(__file__).resolve().parent / "debug"
TERRAIN_DIR = Path(__file__).resolve().parent.parent.parent / "data" / "terrain"
ROUTES_CFG = Path(r"D:\WT_Tactical_Map\routes\routes_config.json")
MAP_CACHE_DIR = Path(r"D:\WT_Tactical_Map\routes\map_cache")


class TestTerrainExtract(unittest.TestCase):
    def test_bilinear_exact_plane(self) -> None:
        """Bilinear interpolation on an exact linear ramp z = 2*x + 3*z_world + 10."""
        xs = np.linspace(-100.0, 100.0, 11, dtype=np.float32)
        zs = np.linspace(-50.0, 50.0, 11, dtype=np.float32)
        xx, zz = np.meshgrid(xs, zs)
        grid = (2.0 * xx + 3.0 * zz + 10.0).astype(np.float32)

        for wx, wz in [(0.0, 0.0), (-37.5, 12.25), (88.1, -41.7), (-100.0, -50.0), (100.0, 50.0)]:
            got = query_elevation_from_grid(grid, -100.0, -50.0, 100.0, 50.0, wx, wz)
            expected = 2.0 * wx + 3.0 * wz + 10.0
            self.assertAlmostEqual(got, expected, places=3)

    def test_sample_queries_on_3_prototype_maps(self) -> None:
        """Sample center, 4 corners, max/min peaks on all 3 exported prototype maps."""
        for map_id in ("avg_rheinland", "avg_karelia_forest_a", "air_afghan"):
            meta_path = DEBUG_DIR / f"{map_id}_meta.json"
            self.assertTrue(meta_path.is_file(), f"Missing {meta_path}")
            meta = json.loads(meta_path.read_text(encoding="utf-8"))

            x0, z0 = float(meta["world_min_x"]), float(meta["world_min_z"])
            x1, z1 = float(meta["world_max_x"]), float(meta["world_max_z"])
            cx, cz = 0.5 * (x0 + x1), 0.5 * (z0 + z1)

            # Query center and 4 corners
            pts = [
                ("center", cx, cz),
                ("sw", x0, z0),
                ("se", x1, z0),
                ("nw", x0, z1),
                ("ne", x1, z1),
            ]
            for label, wx, wz in pts:
                val = query_elevation(map_id, wx, wz, data_dir=DEBUG_DIR)
                self.assertTrue(np.isfinite(val), f"{map_id} {label} not finite")
                self.assertGreaterEqual(val, meta["raw_min_height_m"] - 1.0)
                self.assertLessEqual(val, meta["raw_max_height_m"] + 1.0)

            # Compare against raw HM2 grid peak and trough locations
            _, hm2 = parse_level_bin(DEFAULT_WT_DIR / "levels" / f"{map_id}.bin")
            assert hm2 is not None
            raw = hm2.elevations_m
            r_max, c_max = np.unravel_index(int(np.argmax(raw)), raw.shape)
            r_min, c_min = np.unravel_index(int(np.argmin(raw)), raw.shape)

            for tag, r, c in [("max_peak", r_max, c_max), ("min_trough", r_min, c_min)]:
                wx = hm2.world_ofs_x + float(c) * hm2.cell_size_m
                wz = hm2.world_ofs_z + float(r) * hm2.cell_size_m
                q_val = query_elevation(map_id, wx, wz, data_dir=DEBUG_DIR)
                raw_val = float(raw[r, c])
                # Downsampled 512x512 grid (8x8 box average on 4096x4096) smooths sharp peaks/narrow canyons
                self.assertLess(
                    abs(q_val - raw_val),
                    max(25.0, (meta["raw_max_height_m"] - meta["raw_min_height_m"]) * 0.10),
                    f"{map_id} {tag}: query={q_val:.2f} vs raw={raw_val:.2f}",
                )

    def test_8111_coord_roundtrip_and_auto_match(self) -> None:
        """Verify 8111 map_info.json coordinate round-trip and automatic .bin matching."""
        catalog = load_level_blk_catalog(DEFAULT_WT_DIR, only_existing_bins=True)
        cfg = json.loads(ROUTES_CFG.read_text(encoding="utf-8"))

        for map_id in ("avg_rheinland", "avg_karelia_forest_a"):
            hint = cfg["maps"][map_id]["physical_hints"][0]
            hits = match_level_from_map_info(hint, catalog)
            self.assertTrue(hits, f"No match for {map_id}")
            self.assertEqual(hits[0]["map_id"], map_id)
            self.assertEqual(hits[0]["mode"], "tank")

            for nx, ny in [(0.0, 0.0), (1.0, 1.0), (0.5, 0.5), (0.25, 0.75)]:
                wx, wz = normalized_to_world(nx, ny, hint)
                rnx, rny = world_to_normalized(wx, wz, hint)
                self.assertAlmostEqual(rnx, nx, places=6)
                self.assertAlmostEqual(rny, ny, places=6)

            center_elev = query_elevation_normalized(map_id, 0.5, 0.5, hint, data_dir=DEBUG_DIR)
            self.assertTrue(np.isfinite(center_elev))

    def test_lmap_vs_hm2_karelia_alignment(self) -> None:
        """Verify lmap rasterization matches HM2 ground truth without axis flip/mirror."""
        import struct
        from terrain_extract.dbld_parser import _read_dbld_blocks
        from terrain_extract.lmap_parser import parse_lmap_to_grid

        bin_path = DEFAULT_WT_DIR / "levels" / "avg_karelia_forest_a.bin"
        _, hm2 = parse_level_bin(bin_path)
        assert hm2 is not None
        _m, _v, _e, blks, _t = _read_dbld_blocks(bin_path)
        lmap = parse_lmap_to_grid("avg_karelia_forest_a", blks[b"lmap"], target_size=512, water_level_m=30.0)

        # Sample interior points inside HM2 region [4096..6144] x [-2048..0]
        errs = []
        for wx in np.linspace(4200.0, 6000.0, 9):
            for wz in np.linspace(-1950.0, -100.0, 9):
                e_hm2 = query_elevation_from_grid(
                    hm2.elevations_m,
                    hm2.world_ofs_x, hm2.world_ofs_z,
                    hm2.world_max_x, hm2.world_max_z,
                    float(wx), float(wz),
                )
                e_lmap = query_elevation_from_grid(
                    lmap.elevations_m,
                    lmap.world_ofs_x, lmap.world_ofs_z,
                    lmap.world_max_x, lmap.world_max_z,
                    float(wx), float(wz),
                )
                errs.append(abs(e_hm2 - e_lmap))
        mean_err = float(np.mean(errs))
        self.assertLess(mean_err, 10.0, f"lmap vs HM2 mean error too high: {mean_err:.2f}m")

    def test_production_terrain_index_and_hmap_gz(self) -> None:
        """Verify 162/162 .hmap.gz integrity, query_hmap_gz consistency, and [0,0,4096,4096] dhash."""
        import gzip
        from PIL import Image

        idx_path = TERRAIN_DIR / "terrain_index.json"
        self.assertTrue(idx_path.is_file(), f"Missing {idx_path}")
        idx = json.loads(idx_path.read_text(encoding="utf-8"))
        self.assertEqual(idx["total_exported"], 162)
        self.assertEqual(idx["failed_count"], 0)
        self.assertEqual(idx["hm2_count"], 94)
        self.assertEqual(idx["lmap_count"], 68)

        by_id = {m["level_id"]: m for m in idx["maps"]}
        for m in idx["maps"]:
            gz_path = TERRAIN_DIR / m["file"]
            self.assertTrue(gz_path.is_file(), f"Missing {gz_path}")

        # Verify byte length on sample maps + full consistency between Phase 1 debug & Phase 2 .hmap.gz
        for mid in ("spain", "ruhr", "avg_netherlands", "avg_rheinland", "air_afghan"):
            m = by_id[mid]
            raw = gzip.decompress((TERRAIN_DIR / m["file"]).read_bytes())
            self.assertEqual(len(raw), int(m["grid_w"]) * int(m["grid_h"]) * 2)
            cx = 0.5 * (m["world_min_x"] + m["world_max_x"])
            cz = 0.5 * (m["world_min_z"] + m["world_max_z"])
            e_prod = query_hmap_gz(mid, cx, cz, terrain_dir=TERRAIN_DIR)
            self.assertTrue(np.isfinite(e_prod))
            self.assertGreaterEqual(e_prod, m["min_h_m"] - 0.5)
            self.assertLessEqual(e_prod, m["max_h_m"] + 0.5)
            if mid == "avg_rheinland":
                e_dbg = query_elevation(mid, cx, cz, data_dir=DEBUG_DIR)
                self.assertLess(abs(e_prod - e_dbg), 1.0, f"{mid} prod={e_prod:.2f} vs dbg={e_dbg:.2f}")
            elif mid == "air_afghan":
                # Production is 1024x1024 while debug prototype is 512x512 on a 131km mountain map
                e_dbg = query_elevation(mid, cx, cz, data_dir=DEBUG_DIR)
                self.assertLess(abs(e_prod - e_dbg), 80.0, f"{mid} prod={e_prod:.2f} vs dbg={e_dbg:.2f}")

        # Verify [0,0,4096,4096] collision group dhash disambiguation against live map_cache webps
        coll = [m for m in idx["maps"] if m.get("tankMapCoord") == [[0.0, 0.0], [4096.0, 4096.0]]]
        self.assertGreaterEqual(len(coll), 20)
        self.assertGreaterEqual(idx["disambiguation_0_4096"]["min_pairwise_hamming_bits"], 5)

        for m in coll:
            wp = MAP_CACHE_DIR / f"{m['level_id']}.webp"
            if not wp.is_file() or not m.get("minimap_dhash"):
                continue
            dh = int(compute_dhash(Image.open(wp)), 16)
            best = min(
                coll,
                key=lambda cand: (dh ^ int(cand["minimap_dhash"], 16)).bit_count()
                if cand.get("minimap_dhash")
                else 99,
            )
            self.assertEqual(best["level_id"], m["level_id"])


class CanopyExtractionTests(unittest.TestCase):
    def test_classify_vegetation_asset(self) -> None:
        from terrain_extract.canopy_parser import classify_vegetation_asset

        self.assertEqual(classify_vegetation_asset("tree_pine_large_a"), ("conifer", 22.0))
        self.assertEqual(classify_vegetation_asset("tree_spruce_lush_d"), ("conifer", 22.0))
        self.assertEqual(classify_vegetation_asset("liveoak_03_rendinst"), ("broadleaf", 15.0))
        self.assertEqual(classify_vegetation_asset("pcf_palm_i"), ("palm", 13.0))
        self.assertEqual(classify_vegetation_asset("haloxylon_bush_c"), ("bush", 3.5))
        # Non-tree props, stumps, branches, rocks, buildings MUST be 0m
        for non_tree in (
            "karelia_stone_small_a",
            "tree_burnt_stump_a",
            "birch_branch_dry_c",
            "ussr_village_house_b",
            "africa_cliff_a",
            "wood_fence_a",
        ):
            self.assertEqual(classify_vegetation_asset(non_tree), ("", 0.0), non_tree)

    def test_hier_bitmap_sampling_with_sweep_exclusion(self) -> None:
        import struct
        from terrain_extract.canopy_parser import _sample_hier_bitmap_grid

        # Build minimal RoHugeHierBitMap2d<4, 3>: 1x1 L1 block (128x128 bits), L1[0]=1 (all ones)
        bm_all_ones = struct.pack("<4I", 1, 1, 16, 0) + struct.pack("<I", 1)
        cov = _sample_hier_bitmap_grid(
            bm_all_ones,
            0.0, 0.0, 1000.0, 1000.0,
            0.0, 0.0, 1000.0, 1000.0,
            8, 8,
        )
        self.assertAlmostEqual(float(cov.min()), 1.0, places=4)
        self.assertAlmostEqual(float(cov.max()), 1.0, places=4)

        # Build 1x1 L1 block where L1[0]=0 (all zeros)
        bm_all_zero = struct.pack("<4I", 1, 1, 16, 0) + struct.pack("<I", 0)
        cov0 = _sample_hier_bitmap_grid(
            bm_all_zero,
            0.0, 0.0, 1000.0, 1000.0,
            0.0, 0.0, 1000.0, 1000.0,
            8, 8,
        )
        self.assertEqual(float(cov0.max()), 0.0)


if __name__ == "__main__":
    unittest.main()
