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

  function formatVehicleShortName(raw) {
    if (!raw || typeof raw !== "string") return "";
    let s = raw.trim();
    if (!s) return "";
    s = s.replace(/^(?:us|ussr|germ|uk|jp|cn|it|fr|sw|il|usa|ger|gbr|jpn|chn|ita|fra|swe|isr)[_-]+/i, "");
    s = s.replace(/_/g, "-").toUpperCase();
    return s;
  }

  function detectFixedWingRole(live) {
    const objs = Array.isArray(live && live.objects) ? live.objects : [];
    const player = objs.find((o) => o && o.role === "player");
    const pType = String((player && player.type) || "").toLowerCase().trim();
    if (pType === "assault" || pType === "attacker") return "攻击机";
    if (pType === "bomber") return "轰炸机";
    return "战斗机";
  }

  class WTFlightHud {
    constructor(rootEl) {
      this.root = rootEl || document.getElementById("flightHudBar");
      this.active = false;
    }

    update(live, opts) {
      if (!this.root) return false;
      const lc = (live && live.lifecycle) || {};
      const tel = (live && live.telemetry) || {};
      const subMode = lc.sub_mode || "ground";
      const isActive = Boolean(live && live.status === "active");
      const isFlight = isActive && (subMode === "air" || subMode === "heli") && !lc.is_uav;

      this.active = isFlight;
      document.documentElement.classList.toggle("flight-hud-active", isFlight);
      if (!isFlight) {
        this.root.classList.add("hidden");
        return false;
      }

      this.root.classList.remove("hidden");
      const isCas = Boolean(opts && opts.isCasMode);
      const isHeli = subMode === "heli";
      const modelName = formatVehicleShortName(
        (live && live.air_envelope && live.air_envelope.display_name) || tel.vehicle_type || ""
      );
      const modelPart = modelName ? ` (${modelName})` : "";

      // Mode badge
      let modeText = "";
      if (lc.is_nuke) {
        modeText = "核载机";
      } else if (isCas) {
        modeText = isHeli ? `CAS 直升机${modelPart}` : `CAS ${detectFixedWingRole(live)}${modelPart}`;
      } else {
        modeText = isHeli ? `空战 · 直升机${modelPart}` : `空战 · ${detectFixedWingRole(live)}${modelPart}`;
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
      const stall = Boolean(tel.stall_risk);
      const overspeed = Boolean(tel.overspeed_risk);
      const afBlink = Boolean(af && (fuelLow || ohLevel === "critical" || tel.engine_overheat || pullup));

      let afStr = "";
      if (af && typeof af.dist_m === "number") {
        afStr = `机场 ${fmtDist(af.dist_m)} · ${String(af.bearing_deg ?? 0).padStart(3, "0")}°`;
      }

      // Warning pills
      const warnBadges = [];
      if (pullup) warnBadges.push('<span class="fhud-alert crit blink">拉起 PULL UP</span>');
      if (stall) warnBadges.push('<span class="fhud-alert crit blink">失速 STALL</span>');
      if (overspeed) warnBadges.push('<span class="fhud-alert warn">超速</span>');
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

      this.root.classList.toggle("has-danger", pullup || stall || fuelLow || ohLevel === "critical");

      this.root.innerHTML =
        `<span class="fhud-mode">${modeText}</span>` +
        `<span class="fhud-item"><span class="fhud-k">${spdLabel}</span><span class="fhud-v">${spdStr}</span>${spdSub ? `<span class="fhud-sub">${spdSub}</span>` : ""}</span>` +
        `<span class="fhud-item"><span class="fhud-k">${altLabel}</span><span class="fhud-v">${altStr}</span></span>` +
        `<span class="fhud-item"><span class="fhud-k">V/S</span><span class="fhud-v ${climbCls}">${climbStr}</span></span>` +
        `<span class="fhud-item"><span class="fhud-k">${thrLabel}</span><span class="fhud-v">${thrStr}</span>${wepOn ? '<span class="fhud-wep">WEP</span>' : ""}</span>` +
        `<span class="fhud-item ${fuelCls}"><span class="fhud-k">油量</span><span class="fhud-v">${fuelStr}</span></span>` +
        `<span class="fhud-item ${tempCls}"><span class="fhud-k">温度</span><span class="fhud-v">${tempStr}</span></span>` +
        (afStr ? `<span class="${afCls}">${afStr}</span>` : "") +
        (warnBadges.length ? `<span class="fhud-alerts">${warnBadges.join("")}</span>` : "");

      return true;
    }
  }

  global.WTFlightHud = WTFlightHud;
})(window);
