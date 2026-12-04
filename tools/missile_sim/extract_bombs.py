"""Extract all aircraft bomb aerodynamic/explosive specs and fixed-wing bomb loadouts."""

from __future__ import annotations

import argparse
import json
import sys
import time
from dataclasses import asdict, dataclass
from pathlib import Path
from typing import Any

sys.path.insert(0, str(Path(__file__).resolve().parents[2]))

from tools.missile_sim.extract import (
    _collect_blk_paths,
    _f,
    _parse_lang_csv,
    normalize_model_key,
)
from tools.missile_sim.vromfs_loader import (
    ReadOnlyVromfsArchive,
    locate_wt_dir,
    parallel_parse_blks,
)


@dataclass
class BombSpec:
    bomb_id: str
    blk_path: str
    name_en: str
    name_zh: str
    category: str  # conventional | retarded | guided
    guidance_type: str | None
    is_glide_bomb: bool
    bullet_type: str
    icon_type: str

    mass_kg: float
    explosive_mass_kg: float
    explosive_type: str
    tnt_equivalent_kg: float
    caliber_m: float
    length_m: float
    drag_cx: float
    cx_k: float | None
    brake_cx_k: float | None
    brake_time_s: list[float] | None
    brake_arm_m: float | None
    dist_from_cm_to_stab_m: float
    wing_area_mult: float | None

    def to_dict(self) -> dict[str, Any]:
        return asdict(self)


def load_explosive_equivalents(aces: ReadOnlyVromfsArchive) -> dict[str, float]:
    """Read TNT strengthEquivalent multipliers from gamedata/damage_model/explosive.blk."""
    equivs: dict[str, float] = {"tnt": 1.0}
    blob = aces.get_bytes("gamedata/damage_model/explosive.blk")
    if blob is None:
        return equivs
    try:
        obj = aces.parse_blk_bytes(blob)
    except Exception:
        return equivs
    etypes = obj.get("explosiveTypes")
    if isinstance(etypes, dict):
        for name, info in etypes.items():
            if isinstance(info, dict):
                eq = _f(info.get("strengthEquivalent"), 1.0)
                if eq > 0.0:
                    equivs[str(name).lower()] = eq
    return equivs


def _classify_bomb(bomb: dict[str, Any], bomb_id: str) -> tuple[str, str | None, bool]:
    guidance = bomb.get("guidance")
    if isinstance(guidance, dict) and guidance:
        if isinstance(guidance.get("laserSeeker"), dict):
            gtype = "laser"
        elif isinstance(guidance.get("opticalSeeker"), dict):
            gtype = "tv_optical"
        elif isinstance(guidance.get("irSeeker"), dict):
            gtype = "ir"
        else:
            gtype = "gnss_ins"

        is_glide = (
            "glide" in bomb_id
            or "umpk" in bomb_id
            or "gbu_39" in bomb_id
            or "gbu_53" in bomb_id
            or _f(bomb.get("wingAreaMult")) >= 2.0
            or (isinstance(guidance.get("guidanceAutopilot"), dict) and bool(guidance["guidanceAutopilot"].get("loftEnabled")))
        )
        return "guided", gtype, is_glide

    brake_cxk = _f(bomb.get("brakeCxK"))
    icon_type = str(bomb.get("iconType") or "").lower()
    if brake_cxk >= 1.0 or "high_drag" in icon_type or "snakeye" in bomb_id or "air_brake" in bomb_id:
        return "retarded", None, False

    return "conventional", None, False


def extract_bomb_spec(
    bomb_id: str,
    blk_path: str,
    blk_obj: dict[str, Any],
    weapon_lang: dict[str, tuple[str, str]],
    expl_equivs: dict[str, float],
) -> BombSpec | None:
    if not isinstance(blk_obj, dict):
        return None
    bomb = blk_obj.get("bomb", blk_obj)
    if isinstance(bomb, list):
        bomb = bomb[0] if bomb else {}
    if not isinstance(bomb, dict):
        return None

    mass = _f(bomb.get("mass"))
    if mass <= 0.0:
        return None

    category, gtype, is_glide = _classify_bomb(bomb, bomb_id)
    expl_mass = _f(bomb.get("explosiveMass"))
    expl_type = str(bomb.get("explosiveType") or "tnt").lower()
    eq = expl_equivs.get(expl_type, 1.0)
    tnt_eq = round(expl_mass * eq, 3)

    brake_time_raw = bomb.get("brakeTime")
    brake_time = None
    if isinstance(brake_time_raw, list) and len(brake_time_raw) >= 2:
        brake_time = [round(_f(x), 3) for x in brake_time_raw[:2]]

    cx_k = _f(bomb.get("CxK")) if "CxK" in bomb else None
    brake_cx_k = _f(bomb.get("brakeCxK")) if "brakeCxK" in bomb else None
    brake_arm = _f(bomb.get("brakeArm")) if "brakeArm" in bomb else None
    wing_mult = _f(bomb.get("wingAreaMult")) if "wingAreaMult" in bomb else None

    bname = str(bomb.get("bulletName") or bomb_id).lower()
    en_name, zh_name = ("", "")
    for cand in (
        f"weapons/{bname}/short",
        f"weapons/{bname}",
        f"weapons/{bomb_id}/short",
        f"weapons/{bomb_id}",
        bname,
        bomb_id,
    ):
        if cand in weapon_lang and weapon_lang[cand][0]:
            en_name, zh_name = weapon_lang[cand]
            break
    if not en_name:
        en_name = bname.upper()
    if not zh_name:
        zh_name = en_name

    return BombSpec(
        bomb_id=bomb_id,
        blk_path=blk_path,
        name_en=en_name,
        name_zh=zh_name,
        category=category,
        guidance_type=gtype,
        is_glide_bomb=is_glide,
        bullet_type=str(bomb.get("bulletType") or "he_bomb"),
        icon_type=str(bomb.get("iconType") or ""),
        mass_kg=round(mass, 3),
        explosive_mass_kg=round(expl_mass, 3),
        explosive_type=expl_type,
        tnt_equivalent_kg=tnt_eq,
        caliber_m=round(_f(bomb.get("caliber")), 4),
        length_m=round(_f(bomb.get("length")), 4),
        drag_cx=round(_f(bomb.get("dragCx")), 6),
        cx_k=round(cx_k, 4) if cx_k is not None else None,
        brake_cx_k=round(brake_cx_k, 3) if brake_cx_k is not None else None,
        brake_time_s=brake_time,
        brake_arm_m=round(brake_arm, 3) if brake_arm is not None else None,
        dist_from_cm_to_stab_m=round(_f(bomb.get("distFromCmToStab")), 4),
        wing_area_mult=round(wing_mult, 4) if wing_mult is not None else None,
    )


