"""Extract AAM physical/seeker parameters and fixed-wing aircraft loadouts from VROMFS."""

from __future__ import annotations

import csv
import io
from dataclasses import asdict, dataclass
from typing import Any

from .vromfs_loader import ReadOnlyVromfsArchive, parallel_parse_blks


def normalize_model_key(raw: str) -> str:
    """Canonicalize WT aircraft type strings (matches Go NormalizeModelKey)."""
    s = (raw or "").strip().lower().replace("\\", "/")
    for prefix in ("aircraft/", "air/", "planes/"):
        if s.startswith(prefix):
            s = s[len(prefix) :]
            break
    s = s.replace("-", "_").replace(" ", "_")
    while "__" in s:
        s = s.replace("__", "_")
    return s.strip("_")


def _as_list(val: Any) -> list[Any]:
    if val is None:
        return []
    if isinstance(val, list):
        return val
    return [val]


def _f(val: Any, default: float = 0.0) -> float:
    if isinstance(val, (int, float)) and not isinstance(val, bool):
        return float(val)
    return default


def _b(val: Any, default: bool = False) -> bool:
    if isinstance(val, bool):
        return val
    return default


def _parse_lang_csv(blob: bytes | None) -> dict[str, tuple[str, str]]:
    """Return mapping: lower_id -> (english, chinese)."""
    result: dict[str, tuple[str, str]] = {}
    if not blob:
        return result
    text = blob.decode("utf-8-sig", errors="replace")
    reader = csv.reader(io.StringIO(text), delimiter=";")
    try:
        header = next(reader)
    except StopIteration:
        return result

    en_idx = 1
    zh_idx = 10
    for idx, col in enumerate(header):
        cl = col.strip().lower()
        if "english" in cl:
            en_idx = idx
        elif "chinese" in cl and "tchinese" not in cl:
            zh_idx = idx

    for row in reader:
        if not row:
            continue
        key = row[0].strip().lower()
        if not key:
            continue
        en = row[en_idx].strip() if en_idx < len(row) else ""
        zh = row[zh_idx].strip() if zh_idx < len(row) else ""
        result[key] = (en, zh or en)
    return result


def _collect_blk_paths(node: Any, out: list[str]) -> None:
    """Recursively collect .blk path strings from weapon/preset structures."""
    if isinstance(node, dict):
        for k, v in node.items():
            if k.lower() in ("blk", "preset") and isinstance(v, str) and v.lower().endswith(".blk"):
                out.append(v)
            else:
                _collect_blk_paths(v, out)
    elif isinstance(node, list):
        for item in node:
            _collect_blk_paths(item, out)


@dataclass
class MissileSpec:
    missile_id: str
    blk_path: str
    name_en: str
    name_zh: str
    guidance_type: str  # IR | SARH | ARH | SACLOS | MCLOS | BEAM_RIDING | UNGUIDED
    all_aspect: bool
    has_irccm: bool
    irccm_type: str | None
    has_dl: bool
    has_iog: bool
    loft_enabled: bool

    mass_kg: float
    mass_end_kg: float
    mass_end1_kg: float
    force0_n: float
    time_fire0_s: float
    force1_n: float
    time_fire1_s: float
    fire_delay_s: float

    caliber_m: float
    length_m: float
    cx_k: float
    drag_cx: float
    wing_area_mult: float
    fins_aoa_hor: float
    cy_max_aoa: float
    load_factor_max_g: float
    req_accel_max_g: float
    time_life_s: float
    end_speed_mps: float
    mach_max: float
    distance_max_m: float
    range_max_card_m: float
    arm_distance_m: float
    fuse_delay_dist_m: float
    control_delay_s: float

    seeker_lock_rear_m: float
    seeker_lock_all_aspect_m: float
    seeker_lock_ab_m: float
    seeker_max_range_m: float
    fov_deg: float
    gimbal_limit_deg: float
    track_rate_deg_s: float

    def to_dict(self) -> dict[str, Any]:
        return asdict(self)


