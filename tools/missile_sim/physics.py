"""ISA atmosphere, 0.1s RK2 1D trajectory integrator, and 24-sector envelope solver."""

from __future__ import annotations

import math
from dataclasses import dataclass
from typing import Any

from .extract import MissileSpec

ALTITUDES_M = [0, 3000, 6000, 9000, 12000]
LAUNCH_MACHS = [0.85, 0.9, 1.1, 1.15]
SECTORS_DEG = list(range(0, 360, 15))  # 0, 15, ..., 345 (24 sectors)

# ISA constants
_G0 = 9.80665
_R_AIR = 287.05287
_GAMMA = 1.4
_T0 = 288.15
_P0 = 101325.0
_LAPSE = 0.0065
_T11 = _T0 - _LAPSE * 11000.0  # 216.65 K
_P11 = _P0 * (_T11 / _T0) ** (_G0 / (_LAPSE * _R_AIR))

# Calibrated slender missile wave/transonic zero-lift drag curve Cx0(Mach)
_MACH_DRAG_CURVE = (
    (0.00, 0.24),
    (0.75, 0.26),
    (0.88, 0.36),
    (0.98, 0.58),
    (1.08, 0.78),
    (1.20, 0.74),
    (1.35, 0.65),
    (1.60, 0.54),
    (2.00, 0.44),
    (2.60, 0.35),
    (3.50, 0.28),
    (5.00, 0.23),
    (6.50, 0.21),
)


def isa_atmosphere(alt_m: float) -> tuple[float, float, float]:
    """Return (rho_kg_m3, speed_of_sound_mps, temp_k) for 0..20km ISA."""
    h = max(0.0, min(20000.0, float(alt_m)))
    if h <= 11000.0:
        t = _T0 - _LAPSE * h
        p = _P0 * (t / _T0) ** (_G0 / (_LAPSE * _R_AIR))
    else:
        t = _T11
        p = _P11 * math.exp(-_G0 * (h - 11000.0) / (_R_AIR * t))
    rho = p / (_R_AIR * t)
    a = math.sqrt(_GAMMA * _R_AIR * t)
    return rho, a, t


def base_drag_cx0(mach: float) -> float:
    """Piecewise-linear transonic/supersonic base drag curve Cx0(Mach)."""
    m = max(0.0, float(mach))
    if m <= _MACH_DRAG_CURVE[0][0]:
        return _MACH_DRAG_CURVE[0][1]
    for i in range(1, len(_MACH_DRAG_CURVE)):
        m0, c0 = _MACH_DRAG_CURVE[i - 1]
        m1, c1 = _MACH_DRAG_CURVE[i]
        if m <= m1:
            frac = (m - m0) / (m1 - m0)
            return c0 + frac * (c1 - c0)
    return _MACH_DRAG_CURVE[-1][1]


def drag_coeff(cx_k: float, mach: float) -> float:
    """Total zero-lift drag coefficient Cd(M) = CxK * Cx0(M)."""
    return max(0.05, float(cx_k)) * base_drag_cx0(mach)


@dataclass
class TrajectoryPoint:
    t_s: float
    x_m: float
    v_mps: float


def _thrust_and_mass(spec: MissileSpec, t: float) -> tuple[float, float]:
    t_delay = max(0.0, spec.fire_delay_s)
    t0 = max(0.0, spec.time_fire0_s)
    t1 = max(0.0, spec.time_fire1_s)

    if t < t_delay:
        return 0.0, spec.mass_kg
    t_burn = t - t_delay
    if t0 > 0.0 and t_burn < t0:
        frac = t_burn / t0
        m = spec.mass_kg + frac * (spec.mass_end_kg - spec.mass_kg)
        return spec.force0_n, max(1.0, m)
    t_burn1 = t_burn - t0
    if t1 > 0.0 and t_burn1 < t1:
        frac = t_burn1 / t1
        m = spec.mass_end_kg + frac * (spec.mass_end1_kg - spec.mass_end_kg)
        return spec.force1_n, max(1.0, m)
    return 0.0, max(1.0, spec.mass_end1_kg)


