"""CLI entry point for the offline War Thunder AAM extraction & 24-sector simulation pipeline."""

from __future__ import annotations

import argparse
import json
import sys
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from tools.missile_sim.extract import extract_all_weapons_and_loadouts
from tools.missile_sim.extract_aircraft import extract_aircraft_specs, save_aircraft_specs
from tools.missile_sim.extract_bombs import save_bombs_outputs
from tools.missile_sim.physics import simulate_missile_envelopes
from tools.missile_sim.vromfs_loader import ReadOnlyVromfsArchive, locate_wt_dir

REPRESENTATIVE_IDS = [
    ("AIM-9M", ["us_aim9m_sidewinder"]),
    ("AIM-120A", ["us_aim_120a"]),
    ("AIM-120B", ["us_aim_120b"]),
    ("AIM-7M", ["us_aim7m_sparrow"]),
    ("R-73", ["su_r_73"]),
    ("R-27ER", ["su_r_27er"]),
    ("R-77", ["su_r_77"]),
]


def _write_json(path: Path, payload: object) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    text = json.dumps(payload, ensure_ascii=False, indent=2) + "\n"
    path.write_text(text, encoding="utf-8")


def _pick_condition(env_doc: dict, alt_m: int, mach: float) -> dict | None:
    for c in env_doc.get("envelopes", []):
        if c.get("alt_m") == alt_m and abs(float(c.get("launch_mach", 0)) - mach) < 1e-6:
            return c
    return None


def _sector_by_angle(cond: dict | None, deg: int) -> dict | None:
    if not cond:
        return None
    for s in cond.get("sectors", []):
        if s.get("angle_deg") == deg:
            return s
    return None


def _print_report(
    wt_dir: Path,
    aces_ver: str,
    missile_docs: dict[str, dict],
    aircraft_map: dict[str, dict],
    out_dir: Path,
    elapsed_s: float,
) -> None:
    print(f"\n=== 切片 3B 离线物理仿真自检报告 (耗时 {elapsed_s:.2f}s) ===")
    print(f"游戏目录 (100% 只读): {wt_dir}")
    print(f"aces.vromfs.bin 版本: {aces_ver}")
    print(f"提取空空导弹总数: {len(missile_docs)}")
    print(f"提取固定翼载机挂载映射总数: {len(aircraft_map)}")
    print(f"输出目录: {out_dir}\n")

    for label, candidates in REPRESENTATIVE_IDS:
        mid = next((c for c in candidates if c in missile_docs), None)
        if mid is None:
            print(f"[WARN] 未找到代表导弹 {label} ({candidates})")
            continue
        doc = missile_docs[mid]
        rp = doc["raw_params"]
        thrust_str = f"{rp['force0_n']:.0f}N/{rp['time_fire0_s']:.1f}s"
        if rp["force1_n"] > 0 and rp["time_fire1_s"] > 0:
            thrust_str += f" + {rp['force1_n']:.0f}N/{rp['time_fire1_s']:.1f}s"
        print(
            f"[{label}] id={mid} | {doc['guidance_type']} | "
            f"质量={rp['mass_kg']:.1f}->{rp['mass_end1_kg']:.1f}kg | "
            f"推力={thrust_str} | 过载={rp['load_factor_max_g']:.0f}G | CxK={rp['cx_k']:.3f}"
        )
        for alt_m, mach in ((0, 0.9), (6000, 1.1)):
            cond = _pick_condition(doc, alt_m, mach)
            s0 = _sector_by_angle(cond, 0)
            s90 = _sector_by_angle(cond, 90)
            s180 = _sector_by_angle(cond, 180)
            if cond and s0 and s90 and s180:
                print(
                    f"  @{alt_m:4d}m M{mach:.1f} (峰值M{cond['mach_peak']:.2f}): "
                    f"迎头0°={s0['r_max_m']/1000:.2f}km (NEZ {s0['r_nez_m']/1000:.2f}km, TOF {s0['tof_max_s']:.1f}s) | "
                    f"正侧90°={s90['r_max_m']/1000:.2f}km (NEZ {s90['r_nez_m']/1000:.2f}km) | "
                    f"尾追180°={s180['r_max_m']/1000:.2f}km (NEZ {s180['r_nez_m']/1000:.2f}km)"
                )


