/* Air Combat Missile Envelope & Loadout Manager (Manual Form + AI Screenshot Extract + Quick Bar) */
(function (global) {
  "use strict";

  function fmtRadiusKm(m) {
    if (typeof m !== "number" || !Number.isFinite(m) || m <= 0) return "--";
    if (m >= 1000) {
      const km = m / 1000;
      return km >= 10 ? `${Math.round(km)}km` : `${km.toFixed(1)}km`;
    }
    return `${Math.round(m)}m`;
  }

  function resizeImageFileToDataURL(file, maxDim) {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onerror = () => reject(new Error("读取图片失败"));
      reader.onload = () => {
        const img = new Image();
        img.onerror = () => reject(new Error("无法解析截图格式"));
        img.onload = () => {
          const w = img.naturalWidth || img.width;
          const h = img.naturalHeight || img.height;
          if (!w || !h) {
            reject(new Error("图片尺寸无效"));
            return;
          }
          const scale = Math.min(1, (maxDim || 1400) / Math.max(w, h));
          const tw = Math.max(1, Math.round(w * scale));
          const th = Math.max(1, Math.round(h * scale));
          const canvas = document.createElement("canvas");
          canvas.width = tw;
          canvas.height = th;
          const ctx = canvas.getContext("2d");
          ctx.drawImage(img, 0, 0, tw, th);
          resolve(canvas.toDataURL("image/jpeg", 0.86));
        };
        img.src = String(reader.result || "");
      };
      reader.readAsDataURL(file);
    });
  }

  class WTAirLoadoutModal {
    constructor(opts) {
      this.showToast = typeof opts?.showToast === "function" ? opts.showToast : () => {};
      this.uiStateSync = opts?.uiStateSync || null;
      this.onOpenAiHub = typeof opts?.onOpenAiHub === "function" ? opts.onOpenAiHub : () => {};
      this.userLibrary = [];
      this.builtinLibrary = [];
      this.allMissiles = [];
      this._missilesFetched = false;
      this.allBombs = [];
      this._bombsFetched = false;
      this.recommendedBombs = [];
      this.ironRecommendedBombs = [];
      this.defaultBombId = "";
      this._bombsModelKey = "";
      this._bombsNormModelKey = "";
      this.bombingUIState = {
        enabled: false,
        selectedBombId: "",
        bombByVehicle: {},
        bombsByVehicle: {},
        hasManualTarget: false,
        audioEnabled: true,
        followInGameMarker: true,
        releaseLeadMs: 180,
        pullupAlertMode: "combat",
        pullupMarginSec: 1.1,
        pickActive: false,
      };
      this.selectedMissileIDs = [];
      this.loadedMissilesForModel = [];
      this.loadedIronBombsForModel = [];
      this.selectedBombIDs = [];
      this.activeBombID = "";
      this._loadedModelKey = "";
      this._loadedDisplayName = "";
      this._acSearchTimer = 0;
      this._acSearchSeq = 0;
      this._acActiveIdx = -1;
      this._acResultsList = [];
      this._builtinNationFilter = "";
      this._loadError = "";
      this._isLoading = false;
      this.onRequestBombTargetPick =
        typeof opts?.onRequestBombTargetPick === "function" ? opts.onRequestBombTargetPick : () => {};
      this.currentModelRaw = "";
      this.currentKey = "";
      this.currentEnvelope = null;
      this._lastQuickSig = "";
      this._cacheEls();
      this._bindEvents();
      if (this.els.modal && typeof fetch === "function") {
        this.load();
      }
    }

    setUIStateSync(sync) {
      this.uiStateSync = sync || null;
    }

    _cacheEls() {
      this.els = {
        modal: document.getElementById("airLoadoutModal"),
        btnOpenSidebar: document.getElementById("btnOpenAirLoadoutModal"),
        btnClose: document.getElementById("btnCloseAirLoadoutModal"),
        btnCloseFooter: document.getElementById("btnCloseAirLoadoutFooter"),
        sidebarBadge: document.getElementById("airLoadoutCurrentBadge"),

        // Quick preset bar in viewport
        quickBar: document.getElementById("airPresetQuickBar"),

        // Manual / 3B Picker form
        inputAircraftSearch: document.getElementById("inputAirAircraftSearch"),
        aircraftSearchResults: document.getElementById("airAircraftSearchResults"),
        missilesBox: document.getElementById("airAircraftMissilesBox"),
        lblSelectedSpec: document.getElementById("lblAirSelectedSpec"),
        bombsBox: document.getElementById("airAircraftBombsBox"),
        lblSelectedBombs: document.getElementById("lblAirSelectedBombs"),
        btnApplyBombsNow: document.getElementById("btnAirApplyBombsNow"),
        manualFold: document.getElementById("airManualOverrideFold"),
        inputModelKey: document.getElementById("inputAirModelKey"),
        inputDisplayName: document.getElementById("inputAirDisplayName"),
        inputPresetId: document.getElementById("inputAirPresetId"),
        inputPresetName: document.getElementById("inputAirPresetName"),
        inputInnerRadius: document.getElementById("inputAirInnerRadius"),
        inputOuterRadius: document.getElementById("inputAirOuterRadius"),
        btnUseCurrentModel: document.getElementById("btnAirUseCurrentModel"),
        btnSavePreset: document.getElementById("btnSaveAirPreset"),

        // Vision extract
        dropZone: document.getElementById("airVisionDropZone"),
        fileInput: document.getElementById("inputAirVisionFile"),
        btnPickFile: document.getElementById("btnPickAirVisionFile"),
        visionStatus: document.getElementById("lblAirVisionStatus"),
        btnJumpAiHub: document.getElementById("btnAirJumpToAiHub"),

        // Libraries & Backup
        userList: document.getElementById("airUserLibraryList"),
        builtinSearch: document.getElementById("inputAirBuiltinSearch"),
        btnBuiltinSearch: document.getElementById("btnAirBuiltinSearch"),
        btnBuiltinClear: document.getElementById("btnAirBuiltinClear"),
        builtinNationChips: document.getElementById("airBuiltinNationChips"),
        builtinList: document.getElementById("airBuiltinLibraryList"),
        btnExport: document.getElementById("btnExportAirLoadouts"),
        btnImport: document.getElementById("btnImportAirLoadouts"),
        importFileInput: document.getElementById("inputAirImportFile"),
      };
    }

    _bindEvents() {
      const e = this.els;
      e.btnOpenSidebar?.addEventListener("click", () => this.open());
      e.btnClose?.addEventListener("click", () => this.close());
      e.btnCloseFooter?.addEventListener("click", () => this.close());
      e.modal?.addEventListener("click", (ev) => {
        if (ev.target === e.modal) this.close();
      });

      e.btnUseCurrentModel?.addEventListener("click", () => {
        if (this.currentKey || this.currentModelRaw) {
          const mk = this.currentKey || this.currentModelRaw;
          const disp = this.currentEnvelope?.display_name || mk;
          if (e.inputModelKey) e.inputModelKey.value = mk;
          if (e.inputDisplayName) e.inputDisplayName.value = disp;
          if (e.inputAircraftSearch) e.inputAircraftSearch.value = disp;
          if (e.inputPresetId) e.inputPresetId.value = "";
          this._loadAircraftMissiles(mk, disp);
        } else {
          this.showToast("当前 8111 暂未识别到固定翼机型，请在下方搜索选择机型", true);
        }
      });

      e.inputAircraftSearch?.addEventListener("input", () => {
        clearTimeout(this._acSearchTimer);
        const q = e.inputAircraftSearch.value.trim();
        this._acSearchTimer = setTimeout(() => this._searchOfflineAircraft(q), 60);
      });
      e.inputAircraftSearch?.addEventListener("focus", () => {
        const q = e.inputAircraftSearch.value.trim();
        this._searchOfflineAircraft(q);
      });
      e.inputAircraftSearch?.addEventListener("keydown", (ev) => {
        const box = e.aircraftSearchResults;
        if (!box || box.classList.contains("hidden") || !this._acResultsList.length) {
          if (ev.key === "ArrowDown") {
            ev.preventDefault();
            this._searchOfflineAircraft(e.inputAircraftSearch.value.trim());
          }
          return;
        }
        if (ev.key === "ArrowDown") {
          ev.preventDefault();
          this._acActiveIdx = (this._acActiveIdx + 1) % this._acResultsList.length;
          this._syncAcActiveItem();
        } else if (ev.key === "ArrowUp") {
          ev.preventDefault();
          this._acActiveIdx =
            this._acActiveIdx <= 0 ? this._acResultsList.length - 1 : this._acActiveIdx - 1;
          this._syncAcActiveItem();
        } else if (ev.key === "Enter") {
          const idx = this._acActiveIdx >= 0 ? this._acActiveIdx : 0;
          const item = this._acResultsList[idx];
          if (item) {
            ev.preventDefault();
            this._selectOfflineAircraft(item);
          }
        } else if (ev.key === "Escape") {
          ev.preventDefault();
          box.classList.add("hidden");
        }
      });
      document.addEventListener("click", (ev) => {
        const wrap = e.inputAircraftSearch?.closest(".air-ac-wrap");
        if (wrap && !wrap.contains(ev.target)) {
          e.aircraftSearchResults?.classList.add("hidden");
        }
      });

      e.btnSavePreset?.addEventListener("click", () => this.saveForm());
      e.btnApplyBombsNow?.addEventListener("click", () => this._applySelectedBombsToVehicle(true));
      e.btnJumpAiHub?.addEventListener("click", () => {
        this.onOpenAiHub();
      });

      // Vision upload & drag-drop
      e.btnPickFile?.addEventListener("click", () => e.fileInput?.click());
      e.fileInput?.addEventListener("change", () => {
        const file = e.fileInput.files && e.fileInput.files[0];
        e.fileInput.value = "";
        if (file) this.extractFromFile(file);
      });
      if (e.dropZone) {
        e.dropZone.addEventListener("dragover", (ev) => {
          ev.preventDefault();
          e.dropZone.classList.add("is-dragover");
        });
        e.dropZone.addEventListener("dragleave", () => {
          e.dropZone.classList.remove("is-dragover");
        });
        e.dropZone.addEventListener("drop", (ev) => {
          ev.preventDefault();
          e.dropZone.classList.remove("is-dragover");
          const file = ev.dataTransfer?.files?.[0];
          if (file && file.type.startsWith("image/")) {
            this.extractFromFile(file);
          }
        });
      }

      // Global Ctrl+V paste while modal is open
      window.addEventListener("paste", (ev) => {
        if (!this.isOpen()) return;
        const items = ev.clipboardData?.items;
        if (!items) return;
        for (const item of items) {
          if (item.type && item.type.startsWith("image/")) {
            const file = item.getAsFile();
            if (file) {
              ev.preventDefault();
              this.extractFromFile(file);
              return;
            }
          }
        }
      });

      e.builtinSearch?.addEventListener("input", () => this.renderBuiltinLibrary());
      e.builtinSearch?.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter") {
          ev.preventDefault();
          this.renderBuiltinLibrary();
        }
      });
      e.btnBuiltinSearch?.addEventListener("click", () => this.renderBuiltinLibrary());
      e.btnBuiltinClear?.addEventListener("click", () => {
        if (e.builtinSearch) e.builtinSearch.value = "";
        this._builtinNationFilter = "";
        this._syncNationChipUI();
        this.renderBuiltinLibrary();
      });
      e.builtinNationChips?.addEventListener("click", (ev) => {
        const btn = ev.target && ev.target.closest ? ev.target.closest(".air-nation-chip") : null;
        if (!btn) return;
        this._builtinNationFilter = btn.getAttribute("data-nation") || "";
        this._syncNationChipUI();
        this.renderBuiltinLibrary();
      });
      e.btnExport?.addEventListener("click", () => {
        window.open("/api/air/loadouts/export", "_blank", "noopener");
      });
      e.btnImport?.addEventListener("click", () => e.importFileInput?.click());
      e.importFileInput?.addEventListener("change", () => this.importFromFile());
    }

    isOpen() {
      return Boolean(this.els.modal && !this.els.modal.classList.contains("hidden"));
    }

    open() {
      if (!this.els.modal) return;
      this.els.modal.classList.remove("hidden");
      this.load().then(() => {
        if (this.currentKey || this.currentModelRaw) {
          const mk = this.currentKey || this.currentModelRaw;
          const disp = this.currentEnvelope?.display_name || mk;
          if (this.els.inputModelKey && !this.els.inputModelKey.value.trim()) {
            this.els.inputModelKey.value = mk;
          }
          if (this.els.inputDisplayName && !this.els.inputDisplayName.value.trim()) {
            this.els.inputDisplayName.value = disp;
          }
          if (this.els.inputAircraftSearch && !this.els.inputAircraftSearch.value.trim()) {
            this.els.inputAircraftSearch.value = disp;
          }
          if (this.loadedMissilesForModel.length === 0) {
            this._loadAircraftMissiles(mk, disp);
          }
        }
      });
    }

    close() {
      this.els.modal?.classList.add("hidden");
    }

    async load() {
      this._isLoading = true;
      this._loadError = "";
      if (this.builtinLibrary.length === 0) {
        this.renderBuiltinLibrary();
      }
      try {
        const res = await fetch("/api/air/loadouts", { cache: "no-store" });
        if (!res.ok) {
          this._loadError = `加载预设库失败 (HTTP ${res.status})`;
          this._isLoading = false;
          this.renderBuiltinLibrary();
          return null;
        }
        const data = await res.json();
        this.userLibrary = Array.isArray(data.user_library) ? data.user_library : [];
        this.builtinLibrary = Array.isArray(data.builtin_library) ? data.builtin_library : [];
        this._isLoading = false;
        this._loadError = "";
        if (data.current_model) this.currentModelRaw = data.current_model;
        if (data.current_key) this.currentKey = data.current_key;
        if (data.current_envelope) this.currentEnvelope = data.current_envelope;
        this.renderUserLibrary();
        this.renderBuiltinLibrary();
        return data;
      } catch (err) {
        this._isLoading = false;
        this._loadError = err && err.message ? `加载预设库失败：${err.message}` : "加载预设库失败（网络异常）";
        this.renderBuiltinLibrary();
        return null;
      }
    }

    onLiveState(live) {
      const lc = live && live.lifecycle ? live.lifecycle : null;
      const tel = live && live.telemetry ? live.telemetry : null;
      const env = live && live.air_envelope ? live.air_envelope : null;
      const isAirAlive = Boolean(
        live &&
          live.status === "active" &&
          lc &&
          lc.sub_mode === "air" &&
          !lc.is_uav &&
          lc.player_life_state !== "waiting_spawn" &&
          lc.player_life_state !== "dead"
      );

      if (tel && tel.vehicle_type) {
        this.currentModelRaw = tel.vehicle_type;
      }
      if (env && env.model_key) {
        this.currentKey = env.model_key;
      }
      this.currentEnvelope = env;
      this._activeBombingGuidance =
        live && live.in_match !== false && live.bombing_guidance ? live.bombing_guidance : null;

      if (live && live.ui_state) {
        this.setBombingUIState(live.ui_state);
      }
      if (isAirAlive && this.bombingUIState.enabled && this.currentModelRaw && this._bombsModelKey !== this.currentModelRaw) {
        this._ensureBombsLoaded(this.currentModelRaw);
      }

      if (this.els.sidebarBadge) {
        if (isAirAlive && env) {
          const rawName = String(env.display_name || env.model_key || "").trim();
          const lowName = rawName.toLowerCase();
          const isPlaceholder =
            !rawName ||
            lowName === "." ||
            lowName === ".." ||
            lowName === "..." ||
            rawName === "…" ||
            lowName === "dummy_plane" ||
            lowName === "unknown" ||
            lowName === "unknown_fixed_wing" ||
            lowName === "none" ||
            lowName === "null";
          const safeName = isPlaceholder
            ? (String(env.model_key || "").toLowerCase() === "dummy_plane" ? "机型同步中" : "待识别机型")
            : rawName;
          const badgeText = `${safeName} (${env.tier_label || env.source})`;
          this.els.sidebarBadge.textContent = badgeText;
          this.els.sidebarBadge.title = badgeText;
          this.els.sidebarBadge.className = "badge " + (env.source === "user" ? "badge-green" : env.source === "builtin" ? "badge-cyan" : "badge-muted");
        } else {
          this.els.sidebarBadge.textContent = "未在固定翼空战";
          this.els.sidebarBadge.title = "未在固定翼空战";
          this.els.sidebarBadge.className = "badge badge-muted";
        }
      }

      this._isAirAlive = isAirAlive;
      this._renderQuickBar(isAirAlive ? env : null);
    }

    setBombingUIState(st) {
      if (!st || typeof st !== "object") return;
      if (typeof st.bombing_guide_enabled === "boolean") {
        this.bombingUIState.enabled = st.bombing_guide_enabled;
      }
      if (typeof st.bombing_selected_bomb_id === "string") {
        this.bombingUIState.selectedBombId = st.bombing_selected_bomb_id;
      }
      if (st.bombing_bomb_by_vehicle && typeof st.bombing_bomb_by_vehicle === "object") {
        this.bombingUIState.bombByVehicle = { ...st.bombing_bomb_by_vehicle };
      }
      if (st.bombing_bombs_by_vehicle && typeof st.bombing_bombs_by_vehicle === "object") {
        this.bombingUIState.bombsByVehicle = { ...st.bombing_bombs_by_vehicle };
      }
      if ("bombing_manual_target_x" in st || "bombing_manual_target_y" in st) {
        this.bombingUIState.hasManualTarget =
          typeof st.bombing_manual_target_x === "number" && typeof st.bombing_manual_target_y === "number";
      }
      if (typeof st.bombing_audio_enabled === "boolean") {
        this.bombingUIState.audioEnabled = st.bombing_audio_enabled;
      }
      if (typeof st.bombing_follow_ingame_marker === "boolean") {
        this.bombingUIState.followInGameMarker = st.bombing_follow_ingame_marker;
      }
      if (typeof st.bombing_release_lead_ms === "number" && Number.isFinite(st.bombing_release_lead_ms)) {
        this.bombingUIState.releaseLeadMs = Math.round(Math.min(500, Math.max(0, st.bombing_release_lead_ms)) / 10) * 10;
      }
      if (typeof st.pullup_alert_mode === "string") {
        this.bombingUIState.pullupAlertMode = st.pullup_alert_mode;
      }
      if (typeof st.pullup_margin_sec === "number" && Number.isFinite(st.pullup_margin_sec)) {
        this.bombingUIState.pullupMarginSec = st.pullup_margin_sec;
      }
      if (this._isAirAlive) {
        if (this.bombingUIState.enabled && this.currentModelRaw && this._bombsModelKey !== this.currentModelRaw) {
          this._ensureBombsLoaded(this.currentModelRaw);
        }
        this._renderQuickBar(this.currentEnvelope);
      }
    }

    setBombTargetPickActive(active) {
      this.bombingUIState.pickActive = Boolean(active);
      if (this._isAirAlive) {
        this._renderQuickBar(this.currentEnvelope);
      }
    }

    async _ensureBombsLoaded(model) {
      const mKey = String(model || "");
      this._bombsModelKey = mKey;
      try {
        const q = mKey ? `?model=${encodeURIComponent(mKey)}` : "";
        const res = await fetch(`/api/offline/bombs${q}`, { cache: "no-store" });
        if (!res.ok) return;
        const data = await res.json();
        this.recommendedBombs = Array.isArray(data.recommended) ? data.recommended : [];
        this.ironRecommendedBombs = Array.isArray(data.iron_recommended) ? data.iron_recommended : [];
        this.defaultBombId = data.default_bomb_id || "";
        this._bombsNormModelKey = data.current_model_key || "";
        if (Array.isArray(data.bombs) && data.bombs.length > 0) {
          this.allBombs = data.bombs;
          this._bombsFetched = true;
        }
        this._lastQuickSig = "";
        if (this._isAirAlive) {
          this._renderQuickBar(this.currentEnvelope);
        }
      } catch (_) {}
    }

    async _ensureAllMissilesLoaded() {
      if (this._missilesFetched) return;
      this._missilesFetched = true;
      try {
        const res = await fetch("/api/offline/missiles", { cache: "no-store" });
        if (!res.ok) return;
        const data = await res.json();
        if (Array.isArray(data.missiles)) {
          this.allMissiles = data.missiles;
          this._lastQuickSig = "";
          if (this.currentEnvelope) {
            this._renderQuickBar(this.currentEnvelope);
          }
        }
      } catch (_) {}
    }

    _renderQuickBar(env) {
      const bar = this.els.quickBar;
      if (!bar) return;
      const hasMissileEnv = Boolean(env && Array.isArray(env.presets) && env.presets.length > 0);
      if (!this._isAirAlive || (!hasMissileEnv && !this.bombingUIState.enabled && !this.currentModelRaw)) {
        if (this._lastQuickSig !== "") {
          this._lastQuickSig = "";
          bar.classList.add("hidden");
          bar.innerHTML = "";
        }
        return;
      }

      const mode = hasMissileEnv && env.envelope_mode === "threat" ? "threat" : "own";
      const threatId = (env && env.threat_missile_id) || "us_aim_120a";
      if (mode === "threat" && !this._missilesFetched) {
        this._ensureAllMissilesLoaded();
      }

      const bSt = this.bombingUIState;
      const vehNorm = this._bombsNormModelKey || this.currentKey || "";
      const vehSavedBomb = vehNorm && bSt.bombByVehicle ? bSt.bombByVehicle[vehNorm] || "" : "";
      const activeBombId = vehSavedBomb || bSt.selectedBombId || this.defaultBombId || "";
      const envSig = hasMissileEnv
        ? `${mode}|${threatId}|${this.allMissiles.length}|${env.model_key}|${env.active_preset_id}|${env.presets.map((p) => `${p.id}:${p.name}:${p.outer_radius_m}`).join(",")}`
        : `nobomb_env:${this.currentModelRaw}`;
      const activeBg = this._activeBombingGuidance;
      const activeTargetSource =
        activeBg && activeBg.enabled && activeBg.target_source && activeBg.target_source !== "none" &&
        typeof activeBg.target_x === "number" && typeof activeBg.target_y === "number"
          ? activeBg.target_source
          : "";
      const bombSig = `${bSt.enabled ? 1 : 0}|${activeBombId}|${(bSt.bombsByVehicle?.[vehNorm] || []).join(",")}|${bSt.hasManualTarget ? 1 : 0}|${activeTargetSource}|${bSt.audioEnabled ? 1 : 0}|${bSt.followInGameMarker ? 1 : 0}|${bSt.releaseLeadMs}|${bSt.pullupAlertMode}|${bSt.pullupMarginSec}|${bSt.pickActive ? 1 : 0}|${this.ironRecommendedBombs.length}`;
      const sig = `${envSig}||${bombSig}`;
      if (sig === this._lastQuickSig) return;
      this._lastQuickSig = sig;

      bar.innerHTML = "";
      if (hasMissileEnv) {
        const title = document.createElement("span");
        title.className = "air-qbar-title";
        title.textContent = `${env.display_name || env.model_key}:`;
        bar.appendChild(title);

        // Mode toggle: Own missile vs Threat missile
        const btnOwn = document.createElement("button");
        btnOwn.type = "button";
        btnOwn.className = "air-qbar-chip air-qbar-mode" + (mode === "own" ? " active" : "");
        btnOwn.textContent = "我方挂载";
        btnOwn.addEventListener("click", () => {
          this.uiStateSync?.patch({ air_envelope_mode: "own" });
        });
        bar.appendChild(btnOwn);

        const btnThreat = document.createElement("button");
        btnThreat.type = "button";
        btnThreat.className = "air-qbar-chip air-qbar-mode is-threat" + (mode === "threat" ? " active" : "");
        btnThreat.textContent = "敌威胁";
        btnThreat.addEventListener("click", () => {
          this._ensureAllMissilesLoaded();
          this.uiStateSync?.patch({
            air_envelope_mode: "threat",
            air_threat_missile_id: env.threat_missile_id || "us_aim_120a",
          });
        });
        bar.appendChild(btnThreat);

        if (mode === "threat") {
          const commonThreats = [
            { id: "us_aim_120a", label: "AIM-120A" },
            { id: "us_aim_120c_5", label: "AIM-120C-5" },
            { id: "su_r_27er", label: "R-27ER" },
            { id: "su_r_77", label: "R-77" },
            { id: "cn_pl12", label: "PL-12" },
            { id: "fr_mica_em", label: "MICA-EM" },
            { id: "us_aim9m_sidewinder", label: "AIM-9M" },
            { id: "su_r_73", label: "R-73" },
          ];
          for (const tm of commonThreats) {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "air-qbar-chip is-threat" + (threatId === tm.id ? " active" : "");
            btn.textContent = tm.label;
            btn.addEventListener("click", () => {
              this.uiStateSync?.patch({
                air_envelope_mode: "threat",
                air_threat_missile_id: tm.id,
              });
            });
            bar.appendChild(btn);
          }
          if (this.allMissiles.length > 0) {
            const sel = document.createElement("select");
            sel.className = "air-qbar-select";
            sel.title = "选择任意离线库威胁导弹";
            for (const m of this.allMissiles) {
              const opt = document.createElement("option");
              opt.value = m.missile_id;
              const nm = m.name_en || m.name_zh || m.missile_id;
              opt.textContent = `[${m.guidance_type || "?"}] ${nm}`;
              if (m.missile_id === threatId) opt.selected = true;
              sel.appendChild(opt);
            }
            sel.addEventListener("change", () => {
              if (sel.value) {
                this.uiStateSync?.patch({
                  air_envelope_mode: "threat",
                  air_threat_missile_id: sel.value,
                });
              }
            });
            bar.appendChild(sel);
          }
        } else {
          for (const pr of env.presets) {
            const btn = document.createElement("button");
            btn.type = "button";
            btn.className = "air-qbar-chip" + (pr.id === env.active_preset_id ? " active" : "");
            const typeTag = pr.outer_label && pr.outer_label !== pr.name ? `${pr.outer_label} ` : "";
            btn.textContent = `${typeTag}${pr.name} (${fmtRadiusKm(pr.outer_radius_m)})`;
            btn.title = `内圈 NEZ ${fmtRadiusKm(pr.inner_radius_m)} / 外圈 ${fmtRadiusKm(pr.outer_radius_m)}`;
            btn.addEventListener("click", () => {
              const patch = {
                air_envelope_mode: "own",
                air_selected_presets: { [env.model_key]: pr.id },
              };
              const pBombs = Array.isArray(pr.bomb_ids) ? pr.bomb_ids.filter(Boolean) : [];
              const pDef = pr.default_bomb_id || pBombs[0] || "";
              if (pDef) {
                patch.bombing_bomb_by_vehicle = { [env.model_key]: pDef };
                patch.bombing_selected_bomb_id = "";
              }
              if (pBombs.length > 0) {
                patch.bombing_bombs_by_vehicle = { [env.model_key]: pBombs };
              }
              this.uiStateSync?.patch(patch);
            });
            bar.appendChild(btn);
          }
        }

        const sep = document.createElement("span");
        sep.className = "air-qbar-sep";
        bar.appendChild(sep);
      }

      // Bombing guidance quick controls (fixed-wing only)
      const btnBomb = document.createElement("button");
      btnBomb.type = "button";
      btnBomb.className = "air-qbar-chip is-bomb" + (bSt.enabled ? " active" : "");
      btnBomb.textContent = bSt.enabled ? "投弹引导:开" : "投弹引导";
      btnBomb.title = "开启/关闭全角度定角投弹引导（开启后左键短点地图标靶，右键短点清靶）";
      btnBomb.addEventListener("click", () => {
        const next = !bSt.enabled;
        if (next && this.currentModelRaw) {
          this._ensureBombsLoaded(this.currentModelRaw);
        }
        this.uiStateSync?.patch({ bombing_guide_enabled: next });
      });
      bar.appendChild(btnBomb);

      if (bSt.enabled) {
        const selBomb = document.createElement("select");
        selBomb.className = "air-qbar-select";
        selBomb.title = "选择当前机型合法铁炸弹（用于 RK4 气动弹道解算）";

        const fmtBombLabel = (b) => {
          const catTag = b.category === "retarded" ? "高阻" : b.category === "guided" ? "制导" : "低阻";
          const nm = b.name_zh || b.name_en || b.bomb_id;
          return `[${catTag}] ${nm} (${Math.round(b.mass_kg)}kg)`;
        };

        const recList = this.ironRecommendedBombs;
        const pinnedIds = Array.isArray(bSt.bombsByVehicle?.[vehNorm]) ? bSt.bombsByVehicle[vehNorm] : [];
        let quickBombs = recList;
        if (pinnedIds.length > 0) {
          const byId = new Map(recList.map((b) => [b.bomb_id, b]));
          const pinnedSpecs = pinnedIds.map((id) => byId.get(id)).filter(Boolean);
          if (pinnedSpecs.length > 0) {
            quickBombs = pinnedSpecs;
          }
        }
        if (quickBombs.length > 0) {
          for (const b of quickBombs) {
            const opt = document.createElement("option");
            opt.value = b.bomb_id;
            opt.textContent = fmtBombLabel(b);
            if (b.bomb_id === activeBombId) opt.selected = true;
            selBomb.appendChild(opt);
          }
        } else {
          const opt = document.createElement("option");
          opt.value = "";
          opt.textContent = "本机无铁炸弹";
          opt.disabled = true;
          opt.selected = true;
          selBomb.appendChild(opt);
          selBomb.disabled = true;
        }
        selBomb.addEventListener("change", () => {
          if (selBomb.value) {
            const mk = this._bombsNormModelKey || this.currentKey || "";
            if (mk) {
              this.uiStateSync?.patch({
                bombing_bomb_by_vehicle: { [mk]: selBomb.value },
                bombing_selected_bomb_id: "",
              });
            } else {
              this.uiStateSync?.patch({ bombing_selected_bomb_id: selBomb.value });
            }
          }
        });
        bar.appendChild(selBomb);

        const btnFollowMarker = document.createElement("button");
        btnFollowMarker.type = "button";
        btnFollowMarker.className = "air-qbar-chip" + (bSt.followInGameMarker ? " active" : "");
        btnFollowMarker.textContent = bSt.followInGameMarker ? "跟随游戏内标点:开" : "跟随游戏内标点:关";
        btnFollowMarker.title = "开启时游戏内轰炸指示标出现即强锁；多人局队友乱点可一键关闭";
        btnFollowMarker.addEventListener("click", () => {
          this.uiStateSync?.patch({ bombing_follow_ingame_marker: !bSt.followInGameMarker });
        });
        bar.appendChild(btnFollowMarker);

        const selLeadMs = document.createElement("select");
        selLeadMs.className = "air-qbar-select";
        selLeadMs.title = "投弹提前量 (ms)：含链路与按键/挂架反应总提前量（默认 180ms）";
        for (const msVal of [0, 100, 140, 180, 220, 280, 350]) {
          const opt = document.createElement("option");
          opt.value = String(msVal);
          opt.textContent = `提前${msVal}ms`;
          if (Math.abs((bSt.releaseLeadMs ?? 180) - msVal) <= 15) opt.selected = true;
          selLeadMs.appendChild(opt);
        }
        selLeadMs.addEventListener("change", () => {
          const v = Number(selLeadMs.value);
          this.uiStateSync?.patch({ bombing_release_lead_ms: Number.isFinite(v) ? v : 180 });
        });
        bar.appendChild(selLeadMs);

        const btnPick = document.createElement("button");
        btnPick.type = "button";
        btnPick.className = "air-qbar-chip is-bomb" + (bSt.pickActive ? " active" : "");
        btnPick.textContent = bSt.pickActive ? "点选地图中…" : "标定目标";
        btnPick.title = "左键短点地图可直接标靶，右键短点清除";
        btnPick.addEventListener("click", () => {
          this.onRequestBombTargetPick(!bSt.pickActive);
        });
        bar.appendChild(btnPick);

        if (bSt.hasManualTarget || activeTargetSource) {
          const btnClear = document.createElement("button");
          btnClear.type = "button";
          btnClear.className = "air-qbar-chip is-warn";
          btnClear.textContent = bSt.hasManualTarget ? "清除手动目标" : "清除轰炸目标";
          btnClear.title = "清除当前锁定的轰炸目标（手动标点/游戏标点/自动战区）";
          btnClear.addEventListener("click", () => {
            if (activeTargetSource === "ingame_marker" && !bSt.hasManualTarget) {
              this.uiStateSync?.patch({
                bombing_manual_target_x: null,
                bombing_manual_target_y: null,
                bombing_follow_ingame_marker: false,
              });
              this.showToast?.("已清除游戏内标点锁定并关闭自动跟随");
            } else if (activeTargetSource === "auto_base" && !bSt.hasManualTarget) {
              this.uiStateSync?.patch({
                bombing_manual_target_x: null,
                bombing_manual_target_y: null,
                bombing_guide_enabled: false,
              });
              this.showToast?.("已清除当前轰炸目标并关闭投弹引导");
            } else {
              this.uiStateSync?.patch({
                bombing_manual_target_x: null,
                bombing_manual_target_y: null,
              });
              this.showToast?.("已清除手动轰炸目标");
            }
          });
          bar.appendChild(btnClear);
        }

        const btnCue = document.createElement("button");
        btnCue.type = "button";
        btnCue.className = "air-qbar-chip" + (bSt.audioEnabled ? " active" : "");
        btnCue.textContent = bSt.audioEnabled ? "提示音:开" : "提示音:关";
        btnCue.title = "开启/关闭最后 3-2-1 投弹节拍提示音";
        btnCue.addEventListener("click", () => {
          this.uiStateSync?.patch({ bombing_audio_enabled: !bSt.audioEnabled });
        });
        bar.appendChild(btnCue);
      }

      // Pull-up alert quick mode selector
      const selPullup = document.createElement("select");
      selPullup.className = "air-qbar-select";
      selPullup.title = "防撞山/拉起告警灵敏度模式";
      for (const item of [
        { v: "combat", t: "拉起:钻山谷" },
        { v: "cruise", t: "拉起:稳健巡航" },
        { v: "visual_only", t: "拉起:仅视觉静默" },
      ]) {
        const opt = document.createElement("option");
        opt.value = item.v;
        opt.textContent = item.t;
        if (bSt.pullupAlertMode === item.v) opt.selected = true;
        selPullup.appendChild(opt);
      }
      selPullup.addEventListener("change", () => {
        const modeVal = selPullup.value;
        const defMargin = modeVal === "cruise" ? 2.7 : 1.1;
        this.uiStateSync?.patch({
          pullup_alert_mode: modeVal,
          pullup_margin_sec: defMargin,
        });
      });
      bar.appendChild(selPullup);

      bar.classList.remove("hidden");
    }

    _stripSearchSymbols(s) {
      return String(s || "")
        .toLowerCase()
        .replace(/[\s\-_./()（）[\]【】·:：]/g, "");
    }

    _syncNationChipUI() {
      const chips = this.els.builtinNationChips;
      if (!chips) return;
      for (const btn of chips.querySelectorAll(".air-nation-chip")) {
        const n = btn.getAttribute("data-nation") || "";
        btn.classList.toggle("active", n === this._builtinNationFilter);
      }
    }

    _syncAcActiveItem() {
      const box = this.els.aircraftSearchResults;
      if (!box) return;
      const items = box.querySelectorAll(".air-ac-item");
      items.forEach((el, i) => {
        el.classList.toggle("is-active", i === this._acActiveIdx);
        if (i === this._acActiveIdx && typeof el.scrollIntoView === "function") {
          el.scrollIntoView({ block: "nearest" });
        }
      });
    }

    _selectOfflineAircraft(ac) {
      if (!ac) return;
      const zh = ac.name_zh || ac.name_en || ac.model_key;
      if (this.els.inputModelKey) this.els.inputModelKey.value = ac.model_key;
      if (this.els.inputDisplayName) this.els.inputDisplayName.value = zh;
      if (this.els.inputAircraftSearch) this.els.inputAircraftSearch.value = zh;
      if (this.els.inputPresetId) this.els.inputPresetId.value = "";
      this.els.aircraftSearchResults?.classList.add("hidden");
      this._loadAircraftMissiles(ac.model_key, zh);
    }

    async _searchOfflineAircraft(q) {
      const box = this.els.aircraftSearchResults;
      if (!box) return;
      const seq = ++this._acSearchSeq;
      try {
        const res = await fetch(`/api/offline/aircraft?q=${encodeURIComponent(q || "")}&limit=30`, {
          cache: "no-store",
        });
        if (seq !== this._acSearchSeq) return;
        let list = [];
        if (res.ok) {
          const data = await res.json();
          if (seq !== this._acSearchSeq) return;
          list = Array.isArray(data.aircraft) ? data.aircraft : [];
        } else {
          // Fallback to builtin library fuzzy match if offline API fails
          const qNorm = this._stripSearchSymbols(q);
          list = (this.builtinLibrary || [])
            .filter((e) => {
              if (!qNorm) return true;
              const hay = this._stripSearchSymbols(`${e.model_key} ${e.display_name} ${(e.aliases || []).join(" ")}`);
              return hay.includes(qNorm);
            })
            .slice(0, 20)
            .map((e) => ({
              model_key: e.model_key,
              name_zh: e.display_name,
              name_en: e.display_name,
              br_rb: 0,
              missile_count: (e.presets || []).length,
            }));
        }
        this._acResultsList = list;
        this._acActiveIdx = list.length > 0 ? 0 : -1;
        box.innerHTML = "";
        if (list.length === 0) {
          box.innerHTML = `<div class="air-ac-empty">未匹配到“${q || ""}”相关离线机型，可尝试 F18 / J10 / Su27 或在下方「高级微调」手动填写代号</div>`;
          box.classList.remove("hidden");
          return;
        }
        list.forEach((ac, idx) => {
          const row = document.createElement("button");
          row.type = "button";
          row.className = "air-ac-item" + (idx === 0 ? " is-active" : "");
          const zh = ac.name_zh || ac.name_en || ac.model_key;
          const enSub = ac.name_en && ac.name_en !== zh ? ` (${ac.name_en})` : "";
          const mTag = ac.missile_count > 0 ? `${ac.missile_count}弹` : "无弹";
          const bTag = ac.iron_bomb_count > 0 ? ` · ${ac.iron_bomb_count}炸弹` : "";
          const brStr = ac.br_rb > 0 ? ` · BR ${Number(ac.br_rb).toFixed(1)}` : "";
          row.textContent = `${zh}${enSub} [${ac.model_key}]${brStr} · ${mTag}${bTag}`;
          row.addEventListener("mousedown", (ev) => {
            ev.preventDefault();
            this._selectOfflineAircraft(ac);
          });
          box.appendChild(row);
        });
        box.classList.remove("hidden");
      } catch (_) {
        if (seq !== this._acSearchSeq) return;
        box.innerHTML = '<div class="air-ac-empty">机型搜索请求失败，请检查后端连接</div>';
        box.classList.remove("hidden");
      }
    }

    _bombDragLabel(b) {
      if (!b) return "常规";
      if (b.category === "retarded" || (typeof b.brake_cx_k === "number" && b.brake_cx_k >= 1)) return "高阻";
      if (b.category === "guided") return "制导";
      const fin = b.caliber_m > 0 && b.length_m > 0 ? b.length_m / b.caliber_m : 0;
      const idLow = String(b.bomb_id || "").toLowerCase();
      if (fin >= 6.5 || idLow.includes("ldgp") || idLow.includes("mk_82") || idLow.includes("mk_83") || idLow.includes("mk_84")) {
        return "低阻";
      }
      return "常规";
    }

    _formatBombCapsuleLabel(b) {
      const dragTag = this._bombDragLabel(b);
      let nm = String(b.name_zh || b.name_en || b.bomb_id || "").trim();
      if (/^MK(\d+)/i.test(nm)) {
        nm = nm.replace(/^MK(\d+)/i, "Mk $1");
      }
      const lbMatch = nm.match(/\b(\d{3,5}\s*lb)\b/i);
      if (lbMatch) {
        const base = nm.replace(lbMatch[0], "").trim();
        return `[${dragTag}] ${base} · ${lbMatch[1].replace(/\s+/g, "").toLowerCase()}`;
      }
      if (b.category === "retarded" || (typeof b.mass_kg === "number" && /\d+\s*kg/i.test(nm))) {
        return `[${dragTag}] ${nm}`;
      }
      const wt = typeof b.mass_kg === "number" && b.mass_kg > 0 ? ` · ${Math.round(b.mass_kg)}kg` : "";
      return `[${dragTag}] ${nm}${wt}`;
    }

    _syncSelectedBombsHeader() {
      const lbl = this.els.lblSelectedBombs;
      const btnApply = this.els.btnApplyBombsNow;
      const hasAny = this.selectedBombIDs.length > 0 && this.loadedIronBombsForModel.length > 0;
      if (btnApply) btnApply.disabled = !hasAny;
      if (!lbl) return;
      if (this.loadedIronBombsForModel.length === 0) {
        lbl.textContent = "0 颗可用";
        return;
      }
      if (!hasAny) {
        lbl.textContent = `可选 ${this.loadedIronBombsForModel.length} 款`;
        return;
      }
      const actSpec = this.loadedIronBombsForModel.find((x) => x.bomb_id === this.activeBombID) || this.loadedIronBombsForModel[0];
      const actName = actSpec ? actSpec.name_zh || actSpec.name_en || actSpec.bomb_id : this.activeBombID;
      lbl.textContent = `已选 ${this.selectedBombIDs.length} 款 · 主计算: ${actName}`;
    }

    _renderBombCapsules() {
      const box = this.els.bombsBox;
      if (!box) return;
      const ironBombs = this.loadedIronBombsForModel || [];
      box.innerHTML = "";
      if (ironBombs.length === 0) {
        box.innerHTML = '<span class="meta-line">该机型无铁炸弹挂载</span>';
        this._syncSelectedBombsHeader();
        return;
      }
      for (const b of ironBombs) {
        const isSelected = this.selectedBombIDs.includes(b.bomb_id);
        const isPrimary = isSelected && this.activeBombID === b.bomb_id;
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "air-missile-chip air-bomb-chip" + (isSelected ? " active" : "") + (isPrimary ? " is-primary" : "");
        btn.setAttribute("data-bomb-id", b.bomb_id);
        btn.title = `${b.name_zh || b.name_en || b.bomb_id} (${Math.round(b.mass_kg || 0)}kg · ${this._bombDragLabel(b)})`;

        const textSpan = document.createElement("span");
        textSpan.className = "air-bomb-label";
        textSpan.textContent = this._formatBombCapsuleLabel(b);

        const starSpan = document.createElement("span");
        starSpan.className = "air-bomb-star" + (isPrimary ? " active" : "");
        starSpan.textContent = isPrimary ? "★" : "☆";
        starSpan.title = "设为主计算弹种 (RK4)";
        starSpan.addEventListener("click", (ev) => {
          ev.stopPropagation();
          if (!this.selectedBombIDs.includes(b.bomb_id)) {
            this.selectedBombIDs.push(b.bomb_id);
          }
          this.activeBombID = b.bomb_id;
          this._renderBombCapsules();
          this._applySelectedBombsToVehicle(false);
        });

        btn.appendChild(textSpan);
        btn.appendChild(starSpan);
        btn.addEventListener("click", () => {
          const idx = this.selectedBombIDs.indexOf(b.bomb_id);
          if (idx >= 0) {
            this.selectedBombIDs.splice(idx, 1);
            if (this.activeBombID === b.bomb_id) {
              this.activeBombID = this.selectedBombIDs[0] || "";
            }
          } else {
            this.selectedBombIDs.push(b.bomb_id);
            if (!this.activeBombID) {
              this.activeBombID = b.bomb_id;
            }
          }
          this._renderBombCapsules();
          this._applySelectedBombsToVehicle(false);
        });
        box.appendChild(btn);
      }
      this._syncSelectedBombsHeader();
    }

    _applySelectedBombsToVehicle(showToastFlag) {
      const mk = this._loadedModelKey || this.els.inputModelKey?.value.trim() || "";
      if (!mk) {
        if (showToastFlag) this.showToast("请先选择机型", true);
        return;
      }
      if (this.loadedIronBombsForModel.length === 0) {
        if (showToastFlag) this.showToast("该机型无合法铁炸弹可应用", true);
        return;
      }
      const list = this.selectedBombIDs.slice();
      const primary = this.activeBombID || list[0] || "";
      const patch = {};
      if (primary) {
        patch.bombing_bomb_by_vehicle = { [mk]: primary };
        patch.bombing_selected_bomb_id = "";
      } else {
        patch.bombing_bomb_by_vehicle = { [mk]: "" };
      }
      patch.bombing_bombs_by_vehicle = { [mk]: list };
      this.uiStateSync?.patch(patch);
      if (showToastFlag) {
        const spec = this.loadedIronBombsForModel.find((x) => x.bomb_id === primary);
        const nm = spec ? spec.name_zh || spec.name_en || spec.bomb_id : primary || "默认";
        this.showToast(`已应用到 ${this._loadedDisplayName || mk}：主弹 ${nm}（共 ${list.length} 款）`);
      }
    }

    async _loadAircraftMissiles(modelKey, displayName, presetOverride) {
      const box = this.els.missilesBox;
      const bombBox = this.els.bombsBox;
      if (!modelKey) return;
      this._loadedModelKey = modelKey;
      this._loadedDisplayName = displayName || modelKey;
      if (box) box.innerHTML = '<span class="meta-line">正在读取 3B 离线导弹库…</span>';
      if (bombBox) bombBox.innerHTML = '<span class="meta-line">正在读取该机型合法铁炸弹…</span>';
      try {
        const res = await fetch(`/api/offline/aircraft?model=${encodeURIComponent(modelKey)}`, {
          cache: "no-store",
        });
        if (!res.ok) return;
        const data = await res.json();
        const spec = data.spec || null;
        const canonicalKey = (spec && spec.model_key) || modelKey;
        this._loadedModelKey = canonicalKey;
        if (this.els.inputModelKey && canonicalKey) {
          this.els.inputModelKey.value = canonicalKey;
        }
        const missiles = Array.isArray(data.missiles) ? data.missiles : [];
        let ironBombs = Array.isArray(data.iron_bombs) ? data.iron_bombs : null;
        let defBombId = typeof data.default_bomb_id === "string" ? data.default_bomb_id : "";
        if (ironBombs === null) {
          try {
            const bRes = await fetch(`/api/offline/bombs?model=${encodeURIComponent(canonicalKey)}`, {
              cache: "no-store",
            });
            if (bRes.ok) {
              const bData = await bRes.json();
              ironBombs = Array.isArray(bData.iron_recommended) ? bData.iron_recommended : [];
              defBombId = bData.default_bomb_id || "";
            }
          } catch (_) {
            ironBombs = [];
          }
        }
        ironBombs = Array.isArray(ironBombs) ? ironBombs : [];

        this.loadedMissilesForModel = missiles;
        const presetMissiles = Array.isArray(presetOverride?.missile_ids) ? presetOverride.missile_ids : [];
        this.selectedMissileIDs = presetMissiles.filter((id) => missiles.some((m) => m.id === id));

        if (this.els.lblSelectedSpec) {
          if (spec) {
            const nm = spec.name_zh || spec.name_en || spec.model_key;
            this._loadedDisplayName = nm;
            if (this.els.inputDisplayName && !this.els.inputDisplayName.value.trim()) {
              this.els.inputDisplayName.value = nm;
            }
            this.els.lblSelectedSpec.textContent = `BR ${Number(spec.br_rb || 0).toFixed(1)} · ${missiles.length}款导弹 · ${ironBombs.length}款铁炸弹`;
          } else {
            this.els.lblSelectedSpec.textContent = displayName || modelKey;
          }
        }

        if (box) {
          box.innerHTML = "";
          if (missiles.length === 0) {
            box.innerHTML = '<span class="meta-line">该机型在离线库暂无空空导弹记录，可展开下方「高级微调」手动填写或使用右侧 AI 识图</span>';
          } else {
            for (const m of missiles) {
              const btn = document.createElement("button");
              btn.type = "button";
              btn.className = "air-missile-chip" + (this.selectedMissileIDs.includes(m.id) ? " active" : "");
              const nm = m.name_en || m.name_zh || m.id;
              const rngKm = m.sl_m09_head_r_max_m > 0 ? ` · ${(m.sl_m09_head_r_max_m / 1000).toFixed(1)}km` : "";
              btn.textContent = `[${m.guidance_type || "?"}] ${nm}${rngKm}`;
              btn.title = `${m.name_zh || nm} (${m.id})`;
              btn.addEventListener("click", () => {
                const idx = this.selectedMissileIDs.indexOf(m.id);
                if (idx >= 0) {
                  this.selectedMissileIDs.splice(idx, 1);
                  btn.classList.remove("active");
                } else {
                  this.selectedMissileIDs.push(m.id);
                  btn.classList.add("active");
                }
                const pickedNames = this.selectedMissileIDs.map((id) => {
                  const found = missiles.find((x) => x.id === id);
                  return found ? found.name_en || found.name_zh || found.id : id;
                });
                if (this.els.inputPresetName) {
                  this.els.inputPresetName.value = pickedNames.join(" + ");
                }
              });
              box.appendChild(btn);
            }
          }
        }

        // Populate aircraft-specific iron bombs
        this.loadedIronBombsForModel = ironBombs;
        const validBombIds = new Set(ironBombs.map((b) => b.bomb_id));
        const presetBombs = Array.isArray(presetOverride?.bomb_ids)
          ? presetOverride.bomb_ids.filter((id) => validBombIds.has(id))
          : [];
        const savedList = Array.isArray(this.bombingUIState.bombsByVehicle?.[canonicalKey])
          ? this.bombingUIState.bombsByVehicle[canonicalKey].filter((id) => validBombIds.has(id))
          : [];
        const savedDef = this.bombingUIState.bombByVehicle?.[canonicalKey] || "";

        if (ironBombs.length === 0) {
          this.selectedBombIDs = [];
          this.activeBombID = "";
        } else if (presetBombs.length > 0 || (presetOverride?.default_bomb_id && validBombIds.has(presetOverride.default_bomb_id))) {
          const pDef = presetOverride?.default_bomb_id && validBombIds.has(presetOverride.default_bomb_id) ? presetOverride.default_bomb_id : "";
          this.selectedBombIDs = presetBombs.slice();
          if (pDef && !this.selectedBombIDs.includes(pDef)) {
            this.selectedBombIDs.unshift(pDef);
          }
          this.activeBombID = pDef || this.selectedBombIDs[0] || "";
        } else if (savedList.length > 0) {
          this.selectedBombIDs = savedList.slice();
          if (savedDef && validBombIds.has(savedDef)) {
            if (!this.selectedBombIDs.includes(savedDef)) {
              this.selectedBombIDs.unshift(savedDef);
            }
            this.activeBombID = savedDef;
          } else {
            this.activeBombID = this.selectedBombIDs[0] || "";
          }
        } else if (savedDef && validBombIds.has(savedDef)) {
          this.selectedBombIDs = [savedDef];
          this.activeBombID = savedDef;
        } else if (defBombId && validBombIds.has(defBombId)) {
          this.selectedBombIDs = [defBombId];
          this.activeBombID = defBombId;
        } else {
          this.selectedBombIDs = [ironBombs[0].bomb_id];
          this.activeBombID = ironBombs[0].bomb_id;
        }
        this._renderBombCapsules();
      } catch (_) {
        if (box) box.innerHTML = '<span class="meta-line">读取导弹列表失败</span>';
        if (bombBox) bombBox.innerHTML = '<span class="meta-line">读取铁炸弹列表失败</span>';
      }
    }

    async saveForm() {
      const e = this.els;
      const modelKey = e.inputModelKey?.value.trim() || "";
      const displayName = e.inputDisplayName?.value.trim() || "";
      const presetId = e.inputPresetId?.value.trim() || "";
      let presetName = e.inputPresetName?.value.trim() || "";
      const manualOpen = Boolean(e.manualFold && e.manualFold.open);
      const innerM = Number(e.inputInnerRadius?.value) || 0;
      const outerM = Number(e.inputOuterRadius?.value) || 0;

      if (!modelKey) {
        this.showToast("请先搜索选择机型或点「带入当前机型」", true);
        return;
      }
      if (this.selectedMissileIDs.length === 0 && this.selectedBombIDs.length === 0 && (innerM < 100 || outerM < 100)) {
        this.showToast("请至少点选一款导弹/铁炸弹，或展开「高级微调」填写射程半径（≥100m）", true);
        return;
      }
      if (!presetName && this.selectedBombIDs.length > 0) {
        const bNames = this.selectedBombIDs.map((id) => {
          const found = this.loadedIronBombsForModel.find((x) => x.bomb_id === id);
          return found ? found.name_zh || found.name_en || found.bomb_id : id;
        });
        presetName = bNames.join(" + ");
      }

      const payload = {
        model_key: modelKey,
        display_name: displayName,
        preset_id: presetId,
        preset_name: presetName || "自定义挂载",
        missile_ids: this.selectedMissileIDs.slice(),
        bomb_ids: this.selectedBombIDs.slice(),
        default_bomb_id: this.activeBombID || this.selectedBombIDs[0] || "",
      };
      if (manualOpen || this.selectedMissileIDs.length === 0) {
        payload.inner_radius_m = Math.round(innerM);
        payload.outer_radius_m = Math.round(Math.max(innerM, outerM));
      }

      try {
        const resp = await fetch("/api/air/loadouts/save", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok || !data.ok) {
          this.showToast(data.error || "保存挂载配置失败", true);
          return;
        }
        this.userLibrary = Array.isArray(data.user_library) ? data.user_library : [];
        if (e.inputPresetId) e.inputPresetId.value = "";
        this.renderUserLibrary();
        if (this.selectedBombIDs.length > 0) {
          this._applySelectedBombsToVehicle(false);
        }
        this.showToast("空战挂载已保存到 user_extensions/air_loadouts.json");
      } catch (err) {
        this.showToast(`保存失败: ${err?.message || "网络异常"}`, true);
      }
    }

    async extractFromFile(file) {
      const e = this.els;
      if (e.btnJumpAiHub) e.btnJumpAiHub.classList.add("hidden");
      if (e.visionStatus) {
        e.visionStatus.className = "ai-test-result testing";
        e.visionStatus.textContent = "正在缩放截图并调用多模态识图模型提取导弹包线…";
      }
      try {
        const dataUrl = await resizeImageFileToDataURL(file, 1400);
        const resp = await fetch("/api/air/loadouts/extract", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            image_data_url: dataUrl,
            model_key: e.inputModelKey?.value.trim() || this.currentKey || "",
          }),
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok || !data.ok) {
          if (e.visionStatus) {
            e.visionStatus.className = "ai-test-result err";
            e.visionStatus.textContent = `✕ ${data.error || "识图失败"}`;
          }
          if (data.error_code === "vision_not_configured" && e.btnJumpAiHub) {
            e.btnJumpAiHub.classList.remove("hidden");
          }
          return;
        }
        const r = data.result || {};
        if (e.inputModelKey && r.model_key) e.inputModelKey.value = r.model_key;
        if (e.inputDisplayName && r.display_name) e.inputDisplayName.value = r.display_name;
        if (e.inputPresetId) e.inputPresetId.value = "";
        if (e.inputPresetName && r.preset_name) e.inputPresetName.value = r.preset_name;
        if (e.inputInnerRadius && r.inner_radius_m) e.inputInnerRadius.value = String(r.inner_radius_m);
        if (e.inputOuterRadius && r.outer_radius_m) e.inputOuterRadius.value = String(r.outer_radius_m);
        if (e.manualFold) e.manualFold.open = true;

        if (e.visionStatus) {
          e.visionStatus.className = "ai-test-result ok";
          e.visionStatus.textContent = `✓ 已识别并回填（置信度: ${r.confidence || "medium"}）${r.note ? " · " + r.note : ""} — 请核对后点击「保存入库」`;
        }
      } catch (err) {
        if (e.visionStatus) {
          e.visionStatus.className = "ai-test-result err";
          e.visionStatus.textContent = `✕ 识图处理失败: ${err?.message || "未知错误"}`;
        }
      }
    }

    async deletePreset(modelKey, presetID) {
      try {
        const resp = await fetch("/api/air/loadouts/delete", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ model_key: modelKey, preset_id: presetID || "" }),
        });
        const data = await resp.json().catch(() => ({}));
        if (resp.ok && data.ok) {
          this.userLibrary = Array.isArray(data.user_library) ? data.user_library : [];
          this.renderUserLibrary();
          this.showToast("已删除自定义挂载");
        }
      } catch (_) {
        this.showToast("删除失败", true);
      }
    }

    async importFromFile() {
      const input = this.els.importFileInput;
      const file = input?.files?.[0];
      if (!file) return;
      input.value = "";
      try {
        const text = await file.text();
        const resp = await fetch("/api/air/loadouts/import", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ raw_json: text, merge: true }),
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok || !data.ok) {
          this.showToast(data.error || "导入失败", true);
          return;
        }
        this.userLibrary = Array.isArray(data.user_library) ? data.user_library : [];
        this.renderUserLibrary();
        this.showToast(`已成功导入 ${data.imported || 0} 个机型的自定义包线`);
      } catch (err) {
        this.showToast(`导入失败: ${err?.message || "文件格式错误"}`, true);
      }
    }

    _fillForm(entry, preset) {
      const e = this.els;
      if (e.inputModelKey) e.inputModelKey.value = entry.model_key || "";
      if (e.inputDisplayName) e.inputDisplayName.value = entry.display_name || "";
      if (e.inputAircraftSearch) e.inputAircraftSearch.value = entry.display_name || entry.model_key || "";
      if (e.inputPresetId) e.inputPresetId.value = entry.source === "user" ? preset.id || "" : "";
      if (e.inputPresetName) e.inputPresetName.value = preset.name || "";
      if (e.inputInnerRadius) e.inputInnerRadius.value = String(preset.inner_radius_m || 3500);
      if (e.inputOuterRadius) e.inputOuterRadius.value = String(preset.outer_radius_m || 22000);
      if (entry.model_key) {
        this._loadAircraftMissiles(entry.model_key, entry.display_name || entry.model_key, preset);
      }
    }

    renderUserLibrary() {
      const list = this.els.userList;
      if (!list) return;
      list.innerHTML = "";
      if (!this.userLibrary || this.userLibrary.length === 0) {
        list.innerHTML = '<div class="meta-line">暂无自定义机型配置（可通过左侧表单或截图识别添加）</div>';
        return;
      }
      for (const entry of this.userLibrary) {
        for (const pr of entry.presets || []) {
          const row = document.createElement("div");
          row.className = "air-lib-row";
          const info = document.createElement("span");
          info.className = "air-lib-info";
          const bombTag = Array.isArray(pr.bomb_ids) && pr.bomb_ids.length > 0 ? ` · ${pr.bomb_ids.length}款铁炸弹` : "";
          info.textContent = `${entry.display_name || entry.model_key} [${pr.name}] · 内 ${fmtRadiusKm(pr.inner_radius_m)} / 外 ${fmtRadiusKm(pr.outer_radius_m)}${bombTag}`;
          const ops = document.createElement("div");
          ops.className = "air-lib-ops";
          const btnEdit = document.createElement("button");
          btnEdit.type = "button";
          btnEdit.className = "btn-mini";
          btnEdit.textContent = "编辑";
          btnEdit.addEventListener("click", () => this._fillForm(entry, pr));
          const btnDel = document.createElement("button");
          btnDel.type = "button";
          btnDel.className = "btn-mini btn-warn";
          btnDel.textContent = "删除";
          btnDel.addEventListener("click", () => this.deletePreset(entry.model_key, pr.id));
          ops.appendChild(btnEdit);
          ops.appendChild(btnDel);
          row.appendChild(info);
          row.appendChild(ops);
          list.appendChild(row);
        }
      }
    }

    _normalizeNationAliases(nation) {
      const n = String(nation || "").trim();
      const map = {
        美: ["美", "美国", "美系", "us", "usa"],
        "苏/俄": ["苏", "俄", "苏联", "俄罗斯", "苏系", "苏俄", "ussr", "ru", "russia"],
        德: ["德", "德国", "德系", "de", "ger", "germany"],
        英: ["英", "英国", "英系", "uk", "gb", "britain"],
        日: ["日", "日本", "日系", "jp", "japan"],
        中: ["中", "中国", "中系", "cn", "china", "plaaf"],
        意: ["意", "意大利", "意系", "it", "italy"],
        法: ["法", "法国", "法系", "fr", "france"],
        瑞: ["瑞", "瑞典", "瑞典系", "se", "swe", "sweden"],
        以: ["以", "以色列", "以系", "il", "israel"],
      };
      for (const [k, aliases] of Object.entries(map)) {
        if (n === k || n.includes(k) || aliases.includes(n.toLowerCase())) {
          return aliases.join(" ");
        }
      }
      return n;
    }

    renderBuiltinLibrary() {
      const list = this.els.builtinList;
      if (!list) return;
      const qRaw = (this.els.builtinSearch?.value || "").trim().toLowerCase();
      const qSym = this._stripSearchSymbols(qRaw);
      const nationChip = (this._builtinNationFilter || "").trim();
      list.innerHTML = "";
      if (this._isLoading && (this.builtinLibrary || []).length === 0) {
        list.innerHTML = '<div class="air-ac-empty">正在加载内置 10 国战机预设库…</div>';
        return;
      }
      if (this._loadError && (this.builtinLibrary || []).length === 0) {
        const errBox = document.createElement("div");
        errBox.className = "air-ac-empty";
        errBox.textContent = `${this._loadError} `;
        const retryBtn = document.createElement("button");
        retryBtn.type = "button";
        retryBtn.className = "btn-mini";
        retryBtn.textContent = "重试";
        retryBtn.addEventListener("click", () => this.load());
        errBox.appendChild(retryBtn);
        list.appendChild(errBox);
        return;
      }
      const filtered = (this.builtinLibrary || []).filter((e) => {
        if (nationChip) {
          const entryNation = String(e.nation || "");
          if (!entryNation.includes(nationChip)) return false;
        }
        if (!qRaw) return true;
        const nationAliases = this._normalizeNationAliases(e.nation);
        const presetNames = (e.presets || []).map((p) => p.name).join(" ");
        const hayRaw = `${e.model_key} ${e.display_name} ${e.nation || ""} ${nationAliases} ${(e.aliases || []).join(" ")} ${presetNames}`.toLowerCase();
        if (hayRaw.includes(qRaw)) return true;
        if (qSym) {
          const haySym = this._stripSearchSymbols(hayRaw);
          if (haySym.includes(qSym)) return true;
        }
        return false;
      });
      if (filtered.length === 0) {
        list.innerHTML = '<div class="air-ac-empty">未找到匹配的内置战机预设（可点“清空”或切换上方国家标签）</div>';
        return;
      }
      for (const entry of filtered) {
        for (const pr of entry.presets || []) {
          const row = document.createElement("div");
          row.className = "air-lib-row";
          const info = document.createElement("span");
          info.className = "air-lib-info";
          info.textContent = `[${entry.nation || "-"}] ${entry.display_name} · ${pr.name} (内 ${fmtRadiusKm(pr.inner_radius_m)} / 外 ${fmtRadiusKm(pr.outer_radius_m)})`;
          const btnClone = document.createElement("button");
          btnClone.type = "button";
          btnClone.className = "btn-mini";
          btnClone.textContent = "克隆微调";
          btnClone.addEventListener("click", () => this._fillForm(entry, pr));
          row.appendChild(info);
          row.appendChild(btnClone);
          list.appendChild(row);
        }
      }
    }
  }

  global.WTAirLoadoutModal = WTAirLoadoutModal;
})(window);
