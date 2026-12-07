/* Overlay Controller: ?mode=overlay, Win32 Host Sync, Interactive Drag/Resize, Hotkey Recorder & Settings */

(function (global) {
  "use strict";

  const KEY_LABELS = {
    Mouse4: "鼠标侧键4",
    Mouse5: "鼠标侧键5",
    MouseMiddle: "鼠标中键",
    Backquote: "`",
    BracketLeft: "[",
    BracketRight: "]",
    Backslash: "\\",
    Semicolon: ";",
    Quote: "'",
    Comma: ",",
    Period: ".",
    Slash: "/",
    Minus: "-",
    Equal: "=",
    NumpadAdd: "小键盘+",
    NumpadSubtract: "小键盘-",
    NumpadMultiply: "小键盘*",
    NumpadDivide: "小键盘/",
    NumpadDecimal: "小键盘.",
    NumpadEnter: "小键盘Enter",
  };

  function formatSingleKeyLabel(raw) {
    let k = String(raw || "");
    if (k.startsWith("Key") && k.length === 4) return k.slice(3);
    if (k.startsWith("Digit") && k.length === 6) return k.slice(5);
    if (KEY_LABELS[k]) return KEY_LABELS[k];
    return k;
  }

  function formatHotkeyBinding(b) {
    if (!b) return "未绑定";
    if (Array.isArray(b.keys) && b.keys.length > 0) {
      return b.keys.map((k) => formatSingleKeyLabel(k)).join("+");
    }
    if (!b.key) return "未绑定";
    const parts = [];
    if (b.ctrl) parts.push("Ctrl");
    if (b.alt) parts.push("Alt");
    if (b.shift) parts.push("Shift");
    parts.push(formatSingleKeyLabel(b.key));
    return parts.join("+");
  }

  function normalizeDomKey(e) {
    const code = e.code || "";
    if (code === "ControlLeft" || code === "ControlRight") return "Ctrl";
    if (code === "AltLeft" || code === "AltRight") return "Alt";
    if (code === "ShiftLeft" || code === "ShiftRight") return "Shift";
    if (
      /^Key[A-Z]$/.test(code) ||
      /^Digit[0-9]$/.test(code) ||
      /^F([1-9]|1[0-2])$/.test(code) ||
      /^Numpad[0-9]$/.test(code)
    ) {
      return code;
    }
    const allowed = new Set([
      "NumpadAdd",
      "NumpadSubtract",
      "NumpadMultiply",
      "NumpadDivide",
      "NumpadDecimal",
      "NumpadEnter",
      "Backquote",
      "Minus",
      "Equal",
      "BracketLeft",
      "BracketRight",
      "Backslash",
      "Semicolon",
      "Quote",
      "Comma",
      "Period",
      "Slash",
      "Tab",
      "CapsLock",
      "Space",
      "Insert",
      "Delete",
      "Home",
      "End",
      "PageUp",
      "PageDown",
    ]);
    if (allowed.has(code)) return code;
    return "";
  }

  const SVG_BG_SHOW =
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    '<rect x="3" y="4" width="18" height="16" rx="2" fill="currentColor" fill-opacity="0.22"></rect>' +
    '<path d="M3 16l5-5 4 4 3-3 6 6"></path>' +
    '<circle cx="9" cy="9" r="1.5" fill="currentColor"></circle>' +
    "</svg>";

  const SVG_BG_HIDE =
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.9" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    '<rect x="3" y="4" width="18" height="16" rx="2"></rect>' +
    '<path d="M4 20L20 4"></path>' +
    "</svg>";

  const AIR_NAVAL_RE = /(?:ship|boat|naval|navy|fleet|destroyer|cruiser|battleship|frigate|subchaser|gunboat|torpedo_boat|barge)/i;
  const AIR_HELI_RE = /(?:helicopter|heli)/i;
  const AIR_TANK_RE = /(?:tank|ground|spaa|wheeled|tracked|destroyer|spg)/i;
  const AIR_ICON_RE = /(?:fighter|bomber|assault|attacker|interceptor|plane|aircraft)/i;
  const UAV_HINT_RE = /(?:uav|ucav|drone|quadcopter|orlan|granat|forpost|predator|reaper|bayraktar|wing_loong)/i;

  function detectAirOverlayContext(live, hints) {
    if (!live || typeof live !== "object") return false;
    if (live.in_match === false) return false;
    if (live.status && live.status !== "active") return false;

    const lc = live.lifecycle || {};
    const tel = live.telemetry || {};
    const objs = Array.isArray(live.objects) ? live.objects : [];
    const playerObj = objs.find((o) => o && o.role === "player") || null;

    const subMode = String(lc.sub_mode || (hints && hints.subMode) || "").toLowerCase().trim();
    const vehType = String(tel.vehicle_type || "").toLowerCase().trim();
    const army = String(tel.army || "").toLowerCase().trim();
    const pType = playerObj ? String(playerObj.type || "").toLowerCase().trim() : "";
    const pIcon = playerObj ? String(playerObj.icon || "").toLowerCase().trim() : "";

    // Rule A: Actively piloting UAV / fixed-wing aircraft / helicopter (including ground/naval CAS)
    if (lc.is_uav || lc.is_recon_uav || lc.is_strike_ucav || tel.is_uav || tel.is_recon_uav || tel.is_strike_ucav) {
      return true;
    }
    if (UAV_HINT_RE.test(`${vehType} ${pType} ${pIcon}`)) {
      return true;
    }
    if (subMode === "air" || subMode === "heli") {
      return true;
    }

    const combinedPlayer = `${pType} ${pIcon}`.trim();
    const isNavalPlayer = AIR_NAVAL_RE.test(`${army} ${combinedPlayer} ${vehType}`);
    const isGroundPlayer =
      army === "tank" ||
      army === "ground" ||
      (!AIR_ICON_RE.test(combinedPlayer) &&
        !AIR_HELI_RE.test(combinedPlayer) &&
        (pType === "ground_model" || AIR_TANK_RE.test(combinedPlayer)));

    if (!isNavalPlayer && !isGroundPlayer) {
      if (army.includes("air") || army.includes("heli")) {
        return true;
      }
      if (
        playerObj &&
        !AIR_TANK_RE.test(combinedPlayer) &&
        (pType === "aircraft" || pType === "helicopter" || AIR_ICON_RE.test(combinedPlayer) || AIR_HELI_RE.test(combinedPlayer))
      ) {
        return true;
      }
      const specCat = String(tel.aircraft_spec?.category || "").toLowerCase();
      if (specCat === "fixed_wing" || specCat === "helicopter") {
        return true;
      }
    }

    // Rule B: Ground tanks & naval vessels never trigger air auto-restore
    if (isNavalPlayer || isGroundPlayer) {
      return false;
    }

    // Rule C: Pure air battle fallback (spawn selection / spectator)
    let hasCapZone = false;
    let hasGroundOrNavalSpawn = false;
    let hasGroundOrNavalAlly = false;
    let hasNavalObj = false;
    let hasAirObj = false;
    for (const o of objs) {
      if (!o) continue;
      const role = String(o.role || "").toLowerCase().trim();
      const tLow = String(o.type || "").toLowerCase().trim();
      const iLow = String(o.icon || "").toLowerCase().trim();
      const combined = `${tLow} ${iLow}`;
      if (role === "capture_zone") hasCapZone = true;
      if (AIR_NAVAL_RE.test(combined)) hasNavalObj = true;
      if (role === "airfield" || tLow === "airfield" || tLow === "bombing_point" || tLow === "defending_point") {
        hasAirObj = true;
      }
      if (role === "spawn_ally" || role === "spawn_enemy") {
        if (AIR_ICON_RE.test(combined) || AIR_HELI_RE.test(combined) || combined.includes("airfield")) {
          hasAirObj = true;
        } else {
          hasGroundOrNavalSpawn = true;
        }
      }
      if (role === "ally") {
        const isAirAlly =
          tLow === "aircraft" ||
          tLow === "helicopter" ||
          (!AIR_NAVAL_RE.test(combined) &&
            !AIR_TANK_RE.test(combined) &&
            (AIR_ICON_RE.test(combined) || AIR_HELI_RE.test(combined)));
        if (!isAirAlly) hasGroundOrNavalAlly = true;
      }
    }
    if (hasCapZone || hasGroundOrNavalSpawn || hasGroundOrNavalAlly || hasNavalObj) {
      return false;
    }
    if (hasAirObj) return true;
    const mi = live.map_info;
    if (mi && Array.isArray(mi.map_min) && Array.isArray(mi.map_max)) {
      const wMeters = Math.abs(Number(mi.map_max[0]) - Number(mi.map_min[0]));
      const hMeters = Math.abs(Number(mi.map_max[1]) - Number(mi.map_min[1]));
      if (wMeters >= 14000 || hMeters >= 14000) return true;
    }
    return false;
  }

  function detectGroundCasMinimapHideContext(live, hints) {
    if (!live || typeof live !== "object") return false;
    if (live.in_match === false) return false;
    if (live.status && live.status !== "active") return false;

    const lc = live.lifecycle || {};
    if (lc.overlay_hidden) return false;
    const life = String(lc.player_life_state || "").toLowerCase().trim();
    if (life === "dead" || life === "waiting_spawn" || life === "pending_dead") return false;

    const tel = live.telemetry || {};
    const objs = Array.isArray(live.objects) ? live.objects : [];
    const playerObj = objs.find((o) => o && o.role === "player") || null;

    if (hints) {
      if (hints.airFilterMode === "on" || hints.airModeActive === true || hints.lockedBattleMode === "air") {
        return false;
      }
    }

    // Never hide minimap for any UAV / UCAV (recon UAV or strike UCAV)
    if (
      lc.is_uav ||
      lc.is_recon_uav ||
      lc.is_strike_ucav ||
      tel.is_uav ||
      tel.is_recon_uav ||
      tel.is_strike_ucav ||
      Boolean(String(lc.uav_kind || tel.uav_kind || "").trim())
    ) {
      return false;
    }

    const subMode = String(lc.sub_mode || (hints && hints.subMode) || "").toLowerCase().trim();
    const vehType = String(tel.vehicle_type || "").toLowerCase().trim();
    const army = String(tel.army || "").toLowerCase().trim();
    const pType = playerObj ? String(playerObj.type || "").toLowerCase().trim() : "";
    const pIcon = playerObj ? String(playerObj.icon || "").toLowerCase().trim() : "";
    if (UAV_HINT_RE.test(`${vehType} ${pType} ${pIcon}`)) {
      return false;
    }

    const combinedPlayer = `${pType} ${pIcon}`.trim();
    const isNavalPlayer = AIR_NAVAL_RE.test(`${army} ${combinedPlayer} ${vehType}`);
    const isGroundPlayer =
      army === "tank" ||
      army === "ground" ||
      (!AIR_ICON_RE.test(combinedPlayer) &&
        !AIR_HELI_RE.test(combinedPlayer) &&
        (pType === "ground_model" || AIR_TANK_RE.test(combinedPlayer)));
    if (isNavalPlayer || isGroundPlayer) {
      return false;
    }

    const specCat = String(tel.aircraft_spec?.category || "").toLowerCase();
    const isMannedAircraft =
      subMode === "air" ||
      subMode === "heli" ||
      army.includes("air") ||
      army.includes("heli") ||
      specCat === "fixed_wing" ||
      specCat === "helicopter" ||
      Boolean(
        playerObj &&
          !AIR_TANK_RE.test(combinedPlayer) &&
          (pType === "aircraft" || pType === "helicopter" || AIR_ICON_RE.test(combinedPlayer) || AIR_HELI_RE.test(combinedPlayer))
      );
    if (!isMannedAircraft) {
      return false;
    }
    if (tel.valid === false && !playerObj) {
      return false;
    }

    // Must be a ground battle (not pure air or naval)
    let hasCapZone = false;
    let hasGroundSpawn = false;
    let hasGroundAlly = false;
    let hasNavalObj = false;
    for (const o of objs) {
      if (!o) continue;
      const role = String(o.role || "").toLowerCase().trim();
      const tLow = String(o.type || "").toLowerCase().trim();
      const iLow = String(o.icon || "").toLowerCase().trim();
      const combined = `${tLow} ${iLow}`;
      if (role === "capture_zone") hasCapZone = true;
      if (AIR_NAVAL_RE.test(combined)) hasNavalObj = true;
      if (role === "spawn_ally" || role === "spawn_enemy") {
        if (!AIR_ICON_RE.test(combined) && !AIR_HELI_RE.test(combined) && !combined.includes("airfield") && !AIR_NAVAL_RE.test(combined)) {
          hasGroundSpawn = true;
        }
      }
      if (role === "ally") {
        const isAirOrNavalAlly =
          tLow === "aircraft" ||
          tLow === "helicopter" ||
          AIR_NAVAL_RE.test(combined) ||
          (!AIR_TANK_RE.test(combined) && (AIR_ICON_RE.test(combined) || AIR_HELI_RE.test(combined)));
        if (!isAirOrNavalAlly) hasGroundAlly = true;
      }
    }

    const lockedGround = Boolean(hints && hints.lockedBattleMode === "ground");
    const subModesHasGround = Array.isArray(lc.sub_modes_used) && lc.sub_modes_used.includes("ground");
    if (hasNavalObj && !hasGroundSpawn && !hasGroundAlly && !lockedGround) {
      return false;
    }
    return Boolean(hasCapZone || hasGroundSpawn || hasGroundAlly || lockedGround || subModesHasGround);
  }

  class WTOverlayController {
    constructor(opts) {
      this.mapCanvas = opts.mapCanvas;
      this.compassBar = opts.compassBar;
      this.achievementToast = opts.achievementToast;
      this.uiStateSync = opts.uiStateSync || null;
      this.showToast = typeof opts.showToast === "function" ? opts.showToast : () => {};
      this.onAirContextChange = typeof opts.onAirContextChange === "function" ? opts.onAirContextChange : null;
      this.onGroundAlignComplete = typeof opts.onGroundAlignComplete === "function" ? opts.onGroundAlignComplete : null;

      const params = new URLSearchParams(window.location.search);
      this.isOverlayMode = params.get("mode") === "overlay";
      this.isHostMode = params.get("overlay_host") === "1";
      this.overlayToken = params.get("overlay_token") || "";

      if (this.overlayToken) {
        document.title = `WT_Tactical_Overlay_${this.overlayToken}`;
      }

      this.overlayState = null;
      this.standaloneInteractive = false;
      this.recordingTarget = null; // "visible" | "interactive" | null
      this._recordedKeys = [];
      this.lastCaptureSeq = null;
      this._boundsRaf = 0;
      this._pendingBounds = null;
      this._configTimer = 0;
      this._isDraggingMinimap = false;
      this._isResizingMinimap = false;
      this._minimapCommitHoldUntil = 0;
      this._compassEnabled = true;
      this._minimapRectSig = "";
      this._lastOverlaySig = "";
      this._stageResizeObserver = null;
      this._manualCalibrating = false;
      this._lastNonZeroBgOpacity = 0.85;
      this._consumedTwoPointSeq = null;
      this._twoPointActive = false;
      this._twoPointFirst = null;
      this._isAirOverlayContext = false;
      this._airContextInitialized = false;
      this._airPendingTarget = null;
      this._airPendingSince = 0;
      this._airLastMatchId = "";
      this._airManualBgOverride = null;
      this._airManualBgOpacity = null;
      this._airManualSyncTimer = null;
      this._latestBombingGuidance = null;
      this._manualAirMode = "auto";
      this._activeMinimapAnchor = "bottom-right";
      this._lastSyncedDockMode = null;
      this._casAutoHideMinimap = true;
      this._isGroundCasContext = false;
      this._casPendingTarget = null;
      this._casPendingSince = 0;
      this._casTempReveal = false;
      this._consumedCasTempRevealSeq = 0;
      this._casLastMatchId = "";

      this._cacheEls();
      this._ensureOverlayQuickBgToggleBtn();
      this._bindEvents();
      this._applyModeClasses();
      this._initHostMinimapRectSync();
    }

    _cacheEls() {
      this.els = {
        compassBarWrap: document.getElementById("compassBarWrap"),
        mapCanvasStage: document.getElementById("mapCanvasStage"),
        overlayAdjustChrome: document.getElementById("overlayAdjustChrome"),
        overlayDragBar: document.getElementById("overlayDragBar"),
        overlayStandaloneControls: document.getElementById("overlayStandaloneControls"),
        btnStandaloneAdjust: document.getElementById("btnStandaloneAdjust"),
        btnStandaloneExit: document.getElementById("btnStandaloneExit"),
        overlayMapDragHandle: document.getElementById("overlayMapDragHandle"),
        lblOverlayMapSizeInline: document.getElementById("lblOverlayMapSizeInline"),
        rangeOverlayMapOpacityInline: document.getElementById("rangeOverlayMapOpacityInline"),
        lblOverlayMapOpacityInline: document.getElementById("lblOverlayMapOpacityInline"),
        btnOverlayClearBombTarget: document.getElementById("btnOverlayClearBombTarget"),
        btnOverlayFitMonitor: document.getElementById("btnOverlayFitMonitor"),
        btnOverlayLockNow: document.getElementById("btnOverlayLockNow"),
        btnOverlayInlineAutoAlign: document.getElementById("btnOverlayInlineAutoAlign"),
        btnOverlayInlineTwoPointAlign: document.getElementById("btnOverlayInlineTwoPointAlign"),
        btnOverlayToggleCalibrate: document.getElementById("btnOverlayToggleCalibrate"),
        btnOverlayOpenSettings: document.getElementById("btnOverlayOpenSettings"),
        overlayTwoPointLayer: document.getElementById("overlayTwoPointLayer"),
        overlayTwoPointBanner: document.getElementById("overlayTwoPointBanner"),
        overlayTwoPointBox: document.getElementById("overlayTwoPointBox"),
        overlayCalibrateBar: document.getElementById("overlayCalibrateBar"),
        lblOverlayCalibrateInfo: document.getElementById("lblOverlayCalibrateInfo"),
        btnOverlayCalScaleDown: document.getElementById("btnOverlayCalScaleDown"),
        btnOverlayCalScaleUp: document.getElementById("btnOverlayCalScaleUp"),
        btnOverlayCalReset: document.getElementById("btnOverlayCalReset"),
        btnOverlayCalDone: document.getElementById("btnOverlayCalDone"),
        rangeOverlayInlineOpacity: document.getElementById("rangeOverlayInlineOpacity"),
        lblOverlayInlineOpacity: document.getElementById("lblOverlayInlineOpacity"),
        btnOverlayCompassUp: document.getElementById("btnOverlayCompassUp"),
        btnOverlayCompassDown: document.getElementById("btnOverlayCompassDown"),
        lblOverlayCompassYInline: document.getElementById("lblOverlayCompassYInline"),

        // Sidebar card
        overlayStatusBadge: document.getElementById("overlayStatusBadge"),
        btnToggleDesktopOverlay: document.getElementById("btnToggleDesktopOverlay"),
        btnOpenOverlaySettings: document.getElementById("btnOpenOverlaySettings"),
        btnOpenWebOverlay: document.getElementById("btnOpenWebOverlay"),
        selSidebarOverlayMonitor: document.getElementById("selSidebarOverlayMonitor"),
        lblSidebarOverlayMonitorHint: document.getElementById("lblSidebarOverlayMonitorHint"),
        btnSidebarAutoAlign: document.getElementById("btnSidebarAutoAlign"),
        btnSidebarTwoPointAlign: document.getElementById("btnSidebarTwoPointAlign"),
        chkSidebarHideMapBg: document.getElementById("chkSidebarHideMapBg"),
        chkSidebarSeeThroughAlign: document.getElementById("chkSidebarSeeThroughAlign"),
        chkSidebarAutoRestoreAirBg: document.getElementById("chkSidebarAutoRestoreAirBg"),
        chkSidebarAutoDockByMode: document.getElementById("chkSidebarAutoDockByMode"),
        chkSidebarCasAutoHideMinimap: document.getElementById("chkSidebarCasAutoHideMinimap"),
        sidebarOverlayAirRestoreHint: document.getElementById("sidebarOverlayAirRestoreHint"),
        rangeSidebarMapBgOpacity: document.getElementById("rangeSidebarMapBgOpacity"),
        lblSidebarMapBgOpacity: document.getElementById("lblSidebarMapBgOpacity"),
        rangeSidebarTacticalOpacity: document.getElementById("rangeSidebarTacticalOpacity"),
        lblSidebarTacticalOpacity: document.getElementById("lblSidebarTacticalOpacity"),
        chkSidebarDedupeNativeIcons: document.getElementById("chkSidebarDedupeNativeIcons"),
        sidebarOverlayFullscreenHint: document.getElementById("sidebarOverlayFullscreenHint"),

        // Modal
        modal: document.getElementById("overlaySettingsModal"),
        btnCloseModal: document.getElementById("btnCloseOverlayModal"),
        btnCloseModalFooter: document.getElementById("btnCloseOverlayModalFooter"),
        fullscreenWarn: document.getElementById("overlayFullscreenWarn"),
        fullscreenWarnText: document.getElementById("overlayFullscreenWarnText"),
        btnRecheckFullscreen: document.getElementById("btnRecheckFullscreen"),
        btnDismissFullscreenWarn: document.getElementById("btnDismissFullscreenWarn"),
        btnModalStartStop: document.getElementById("btnModalOverlayStartStop"),
        btnModalToggleVisible: document.getElementById("btnModalOverlayToggleVisible"),
        btnModalToggleInteractive: document.getElementById("btnModalOverlayToggleInteractive"),
        btnModalFitMonitor: document.getElementById("btnModalOverlayFitMonitor"),
        selModalOverlayMonitor: document.getElementById("selModalOverlayMonitor"),
        btnRefreshOverlayMonitors: document.getElementById("btnRefreshOverlayMonitors"),

        btnRecordHotkey1: document.getElementById("btnRecordHotkey1"),
        btnRecordHotkey2: document.getElementById("btnRecordHotkey2"),
        lblHotkey1: document.getElementById("lblHotkey1"),
        lblHotkey2: document.getElementById("lblHotkey2"),

        rangeOpacity: document.getElementById("rangeOverlayOpacity"),
        inputOpacity: document.getElementById("inputOverlayOpacity"),
        chkFloatBtnEnabled: document.getElementById("chkFloatButtonEnabled"),
        btnResetFloatBtnPos: document.getElementById("btnResetFloatButtonPos"),
        chkMinimapEnabled: document.getElementById("chkOverlayMinimapEnabled"),
        chkMinimapHideStandby: document.getElementById("chkOverlayMinimapHideStandby"),
        chkCompassEnabled: document.getElementById("chkOverlayCompassEnabled"),
        chkCompassHideStandby: document.getElementById("chkOverlayCompassHideStandby"),
        selGroundCompassMode: document.getElementById("selGroundCompassMode"),
        rangeCompassFov: document.getElementById("rangeCompassFov"),
        inputCompassFov: document.getElementById("inputCompassFov"),
        rangeCompassOffsetY: document.getElementById("rangeCompassOffsetY"),
        inputCompassOffsetY: document.getElementById("inputCompassOffsetY"),
        btnCompassNudgeUp: document.getElementById("btnCompassNudgeUp"),
        btnCompassNudgeDown: document.getElementById("btnCompassNudgeDown"),

        rangeMinimapSize: document.getElementById("rangeMinimapSize"),
        inputMinimapSize: document.getElementById("inputMinimapSize"),
        rangeMinimapX: document.getElementById("rangeMinimapX"),
        inputMinimapX: document.getElementById("inputMinimapX"),
        rangeMinimapY: document.getElementById("rangeMinimapY"),
        inputMinimapY: document.getElementById("inputMinimapY"),
        lblMinimapOffsetYTitle: document.getElementById("lblMinimapOffsetYTitle"),
        rangeMinimapOpacity: document.getElementById("rangeMinimapOpacity"),
        inputMinimapOpacity: document.getElementById("inputMinimapOpacity"),
        rangeOverlayTacticalOpacity: document.getElementById("rangeOverlayTacticalOpacity"),
        inputOverlayTacticalOpacity: document.getElementById("inputOverlayTacticalOpacity"),
        btnModalAutoAlign: document.getElementById("btnModalAutoAlign"),
        btnModalTwoPointAlign: document.getElementById("btnModalTwoPointAlign"),
        btnResetMapAlignment: document.getElementById("btnResetMapAlignment"),
        chkModalHideMapBg: document.getElementById("chkModalHideMapBg"),
        chkModalAutoRestoreAirBg: document.getElementById("chkModalAutoRestoreAirBg"),
        chkModalAutoDockByMode: document.getElementById("chkModalAutoDockByMode"),
        chkModalCasAutoHideMinimap: document.getElementById("chkModalCasAutoHideMinimap"),
        chkAutoAlignOnMatchStart: document.getElementById("chkAutoAlignOnMatchStart"),
        chkOverlaySeeThroughAlign: document.getElementById("chkOverlaySeeThroughAlign"),
        chkOverlayDedupeNativeIcons: document.getElementById("chkOverlayDedupeNativeIcons"),
        lblModalAlignmentStats: document.getElementById("lblModalAlignmentStats"),

        chkAchEnabled: document.getElementById("chkAchievementEnabled"),
        chkAchSound: document.getElementById("chkAchievementSound"),
        selAchPosition: document.getElementById("selAchievementPosition"),
        btnPreviewAchNormal: document.getElementById("btnPreviewAchNormal"),
        btnPreviewAchLegendary: document.getElementById("btnPreviewAchLegendary"),
      };
    }

    _applyModeClasses() {
      const root = document.documentElement;
      const body = document.body;
      root.classList.toggle("mode-overlay", this.isOverlayMode);
      body.classList.toggle("mode-overlay", this.isOverlayMode);
      root.classList.toggle("overlay-host", this.isOverlayMode && this.isHostMode);

      if (this.isOverlayMode) {
        // Default to standby until an active live state frame arrives
        root.classList.add("overlay-standby");
        if (this.els.overlayStandaloneControls && !this.isHostMode) {
          this.els.overlayStandaloneControls.classList.remove("hidden");
        }
        if (this.els.compassBarWrap) {
          this.els.compassBarWrap.classList.remove("hidden");
        }
        this.mapCanvas?.setOverlayMode?.(true, 0.88);
        this.compassBar?.setConfig({ visible: true, enabled: true });
      }
    }

    async _postJSON(url, payload) {
      try {
        const res = await fetch(url, {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload || {}),
        });
        const data = await res.json().catch(() => ({}));
        if (!res.ok) {
          return { ok: false, error: data.error || `HTTP ${res.status}`, data };
        }
        return { ok: true, data };
      } catch (err) {
        return { ok: false, error: err?.message || "网络错误" };
      }
    }

    _debouncedPatchConfig(patch, immediate) {
      clearTimeout(this._configTimer);
      const send = async () => {
        const res = await this._postJSON("/api/overlay/config", patch);
        if (res.ok && res.data?.overlay) {
          if (!this._isDraggingMinimap && !this._isResizingMinimap) {
            this._minimapCommitHoldUntil = 0;
          }
          this.onOverlaySnapshot(res.data.overlay);
        }
      };
      if (immediate) {
        send();
      } else {
        this._configTimer = setTimeout(send, 120);
      }
    }

    _scheduleBoundsUpdate(bounds, saveNow) {
      this._pendingBounds = { ...bounds, save: Boolean(saveNow) };
      if (this.overlayState?.config) {
        this.overlayState.config.bounds = {
          x: bounds.x,
          y: bounds.y,
          width: bounds.width,
          height: bounds.height,
        };
      }
      if (saveNow) {
        if (this._boundsRaf) {
          cancelAnimationFrame(this._boundsRaf);
          this._boundsRaf = 0;
        }
        const b = this._pendingBounds;
        this._pendingBounds = null;
        if (b) {
          return this._postJSON("/api/overlay/bounds", b);
        }
        return Promise.resolve();
      }
      if (this._boundsRaf) return;
      this._boundsRaf = requestAnimationFrame(async () => {
        this._boundsRaf = 0;
        const b = this._pendingBounds;
        this._pendingBounds = null;
        if (b) {
          await this._postJSON("/api/overlay/bounds", b);
        }
      });
    }

    async _flushPendingMinimapAndBounds() {
      if (this._boundsRaf) {
        cancelAnimationFrame(this._boundsRaf);
        this._boundsRaf = 0;
      }
      if (this._pendingBounds) {
        const b = { ...this._pendingBounds, save: true };
        this._pendingBounds = null;
        await this._postJSON("/api/overlay/bounds", b);
      }
      if (this._configTimer) {
        clearTimeout(this._configTimer);
        this._configTimer = 0;
        const cfg = this.overlayState?.config;
        if (cfg) {
          await this._postJSON("/api/overlay/config", {
            minimap_size: cfg.minimap_size,
            minimap_offset_x: cfg.minimap_offset_x,
            minimap_offset_y: cfg.minimap_offset_y,
          });
        }
      }
    }

    _bindEvents() {
      const e = this.els;

      e.btnToggleDesktopOverlay?.addEventListener("click", () => this.toggleStartStop());
      e.btnModalStartStop?.addEventListener("click", () => this.toggleStartStop());
      e.btnOpenWebOverlay?.addEventListener("click", () => {
        window.open("/?mode=overlay", "_blank", "noopener");
      });
      e.btnOpenOverlaySettings?.addEventListener("click", () => this.openSettingsModal());
      e.btnOverlayOpenSettings?.addEventListener("click", () => {
        window.open("/#overlay-settings", "_blank", "noopener");
      });

      e.btnCloseModal?.addEventListener("click", () => this.closeSettingsModal());
      e.btnCloseModalFooter?.addEventListener("click", () => this.closeSettingsModal());
      e.modal?.addEventListener("click", (ev) => {
        if (ev.target === e.modal) this.closeSettingsModal();
      });

      e.btnStandaloneAdjust?.addEventListener("click", () => {
        this.standaloneInteractive = !this.standaloneInteractive;
        this._syncInteractiveUI();
      });
      e.btnStandaloneExit?.addEventListener("click", () => {
        window.location.href = "/";
      });

      e.btnModalToggleVisible?.addEventListener("click", () => this._doAction("toggle_visible"));
      e.btnModalToggleInteractive?.addEventListener("click", async () => {
        if (this.overlayState?.interactive) {
          await this._flushPendingMinimapAndBounds();
        }
        this._doAction("toggle_interactive");
      });
      e.btnModalFitMonitor?.addEventListener("click", () => this._doAction("fit_monitor"));
      e.btnOverlayFitMonitor?.addEventListener("click", () => this._doAction("fit_monitor"));
      e.btnSidebarAutoAlign?.addEventListener("click", () => this.triggerAutoAlign());
      e.btnModalAutoAlign?.addEventListener("click", () => this.triggerAutoAlign());
      e.btnOverlayInlineAutoAlign?.addEventListener("click", () => this.triggerAutoAlign());
      e.btnSidebarTwoPointAlign?.addEventListener("click", () => this.startTwoPointAlign());
      e.btnModalTwoPointAlign?.addEventListener("click", () => this.startTwoPointAlign());
      e.btnOverlayInlineTwoPointAlign?.addEventListener("click", () => this.startTwoPointAlign());
      e.btnOverlayToggleCalibrate?.addEventListener("click", () => this.toggleManualCalibrate());
      e.btnOverlayCalScaleDown?.addEventListener("click", () => this._nudgeInnerScale(-0.005));
      e.btnOverlayCalScaleUp?.addEventListener("click", () => this._nudgeInnerScale(0.005));
      e.btnOverlayCalReset?.addEventListener("click", () => this.resetMapAlignment());
      e.btnResetMapAlignment?.addEventListener("click", () => this.resetMapAlignment());
      e.btnOverlayCalDone?.addEventListener("click", () => this.finishManualCalibrate());
      e.chkAutoAlignOnMatchStart?.addEventListener("change", () => {
        this._debouncedPatchConfig({ auto_align_on_match_start: e.chkAutoAlignOnMatchStart.checked }, true);
      });
      const onDedupeChange = (checked) => {
        if (e.chkSidebarDedupeNativeIcons) e.chkSidebarDedupeNativeIcons.checked = checked;
        if (e.chkOverlayDedupeNativeIcons) e.chkOverlayDedupeNativeIcons.checked = checked;
        this._debouncedPatchConfig({ overlay_dedupe_native_icons: checked }, true);
      };
      e.chkSidebarDedupeNativeIcons?.addEventListener("change", () => onDedupeChange(e.chkSidebarDedupeNativeIcons.checked));
      e.chkOverlayDedupeNativeIcons?.addEventListener("change", () => onDedupeChange(e.chkOverlayDedupeNativeIcons.checked));
      const onHideMapBgToggle = (checked) => {
        if (this._isAirAutoRestoreActive()) {
          if (checked) {
            this._setAirManualBgSession(0.0, true, true);
            this.showToast("空中模式：已临时隐藏底图（0% 透底，切回地面自动还原）");
          } else {
            const restore = Math.max(0.25, Math.min(1.0, this._lastNonZeroBgOpacity || 0.85));
            this._setAirManualBgSession(restore, true, true);
            this.showToast(`空中模式：已手动恢复底图 (${Math.round(restore * 100)}%)`);
          }
          this._applyEffectiveOverlayRendering();
          return;
        }
        if (e.chkSidebarHideMapBg) e.chkSidebarHideMapBg.checked = checked;
        if (e.chkModalHideMapBg) e.chkModalHideMapBg.checked = checked;
        if (checked) {
          const cur = this.overlayState?.config?.overlay_map_bg_opacity;
          if (typeof cur === "number" && cur > 0.01) {
            this._lastNonZeroBgOpacity = cur;
          }
          if (this.overlayState?.config) this.overlayState.config.overlay_map_bg_opacity = 0.0;
          this._applyEffectiveOverlayRendering();
          this._debouncedPatchConfig({ overlay_map_bg_opacity: 0.0 }, true);
          this.showToast("已隐藏悬浮窗底图（0% 透底）");
        } else {
          const restore = Math.max(0.25, Math.min(1.0, this._lastNonZeroBgOpacity || 0.85));
          if (this.overlayState?.config) {
            this.overlayState.config.overlay_map_bg_opacity = restore;
            this.overlayState.config.minimap_opacity = restore;
          }
          this._applyEffectiveOverlayRendering();
          this._debouncedPatchConfig({ overlay_map_bg_opacity: restore, minimap_opacity: restore }, true);
          this.showToast(`已恢复悬浮窗底图 (${Math.round(restore * 100)}%)`);
        }
      };
      e.chkSidebarHideMapBg?.addEventListener("change", () => onHideMapBgToggle(e.chkSidebarHideMapBg.checked));
      e.chkModalHideMapBg?.addEventListener("change", () => onHideMapBgToggle(e.chkModalHideMapBg.checked));
      const onSeeThroughToggle = (checked) => {
        if (checked) {
          this._debouncedPatchConfig({
            overlay_map_bg_opacity: 0.0,
            overlay_tactical_opacity: 0.98,
            overlay_dedupe_native_icons: true,
          }, true);
          this.showToast("已开启透底贴合模式（底图 0% + 去重原生图标）");
        } else {
          this._debouncedPatchConfig({
            overlay_map_bg_opacity: 0.88,
            overlay_dedupe_native_icons: false,
            minimap_opacity: 0.88,
          }, true);
          this.showToast("已恢复常规底图叠加模式");
        }
      };
      e.chkSidebarSeeThroughAlign?.addEventListener("change", () => onSeeThroughToggle(e.chkSidebarSeeThroughAlign.checked));
      e.chkOverlaySeeThroughAlign?.addEventListener("change", () => onSeeThroughToggle(e.chkOverlaySeeThroughAlign.checked));
      const onAutoRestoreAirBgChange = (checked) => {
        if (e.chkSidebarAutoRestoreAirBg) e.chkSidebarAutoRestoreAirBg.checked = checked;
        if (e.chkModalAutoRestoreAirBg) e.chkModalAutoRestoreAirBg.checked = checked;
        if (!checked) {
          this._setAirManualBgSession(null, true, true);
        }
        if (this.overlayState?.config) {
          this.overlayState.config.overlay_auto_restore_bg_in_air = checked;
        }
        this._applyEffectiveOverlayRendering();
        this._debouncedPatchConfig({ overlay_auto_restore_bg_in_air: checked }, true);
      };
      e.chkSidebarAutoRestoreAirBg?.addEventListener("change", () => onAutoRestoreAirBgChange(e.chkSidebarAutoRestoreAirBg.checked));
      e.chkModalAutoRestoreAirBg?.addEventListener("change", () => onAutoRestoreAirBgChange(e.chkModalAutoRestoreAirBg.checked));
      const onAutoDockByModeChange = (checked) => {
        if (e.chkSidebarAutoDockByMode) e.chkSidebarAutoDockByMode.checked = checked;
        if (e.chkModalAutoDockByMode) e.chkModalAutoDockByMode.checked = checked;
        if (this.overlayState?.config) {
          this.overlayState.config.auto_dock_by_mode = checked;
        }
        this._debouncedPatchConfig({ auto_dock_by_mode: checked }, true);
        if (checked) {
          this._lastSyncedDockMode = null;
          this._syncDockModeToBackend();
        }
      };
      e.chkSidebarAutoDockByMode?.addEventListener("change", () => onAutoDockByModeChange(e.chkSidebarAutoDockByMode.checked));
      e.chkModalAutoDockByMode?.addEventListener("change", () => onAutoDockByModeChange(e.chkModalAutoDockByMode.checked));
      const onCasAutoHideChange = (checked) => {
        const val = Boolean(checked);
        this._casAutoHideMinimap = val;
        if (!val) {
          this._casTempReveal = false;
        }
        if (e.chkSidebarCasAutoHideMinimap) e.chkSidebarCasAutoHideMinimap.checked = val;
        if (e.chkModalCasAutoHideMinimap) e.chkModalCasAutoHideMinimap.checked = val;
        if (this.isOverlayMode) {
          this._syncCasMinimapVisibility(true);
        }
        if (this.uiStateSync) {
          this.uiStateSync.patch({ cas_auto_hide_minimap: val });
        }
      };
      e.chkSidebarCasAutoHideMinimap?.addEventListener("change", () => onCasAutoHideChange(e.chkSidebarCasAutoHideMinimap.checked));
      e.chkModalCasAutoHideMinimap?.addEventListener("change", () => onCasAutoHideChange(e.chkModalCasAutoHideMinimap.checked));
      e.btnOverlayLockNow?.addEventListener("click", async () => {
        if (this._manualCalibrating) {
          await this.finishManualCalibrate();
          return;
        }
        if (this.isHostMode) {
          await this._flushPendingMinimapAndBounds();
          this._doAction("set_interactive", false);
        } else {
          this.standaloneInteractive = false;
          this._syncInteractiveUI();
        }
      });

      e.btnOverlayClearBombTarget?.addEventListener("click", (ev) => {
        ev.preventDefault();
        ev.stopPropagation();
        this._clearCurrentBombingTarget();
      });
      e.btnRecheckFullscreen?.addEventListener("click", () => this._doAction("check_fullscreen"));
      e.btnDismissFullscreenWarn?.addEventListener("click", () => this._doAction("dismiss_fullscreen_warn"));
      e.selSidebarOverlayMonitor?.addEventListener("change", () => this._onTargetMonitorSelectChange(e.selSidebarOverlayMonitor));
      e.selModalOverlayMonitor?.addEventListener("change", () => this._onTargetMonitorSelectChange(e.selModalOverlayMonitor));
      e.btnRefreshOverlayMonitors?.addEventListener("click", () => this._doAction("refresh_monitors"));

      // Opacity (foreground HUD components only; blank background stays 100% transparent)
      const applyOpacityPct = (val, immediate) => {
        const pct = Math.max(25, Math.min(100, Math.round(Number(val))));
        const op = pct / 100;
        if (this.overlayState?.config) this.overlayState.config.opacity = op;
        if (e.rangeOpacity && document.activeElement !== e.rangeOpacity) e.rangeOpacity.value = String(pct);
        if (e.inputOpacity && document.activeElement !== e.inputOpacity) e.inputOpacity.value = String(pct);
        if (e.rangeOverlayInlineOpacity && document.activeElement !== e.rangeOverlayInlineOpacity) e.rangeOverlayInlineOpacity.value = String(pct);
        if (e.lblOverlayInlineOpacity) e.lblOverlayInlineOpacity.textContent = `${pct}%`;
        document.documentElement.style.setProperty("--ov-ui-opacity", String(op));
        this._debouncedPatchConfig({ opacity: op }, Boolean(immediate));
      };
      e.rangeOpacity?.addEventListener("input", () => applyOpacityPct(e.rangeOpacity.value, false));
      e.rangeOverlayInlineOpacity?.addEventListener("input", () => applyOpacityPct(e.rangeOverlayInlineOpacity.value, false));
      this._bindNumericSlider({
        rangeEl: e.rangeOpacity,
        inputEl: e.inputOpacity,
        min: 25,
        max: 100,
        getCommitted: () => Math.round((this.overlayState?.config?.opacity ?? 0.92) * 100),
        onCommit: (val, immediate) => applyOpacityPct(val, immediate),
      });

      e.chkFloatBtnEnabled?.addEventListener("change", () => {
        this._debouncedPatchConfig({ float_button_enabled: e.chkFloatBtnEnabled.checked }, true);
      });
      e.btnResetFloatBtnPos?.addEventListener("click", () => {
        this._debouncedPatchConfig({ float_button_pos_set: false, float_button_x: 0, float_button_y: 0 }, true);
        this.showToast("桌面小浮钮位置已复位");
      });

      // Compass settings (compass_enabled & compass_hide_on_standby are shared; FOV & offset_y stay device-local)
      e.chkCompassEnabled?.addEventListener("change", () => {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ compass_enabled: e.chkCompassEnabled.checked });
        } else {
          this._debouncedPatchConfig({ compass_enabled: e.chkCompassEnabled.checked }, true);
        }
      });
      e.chkCompassHideStandby?.addEventListener("change", () => {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ compass_hide_on_standby: e.chkCompassHideStandby.checked });
        } else {
          this._debouncedPatchConfig({ compass_hide_on_standby: e.chkCompassHideStandby.checked }, true);
        }
      });
      e.selGroundCompassMode?.addEventListener("change", () => {
        const mode = e.selGroundCompassMode.value === "compact_abs" ? "compact_abs" : "tape";
        this.compassBar?.setGroundCompassMode?.(mode);
        this.uiStateSync?.patch({ ground_compass_mode: mode });
      });
      const applyCompassFov = (val, immediate) => {
        const v = Math.max(80, Math.min(160, Math.round(Number(val))));
        if (this.overlayState?.config) this.overlayState.config.compass_fov_deg = v;
        if (e.rangeCompassFov && document.activeElement !== e.rangeCompassFov) e.rangeCompassFov.value = String(v);
        if (e.inputCompassFov && document.activeElement !== e.inputCompassFov) e.inputCompassFov.value = String(v);
        this._debouncedPatchConfig({ compass_fov_deg: v }, Boolean(immediate));
      };
      e.rangeCompassFov?.addEventListener("input", () => applyCompassFov(e.rangeCompassFov.value, false));
      this._bindNumericSlider({
        rangeEl: e.rangeCompassFov,
        inputEl: e.inputCompassFov,
        min: 80,
        max: 160,
        getCommitted: () => this.overlayState?.config?.compass_fov_deg ?? 120,
        onCommit: (val, immediate) => applyCompassFov(val, immediate),
      });

      const setCompassY = (nextY, immediate) => {
        const clamped = Math.max(-40, Math.min(300, Math.round(nextY)));
        if (this.overlayState?.config) this.overlayState.config.compass_offset_y = clamped;
        if (e.rangeCompassOffsetY && document.activeElement !== e.rangeCompassOffsetY) e.rangeCompassOffsetY.value = String(clamped);
        if (e.inputCompassOffsetY && document.activeElement !== e.inputCompassOffsetY) e.inputCompassOffsetY.value = String(clamped);
        if (e.lblOverlayCompassYInline) e.lblOverlayCompassYInline.textContent = `${clamped}px`;
        document.documentElement.style.setProperty("--ov-compass-y", `${clamped}px`);
        this._debouncedPatchConfig({ compass_offset_y: clamped }, Boolean(immediate));
      };
      e.rangeCompassOffsetY?.addEventListener("input", () => setCompassY(Number(e.rangeCompassOffsetY.value), false));
      e.btnCompassNudgeUp?.addEventListener("click", () => setCompassY((this.overlayState?.config?.compass_offset_y ?? 44) - 1, true));
      e.btnCompassNudgeDown?.addEventListener("click", () => setCompassY((this.overlayState?.config?.compass_offset_y ?? 44) + 1, true));
      e.btnOverlayCompassUp?.addEventListener("click", () => setCompassY((this.overlayState?.config?.compass_offset_y ?? 44) - 1, true));
      e.btnOverlayCompassDown?.addEventListener("click", () => setCompassY((this.overlayState?.config?.compass_offset_y ?? 44) + 1, true));
      this._bindNumericSlider({
        rangeEl: e.rangeCompassOffsetY,
        inputEl: e.inputCompassOffsetY,
        min: -40,
        max: 300,
        getCommitted: () => this.overlayState?.config?.compass_offset_y ?? 44,
        onCommit: (val, immediate) => setCompassY(val, immediate),
      });

      // Minimap layout controls (enabled & hide_on_standby are shared; size/offset/opacity stay device-local)
      e.chkMinimapEnabled?.addEventListener("change", () => {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ minimap_enabled: e.chkMinimapEnabled.checked });
        } else {
          this._debouncedPatchConfig({ minimap_enabled: e.chkMinimapEnabled.checked }, true);
        }
      });
      e.chkMinimapHideStandby?.addEventListener("change", () => {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ minimap_hide_on_standby: e.chkMinimapHideStandby.checked });
        } else {
          this._debouncedPatchConfig({ minimap_hide_on_standby: e.chkMinimapHideStandby.checked }, true);
        }
      });

      const applyMinimapSize = (val, immediate) => {
        const bounds = this._getOverlayViewportBounds();
        const v = Math.max(160, Math.min(bounds.maxMapSize, Math.round(Number(val))));
        if (this.overlayState?.config) this.overlayState.config.minimap_size = v;
        if (e.rangeMinimapSize && document.activeElement !== e.rangeMinimapSize) e.rangeMinimapSize.value = String(v);
        if (e.inputMinimapSize && document.activeElement !== e.inputMinimapSize) e.inputMinimapSize.value = String(v);
        if (e.lblOverlayMapSizeInline) e.lblOverlayMapSizeInline.textContent = `${v}px`;
        document.documentElement.style.setProperty("--ov-map-size", `${v}px`);
        this.mapCanvas?.resize?.();
        this._debouncedPatchConfig({ minimap_size: v }, Boolean(immediate));
      };
      e.rangeMinimapSize?.addEventListener("input", () => applyMinimapSize(e.rangeMinimapSize.value, false));
      this._bindNumericSlider({
        rangeEl: e.rangeMinimapSize,
        inputEl: e.inputMinimapSize,
        min: 160,
        max: 2400,
        getCommitted: () => this.overlayState?.config?.minimap_size ?? 320,
        onCommit: (val, immediate) => applyMinimapSize(val, immediate),
      });

      const applyMinimapX = (val, immediate) => {
        const bounds = this._getOverlayViewportBounds();
        const v = Math.max(-200, Math.min(bounds.maxOffsetX, Math.round(Number(val))));
        if (this.overlayState?.config) this.overlayState.config.minimap_offset_x = v;
        if (e.rangeMinimapX && document.activeElement !== e.rangeMinimapX) e.rangeMinimapX.value = String(v);
        if (e.inputMinimapX && document.activeElement !== e.inputMinimapX) e.inputMinimapX.value = String(v);
        document.documentElement.style.setProperty("--ov-map-x", `${v}px`);
        this._debouncedPatchConfig({ minimap_offset_x: v }, Boolean(immediate));
      };
      e.rangeMinimapX?.addEventListener("input", () => applyMinimapX(e.rangeMinimapX.value, false));
      this._bindNumericSlider({
        rangeEl: e.rangeMinimapX,
        inputEl: e.inputMinimapX,
        min: -200,
        max: 7680,
        getCommitted: () => this.overlayState?.config?.minimap_offset_x ?? 18,
        onCommit: (val, immediate) => applyMinimapX(val, immediate),
      });

      const applyMinimapY = (val, immediate) => {
        const bounds = this._getOverlayViewportBounds();
        const v = Math.max(-200, Math.min(bounds.maxOffsetY, Math.round(Number(val))));
        if (this.overlayState?.config) this.overlayState.config.minimap_offset_y = v;
        if (e.rangeMinimapY && document.activeElement !== e.rangeMinimapY) e.rangeMinimapY.value = String(v);
        if (e.inputMinimapY && document.activeElement !== e.inputMinimapY) e.inputMinimapY.value = String(v);
        document.documentElement.style.setProperty("--ov-map-y", `${v}px`);
        this._debouncedPatchConfig({ minimap_offset_y: v }, Boolean(immediate));
      };
      e.rangeMinimapY?.addEventListener("input", () => applyMinimapY(e.rangeMinimapY.value, false));
      this._bindNumericSlider({
        rangeEl: e.rangeMinimapY,
        inputEl: e.inputMinimapY,
        min: -200,
        max: 4320,
        getCommitted: () => this.overlayState?.config?.minimap_offset_y ?? 18,
        onCommit: (val, immediate) => applyMinimapY(val, immediate),
      });

      const applyMinimapOpacityPct = (val, immediate) => {
        const pct = Math.max(0, Math.min(100, Math.round(Number(val))));
        const op = pct / 100;
        if (this._isAirAutoRestoreActive()) {
          this._setAirManualBgSession(op, true, Boolean(immediate));
          this._applyEffectiveOverlayRendering();
          return;
        }
        if (op > 0.01) this._lastNonZeroBgOpacity = op;
        if (this.overlayState?.config) {
          this.overlayState.config.overlay_map_bg_opacity = op;
          if (op >= 0.25) this.overlayState.config.minimap_opacity = op;
        }
        this._applyEffectiveOverlayRendering();
        const patch = { overlay_map_bg_opacity: op };
        if (op >= 0.25) patch.minimap_opacity = op;
        this._debouncedPatchConfig(patch, Boolean(immediate));
      };
      e.rangeMinimapOpacity?.addEventListener("input", () => applyMinimapOpacityPct(e.rangeMinimapOpacity.value, false));
      e.rangeOverlayMapOpacityInline?.addEventListener("input", () => applyMinimapOpacityPct(e.rangeOverlayMapOpacityInline.value, false));
      e.rangeOverlayMapOpacityInline?.addEventListener("change", () => applyMinimapOpacityPct(e.rangeOverlayMapOpacityInline.value, true));
      e.rangeSidebarMapBgOpacity?.addEventListener("input", () => applyMinimapOpacityPct(e.rangeSidebarMapBgOpacity.value, false));
      e.rangeSidebarMapBgOpacity?.addEventListener("change", () => applyMinimapOpacityPct(e.rangeSidebarMapBgOpacity.value, true));
      this._bindNumericSlider({
        rangeEl: e.rangeMinimapOpacity,
        inputEl: e.inputMinimapOpacity,
        min: 0,
        max: 100,
        getCommitted: () => Math.round((this.overlayState?.config?.overlay_map_bg_opacity ?? this.overlayState?.config?.minimap_opacity ?? 0.88) * 100),
        onCommit: (val, immediate) => applyMinimapOpacityPct(val, immediate),
      });

      const applyTacticalOpacityPct = (val, immediate) => {
        const pct = Math.max(20, Math.min(100, Math.round(Number(val))));
        const op = pct / 100;
        if (this.overlayState?.config) {
          this.overlayState.config.overlay_tactical_opacity = op;
        }
        if (e.rangeOverlayTacticalOpacity && document.activeElement !== e.rangeOverlayTacticalOpacity) e.rangeOverlayTacticalOpacity.value = String(pct);
        if (e.inputOverlayTacticalOpacity && document.activeElement !== e.inputOverlayTacticalOpacity) e.inputOverlayTacticalOpacity.value = String(pct);
        if (e.rangeSidebarTacticalOpacity && document.activeElement !== e.rangeSidebarTacticalOpacity) e.rangeSidebarTacticalOpacity.value = String(pct);
        if (e.lblSidebarTacticalOpacity) e.lblSidebarTacticalOpacity.textContent = `${pct}%`;
        this.mapCanvas?.setOverlayAlignmentConfig?.({ tacticalOpacity: op });
        this._debouncedPatchConfig({ overlay_tactical_opacity: op }, Boolean(immediate));
      };
      e.rangeOverlayTacticalOpacity?.addEventListener("input", () => applyTacticalOpacityPct(e.rangeOverlayTacticalOpacity.value, false));
      e.rangeSidebarTacticalOpacity?.addEventListener("input", () => applyTacticalOpacityPct(e.rangeSidebarTacticalOpacity.value, false));
      e.rangeSidebarTacticalOpacity?.addEventListener("change", () => applyTacticalOpacityPct(e.rangeSidebarTacticalOpacity.value, true));
      this._bindNumericSlider({
        rangeEl: e.rangeOverlayTacticalOpacity,
        inputEl: e.inputOverlayTacticalOpacity,
        min: 20,
        max: 100,
        getCommitted: () => Math.round((this.overlayState?.config?.overlay_tactical_opacity ?? 1.0) * 100),
        onCommit: (val, immediate) => applyTacticalOpacityPct(val, immediate),
      });

      // Achievement controls (shared across all devices)
      e.chkAchEnabled?.addEventListener("change", () => {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ achievement_enabled: e.chkAchEnabled.checked });
        } else {
          this._debouncedPatchConfig({ achievement_enabled: e.chkAchEnabled.checked }, true);
        }
      });
      e.chkAchSound?.addEventListener("change", () => {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ achievement_sound: e.chkAchSound.checked });
        } else {
          this._debouncedPatchConfig({ achievement_sound: e.chkAchSound.checked }, true);
        }
      });
      e.selAchPosition?.addEventListener("change", () => {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ achievement_position: e.selAchPosition.value });
        } else {
          this._debouncedPatchConfig({ achievement_position: e.selAchPosition.value }, true);
        }
      });
      e.btnPreviewAchNormal?.addEventListener("click", () => this.triggerPreviewAchievement("normal"));
      e.btnPreviewAchLegendary?.addEventListener("click", () => this.triggerPreviewAchievement("legendary"));

      // Hotkey Recorders & Quick Preset Chips
      e.btnRecordHotkey1?.addEventListener("click", () => this._toggleHotkeyCapture("visible"));
      e.btnRecordHotkey2?.addEventListener("click", () => this._toggleHotkeyCapture("interactive"));

      document.querySelectorAll(".hotkey-preset-chip").forEach((btn) => {
        btn.addEventListener("click", () => {
          const target = btn.getAttribute("data-target");
          const ctrl = btn.getAttribute("data-ctrl") === "1";
          const alt = btn.getAttribute("data-alt") === "1";
          const shift = btn.getAttribute("data-shift") === "1";
          const key = btn.getAttribute("data-key") || "KeyO";
          const keys = [];
          if (ctrl) keys.push("Ctrl");
          if (alt) keys.push("Alt");
          if (shift) keys.push("Shift");
          if (key) keys.push(key);
          const binding = { ctrl, alt, shift, key, keys };
          const field = target === "interactive" ? "hotkey_toggle_interactive" : "hotkey_toggle_visible";
          this._stopHotkeyCapture();
          this._debouncedPatchConfig({ [field]: binding }, true);
          this.showToast(`热键已设为 ${formatHotkeyBinding(binding)}`);
        });
      });

      window.addEventListener("keydown", (ev) => {
        if (this.recordingTarget) {
          this._handleCaptureKey(ev);
          return;
        }
        this._handleCalibrationKey(ev);
      }, true);
      window.addEventListener("mousedown", (ev) => this._handleCaptureMouse(ev), true);
      window.addEventListener("mouseup", (ev) => {
        if (this.recordingTarget && (ev.button === 1 || ev.button === 3 || ev.button === 4)) {
          ev.preventDefault();
          ev.stopPropagation();
        }
      }, true);
      window.addEventListener("auxclick", (ev) => {
        if (this.recordingTarget && (ev.button === 1 || ev.button === 3 || ev.button === 4)) {
          ev.preventDefault();
          ev.stopPropagation();
        }
      }, true);

      // Interactive Window Drag / Resize + Minimap Drag / Resize in Overlay Mode
      if (this.isOverlayMode) {
        this._bindOverlayWindowDragResize();
        this._bindMinimapDragResize();
        this._bindTwoPointAlignEvents();
      }

      if (window.location.hash === "#overlay-settings" && !this.isOverlayMode) {
        setTimeout(() => this.openSettingsModal(), 150);
      }
    }

    _bindNumericSlider({ rangeEl, inputEl, min, max, getCommitted, onCommit }) {
      if (!inputEl) return;

      const commitRaw = (rawStr, immediate) => {
        const trimmed = String(rawStr ?? "").trim();
        if (!trimmed || !/^-?\d+(\.\d+)?$/.test(trimmed)) {
          inputEl.value = String(getCommitted());
          return;
        }
        const num = Number(trimmed);
        if (!Number.isFinite(num)) {
          inputEl.value = String(getCommitted());
          return;
        }
        const clamped = Math.max(min, Math.min(max, Math.round(num)));
        inputEl.value = String(clamped);
        if (rangeEl) rangeEl.value = String(clamped);
        onCommit(clamped, immediate);
      };

      inputEl.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter") {
          ev.preventDefault();
          ev.stopPropagation();
          commitRaw(inputEl.value, true);
          inputEl.select();
          return;
        }
        if (ev.key === "Escape") {
          ev.preventDefault();
          ev.stopPropagation();
          inputEl.value = String(getCommitted());
          inputEl.blur();
          return;
        }
        if (ev.key === "ArrowUp" || ev.key === "ArrowDown") {
          ev.preventDefault();
          ev.stopPropagation();
          const step = ev.shiftKey ? 10 : 1;
          const trimmed = String(inputEl.value ?? "").trim();
          const parsed = /^-?\d+(\.\d+)?$/.test(trimmed) ? Number(trimmed) : NaN;
          const base = Number.isFinite(parsed) ? parsed : getCommitted();
          const next = Math.max(min, Math.min(max, Math.round(base + (ev.key === "ArrowUp" ? step : -step))));
          inputEl.value = String(next);
          if (rangeEl) rangeEl.value = String(next);
          onCommit(next, false);
        }
      });

      inputEl.addEventListener("blur", () => {
        commitRaw(inputEl.value, true);
      });
    }

    _getOverlayViewportBounds() {
      if (this.isOverlayMode) {
        const vw = Math.max(320, window.innerWidth || 1920);
        const vh = Math.max(240, window.innerHeight || 1080);
        return {
          vw,
          vh,
          maxMapSize: Math.max(160, Math.min(2400, Math.floor(vh * 0.85), vw - 16)),
          maxOffsetX: Math.max(160, vw - 166),
          maxOffsetY: Math.max(160, vh - 166),
        };
      }
      const mons = Array.isArray(this.overlayState?.monitors) ? this.overlayState.monitors : [];
      const activeKey = this.overlayState?.active_monitor_key || this.overlayState?.config?.active_monitor_profile || "";
      const activeMon = mons.find((m) => m.profile_key === activeKey) || mons.find((m) => m.is_primary) || mons[0];
      let vw = 1920;
      let vh = 1080;
      if (activeMon && activeMon.width > 0 && activeMon.height > 0) {
        const scale = activeMon.scale_factor >= 0.5 && activeMon.scale_factor <= 4.0 ? activeMon.scale_factor : 1;
        vw = Math.max(320, Math.round(activeMon.width / scale));
        vh = Math.max(240, Math.round(activeMon.height / scale));
      }
      return {
        vw,
        vh,
        maxMapSize: Math.max(160, Math.min(2400, Math.floor(vh * 0.85), vw - 16)),
        maxOffsetX: Math.max(1200, vw - 166),
        maxOffsetY: Math.max(900, vh - 166),
      };
    }

    _clampMinimapOffsets(rawX, rawY, mapSize) {
      const { vw, vh, maxMapSize } = this._getOverlayViewportBounds();
      const size = Math.max(160, Math.min(maxMapSize, Math.round(Number(mapSize) || 320)));
      const maxX = Math.max(0, vw - size);
      const maxY = Math.max(0, vh - size);
      return {
        x: Math.max(0, Math.min(maxX, Math.round(Number(rawX) || 0))),
        y: Math.max(0, Math.min(maxY, Math.round(Number(rawY) || 0))),
      };
    }

    _bindOverlayWindowDragResize() {
      const dragBar = this.els.overlayDragBar;
      if (dragBar) {
        dragBar.addEventListener("mousedown", (ev) => {
          if (ev.button !== 0 || ev.target.closest("button, input, label")) return;
          if (!this.isHostMode) return;
          ev.preventDefault();
          const initDpr = window.devicePixelRatio || 1;
          let prevX = ev.screenX;
          let prevY = ev.screenY;
          const cur = this.overlayState?.config?.bounds
            ? { ...this.overlayState.config.bounds }
            : {
                x: Math.round(window.screenX * initDpr),
                y: Math.round(window.screenY * initDpr),
                width: Math.round(window.outerWidth * initDpr),
                height: Math.round(window.outerHeight * initDpr),
              };
          const stepBounds = (pt, saveNow) => {
            const dpr = window.devicePixelRatio || 1;
            const dx = Math.round((pt.screenX - prevX) * dpr);
            const dy = Math.round((pt.screenY - prevY) * dpr);
            prevX = pt.screenX;
            prevY = pt.screenY;
            cur.x += dx;
            cur.y += dy;
            this._scheduleBoundsUpdate({ ...cur }, saveNow);
          };
          const onMove = (mv) => stepBounds(mv, false);
          const onUp = (up) => {
            window.removeEventListener("mousemove", onMove);
            window.removeEventListener("mouseup", onUp);
            stepBounds(up, true);
          };
          window.addEventListener("mousemove", onMove);
          window.addEventListener("mouseup", onUp);
        });
      }

      document.querySelectorAll(".ov-resize-handle").forEach((handle) => {
        handle.addEventListener("mousedown", (ev) => {
          if (ev.button !== 0 || !this.isHostMode) return;
          ev.preventDefault();
          const dir = handle.getAttribute("data-resize") || "";
          const dpr = window.devicePixelRatio || 1;
          const startX = ev.screenX;
          const startY = ev.screenY;
          const base = this.overlayState?.config?.bounds || {
            x: Math.round(window.screenX * dpr),
            y: Math.round(window.screenY * dpr),
            width: Math.round(window.outerWidth * dpr),
            height: Math.round(window.outerHeight * dpr),
          };
          const calc = (pt) => {
            const dx = Math.round((pt.screenX - startX) * dpr);
            const dy = Math.round((pt.screenY - startY) * dpr);
            let { x, y, width, height } = base;
            if (dir.includes("e")) width = Math.max(480, base.width + dx);
            if (dir.includes("s")) height = Math.max(360, base.height + dy);
            if (dir.includes("w")) {
              const nw = Math.max(480, base.width - dx);
              x = base.x + (base.width - nw);
              width = nw;
            }
            if (dir.includes("n")) {
              const nh = Math.max(360, base.height - dy);
              y = base.y + (base.height - nh);
              height = nh;
            }
            return { x, y, width, height };
          };
          const onMove = (mv) => this._scheduleBoundsUpdate(calc(mv), false);
          const onUp = (up) => {
            window.removeEventListener("mousemove", onMove);
            window.removeEventListener("mouseup", onUp);
            this._scheduleBoundsUpdate(calc(up), true);
          };
          window.addEventListener("mousemove", onMove);
          window.addEventListener("mouseup", onUp);
        });
      });
    }

    _bindMinimapDragResize() {
      const stage = this.els.mapCanvasStage;
      const readCssPx = (varName, fallback) => {
        const raw = getComputedStyle(document.documentElement).getPropertyValue(varName);
        const parsed = parseFloat(raw);
        return Number.isFinite(parsed) ? parsed : fallback;
      };
      const stopBubbleEvents = ["mousedown", "pointerdown", "click", "dblclick", "wheel"];

      // Isolate inline opacity bar / slider from canvas & stage drag without blocking slider dragging
      const inlineBar = document.getElementById("overlayMapInlineBar");
      if (inlineBar) {
        stopBubbleEvents.forEach((evtName) => {
          inlineBar.addEventListener(
            evtName,
            (ev) => {
              ev.stopPropagation();
            },
            { passive: evtName === "wheel" }
          );
        });
      }

      // Isolate drag handle & window-level adjust bar from ever reaching canvas
      if (this.els.overlayMapDragHandle) {
        ["click", "dblclick", "wheel", "pointerdown"].forEach((evtName) => {
          this.els.overlayMapDragHandle.addEventListener(
            evtName,
            (ev) => {
              ev.stopPropagation();
            },
            { passive: evtName === "wheel" }
          );
        });
      }
      if (this.els.overlayDragBar) {
        stopBubbleEvents.forEach((evtName) => {
          this.els.overlayDragBar.addEventListener(
            evtName,
            (ev) => {
              ev.stopPropagation();
            },
            { passive: evtName === "wheel" }
          );
        });
      }

      const syncMinimapLayoutControls = (size, x, y) => {
        if (typeof size === "number") {
          if (this.els.lblOverlayMapSizeInline) this.els.lblOverlayMapSizeInline.textContent = `${size}px`;
          if (this.els.rangeMinimapSize) this.els.rangeMinimapSize.value = String(size);
          if (this.els.inputMinimapSize && document.activeElement !== this.els.inputMinimapSize) {
            this.els.inputMinimapSize.value = String(size);
          }
        }
        if (typeof x === "number") {
          if (this.els.rangeMinimapX) this.els.rangeMinimapX.value = String(x);
          if (this.els.inputMinimapX && document.activeElement !== this.els.inputMinimapX) {
            this.els.inputMinimapX.value = String(x);
          }
        }
        if (typeof y === "number") {
          if (this.els.rangeMinimapY) this.els.rangeMinimapY.value = String(y);
          if (this.els.inputMinimapY && document.activeElement !== this.els.inputMinimapY) {
            this.els.inputMinimapY.value = String(y);
          }
        }
      };

      if (stage) {
        // Disable browser native HTML5 drag ghosting on the minimap container, handle, and canvas
        stage.addEventListener(
          "dragstart",
          (ev) => {
            ev.preventDefault();
            ev.stopPropagation();
          },
          true
        );

        // Capture-phase listener guarantees #mapCanvas never receives mousedown during interactive minimap drag,
        // while allowing child resize handles & inline controls to receive their own mousedown cleanly.
        stage.addEventListener(
          "mousedown",
          (ev) => {
            if (ev.button !== 0) return;
            if (!document.documentElement.classList.contains("overlay-interactive")) return;
            if (ev.target.closest(".ov-map-resize-handle, .ov-map-inline-bar, .ov-map-bg-toggle-btn, input, label, button")) {
              // Do NOT stopPropagation() in capture phase so child resize handles & slider receive mousedown!
              return;
            }
            ev.preventDefault();
            ev.stopPropagation();
            this._isDraggingMinimap = true;
            stage.classList.add("ov-dragging");

            const startX = ev.clientX;
            const startY = ev.clientY;
            const baseX = readCssPx("--ov-map-x", this.overlayState?.config?.minimap_offset_x ?? 18);
            const baseY = readCssPx("--ov-map-y", this.overlayState?.config?.minimap_offset_y ?? 18);
            let curX = baseX;
            let curY = baseY;

            const onMove = (mv) => {
              mv.stopPropagation();
              const topRight = this._isTopRightAnchor();
              const mapSize = readCssPx("--ov-map-size", this.overlayState?.config?.minimap_size ?? 320);
              const clamped = this._clampMinimapOffsets(
                baseX - (mv.clientX - startX),
                topRight ? baseY + (mv.clientY - startY) : baseY - (mv.clientY - startY),
                mapSize
              );
              curX = clamped.x;
              curY = clamped.y;
              // GPU-composited translation avoids layout reflow & transparent compositor ghosting during drag
              stage.style.transform = `translate3d(${baseX - curX}px, ${topRight ? curY - baseY : baseY - curY}px, 0)`;
            };
            const finishDrag = (up) => {
              if (up) up.stopPropagation();
              window.removeEventListener("mousemove", onMove, true);
              window.removeEventListener("mouseup", finishDrag, true);
              window.removeEventListener("blur", finishBlur);
              stage.style.transform = "";
              stage.classList.remove("ov-dragging");
              if (up) {
                const topRight = this._isTopRightAnchor();
                const mapSize = readCssPx("--ov-map-size", this.overlayState?.config?.minimap_size ?? 320);
                const clamped = this._clampMinimapOffsets(
                  baseX - (up.clientX - startX),
                  topRight ? baseY + (up.clientY - startY) : baseY - (up.clientY - startY),
                  mapSize
                );
                curX = clamped.x;
                curY = clamped.y;
              }
              document.documentElement.style.setProperty("--ov-map-x", `${curX}px`);
              document.documentElement.style.setProperty("--ov-map-y", `${curY}px`);
              if (this.overlayState?.config) {
                this.overlayState.config.minimap_offset_x = curX;
                this.overlayState.config.minimap_offset_y = curY;
              }
              syncMinimapLayoutControls(null, curX, curY);
              this._isDraggingMinimap = false;
              this._minimapCommitHoldUntil = Date.now() + 600;
              this._debouncedPatchConfig({ minimap_offset_x: curX, minimap_offset_y: curY }, true);
              this._reportMinimapRect(true);
            };
            const finishBlur = () => finishDrag(null);
            window.addEventListener("mousemove", onMove, true);
            window.addEventListener("mouseup", finishDrag, true);
            window.addEventListener("blur", finishBlur);
          },
          true
        );

        // Interactive-only mousewheel resizing of the minimap container (passes through to game when locked)
        stage.addEventListener(
          "wheel",
          (ev) => {
            if (!document.documentElement.classList.contains("overlay-interactive")) return;
            ev.preventDefault();
            ev.stopPropagation();
            if (!ev.deltaY) return;
            const step = (ev.shiftKey ? 32 : 16) * (ev.deltaY < 0 ? 1 : -1);
            const curSize = readCssPx("--ov-map-size", this.overlayState?.config?.minimap_size ?? 320);
            const bounds = this._getOverlayViewportBounds();
            const ns = Math.max(160, Math.min(bounds.maxMapSize, Math.round(curSize + step)));
            if (ns === curSize) return;
            document.documentElement.style.setProperty("--ov-map-size", `${ns}px`);
            if (this.overlayState?.config) {
              this.overlayState.config.minimap_size = ns;
            }
            syncMinimapLayoutControls(ns, null, null);
            this._minimapCommitHoldUntil = Date.now() + 600;
            this.mapCanvas?.resize?.();
            this._debouncedPatchConfig({ minimap_size: ns }, false);
            requestAnimationFrame(() => this._reportMinimapRect(false));
          },
          { capture: true, passive: false }
        );
      }

      document.querySelectorAll(".ov-map-resize-handle[data-map-resize]").forEach((handle) => {
        ["click", "dblclick", "wheel", "pointerdown"].forEach((evtName) => {
          handle.addEventListener(
            evtName,
            (ev) => {
              ev.stopPropagation();
            },
            { passive: evtName === "wheel" }
          );
        });
        handle.addEventListener(
          "mousedown",
          (ev) => {
            if (ev.button !== 0) return;
            if (!document.documentElement.classList.contains("overlay-interactive")) return;
            ev.preventDefault();
            ev.stopPropagation();
            this._isResizingMinimap = true;
            const dir = handle.getAttribute("data-map-resize") || "nw";
            const startX = ev.clientX;
            const startY = ev.clientY;
            const baseSize = readCssPx("--ov-map-size", this.overlayState?.config?.minimap_size ?? 320);
            const baseX = readCssPx("--ov-map-x", this.overlayState?.config?.minimap_offset_x ?? 18);
            const baseY = readCssPx("--ov-map-y", this.overlayState?.config?.minimap_offset_y ?? 18);

            const calc = (pt) => {
              const topRight = this._isTopRightAnchor();
              const dx = pt.clientX - startX;
              const dy = pt.clientY - startY;
              const sx = dir.includes("e") ? dx : -dx;
              const sy = dir.includes("s") ? dy : -dy;
              const deltaDrag = Math.abs(sx) >= Math.abs(sy) ? sx : sy;
              const bounds = this._getOverlayViewportBounds();
              const ns = Math.max(160, Math.min(bounds.maxMapSize, Math.round(baseSize + deltaDrag)));
              const delta = ns - baseSize;
              const rawX = dir.includes("e") ? baseX - delta : baseX;
              const rawY = topRight
                ? (dir.includes("n") ? baseY - delta : baseY)
                : (dir.includes("s") ? baseY - delta : baseY);
              const clamped = this._clampMinimapOffsets(rawX, rawY, ns);
              return { ns, nx: clamped.x, ny: clamped.y };
            };

            let lastState = { ns: baseSize, nx: baseX, ny: baseY };
            const onMove = (mv) => {
              mv.stopPropagation();
              lastState = calc(mv);
              const { ns, nx, ny } = lastState;
              const st = document.documentElement.style;
              st.setProperty("--ov-map-size", `${ns}px`);
              st.setProperty("--ov-map-x", `${nx}px`);
              st.setProperty("--ov-map-y", `${ny}px`);
              syncMinimapLayoutControls(ns, nx, ny);
              this.mapCanvas?.resize?.();
            };
            const finishResize = (up) => {
              if (up) {
                up.stopPropagation();
                lastState = calc(up);
              }
              window.removeEventListener("mousemove", onMove, true);
              window.removeEventListener("mouseup", finishResize, true);
              window.removeEventListener("blur", finishBlur);
              const { ns, nx, ny } = lastState;
              const st = document.documentElement.style;
              st.setProperty("--ov-map-size", `${ns}px`);
              st.setProperty("--ov-map-x", `${nx}px`);
              st.setProperty("--ov-map-y", `${ny}px`);
              if (this.overlayState?.config) {
                this.overlayState.config.minimap_size = ns;
                this.overlayState.config.minimap_offset_x = nx;
                this.overlayState.config.minimap_offset_y = ny;
              }
              syncMinimapLayoutControls(ns, nx, ny);
              this._isResizingMinimap = false;
              this._minimapCommitHoldUntil = Date.now() + 600;
              this.mapCanvas?.resize?.();
              this._debouncedPatchConfig({ minimap_size: ns, minimap_offset_x: nx, minimap_offset_y: ny }, true);
              this._reportMinimapRect(true);
            };
            const finishBlur = () => finishResize(null);
            window.addEventListener("mousemove", onMove, true);
            window.addEventListener("mouseup", finishResize, true);
            window.addEventListener("blur", finishBlur);
          },
          true
        );
      });
    }

    syncTacticalPrefs(prefs) {
      if (this.isOverlayMode || !prefs) return;
      this._debouncedPatchConfig(prefs, true);
    }

    _toggleHotkeyCapture(target) {
      if (this.recordingTarget === target) {
        this._stopHotkeyCapture();
        return;
      }
      this.recordingTarget = target;
      this._recordedKeys = [];
      this._updateRecorderButtons();
      this._postJSON("/api/overlay/hotkey_capture", { capturing: true });
    }

    _stopHotkeyCapture() {
      if (!this.recordingTarget) return;
      this.recordingTarget = null;
      this._recordedKeys = [];
      this._updateRecorderButtons();
      this._postJSON("/api/overlay/hotkey_capture", { capturing: false });
    }

    _formatRecordingPrompt() {
      if (this._recordedKeys.length > 0) {
        const preview = this._recordedKeys.map((k) => formatSingleKeyLabel(k)).join("+");
        return `录制中: ${preview} (按ESC保存退出)`;
      }
      return "录制中: [请按键...] (按ESC保存退出)";
    }

    _updateRecorderButtons() {
      const { btnRecordHotkey1, btnRecordHotkey2 } = this.els;
      const promptText = this._formatRecordingPrompt();
      if (btnRecordHotkey1) {
        const active = this.recordingTarget === "visible";
        btnRecordHotkey1.classList.toggle("recording", active);
        btnRecordHotkey1.textContent = active ? promptText : "重新录制热键";
      }
      if (btnRecordHotkey2) {
        const active = this.recordingTarget === "interactive";
        btnRecordHotkey2.classList.toggle("recording", active);
        btnRecordHotkey2.textContent = active ? promptText : "重新录制热键";
      }
    }

    _appendRecordedKey(key) {
      if (!this.recordingTarget || !key) return;
      if (!this._recordedKeys.includes(key)) {
        if (this._recordedKeys.length >= 3) {
          this.showToast("最多支持 3 键组合，按 Backspace 清空或 ESC 保存");
          return;
        }
        this._recordedKeys.push(key);
        this._updateRecorderButtons();
      }
    }

    _commitRecordedHotkey(binding) {
      const target = this.recordingTarget;
      if (!target) return;
      this.recordingTarget = null;
      this._recordedKeys = [];
      this._updateRecorderButtons();
      const field = target === "interactive" ? "hotkey_toggle_interactive" : "hotkey_toggle_visible";
      this._debouncedPatchConfig({ [field]: binding }, true);
      this.showToast(`热键已更新为 ${formatHotkeyBinding(binding)}`);
    }

    _handleCaptureKey(ev) {
      if (!this.recordingTarget) return;
      ev.preventDefault();
      ev.stopPropagation();
      if (ev.code === "Escape") {
        if (this._recordedKeys.length > 0) {
          const keys = [...this._recordedKeys];
          this._postJSON("/api/overlay/hotkey_capture", { capturing: false });
          this._commitRecordedHotkey({ keys });
        } else {
          this._stopHotkeyCapture();
          this.showToast("已取消热键录制");
        }
        return;
      }
      if (ev.code === "Backspace" || ev.code === "Delete") {
        this._recordedKeys = [];
        this._updateRecorderButtons();
        return;
      }
      const key = normalizeDomKey(ev);
      if (!key) return;
      this._appendRecordedKey(key);
    }

    _handleCaptureMouse(ev) {
      if (!this.recordingTarget) return;
      let key = "";
      if (ev.button === 1) key = "MouseMiddle";
      else if (ev.button === 3) key = "Mouse4";
      else if (ev.button === 4) key = "Mouse5";
      if (key) {
        ev.preventDefault();
        ev.stopPropagation();
        this._appendRecordedKey(key);
        return;
      }
      if (ev.button === 0) {
        const activeBtn =
          this.recordingTarget === "interactive" ? this.els.btnRecordHotkey2 : this.els.btnRecordHotkey1;
        const targetEl = ev.target;
        const clickedActiveBtn = Boolean(
          activeBtn && targetEl && (targetEl === activeBtn || (typeof activeBtn.contains === "function" && activeBtn.contains(targetEl)))
        );
        if (!clickedActiveBtn) {
          this._stopHotkeyCapture();
        }
      }
    }

    async toggleStartStop() {
      const running = Boolean(this.overlayState?.running);
      if (running) {
        const res = await this._postJSON("/api/overlay/stop", {});
        if (res.ok && res.data?.overlay) this.onOverlaySnapshot(res.data.overlay);
        this.showToast("已关闭桌面透明悬浮窗");
      } else {
        this.showToast("正在启动桌面透明悬浮窗…");
        const res = await this._postJSON("/api/overlay/start", {});
        if (!res.ok) {
          this.showToast(res.error || "启动桌面悬浮窗失败", true);
        } else {
          if (res.data?.overlay) this.onOverlaySnapshot(res.data.overlay);
          this.showToast("桌面透明悬浮窗已启动（默认锁定外框，内图可滚轮/拖拽）");
        }
      }
    }

    async _doAction(action, value) {
      const payload = { action };
      if (typeof value === "boolean") payload.value = value;
      const res = await this._postJSON("/api/overlay/action", payload);
      if (res.ok && res.data?.overlay) {
        this.onOverlaySnapshot(res.data.overlay);
      }
    }

    async startTwoPointAlign() {
      if (!this.overlayState?.running) {
        this.showToast("请先启动桌面透明悬浮窗后再使用两点框选贴合", true);
        return;
      }
      if (this.isOverlayMode) {
        this._enterTwoPointAlignMode();
        return;
      }
      const res = await this._postJSON("/api/overlay/action", { action: "start_two_point_align" });
      if (!res.ok) {
        this.showToast(res.error || "启动两点框选失败", true);
        return;
      }
      if (res.data?.overlay) this.onOverlaySnapshot(res.data.overlay);
      this.showToast("请在游戏屏上依次点击小地图【左上角】和【右下角】顶点（按 Esc 取消）");
    }

    _bindTwoPointAlignEvents() {
      const layer = this.els.overlayTwoPointLayer;
      if (!layer) return;

      const updateBox = (p1, p2) => {
        const box = this.els.overlayTwoPointBox;
        if (!box) return;
        const size = Math.max(12, Math.round((Math.abs(p2.x - p1.x) + Math.abs(p2.y - p1.y)) * 0.5));
        const left = p2.x >= p1.x ? p1.x : p1.x - size;
        const top = p2.y >= p1.y ? p1.y : p1.y - size;
        box.style.left = `${left}px`;
        box.style.top = `${top}px`;
        box.style.width = `${size}px`;
        box.style.height = `${size}px`;
        box.classList.remove("hidden");
      };

      layer.addEventListener("mousemove", (ev) => {
        if (!this._twoPointActive || !this._twoPointFirst) return;
        updateBox(this._twoPointFirst, { x: ev.clientX, y: ev.clientY });
      });

      layer.addEventListener("mousedown", async (ev) => {
        if (!this._twoPointActive) return;
        if (ev.button === 2) {
          ev.preventDefault();
          ev.stopPropagation();
          await this._cancelTwoPointAlignMode();
          return;
        }
        if (ev.button !== 0) return;
        ev.preventDefault();
        ev.stopPropagation();

        if (!this._twoPointFirst) {
          this._twoPointFirst = { x: ev.clientX, y: ev.clientY };
          if (this.els.overlayTwoPointBanner) {
            this.els.overlayTwoPointBanner.textContent = "步骤 2/2：请点击游戏原生小地图的【右下角顶点】（右键或 Esc 取消）";
          }
          updateBox(this._twoPointFirst, this._twoPointFirst);
          return;
        }

        const p1 = this._twoPointFirst;
        const p2 = { x: ev.clientX, y: ev.clientY };
        const rawW = Math.abs(p2.x - p1.x);
        const rawH = Math.abs(p2.y - p1.y);
        if (rawW < 40 || rawH < 40) {
          this._twoPointFirst = null;
          this.els.overlayTwoPointBox?.classList.add("hidden");
          if (this.els.overlayTwoPointBanner) {
            this.els.overlayTwoPointBanner.textContent = "选区过小，请重新点击原生小地图【左上角顶点】和【右下角顶点】";
          }
          return;
        }

        const bounds = this._getOverlayViewportBounds();
        const size = Math.max(160, Math.min(bounds.maxMapSize, Math.round((rawW + rawH) * 0.5)));
        const left = Math.min(p1.x, p2.x);
        const top = Math.min(p1.y, p2.y);
        const topRight = this._isTopRightAnchor();
        const clamped = this._clampMinimapOffsets(
          bounds.vw - (left + size),
          topRight ? top : bounds.vh - (top + size),
          size
        );

        this._exitTwoPointAlignLayer();
        if (this.overlayState?.config) {
          this.overlayState.config.minimap_size = size;
          this.overlayState.config.minimap_offset_x = clamped.x;
          this.overlayState.config.minimap_offset_y = clamped.y;
          this.overlayState.config.map_inner_scale = 1.0;
          this.overlayState.config.map_inner_offset_x = 0;
          this.overlayState.config.map_inner_offset_y = 0;
        }
        const st = document.documentElement.style;
        st.setProperty("--ov-map-size", `${size}px`);
        st.setProperty("--ov-map-x", `${clamped.x}px`);
        st.setProperty("--ov-map-y", `${clamped.y}px`);
        this.mapCanvas?.setOverlayAlignmentConfig?.({
          mapInnerScale: 1.0,
          mapInnerOffsetX: 0,
          mapInnerOffsetY: 0,
        });
        this.mapCanvas?.resize?.();

        if (this.isHostMode) {
          await this._postJSON("/api/overlay/action", { action: "finish_two_point_align" });
        }
        const isGroundAlign = !topRight && this.getEffectiveDockMode() !== "air";
        await this._postJSON("/api/overlay/config", {
          minimap_size: size,
          minimap_offset_x: clamped.x,
          minimap_offset_y: clamped.y,
          map_inner_scale: 1.0,
          map_inner_offset_x: 0,
          map_inner_offset_y: 0,
          ...(isGroundAlign ? { minimap_follow_player: false, minimap_heading_up: false } : {}),
        });
        if (isGroundAlign) {
          this._disableFollowForGroundAlign("two_point_align");
        }
        this.toggleManualCalibrate(true);
        this.showToast(`框选已定位 (${size}px)，请用半透明底图核对后点击「完成锁定」`);
      });

      window.addEventListener("keydown", (ev) => {
        if (this._twoPointActive && ev.key === "Escape") {
          ev.preventDefault();
          ev.stopPropagation();
          this._cancelTwoPointAlignMode();
        }
      }, true);
    }

    _enterTwoPointAlignMode() {
      if (!this.isOverlayMode || !this.els.overlayTwoPointLayer) return;
      this._twoPointActive = true;
      this._twoPointFirst = null;
      this.els.overlayTwoPointBox?.classList.add("hidden");
      if (this.els.overlayTwoPointBanner) {
        this.els.overlayTwoPointBanner.textContent = "步骤 1/2：请点击游戏原生小地图的【左上角顶点】（右键或 Esc 取消）";
      }
      this.els.overlayTwoPointLayer.classList.remove("hidden");
      this._applyEffectiveOverlayRendering();
    }

    _exitTwoPointAlignLayer() {
      this._twoPointActive = false;
      this._twoPointFirst = null;
      this.els.overlayTwoPointBox?.classList.add("hidden");
      this.els.overlayTwoPointLayer?.classList.add("hidden");
      this._applyEffectiveOverlayRendering();
    }

    async _cancelTwoPointAlignMode() {
      this._exitTwoPointAlignLayer();
      if (this.isHostMode) {
        await this._postJSON("/api/overlay/action", { action: "cancel_two_point_align" });
      }
      this.showToast("已取消两点框选贴合");
    }

    async triggerAutoAlign() {
      const dockMode = this.getEffectiveDockMode();
      this.showToast(
        dockMode === "air"
          ? "正在截取目标屏右上角并识别空战小地图…"
          : "正在截取目标屏并识别游戏原生小地图…"
      );
      const res = await this._postJSON("/api/overlay/auto_align", { dock_mode: dockMode });
      if (!res.ok) {
        const m = res.data?.match;
        let msg = res.error || "自动贴合失败";
        if (m && m.monitor_width > 0 && m.monitor_height > 0 && !msg.includes("目标屏")) {
          const pct = Math.round((m.score || 0) * 100);
          const thr = Math.round((m.threshold || 0.3) * 100);
          const dpiPct = Math.round((m.monitor_scale || 1) * 100);
          const cropPart = m.crop_detected && typeof m.crop_best_score === "number"
            ? ` · 最高子窗 ${Math.round(m.crop_best_score * 100)}%`
            : "";
          msg = `${msg} [目标屏 ${m.monitor_width}×${m.monitor_height}@${dpiPct}% · 相关 ${pct}%/阈值 ${thr}%${cropPart}]`;
        }
        if (!msg.includes("两点框选")) {
          msg += "，可改用「两点框选贴合」";
        }
        this.showToast(msg, true);
        if (res.data?.overlay) this.onOverlaySnapshot(res.data.overlay);
        return;
      }
      if (res.data?.overlay) this.onOverlaySnapshot(res.data.overlay);
      const match = res.data?.match;
      const isGroundAlign =
        dockMode !== "air" &&
        (match?.anchor || res.data?.overlay?.config?.minimap_anchor) !== "top-right";
      if (isGroundAlign) {
        this._disableFollowForGroundAlign("auto_align");
      } else if (this.isOverlayMode) {
        this.mapCanvas?.resetOverlayView?.();
      }
      const pct = match && typeof match.score === "number" ? Math.round(match.score * 100) : 0;
      const ms = match && typeof match.elapsed_ms === "number" ? match.elapsed_ms : 0;
      const dpr = Number(match?.monitor_scale) || Number(window.devicePixelRatio) || 1;
      const logSz = match?.minimap_size || this.overlayState?.config?.minimap_size || 0;
      const physW = match?.box_rect ? Math.max(0, (match.box_rect.Right || 0) - (match.box_rect.Left || 0)) : Math.round(logSz * dpr);
      const dpiPct = Math.round(dpr * 100);
      const cornerLabel = (match?.anchor || this.overlayState?.config?.minimap_anchor) === "top-right" ? "右上角" : "右下角";
      const cropNote = match?.crop_detected && match?.crop_fraction > 0
        ? ` · 局部视口 ${Math.round(match.crop_fraction * 100)}% (${(match.map_inner_scale || 1).toFixed(2)}x)`
        : "";
      if (logSz > 0) {
        this.showToast(`已自动贴合${cornerLabel}原生小地图（${logSz}px / 物理 ${physW}px @ ${dpiPct}%${cropNote}），匹配度 ${pct}% (${ms}ms)`);
      } else {
        this.showToast(`已自动贴合${cornerLabel}原生小地图${cropNote}，匹配度 ${pct}% (${ms}ms)`);
      }
    }

    resetMapAlignment() {
      this._debouncedPatchConfig({
        map_inner_scale: 1.0,
        map_inner_offset_x: 0,
        map_inner_offset_y: 0,
      }, true);
      this.showToast("已重置小地图内图校准缩放与偏移");
    }

    toggleManualCalibrate(forceState) {
      if (!this.isOverlayMode) return;
      const next = typeof forceState === "boolean" ? forceState : !this._manualCalibrating;
      this._manualCalibrating = next;
      this.els.mapCanvasStage?.classList.toggle("ov-calibrating", next);
      this.els.overlayCalibrateBar?.classList.toggle("hidden", !next);
      if (this.els.btnOverlayToggleCalibrate) {
        this.els.btnOverlayToggleCalibrate.textContent = next ? "退出微调" : "微调校准";
      }
      this._applyEffectiveOverlayRendering();
      if (next) {
        this.showToast("已进入像素级微调：方向键 1px 移外框，Shift+方向键微调内图，+/- 调缩放");
      }
    }

    async finishManualCalibrate() {
      this.toggleManualCalibrate(false);
      if (this.isHostMode) {
        await this._flushPendingMinimapAndBounds();
        this._doAction("set_interactive", false);
      } else {
        this.standaloneInteractive = false;
        this._syncInteractiveUI();
      }
    }

    _nudgeInnerScale(delta) {
      const cfg = this.overlayState?.config || {};
      const cur = typeof cfg.map_inner_scale === "number" && cfg.map_inner_scale > 0 ? cfg.map_inner_scale : 1.0;
      const next = Math.max(0.75, Math.min(4.0, Math.round((cur + delta) * 1000) / 1000));
      cfg.map_inner_scale = next;
      this.mapCanvas?.setOverlayAlignmentConfig?.({ mapInnerScale: next });
      this._syncAlignmentLabels(cfg);
      this._debouncedPatchConfig({ map_inner_scale: next }, false);
    }

    _handleCalibrationKey(ev) {
      if (!this.isOverlayMode || !this._manualCalibrating) return;
      if (ev.target && /^(INPUT|SELECT|TEXTAREA)$/.test(ev.target.tagName)) return;
      const cfg = this.overlayState?.config;
      if (!cfg) return;

      if (ev.key === "Escape") {
        ev.preventDefault();
        ev.stopPropagation();
        this.finishManualCalibrate();
        return;
      }
      if (ev.key === "+" || ev.key === "=" || ev.code === "NumpadAdd") {
        ev.preventDefault();
        ev.stopPropagation();
        this._nudgeInnerScale(0.005);
        return;
      }
      if (ev.key === "-" || ev.key === "_" || ev.code === "NumpadSubtract") {
        ev.preventDefault();
        ev.stopPropagation();
        this._nudgeInnerScale(-0.005);
        return;
      }

      let dx = 0;
      let dy = 0;
      if (ev.key === "ArrowLeft") dx = -1;
      else if (ev.key === "ArrowRight") dx = 1;
      else if (ev.key === "ArrowUp") dy = -1;
      else if (ev.key === "ArrowDown") dy = 1;
      if (dx === 0 && dy === 0) return;

      ev.preventDefault();
      ev.stopPropagation();

      if (ev.shiftKey) {
        const ix = Math.max(-3200, Math.min(3200, Math.round(((cfg.map_inner_offset_x || 0) + dx) * 10) / 10));
        const iy = Math.max(-3200, Math.min(3200, Math.round(((cfg.map_inner_offset_y || 0) + dy) * 10) / 10));
        cfg.map_inner_offset_x = ix;
        cfg.map_inner_offset_y = iy;
        this.mapCanvas?.setOverlayAlignmentConfig?.({ mapInnerOffsetX: ix, mapInnerOffsetY: iy });
        this._syncAlignmentLabels(cfg);
        this._debouncedPatchConfig({ map_inner_offset_x: ix, map_inner_offset_y: iy }, false);
      } else {
        // Nudge outer minimap right & bottom/top offsets
        const topRight = this._isTopRightAnchor();
        const mapSize = typeof cfg.minimap_size === "number" ? cfg.minimap_size : 320;
        const clamped = this._clampMinimapOffsets(
          (cfg.minimap_offset_x ?? 18) - dx,
          topRight ? (cfg.minimap_offset_y ?? 18) + dy : (cfg.minimap_offset_y ?? 18) - dy,
          mapSize
        );
        cfg.minimap_offset_x = clamped.x;
        cfg.minimap_offset_y = clamped.y;
        document.documentElement.style.setProperty("--ov-map-x", `${clamped.x}px`);
        document.documentElement.style.setProperty("--ov-map-y", `${clamped.y}px`);
        this._debouncedPatchConfig({ minimap_offset_x: clamped.x, minimap_offset_y: clamped.y }, false);
        this._reportMinimapRect(true);
      }
    }

    _syncAlignmentLabels(cfg) {
      const s = typeof cfg?.map_inner_scale === "number" && cfg.map_inner_scale > 0 ? cfg.map_inner_scale : 1.0;
      const ix = typeof cfg?.map_inner_offset_x === "number" ? cfg.map_inner_offset_x : 0;
      const iy = typeof cfg?.map_inner_offset_y === "number" ? cfg.map_inner_offset_y : 0;
      const text = `缩放 ${s.toFixed(3)}x · 偏移 (${ix.toFixed(1)}, ${iy.toFixed(1)})`;
      if (this.els.lblOverlayCalibrateInfo) this.els.lblOverlayCalibrateInfo.textContent = text;
      if (this.els.lblModalAlignmentStats) this.els.lblModalAlignmentStats.textContent = text;
    }

    async triggerPreviewAchievement(tier) {
      const isLeg = tier === "legendary";
      const payload = {
        tier: isLeg ? "legendary" : "normal",
        title: isLeg ? "末日审判 · 战术核弹就绪" : "钢雨洗礼 · 完美侧翼切入",
        subtitle: isLeg ? "累计战果达成 2500 分 · 载具已挂载战术核武" : "连续命中弱点并成功牵制敌军主力",
        badge: isLeg ? "LEGENDARY" : "TACTICAL",
        duration_ms: isLeg ? 5000 : 4500,
      };
      const res = await this._postJSON("/api/overlay/achievement", payload);
      if (!res.ok) {
        this.achievementToast?.preview(tier);
      } else if (res.data?.overlay) {
        this.onOverlaySnapshot(res.data.overlay);
      }
    }

    openSettingsModal() {
      if (this.els.modal) {
        this.els.modal.classList.remove("hidden");
        this._doAction("check_fullscreen");
        this._doAction("refresh_monitors");
      }
    }

    _onTargetMonitorSelectChange(selEl) {
      if (!selEl) return;
      const val = String(selEl.value || "auto_game");
      if (val === "auto_game") {
        this._debouncedPatchConfig({ target_monitor_mode: "auto_game" }, true);
        this.showToast("悬浮窗已设为自动跟随《战争雷霆》所在显示器");
        return;
      }
      if (val.startsWith("manual:")) {
        const key = val.slice(7);
        const label = selEl.options?.[selEl.selectedIndex]?.textContent || key;
        this._debouncedPatchConfig({ target_monitor_mode: "manual", target_monitor_key: key }, true);
        this.showToast(`悬浮窗已切换至 ${label}`);
      }
    }

    _syncMonitorSelectors(ov) {
      const cfg = ov.config || {};
      const mons = Array.isArray(ov.monitors) ? ov.monitors : [];
      const mode = cfg.target_monitor_mode === "manual" ? "manual" : "auto_game";
      const targetKey = String(cfg.target_monitor_key || "");
      const gameKey = String(ov.game_monitor_key || "");
      const activeKey = String(ov.active_monitor_key || cfg.active_monitor_profile || "");
      const selectedVal = mode === "manual" && targetKey ? `manual:${targetKey}` : "auto_game";

      const opts = [{ value: "auto_game", text: "自动跟随战雷窗口（默认）" }];
      let hasManualInList = false;
      for (const m of mons) {
        if (!m || !m.profile_key) continue;
        if (m.profile_key === targetKey) hasManualInList = true;
        let text = m.label || `${m.device_name || m.profile_key} (${m.width}×${m.height})`;
        if (gameKey && m.profile_key === gameKey) {
          text += " · 战雷运行中";
        }
        opts.push({ value: `manual:${m.profile_key}`, text });
      }
      if (mode === "manual" && targetKey && !hasManualInList) {
        opts.push({ value: `manual:${targetKey}`, text: `已保存显示器 (${targetKey}) [未连接]` });
      }
      const sig = opts.map((o) => `${o.value}=${o.text}`).join("|");

      [this.els.selSidebarOverlayMonitor, this.els.selModalOverlayMonitor].forEach((sel) => {
        if (!sel) return;
        if (sel.dataset.optSig !== sig && document.activeElement !== sel) {
          sel.innerHTML = "";
          for (const o of opts) {
            const optEl = document.createElement("option");
            optEl.value = o.value;
            optEl.textContent = o.text;
            sel.appendChild(optEl);
          }
          sel.dataset.optSig = sig;
        }
        if (document.activeElement !== sel && sel.value !== selectedVal) {
          sel.value = selectedVal;
        }
      });

      if (this.els.lblSidebarOverlayMonitorHint) {
        const activeMon = mons.find((m) => m.profile_key === activeKey);
        if (mode === "manual") {
          this.els.lblSidebarOverlayMonitorHint.textContent = activeMon?.label
            ? `已锁定: ${activeMon.label}`
            : "手动锁定屏幕";
        } else if (gameKey) {
          const gameMon = mons.find((m) => m.profile_key === gameKey);
          this.els.lblSidebarOverlayMonitorHint.textContent = gameMon?.label
            ? `跟随战雷: ${gameMon.label}`
            : "跟随战雷窗口";
        } else {
          this.els.lblSidebarOverlayMonitorHint.textContent = activeMon?.label
            ? `待机: ${activeMon.label}`
            : "自动跟随战雷";
        }
      }

      const bounds = this._getOverlayViewportBounds();
      if (this.els.rangeMinimapSize) this.els.rangeMinimapSize.max = String(bounds.maxMapSize);
      if (this.els.rangeMinimapX) this.els.rangeMinimapX.max = String(bounds.maxOffsetX);
      if (this.els.rangeMinimapY) this.els.rangeMinimapY.max = String(bounds.maxOffsetY);
    }

    closeSettingsModal() {
      this._stopHotkeyCapture();
      if (this.els.modal) {
        this.els.modal.classList.add("hidden");
      }
    }

    _syncCompassVisibility() {
      if (!this.isOverlayMode) {
        const activeMatch = Boolean(this._liveActive);
        const compassShow = this._compassEnabled !== false && activeMatch;
        if (this.els.compassBarWrap) {
          this.els.compassBarWrap.classList.toggle("hidden", !compassShow);
        }
        this.compassBar?.setConfig({
          enabled: this._compassEnabled !== false,
          visible: compassShow,
          fovDeg: this.overlayState?.config?.compass_fov_deg || 120,
        });
        return;
      }
      const root = document.documentElement;
      const mapHidden = root.classList.contains("overlay-map-hidden");
      const isStandby = root.classList.contains("overlay-standby");
      const hideOnStandby = root.classList.contains("overlay-compass-hide-standby");
      const interactive = root.classList.contains("overlay-interactive");
      const compassShow = this._compassEnabled !== false && !mapHidden && !(isStandby && hideOnStandby && !interactive);
      if (this.els.compassBarWrap) {
        this.els.compassBarWrap.classList.toggle("hidden", !compassShow);
      }
      this.compassBar?.setConfig({
        enabled: this._compassEnabled !== false,
        visible: compassShow,
        fovDeg: this.overlayState?.config?.compass_fov_deg || 120,
      });
    }

    _syncInteractiveUI() {
      const interactive = this.isHostMode
        ? Boolean(this.overlayState?.interactive)
        : this.standaloneInteractive;
      document.documentElement.classList.toggle("overlay-interactive", this.isOverlayMode && interactive);
      if (!interactive && this._manualCalibrating) {
        this._manualCalibrating = false;
        this.els.mapCanvasStage?.classList.remove("ov-calibrating");
        this.els.overlayCalibrateBar?.classList.add("hidden");
        if (this.els.btnOverlayToggleCalibrate) this.els.btnOverlayToggleCalibrate.textContent = "微调校准";
        this.mapCanvas?.setOverlayAlignmentConfig?.({ manualCalibrating: false });
      }
      if (interactive) {
        document.documentElement.classList.remove("overlay-minimap-hover");
        this.mapCanvas?.setOverlayMinimapHoverActive?.(false);
      }
      if (this.els.overlayAdjustChrome) {
        this.els.overlayAdjustChrome.classList.toggle("hidden", !(this.isOverlayMode && interactive));
      }
      this.compassBar?.setConfig({ interactivePreview: this.isOverlayMode && interactive });
      if (this.isOverlayMode) {
        this._syncCompassVisibility();
        this._applyEffectiveOverlayRendering();
        requestAnimationFrame(() => {
          this.mapCanvas?.resize?.();
          this._reportMinimapRect(false);
        });
      }
    }

    _reapplyOverlayViewportLayout() {
      if (!this.isOverlayMode) return;
      const cfg = this.overlayState?.config;
      if (cfg) {
        const vw = Math.max(320, window.innerWidth || 1920);
        const vh = Math.max(240, window.innerHeight || 1080);
        const bounds = this._getOverlayViewportBounds();
        const compassY = Math.min(Math.max(0, typeof cfg.compass_offset_y === "number" ? cfg.compass_offset_y : 44), Math.max(20, vh - 90));
        const rawMapSize = typeof cfg.minimap_size === "number" ? cfg.minimap_size : 320;
        const mapSize = Math.min(Math.max(160, rawMapSize), bounds.maxMapSize);
        const rawMapX = typeof cfg.minimap_offset_x === "number" ? cfg.minimap_offset_x : 18;
        const rawMapY = typeof cfg.minimap_offset_y === "number" ? cfg.minimap_offset_y : 18;
        const clamped = this._clampMinimapOffsets(rawMapX, rawMapY, mapSize);
        const rootStyle = document.documentElement.style;
        rootStyle.setProperty("--ov-compass-y", `${compassY}px`);
        if (!this._isDraggingMinimap && !this._isResizingMinimap) {
          rootStyle.setProperty("--ov-map-size", `${mapSize}px`);
          rootStyle.setProperty("--ov-map-x", `${clamped.x}px`);
          rootStyle.setProperty("--ov-map-y", `${clamped.y}px`);
        }
      }
      this.mapCanvas?.resize?.();
      this._reportMinimapRect(true);
    }

    _watchDprChanges() {
      if (typeof window.matchMedia !== "function") return;
      if (this._dprMql && this._onDprChange) {
        if (typeof this._dprMql.removeEventListener === "function") {
          this._dprMql.removeEventListener("change", this._onDprChange);
        } else if (typeof this._dprMql.removeListener === "function") {
          this._dprMql.removeListener(this._onDprChange);
        }
      }
      const dpr = window.devicePixelRatio || 1;
      const mql = window.matchMedia(`(resolution: ${dpr}dppx)`);
      this._dprMql = mql;
      this._onDprChange = () => {
        this._watchDprChanges();
        requestAnimationFrame(() => this._reapplyOverlayViewportLayout());
        if (this.isHostMode) {
          this._doAction("refresh_monitors");
        }
      };
      if (typeof mql.addEventListener === "function") {
        mql.addEventListener("change", this._onDprChange);
      } else if (typeof mql.addListener === "function") {
        mql.addListener(this._onDprChange);
      }
    }

    _initHostMinimapRectSync() {
      if (!this.isOverlayMode || !this.isHostMode) return;
      if (typeof ResizeObserver !== "undefined" && this.els.mapCanvasStage) {
        this._stageResizeObserver = new ResizeObserver(() => this._reportMinimapRect(false));
        this._stageResizeObserver.observe(this.els.mapCanvasStage);
      }
      window.addEventListener("resize", () => {
        requestAnimationFrame(() => this._reapplyOverlayViewportLayout());
      });
      this._watchDprChanges();
      requestAnimationFrame(() => this._reportMinimapRect(true));
    }

    _reportMinimapRect(force) {
      if (!this.isOverlayMode || !this.isHostMode) return;
      const root = document.documentElement;
      const stage = this.els.mapCanvasStage;
      const rect = stage ? stage.getBoundingClientRect() : null;
      const hiddenByClass =
        root.classList.contains("overlay-map-hidden") ||
        root.classList.contains("overlay-minimap-off") ||
        (root.classList.contains("overlay-cas-minimap-hidden") && !root.classList.contains("overlay-interactive")) ||
        (root.classList.contains("overlay-standby") &&
          root.classList.contains("overlay-minimap-hide-standby") &&
          !root.classList.contains("overlay-interactive"));
      const visible = Boolean(!hiddenByClass && rect && rect.width >= 32 && rect.height >= 32);
      const casAutoHidden = this._isCasMinimapAutoHideEligible();
      const dpr = Number(window.devicePixelRatio) || 1;
      const payload = {
        visible,
        left: rect ? rect.left : 0,
        top: rect ? rect.top : 0,
        width: rect ? rect.width : 0,
        height: rect ? rect.height : 0,
        dpr,
        cas_auto_hidden: casAutoHidden,
      };
      const sig = `${visible ? 1 : 0}:${casAutoHidden ? 1 : 0}:${Math.round(payload.left)}:${Math.round(payload.top)}:${Math.round(payload.width)}:${Math.round(payload.height)}:${dpr.toFixed(2)}`;
      if (!force && sig === this._minimapRectSig) return;
      this._minimapRectSig = sig;
      fetch("/api/overlay/minimap_rect", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      }).catch(() => {});
    }

    _ensureOverlayQuickBgToggleBtn() {
      if (!this.isOverlayMode || !this.els.mapCanvasStage) return;
      let btn = document.getElementById("btnOverlayQuickBgToggle");
      if (!btn && typeof document.createElement === "function") {
        btn = document.createElement("button");
        btn.id = "btnOverlayQuickBgToggle";
        btn.className = "ov-map-bg-toggle-btn";
        btn.type = "button";
        btn.draggable = false;
        this.els.mapCanvasStage.appendChild(btn);
      }
      if (!btn) return;
      this.els.btnOverlayQuickBgToggle = btn;
      if (btn.dataset && btn.dataset.bound === "1") return;
      if (btn.dataset) btn.dataset.bound = "1";

      const stopOnly = ["pointerdown", "mouseup", "wheel", "touchstart"];
      stopOnly.forEach((evtName) => {
        btn.addEventListener(
          evtName,
          (ev) => {
            ev.stopPropagation();
          },
          { passive: evtName === "wheel" || evtName === "touchstart" }
        );
      });
      ["mousedown", "dblclick", "contextmenu"].forEach((evtName) => {
        btn.addEventListener(evtName, (ev) => {
          ev.preventDefault();
          ev.stopPropagation();
        });
      });
      btn.addEventListener("click", (ev) => {
        ev.preventDefault();
        ev.stopPropagation();
        this.handleQuickBgToggleClick();
      });
      this._syncQuickBgToggleBtn(this.getEffectiveOverlayParams(true));
    }

    getEffectiveOverlayParams(forceOverlayMode) {
      const cfg = this.overlayState?.config || {};
      const baseBg = typeof cfg.overlay_map_bg_opacity === "number"
        ? cfg.overlay_map_bg_opacity
        : (typeof cfg.minimap_opacity === "number" ? cfg.minimap_opacity : 0.88);
      const baseTac = typeof cfg.overlay_tactical_opacity === "number" ? cfg.overlay_tactical_opacity : 1.0;
      const baseDedupe = Boolean(cfg.overlay_dedupe_native_icons);
      const innerScale = typeof cfg.map_inner_scale === "number" && cfg.map_inner_scale > 0 ? cfg.map_inner_scale : 1.0;
      const innerOffX = typeof cfg.map_inner_offset_x === "number" ? cfg.map_inner_offset_x : 0;
      const innerOffY = typeof cfg.map_inner_offset_y === "number" ? cfg.map_inner_offset_y : 0;
      const autoRestore = cfg.overlay_auto_restore_bg_in_air !== false;
      const overlayActive = typeof forceOverlayMode === "boolean" ? forceOverlayMode : this.isOverlayMode;

      if (typeof global.computeEffectiveOverlayParams === "function") {
        return global.computeEffectiveOverlayParams({
          overlayMode: overlayActive,
          baseMapBgOpacity: baseBg,
          baseTacticalOpacity: baseTac,
          baseDedupeNativeIcons: baseDedupe,
          baseInnerScale: innerScale,
          baseInnerOffsetX: innerOffX,
          baseInnerOffsetY: innerOffY,
          manualCalibrating: this._manualCalibrating,
          twoPointAlignActive: this._twoPointActive,
          autoRestoreBgInAir: autoRestore,
          isAirOverlayContext: this._isAirOverlayContext,
          airManualBgOverride: this._airManualBgOverride,
          airManualBgOpacity: this._airManualBgOpacity,
          lastNonZeroBgOpacity: this._lastNonZeroBgOpacity,
        });
      }
      return {
        effectiveMapBgOpacity: overlayActive ? baseBg : 1.0,
        effectiveTacticalOpacity: overlayActive ? baseTac : 1.0,
        effectiveDedupeNativeIcons: overlayActive ? Boolean(baseDedupe && !this._manualCalibrating && baseBg < 0.25) : false,
        effectiveInnerScale: overlayActive ? innerScale : 1.0,
        effectiveInnerOffsetX: overlayActive ? innerOffX : 0,
        effectiveInnerOffsetY: overlayActive ? innerOffY : 0,
        airContextActive: Boolean(overlayActive && autoRestore && this._isAirOverlayContext && !this._manualCalibrating && !this._twoPointActive),
        airAutoRestored: false,
        bgVisible: !overlayActive || baseBg > 0.01,
      };
    }

    _syncQuickBgToggleBtn(eff) {
      const btn = this.els.btnOverlayQuickBgToggle;
      if (!btn || !this.isOverlayMode) return;
      const hideBtn = Boolean(this._manualCalibrating || this._twoPointActive);
      btn.classList?.toggle?.("hidden", hideBtn);
      const bgVisible = Boolean(eff && eff.bgVisible);
      const airAuto = Boolean(eff && eff.airAutoRestored && bgVisible);
      btn.classList?.toggle?.("is-bg-hidden", !bgVisible);
      btn.classList?.toggle?.("is-air-auto", airAuto);
      btn.setAttribute?.("data-bg-state", bgVisible ? "show" : "hide");
      btn.setAttribute?.("data-air-auto", airAuto ? "1" : "0");
      const titleText = bgVisible
        ? (airAuto ? "当前：空中模式已自动恢复底图（点击临时隐藏底图）" : "当前：显示底图（点击隐藏底图）")
        : "当前：隐藏底图（点击恢复底图）";
      btn.title = titleText;
      btn.setAttribute?.("aria-label", titleText);
      const nextSvg = bgVisible ? SVG_BG_SHOW : SVG_BG_HIDE;
      if (btn.innerHTML !== nextSvg) {
        btn.innerHTML = nextSvg;
      }
    }

    _isAirAutoRestoreActive() {
      const cfg = this.overlayState?.config || {};
      const autoRestore = cfg.overlay_auto_restore_bg_in_air !== false;
      return Boolean(autoRestore && this._isAirOverlayContext && !this._manualCalibrating && !this._twoPointActive);
    }

    _setAirManualBgSession(opOrNull, syncServer, immediate) {
      const next =
        typeof opOrNull === "number" && Number.isFinite(opOrNull)
          ? Math.max(0.0, Math.min(1.0, opOrNull))
          : null;
      this._airManualBgOpacity = next;
      this._airManualBgOverride = next !== null && next <= 0.01 ? "hide" : null;
      if (!syncServer || !this.overlayState?.running) return;
      if (this._airManualSyncTimer) {
        clearTimeout(this._airManualSyncTimer);
        this._airManualSyncTimer = null;
      }
      const send = () => {
        this._airManualSyncTimer = null;
        fetch("/api/overlay/action", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ action: "set_air_manual_bg_opacity", value: next }),
        }).catch(() => {});
      };
      if (immediate) {
        send();
      } else {
        this._airManualSyncTimer = setTimeout(send, 60);
      }
    }

    _syncMapBgOpacityDisplay(eff) {
      const e = this.els;
      const cfg = this.overlayState?.config || {};
      const baseBg = typeof cfg.overlay_map_bg_opacity === "number"
        ? cfg.overlay_map_bg_opacity
        : (typeof cfg.minimap_opacity === "number" ? cfg.minimap_opacity : 0.88);
      const basePct = Math.round(Math.max(0, Math.min(1, baseBg)) * 100);
      const effBg = eff && typeof eff.effectiveMapBgOpacity === "number" ? eff.effectiveMapBgOpacity : baseBg;
      const effPct = Math.round(Math.max(0, Math.min(1, effBg)) * 100);
      const isAuto = Boolean(eff && eff.airBgAutoOverridden);
      const isManual = Boolean(eff && eff.airManualActive);

      const labelText = isAuto
        ? `${basePct}% → 空中自动 ${effPct}%`
        : isManual
          ? (effPct !== basePct ? `${basePct}% → 空中手动 ${effPct}%` : `空中手动 ${effPct}%`)
          : `${basePct}%`;

      const applyLabel = (lblEl) => {
        if (!lblEl) return;
        lblEl.textContent = labelText;
        lblEl.classList?.toggle?.("is-air-override", isAuto);
        lblEl.classList?.toggle?.("is-air-manual", isManual);
      };
      applyLabel(e.lblSidebarMapBgOpacity);
      applyLabel(e.lblOverlayMapOpacityInline);

      if (e.rangeSidebarMapBgOpacity && document.activeElement !== e.rangeSidebarMapBgOpacity) {
        e.rangeSidebarMapBgOpacity.value = String(effPct);
      }
      if (e.rangeOverlayMapOpacityInline && document.activeElement !== e.rangeOverlayMapOpacityInline) {
        e.rangeOverlayMapOpacityInline.value = String(effPct);
      }
      if (e.rangeMinimapOpacity && document.activeElement !== e.rangeMinimapOpacity) {
        e.rangeMinimapOpacity.value = String(effPct);
      }
      if (e.inputMinimapOpacity && document.activeElement !== e.inputMinimapOpacity) {
        e.inputMinimapOpacity.value = String(effPct);
      }
      if (e.chkSidebarHideMapBg) e.chkSidebarHideMapBg.checked = effBg <= 0.01;
      if (e.chkModalHideMapBg) e.chkModalHideMapBg.checked = effBg <= 0.01;
    }

    _syncAirRestoreHint(eff) {
      const hintEl = this.els.sidebarOverlayAirRestoreHint;
      if (!hintEl) return;
      const isAuto = Boolean(eff && eff.airContextActive && eff.airAutoRestored);
      const isManual = Boolean(eff && eff.airContextActive && eff.airManualActive);
      const show = isAuto || isManual;
      hintEl.classList?.toggle?.("hidden", !show);
      if (show) {
        const cfg = this.overlayState?.config || {};
        const baseBg = typeof cfg.overlay_map_bg_opacity === "number"
          ? cfg.overlay_map_bg_opacity
          : (typeof cfg.minimap_opacity === "number" ? cfg.minimap_opacity : 0.88);
        const basePct = Math.round(Math.max(0, Math.min(1, baseBg)) * 100);
        const effPct = Math.round(Math.max(0, Math.min(1, eff.effectiveMapBgOpacity)) * 100);
        if (isManual) {
          hintEl.textContent = `空中模式：已手动覆盖底图 (${effPct}%)，切回地面自动还原 ${basePct}%`;
        } else {
          hintEl.textContent = baseBg < 0.25
            ? `空中模式：已自动恢复底图 (${effPct}%)，切回地面自动还原 ${basePct}%`
            : "空中模式：已恢复完整视野与图标，切回地面自动还原校准";
        }
      }
    }

    _applyEffectiveOverlayRendering() {
      const cfg = this.overlayState?.config || {};
      const eff = this.getEffectiveOverlayParams(true);
      this._syncAirRestoreHint(eff);
      this._syncMapBgOpacityDisplay(eff);
      if (!this.isOverlayMode) return eff;

      document.documentElement.classList.toggle("overlay-transparent-bg", !eff.bgVisible);
      document.documentElement.classList.toggle("overlay-two-point-active", Boolean(this._twoPointActive));

      const baseBg = typeof cfg.overlay_map_bg_opacity === "number"
        ? cfg.overlay_map_bg_opacity
        : (typeof cfg.minimap_opacity === "number" ? cfg.minimap_opacity : 0.88);
      const baseTac = typeof cfg.overlay_tactical_opacity === "number" ? cfg.overlay_tactical_opacity : 1.0;
      const baseDedupe = Boolean(cfg.overlay_dedupe_native_icons);
      const innerScale = typeof cfg.map_inner_scale === "number" && cfg.map_inner_scale > 0 ? cfg.map_inner_scale : 1.0;
      const innerOffX = typeof cfg.map_inner_offset_x === "number" ? cfg.map_inner_offset_x : 0;
      const innerOffY = typeof cfg.map_inner_offset_y === "number" ? cfg.map_inner_offset_y : 0;
      const autoRestore = cfg.overlay_auto_restore_bg_in_air !== false;

      this.mapCanvas?.setOverlayMode?.(true, eff.effectiveMapBgOpacity);
      this.mapCanvas?.setOverlayAlignmentConfig?.({
        mapBgOpacity: baseBg,
        tacticalOpacity: baseTac,
        dedupeNativeIcons: baseDedupe,
        manualCalibrating: this._manualCalibrating,
        twoPointAlignActive: this._twoPointActive,
        autoRestoreBgInAir: autoRestore,
        isAirOverlayContext: this._isAirOverlayContext,
        airManualBgOverride: this._airManualBgOverride,
        airManualBgOpacity: this._airManualBgOpacity,
        lastNonZeroBgOpacity: this._lastNonZeroBgOpacity,
        mapInnerScale: innerScale,
        mapInnerOffsetX: innerOffX,
        mapInnerOffsetY: innerOffY,
      });
      this._syncQuickBgToggleBtn(eff);
      return eff;
    }

    _updateAirOverlayContext(live, nowMs) {
      const now = typeof nowMs === "number" && Number.isFinite(nowMs) ? nowMs : Date.now();
      const inMatch = Boolean(live && live.in_match !== false && (!live.status || live.status === "active"));
      if (!inMatch) {
        const changed = this._isAirOverlayContext || this._airManualBgOverride !== null || this._airManualBgOpacity !== null;
        this._isAirOverlayContext = false;
        this._airContextInitialized = false;
        this._airPendingTarget = null;
        this._airPendingSince = 0;
        this._airLastMatchId = "";
        this._setAirManualBgSession(null, changed, true);
        return changed;
      }

      const matchId = String(live.match_id || live.lifecycle?.match_id || "");
      if (matchId && matchId !== this._airLastMatchId) {
        this._airLastMatchId = matchId;
        this._setAirManualBgSession(null, true, true);
        this._airPendingTarget = null;
        this._airPendingSince = 0;
      }

      const rawAir = detectAirOverlayContext(live, {
        subMode: this.mapCanvas?.subMode,
        airModeActive: this.mapCanvas?.airModeActive,
      });

      if (!this._airContextInitialized) {
        this._airContextInitialized = true;
        this._isAirOverlayContext = rawAir;
        this._airPendingTarget = null;
        this._airPendingSince = 0;
        return true;
      }

      if (rawAir === this._isAirOverlayContext) {
        this._airPendingTarget = null;
        this._airPendingSince = 0;
        return false;
      }

      const debounceMs = rawAir ? 350 : 650;
      if (this._airPendingTarget !== rawAir) {
        this._airPendingTarget = rawAir;
        this._airPendingSince = now;
        return false;
      }
      if (now - this._airPendingSince < debounceMs) {
        return false;
      }

      const prevAir = this._isAirOverlayContext;
      this._isAirOverlayContext = rawAir;
      this._airPendingTarget = null;
      this._airPendingSince = 0;
      if (prevAir && !rawAir) {
        this._setAirManualBgSession(null, true, true);
      }
      return true;
    }

    handleQuickBgToggleClick() {
      const cfg = this.overlayState?.config || {};
      const autoRestore = cfg.overlay_auto_restore_bg_in_air !== false;
      const eff = this.getEffectiveOverlayParams(true);

      // In air auto-restore mode: toggle session-only manual override without touching ground config
      if (autoRestore && this._isAirOverlayContext && !this._manualCalibrating && !this._twoPointActive) {
        if (eff.bgVisible) {
          this._setAirManualBgSession(0.0, true, true);
          this.showToast("空中模式：已临时隐藏底图（切回地面自动还原）");
        } else {
          this._setAirManualBgSession(null, true, true);
          this.showToast("空中模式：已恢复底图显示");
        }
        this._applyEffectiveOverlayRendering();
        return;
      }

      // Ground / Naval (or auto-restore disabled): bidirectional persistent toggle synced with sidebar
      const curBg = typeof cfg.overlay_map_bg_opacity === "number"
        ? cfg.overlay_map_bg_opacity
        : (typeof cfg.minimap_opacity === "number" ? cfg.minimap_opacity : 0.88);
      if (curBg > 0.01) {
        this._lastNonZeroBgOpacity = curBg;
        if (this.overlayState?.config) {
          this.overlayState.config.overlay_map_bg_opacity = 0.0;
        }
        if (this.els.chkSidebarHideMapBg) this.els.chkSidebarHideMapBg.checked = true;
        if (this.els.chkModalHideMapBg) this.els.chkModalHideMapBg.checked = true;
        if (this.els.rangeSidebarMapBgOpacity) this.els.rangeSidebarMapBgOpacity.value = "0";
        if (this.els.lblSidebarMapBgOpacity) this.els.lblSidebarMapBgOpacity.textContent = "0%";
        this._applyEffectiveOverlayRendering();
        this._debouncedPatchConfig({ overlay_map_bg_opacity: 0.0 }, true);
        this.showToast("已隐藏悬浮窗底图（0% 透底）");
      } else {
        const restore = Math.max(0.25, Math.min(1.0, this._lastNonZeroBgOpacity || 0.85));
        const pct = Math.round(restore * 100);
        if (this.overlayState?.config) {
          this.overlayState.config.overlay_map_bg_opacity = restore;
          this.overlayState.config.minimap_opacity = restore;
        }
        if (this.els.chkSidebarHideMapBg) this.els.chkSidebarHideMapBg.checked = false;
        if (this.els.chkModalHideMapBg) this.els.chkModalHideMapBg.checked = false;
        if (this.els.rangeSidebarMapBgOpacity) this.els.rangeSidebarMapBgOpacity.value = String(pct);
        if (this.els.lblSidebarMapBgOpacity) this.els.lblSidebarMapBgOpacity.textContent = `${pct}%`;
        this._applyEffectiveOverlayRendering();
        this._debouncedPatchConfig({ overlay_map_bg_opacity: restore, minimap_opacity: restore }, true);
        this.showToast(`已恢复悬浮窗底图 (${pct}%)`);
      }
    }

    _clearCurrentBombingTarget() {
      const bg = this._latestBombingGuidance;
      const src = bg && bg.enabled ? bg.target_source : "";
      if (src === "ingame_marker") {
        this.uiStateSync?.patch({
          bombing_manual_target_x: null,
          bombing_manual_target_y: null,
          bombing_follow_ingame_marker: false,
        });
        this.showToast("已清除游戏内轰炸标点锁定");
      } else if (src === "auto_base") {
        this.uiStateSync?.patch({
          bombing_manual_target_x: null,
          bombing_manual_target_y: null,
          bombing_guide_enabled: false,
        });
        this.showToast("已清除当前轰炸目标并关闭投弹引导");
      } else {
        this.uiStateSync?.patch({
          bombing_manual_target_x: null,
          bombing_manual_target_y: null,
        });
        this.showToast("已清除手动轰炸目标");
      }
    }

    _disableFollowForGroundAlign(source) {
      if (this.onGroundAlignComplete) {
        this.onGroundAlignComplete(source);
      }
      this.mapCanvas?.setFollowPlayer?.(false);
      this.mapCanvas?.setHeadingUp?.(false, true);
      if (this.overlayState?.config) {
        this.overlayState.config.minimap_follow_player = false;
        this.overlayState.config.minimap_heading_up = false;
      }
      if (!this.onGroundAlignComplete) {
        if (this.uiStateSync) {
          this.uiStateSync.patch({ follow_player: false, heading_up: false });
        } else {
          this._debouncedPatchConfig({ minimap_follow_player: false, minimap_heading_up: false }, true);
        }
      }
      this.mapCanvas?.resetOverlayView?.();
    }

    _isCasMinimapAutoHideEligible() {
      return Boolean(this._casAutoHideMinimap !== false && this._isGroundCasContext);
    }

    isCasMinimapHidden() {
      return Boolean(this._isCasMinimapAutoHideEligible() && !this._casTempReveal);
    }

    toggleCasMinimapTempReveal(forceState) {
      if (!this._isCasMinimapAutoHideEligible()) return false;
      const next = typeof forceState === "boolean" ? forceState : !this._casTempReveal;
      if (this._casTempReveal === next) return next;
      this._casTempReveal = next;
      if (this.isOverlayMode) {
        this._syncCasMinimapVisibility(true);
      }
      if (this.isHostMode) {
        this._postJSON("/api/overlay/action", { action: "set_cas_minimap_temp_reveal", value: next });
      }
      return next;
    }

    _computeMinimapPaused() {
      const root = document.documentElement;
      const ov = this.overlayState;
      const cfg = ov?.config || {};
      const mapHidden = Boolean(this.isHostMode && ov?.running && !ov?.visible);
      const minimapOff = cfg.minimap_enabled === false;
      const isStandby = root.classList.contains("overlay-standby");
      const hiddenByStandby = Boolean(isStandby && cfg.minimap_hide_on_standby && !ov?.interactive);
      const hiddenByCas = Boolean(this.isCasMinimapHidden() && !ov?.interactive);
      return Boolean(mapHidden || minimapOff || hiddenByStandby || hiddenByCas);
    }

    _syncCasMinimapVisibility(forceReport) {
      if (!this.isOverlayMode) return;
      const root = document.documentElement;
      const shouldHide = this.isCasMinimapHidden();
      const wasHidden = root.classList.contains("overlay-cas-minimap-hidden");
      root.classList.toggle("overlay-cas-minimap-hidden", shouldHide);
      this.mapCanvas?.setStandbyPaused?.(this._computeMinimapPaused());
      if (wasHidden && !shouldHide) {
        this.mapCanvas?.resize?.();
        this.mapCanvas?.markDirty?.();
      }
      if (forceReport || wasHidden !== shouldHide) {
        this._reportMinimapRect(true);
      }
    }

    _updateGroundCasContext(live, nowMs) {
      const now = typeof nowMs === "number" && Number.isFinite(nowMs) ? nowMs : Date.now();
      const inMatch = Boolean(live && live.in_match !== false && (!live.status || live.status === "active"));
      if (!inMatch) {
        const changed = this._isGroundCasContext || this._casTempReveal;
        this._isGroundCasContext = false;
        this._casPendingTarget = null;
        this._casPendingSince = 0;
        this._casTempReveal = false;
        this._casLastMatchId = "";
        return changed;
      }

      const matchId = String(live.match_id || live.lifecycle?.match_id || "");
      if (matchId && matchId !== this._casLastMatchId) {
        this._casLastMatchId = matchId;
        this._casTempReveal = false;
        this._casPendingTarget = null;
        this._casPendingSince = 0;
      }

      const rawCas = detectGroundCasMinimapHideContext(live, {
        airFilterMode: this._manualAirMode,
        airModeActive: this.mapCanvas?.airModeActive,
        lockedBattleMode: this.mapCanvas?._lockedBattleMode,
        subMode: this.mapCanvas?.subMode,
      });

      if (rawCas === this._isGroundCasContext) {
        this._casPendingTarget = null;
        this._casPendingSince = 0;
        return false;
      }

      // Immediately restore minimap on death / bail / tank respawn; debounce 350ms on CAS entry
      if (!rawCas) {
        this._isGroundCasContext = false;
        this._casPendingTarget = null;
        this._casPendingSince = 0;
        this._casTempReveal = false;
        return true;
      }

      if (this._casPendingTarget !== true) {
        this._casPendingTarget = true;
        this._casPendingSince = now;
        return false;
      }
      if (now - this._casPendingSince < 350) {
        return false;
      }

      this._isGroundCasContext = true;
      this._casPendingTarget = null;
      this._casPendingSince = 0;
      this._casTempReveal = false;
      return true;
    }

    onLiveState(live, nowMs) {
      if (!live) return;
      this._liveActive = live.status === "active" && live.in_match !== false;
      this._latestBombingGuidance = this._liveActive && live.bombing_guidance ? live.bombing_guidance : null;
      if (this.els.btnOverlayClearBombTarget) {
        const bg = this._latestBombingGuidance;
        const hasActiveTarget = Boolean(
          this._isAirOverlayContext &&
          bg &&
          bg.enabled &&
          bg.target_source &&
          bg.target_source !== "none" &&
          typeof bg.target_x === "number" &&
          typeof bg.target_y === "number"
        );
        this.els.btnOverlayClearBombTarget.classList?.toggle?.("hidden", !hasActiveTarget);
      }
      const airChanged = this._updateAirOverlayContext(live, nowMs);
      const casChanged = this._updateGroundCasContext(live, nowMs);
      if (live.overlay) {
        this.onOverlaySnapshot(live.overlay);
      }
      if (airChanged) {
        this._syncDockModeToBackend();
        const effectiveAir = this.getEffectiveDockMode() === "air";
        this.onAirContextChange?.(effectiveAir, { inMatch: this._liveActive, matchId: this._airLastMatchId });
      }
      if (airChanged || !this.isOverlayMode) {
        this._applyEffectiveOverlayRendering();
      }
      if (!this.isOverlayMode) {
        this._syncCompassVisibility();
      }
      if (this.isOverlayMode) {
        // [SLICE-3E: INTEL TRACKER] Keep overlay active during mock intel demo
        const intelMockActive = Boolean(live.intel_tracker && live.intel_tracker.mock_active);
        const isStandby =
          !intelMockActive &&
          (live.status !== "active" ||
            live.in_match === false ||
            live.overlay_standby === true ||
            Boolean(live.lifecycle && live.lifecycle.overlay_hidden));
        const wasStandby = document.documentElement.classList.contains("overlay-standby");
        document.documentElement.classList.toggle("overlay-standby", isStandby);
        this._syncCompassVisibility();
        this._syncCasMinimapVisibility(casChanged);
        this._reportMinimapRect(false);
        this.mapCanvas?.setStandbyPaused?.(this._computeMinimapPaused());
        if (wasStandby && !isStandby && !this.isCasMinimapHidden()) {
          this.mapCanvas?.resize?.();
          this.mapCanvas?.markDirty?.();
        }
      }
    }

    onOverlaySnapshot(ov) {
      if (!ov) return;
      const prevCfg = this.overlayState?.config;
      const minimapLocked =
        this._isDraggingMinimap ||
        this._isResizingMinimap ||
        Boolean(this._configTimer) ||
        Date.now() < this._minimapCommitHoldUntil;
      if (minimapLocked && prevCfg && ov.config) {
        ov.config.minimap_size = prevCfg.minimap_size;
        ov.config.minimap_offset_x = prevCfg.minimap_offset_x;
        ov.config.minimap_offset_y = prevCfg.minimap_offset_y;
      }
      let nextSig = "";
      try {
        nextSig = JSON.stringify(ov);
      } catch (_err) {
        nextSig = "";
      }
      if (nextSig && nextSig === this._lastOverlaySig) {
        return;
      }
      const prevBounds = prevCfg?.bounds || {};
      const nextBounds = ov.config?.bounds || {};
      const prevMonKey = prevCfg?.active_monitor_profile || "";
      const nextMonKey = ov.config?.active_monitor_profile || "";
      const prevMon = (Array.isArray(this.overlayState?.monitors) ? this.overlayState.monitors : []).find((m) => m.profile_key === prevMonKey);
      const nextMon = (Array.isArray(ov.monitors) ? ov.monitors : []).find((m) => m.profile_key === nextMonKey);
      const dpiChanged =
        (prevMon && nextMon && (prevMon.dpi !== nextMon.dpi || Math.abs((prevMon.scale_factor || 1) - (nextMon.scale_factor || 1)) > 0.01));
      const monitorMoved =
        prevMonKey !== nextMonKey ||
        Boolean(dpiChanged) ||
        prevBounds.x !== nextBounds.x ||
        prevBounds.y !== nextBounds.y ||
        prevBounds.width !== nextBounds.width ||
        prevBounds.height !== nextBounds.height;

      this._lastOverlaySig = nextSig;
      this.overlayState = ov;
      const cfg = ov.config || {};
      this._lastSyncedDockMode = cfg.active_dock_mode === "air" ? "air" : "ground";
      this._applyDockAnchorUI(cfg.minimap_anchor === "top-right" ? "top-right" : "bottom-right");
      if ("air_manual_bg_opacity" in ov && !this._airManualSyncTimer) {
        const srvVal = ov.air_manual_bg_opacity;
        this._airManualBgOpacity =
          typeof srvVal === "number" && Number.isFinite(srvVal)
            ? Math.max(0.0, Math.min(1.0, srvVal))
            : null;
        this._airManualBgOverride =
          this._airManualBgOpacity !== null && this._airManualBgOpacity <= 0.01 ? "hide" : null;
      }

      // Consume backend-captured hotkey (supports mouse side buttons / system combos)
      if (ov.last_captured_hotkey && typeof ov.last_captured_hotkey.seq === "number") {
        if (this.lastCaptureSeq === null) {
          this.lastCaptureSeq = ov.last_captured_hotkey.seq;
        } else if (ov.last_captured_hotkey.seq > this.lastCaptureSeq) {
          this.lastCaptureSeq = ov.last_captured_hotkey.seq;
          if (this.recordingTarget && ov.last_captured_hotkey.binding) {
            this._commitRecordedHotkey(ov.last_captured_hotkey.binding);
          }
        }
      }

      // Consume real-time achievements
      this.achievementToast?.setConfig({
        enabled: cfg.achievement_enabled !== false,
        soundEnabled: cfg.achievement_sound !== false,
        position: cfg.achievement_position || "top-center",
        compassOffsetY: typeof cfg.compass_offset_y === "number" ? cfg.compass_offset_y : 44,
      });
      this.achievementToast?.consumeEvents(ov.achievements, ov.achievement_seq);

      if (this.isOverlayMode && this.isHostMode) {
        if (typeof ov.cas_temp_reveal_seq === "number" && ov.cas_temp_reveal_seq > this._consumedCasTempRevealSeq) {
          this._consumedCasTempRevealSeq = ov.cas_temp_reveal_seq;
          if (this._isCasMinimapAutoHideEligible()) {
            this._casTempReveal = Boolean(ov.cas_minimap_temp_reveal);
          }
        }
        if (ov.two_point_align_active && typeof ov.two_point_align_seq === "number" && ov.two_point_align_seq !== this._consumedTwoPointSeq) {
          this._consumedTwoPointSeq = ov.two_point_align_seq;
          this._enterTwoPointAlignMode();
        } else if (!ov.two_point_align_active && this._twoPointActive) {
          this._exitTwoPointAlignLayer();
        }
      }

      if (this.isOverlayMode) {
        const mapHidden = this.isHostMode && ov.running && !ov.visible;
        const minimapOff = cfg.minimap_enabled === false;
        const hideOnStandby = Boolean(cfg.minimap_hide_on_standby);
        const compassHideOnStandby = Boolean(cfg.compass_hide_on_standby);
        document.documentElement.classList.toggle("overlay-map-hidden", mapHidden);
        document.documentElement.classList.toggle("overlay-minimap-off", minimapOff);
        document.documentElement.classList.toggle("overlay-minimap-hide-standby", hideOnStandby);
        document.documentElement.classList.toggle("overlay-compass-hide-standby", compassHideOnStandby);
        const wasCasHidden = document.documentElement.classList.contains("overlay-cas-minimap-hidden");
        const nextCasHidden = this.isCasMinimapHidden();
        document.documentElement.classList.toggle("overlay-cas-minimap-hidden", nextCasHidden);
        if (wasCasHidden !== nextCasHidden) {
          this._reportMinimapRect(true);
        }
        const minimapHoverActive = Boolean(this.isHostMode && ov.running && ov.visible && !ov.interactive && ov.minimap_hover_active);
        document.documentElement.classList.toggle("overlay-minimap-hover", minimapHoverActive);
        this.mapCanvas?.setOverlayMinimapHoverActive?.(minimapHoverActive);

        const vw = Math.max(320, window.innerWidth || 1920);
        const vh = Math.max(240, window.innerHeight || 1080);
        const bounds = this._getOverlayViewportBounds();
        const compassY = Math.min(Math.max(0, typeof cfg.compass_offset_y === "number" ? cfg.compass_offset_y : 44), Math.max(20, vh - 90));
        const rawMapSize = typeof cfg.minimap_size === "number" ? cfg.minimap_size : 320;
        const mapSize = Math.min(Math.max(160, rawMapSize), bounds.maxMapSize);
        const rawMapX = typeof cfg.minimap_offset_x === "number" ? cfg.minimap_offset_x : 18;
        const rawMapY = typeof cfg.minimap_offset_y === "number" ? cfg.minimap_offset_y : 18;
        const mapX = Math.min(Math.max(0, rawMapX), Math.max(0, vw - mapSize));
        const mapY = Math.min(Math.max(0, rawMapY), Math.max(0, vh - mapSize));
        const mapBgOpacity = typeof cfg.overlay_map_bg_opacity === "number"
          ? cfg.overlay_map_bg_opacity
          : (typeof cfg.minimap_opacity === "number" ? cfg.minimap_opacity : 0.88);
        if (mapBgOpacity > 0.01) this._lastNonZeroBgOpacity = mapBgOpacity;
        const uiOpacity = typeof cfg.opacity === "number" ? cfg.opacity : 0.92;

        const rootStyle = document.documentElement.style;
        rootStyle.setProperty("--ov-compass-y", `${compassY}px`);
        if (!minimapLocked) {
          rootStyle.setProperty("--ov-map-size", `${mapSize}px`);
          rootStyle.setProperty("--ov-map-x", `${mapX}px`);
          rootStyle.setProperty("--ov-map-y", `${mapY}px`);
        }
        rootStyle.setProperty("--ov-ui-opacity", String(uiOpacity));

        this._compassEnabled = cfg.compass_enabled !== false;
        this._applyEffectiveOverlayRendering();
        if (cfg.strategy_tier && this.mapCanvas?.strategyTier !== cfg.strategy_tier) {
          this.mapCanvas?.setStrategyTier?.(cfg.strategy_tier);
        }
        if (typeof cfg.minimap_follow_player === "boolean") {
          this.mapCanvas?.setFollowPlayer?.(cfg.minimap_follow_player);
        }
        if (typeof cfg.minimap_heading_up === "boolean") {
          this.mapCanvas?.setHeadingUp?.(cfg.minimap_heading_up);
        }
        this.mapCanvas?.setStandbyPaused?.(this._computeMinimapPaused());
        this._syncInteractiveUI();
        if (!this._isDraggingMinimap) {
          requestAnimationFrame(() => {
            this.mapCanvas?.resize?.();
            this._reportMinimapRect(Boolean(monitorMoved));
          });
        }
      }

      this._syncControlsFromState(ov);
      if (!this.isOverlayMode) {
        this._applyEffectiveOverlayRendering();
      }
    }

    _syncControlsFromState(ov) {
      const e = this.els;
      const cfg = ov.config || {};
      const running = Boolean(ov.running);
      const visible = Boolean(ov.visible);
      const interactive = Boolean(ov.interactive);

      if (e.overlayStatusBadge) {
        if (!ov.supported) {
          e.overlayStatusBadge.textContent = "仅限 Win";
          e.overlayStatusBadge.className = "badge badge-muted";
        } else if (running) {
          e.overlayStatusBadge.textContent = !visible ? "已隐藏" : interactive ? "外框解锁（调位置大小）" : "外框锁定（内图可拖）";
          e.overlayStatusBadge.className = interactive ? "badge badge-warn" : visible ? "badge badge-cyan" : "badge badge-muted";
        } else {
          e.overlayStatusBadge.textContent = "未启动";
          e.overlayStatusBadge.className = "badge badge-muted";
        }
      }

      if (e.btnToggleDesktopOverlay) {
        e.btnToggleDesktopOverlay.textContent = running ? "关闭桌面悬浮窗" : "启动桌面悬浮窗";
      }
      if (e.btnModalStartStop) {
        e.btnModalStartStop.textContent = running ? "关闭桌面悬浮窗" : "启动桌面悬浮窗";
      }
      if (e.btnModalToggleVisible) {
        e.btnModalToggleVisible.disabled = !running;
        e.btnModalToggleVisible.textContent = visible ? "隐藏悬浮窗" : "显示悬浮窗";
      }
      if (e.btnModalToggleInteractive) {
        e.btnModalToggleInteractive.disabled = !running;
        e.btnModalToggleInteractive.textContent = interactive ? "锁定外框（内图可拖）" : "解锁外框（调位置大小）";
      }

      // Fullscreen warning
      const warnActive = Boolean(ov.fullscreen?.warning_active);
      if (e.fullscreenWarn) {
        e.fullscreenWarn.classList.toggle("hidden", !warnActive);
      }
      if (e.fullscreenWarnText && ov.fullscreen?.message) {
        e.fullscreenWarnText.textContent = ov.fullscreen.message;
      }
      if (e.sidebarOverlayFullscreenHint) {
        e.sidebarOverlayFullscreenHint.classList.toggle("hidden", !warnActive);
      }

      if (e.lblHotkey1) e.lblHotkey1.textContent = formatHotkeyBinding(cfg.hotkey_toggle_visible);
      if (e.lblHotkey2) e.lblHotkey2.textContent = formatHotkeyBinding(cfg.hotkey_toggle_interactive);

      const opPct = Math.round((cfg.opacity ?? 0.92) * 100);
      if (e.rangeOpacity && document.activeElement !== e.rangeOpacity) e.rangeOpacity.value = String(opPct);
      if (e.inputOpacity && document.activeElement !== e.inputOpacity) e.inputOpacity.value = String(opPct);
      if (e.rangeOverlayInlineOpacity && document.activeElement !== e.rangeOverlayInlineOpacity) e.rangeOverlayInlineOpacity.value = String(opPct);
      if (e.lblOverlayInlineOpacity) e.lblOverlayInlineOpacity.textContent = `${opPct}%`;

      if (e.chkCompassEnabled) e.chkCompassEnabled.checked = cfg.compass_enabled !== false;
      if (e.chkCompassHideStandby) e.chkCompassHideStandby.checked = Boolean(cfg.compass_hide_on_standby);
      const fov = cfg.compass_fov_deg ?? 120;
      if (e.rangeCompassFov && document.activeElement !== e.rangeCompassFov) e.rangeCompassFov.value = String(fov);
      if (e.inputCompassFov && document.activeElement !== e.inputCompassFov) e.inputCompassFov.value = String(fov);

      const cy = cfg.compass_offset_y ?? 44;
      if (e.rangeCompassOffsetY && document.activeElement !== e.rangeCompassOffsetY) e.rangeCompassOffsetY.value = String(cy);
      if (e.inputCompassOffsetY && document.activeElement !== e.inputCompassOffsetY) e.inputCompassOffsetY.value = String(cy);
      if (e.lblOverlayCompassYInline) e.lblOverlayCompassYInline.textContent = `${cy}px`;

      const ms = cfg.minimap_size ?? 320;
      if (e.rangeMinimapSize && document.activeElement !== e.rangeMinimapSize) e.rangeMinimapSize.value = String(ms);
      if (e.inputMinimapSize && document.activeElement !== e.inputMinimapSize) e.inputMinimapSize.value = String(ms);
      if (e.lblOverlayMapSizeInline) {
        e.lblOverlayMapSizeInline.textContent = `${ms}px`;
        const dpr = Number(window.devicePixelRatio) || 1;
        e.lblOverlayMapSizeInline.title = `逻辑 ${ms}px · 物理 ${Math.round(ms * dpr)}px @ ${Math.round(dpr * 100)}%`;
      }

      const mx = cfg.minimap_offset_x ?? 18;
      if (e.rangeMinimapX && document.activeElement !== e.rangeMinimapX) e.rangeMinimapX.value = String(mx);
      if (e.inputMinimapX && document.activeElement !== e.inputMinimapX) e.inputMinimapX.value = String(mx);

      const my = cfg.minimap_offset_y ?? 18;
      if (e.rangeMinimapY && document.activeElement !== e.rangeMinimapY) e.rangeMinimapY.value = String(my);
      if (e.inputMinimapY && document.activeElement !== e.inputMinimapY) e.inputMinimapY.value = String(my);

      const bgOpVal = typeof cfg.overlay_map_bg_opacity === "number" ? cfg.overlay_map_bg_opacity : (cfg.minimap_opacity ?? 0.88);
      if (bgOpVal > 0.01) this._lastNonZeroBgOpacity = bgOpVal;
      const mop = Math.round(bgOpVal * 100);
      if (e.rangeMinimapOpacity && document.activeElement !== e.rangeMinimapOpacity) e.rangeMinimapOpacity.value = String(mop);
      if (e.inputMinimapOpacity && document.activeElement !== e.inputMinimapOpacity) e.inputMinimapOpacity.value = String(mop);
      if (e.rangeOverlayMapOpacityInline && document.activeElement !== e.rangeOverlayMapOpacityInline) e.rangeOverlayMapOpacityInline.value = String(mop);
      if (e.lblOverlayMapOpacityInline) e.lblOverlayMapOpacityInline.textContent = `${mop}%`;
      if (e.rangeSidebarMapBgOpacity && document.activeElement !== e.rangeSidebarMapBgOpacity) e.rangeSidebarMapBgOpacity.value = String(mop);
      if (e.lblSidebarMapBgOpacity) e.lblSidebarMapBgOpacity.textContent = `${mop}%`;
      if (e.chkSidebarHideMapBg) e.chkSidebarHideMapBg.checked = bgOpVal <= 0.01;
      if (e.chkModalHideMapBg) e.chkModalHideMapBg.checked = bgOpVal <= 0.01;

      const tacOp = Math.round((cfg.overlay_tactical_opacity ?? 1.0) * 100);
      if (e.rangeOverlayTacticalOpacity && document.activeElement !== e.rangeOverlayTacticalOpacity) e.rangeOverlayTacticalOpacity.value = String(tacOp);
      if (e.inputOverlayTacticalOpacity && document.activeElement !== e.inputOverlayTacticalOpacity) e.inputOverlayTacticalOpacity.value = String(tacOp);
      if (e.rangeSidebarTacticalOpacity && document.activeElement !== e.rangeSidebarTacticalOpacity) e.rangeSidebarTacticalOpacity.value = String(tacOp);
      if (e.lblSidebarTacticalOpacity) e.lblSidebarTacticalOpacity.textContent = `${tacOp}%`;

      const dedupeOn = Boolean(cfg.overlay_dedupe_native_icons);
      const seeThroughOn = bgOpVal <= 0.01 && dedupeOn;
      if (e.chkOverlayDedupeNativeIcons) e.chkOverlayDedupeNativeIcons.checked = dedupeOn;
      if (e.chkSidebarDedupeNativeIcons) e.chkSidebarDedupeNativeIcons.checked = dedupeOn;
      if (e.chkOverlaySeeThroughAlign) e.chkOverlaySeeThroughAlign.checked = seeThroughOn;
      if (e.chkSidebarSeeThroughAlign) e.chkSidebarSeeThroughAlign.checked = seeThroughOn;
      const autoRestoreAirBg = cfg.overlay_auto_restore_bg_in_air !== false;
      if (e.chkSidebarAutoRestoreAirBg) e.chkSidebarAutoRestoreAirBg.checked = autoRestoreAirBg;
      if (e.chkModalAutoRestoreAirBg) e.chkModalAutoRestoreAirBg.checked = autoRestoreAirBg;
      const autoDockByMode = cfg.auto_dock_by_mode !== false;
      if (e.chkSidebarAutoDockByMode) e.chkSidebarAutoDockByMode.checked = autoDockByMode;
      if (e.chkModalAutoDockByMode) e.chkModalAutoDockByMode.checked = autoDockByMode;
      if (e.chkAutoAlignOnMatchStart) e.chkAutoAlignOnMatchStart.checked = cfg.auto_align_on_match_start !== false;
      const effParams = this.getEffectiveOverlayParams(true);
      this._syncAirRestoreHint(effParams);
      this._syncMapBgOpacityDisplay(effParams);
      this._syncAlignmentLabels(cfg);

      if (e.chkMinimapEnabled) e.chkMinimapEnabled.checked = cfg.minimap_enabled !== false;
      if (e.chkMinimapHideStandby) e.chkMinimapHideStandby.checked = Boolean(cfg.minimap_hide_on_standby);

      if (e.chkAchEnabled) e.chkAchEnabled.checked = cfg.achievement_enabled !== false;
      if (e.chkAchSound) e.chkAchSound.checked = cfg.achievement_sound !== false;
      if (e.selAchPosition) e.selAchPosition.value = cfg.achievement_position || "top-center";
      if (e.chkFloatBtnEnabled) e.chkFloatBtnEnabled.checked = cfg.float_button_enabled !== false;
      this._syncMonitorSelectors(ov);
    }

    setAirFilterMode(mode) {
      const next = mode === "on" || mode === "off" ? mode : "auto";
      if (this._manualAirMode === next) return;
      this._manualAirMode = next;
      this._syncDockModeToBackend();
    }

    getEffectiveDockMode() {
      if (this._manualAirMode === "on") return "air";
      if (this._manualAirMode === "off") return "ground";
      return this._isAirOverlayContext ? "air" : "ground";
    }

    _isTopRightAnchor() {
      const a = this.overlayState?.config?.minimap_anchor;
      if (a === "top-right") return true;
      if (a === "bottom-right") return false;
      return this._activeMinimapAnchor === "top-right";
    }

    _applyDockAnchorUI(anchor) {
      const norm = anchor === "top-right" ? "top-right" : "bottom-right";
      this._activeMinimapAnchor = norm;
      if (this.isOverlayMode) {
        document.documentElement.classList.toggle("overlay-dock-top-right", norm === "top-right");
      }
      if (this.els.lblMinimapOffsetYTitle) {
        this.els.lblMinimapOffsetYTitle.textContent = norm === "top-right" ? "顶边距 Y" : "底边距 Y";
      }
    }

    _syncDockModeToBackend() {
      const cfg = this.overlayState?.config;
      if (!cfg || cfg.auto_dock_by_mode === false) return;
      const nextMode = this.getEffectiveDockMode();
      const srvMode = cfg.active_dock_mode === "air" ? "air" : "ground";
      if (nextMode === srvMode && this._lastSyncedDockMode === nextMode) return;
      this._lastSyncedDockMode = nextMode;

      // Apply local preview immediately from cached monitor profile slot to avoid visual flicker
      const activeKey = this.overlayState?.active_monitor_key || cfg.active_monitor_profile || "";
      const prof = activeKey && cfg.monitor_profiles ? cfg.monitor_profiles[activeKey] : null;
      const slot = prof ? (nextMode === "air" ? prof.air_layout : prof.ground_layout) : null;
      if (slot && typeof slot.minimap_size === "number") {
        cfg.active_dock_mode = nextMode;
        cfg.minimap_anchor = slot.anchor === "top-right" ? "top-right" : "bottom-right";
        cfg.minimap_size = slot.minimap_size;
        cfg.minimap_offset_x = slot.minimap_offset_x;
        cfg.minimap_offset_y = slot.minimap_offset_y;
        this._applyDockAnchorUI(cfg.minimap_anchor);
        if (this.isOverlayMode) {
          this._reapplyOverlayViewportLayout();
        }
      }

      this._postJSON("/api/overlay/action", { action: "set_dock_mode", mode: nextMode }).then((res) => {
        if (res.ok && res.data?.overlay) {
          this.onOverlaySnapshot(res.data.overlay);
        }
      });
    }

    setUIStateSync(sync) {
      this.uiStateSync = sync || null;
    }

    applySharedUIState(st) {
      if (!st || typeof st !== "object") return;
      const e = this.els;
      if (e.chkCompassEnabled && typeof st.compass_enabled === "boolean") {
        e.chkCompassEnabled.checked = st.compass_enabled;
      }
      if (e.chkCompassHideStandby && typeof st.compass_hide_on_standby === "boolean") {
        e.chkCompassHideStandby.checked = st.compass_hide_on_standby;
      }
      if (typeof st.ground_compass_mode === "string") {
        const gcm = st.ground_compass_mode === "compact_abs" ? "compact_abs" : "tape";
        if (e.selGroundCompassMode) e.selGroundCompassMode.value = gcm;
        this.compassBar?.setGroundCompassMode?.(gcm);
      }
      if (e.chkMinimapEnabled && typeof st.minimap_enabled === "boolean") {
        e.chkMinimapEnabled.checked = st.minimap_enabled;
      }
      if (e.chkMinimapHideStandby && typeof st.minimap_hide_on_standby === "boolean") {
        e.chkMinimapHideStandby.checked = st.minimap_hide_on_standby;
      }
      if (typeof st.cas_auto_hide_minimap === "boolean") {
        this._casAutoHideMinimap = st.cas_auto_hide_minimap;
        if (!st.cas_auto_hide_minimap) {
          this._casTempReveal = false;
        }
        if (e.chkSidebarCasAutoHideMinimap) e.chkSidebarCasAutoHideMinimap.checked = st.cas_auto_hide_minimap;
        if (e.chkModalCasAutoHideMinimap) e.chkModalCasAutoHideMinimap.checked = st.cas_auto_hide_minimap;
        if (this.isOverlayMode) {
          this._syncCasMinimapVisibility(true);
        }
      }
      if (e.chkAchEnabled && typeof st.achievement_enabled === "boolean") {
        e.chkAchEnabled.checked = st.achievement_enabled;
      }
      if (e.chkAchSound && typeof st.achievement_sound === "boolean") {
        e.chkAchSound.checked = st.achievement_sound;
      }
      if (e.selAchPosition && st.achievement_position) {
        e.selAchPosition.value = st.achievement_position;
      }

      const compassY = typeof this.overlayState?.config?.compass_offset_y === "number"
        ? this.overlayState.config.compass_offset_y
        : 44;
      this.achievementToast?.setConfig({
        enabled: st.achievement_enabled !== false,
        soundEnabled: st.achievement_sound !== false,
        position: st.achievement_position || "top-center",
        compassOffsetY: compassY,
      });

      if (this.isOverlayMode) {
        const ov = this.overlayState;
        const mapHidden = Boolean(ov && this.isHostMode && ov.running && !ov.visible);
        const minimapOff = st.minimap_enabled === false;
        const hideOnStandby = Boolean(st.minimap_hide_on_standby);
        const compassHideOnStandby = Boolean(st.compass_hide_on_standby);
        document.documentElement.classList.toggle("overlay-map-hidden", mapHidden);
        document.documentElement.classList.toggle("overlay-minimap-off", minimapOff);
        document.documentElement.classList.toggle("overlay-minimap-hide-standby", hideOnStandby);
        document.documentElement.classList.toggle("overlay-compass-hide-standby", compassHideOnStandby);
        const minimapHoverActive = Boolean(this.isHostMode && ov.running && ov.visible && !ov.interactive && ov.minimap_hover_active);
        document.documentElement.classList.toggle("overlay-minimap-hover", minimapHoverActive);
        this.mapCanvas?.setOverlayMinimapHoverActive?.(minimapHoverActive);

        if (typeof st.compass_enabled === "boolean") {
          this._compassEnabled = st.compass_enabled;
        }
        this._syncCompassVisibility();
        this.mapCanvas?.setStandbyPaused?.(this._computeMinimapPaused());
        requestAnimationFrame(() => {
          this.mapCanvas?.resize?.();
          this._reportMinimapRect(false);
        });
      }
    }
  }

  class AirFollowController {
    constructor(opts) {
      const o = opts || {};
      this.storage = o.storage || (typeof localStorage !== "undefined" ? localStorage : null);
      this.storageKey = o.storageKey || "wt_ground_saved_follow_v1";
      this.getFollow = typeof o.getFollow === "function" ? o.getFollow : () => false;
      this.setFollowAndSync = typeof o.setFollowAndSync === "function" ? o.setFollowAndSync : () => {};
      this.restoreGroundView = typeof o.restoreGroundView === "function" ? o.restoreGroundView : () => {};

      this.inAirMode = false;
      this._modeInitialized = false;
      this._groundEnforcedForMatch = "";
      this.userCanceledInAir = false;
      this.lastMatchId = "";
      this._clearLegacySavedFollow();
    }

    _clearLegacySavedFollow() {
      if (!this.storage) return;
      try {
        this.storage.removeItem(this.storageKey);
      } catch (_err) {
        /* ignore */
      }
    }

    onMatchIdChange(matchId) {
      const m = String(matchId || "");
      if (m && m !== this.lastMatchId) {
        this.lastMatchId = m;
        this.userCanceledInAir = false;
        this._groundEnforcedForMatch = "";
      }
    }

    onModeTransition(nextIsAir, opts) {
      const air = Boolean(nextIsAir);
      const o = opts || {};
      if (air) {
        if (!this.inAirMode) {
          this.inAirMode = true;
          this._modeInitialized = true;
          this._groundEnforcedForMatch = "";
          this.userCanceledInAir = false;
          if (!this.getFollow()) {
            this.setFollowAndSync(true, { reason: o.reason || "enter_air" });
          }
        }
        return;
      }

      const wasAir = this.inAirMode;
      this.inAirMode = false;
      this.userCanceledInAir = false;

      const matchKey = String(o.matchId || this.lastMatchId || "");
      const inMatch = Boolean(o.inMatch);
      const shouldForceOff = Boolean(
        wasAir ||
          o.force ||
          !this._modeInitialized ||
          (inMatch && matchKey && this._groundEnforcedForMatch !== matchKey)
      );
      if (inMatch && matchKey) {
        this._groundEnforcedForMatch = matchKey;
      }
      if (o.inMatch !== false || o.force || wasAir) {
        this._modeInitialized = true;
      }

      if (shouldForceOff) {
        if (this.getFollow()) {
          this.setFollowAndSync(false, { reason: o.reason || (wasAir ? "return_ground" : "enter_ground") });
        }
        this.restoreGroundView(false);
      }
    }

    enforceGroundOff(reason) {
      this.onModeTransition(false, { force: true, reason: reason || "ground_align" });
    }

    onUserManualFollowChange(checked) {
      if (this.inAirMode && !checked) {
        this.userCanceledInAir = true;
      }
    }

    onRemoteFollowChange(checked) {
      if (this.inAirMode && !checked) {
        this.userCanceledInAir = true;
      }
    }
  }

  WTOverlayController.AirFollowController = AirFollowController;
  WTOverlayController.detectAirOverlayContext = detectAirOverlayContext;
  WTOverlayController.detectGroundCasMinimapHideContext = detectGroundCasMinimapHideContext;
  global.WTOverlayController = WTOverlayController;
})(window);
