/* Phase 4: Desktop-only Mod Vault & Offline .blk Data Refresh Center */
(function (global) {
  "use strict";

  function fmtBytes(n) {
    const val = Number(n || 0);
    if (val < 1024) return `${val} B`;
    if (val < 1024 * 1024) return `${(val / 1024).toFixed(1)} KB`;
    if (val < 1024 * 1024 * 1024) return `${(val / (1024 * 1024)).toFixed(1)} MB`;
    return `${(val / (1024 * 1024 * 1024)).toFixed(2)} GB`;
  }

  function escHtml(s) {
    return String(s || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  class WTModCenterModal {
    constructor(opts) {
      this.showToast = typeof opts?.showToast === "function" ? opts.showToast : () => {};
      this.onOfflineReloaded = typeof opts?.onOfflineReloaded === "function" ? opts.onOfflineReloaded : () => {};
      this.activeTab = "skins";
      this.gameRunning = false;
      this.statusDto = null;
      this.skins = [];
      this.sightGroups = [];
      this.soundsOverview = null;
      this.offlineOverview = null;
      this._pollTimer = null;
      this._wasRefreshRunning = false;
      this._statusPollTimer = null;
      this._statusInFlight = false;
      this._boundOnFocusOrVis = () => this._onFocusOrVisibility();
      this._cacheEls();
      this._bindEvents();
    }

    _cacheEls() {
      this.els = {
        modal: document.getElementById("modCenterModal"),
        btnOpenSidebar: document.getElementById("btnOpenModCenterSidebar"),
        sidebarDot: document.getElementById("modCenterStatusDot"),
        btnClose: document.getElementById("btnCloseModCenterModal"),
        btnCloseFooter: document.getElementById("btnCloseModCenterFooter"),
        lblDirBadge: document.getElementById("lblModGameDirBadge"),
        lblRunningBadge: document.getElementById("modGameRunningBadge"),
        runningBanner: document.getElementById("modGameRunningBanner"),
        inputGameDir: document.getElementById("inputModGameDir"),
        btnSaveGameDir: document.getElementById("btnModSaveGameDir"),
        btnAutoDetectDir: document.getElementById("btnModAutoDetectDir"),
        btnOpenGameDir: document.getElementById("btnModOpenGameDir"),
        btnRefreshStatus: document.getElementById("btnModRefreshStatus"),
        tabsWrap: document.getElementById("modCenterTabs"),

        paneSkins: document.getElementById("modTabSkins"),
        inputSkinSearch: document.getElementById("inputModSkinSearch"),
        lblSkinsSummary: document.getElementById("lblModSkinsSummary"),
        btnImportSkin: document.getElementById("btnModImportSkin"),
        inputSkinFile: document.getElementById("inputModSkinFile"),
        btnOpenSkinsDir: document.getElementById("btnModOpenSkinsDir"),
        skinsList: document.getElementById("modSkinsList"),

        paneSights: document.getElementById("modTabSights"),
        inputSightSearch: document.getElementById("inputModSightSearch"),
        inputSightVehicle: document.getElementById("inputModSightVehicle"),
        btnImportSight: document.getElementById("btnModImportSight"),
        inputSightFile: document.getElementById("inputModSightFile"),
        btnOpenSightsDir: document.getElementById("btnModOpenSightsDir"),
        sightsList: document.getElementById("modSightsList"),

        paneSounds: document.getElementById("modTabSounds"),
        lblSoundCfgStatus: document.getElementById("lblModSoundCfgStatus"),
        btnSoundCfgEnable: document.getElementById("btnModSoundCfgEnable"),
        btnSoundCfgDisable: document.getElementById("btnModSoundCfgDisable"),
        soundUnmanagedBar: document.getElementById("modSoundUnmanagedBar"),
        inputSoundArchiveName: document.getElementById("inputModSoundArchiveName"),
        btnSoundArchive: document.getElementById("btnModSoundArchive"),
        inputSoundPackName: document.getElementById("inputModSoundPackName"),
        btnImportSound: document.getElementById("btnModImportSound"),
        inputSoundFile: document.getElementById("inputModSoundFile"),
        btnDeactivateSound: document.getElementById("btnModDeactivateSound"),
        btnOpenSoundsDir: document.getElementById("btnModOpenSoundsDir"),
        soundsList: document.getElementById("modSoundsList"),

        paneOffline: document.getElementById("modTabOffline"),
        lblOfflineDataVer: document.getElementById("lblModOfflineDataVer"),
        lblOfflineClientVer: document.getElementById("lblModOfflineClientVer"),
        lblOfflineMismatch: document.getElementById("lblModOfflineMismatch"),
        lblOfflinePython: document.getElementById("lblModOfflinePython"),
        btnStartOfflineRefresh: document.getElementById("btnModStartOfflineRefresh"),
        btnOpenDataDir: document.getElementById("btnModOpenDataDir"),
        offlineAssetsGrid: document.getElementById("modOfflineAssetsGrid"),
        lblRefreshStage: document.getElementById("lblModRefreshStage"),
        lblRefreshPct: document.getElementById("lblModRefreshPct"),
        refreshProgressBar: document.getElementById("modRefreshProgressBar"),
        lblRefreshMessage: document.getElementById("lblModRefreshMessage"),
        refreshLogBox: document.getElementById("modRefreshLogBox"),
      };
    }

    _isDesktopAllowed() {
      const root = document.documentElement;
      if (root?.classList?.contains("mode-overlay")) return false;
      if (root?.classList?.contains("is-mobile") || document.body?.classList?.contains("is-mobile")) return false;
      return true;
    }

    _bindEvents() {
      const e = this.els;
      e.btnOpenSidebar?.addEventListener("click", () => this.open());
      e.btnClose?.addEventListener("click", () => this.close());
      e.btnCloseFooter?.addEventListener("click", () => this.close());
      e.modal?.addEventListener("click", (ev) => {
        if (ev.target === e.modal) this.close();
      });

      e.tabsWrap?.addEventListener("click", (ev) => {
        const btn = ev.target?.closest?.(".mod-tab-btn");
        if (!btn) return;
        const tab = btn.getAttribute("data-tab");
        if (tab) this.switchTab(tab);
      });

      e.btnSaveGameDir?.addEventListener("click", () => this.saveGameDir(false));
      e.btnAutoDetectDir?.addEventListener("click", () => this.saveGameDir(true));
      e.btnOpenGameDir?.addEventListener("click", () => this.openFolder("game_root"));
      e.btnRefreshStatus?.addEventListener("click", () => this.refreshAll());

      // Skins
      e.inputSkinSearch?.addEventListener("input", () => this.renderSkins());
      e.btnImportSkin?.addEventListener("click", () => e.inputSkinFile?.click());
      e.inputSkinFile?.addEventListener("change", () => this.uploadSkinZip());
      e.btnOpenSkinsDir?.addEventListener("click", () => this.openFolder("skins"));
      e.skinsList?.addEventListener("click", (ev) => this._handleSkinsClick(ev));

      // Sights
      e.inputSightSearch?.addEventListener("input", () => this.renderSights());
      e.btnImportSight?.addEventListener("click", () => e.inputSightFile?.click());
      e.inputSightFile?.addEventListener("change", () => this.uploadSight());
      e.btnOpenSightsDir?.addEventListener("click", () => this.openFolder("sights"));
      e.sightsList?.addEventListener("click", (ev) => this._handleSightsClick(ev));

      // Sounds
      e.btnSoundCfgEnable?.addEventListener("click", () => this.toggleSoundConfig(true));
      e.btnSoundCfgDisable?.addEventListener("click", () => this.toggleSoundConfig(false));
      e.btnSoundArchive?.addEventListener("click", () => this.archiveUnmanagedSound());
      e.btnImportSound?.addEventListener("click", () => e.inputSoundFile?.click());
      e.inputSoundFile?.addEventListener("change", () => this.uploadSoundZip());
      e.btnDeactivateSound?.addEventListener("click", () => this.deactivateSound());
      e.btnOpenSoundsDir?.addEventListener("click", () => this.openFolder("sounds"));
      e.soundsList?.addEventListener("click", (ev) => this._handleSoundsClick(ev));

      // Offline refresh
      e.btnStartOfflineRefresh?.addEventListener("click", () => this.startOfflineRefresh());
      e.btnOpenDataDir?.addEventListener("click", () => this.openFolder("data"));

      if (typeof global.addEventListener === "function") {
        global.addEventListener("focus", this._boundOnFocusOrVis);
      }
      if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
        document.addEventListener("visibilitychange", this._boundOnFocusOrVis);
      }
    }

    _onFocusOrVisibility() {
      if (!this.isOpen()) return;
      if (typeof document !== "undefined" && document.hidden) return;
      this.loadStatus({ silent: true });
    }

    _startStatusPoll() {
      if (this._statusPollTimer) return;
      this._statusPollTimer = setInterval(() => {
        if (!this.isOpen()) {
          this._stopStatusPoll();
          return;
        }
        if (typeof document !== "undefined" && document.hidden) return;
        this.loadStatus({ silent: true });
      }, 2000);
    }

    _stopStatusPoll() {
      if (this._statusPollTimer) {
        clearInterval(this._statusPollTimer);
        this._statusPollTimer = null;
      }
    }

    isOpen() {
      return Boolean(this.els.modal && !this.els.modal.classList.contains("hidden"));
    }

    open(tab) {
      if (!this._isDesktopAllowed() || !this.els.modal) return;
      this.els.modal.classList.remove("hidden");
      if (tab) this.switchTab(tab);
      this.refreshAll();
      this._startStatusPoll();
    }

    close() {
      this._stopPoll();
      this._stopStatusPoll();
      this.els.modal?.classList.add("hidden");
    }

    switchTab(tab) {
      this.activeTab = tab;
      const panes = {
        skins: this.els.paneSkins,
        sights: this.els.paneSights,
        sounds: this.els.paneSounds,
        offline: this.els.paneOffline,
      };
      for (const [k, el] of Object.entries(panes)) {
        if (el) el.classList.toggle("hidden", k !== tab);
      }
      if (this.els.tabsWrap && typeof this.els.tabsWrap.querySelectorAll === "function") {
        for (const btn of this.els.tabsWrap.querySelectorAll(".mod-tab-btn")) {
          btn.classList.toggle("active", btn.getAttribute("data-tab") === tab);
        }
      }
      if (tab === "offline") {
        this.loadOfflineOverview();
      } else {
        this._stopPoll();
        if (tab === "skins") this.loadSkins();
        if (tab === "sights") this.loadSights();
        if (tab === "sounds") this.loadSounds();
      }
    }

    async refreshAll() {
      await this.loadStatus();
      if (this.activeTab === "skins") await this.loadSkins();
      else if (this.activeTab === "sights") await this.loadSights();
      else if (this.activeTab === "sounds") await this.loadSounds();
      else if (this.activeTab === "offline") await this.loadOfflineOverview();
    }

    _syncWriteLockUI() {
      const locked = Boolean(this.gameRunning);
      this.els.runningBanner?.classList.toggle("hidden", !locked);
      if (this.els.lblRunningBadge) {
        this.els.lblRunningBadge.textContent = locked ? "游戏运行中 (只读锁定)" : "游戏未运行 (可写)";
        this.els.lblRunningBadge.className = `badge ${locked ? "badge-warn" : "badge-cyan"}`;
      }
      if (this.els.modal) {
        for (const btn of this.els.modal.querySelectorAll(".mod-write-btn")) {
          btn.disabled = locked;
        }
      }
    }

    async _apiJson(url, opts) {
      const res = await fetch(url, opts);
      let data = {};
      try {
        data = await res.json();
      } catch (_) {}
      if (!res.ok || data.ok === false) {
        if (res.status === 423 || data.error_code === "game_running") {
          this.gameRunning = true;
          this._syncWriteLockUI();
        }
        throw new Error(data.error || `请求失败 (HTTP ${res.status})`);
      }
      return data;
    }

    async loadStatus(opts) {
      const silent = Boolean(opts && opts.silent);
      if (this._statusInFlight) return;
      this._statusInFlight = true;
      try {
        const prevRunning = this.gameRunning;
        const hasPrev = this.statusDto !== null;
        const res = await fetch("/api/mods/status", { cache: "no-store" });
        const st = await res.json();
        this.statusDto = st;
        this.gameRunning = Boolean(st.game_running);
        const editingGameDir =
          typeof document !== "undefined" &&
          this.els.inputGameDir &&
          document.activeElement === this.els.inputGameDir;
        if (this.els.inputGameDir && st.path && !(silent && editingGameDir)) {
          this.els.inputGameDir.value = st.path;
        }
        if (this.els.lblDirBadge) {
          this.els.lblDirBadge.textContent = st.valid
            ? `目录有效${st.client_version ? " · " + st.client_version : ""}`
            : "目录无效";
          this.els.lblDirBadge.className = `badge ${st.valid ? "badge-cyan" : "badge-warn"}`;
        }
        if (this.els.sidebarDot) {
          this.els.sidebarDot.className = `ai-hub-dot ${st.valid ? "on" : "off"}`;
        }
        this._syncWriteLockUI();
        if (silent && hasPrev && prevRunning !== this.gameRunning) {
          this.showToast(
            this.gameRunning
              ? "检测到《战争雷霆》已启动，Mod 写操作已锁定"
              : "检测到《战争雷霆》已关闭，Mod 写操作已解锁"
          );
        }
      } catch (err) {
        if (!silent) {
          this.showToast(`读取 Mod 管理状态失败: ${err.message}`, true);
        }
      } finally {
        this._statusInFlight = false;
      }
    }

    async saveGameDir(autoDetect) {
      try {
        const body = autoDetect
          ? { auto_detect: true }
          : { wt_game_dir: this.els.inputGameDir?.value || "" };
        await this._apiJson("/api/mods/config", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(body),
        });
        this.showToast(autoDetect ? "已自动探测并保存战雷安装目录" : "战雷安装目录已保存");
        await this.refreshAll();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    async openFolder(kind, sub) {
      try {
        await this._apiJson("/api/mods/open-folder", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ kind, sub: sub || "" }),
        });
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    // ---- Skins ----
    async loadSkins() {
      try {
        const data = await this._apiJson("/api/mods/skins", { cache: "no-store" });
        this.gameRunning = Boolean(data.game_running);
        this.skins = Array.isArray(data.skins) ? data.skins : [];
        this.renderSkins();
        this._syncWriteLockUI();
      } catch (err) {
        if (this.els.skinsList) {
          this.els.skinsList.innerHTML = `<div class="mod-empty">${escHtml(err.message)}</div>`;
        }
      }
    }

    renderSkins() {
      const box = this.els.skinsList;
      if (!box) return;
      const q = (this.els.inputSkinSearch?.value || "").trim().toLowerCase();
      const filtered = this.skins.filter((s) => !q || String(s.name || "").toLowerCase().includes(q));
      const enabledCnt = this.skins.filter((s) => s.enabled).length;
      if (this.els.lblSkinsSummary) {
        this.els.lblSkinsSummary.textContent = `已启用 ${enabledCnt} · 仓库停用 ${this.skins.length - enabledCnt}`;
      }
      if (filtered.length === 0) {
        box.innerHTML = `<div class="mod-empty">暂无匹配的涂装目录</div>`;
        return;
      }
      box.innerHTML = filtered
        .map((s) => {
          const stClass = s.enabled ? "badge-cyan" : "badge-muted";
          const stText = s.enabled ? "已启用" : "已停用";
          const thumb = s.has_preview && s.preview_url
            ? `<img class="mod-skin-thumb" src="${escHtml(s.preview_url)}" alt="${escHtml(s.name)}" loading="lazy">`
            : `<div class="mod-skin-thumb mod-skin-nothumb">无预览图</div>`;
          const stateStr = s.enabled ? "enabled" : "disabled";
          return `
            <div class="mod-skin-card" data-name="${escHtml(s.name)}" data-state="${stateStr}">
              ${thumb}
              <div class="mod-skin-info">
                <div class="mod-skin-head">
                  <span class="mod-skin-name" title="${escHtml(s.name)}">${escHtml(s.name)}</span>
                  <span class="badge ${stClass}">${stText}</span>
                </div>
                <div class="meta-line">${s.file_count} 文件 · ${fmtBytes(s.size_bytes)}</div>
                <div class="mod-card-actions">
                  <button type="button" class="btn btn-xs ${s.enabled ? "btn-secondary" : "btn-primary"} mod-write-btn" data-action="toggle" data-enable="${s.enabled ? "0" : "1"}">${s.enabled ? "停用" : "启用"}</button>
                  ${s.enabled ? `<button type="button" class="btn btn-xs btn-secondary" data-action="open">打开</button>` : ""}
                  <button type="button" class="btn btn-xs btn-danger mod-write-btn" data-action="delete">彻底删除</button>
                </div>
              </div>
            </div>`;
        })
        .join("");
      this._syncWriteLockUI();
    }

    async _handleSkinsClick(ev) {
      const btn = ev.target?.closest?.("button[data-action]");
      if (!btn) return;
      const card = btn.closest(".mod-skin-card");
      if (!card) return;
      const name = card.getAttribute("data-name") || "";
      const state = card.getAttribute("data-state") || "enabled";
      const action = btn.getAttribute("data-action");
      try {
        if (action === "open") {
          await this.openFolder("skins", name);
        } else if (action === "toggle") {
          const enable = btn.getAttribute("data-enable") === "1";
          await this._apiJson("/api/mods/skins/toggle", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name, enable }),
          });
          this.showToast(enable ? `已启用涂装 ${name}` : `已无损停用涂装 ${name}`);
          await this.loadSkins();
        } else if (action === "delete") {
          if (!global.confirm(`确定要彻底物理删除涂装「${name}」吗？此操作不可撤销。`)) return;
          await this._apiJson("/api/mods/skins/delete", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name, state, confirm: true }),
          });
          this.showToast(`已删除涂装 ${name}`);
          await this.loadSkins();
        }
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    async uploadSkinZip() {
      const input = this.els.inputSkinFile;
      const file = input?.files?.[0];
      if (!file) return;
      input.value = "";
      try {
        const fd = new FormData();
        fd.append("file", file);
        const data = await this._apiJson("/api/mods/skins/import", { method: "POST", body: fd });
        this.showToast(`成功导入涂装「${data.name}」（${data.files} 个文件）`);
        await this.loadSkins();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    // ---- Sights ----
    async loadSights() {
      try {
        const data = await this._apiJson("/api/mods/sights", { cache: "no-store" });
        this.gameRunning = Boolean(data.game_running);
        this.sightGroups = Array.isArray(data.groups) ? data.groups : [];
        this.renderSights();
        this._syncWriteLockUI();
      } catch (err) {
        if (this.els.sightsList) {
          this.els.sightsList.innerHTML = `<div class="mod-empty">${escHtml(err.message)}</div>`;
        }
      }
    }

    renderSights() {
      const box = this.els.sightsList;
      if (!box) return;
      const q = (this.els.inputSightSearch?.value || "").trim().toLowerCase();
      const blocks = [];
      for (const g of this.sightGroups) {
        const files = (g.files || []).filter((f) => {
          if (!q) return true;
          return g.vehicle.toLowerCase().includes(q) || f.file_name.toLowerCase().includes(q);
        });
        if (files.length === 0) continue;
        const rows = files
          .map((f) => {
            const stStr = f.enabled ? "enabled" : "disabled";
            return `
              <div class="mod-sight-row" data-vehicle="${escHtml(g.vehicle)}" data-file="${escHtml(f.file_name)}" data-state="${stStr}">
                <span class="mod-sight-fname">${escHtml(f.file_name)}</span>
                <span class="meta-line">${fmtBytes(f.size_bytes)}</span>
                <span class="badge ${f.enabled ? "badge-cyan" : "badge-muted"}">${f.enabled ? "已启用" : "已停用"}</span>
                <button type="button" class="btn btn-xs ${f.enabled ? "btn-secondary" : "btn-primary"} mod-write-btn" data-action="toggle" data-enable="${f.enabled ? "0" : "1"}">${f.enabled ? "停用" : "启用"}</button>
                <button type="button" class="btn btn-xs btn-danger mod-write-btn" data-action="delete">删除</button>
              </div>`;
          })
          .join("");
        blocks.push(`
          <div class="mod-sight-group">
            <div class="mod-sight-group-head">
              <b>${escHtml(g.vehicle)}</b>
              <span class="meta-line">启用 ${g.enabled_count} · 停用 ${g.disabled_count}</span>
            </div>
            <div class="mod-sight-rows">${rows}</div>
          </div>`);
      }
      box.innerHTML = blocks.length > 0 ? blocks.join("") : `<div class="mod-empty">暂无匹配的自定义瞄具 (.blk)</div>`;
      this._syncWriteLockUI();
    }

    async _handleSightsClick(ev) {
      const btn = ev.target?.closest?.("button[data-action]");
      if (!btn) return;
      const row = btn.closest(".mod-sight-row");
      if (!row) return;
      const vehicle = row.getAttribute("data-vehicle") || "";
      const fileName = row.getAttribute("data-file") || "";
      const state = row.getAttribute("data-state") || "enabled";
      const action = btn.getAttribute("data-action");
      try {
        if (action === "toggle") {
          const enable = btn.getAttribute("data-enable") === "1";
          await this._apiJson("/api/mods/sights/toggle", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ vehicle, file_name: fileName, enable }),
          });
          this.showToast(enable ? `已启用瞄具 ${fileName}` : `已停用瞄具 ${fileName}`);
          await this.loadSights();
        } else if (action === "delete") {
          if (!global.confirm(`确定要彻底删除瞄具「${vehicle}/${fileName}」吗？`)) return;
          await this._apiJson("/api/mods/sights/delete", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ vehicle, file_name: fileName, state, confirm: true }),
          });
          this.showToast(`已删除瞄具 ${fileName}`);
          await this.loadSights();
        }
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    async uploadSight() {
      const input = this.els.inputSightFile;
      const file = input?.files?.[0];
      if (!file) return;
      input.value = "";
      try {
        const fd = new FormData();
        fd.append("vehicle", (this.els.inputSightVehicle?.value || "").trim());
        fd.append("file", file);
        const data = await this._apiJson("/api/mods/sights/import", { method: "POST", body: fd });
        this.showToast(`已导入 ${data.imported || 1} 个瞄具文件`);
        await this.loadSights();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    // ---- Sounds ----
    async loadSounds() {
      try {
        const data = await this._apiJson("/api/mods/sounds", { cache: "no-store" });
        this.soundsOverview = data.overview;
        this.gameRunning = Boolean(data.game_running);
        this.renderSounds();
        this._syncWriteLockUI();
      } catch (err) {
        if (this.els.soundsList) {
          this.els.soundsList.innerHTML = `<div class="mod-empty">${escHtml(err.message)}</div>`;
        }
      }
    }

    renderSounds() {
      const ov = this.soundsOverview;
      if (!ov) return;
      const cfg = ov.sound_config || {};
      if (this.els.lblSoundCfgStatus) {
        if (!cfg.exists) {
          this.els.lblSoundCfgStatus.textContent = cfg.error || "未找到 config.blk";
        } else {
          const valStr = cfg.enable_mod ? "已开启 (yes)" : "未开启 (no)";
          const bakStr = cfg.has_backup ? " · 已保留原始备份 .bak" : " · 首次修改将自动生成 .bak";
          this.els.lblSoundCfgStatus.textContent = `当前状态：${valStr}${bakStr}`;
        }
      }
      this.els.soundUnmanagedBar?.classList.toggle("hidden", !ov.unmanaged_active);

      const box = this.els.soundsList;
      if (!box) return;
      const packs = Array.isArray(ov.packs) ? ov.packs : [];
      if (packs.length === 0) {
        box.innerHTML = `<div class="mod-empty">mod_vault/sounds 暂无音效包，可点击上方「+ 导入音效包 (.zip)」</div>`;
        return;
      }
      box.innerHTML = packs
        .map((p) => {
          return `
            <div class="mod-sound-card" data-name="${escHtml(p.name)}">
              <div class="mod-sound-info">
                <div class="mod-sound-title">
                  <b>${escHtml(p.name)}</b>
                  <span class="badge ${p.active ? "badge-cyan" : "badge-muted"}">${p.active ? "当前激活" : "仓库待命"}</span>
                </div>
                <div class="meta-line">${p.bank_count} 个 .bank · 共 ${p.file_count} 文件 · ${fmtBytes(p.size_bytes)}</div>
              </div>
              <div class="mod-card-actions">
                ${p.active
                  ? `<button type="button" class="btn btn-xs btn-secondary mod-write-btn" data-action="deactivate">停用</button>`
                  : `<button type="button" class="btn btn-xs btn-primary mod-write-btn" data-action="activate">互斥激活</button>
                     <button type="button" class="btn btn-xs btn-danger mod-write-btn" data-action="delete">删除</button>`}
              </div>
            </div>`;
        })
        .join("");
      this._syncWriteLockUI();
    }

    async toggleSoundConfig(enable) {
      try {
        await this._apiJson("/api/mods/sounds/config-toggle", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ enable }),
        });
        this.showToast(enable ? "已开启 config.blk 音效 Mod (enable_mod:b=yes)" : "已关闭 config.blk 音效 Mod (enable_mod:b=no)");
        await this.loadSounds();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    async archiveUnmanagedSound() {
      const name = (this.els.inputSoundArchiveName?.value || "").trim() || "原有音效包";
      try {
        const data = await this._apiJson("/api/mods/sounds/archive", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ name }),
        });
        this.showToast(`已将现存音效包归档为「${data.name}」`);
        await this.loadSounds();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    async deactivateSound() {
      try {
        await this._apiJson("/api/mods/sounds/deactivate", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: "{}",
        });
        this.showToast("已无损停用全部音效包（sound/mod 已清空）");
        await this.loadSounds();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    async uploadSoundZip() {
      const input = this.els.inputSoundFile;
      const file = input?.files?.[0];
      if (!file) return;
      input.value = "";
      try {
        const fd = new FormData();
        fd.append("pack_name", (this.els.inputSoundPackName?.value || "").trim());
        fd.append("file", file);
        const data = await this._apiJson("/api/mods/sounds/import", { method: "POST", body: fd });
        this.showToast(`已导入音效包「${data.name}」（${data.bank_count} 个 .bank）`);
        if (this.els.inputSoundPackName) this.els.inputSoundPackName.value = "";
        await this.loadSounds();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    async _handleSoundsClick(ev) {
      const btn = ev.target?.closest?.("button[data-action]");
      if (!btn) return;
      const card = btn.closest(".mod-sound-card");
      if (!card) return;
      const name = card.getAttribute("data-name") || "";
      const action = btn.getAttribute("data-action");
      try {
        if (action === "activate") {
          await this._apiJson("/api/mods/sounds/activate", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name }),
          });
          this.showToast(`已切换激活音效包「${name}」`);
          await this.loadSounds();
        } else if (action === "deactivate") {
          await this.deactivateSound();
        } else if (action === "delete") {
          if (!global.confirm(`确定要彻底删除音效包「${name}」吗？`)) return;
          await this._apiJson("/api/mods/sounds/delete", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ name, confirm: true }),
          });
          this.showToast(`已删除音效包「${name}」`);
          await this.loadSounds();
        }
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    // ---- Offline Refresh ----
    async loadOfflineOverview() {
      try {
        const res = await fetch("/api/offline/overview", { cache: "no-store" });
        const ov = await res.json();
        this.offlineOverview = ov;
        this.renderOfflineOverview(ov);
        if (ov.refresh && ov.refresh.running) {
          this._startPoll();
        }
      } catch (err) {
        this.showToast(`读取离线资产概览失败: ${err.message}`, true);
      }
    }

    renderOfflineOverview(ov) {
      if (!ov) return;
      if (this.els.lblOfflineDataVer) this.els.lblOfflineDataVer.textContent = ov.data_wt_version || "未知";
      if (this.els.lblOfflineClientVer) this.els.lblOfflineClientVer.textContent = ov.client_version || "未探测";
      this.els.lblOfflineMismatch?.classList.toggle("hidden", !ov.version_mismatch);
      if (this.els.lblOfflinePython) {
        this.els.lblOfflinePython.textContent = ov.python_found ? `Python 就绪 (${ov.python_path})` : "未检测到 Python";
        this.els.lblOfflinePython.className = `badge ${ov.python_found ? "badge-cyan" : "badge-warn"}`;
      }
      if (this.els.offlineAssetsGrid) {
        this.els.offlineAssetsGrid.innerHTML = (ov.assets || [])
          .map(
            (a) => `
            <div class="mod-asset-card">
              <div class="mod-asset-head">
                <b>${escHtml(a.label)}</b>
                <span class="badge ${a.exists ? "badge-cyan" : "badge-warn"}">${a.exists ? `${a.count} 条` : "缺失"}</span>
              </div>
              <div class="meta-line"><code>${escHtml(a.file_name)}</code> · ${fmtBytes(a.size_bytes)}</div>
            </div>`
          )
          .join("");
      }
      if (ov.refresh) this.renderRefreshStatus(ov.refresh);
    }

    renderRefreshStatus(st) {
      if (!st) return;
      if (this.els.lblRefreshStage) this.els.lblRefreshStage.textContent = `阶段：${st.stage || "idle"}`;
      if (this.els.lblRefreshPct) this.els.lblRefreshPct.textContent = `${st.progress_pct || 0}%`;
      if (this.els.refreshProgressBar) this.els.refreshProgressBar.style.width = `${st.progress_pct || 0}%`;
      if (this.els.lblRefreshMessage) this.els.lblRefreshMessage.textContent = st.message || "";
      if (this.els.btnStartOfflineRefresh) this.els.btnStartOfflineRefresh.disabled = Boolean(st.running);
      if (this.els.refreshLogBox) {
        const lines = Array.isArray(st.logs) && st.logs.length > 0 ? st.logs.join("\n") : "等待任务输出…";
        this.els.refreshLogBox.textContent = lines;
        this.els.refreshLogBox.scrollTop = this.els.refreshLogBox.scrollHeight;
      }
    }

    async startOfflineRefresh() {
      const checked = document.querySelector('input[name="modOfflineScope"]:checked');
      const scope = checked ? checked.value : "fast";
      try {
        const data = await this._apiJson("/api/offline/refresh", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ scope }),
        });
        this._wasRefreshRunning = true;
        this.renderRefreshStatus(data.status);
        this._startPoll();
      } catch (err) {
        this.showToast(err.message, true);
      }
    }

    _startPoll() {
      if (this._pollTimer) return;
      this._pollTimer = setInterval(async () => {
        if (!this.isOpen() || this.activeTab !== "offline") {
          this._stopPoll();
          return;
        }
        try {
          const res = await fetch("/api/offline/refresh/status", { cache: "no-store" });
          const st = await res.json();
          this.renderRefreshStatus(st);
          if (!st.running) {
            this._stopPoll();
            if (this._wasRefreshRunning) {
              this._wasRefreshRunning = false;
              if (st.stage === "done") {
                this.showToast("离线数据刷新并热重载成功！");
                await this.loadOfflineOverview();
                this.onOfflineReloaded();
              } else if (st.stage === "failed") {
                this.showToast(st.error || "离线数据刷新失败", true);
              }
            }
          } else {
            this._wasRefreshRunning = true;
          }
        } catch (_) {}
      }, 800);
    }

    _stopPoll() {
      if (this._pollTimer) {
        clearInterval(this._pollTimer);
        this._pollTimer = null;
      }
    }
  }

  global.WTModCenterModal = WTModCenterModal;
})(window);
