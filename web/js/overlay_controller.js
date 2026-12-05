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

  class WTOverlayController {
    constructor(opts) {
      this.mapCanvas = opts.mapCanvas;
      this.compassBar = opts.compassBar;
      this.achievementToast = opts.achievementToast;
      this.uiStateSync = opts.uiStateSync || null;
      this.showToast = typeof opts.showToast === "function" ? opts.showToast : () => {};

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

      this._cacheEls();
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
        btnOverlayFitMonitor: document.getElementById("btnOverlayFitMonitor"),
        btnOverlayLockNow: document.getElementById("btnOverlayLockNow"),
        btnOverlayOpenSettings: document.getElementById("btnOverlayOpenSettings"),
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
        rangeMinimapOpacity: document.getElementById("rangeMinimapOpacity"),
        inputMinimapOpacity: document.getElementById("inputMinimapOpacity"),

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
      e.btnOverlayLockNow?.addEventListener("click", async () => {
        if (this.isHostMode) {
          await this._flushPendingMinimapAndBounds();
          this._doAction("set_interactive", false);
        } else {
          this.standaloneInteractive = false;
          this._syncInteractiveUI();
        }
      });

      e.btnRecheckFullscreen?.addEventListener("click", () => this._doAction("check_fullscreen"));
      e.btnDismissFullscreenWarn?.addEventListener("click", () => this._doAction("dismiss_fullscreen_warn"));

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
        const v = Math.max(160, Math.min(720, Math.round(Number(val))));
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
        max: 720,
        getCommitted: () => this.overlayState?.config?.minimap_size ?? 320,
        onCommit: (val, immediate) => applyMinimapSize(val, immediate),
      });

      const applyMinimapX = (val, immediate) => {
        const v = Math.max(-200, Math.min(2400, Math.round(Number(val))));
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
        max: 2400,
        getCommitted: () => this.overlayState?.config?.minimap_offset_x ?? 18,
        onCommit: (val, immediate) => applyMinimapX(val, immediate),
      });

      const applyMinimapY = (val, immediate) => {
        const v = Math.max(-200, Math.min(1600, Math.round(Number(val))));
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
        max: 1600,
        getCommitted: () => this.overlayState?.config?.minimap_offset_y ?? 18,
        onCommit: (val, immediate) => applyMinimapY(val, immediate),
      });

      const applyMinimapOpacityPct = (val, immediate) => {
        const pct = Math.max(25, Math.min(100, Math.round(Number(val))));
        const op = pct / 100;
        if (this.overlayState?.config) this.overlayState.config.minimap_opacity = op;
        if (e.rangeMinimapOpacity && document.activeElement !== e.rangeMinimapOpacity) e.rangeMinimapOpacity.value = String(pct);
        if (e.inputMinimapOpacity && document.activeElement !== e.inputMinimapOpacity) e.inputMinimapOpacity.value = String(pct);
        if (e.rangeOverlayMapOpacityInline && document.activeElement !== e.rangeOverlayMapOpacityInline) e.rangeOverlayMapOpacityInline.value = String(pct);
        if (e.lblOverlayMapOpacityInline) e.lblOverlayMapOpacityInline.textContent = `${pct}%`;
        this.mapCanvas?.setOverlayMode?.(this.isOverlayMode, op);
        this._debouncedPatchConfig({ minimap_opacity: op }, Boolean(immediate));
      };
      e.rangeMinimapOpacity?.addEventListener("input", () => applyMinimapOpacityPct(e.rangeMinimapOpacity.value, false));
      e.rangeOverlayMapOpacityInline?.addEventListener("input", () => applyMinimapOpacityPct(e.rangeOverlayMapOpacityInline.value, false));
      this._bindNumericSlider({
        rangeEl: e.rangeMinimapOpacity,
        inputEl: e.inputMinimapOpacity,
        min: 25,
        max: 100,
        getCommitted: () => Math.round((this.overlayState?.config?.minimap_opacity ?? 0.88) * 100),
        onCommit: (val, immediate) => applyMinimapOpacityPct(val, immediate),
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

      window.addEventListener("keydown", (ev) => this._handleCaptureKey(ev), true);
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

    _bindOverlayWindowDragResize() {
      const dragBar = this.els.overlayDragBar;
      if (dragBar) {
        dragBar.addEventListener("mousedown", (ev) => {
          if (ev.button !== 0 || ev.target.closest("button, input, label")) return;
          if (!this.isHostMode) return;
          ev.preventDefault();
          const dpr = window.devicePixelRatio || 1;
          const startX = ev.screenX;
          const startY = ev.screenY;
          const base = this.overlayState?.config?.bounds || {
            x: Math.round(window.screenX * dpr),
            y: Math.round(window.screenY * dpr),
            width: Math.round(window.outerWidth * dpr),
            height: Math.round(window.outerHeight * dpr),
          };
          const onMove = (mv) => {
            const dx = Math.round((mv.screenX - startX) * dpr);
            const dy = Math.round((mv.screenY - startY) * dpr);
            this._scheduleBoundsUpdate({ ...base, x: base.x + dx, y: base.y + dy }, false);
          };
          const onUp = (up) => {
            window.removeEventListener("mousemove", onMove);
            window.removeEventListener("mouseup", onUp);
            const dx = Math.round((up.screenX - startX) * dpr);
            const dy = Math.round((up.screenY - startY) * dpr);
            this._scheduleBoundsUpdate({ ...base, x: base.x + dx, y: base.y + dy }, true);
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
            if (ev.target.closest(".ov-map-resize-handle, .ov-map-inline-bar, input, label, button")) {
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
              curX = Math.max(-200, Math.min(2400, Math.round(baseX - (mv.clientX - startX))));
              curY = Math.max(-200, Math.min(1600, Math.round(baseY - (mv.clientY - startY))));
              // GPU-composited translation avoids layout reflow & transparent compositor ghosting during drag
              stage.style.transform = `translate3d(${baseX - curX}px, ${baseY - curY}px, 0)`;
            };
            const finishDrag = (up) => {
              if (up) up.stopPropagation();
              window.removeEventListener("mousemove", onMove, true);
              window.removeEventListener("mouseup", finishDrag, true);
              window.removeEventListener("blur", finishBlur);
              stage.style.transform = "";
              stage.classList.remove("ov-dragging");
              if (up) {
                curX = Math.max(-200, Math.min(2400, Math.round(baseX - (up.clientX - startX))));
                curY = Math.max(-200, Math.min(1600, Math.round(baseY - (up.clientY - startY))));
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
            const ns = Math.max(160, Math.min(720, Math.round(curSize + step)));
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
              const dx = pt.clientX - startX;
              const dy = pt.clientY - startY;
              const sx = dir.includes("e") ? dx : -dx;
              const sy = dir.includes("s") ? dy : -dy;
              const ns = Math.max(160, Math.min(720, Math.round(baseSize + (sx + sy) * 0.5)));
              const delta = ns - baseSize;
              let nx = baseX;
              let ny = baseY;
              if (dir.includes("e")) nx = Math.max(-200, Math.min(2400, baseX - delta));
              if (dir.includes("s")) ny = Math.max(-200, Math.min(1600, baseY - delta));
              return { ns, nx, ny };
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
      }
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
        requestAnimationFrame(() => {
          this.mapCanvas?.resize?.();
          this._reportMinimapRect(false);
        });
      }
    }

    _initHostMinimapRectSync() {
      if (!this.isOverlayMode || !this.isHostMode) return;
      if (typeof ResizeObserver !== "undefined" && this.els.mapCanvasStage) {
        this._stageResizeObserver = new ResizeObserver(() => this._reportMinimapRect(false));
        this._stageResizeObserver.observe(this.els.mapCanvasStage);
      }
      window.addEventListener("resize", () => this._reportMinimapRect(false));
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
        (root.classList.contains("overlay-standby") &&
          root.classList.contains("overlay-minimap-hide-standby") &&
          !root.classList.contains("overlay-interactive"));
      const visible = Boolean(!hiddenByClass && rect && rect.width >= 32 && rect.height >= 32);
      const dpr = Number(window.devicePixelRatio) || 1;
      const payload = {
        visible,
        left: rect ? rect.left : 0,
        top: rect ? rect.top : 0,
        width: rect ? rect.width : 0,
        height: rect ? rect.height : 0,
        dpr,
      };
      const sig = `${visible ? 1 : 0}:${Math.round(payload.left)}:${Math.round(payload.top)}:${Math.round(payload.width)}:${Math.round(payload.height)}:${dpr.toFixed(2)}`;
      if (!force && sig === this._minimapRectSig) return;
      this._minimapRectSig = sig;
      fetch("/api/overlay/minimap_rect", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      }).catch(() => {});
    }

    onLiveState(live) {
      if (!live) return;
      this._liveActive = live.status === "active" && live.in_match !== false;
      if (live.overlay) {
        this.onOverlaySnapshot(live.overlay);
      }
      if (!this.isOverlayMode) {
        this._syncCompassVisibility();
      }
      if (this.isOverlayMode) {
        const isStandby =
          live.status !== "active" ||
          live.in_match === false ||
          live.overlay_standby === true ||
          Boolean(live.lifecycle && live.lifecycle.overlay_hidden);
        document.documentElement.classList.toggle("overlay-standby", isStandby);
        this._syncCompassVisibility();
        this._reportMinimapRect(false);
        const ov = this.overlayState;
        const cfg = ov?.config || {};
        const mapHidden = this.isHostMode && ov?.running && !ov?.visible;
        const minimapOff = cfg.minimap_enabled === false;
        const hiddenByStandby = isStandby && Boolean(cfg.minimap_hide_on_standby) && !ov?.interactive;
        this.mapCanvas?.setStandbyPaused?.(mapHidden || minimapOff || hiddenByStandby);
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
      this._lastOverlaySig = nextSig;
      this.overlayState = ov;
      const cfg = ov.config || {};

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

      if (this.isOverlayMode) {
        const mapHidden = this.isHostMode && ov.running && !ov.visible;
        const minimapOff = cfg.minimap_enabled === false;
        const hideOnStandby = Boolean(cfg.minimap_hide_on_standby);
        const compassHideOnStandby = Boolean(cfg.compass_hide_on_standby);
        document.documentElement.classList.toggle("overlay-map-hidden", mapHidden);
        document.documentElement.classList.toggle("overlay-minimap-off", minimapOff);
        document.documentElement.classList.toggle("overlay-minimap-hide-standby", hideOnStandby);
        document.documentElement.classList.toggle("overlay-compass-hide-standby", compassHideOnStandby);
        const minimapHoverActive = Boolean(this.isHostMode && ov.running && ov.visible && !ov.interactive && ov.minimap_hover_active);
        document.documentElement.classList.toggle("overlay-minimap-hover", minimapHoverActive);
        this.mapCanvas?.setOverlayMinimapHoverActive?.(minimapHoverActive);

        const vw = Math.max(320, window.innerWidth || 1920);
        const vh = Math.max(240, window.innerHeight || 1080);
        const compassY = Math.min(Math.max(0, typeof cfg.compass_offset_y === "number" ? cfg.compass_offset_y : 44), Math.max(20, vh - 90));
        const rawMapSize = typeof cfg.minimap_size === "number" ? cfg.minimap_size : 320;
        const mapSize = Math.min(Math.max(160, rawMapSize), Math.max(160, Math.min(vw - 20, vh - 20)));
        const rawMapX = typeof cfg.minimap_offset_x === "number" ? cfg.minimap_offset_x : 18;
        const rawMapY = typeof cfg.minimap_offset_y === "number" ? cfg.minimap_offset_y : 18;
        const mapX = Math.min(Math.max(4, rawMapX), Math.max(4, vw - mapSize - 6));
        const mapY = Math.min(Math.max(4, rawMapY), Math.max(4, vh - mapSize - 6));
        const mapOpacity = typeof cfg.minimap_opacity === "number" ? cfg.minimap_opacity : 0.88;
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
        this.mapCanvas?.setOverlayMode?.(true, mapOpacity);
        if (cfg.strategy_tier && this.mapCanvas?.strategyTier !== cfg.strategy_tier) {
          this.mapCanvas?.setStrategyTier?.(cfg.strategy_tier);
        }
        if (typeof cfg.minimap_follow_player === "boolean") {
          this.mapCanvas?.setFollowPlayer?.(cfg.minimap_follow_player);
        }
        if (typeof cfg.minimap_heading_up === "boolean") {
          this.mapCanvas?.setHeadingUp?.(cfg.minimap_heading_up);
        }
        this.mapCanvas?.setStandbyPaused?.(mapHidden || minimapOff);
        this._syncInteractiveUI();
        if (!this._isDraggingMinimap) {
          requestAnimationFrame(() => {
            this.mapCanvas?.resize?.();
            this._reportMinimapRect(false);
          });
        }
      }

      this._syncControlsFromState(ov);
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
      if (e.lblOverlayMapSizeInline) e.lblOverlayMapSizeInline.textContent = `${ms}px`;

      const mx = cfg.minimap_offset_x ?? 18;
      if (e.rangeMinimapX && document.activeElement !== e.rangeMinimapX) e.rangeMinimapX.value = String(mx);
      if (e.inputMinimapX && document.activeElement !== e.inputMinimapX) e.inputMinimapX.value = String(mx);

      const my = cfg.minimap_offset_y ?? 18;
      if (e.rangeMinimapY && document.activeElement !== e.rangeMinimapY) e.rangeMinimapY.value = String(my);
      if (e.inputMinimapY && document.activeElement !== e.inputMinimapY) e.inputMinimapY.value = String(my);

      const mop = Math.round((cfg.minimap_opacity ?? 0.88) * 100);
      if (e.rangeMinimapOpacity && document.activeElement !== e.rangeMinimapOpacity) e.rangeMinimapOpacity.value = String(mop);
      if (e.inputMinimapOpacity && document.activeElement !== e.inputMinimapOpacity) e.inputMinimapOpacity.value = String(mop);
      if (e.rangeOverlayMapOpacityInline && document.activeElement !== e.rangeOverlayMapOpacityInline) e.rangeOverlayMapOpacityInline.value = String(mop);
      if (e.lblOverlayMapOpacityInline) e.lblOverlayMapOpacityInline.textContent = `${mop}%`;

      if (e.chkMinimapEnabled) e.chkMinimapEnabled.checked = cfg.minimap_enabled !== false;
      if (e.chkMinimapHideStandby) e.chkMinimapHideStandby.checked = Boolean(cfg.minimap_hide_on_standby);

      if (e.chkAchEnabled) e.chkAchEnabled.checked = cfg.achievement_enabled !== false;
      if (e.chkAchSound) e.chkAchSound.checked = cfg.achievement_sound !== false;
      if (e.selAchPosition) e.selAchPosition.value = cfg.achievement_position || "top-center";
      if (e.chkFloatBtnEnabled) e.chkFloatBtnEnabled.checked = cfg.float_button_enabled !== false;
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
        this.mapCanvas?.setStandbyPaused?.(mapHidden || minimapOff);
        requestAnimationFrame(() => {
          this.mapCanvas?.resize?.();
          this._reportMinimapRect(false);
        });
      }
    }
  }

  global.WTOverlayController = WTOverlayController;
})(window);