def _extract_missile_spec(
    missile_id: str,
    blk_path: str,
    blk_obj: dict[str, Any],
    weapon_lang: dict[str, tuple[str, str]],
) -> MissileSpec | None:
    rocket = blk_obj.get("rocket", blk_obj)
    if isinstance(rocket, list):
        rocket = rocket[0] if rocket else {}
    if not isinstance(rocket, dict):
        return None
    if rocket.get("bulletType") != "aam":
        return None

    mass = _f(rocket.get("mass"))
    if mass <= 0.0:
        return None

    # Thrust & mass stages (compatible with force/timeFire and force0/timeFire0)
    force0 = _f(rocket.get("force0"), _f(rocket.get("force")))
    time_fire0 = _f(rocket.get("timeFire0"), _f(rocket.get("timeFire")))
    force1 = _f(rocket.get("force1"))
    time_fire1 = _f(rocket.get("timeFire1"))

    mass_end = _f(rocket.get("massEnd"), mass)
    mass_end1 = _f(rocket.get("massEnd1"), mass_end)
    if time_fire1 <= 0.0 or force1 <= 0.0:
        force1 = 0.0
        time_fire1 = 0.0
        mass_end1 = mass_end

    guidance = rocket.get("guidance")
    if not isinstance(guidance, dict):
        guidance = {}

    raw_gtype = str(rocket.get("guidanceType") or "").lower()
    ir_seeker = guidance.get("irSeeker") or guidance.get("opticalSeeker") or {}
    if not isinstance(ir_seeker, dict):
        ir_seeker = {}
    radar_seeker = guidance.get("radarSeeker") or {}
    if not isinstance(radar_seeker, dict):
        radar_seeker = {}

    if radar_seeker or raw_gtype == "radar":
        gtype = "ARH" if _b(radar_seeker.get("active")) else "SARH"
    elif ir_seeker or raw_gtype in ("optical", "ir"):
        gtype = "IR"
    elif raw_gtype in ("saclos", "saclost"):
        gtype = "SACLOS"
    elif raw_gtype == "mclos":
        gtype = "MCLOS"
    elif raw_gtype == "beam":
        gtype = "BEAM_RIDING"
    else:
        # Early radio-command AAMs (e.g. X-4, AA-20)
        gtype = "MCLOS" if guidance else "UNGUIDED"

    # Seeker lock ranges & IRCCM
    all_aspect = False
    has_irccm = False
    irccm_type: str | None = None
    seeker_rear_m = 0.0
    seeker_all_m = 0.0
    seeker_ab_m = 0.0
    seeker_max_m = 0.0
    fov_deg = 0.0
    gimbal_deg = 0.0
    track_rate = 0.0

    if gtype == "IR":
        seeker_rear_m = _f(ir_seeker.get("rangeBand0"))
        seeker_all_m = _f(ir_seeker.get("rangeBand1"))
        seeker_ab_m = _f(ir_seeker.get("rangeBand2"))
        seeker_max_m = max(
            _f(ir_seeker.get("rangeMax")),
            seeker_rear_m,
            seeker_all_m,
        )
        all_aspect = seeker_all_m > 0.0
        fov_deg = _f(ir_seeker.get("fov"))
        gimbal_deg = _f(ir_seeker.get("lockAngleMax"), _f(ir_seeker.get("angleMax")))
        track_rate = _f(ir_seeker.get("rateMax"))

        band_reject = _f(ir_seeker.get("bandMaskToReject"))
        gate_w = _f(ir_seeker.get("gateWidth"))
        if band_reject > 0 or _f(ir_seeker.get("rejectionReactionTime")) > 0:
            has_irccm = True
            irccm_type = "seeker_shutdown_or_band_reject"
        elif 0.0 < fov_deg <= 2.2:
            has_irccm = True
            irccm_type = "narrow_fov"
        elif gate_w > 0.0:
            has_irccm = True
            irccm_type = "gate_width"
    elif gtype in ("SARH", "ARH"):
        receiver = radar_seeker.get("receiver")
        if not isinstance(receiver, dict):
            receiver = {}
        rec_range = _f(receiver.get("range"))
        rec_max = _f(receiver.get("rangeMax"))
        lock_dist = _f(guidance.get("lockDistance"))
        seeker_max_m = max(rec_max, rec_range, lock_dist)
        seeker_all_m = max(rec_range, lock_dist)
        seeker_rear_m = seeker_all_m
        all_aspect = True
        gimbal_deg = _f(radar_seeker.get("lockAngleMax"), _f(radar_seeker.get("angleMax")))
        track_rate = _f(radar_seeker.get("rateMax"))

    inertial = guidance.get("inertialGuidance")
    if not isinstance(inertial, dict):
        inertial = {}
    has_iog = _b(guidance.get("inertialNavigation")) or bool(inertial)
    has_dl = _b(inertial.get("datalink")) or _b(guidance.get("datalink"))

    autopilot = guidance.get("guidanceAutopilot")
    if not isinstance(autopilot, dict):
        autopilot = {}
    loft_enabled = _b(autopilot.get("loftEnabled"))
    req_accel = _f(autopilot.get("reqAccelMax"), _f(rocket.get("loadFactorMax")))
    control_delay = _f(autopilot.get("timeOut"))
    if control_delay <= 0.0:
        ttg0 = autopilot.get("timeToGain0")
        if isinstance(ttg0, list) and ttg0:
            control_delay = _f(ttg0[0])

    # Localization lookup
    bullet_name = str(rocket.get("bulletName") or missile_id).lower()
    en_name, zh_name = ("", "")
    for cand in (
        f"weapons/{bullet_name}/short",
        f"weapons/{bullet_name}",
        bullet_name,
        missile_id,
    ):
        if cand in weapon_lang and weapon_lang[cand][0]:
            en_name, zh_name = weapon_lang[cand]
            break
    if not en_name:
        en_name = bullet_name.upper()
    if not zh_name:
        zh_name = en_name

    dist_max = _f(rocket.get("maxDistance"), _f(rocket.get("distanceMax")))
    range_card = _f(rocket.get("rangeMax"), dist_max)

    return MissileSpec(
        missile_id=missile_id,
        blk_path=blk_path,
        name_en=en_name,
        name_zh=zh_name,
        guidance_type=gtype,
        all_aspect=all_aspect,
        has_irccm=has_irccm,
        irccm_type=irccm_type,
        has_dl=has_dl,
        has_iog=has_iog,
        loft_enabled=loft_enabled,
        mass_kg=mass,
        mass_end_kg=mass_end,
        mass_end1_kg=mass_end1,
        force0_n=force0,
        time_fire0_s=time_fire0,
        force1_n=force1,
        time_fire1_s=time_fire1,
        fire_delay_s=_f(rocket.get("fireDelay")),
        caliber_m=_f(rocket.get("caliber"), 0.127),
        length_m=_f(rocket.get("length")),
        cx_k=_f(rocket.get("CxK"), 2.0),
        drag_cx=_f(rocket.get("dragCx"), 0.018),
        wing_area_mult=_f(rocket.get("wingAreaMult"), 1.0),
        fins_aoa_hor=_f(rocket.get("finsAoaHor")),
        cy_max_aoa=_f(rocket.get("CyMaxAoA"), 1.3),
        load_factor_max_g=_f(rocket.get("loadFactorMax")),
        req_accel_max_g=req_accel,
        time_life_s=_f(rocket.get("timeLife"), 60.0),
        end_speed_mps=_f(rocket.get("endSpeed")),
        mach_max=_f(rocket.get("machMax")),
        distance_max_m=dist_max,
        range_max_card_m=range_card,
        arm_distance_m=_f(rocket.get("armDistance")),
        fuse_delay_dist_m=_f(rocket.get("fuseDelayDist")),
        control_delay_s=control_delay,
        seeker_lock_rear_m=seeker_rear_m,
        seeker_lock_all_aspect_m=seeker_all_m,
        seeker_lock_ab_m=seeker_ab_m,
        seeker_max_range_m=seeker_max_m,
        fov_deg=fov_deg,
        gimbal_limit_deg=gimbal_deg,
        track_rate_deg_s=track_rate,
    )


