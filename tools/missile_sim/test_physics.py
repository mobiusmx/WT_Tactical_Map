"""Unit tests for ISA atmosphere, drag curve, 1D integrator, and 24-sector symmetry."""

from __future__ import annotations

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from tools.missile_sim.extract import MissileSpec
from tools.missile_sim.physics import (
    compute_24_sector_envelope,
    drag_coeff,
    isa_atmosphere,
)


def _sample_spec() -> MissileSpec:
    return MissileSpec(
        missile_id="test_amraam",
        blk_path="gamedata/weapons/rocketguns/us_aim_120a.blk",
        name_en="AIM-120A",
        name_zh="AIM-120A",
        guidance_type="ARH",
        all_aspect=True,
        has_irccm=False,
        irccm_type=None,
        has_dl=True,
        has_iog=True,
        loft_enabled=True,
        mass_kg=156.49,
        mass_end_kg=140.34,
        mass_end1_kg=109.77,
        force0_n=26687.5,
        time_fire0_s=1.4,
        force1_n=13346.5,
        time_fire1_s=5.3,
        fire_delay_s=0.0,
        caliber_m=0.1778,
        length_m=3.66,
        cx_k=1.225,
        drag_cx=0.018,
        wing_area_mult=1.745,
        fins_aoa_hor=0.45,
        cy_max_aoa=1.3,
        load_factor_max_g=35.0,
        req_accel_max_g=35.0,
        time_life_s=80.0,
        end_speed_mps=2000.0,
        mach_max=4.0,
        distance_max_m=80000.0,
        range_max_card_m=80000.0,
        arm_distance_m=0.0,
        fuse_delay_dist_m=0.4,
        control_delay_s=0.5,
        seeker_lock_rear_m=16000.0,
        seeker_lock_all_aspect_m=16000.0,
        seeker_lock_ab_m=0.0,
        seeker_max_range_m=25000.0,
        fov_deg=0.0,
        gimbal_limit_deg=55.0,
        track_rate_deg_s=60.0,
    )


class PhysicsTest(unittest.TestCase):
    def test_isa_standard_values(self) -> None:
        rho0, a0, t0 = isa_atmosphere(0)
        self.assertAlmostEqual(rho0, 1.225, delta=0.002)
        self.assertAlmostEqual(a0, 340.29, delta=0.3)
        self.assertAlmostEqual(t0, 288.15, delta=0.01)

        rho6, a6, _ = isa_atmosphere(6000)
        self.assertAlmostEqual(rho6, 0.6601, delta=0.003)
        self.assertAlmostEqual(a6, 316.45, delta=0.5)

        rho12, a12, t12 = isa_atmosphere(12000)
        self.assertAlmostEqual(rho12, 0.3119, delta=0.003)
        self.assertAlmostEqual(a12, 295.07, delta=0.5)
        self.assertAlmostEqual(t12, 216.65, delta=0.01)

    def test_transonic_drag_peak(self) -> None:
        cd_sub = drag_coeff(1.0, 0.75)
        cd_trans = drag_coeff(1.0, 1.10)
        cd_sup = drag_coeff(1.0, 2.50)
        self.assertGreater(cd_trans, cd_sub * 2.0)
        self.assertGreater(cd_trans, cd_sup)

    def test_24_sector_symmetry_and_altitude_scaling(self) -> None:
        spec = _sample_spec()
        env_sl = compute_24_sector_envelope(spec, 0, 0.9)
        env_hi = compute_24_sector_envelope(spec, 6000, 1.1)

        self.assertEqual(len(env_sl["sectors"]), 24)
        self.assertEqual(len(env_hi["sectors"]), 24)

        by_ang = {s["angle_deg"]: s for s in env_sl["sectors"]}
        self.assertEqual(by_ang[90]["r_max_m"], by_ang[270]["r_max_m"])
        self.assertEqual(by_ang[15]["r_max_m"], by_ang[345]["r_max_m"])
        self.assertEqual(by_ang[45]["r_nez_m"], by_ang[315]["r_nez_m"])

        for s in env_sl["sectors"] + env_hi["sectors"]:
            self.assertGreater(s["r_min_m"], 0.0)
            self.assertLessEqual(s["r_min_m"], s["r_nez_m"])
            self.assertLessEqual(s["r_nez_m"], s["r_max_m"])

        # Higher altitude & higher launch speed must yield larger head-on range
        hi_by_ang = {s["angle_deg"]: s for s in env_hi["sectors"]}
        self.assertGreater(hi_by_ang[0]["r_max_m"], by_ang[0]["r_max_m"])
        self.assertGreater(by_ang[0]["r_max_m"], by_ang[180]["r_max_m"])
        # Sea-level M0.9 AMRAAM should be in realistic 18..32km range (not 60km float)
        self.assertGreaterEqual(by_ang[0]["r_max_m"], 18000.0)
        self.assertLessEqual(by_ang[0]["r_max_m"], 32000.0)

    def test_ir_aspect_seeker_no_beam_inversion(self) -> None:
        base = _sample_spec()
        ir_all = MissileSpec(
            **{
                **base.__dict__,
                "missile_id": "test_aim9m",
                "guidance_type": "IR",
                "mass_kg": 84.46,
                "mass_end_kg": 57.06,
                "mass_end1_kg": 57.06,
                "force0_n": 10800.0,
                "time_fire0_s": 5.3,
                "force1_n": 0.0,
                "time_fire1_s": 0.0,
                "caliber_m": 0.127,
                "length_m": 2.85,
                "cx_k": 3.4,
                "wing_area_mult": 1.4,
                "time_life_s": 60.0,
                "distance_max_m": 18000.0,
                "range_max_card_m": 18000.0,
                "seeker_lock_rear_m": 11000.0,
                "seeker_lock_all_aspect_m": 3000.0,
                "seeker_max_range_m": 11000.0,
            }
        )
        env = compute_24_sector_envelope(ir_all, 0, 0.9)
        by = {s["angle_deg"]: s for s in env["sectors"]}
        self.assertGreaterEqual(by[0]["r_max_m"], 3500.0)
        self.assertLessEqual(by[0]["r_max_m"], 6000.0)
        self.assertLessEqual(by[90]["r_max_m"], by[0]["r_max_m"])

        ir_rear = MissileSpec(
            **{
                **ir_all.__dict__,
                "missile_id": "test_aim9j",
                "all_aspect": False,
                "seeker_lock_rear_m": 5500.0,
                "seeker_lock_all_aspect_m": 0.0,
            }
        )
        env_r = compute_24_sector_envelope(ir_rear, 0, 0.9)
        by_r = {s["angle_deg"]: s for s in env_r["sectors"]}
        self.assertLessEqual(by_r[0]["r_max_m"], 2000.0)


if __name__ == "__main__":
    unittest.main()