def simulate_trajectory_1d(
    spec: MissileSpec,
    alt_m: float,
    launch_mach: float,
    dt: float = 0.1,
) -> dict[str, Any]:
    """Integrate 1D missile flight at fixed altitude with 0.1s RK2 steps."""
    rho, a, _ = isa_atmosphere(alt_m)
    area = math.pi * (max(0.02, spec.caliber_m) * 0.5) ** 2
    length_eff = spec.length_m if spec.length_m > 0.0 else max(1.5, spec.caliber_m * 18.0)
    s_lift = area * max(0.5, spec.wing_area_mult) + 0.12 * spec.caliber_m * length_eff

    v = max(50.0, launch_mach * a)
    x = 0.0
    t = 0.0

    t_total_burn = max(0.0, spec.fire_delay_s) + max(0.0, spec.time_fire0_s) + max(0.0, spec.time_fire1_s)
    t_limit = spec.time_life_s if spec.time_life_s > 0.0 else 60.0
    t_limit = min(t_limit, 120.0)
    v_min_eff = max(300.0, 0.92 * a)
    v_cap = spec.end_speed_mps if spec.end_speed_mps > 0.0 else 3000.0
    x_cap = spec.distance_max_m if spec.distance_max_m > 0.0 else 250000.0
    g_max = spec.load_factor_max_g if spec.load_factor_max_g > 0.0 else 30.0

    points: list[TrajectoryPoint] = [TrajectoryPoint(0.0, 0.0, v)]
    v_peak = v

    def accel(t_cur: float, v_cur: float) -> float:
        thrust, mass = _thrust_and_mass(spec, t_cur)
        q = 0.5 * rho * v_cur * v_cur
        cd = drag_coeff(spec.cx_k, v_cur / a)
        drag0 = q * area * cd
        weight = mass * _G0
        # 1G level-flight induced drag: Di = k_i * (m*g)^2 / (q * S_lift)
        drag_ind = min(2.5 * weight, 0.32 * (weight * weight) / max(1.0, q * s_lift))
        return (thrust - drag0 - drag_ind) / mass

    while t + dt <= t_limit + 1e-9:
        a1 = accel(t, v)
        v_mid = max(10.0, min(v_cap, v + 0.5 * dt * a1))
        a2 = accel(t + 0.5 * dt, v_mid)

        v_next = max(10.0, min(v_cap, v + dt * a2))
        x_next = x + 0.5 * (v + v_next) * dt
        t_next = round(t + dt, 4)

        v = v_next
        x = x_next
        t = t_next
        if v > v_peak:
            v_peak = v

        points.append(TrajectoryPoint(t, x, v))

        _, m_cur = _thrust_and_mass(spec, t)
        q_cur = 0.5 * rho * v * v
        g_avail = min(g_max, (q_cur * s_lift * 2.5) / max(1.0, m_cur * _G0))
        if t > t_total_burn and (v < v_min_eff or g_avail < 3.0):
            break
        if x >= x_cap:
            break

    return {
        "points": points,
        "sound_speed_mps": a,
        "rho_kg_m3": rho,
        "v_peak_mps": v_peak,
        "mach_peak": v_peak / a,
        "v_min_eff_mps": v_min_eff,
        "t_total_burn_s": t_total_burn,
    }