def main() -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")

    parser = argparse.ArgumentParser(
        description="War Thunder offline AAM extraction & 24-sector envelope simulator (read-only)."
    )
    parser.add_argument(
        "--wt-dir",
        default=None,
        help="Path to War Thunder installation directory (read-only).",
    )
    parser.add_argument(
        "--out-dir",
        default=str(Path(__file__).resolve().parents[2] / "data"),
        help="Output directory for JSON files (default: D:\\WT_Tactical_Map\\data).",
    )
    parser.add_argument(
        "--report",
        action="store_true",
        help="Print self-check report with representative missiles and bombs.",
    )
    parser.add_argument(
        "--skip-bombs",
        action="store_true",
        help="Skip 3B-Plus bomb extraction.",
    )
    parser.add_argument(
        "--skip-aircraft",
        action="store_true",
        help="Skip 3B-Final aircraft tactical specs extraction.",
    )
    args = parser.parse_args()

    t0 = time.perf_counter()
    wt_dir = locate_wt_dir(args.wt_dir)
    out_dir = Path(args.out_dir)

    aces = ReadOnlyVromfsArchive(wt_dir / "aces.vromfs.bin")
    char_path = wt_dir / "char.vromfs.bin"
    lang_path = wt_dir / "lang.vromfs.bin"
    char = ReadOnlyVromfsArchive(char_path) if char_path.is_file() else None
    lang = ReadOnlyVromfsArchive(lang_path) if lang_path.is_file() else None

    include_bombs = not args.skip_bombs
    missiles, aircraft_map, bombs, aircraft_bombs_map = extract_all_weapons_and_loadouts(
        aces, char, lang, include_missiles=True, include_bombs=include_bombs
    )

    missile_docs: dict[str, dict] = {}
    index_items: list[dict] = []

    for mid, spec in missiles.items():
        doc = simulate_missile_envelopes(spec)
        missile_docs[mid] = doc
        _write_json(out_dir / f"envelope_{mid}.json", doc)

        c_sl = _pick_condition(doc, 0, 0.9)
        c_hi = _pick_condition(doc, 6000, 1.1)
        index_items.append(
            {
                "missile_id": mid,
                "name_en": spec.name_en,
                "name_zh": spec.name_zh,
                "guidance_type": spec.guidance_type,
                "all_aspect": spec.all_aspect,
                "has_irccm": spec.has_irccm,
                "has_dl": spec.has_dl,
                "has_iog": spec.has_iog,
                "load_factor_max_g": spec.load_factor_max_g,
                "envelope_file": f"envelope_{mid}.json",
                "sl_m09_head_r_max_m": (_sector_by_angle(c_sl, 0) or {}).get("r_max_m", 0),
                "hi6k_m11_head_r_max_m": (_sector_by_angle(c_hi, 0) or {}).get("r_max_m", 0),
            }
        )

    _write_json(
        out_dir / "missiles_index.json",
        {
            "version": 1,
            "wt_version": aces.version,
            "total_missiles": len(index_items),
            "missiles": index_items,
        },
    )
    _write_json(
        out_dir / "aircraft_missiles_map.json",
        {
            "version": 1,
            "wt_version": aces.version,
            "total_aircraft": len(aircraft_map),
            "aircraft": aircraft_map,
        },
    )
    if include_bombs:
        save_bombs_outputs(out_dir, aces.version, bombs, aircraft_bombs_map)

    aircraft_specs_payload = None
    if not args.skip_aircraft:
        aircraft_specs_payload = extract_aircraft_specs(aces, char, lang)
        save_aircraft_specs(out_dir, aircraft_specs_payload)

    elapsed = time.perf_counter() - t0
    if args.report:
        _print_report(wt_dir, aces.version, missile_docs, aircraft_map, out_dir, elapsed)
        if include_bombs:
            print(f"\n=== 3B-Plus 铁炸弹提取自检 ===")
            print(f"提取炸弹总数: {len(bombs)} | 载机炸弹映射数: {len(aircraft_bombs_map)}")
            for bid in ("us_500lb_mk_82_ldgp", "us_500lb_mk_82_ldgp_snakeye", "us_2000lb_mk_84_ldgp", "su_fab500", "su_fab_3000m_54"):
                b = bombs.get(bid)
                if b:
                    print(
                        f"  {bid}: {b.name_zh} | {b.category} | mass={b.mass_kg}kg | "
                        f"dragCx={b.drag_cx} | brakeCxK={b.brake_cx_k} | TNT={b.tnt_equivalent_kg}kg"
                    )
            for ac in ("a_10c", "fa_18c_late", "f_4s", "f_16c_block_50"):
                entry = aircraft_bombs_map.get(ac)
                print(f"  载机 {ac}: {len(entry['bombs']) if entry else 0} 款炸弹")
        if aircraft_specs_payload:
            cov = aircraft_specs_payload["coverage"]
            cats = aircraft_specs_payload["category_counts"]
            print(f"\n=== 3B-Final 载机战术元数据自检 ===")
            print(
                f"总数: {aircraft_specs_payload['total_aircraft']} (固定翼 {cats['fixed_wing']} / 直升机 {cats['helicopter']}) | "
                f"BR覆盖: {cov['br_rb_count']} ({cov['br_rb_pct']}%) | 雷达: {cov['radar_count']} | RWR: {cov['rwr_count']}"
            )
    else:
        print(
            f"Done in {elapsed:.2f}s: {len(missile_docs)} missiles, {len(aircraft_map)} aircraft, "
            f"{len(bombs)} bombs -> {out_dir}"
        )
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
