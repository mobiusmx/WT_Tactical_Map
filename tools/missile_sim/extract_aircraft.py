"""Extract compact tactical specs for all fixed-wing aircraft & helicopters into data/aircraft_specs.json."""

from __future__ import annotations

import argparse
import json
import math
import sys
import time
from pathlib import Path
from typing import Any

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from tools.missile_sim.extract import (
    _as_list,
    _f,
    _parse_lang_csv,
    normalize_model_key,
)
from tools.missile_sim.vromfs_loader import (
    ReadOnlyVromfsArchive,
    locate_wt_dir,
    parallel_parse_blks,
)

_G0 = 9.80665
_RHO0 = 1.225


def economic_rank_to_br(rank: Any) -> float | None:
    """Convert War Thunder economicRankHistorical integer to Battle Rating (e.g. 32 -> 11.7)."""
    if not isinstance(rank, (int, float)) or isinstance(rank, bool):
        return None
    r = int(rank)
    if r < 0:
        return None
    frac = (0.0, 0.3, 0.7)[r % 3]
    return round(1.0 + (r // 3) + frac, 1)


def _classify_role(
    category: str,
    unit_class: str,
    tags: dict[str, Any],
) -> str:
    if category == "helicopter":
        if tags.get("type_attack_helicopter"):
            return "attack_helicopter"
        return "utility_helicopter"

    uc = unit_class.lower()
    if uc == "exp_bomber" or tags.get("type_bomber"):
        return "bomber"
    if tags.get("type_strike_aircraft"):
        return "strike"
    if uc == "exp_assault" or tags.get("type_assault"):
        return "attacker"
    return "fighter"


def _parse_sensor_summary(obj: Any) -> dict[str, Any]:
    """Summarize one sensor .blk as RWR/Radar + max search range in km."""
    if not isinstance(obj, dict):
        return {"is_rwr": False, "is_radar": False, "radar_max_range_km": 0.0}
    stype = str(obj.get("type") or "").lower()
    if stype == "rwr":
        return {"is_rwr": True, "is_radar": False, "radar_max_range_km": 0.0}
    if stype != "radar":
        return {"is_rwr": False, "is_radar": False, "radar_max_range_km": 0.0}

    # Collect RF transceiver ranges (excluding IRST and sea-only if air modes exist)
    transivers = obj.get("transivers")
    air_ranges: list[float] = []
    other_rf_ranges: list[float] = []
    if isinstance(transivers, dict):
        for tname, tinfo in transivers.items():
            if not isinstance(tinfo, dict):
                continue
            vis = str(tinfo.get("visibilityType") or "").lower()
            band = _f(tinfo.get("band"))
            if vis == "infrared" or band == 1.0 or "irst" in str(tname).lower():
                continue
            rmax = max(_f(tinfo.get("rangeMax")), _f(tinfo.get("range")))
            if rmax <= 0.0:
                continue
            if str(tname).lower() == "sea":
                other_rf_ranges.append(rmax)
            else:
                air_ranges.append(rmax)

    tx_max = max(air_ranges) if air_ranges else (max(other_rf_ranges) if other_rf_ranges else 0.0)

    # Collect scopeRangeSets max
    scope_max = 0.0
    scopes = obj.get("scopeRangeSets")
    if isinstance(scopes, dict):
        for sinfo in scopes.values():
            if isinstance(sinfo, dict):
                for rk, rv in sinfo.items():
                    if str(rk).lower().startswith("range"):
                        scope_max = max(scope_max, _f(rv))

    if tx_max > 0.0 and scope_max > 0.0:
        best_m = min(tx_max, scope_max)
    else:
        best_m = max(tx_max, scope_max)

    return {
        "is_rwr": False,
        "is_radar": True,
        "radar_max_range_km": round(best_m / 1000.0, 1),
    }


def _count_cm_in_weapons(weapons_node: Any) -> int:
    total = 0
    for w in _as_list(weapons_node):
        if not isinstance(w, dict):
            continue
        blk = str(w.get("blk") or "").lower()
        if "countermeasure" in blk:
            total += int(_f(w.get("bullets"), 0.0))
    return total


def _extract_countermeasures(unit_obj: dict[str, Any]) -> tuple[bool, int]:
    """Extract built-in countermeasures count (avoiding summing mutually-exclusive presets)."""
    best_count = 0
    ws = unit_obj.get("WeaponSlots")
    if isinstance(ws, dict):
        for slot in _as_list(ws.get("WeaponSlot")):
            if not isinstance(slot, dict):
                continue
            presets = _as_list(slot.get("WeaponPreset"))
            for pr in presets:
                if isinstance(pr, dict):
                    best_count = max(best_count, _count_cm_in_weapons(pr.get("Weapon")))
            if best_count > 0 and int(_f(slot.get("index"), -1)) == 0:
                break

    if best_count == 0 and isinstance(unit_obj.get("commonWeapons"), dict):
        best_count = _count_cm_in_weapons(unit_obj["commonWeapons"].get("Weapon"))

    has_cm_mod = False
    mods = unit_obj.get("modifications")
    if isinstance(mods, dict):
        for mk in mods.keys():
            ml = str(mk).lower()
            if "flare" in ml or "chaff" in ml or "countermeasure" in ml:
                has_cm_mod = True
                break

    return (best_count > 0 or has_cm_mod), best_count


def _extract_wing_area_m2(fm_obj: dict[str, Any], aero: dict[str, Any]) -> float:
    """Sum left/right wing panel areas across both modern and legacy FM layouts."""
    wing_keys_modern = ("LeftIn", "LeftMid", "LeftOut", "RightIn", "RightMid", "RightOut")
    wing_keys_legacy = (
        "WingLeftIn",
        "WingLeftMid",
        "WingLeftOut",
        "WingRightIn",
        "WingRightMid",
        "WingRightOut",
    )

    area = 0.0
    for wp_key in ("WingPlane", "WingPlane0", "WingPlane1"):
        wp = aero.get(wp_key)
        if isinstance(wp, dict) and isinstance(wp.get("Areas"), dict):
            areas = wp["Areas"]
            area += sum(_f(areas.get(k)) for k in wing_keys_modern)

    if area <= 0.0 and isinstance(fm_obj.get("Areas"), dict):
        areas = fm_obj["Areas"]
        area = sum(_f(areas.get(k)) for k in wing_keys_legacy)

    return area


def _extract_fm_metrics(
    fm_obj: dict[str, Any] | None,
    unit_obj: dict[str, Any],
    category: str,
    role: str,
    tags: dict[str, Any],
) -> dict[str, float]:
    """Compute mass, wing area, max G, stall speed, and conservative pullout radius."""
    is_heli = category == "helicopter"
    is_jet = bool(
        tags.get("type_jet_fighter")
        or tags.get("type_jet_bomber")
        or tags.get("type_jet_assault")
        or "jet" in str(unit_obj.get("sound", "")).lower()
    )

    if not isinstance(fm_obj, dict):
        if is_heli:
            return {
                "empty_mass_kg": 0.0,
                "max_takeoff_mass_kg": 0.0,
                "wing_area_m2": 0.0,
                "max_g_pos": 2.5,
                "stall_speed_kmh": 0.0,
                "ref_pullout_g": 1.8,
                "ref_turn_radius_m": 385.5,
            }
        return {
            "empty_mass_kg": 0.0,
            "max_takeoff_mass_kg": 0.0,
            "wing_area_m2": 0.0,
            "max_g_pos": 8.0,
            "stall_speed_kmh": 200.0,
            "ref_pullout_g": 4.4,
            "ref_turn_radius_m": 750.0,
        }

    mass_blk = fm_obj.get("Mass") if isinstance(fm_obj.get("Mass"), dict) else {}
    empty_mass = _f(mass_blk.get("EmptyMass"))
    max_fuel = _f(mass_blk.get("MaxFuelMass0")) + _f(mass_blk.get("OilMass"))
    maxload_mass = 0.0
    if isinstance(unit_obj.get("WeaponSlots"), dict):
        maxload_mass = _f(unit_obj["WeaponSlots"].get("maxloadMass"))

    phys_mtow = empty_mass + max_fuel + maxload_mass
    takeoff_raw = _f(mass_blk.get("Takeoff"))
    if empty_mass > 0.0 and empty_mass < takeoff_raw <= max(phys_mtow * 1.25, (empty_mass + max_fuel) * 1.6):
        mtow = takeoff_raw
    else:
        mtow = phys_mtow if phys_mtow > empty_mass else (empty_mass + max_fuel)

    aero = fm_obj.get("Aerodynamics") if isinstance(fm_obj.get("Aerodynamics"), dict) else {}
    wing_area = _extract_wing_area_m2(fm_obj, aero)

    # Critical positive overload force (N)
    crit_pos_n = 0.0
    vne_kmh = 0.0
    wp = aero.get("WingPlane") if isinstance(aero.get("WingPlane"), dict) else {}
    strength = wp.get("Strength") if isinstance(wp.get("Strength"), dict) else {}
    co = strength.get("CritOverload")
    if isinstance(co, list) and len(co) >= 2:
        crit_pos_n = _f(co[1])
    vne_kmh = _f(strength.get("VNE"))

    if crit_pos_n <= 0.0:
        wco = mass_blk.get("WingCritOverload")
        if isinstance(wco, list) and len(wco) >= 2:
            crit_pos_n = _f(wco[1])
    if vne_kmh <= 0.0:
        vne_kmh = _f(fm_obj.get("VNE"))

    m_combat = max(100.0, empty_mass + 0.40 * max_fuel)
    if crit_pos_n > 0.0:
        raw_g = (1.5 * crit_pos_n) / (m_combat * _G0)
        max_g_pos = max(1.5, min(4.0, raw_g)) if is_heli else max(2.0, min(15.0, raw_g))
    else:
        max_g_pos = 2.5 if is_heli else (6.0 if role == "bomber" else 9.0)

    if is_heli:
        stall_kmh = 0.0
        ref_pullout_g = 1.8
        v_ref = 55.0
        ref_radius = (v_ref * v_ref) / ((ref_pullout_g - 1.0) * _G0)
    else:
        # ClCritHigh from FlapsPolar0 or NoFlaps
        fp0 = wp.get("FlapsPolar0") if isinstance(wp.get("FlapsPolar0"), dict) else {}
        no_flaps = aero.get("NoFlaps") if isinstance(aero.get("NoFlaps"), dict) else {}
        cl_crit = _f(fp0.get("ClCritHigh"), _f(no_flaps.get("ClCritHigh"), 1.3))
        if cl_crit <= 0.2:
            cl_crit = 1.3

        if wing_area > 0.5 and empty_mass > 0.0:
            v_stall_mps = math.sqrt((2.0 * m_combat * _G0) / (_RHO0 * wing_area * cl_crit))
        else:
            v_stall_mps = 55.0
        stall_kmh = v_stall_mps * 3.6

        ref_pullout_g = max(2.0, min(5.5, 0.55 * max_g_pos))
        vne_mps = (vne_kmh / 3.6) if vne_kmh > 100.0 else (400.0 if is_jet else 220.0)
        if is_jet or vne_kmh >= 820.0:
            v_ref = min(0.60 * vne_mps, max(2.6 * v_stall_mps, 175.0))
        else:
            v_ref = min(0.65 * vne_mps, max(2.2 * v_stall_mps, 95.0))
        ref_radius = (v_ref * v_ref) / (max(0.5, ref_pullout_g - 1.0) * _G0)

    return {
        "empty_mass_kg": round(empty_mass, 1),
        "max_takeoff_mass_kg": round(mtow, 1),
        "wing_area_m2": round(wing_area, 2),
        "max_g_pos": round(max_g_pos, 1),
        "stall_speed_kmh": round(stall_kmh, 1),
        "ref_pullout_g": round(ref_pullout_g, 1),
        "ref_turn_radius_m": round(ref_radius, 1),
    }


def _extract_thermal_and_gear(fm_obj: dict[str, Any] | None) -> dict[str, Any]:
    """Extract engine type, thermal redlines (water/oil/engine C) and retractable gear flag."""
    if not isinstance(fm_obj, dict):
        return {}

    out: dict[str, Any] = {}
    eng = fm_obj.get("EngineType0") if isinstance(fm_obj.get("EngineType0"), dict) else (
        fm_obj.get("Engine0") if isinstance(fm_obj.get("Engine0"), dict) else {}
    )
    main = eng.get("Main") if isinstance(eng.get("Main"), dict) else {}
    engine_type = str(main.get("Type") or "").strip().lower()
    if engine_type:
        out["engine_type"] = engine_type

    temp = eng.get("Temperature") if isinstance(eng.get("Temperature"), dict) else (
        fm_obj.get("Thermodynamics") if isinstance(fm_obj.get("Thermodynamics"), dict) else {}
    )
    if isinstance(temp, dict) and temp:
        w_vals: list[float] = []
        o_vals: list[float] = []
        for k, v in temp.items():
            if str(k).startswith("Load") and isinstance(v, dict):
                wt = _f(v.get("WaterTemperature"), 0.0)
                ot = _f(v.get("OilTemperature"), 0.0)
                if wt > 0.0:
                    w_vals.append(wt)
                if ot > 0.0:
                    o_vals.append(ot)

        wmax = max(w_vals) if w_vals else 0.0
        omax = max(o_vals) if o_vals else 0.0
        wboil = _f(temp.get("WaterBoilingTemperature"), 0.0)
        oboil = _f(temp.get("OilBoilingTemperature"), 0.0)

        if engine_type in ("jet", "turboprop", "rocket"):
            if wmax > 0.0:
                out["engine_redline_c"] = round(wmax + 15.0, 1)
        else:
            wred = 0.0
            if wmax > 0.0:
                if wboil > wmax:
                    wred = round(min(wboil - 5.0, max(wmax + 10.0, 0.5 * (wmax + wboil))), 1)
                else:
                    wred = round(wmax + 10.0, 1)
            if wred > 0.0:
                out["water_redline_c"] = wred
                if engine_type == "radial" or wred >= 200.0:
                    out["engine_redline_c"] = wred

        if omax > 0.0:
            ored = round(omax + 6.0, 1)
            if oboil > omax and ored > oboil - 5.0:
                ored = round(oboil - 5.0, 1)
            if ored > 0.0:
                out["oil_redline_c"] = ored

    avail = fm_obj.get("AvailableControls")
    if isinstance(avail, dict) and "hasGearControl" in avail:
        out["retractable_gear"] = bool(avail["hasGearControl"])

    return out


def extract_aircraft_specs(
    aces: ReadOnlyVromfsArchive,
    char: ReadOnlyVromfsArchive | None,
    lang: ReadOnlyVromfsArchive | None,
) -> dict[str, Any]:
    """Extract compact tactical specs for all fixed-wing aircraft and helicopters."""
    if char is None or char.get_bytes("config/unittags.blk") is None:
        raise FileNotFoundError("缺少 char.vromfs.bin 或 config/unittags.blk")

    unittags = char.parse_blk("config/unittags.blk")
    wpcost = char.parse_blk("config/wpcost.blk") if char.get_bytes("config/wpcost.blk") is not None else {}
    unit_lang = _parse_lang_csv(lang.get_bytes("lang/units.csv") if lang else None)

    # 1. Parallel parse all sensors/*.blk
    sensor_entries = aces.iter_prefix("gamedata/sensors/", ".blk")
    sensor_parsed = parallel_parse_blks(aces.path, [k for k, _ in sensor_entries], archive=aces)
    sensor_meta = {p: _parse_sensor_summary(obj) for p, obj in sensor_parsed.items()}

    # 2. Identify all aircraft & helicopters
    targets: list[tuple[str, str, dict[str, Any]]] = []  # (uid, fm_unit_blk_path, ut_info)
    for uid, info in unittags.items():
        if not isinstance(info, dict):
            continue
        utype = info.get("type")
        if utype not in ("aircraft", "helicopter"):
            continue
        unit_blk_path = f"gamedata/flightmodels/{uid}.blk"
        if aces.get_bytes(unit_blk_path) is None:
            continue
        targets.append((uid, unit_blk_path, info))

    # 3. Parallel parse unit .blk files
    unit_parsed = parallel_parse_blks(aces.path, [p for _, p, _ in targets], archive=aces)

    # 4. Collect & parallel parse FM .blk files
    fm_paths: list[str] = []
    unit_to_fm: dict[str, str] = {}
    for uid, unit_blk_path, _ in targets:
        uobj = unit_parsed.get(unit_blk_path.lower())
        if not isinstance(uobj, dict):
            continue
        fm_ref = str(uobj.get("fmFile") or f"fm/{uid}.blk").replace("\\", "/")
        if not fm_ref.lower().startswith("gamedata/"):
            fm_ref = "gamedata/flightmodels/" + fm_ref.lstrip("/")
        if aces.get_bytes(fm_ref) is not None:
            fm_paths.append(fm_ref)
            unit_to_fm[uid] = fm_ref.lower()

    fm_parsed = parallel_parse_blks(aces.path, fm_paths, archive=aces)

    # 5. Build compact aircraft specs dictionary
    aircraft_out: dict[str, dict[str, Any]] = {}
    cat_counts = {"fixed_wing": 0, "helicopter": 0}
    br_count = 0
    radar_count = 0
    rwr_count = 0

    for uid, unit_blk_path, ut_info in sorted(targets, key=lambda x: x[0].lower()):
        uobj = unit_parsed.get(unit_blk_path.lower())
        if not isinstance(uobj, dict):
            continue
        wc = wpcost.get(uid) if isinstance(wpcost.get(uid), dict) else {}
        tags = ut_info.get("tags") if isinstance(ut_info.get("tags"), dict) else {}

        category = "helicopter" if ut_info.get("type") == "helicopter" else "fixed_wing"
        unit_class = str(wc.get("unitClass") or "")
        role = _classify_role(category, unit_class, tags)
        country = str(wc.get("country") or ut_info.get("operatorCountry") or "").replace("country_", "")

        uid_low = uid.lower()
        en_name, zh_name = unit_lang.get(
            f"{uid_low}_shop",
            unit_lang.get(f"{uid_low}_0", unit_lang.get(uid_low, (uid, uid))),
        )

        # Sensors (ignore external pods)
        has_rwr = bool(uobj.get("rwrIndicator"))
        radar_max_km = 0.0
        sensors_blk = uobj.get("sensors")
        if isinstance(sensors_blk, dict):
            for s_entry in _as_list(sensors_blk.get("sensor")):
                if not isinstance(s_entry, dict):
                    continue
                if s_entry.get("external") is True:
                    continue
                sblk = str(s_entry.get("blk") or "").replace("\\", "/").lstrip("/").lower()
                smeta = sensor_meta.get(sblk)
                if smeta:
                    if smeta["is_rwr"]:
                        has_rwr = True
                    if smeta["is_radar"]:
                        radar_max_km = max(radar_max_km, smeta["radar_max_range_km"])

        has_cm, cm_count = _extract_countermeasures(uobj)
        br_rb = economic_rank_to_br(wc.get("economicRankHistorical"))

        fm_obj = fm_parsed.get(unit_to_fm.get(uid, ""))
        metrics = _extract_fm_metrics(fm_obj, uobj, category, role, tags)
        thermal_gear = _extract_thermal_and_gear(fm_obj)

        norm_key = normalize_model_key(uid)
        aliases = [uid_low] if uid_low != norm_key else []

        cat_counts[category] += 1
        if br_rb is not None:
            br_count += 1
        if radar_max_km > 0.0:
            radar_count += 1
        if has_rwr:
            rwr_count += 1

        aircraft_out[norm_key] = {
            "model_key": norm_key,
            "raw_id": uid,
            "aliases": aliases,
            "category": category,
            "role": role,
            "country": country,
            "name_en": en_name or uid,
            "name_zh": zh_name or en_name or uid,
            **metrics,
            **thermal_gear,
            "has_rwr": has_rwr,
            "radar_max_range_km": radar_max_km,
            "has_countermeasures": has_cm,
            "countermeasures_count": cm_count,
            "br_rb": br_rb,
        }

    total = len(aircraft_out)
    return {
        "version": 1,
        "wt_version": aces.version,
        "total_aircraft": total,
        "category_counts": cat_counts,
        "coverage": {
            "br_rb_count": br_count,
            "br_rb_pct": round(100.0 * br_count / total, 1) if total else 0.0,
            "radar_count": radar_count,
            "rwr_count": rwr_count,
        },
        "aircraft": aircraft_out,
    }


def save_aircraft_specs(out_dir: Path, payload: dict[str, Any]) -> None:
    out_dir.mkdir(parents=True, exist_ok=True)
    path = out_dir / "aircraft_specs.json"
    path.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def main() -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")

    parser = argparse.ArgumentParser(
        description="Extract War Thunder aircraft/helicopter tactical specs (read-only)."
    )
    parser.add_argument("--wt-dir", default=None, help="War Thunder installation directory.")
    parser.add_argument(
        "--out-dir",
        default=str(Path(__file__).resolve().parents[2] / "data"),
        help="Output directory (default: D:\\WT_Tactical_Map\\data).",
    )
    parser.add_argument("--report", action="store_true", help="Print sample verification report.")
    args = parser.parse_args()

    t0 = time.perf_counter()
    wt_dir = locate_wt_dir(args.wt_dir)
    out_dir = Path(args.out_dir)

    aces = ReadOnlyVromfsArchive(wt_dir / "aces.vromfs.bin")
    char_path = wt_dir / "char.vromfs.bin"
    lang_path = wt_dir / "lang.vromfs.bin"
    char = ReadOnlyVromfsArchive(char_path) if char_path.is_file() else None
    lang = ReadOnlyVromfsArchive(lang_path) if lang_path.is_file() else None

    payload = extract_aircraft_specs(aces, char, lang)
    save_aircraft_specs(out_dir, payload)
    elapsed = time.perf_counter() - t0

    if args.report:
        cov = payload["coverage"]
        cats = payload["category_counts"]
        print(f"\n=== 3B-Final 载机战术元数据表自检报告 (耗时 {elapsed:.2f}s) ===")
        print(
            f"总数: {payload['total_aircraft']} (固定翼 {cats['fixed_wing']} / 直升机 {cats['helicopter']}) | "
            f"BR覆盖: {cov['br_rb_count']} ({cov['br_rb_pct']}%) | 雷达: {cov['radar_count']} | RWR: {cov['rwr_count']}"
        )
        for key in ("a_10c", "fa_18c_late", "f_4s", "f_16c_block_50", "su_27sm"):
            e = payload["aircraft"].get(key)
            print(f"  {key}: {json.dumps(e, ensure_ascii=False)}")
    else:
        print(f"Done in {elapsed:.2f}s: {payload['total_aircraft']} aircraft -> {out_dir / 'aircraft_specs.json'}")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