def _resolve_blk_weapons_cached(
    blk_path: str,
    parsed_cache: dict[str, Any],
    resolve_cache: dict[str, tuple[list[str], list[str]]],
    all_aam_paths_lower: set[str],
    all_bomb_paths_lower: set[str],
    depth: int = 0,
) -> tuple[list[str], list[str]]:
    """Resolve a weapon/container/preset .blk path to (missile_ids, bomb_ids) using parsed cache."""
    if depth > 4:
        return [], []
    norm = blk_path.replace("\\", "/").lstrip("/").lower()
    if norm in all_aam_paths_lower:
        return [norm.rsplit("/", 1)[-1][:-4]], []
    if norm in all_bomb_paths_lower:
        return [], [norm.rsplit("/", 1)[-1][:-4]]
    if "rocketguns/" in norm or "bombguns/" in norm or "torpedoes/" in norm:
        return [], []
    if norm in resolve_cache:
        return resolve_cache[norm]

    obj = parsed_cache.get(norm)
    if obj is None:
        resolve_cache[norm] = ([], [])
        return [], []

    sub_paths: list[str] = []
    _collect_blk_paths(obj, sub_paths)
    m_found: list[str] = []
    b_found: list[str] = []
    for sp in sub_paths:
        ms, bs = _resolve_blk_weapons_cached(
            sp,
            parsed_cache,
            resolve_cache,
            all_aam_paths_lower,
            all_bomb_paths_lower,
            depth + 1,
        )
        m_found.extend(ms)
        b_found.extend(bs)

    res = (list(dict.fromkeys(m_found)), list(dict.fromkeys(b_found)))
    resolve_cache[norm] = res
    return res