def build_bomb_specs(
    aces: ReadOnlyVromfsArchive,
    weapon_lang: dict[str, tuple[str, str]],
    parsed_blks: dict[str, Any] | None = None,
) -> tuple[dict[str, BombSpec], set[str]]:
    """Extract all bombs from bombguns/*.blk. Returns (bombs_dict, all_bomb_paths_lower)."""
    expl_equivs = load_explosive_equivalents(aces)
    bomb_entries = aces.iter_prefix("gamedata/weapons/bombguns/", ".blk")
    if parsed_blks is None:
        parsed_blks = parallel_parse_blks(
            aces.path, [k for k, _ in bomb_entries], archive=aces
        )

    raw_bombs: dict[str, BombSpec] = {}
    all_bomb_paths_lower: set[str] = set()
    for path, _ in bomb_entries:
        obj = parsed_blks.get(path.lower())
        if not isinstance(obj, dict):
            continue
        bid = path.rsplit("/", 1)[-1][:-4].lower()
        spec = extract_bomb_spec(bid, path, obj, weapon_lang, expl_equivs)
        if spec is not None:
            raw_bombs[bid] = spec
            all_bomb_paths_lower.add(path.lower())

    return raw_bombs, all_bomb_paths_lower


def filter_duplicate_default_bombs(
    raw_bombs: dict[str, BombSpec], mounted_bomb_ids: set[str]
) -> dict[str, BombSpec]:
    out: dict[str, BombSpec] = {}
    for bid, spec in sorted(raw_bombs.items()):
        if bid.endswith("_default") and bid[:-8] in raw_bombs and bid not in mounted_bomb_ids:
            continue
        out[bid] = spec
    return out


def _write_json(path: Path, payload: object) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(json.dumps(payload, ensure_ascii=False, indent=2) + "\n", encoding="utf-8")


def save_bombs_outputs(
    out_dir: Path,
    wt_version: str,
    bombs: dict[str, BombSpec],
    aircraft_bombs_map: dict[str, dict[str, Any]],
) -> None:
    cat_counts: dict[str, int] = {"conventional": 0, "retarded": 0, "guided": 0}
    bombs_json: dict[str, dict[str, Any]] = {}
    for bid, spec in sorted(bombs.items()):
        cat_counts[spec.category] = cat_counts.get(spec.category, 0) + 1
        bombs_json[bid] = spec.to_dict()

    _write_json(
        out_dir / "bombs_physics.json",
        {
            "version": 1,
            "wt_version": wt_version,
            "total_bombs": len(bombs_json),
            "category_counts": cat_counts,
            "bombs": bombs_json,
        },
    )
    _write_json(
        out_dir / "aircraft_bombs_map.json",
        {
            "version": 1,
            "wt_version": wt_version,
            "total_aircraft": len(aircraft_bombs_map),
            "aircraft": aircraft_bombs_map,
        },
    )


def main() -> int:
    if hasattr(sys.stdout, "reconfigure"):
        sys.stdout.reconfigure(encoding="utf-8")

    parser = argparse.ArgumentParser(
        description="Extract War Thunder bomb physics & aircraft bomb loadouts (read-only)."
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

    from tools.missile_sim.extract import extract_all_weapons_and_loadouts

    _, _, bombs, aircraft_bombs = extract_all_weapons_and_loadouts(
        aces, char, lang, include_missiles=False, include_bombs=True
    )
    save_bombs_outputs(out_dir, aces.version, bombs, aircraft_bombs)

    elapsed = time.perf_counter() - t0
    if args.report:
        print(f"\n=== 3B-Plus 铁炸弹物理库自检报告 (耗时 {elapsed:.2f}s) ===")
        print(f"提取炸弹总数: {len(bombs)} | 载机炸弹映射数: {len(aircraft_bombs)}")
        for bid in ("us_500lb_mk_82_ldgp", "us_500lb_mk_82_ldgp_snakeye", "us_2000lb_mk_84_ldgp", "su_fab500", "su_fab_3000m_54"):
            b = bombs.get(bid)
            if b:
                print(
                    f"  {bid}: {b.name_zh} | {b.category} | mass={b.mass_kg}kg | "
                    f"dragCx={b.drag_cx} | brakeCxK={b.brake_cx_k} | TNT={b.tnt_equivalent_kg}kg"
                )
        for ac in ("a_10c", "fa_18c_late", "f_4s", "f_16c_block_50"):
            entry = aircraft_bombs.get(ac)
            print(f"  载机 {ac}: {len(entry['bombs']) if entry else 0} 款炸弹")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