def _seeker_range_cap_m(spec: MissileSpec, aspect_deg: float) -> float:
    """Return seeker/guidance range cap (meters) for given aspect angle (0=head-on, 180=tail)."""
    rad = math.radians(aspect_deg)
    cos_t = math.cos(rad)

    if spec.guidance_type == "IR":
        rear_cap = spec.seeker_lock_rear_m if spec.seeker_lock_rear_m > 0.0 else spec.seeker_max_range_m
        if rear_cap <= 0.0:
            rear_cap = spec.range_max_card_m if spec.range_max_card_m > 0.0 else 5000.0

        if spec.all_aspect and spec.seeker_lock_all_aspect_m > 0.0:
            head_cap = min(rear_cap, spec.seeker_lock_all_aspect_m * 1.35)
        else:
            # Rear-aspect IR seekers have very short head-on lock range
            head_cap = min(1500.0, 0.25 * rear_cap)

        # Front hemisphere (0..90 deg): exhaust nozzle occluded -> capped at all-aspect/head-on
        # Rear hemisphere (90..180 deg): exhaust nozzle progressively exposed -> smooth rise to rear_cap
        rear_exposure = max(0.0, -cos_t) ** 1.5
        cap = head_cap + rear_exposure * (rear_cap - head_cap)
        if spec.range_max_card_m > 0.0:
            cap = min(cap, spec.range_max_card_m)
        return max(500.0, cap)

    if spec.guidance_type in ("SARH", "ARH"):
        caps = [c for c in (spec.distance_max_m, spec.range_max_card_m) if c > 0.0]
        return min(caps) if caps else 150000.0

    # SACLOS / MCLOS / BEAM_RIDING
    caps = [c for c in (spec.distance_max_m, spec.range_max_card_m, spec.seeker_max_range_m) if c > 0.0]
    return min(caps) if caps else 15000.0


def _compute_min_range_m(spec: MissileSpec, v_launch: float, v_target: float, aspect_deg: float) -> float:
    arm = max(spec.arm_distance_m, spec.fuse_delay_dist_m * 100.0, 250.0)
    delay = max(0.25, spec.fire_delay_s + spec.control_delay_s)
    closing = max(50.0, v_launch + v_target * math.cos(math.radians(aspect_deg)))
    r_min = max(arm, closing * delay * 0.8)
    return round(max(250.0, r_min), 1)