def extract_all_weapons_and_loadouts(
    aces: ReadOnlyVromfsArchive,
    char: ReadOnlyVromfsArchive | None,
    lang: ReadOnlyVromfsArchive | None,
    *,
    include_missiles: bool = True,
    include_bombs: bool = True,
) -> tuple[dict[str, MissileSpec], dict[str, dict[str, Any]], dict[str, Any], dict[str, dict[str, Any]]]:
    """Extract AAMs, bombs, and fixed-wing aircraft loadouts in one parallel pass."""
    from .extract_bombs import build_bomb_specs, filter_duplicate_default_bombs

    weapon_lang = _parse_lang_csv(
        lang.get_bytes("lang/units_weaponry.csv") if lang else None
    )
    unit_lang = _parse_lang_csv(lang.get_bytes("lang/units.csv") if lang else None)

    # 1. Parallel parse rocketguns & bombguns as requested
    raw_missiles: dict[str, MissileSpec] = {}
    all_aam_paths_lower: set[str] = set()
    if include_missiles:
        rg_entries = aces.iter_prefix("gamedata/weapons/rocketguns/", ".blk")
        rg_parsed = parallel_parse_blks(aces.path, [k for k, _ in rg_entries], archive=aces)
        for path, _ in rg_entries:
            obj = rg_parsed.get(path.lower())
            if not isinstance(obj, dict):
                continue
            mid = path.rsplit("/", 1)[-1][:-4].lower()
            spec = _extract_missile_spec(mid, path, obj, weapon_lang)
            if spec is not None:
                raw_missiles[mid] = spec
                all_aam_paths_lower.add(path.lower())

    raw_bombs: dict[str, Any] = {}
    all_bomb_paths_lower: set[str] = set()
    if include_bombs:
        raw_bombs, all_bomb_paths_lower = build_bomb_specs(aces, weapon_lang)

    # 2. Identify fixed-wing aircraft from char/config/unittags.blk
    fixed_wing_units: dict[str, str] = {}
    if char and char.get_bytes("config/unittags.blk") is not None:
        unittags = char.parse_blk("config/unittags.blk")
        if isinstance(unittags, dict):
            for uid, uinfo in unittags.items():
                if isinstance(uinfo, dict) and uinfo.get("type") == "aircraft":
                    country = str(uinfo.get("operatorCountry") or "").replace("country_", "")
                    fixed_wing_units[uid.lower()] = country

    # 3. Parallel parse all fixed-wing flightmodels
    fm_paths: list[str] = []
    for path, _ in aces.iter_prefix("gamedata/flightmodels/", ".blk"):
        if path.lower().count("/") != 2:
            continue
        raw_id_low = path.rsplit("/", 1)[-1][:-4].lower()
        if fixed_wing_units and raw_id_low not in fixed_wing_units:
            continue
        fm_paths.append(path)

    fm_parsed = parallel_parse_blks(aces.path, fm_paths, archive=aces)

    # Collect referenced preset/container .blk paths in BFS layers and parse in parallel
    fm_candidates: dict[str, list[str]] = {}
    pending_refs: set[str] = set()
    for path in fm_paths:
        fm_obj = fm_parsed.get(path.lower())
        if not isinstance(fm_obj, dict):
            continue
        cblks: list[str] = []
        for section in ("commonWeapons", "weapon_presets", "WeaponSlots"):
            if section in fm_obj:
                _collect_blk_paths(fm_obj[section], cblks)
        fm_candidates[path] = cblks
        for c in cblks:
            cl = c.replace("\\", "/").lstrip("/").lower()
            if (
                cl not in all_aam_paths_lower
                and cl not in all_bomb_paths_lower
                and "rocketguns/" not in cl
                and "bombguns/" not in cl
                and "torpedoes/" not in cl
            ):
                pending_refs.add(cl)

    ref_parsed_cache: dict[str, Any] = {}
    for _depth in range(4):
        to_fetch = [p for p in pending_refs if p not in ref_parsed_cache and aces.get_bytes(p) is not None]
        if not to_fetch:
            break
        batch = parallel_parse_blks(aces.path, to_fetch, archive=aces)
        ref_parsed_cache.update(batch)
        next_refs: set[str] = set()
        for obj in batch.values():
            sub: list[str] = []
            _collect_blk_paths(obj, sub)
            for sp in sub:
                spl = sp.replace("\\", "/").lstrip("/").lower()
                if (
                    spl not in ref_parsed_cache
                    and spl not in all_aam_paths_lower
                    and spl not in all_bomb_paths_lower
                    and "rocketguns/" not in spl
                    and "bombguns/" not in spl
                    and "torpedoes/" not in spl
                ):
                    next_refs.add(spl)
        pending_refs = next_refs

    # 4. Resolve each aircraft's missiles and bombs
    aircraft_missiles_map: dict[str, dict[str, Any]] = {}
    aircraft_bombs_map: dict[str, dict[str, Any]] = {}
    resolve_cache: dict[str, tuple[list[str], list[str]]] = {}
    mounted_missile_ids: set[str] = set()
    mounted_bomb_ids: set[str] = set()

    for path in fm_paths:
        cblks = fm_candidates.get(path)
        if not cblks:
            continue
        raw_id = path.rsplit("/", 1)[-1][:-4]
        raw_id_low = raw_id.lower()
        norm_key = normalize_model_key(raw_id)
        en_name, zh_name = unit_lang.get(
            f"{raw_id_low}_shop", unit_lang.get(raw_id_low, (raw_id, raw_id))
        )
        aliases = [raw_id_low] if raw_id_low != norm_key else []
        country = fixed_wing_units.get(raw_id_low, "")

        m_ids: list[str] = []
        b_ids: list[str] = []
        for cblk in cblks:
            rm, rb = _resolve_blk_weapons_cached(
                cblk,
                ref_parsed_cache,
                resolve_cache,
                all_aam_paths_lower,
                all_bomb_paths_lower,
            )
            for mid in rm:
                if mid.endswith("_default") and mid[:-8] in raw_missiles:
                    mid = mid[:-8]
                if mid in raw_missiles and mid not in m_ids:
                    m_ids.append(mid)
                    mounted_missile_ids.add(mid)
            for bid in rb:
                if bid.endswith("_default") and bid[:-8] in raw_bombs:
                    bid = bid[:-8]
                if bid in raw_bombs and bid not in b_ids:
                    b_ids.append(bid)
                    mounted_bomb_ids.add(bid)

        if include_missiles and m_ids:
            aircraft_missiles_map[norm_key] = {
                "model_key": norm_key,
                "raw_id": raw_id,
                "aliases": aliases,
                "name_en": en_name or raw_id,
                "name_zh": zh_name or en_name or raw_id,
                "country": country,
                "missiles": [
                    {
                        "id": mid,
                        "name_en": raw_missiles[mid].name_en,
                        "name_zh": raw_missiles[mid].name_zh,
                        "guidance_type": raw_missiles[mid].guidance_type,
                    }
                    for mid in m_ids
                ],
            }

        if include_bombs and b_ids:
            aircraft_bombs_map[norm_key] = {
                "model_key": norm_key,
                "raw_id": raw_id,
                "aliases": aliases,
                "name_en": en_name or raw_id,
                "name_zh": zh_name or en_name or raw_id,
                "country": country,
                "bombs": [
                    {
                        "id": bid,
                        "name_en": raw_bombs[bid].name_en,
                        "name_zh": raw_bombs[bid].name_zh,
                        "category": raw_bombs[bid].category,
                    }
                    for bid in b_ids
                ],
            }

    missiles_out: dict[str, MissileSpec] = {}
    if include_missiles:
        for mid, spec in sorted(raw_missiles.items()):
            if mid.endswith("_default") and mid[:-8] in raw_missiles and mid not in mounted_missile_ids:
                continue
            missiles_out[mid] = spec

    bombs_out = filter_duplicate_default_bombs(raw_bombs, mounted_bomb_ids) if include_bombs else {}
    return missiles_out, aircraft_missiles_map, bombs_out, aircraft_bombs_map


def extract_game_data(
    aces: ReadOnlyVromfsArchive,
    char: ReadOnlyVromfsArchive | None,
    lang: ReadOnlyVromfsArchive | None,
) -> tuple[dict[str, MissileSpec], dict[str, dict[str, Any]]]:
    """Extract all AAM specs and fixed-wing aircraft -> AAM mappings."""
    missiles_out, aircraft_missiles_map, _, _ = extract_all_weapons_and_loadouts(
        aces, char, lang, include_missiles=True, include_bombs=False
    )
    return missiles_out, aircraft_missiles_map
