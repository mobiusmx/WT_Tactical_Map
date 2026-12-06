/* Compact Flight HUD Bar for Air / Heli CAS Modes (PC Web, Overlay & Mobile) */
(function (global) {
  "use strict";

  function fmtDur(sec) {
    if (typeof sec !== "number" || !Number.isFinite(sec) || sec < 0) return "";
    const s = Math.round(sec);
    const m = Math.floor(s / 60);
    const r = s % 60;
    if (m >= 60) {
      const h = Math.floor(m / 60);
      return `${h}h${String(m % 60).padStart(2, "0")}m`;
    }
    if (m > 0) return `${m}m${String(r).padStart(2, "0")}s`;
    return `${r}s`;
  }

  function fmtDist(m) {
    if (typeof m !== "number" || !Number.isFinite(m) || m < 0) return "--";
    if (m >= 10000) return `${(m / 1000).toFixed(1)}km`;
    if (m >= 1500) return `${(m / 1000).toFixed(2)}km`;
    return `${Math.round(m)}m`;
  }

  function formatBombShortBadge(bg) {
    if (!bg) return "[炸弹]";
    if (typeof bg.bomb_short_tag === "string" && bg.bomb_short_tag.trim()) {
      return `[${bg.bomb_short_tag.trim()}]`;
    }
    const nm = String(bg.bomb_name || bg.bomb_id || "炸弹")
      .replace(/\b(2000|1000|500|250)\s*lb\b/gi, "")
      .replace(/\bLDGP\b/gi, "")
      .trim()
      .replace(/\s+/g, " ");
    const shortNm = nm ? nm.slice(0, 12) : "炸弹";
    return `[${shortNm}${bg.is_retarded && !shortNm.includes("高阻") ? "·高阻" : ""}]`;
  }

  function formatVehicleShortName(raw) {
    if (!raw || typeof raw !== "string") return "";
    let s = raw.trim();
    if (!s) return "";
    const low = s.toLowerCase();
    if (/^(?:dummy_plane|unknown|unknown_fixed_wing|none|null|tankmodel[s]?|未知固定翼|未知载具|载具|陆战载具)$/.test(low) || low.startsWith("tankmodel")) {
      return "";
    }
    s = s.replace(/^(?:us|ussr|germ|uk|jp|cn|it|fr|sw|il|usa|ger|gbr|jpn|chn|ita|fra|swe|isr)[_-]+/i, "");
    s = s.replace(/_/g, "-").toUpperCase();
    return s;
  }

  function detectFixedWingRole(live) {
    const specRole = String(live?.telemetry?.aircraft_spec?.role || "").toLowerCase().trim();
    if (specRole === "strike" || specRole === "attacker") return "攻击机";
    if (specRole === "bomber") return "轰炸机";
    if (specRole === "fighter") return "战斗机";
    const objs = Array.isArray(live && live.objects) ? live.objects : [];
    const player = objs.find((o) => o && o.role === "player");
    const pType = String((player && player.type) || "").toLowerCase().trim();
    if (pType === "assault" || pType === "attacker") return "攻击机";
    if (pType === "bomber") return "轰炸机";
    return "战斗机";
  }

  // Piecewise pure-angle CDI mapping (decoupled from target distance):
  // High-precision inner zone ±3° maps to ±22% (28%~72%), outer ±3°~±12° compresses to ±22% (6%~28%, 72%~94%).
  function mapAngleToCdiPct(errDeg) {
    const e = Number(errDeg) || 0;
    const absE = Math.abs(e);
    const sign = e < 0 ? -1 : 1;
    let offset = 0;
    if (absE <= 3.0) {
      offset = (absE / 3.0) * 22.0;
    } else {
      const outer = Math.min(1.0, (absE - 3.0) / 9.0);
      offset = 22.0 + outer * 22.0;
    }
    return Math.max(6, Math.min(94, 50 + sign * offset));
  }

  // Re-entrant 3-state Schmitt trigger + maneuver unlock for CCRP countdown & green window.
  class WTCcrpStabilizer {
    constructor() {
      this.reset();
    }

    reset() {
      this.state = "IDLE";
      this.smoothTRel = null;
      this.lastTsMs = 0;
      this.lastTargetKey = "";
      this.prevPitchDeg = null;
      this.prevClimbMps = null;
      this.firedStages = { c3: false, c2: false, c1: false, drop: false };
      this._lastSnapshot = {
        state: "IDLE",
        displayTRel: null,
        inGreen: false,
        isOvershoot: false,
        cueStage: "",
      };
    }

    _rearmForCountdown(tRel) {
      if (typeof tRel === "number" && tRel > 4.2) {
        this.firedStages = { c3: false, c2: false, c1: false, drop: false };
      }
    }

    update(bg, tel, nowMs) {
      const ts = typeof nowMs === "number" && Number.isFinite(nowMs) ? nowMs : Date.now();
      if (!bg || !bg.enabled || !bg.valid || bg.dive_too_steep || !bg.target_source || bg.target_source === "none") {
        this.reset();
        return this._lastSnapshot;
      }

      const tgtKey = `${bg.target_source}:${typeof bg.target_x === "number" ? bg.target_x.toFixed(3) : ""}:${typeof bg.target_y === "number" ? bg.target_y.toFixed(3) : ""}`;
      if (this.lastTargetKey && this.lastTargetKey !== tgtKey) {
        this.reset();
      }
      this.lastTargetKey = tgtKey;

      const dtSec = this.lastTsMs > 0 ? Math.min(0.5, Math.max(0.01, (ts - this.lastTsMs) / 1000)) : 0.125;
      this.lastTsMs = ts;

      const pitchDeg = tel && typeof tel.pitch_deg === "number" && Number.isFinite(tel.pitch_deg) ? tel.pitch_deg : null;
      const climbMps = tel && typeof tel.climb_mps === "number" && Number.isFinite(tel.climb_mps) ? tel.climb_mps : null;
      let activePitch = Boolean(bg.active_pitch_maneuver);
      if (pitchDeg !== null && this.prevPitchDeg !== null && Math.abs(pitchDeg - this.prevPitchDeg) / dtSec >= 3.0) {
        activePitch = true;
      }
      if (climbMps !== null && this.prevClimbMps !== null && Math.abs(climbMps - this.prevClimbMps) >= 4.0) {
        activePitch = true;
      }
      this.prevPitchDeg = pitchDeg;
      this.prevClimbMps = climbMps;

      const rawTRel = typeof bg.time_to_release_sec === "number" && Number.isFinite(bg.time_to_release_sec)
        ? bg.time_to_release_sec
        : null;
      if (rawTRel === null) {
        this.smoothTRel = null;
        const offAxis =
          typeof bg.heading_error_deg === "number" &&
          Number.isFinite(bg.heading_error_deg) &&
          Math.abs(bg.heading_error_deg) >= 85;
        this.state = !offAxis && typeof bg.dist_to_release_m === "number" && bg.dist_to_release_m < 0 ? "OVERSHOOT" : "IDLE";
        this._lastSnapshot = {
          state: this.state,
          displayTRel: null,
          inGreen: false,
          isOvershoot: this.state === "OVERSHOOT",
          cueStage: "",
        };
        return this._lastSnapshot;
      }

      if (this.smoothTRel === null || rawTRel > 3.8) {
        this.smoothTRel = rawTRel;
      } else {
        const pred = this.smoothTRel - dtSec;
        if (activePitch || Math.abs(rawTRel - pred) > 0.35) {
          // Break lock immediately on intentional pitch maneuver or large range shift
          this.smoothTRel = rawTRel;
        } else {
          let next = pred + 0.25 * (rawTRel - pred);
          if (next > this.smoothTRel && rawTRel - this.smoothTRel < 0.20) {
            next = Math.min(this.smoothTRel, pred);
          }
          this.smoothTRel = next;
        }
      }

      const tRel = this.smoothTRel;
      const lateralBlocked = bg.lateral_zone === "red" || bg.release_blocked_reason === "lateral_off";
      const aligned = !lateralBlocked && (typeof bg.heading_error_deg !== "number" || Math.abs(bg.heading_error_deg) <= 12.0);

      if (this.state === "IDLE" || this.state === "APPROACHING") {
        if (tRel < -0.28) {
          this.state = "OVERSHOOT";
        } else if (aligned && tRel >= -0.22 && tRel <= 0.22) {
          this.state = "GREEN";
        } else {
          this.state = "APPROACHING";
        }
      } else if (this.state === "GREEN") {
        if (!aligned) {
          this.state = tRel < -0.28 ? "OVERSHOOT" : "APPROACHING";
        } else if (tRel > 0.38) {
          // Upper hysteresis: hold green across 0.22s..0.38s; only exit > +0.38s
          this.state = "APPROACHING";
          this._rearmForCountdown(tRel);
        } else if (tRel < -0.28) {
          this.state = "OVERSHOOT";
        }
      } else if (this.state === "OVERSHOOT") {
        const recapT = activePitch ? rawTRel : tRel;
        if (recapT >= -0.18) {
          this.smoothTRel = recapT;
          if (recapT <= 0.22 && aligned) {
            this.state = "GREEN";
          } else {
            this.state = "APPROACHING";
            this._rearmForCountdown(recapT);
          }
        }
      }

      // Single-shot 4-beat countdown latch: 3s -> 2s -> 1s -> 0s (drop)
      let cueStage = "";
      const effT = this.smoothTRel;
      if (effT > 4.2) {
        this.firedStages = { c3: false, c2: false, c1: false, drop: false };
      } else if (aligned) {
        if (effT <= 0.05 && effT >= -0.45) {
          if (!this.firedStages.drop) {
            cueStage = "drop";
            this.firedStages = { c3: true, c2: true, c1: true, drop: true };
          }
        } else if (effT > 0.05 && effT <= 1.0) {
          if (!this.firedStages.c1) {
            cueStage = "c1";
            this.firedStages.c3 = true;
            this.firedStages.c2 = true;
            this.firedStages.c1 = true;
          }
        } else if (effT > 1.0 && effT <= 2.0) {
          if (!this.firedStages.c2) {
            cueStage = "c2";
            this.firedStages.c3 = true;
            this.firedStages.c2 = true;
          }
        } else if (effT > 2.0 && effT <= 3.0) {
          if (!this.firedStages.c3) {
            cueStage = "c3";
            this.firedStages.c3 = true;
          }
        }
      }

      this._lastSnapshot = {
        state: this.state,
        displayTRel: Math.round(effT * 100) / 100,
        inGreen: this.state === "GREEN",
        isOvershoot: this.state === "OVERSHOOT",
        cueStage,
      };
      return this._lastSnapshot;
    }
  }

  class WTFlightHud {
    constructor(rootEl) {
      this.root = rootEl || document.getElementById("flightHudBar");
      this.active = false;
      this._cdiCurrentPct = null;
      this._cdiTargetPct = null;
      this._cdiRafId = 0;
      this._cdiLastTs = 0;
      this._ccrp = new WTCcrpStabilizer();
      this._ccrpState = this._ccrp._lastSnapshot;
    }

    getCcrpState() {
      return this._ccrpState;
    }

    _stopCdiSmoothLoop() {
      if (this._cdiRafId && typeof cancelAnimationFrame === "function") {
        cancelAnimationFrame(this._cdiRafId);
      }
      this._cdiRafId = 0;
      this._cdiLastTs = 0;
    }

    _resetCdiSmooth() {
      this._stopCdiSmoothLoop();
      this._cdiCurrentPct = null;
      this._cdiTargetPct = null;
    }

    _startCdiSmoothLoop() {
      if (this._cdiRafId || typeof requestAnimationFrame !== "function") return;
      const tick = (ts) => {
        this._cdiRafId = 0;
        if (!this.active || this._cdiTargetPct === null) return;
        if (this._cdiCurrentPct === null) {
          this._cdiCurrentPct = this._cdiTargetPct;
        } else {
          const dt = this._cdiLastTs > 0 ? Math.min(0.08, Math.max(0.004, (ts - this._cdiLastTs) / 1000)) : 1 / 60;
          const alpha = 1 - Math.exp(-dt * 18);
          this._cdiCurrentPct += (this._cdiTargetPct - this._cdiCurrentPct) * alpha;
        }
        this._cdiLastTs = ts;
        const needle = this.root?.querySelector(".fhud-bomb-cdi-needle");
        if (needle) {
          needle.style.left = `${this._cdiCurrentPct.toFixed(2)}%`;
        }
        if (Math.abs(this._cdiTargetPct - this._cdiCurrentPct) > 0.08) {
          this._cdiRafId = requestAnimationFrame(tick);
        } else {
          this._cdiCurrentPct = this._cdiTargetPct;
          if (needle) needle.style.left = `${this._cdiCurrentPct.toFixed(2)}%`;
          this._cdiLastTs = 0;
        }
      };
      this._cdiRafId = requestAnimationFrame(tick);
    }

    update(live, opts) {
      if (!this.root) return false;
      const lc = (live && live.lifecycle) || {};
      const tel = (live && live.telemetry) || {};
      const subMode = lc.sub_mode || "ground";
      const isActive = Boolean(live && live.status === "active");
      const isStrikeUcav = Boolean(lc.is_strike_ucav || tel.is_strike_ucav);
      const isReconUav = Boolean(
        lc.is_recon_uav ||
          tel.is_recon_uav ||
          ((lc.is_uav || tel.is_uav) && !isStrikeUcav)
      );
      const isFlight = isActive && (subMode === "air" || subMode === "heli") && !isReconUav;

      this.active = isFlight;
      document.documentElement.classList.toggle("flight-hud-active", isFlight);
      if (!isFlight) {
        this._resetCdiSmooth();
        this._ccrp.reset();
        this._ccrpState = this._ccrp._lastSnapshot;
        this.root.classList.add("hidden");
        return false;
      }

      this.root.classList.remove("hidden");
      const isCas = Boolean(opts && opts.isCasMode);
      const isHeli = subMode === "heli";
      const specName =
        (tel.aircraft_spec && (tel.aircraft_spec.name_zh || tel.aircraft_spec.name_en)) || "";
      const envName = live && live.air_envelope && live.air_envelope.display_name ? live.air_envelope.display_name : "";
      const modelName = specName || envName || formatVehicleShortName(tel.vehicle_type || "");
      const modelPart = modelName ? ` (${modelName})` : "";

      // Mode badge
      let modeText = "";
      if (lc.is_nuke) {
        modeText = "核载机";
      } else if (isStrikeUcav) {
        modeText = isCas ? `CAS 攻击无人机${modelPart}` : `空战 · 攻击无人机${modelPart}`;
      } else if (isCas) {
        modeText = isHeli ? `CAS 直升机${modelPart}` : `CAS ${detectFixedWingRole(live)}${modelPart}`;
      } else {
        modeText = isHeli ? `空战 · 直升机${modelPart}` : `空战 · ${detectFixedWingRole(live)}${modelPart}`;
      }
      if (!isHeli && tel.physics_mode_effective === "ab") {
        modeText += " [AB]";
      }

      // Speed: IAS / TAS / Mach
      let spdLabel = isHeli ? "空速" : typeof tel.ias_kmh === "number" ? "IAS" : "空速";
      const mainSpd =
        typeof tel.ias_kmh === "number"
          ? Math.round(tel.ias_kmh)
          : typeof tel.speed_kmh === "number"
            ? Math.round(tel.speed_kmh)
            : null;
      let spdStr = mainSpd !== null ? String(mainSpd) : "--";
      let spdSub = "";
      if (!isHeli && typeof tel.mach === "number" && tel.mach >= 0.55) {
        spdSub = `M${tel.mach.toFixed(2)}`;
      } else if (!isHeli && typeof tel.tas_kmh === "number" && mainSpd !== null && Math.abs(tel.tas_kmh - mainSpd) >= 15) {
        spdSub = `TAS ${Math.round(tel.tas_kmh)}`;
      }

      // Altitude (show AGL only when radio altitude is present and within valid range; otherwise ALT)
      const hasValidRadio =
        typeof tel.radio_alt_m === "number" &&
        Number.isFinite(tel.radio_alt_m) &&
        tel.radio_alt_m >= 0 &&
        tel.radio_alt_m <= 1550 &&
        tel.radio_alt_valid !== false;
      const altVal = hasValidRadio ? tel.radio_alt_m : tel.altitude_m;
      const altLabel = hasValidRadio ? "AGL" : "ALT";
      const altStr = typeof altVal === "number" ? `${Math.round(altVal)}m` : "--";

      // Climb rate
      let climbStr = "--";
      let climbCls = "";
      if (typeof tel.climb_mps === "number") {
        const c = tel.climb_mps;
        climbStr = `${c > 0 ? "+" : ""}${c.toFixed(1)}`;
        if (c >= 4) climbCls = "is-good";
        else if (c <= -15) climbCls = "is-crit";
        else if (c <= -6) climbCls = "is-warn";
      }

      // Throttle / Collective / WEP
      const useCol = isHeli && typeof tel.collective_pct === "number";
      const thrLabel = useCol ? "总距" : "油门";
      const thrVal = useCol ? tel.collective_pct : tel.throttle_pct;
      const thrStr = typeof thrVal === "number" ? `${Math.round(thrVal)}%` : "--";
      const wepOn = Boolean(tel.wep_active || tel.afterburner);

      // Fuel & remaining time
      const fuelLow = Boolean(tel.fuel_low);
      let fuelStr = "--";
      if (typeof tel.fuel_pct === "number") {
        fuelStr = `${Math.round(tel.fuel_pct)}%`;
        if (typeof tel.fuel_rem_sec === "number") {
          fuelStr += `·${fmtDur(tel.fuel_rem_sec)}`;
        }
      } else if (typeof tel.fuel_kg === "number") {
        fuelStr = `${Math.round(tel.fuel_kg)}kg`;
      }

      // Temperatures & overheat
      const ohLevel = tel.overheat_level || (tel.engine_overheat ? "warn" : "none");
      const tempParts = [];
      if (typeof tel.water_temp_c === "number") tempParts.push(`水${Math.round(tel.water_temp_c)}°`);
      if (typeof tel.oil_temp_c === "number") tempParts.push(`油${Math.round(tel.oil_temp_c)}°`);
      if (tempParts.length === 0 && typeof tel.engine_temp_c === "number") {
        tempParts.push(`温${Math.round(tel.engine_temp_c)}°`);
      }
      const tempStr = tempParts.length > 0 ? tempParts.join(" ") : "--";

      // Nearest friendly airfield
      const af = tel.nearest_airfield || null;
      const pullup = Boolean(tel.pullup_risk);
      const pullupCaution = Boolean(tel.pullup_caution && !pullup);
      const stall = Boolean(tel.stall_risk);
      const highG = Boolean(tel.high_g_risk);
      const overspeed = Boolean(tel.overspeed_risk);
      const afBlink = Boolean(af && (fuelLow || ohLevel === "critical" || tel.engine_overheat || pullup));

      let afStr = "";
      if (af && typeof af.dist_m === "number") {
        afStr = `机场 ${fmtDist(af.dist_m)} · ${String(af.bearing_deg ?? 0).padStart(3, "0")}°`;
      }

      // Dynamic optimal climb angle hint (fixed-wing climb/takeoff only)
      let climbAdviceHtml = "";
      const ca = tel.climb_advice;
      if (!isHeli && ca && ca.active) {
        const arrow = ca.trend === "up" ? "↑" : ca.trend === "down" ? "↓" : "✓";
        const cls = ca.trend === "hold" ? "fhud-climb-advice is-good" : "fhud-climb-advice";
        climbAdviceHtml = `<span class="${cls}" title="最佳爬升表速约 ${ca.opt_ias_kmh || "--"} km/h">爬升 ${ca.cur_deg}° (建议 ${ca.rec_deg}° ${arrow})</span>`;
      }

      // Warning pills
      const warnBadges = [];
      if (pullup) {
        const secPart =
          typeof tel.terrain_impact_sec === "number" && tel.terrain_impact_sec > 0
            ? ` ${tel.terrain_impact_sec}s`
            : "";
        if (tel.pullup_reason === "terrain_ridge" || tel.pullup_reason === "terrain_profile") {
          warnBadges.push(`<span class="fhud-alert crit blink">前方山体 PULL UP${secPart}</span>`);
        } else {
          warnBadges.push(`<span class="fhud-alert crit blink">俯冲拉起 PULL UP${secPart}</span>`);
        }
      } else if (pullupCaution) {
        const secPart =
          typeof tel.terrain_impact_sec === "number" && tel.terrain_impact_sec > 0
            ? ` ${tel.terrain_impact_sec}s`
            : "";
        const lbl =
          tel.pullup_reason === "terrain_ridge" ? `前方山体接近${secPart}` : `下降接近地面${secPart}`;
        warnBadges.push(`<span class="fhud-alert soft">${lbl}</span>`);
      }
      if (highG) warnBadges.push(`<span class="fhud-alert crit blink">${tel.high_g_hint || "过载·减速松杆"}</span>`);
      if (stall) warnBadges.push('<span class="fhud-alert crit blink">失速 STALL</span>');
      if (overspeed) warnBadges.push(`<span class="fhud-alert warn">${tel.vne_hint || "极速·减速"}</span>`);
      if (ohLevel === "critical") {
        const sec = typeof tel.overheat_sec === "number" && tel.overheat_sec > 0 ? ` ${tel.overheat_sec}s` : "";
        warnBadges.push(`<span class="fhud-alert crit blink">过热临界${sec}</span>`);
      } else if (tel.engine_overheat) {
        warnBadges.push('<span class="fhud-alert warn">过热</span>');
      }
      if (fuelLow) {
        warnBadges.push('<span class="fhud-alert crit blink">低油返航</span>');
      }

      const fuelCls = fuelLow ? "is-crit blink" : "";
      const tempCls = ohLevel === "critical" ? "is-crit blink" : ohLevel === "warn" || tel.engine_overheat ? "is-warn" : "";
      const afCls = afBlink ? "fhud-af is-blink" : "fhud-af";

      // Bombing guidance compact block
      let bombHtml = "";
      const bg = live && live.bombing_guidance ? live.bombing_guidance : null;
      if (bg && bg.enabled && !isHeli && !isStrikeUcav && !isReconUav) {
        const elevTag = bg.elev_source === "terrain_3c" ? `实测${Math.round(bg.target_elev_m || 0)}m` : "估算0m";
        const tgtDistTag =
          typeof bg.dist_to_target_m === "number" && Number.isFinite(bg.dist_to_target_m)
            ? ` 距${fmtDist(bg.dist_to_target_m)}`
            : "";
        const tgtText =
          bg.target_source === "manual"
            ? `${bg.target_name || "轰炸目标·手动标点"}${tgtDistTag}·${elevTag}`
            : bg.target_source === "ingame_marker"
              ? `${bg.target_name || "轰炸目标·游戏标点"}${tgtDistTag}·${elevTag}`
              : bg.target_source === "auto_base"
                ? `${bg.target_name || "轰炸目标·敌方基地"}${tgtDistTag}·${elevTag}`
                : `CCIP·${elevTag}`;
        const bombTag = formatBombShortBadge(bg);
        const dropM = bg.valid && typeof bg.drop_range_m === "number" ? Math.round(bg.drop_range_m) : null;
        const relM = bg.valid && typeof bg.release_range_m === "number" && bg.release_range_m > 0 ? Math.round(bg.release_range_m) : null;
        const dropStr =
          dropM !== null
            ? (relM !== null && Math.abs(relM - dropM) > 30 ? `抛程${dropM}m/环${relM}m` : `抛程${dropM}m`)
            : "--";
        const tofStr =
          bg.valid && typeof bg.time_of_flight_sec === "number" && bg.time_of_flight_sec > 0
            ? ` 滞空${bg.time_of_flight_sec.toFixed(1)}s`
            : "";

        let errHtml = "";
        let cdiHtml = "";
        if (typeof bg.heading_error_deg === "number") {
          const e = bg.heading_error_deg;
          const latZone = bg.lateral_zone || (Math.abs(e) <= 1.2 ? "green" : Math.abs(e) <= 3.0 ? "yellow" : "red");
          const latM = typeof bg.lateral_err_m === "number" ? Math.round(bg.lateral_err_m) : null;
          const latStr = latM !== null ? ` (偏${fmtDist(latM)})` : "";
          if (latZone === "green") {
            errHtml = `<span class="fhud-bomb-err is-aligned">✓ ${Math.abs(e).toFixed(1)}°${latM !== null ? ` (${fmtDist(latM)})` : ""}</span>`;
          } else {
            const arrow = e < 0 ? "←" : "→";
            const zCls = latZone === "red" ? "is-red" : "is-yellow";
            errHtml = `<span class="fhud-bomb-err ${zCls}">${arrow} ${Math.abs(e).toFixed(1)}°${latStr}</span>`;
          }

          const targetPct = mapAngleToCdiPct(e);
          this._cdiTargetPct = targetPct;
          if (this._cdiCurrentPct === null || typeof requestAnimationFrame !== "function") {
            this._cdiCurrentPct = targetPct;
          }
          const renderPct = this._cdiCurrentPct;
          cdiHtml =
            `<span class="fhud-bomb-cdi" title="分段角度偏航游标 (高精区±3° / 满量程±12°)">` +
            `<span class="fhud-bomb-cdi-center"></span>` +
            `<span class="fhud-bomb-cdi-needle is-${latZone}" style="left:${renderPct.toFixed(2)}%"></span>` +
            `</span>`;
        } else {
          this._resetCdiSmooth();
        }

        let tRelHtml = "";
        let bombCls = "fhud-bomb";
        const ccrp = this._ccrp.update(bg, tel, Date.now());
        this._ccrpState = ccrp;
        if (bg.dive_too_steep) {
          bombCls += " is-steep";
          tRelHtml = '<span class="fhud-bomb-trel is-steep">俯冲过陡·拉起</span>';
        } else if (ccrp.inGreen && bg.lateral_zone !== "red") {
          bombCls += " is-drop";
          tRelHtml = '<span class="fhud-bomb-trel">投弹 DROP!</span>';
        } else if (bg.release_blocked_reason === "lateral_off") {
          bombCls += " is-warn";
          tRelHtml = '<span class="fhud-bomb-trel is-steep">修正航向</span>';
        } else if (ccrp.isOvershoot) {
          tRelHtml = '<span class="fhud-bomb-trel">已超投弹圈</span>';
        } else if (typeof ccrp.displayTRel === "number") {
          const tr = ccrp.displayTRel;
          if (tr >= 0 && tr <= 3.5) bombCls += " is-soon";
          tRelHtml = `<span class="fhud-bomb-trel">T${tr >= 0 ? "-" : "+"}${Math.abs(tr).toFixed(1)}s</span>`;
        } else if (typeof bg.dist_to_release_m === "number") {
          const offAxis =
            typeof bg.heading_error_deg === "number" &&
            Number.isFinite(bg.heading_error_deg) &&
            Math.abs(bg.heading_error_deg) >= 85;
          if (offAxis) {
            tRelHtml = bg.dist_to_release_m >= 0
              ? `<span class="fhud-bomb-trel">转向对准 · 距投弹 ${fmtDist(bg.dist_to_release_m)}</span>`
              : '<span class="fhud-bomb-trel">转向对准</span>';
          } else {
            tRelHtml = bg.dist_to_release_m < 0
              ? '<span class="fhud-bomb-trel">已超投弹圈</span>'
              : `<span class="fhud-bomb-trel">距投弹 ${fmtDist(bg.dist_to_release_m)}</span>`;
          }
        }

        const attHintHtml = bg.attitude_unstable
          ? `<span class="fhud-bomb-att">${bg.attitude_hint || "稳住姿态"}</span>`
          : "";
        const rollCueHtml = bg.roll_level_cue
          ? `<span class="fhud-bomb-roll">${bg.roll_level_cue}</span>`
          : "";
        const bombOverHtml = bg.bomb_overspeed
          ? `<span class="fhud-alert warn blink">${bg.bomb_overspeed_hint || "超速/开减速板"}</span>`
          : "";

        bombHtml =
          `<span class="${bombCls}">` +
          `<span class="fhud-bomb-tgt">${tgtText}</span>` +
          `<span class="fhud-bomb-tag">${bombTag}</span>` +
          `<span class="fhud-bomb-spec">${dropStr}${tofStr}</span>` +
          cdiHtml +
          rollCueHtml +
          errHtml +
          tRelHtml +
          attHintHtml +
          bombOverHtml +
          `</span>`;
      } else {
        this._resetCdiSmooth();
        this._ccrp.reset();
        this._ccrpState = this._ccrp._lastSnapshot;
      }

      // Post-release active bomb impact/detonation countdown pills
      let activeBombsHtml = "";
      const activeBombs = Array.isArray(live && live.active_bombs) ? live.active_bombs : [];
      if (!isHeli && !isStrikeUcav && !isReconUav && activeBombs.length > 0) {
        const pills = activeBombs.slice(-4).map((b) => {
          if (b.just_detonated) {
            return `<span class="fhud-bomb-drop is-det blink">起爆!</span>`;
          }
          const hasFuze = typeof b.fuze_delay_sec === "number" && b.fuze_delay_sec > 0;
          const rem = hasFuze ? Number(b.remain_detonate_sec ?? 0) : Number(b.remain_impact_sec ?? 0);
          return `<span class="fhud-bomb-drop">${hasFuze ? "起爆" : "落弹"} ${Math.max(0, rem).toFixed(1)}s</span>`;
        });
        activeBombsHtml = `<span class="fhud-bomb-drops">${pills.join("")}</span>`;
      }

      this.root.classList.toggle("has-danger", pullup || highG || stall || fuelLow || ohLevel === "critical");

      this.root.innerHTML =
        `<span class="fhud-mode">${modeText}</span>` +
        `<span class="fhud-item"><span class="fhud-k">${spdLabel}</span><span class="fhud-v">${spdStr}</span>${spdSub ? `<span class="fhud-sub">${spdSub}</span>` : ""}</span>` +
        `<span class="fhud-item"><span class="fhud-k">${altLabel}</span><span class="fhud-v">${altStr}</span></span>` +
        `<span class="fhud-item"><span class="fhud-k">V/S</span><span class="fhud-v ${climbCls}">${climbStr}</span></span>` +
        climbAdviceHtml +
        `<span class="fhud-item"><span class="fhud-k">${thrLabel}</span><span class="fhud-v">${thrStr}</span>${wepOn ? '<span class="fhud-wep">WEP</span>' : ""}</span>` +
        `<span class="fhud-item ${fuelCls}"><span class="fhud-k">油量</span><span class="fhud-v">${fuelStr}</span></span>` +
        `<span class="fhud-item ${tempCls}"><span class="fhud-k">温度</span><span class="fhud-v">${tempStr}</span></span>` +
        (afStr ? `<span class="${afCls}">${afStr}</span>` : "") +
        bombHtml +
        activeBombsHtml +
        (warnBadges.length ? `<span class="fhud-alerts">${warnBadges.join("")}</span>` : "");

      if (this._cdiTargetPct !== null && this._cdiCurrentPct !== null && Math.abs(this._cdiTargetPct - this._cdiCurrentPct) > 0.08) {
        this._startCdiSmoothLoop();
      }

      return true;
    }
  }

  global.WTCcrpStabilizer = WTCcrpStabilizer;
  global.WTFlightHud = WTFlightHud;
})(window);