def compute_24_sector_envelope(
    spec: MissileSpec,
    alt_m: float,
    launch_mach: float,
    dt: float = 0.1,
) -> dict[str, Any]:
    """Compute 24-sector (0..345 deg step 15) anisotropic engagement envelope."""
    sim = simulate_trajectory_1d(spec, alt_m, launch_mach, dt=dt)
    points: list[TrajectoryPoint] = sim["points"]
    a = sim["sound_speed_mps"]
    v_min_eff = sim["v_min_eff_mps"]
    t_burn_end = sim["t_total_burn_s"]
    v_target = launch_mach * a

    # Turning energy retention factor for NEZ maneuvering target
    g_norm = min(1.0, max(0.0, (spec.load_factor_max_g - 15.0) / 35.0))
    k_nez_energy = 0.75 + 0.07 * g_norm
    turn_rate_rad = math.radians(18.0)  # 18 deg/s sustained defensive turn

    sectors: list[dict[str, Any]] = []
    for deg in SECTORS_DEG:
        # Symmetric left/right relative aspect in [0, pi]
        sym_deg = deg if deg <= 180 else 360 - deg
        theta = math.radians(sym_deg)
        cos_t = math.cos(theta)
        sin_t = math.sin(theta)

        # Lateral lead energy penalty for beam shots
        lead_penalty = 1.0 - 0.06 * abs(sin_t)
        seeker_cap = _seeker_range_cap_m(spec, sym_deg)
        r_min = _compute_min_range_m(spec, launch_mach * a, v_target, sym_deg)

        best_r_max = 0.0
        best_tof = 0.0

        # 1. Solve R_max via 2D intercept equation across 0.1s trajectory
        for pt in points:
            if pt.t_s <= 0.1:
                continue
            if pt.v_mps < v_min_eff:
                if pt.t_s > t_burn_end:
                    break
                continue
            x_eff = pt.x_m * lead_penalty
            lat = v_target * pt.t_s * sin_t
            if x_eff <= lat:
                continue
            # Check positive terminal closing margin
            r_cand = v_target * pt.t_s * cos_t + math.sqrt(x_eff * x_eff - lat * lat)
            if r_cand <= 0.0:
                continue
            # Target velocity component along line of sight (approximate)
            if pt.v_mps + v_target * cos_t < 50.0:
                continue
            if r_cand > best_r_max:
                best_r_max = r_cand
                best_tof = pt.t_s

        if best_r_max > seeker_cap:
            best_r_max = seeker_cap
            # Estimate TOF at seeker_cap from earliest valid intercept >= seeker_cap
            for pt in points:
                if pt.t_s <= 0.1:
                    continue
                x_eff = pt.x_m * lead_penalty
                lat = v_target * pt.t_s * sin_t
                if x_eff <= lat:
                    continue
                r_cand = v_target * pt.t_s * cos_t + math.sqrt(x_eff * x_eff - lat * lat)
                if r_cand >= seeker_cap:
                    best_tof = pt.t_s
                    break

        best_r_max = max(r_min, best_r_max)

        # 2. Solve NEZ (target immediately executes 180-deg defensive turn and runs at 0.90*v_target)
        t_turn = (math.pi - theta) / turn_rate_rad
        v_esc = 0.90 * v_target
        best_r_nez = 0.0
        for pt in points:
            if pt.t_s <= 0.1:
                continue
            if pt.v_mps < max(v_min_eff, v_esc + 40.0):
                if pt.t_s > t_burn_end:
                    break
                continue
            x_nez = pt.x_m * k_nez_energy
            if pt.t_s <= t_turn:
                # Target still turning away from initial aspect
                avg_cos = 0.5 * (cos_t + math.cos(theta + turn_rate_rad * pt.t_s))
                disp_away = -v_esc * pt.t_s * avg_cos
            else:
                avg_cos_turn = 0.5 * (cos_t - 1.0)
                disp_turn = -v_esc * t_turn * avg_cos_turn
                disp_away = disp_turn + v_esc * (pt.t_s - t_turn)
            r_nez_cand = x_nez - disp_away
            if r_nez_cand > best_r_nez:
                best_r_nez = r_nez_cand

        best_r_nez = min(best_r_nez, 0.85 * best_r_max)
        best_r_nez = max(min(r_min, best_r_max), best_r_nez)
        r_min_clamped = min(r_min, best_r_max)

        sectors.append(
            {
                "angle_deg": deg,
                "r_max_m": round(best_r_max, 1),
                "r_nez_m": round(best_r_nez, 1),
                "r_min_m": round(r_min_clamped, 1),
                "tof_max_s": round(best_tof, 1),
            }
        )

    return {
        "alt_m": alt_m,
        "launch_mach": launch_mach,
        "sound_speed_mps": round(a, 2),
        "rho_kg_m3": round(sim["rho_kg_m3"], 5),
        "mach_peak": round(sim["mach_peak"], 2),
        "sectors": sectors,
    }


def simulate_missile_envelopes(spec: MissileSpec) -> dict[str, Any]:
    """Compute full 5-altitude x 4-Mach x 24-sector envelope table for one missile."""
    conditions: list[dict[str, Any]] = []
    for alt in ALTITUDES_M:
        for mach in LAUNCH_MACHS:
            conditions.append(compute_24_sector_envelope(spec, alt, mach))

    return {
        "missile_id": spec.missile_id,
        "name_en": spec.name_en,
        "name_zh": spec.name_zh,
        "guidance_type": spec.guidance_type,
        "all_aspect": spec.all_aspect,
        "has_irccm": spec.has_irccm,
        "irccm_type": spec.irccm_type,
        "has_dl": spec.has_dl,
        "has_iog": spec.has_iog,
        "loft_enabled": spec.loft_enabled,
        "load_factor_max_g": spec.load_factor_max_g,
        "angle_convention": "0=head_on, 90=right_beam, 180=tail_chase, 270=left_beam (deg)",
        "raw_params": spec.to_dict(),
        "envelopes": conditions,
    }
