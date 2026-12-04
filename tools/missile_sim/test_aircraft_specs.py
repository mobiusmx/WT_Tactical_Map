"""Unit tests for aircraft tactical specs extraction helpers."""

from __future__ import annotations

import math
import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from tools.missile_sim.extract_aircraft import (
    _extract_fm_metrics,
    economic_rank_to_br,
)


class AircraftSpecsTest(unittest.TestCase):
    def test_economic_rank_to_br(self) -> None:
        cases = {
            0: 1.0,
            1: 1.3,
            2: 1.7,
            3: 2.0,
            32: 11.7,
            33: 12.0,
            34: 12.3,
            39: 14.0,
        }
        for rank, expected in cases.items():
            self.assertEqual(economic_rank_to_br(rank), expected)
        self.assertIsNone(economic_rank_to_br(None))

    def test_modern_and_legacy_fm_metrics(self) -> None:
        modern_fm = {
            "Mass": {"EmptyMass": 9031.0, "MaxFuelMass0": 6398.0, "OilMass": 30.0, "Takeoff": 16900.0},
            "Aerodynamics": {
                "WingPlane": {
                    "Areas": {"LeftIn": 3.65, "LeftMid": 4.65, "LeftOut": 5.65, "RightIn": 3.65, "RightMid": 4.65, "RightOut": 5.65},
                    "Strength": {"CritOverload": [-400000.0, 770000.0], "VNE": 1555.0},
                    "FlapsPolar0": {"ClCritHigh": 1.22},
                }
            },
        }
        m_mod = _extract_fm_metrics(modern_fm, {}, "fixed_wing", "fighter", {"type_jet_fighter": True})
        self.assertAlmostEqual(m_mod["wing_area_m2"], 27.9, places=1)
        self.assertGreater(m_mod["max_g_pos"], 8.0)
        self.assertGreater(m_mod["stall_speed_kmh"], 150.0)
        self.assertGreater(m_mod["ref_turn_radius_m"], 500.0)
        self.assertFalse(any(math.isnan(v) or math.isinf(v) for v in m_mod.values()))

        legacy_fm = {
            "Mass": {"EmptyMass": 13990.0, "MaxFuelMass0": 7714.0, "OilMass": 35.0, "Takeoff": 24000.0, "WingCritOverload": [-400000.0, 1105000.0]},
            "Areas": {"WingLeftIn": 8.2, "WingLeftMid": 8.2, "WingLeftOut": 8.2, "WingRightIn": 8.2, "WingRightMid": 8.2, "WingRightOut": 8.2},
            "Aerodynamics": {"NoFlaps": {"ClCritHigh": 1.18}},
        }
        m_leg = _extract_fm_metrics(legacy_fm, {}, "fixed_wing", "fighter", {"type_jet_fighter": True})
        self.assertAlmostEqual(m_leg["wing_area_m2"], 49.2, places=1)
        self.assertGreater(m_leg["max_g_pos"], 8.0)
        self.assertGreater(m_leg["stall_speed_kmh"], 150.0)
        self.assertFalse(any(math.isnan(v) or math.isinf(v) for v in m_leg.values()))


if __name__ == "__main__":
    unittest.main()
