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
      this.currentModelRaw = "";
      this.currentKey = "";
      this.currentEnvelope = null;
      this._lastQuickSig = "";
      this._cacheEls();
      this._bindEvents();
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

        // Manual form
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
          if (e.inputModelKey) e.inputModelKey.value = this.currentKey || this.currentModelRaw;
          if (e.inputDisplayName && this.currentEnvelope?.display_name) {
            e.inputDisplayName.value = this.currentEnvelope.display_name;
          }
          if (e.inputPresetId) e.inputPresetId.value = "";
        } else {
          this.showToast("当前 8111 暂未识别到固定翼机型，请手动填写代号", true);
        }
      });

      e.btnSavePreset?.addEventListener("click", () => this.saveForm());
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
        if (this.els.inputModelKey && !this.els.inputModelKey.value.trim() && (this.currentKey || this.currentModelRaw)) {
          this.els.inputModelKey.value = this.currentKey || this.currentModelRaw;
          if (this.els.inputDisplayName && this.currentEnvelope?.display_name) {
            this.els.inputDisplayName.value = this.currentEnvelope.display_name;
          }
        }
      });
    }

    close() {
      this.els.modal?.classList.add("hidden");
    }

    async load() {
      try {
        const res = await fetch("/api/air/loadouts", { cache: "no-store" });
        if (!res.ok) return null;
        const data = await res.json();
        this.userLibrary = Array.isArray(data.user_library) ? data.user_library : [];
        this.builtinLibrary = Array.isArray(data.builtin_library) ? data.builtin_library : [];
        if (data.current_model) this.currentModelRaw = data.current_model;
        if (data.current_key) this.currentKey = data.current_key;
        if (data.current_envelope) this.currentEnvelope = data.current_envelope;
        this.renderUserLibrary();
        this.renderBuiltinLibrary();
        return data;
      } catch (_) {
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

      if (this.els.sidebarBadge) {
        if (isAirAlive && env) {
          this.els.sidebarBadge.textContent = `${env.display_name || env.model_key} (${env.tier_label || env.source})`;
          this.els.sidebarBadge.className = "badge " + (env.source === "user" ? "badge-green" : env.source === "builtin" ? "badge-cyan" : "badge-muted");
        } else {
          this.els.sidebarBadge.textContent = "未在固定翼空战";
          this.els.sidebarBadge.className = "badge badge-muted";
        }
      }

      this._renderQuickBar(isAirAlive ? env : null);
    }

    _renderQuickBar(env) {
      const bar = this.els.quickBar;
      if (!bar) return;
      if (!env || !Array.isArray(env.presets) || env.presets.length === 0) {
        if (this._lastQuickSig !== "") {
          this._lastQuickSig = "";
          bar.classList.add("hidden");
          bar.innerHTML = "";
        }
        return;
      }
      const sig = `${env.model_key}|${env.active_preset_id}|${env.presets.map((p) => `${p.id}:${p.name}:${p.outer_radius_m}`).join(",")}`;
      if (sig === this._lastQuickSig) return;
      this._lastQuickSig = sig;

      bar.innerHTML = "";
      const title = document.createElement("span");
      title.className = "air-qbar-title";
      title.textContent = `${env.display_name || env.model_key}:`;
      bar.appendChild(title);

      for (const pr of env.presets) {
        const btn = document.createElement("button");
        btn.type = "button";
        btn.className = "air-qbar-chip" + (pr.id === env.active_preset_id ? " active" : "");
        btn.textContent = `${pr.name} (${fmtRadiusKm(pr.outer_radius_m)})`;
        btn.title = `内圈 ${fmtRadiusKm(pr.inner_radius_m)} / 外圈 ${fmtRadiusKm(pr.outer_radius_m)}`;
        btn.addEventListener("click", () => {
          this.uiStateSync?.patch({
            air_selected_presets: { [env.model_key]: pr.id },
          });
        });
        bar.appendChild(btn);
      }
      bar.classList.remove("hidden");
    }

    async saveForm() {
      const e = this.els;
      const modelKey = e.inputModelKey?.value.trim() || "";
      const displayName = e.inputDisplayName?.value.trim() || "";
      const presetId = e.inputPresetId?.value.trim() || "";
      const presetName = e.inputPresetName?.value.trim() || "";
      const innerM = Number(e.inputInnerRadius?.value) || 0;
      const outerM = Number(e.inputOuterRadius?.value) || 0;

      if (!modelKey) {
        this.showToast("请填写飞机代号（如 f_16c）", true);
        return;
      }
      if (innerM < 100 || outerM < 100) {
        this.showToast("导弹射程半径至少为 100 米", true);
        return;
      }

      try {
        const resp = await fetch("/api/air/loadouts/save", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            model_key: modelKey,
            display_name: displayName,
            preset_id: presetId,
            preset_name: presetName || "自定义挂载",
            inner_radius_m: Math.round(innerM),
            outer_radius_m: Math.round(Math.max(innerM, outerM)),
          }),
        });
        const data = await resp.json().catch(() => ({}));
        if (!resp.ok || !data.ok) {
          this.showToast(data.error || "保存挂载配置失败", true);
          return;
        }
        this.userLibrary = Array.isArray(data.user_library) ? data.user_library : [];
        if (e.inputPresetId) e.inputPresetId.value = "";
        this.renderUserLibrary();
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
      if (e.inputPresetId) e.inputPresetId.value = entry.source === "user" ? preset.id || "" : "";
      if (e.inputPresetName) e.inputPresetName.value = preset.name || "";
      if (e.inputInnerRadius) e.inputInnerRadius.value = String(preset.inner_radius_m || 3500);
      if (e.inputOuterRadius) e.inputOuterRadius.value = String(preset.outer_radius_m || 22000);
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
          info.textContent = `${entry.display_name || entry.model_key} [${pr.name}] · 内 ${fmtRadiusKm(pr.inner_radius_m)} / 外 ${fmtRadiusKm(pr.outer_radius_m)}`;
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

    renderBuiltinLibrary() {
      const list = this.els.builtinList;
      if (!list) return;
      const q = (this.els.builtinSearch?.value || "").trim().toLowerCase();
      list.innerHTML = "";
      const filtered = (this.builtinLibrary || []).filter((e) => {
        if (!q) return true;
        const hay = `${e.model_key} ${e.display_name} ${e.nation || ""} ${(e.aliases || []).join(" ")}`.toLowerCase();
        return hay.includes(q);
      });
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
