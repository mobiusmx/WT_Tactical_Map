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
      this.getCurrentVehicle = typeof opts?.getCurrentVehicle === "function" ? opts.getCurrentVehicle : () => "";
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

      // Phase 4.2 Gallery & Global Drop state
      this._galleryCategory = "skin";
      this._galleryVehicleKey = "";
      this._galleryPage = 1;
      this._gallerySearchSeq = 0;
      this._galleryItems = [];
      this._galleryItemMap = new Map();
      this._gallerySourceState = {};
      this._gallerySourceFilter = "all";
      this._galleryVehiclesTimer = null;
      this._galleryJobTimers = new Map();
      this._installedGalleryMap = new Map();
      this._galleryActiveJobs = new Map();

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

        globalDropZone: document.getElementById("modGlobalDropZone"),
        btnAutoImportPick: document.getElementById("btnModAutoImportPick"),
        inputAutoImportFile: document.getElementById("inputModAutoImportFile"),
        lblAutoImportStatus: document.getElementById("lblModAutoImportStatus"),

        paneGallery: document.getElementById("modTabGallery"),
        btnGalleryUseCurrent: document.getElementById("btnModGalleryUseCurrent"),
        inputGalleryVehicle: document.getElementById("inputModGalleryVehicle"),
        galleryVehicleDropdown: document.getElementById("modGalleryVehicleDropdown"),
        inputGalleryQuery: document.getElementById("inputModGalleryQuery"),
        btnGallerySearch: document.getElementById("btnModGallerySearch"),
        galleryCategoryGroup: document.getElementById("modGalleryCategoryGroup"),
        chkGallerySrcWtlive: document.getElementById("chkModGallerySrcWtlive"),
        chkGallerySrcWtliker: document.getElementById("chkModGallerySrcWtliker"),
        chkGallerySrcNexus: document.getElementById("chkModGallerySrcNexus"),
        galleryExternalShortcuts: document.getElementById("modGalleryExternalShortcuts"),
        gallerySourceBadges: document.getElementById("modGallerySourceBadges"),
        galleryFeed: document.getElementById("modGalleryFeed"),
        btnGalleryLoadMore: document.getElementById("btnModGalleryLoadMore"),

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

      // Phase 4.2: Global Dropzone (.zip/.7z/.rar/.blk)
      e.btnAutoImportPick?.addEventListener("click", () => e.inputAutoImportFile?.click());
      e.inputAutoImportFile?.addEventListener("change", () => {
        const f = e.inputAutoImportFile?.files?.[0];
        if (e.inputAutoImportFile) e.inputAutoImportFile.value = "";
        if (f) this.uploadAutoArchive(f);
      });
      if (e.globalDropZone) {
        e.globalDropZone.addEventListener("dragenter", (ev) => {
          ev.preventDefault?.();
          e.globalDropZone.classList?.add("is-dragover");
        });
        e.globalDropZone.addEventListener("dragover", (ev) => {
          ev.preventDefault?.();
          e.globalDropZone.classList?.add("is-dragover");
        });
        e.globalDropZone.addEventListener("dragleave", () => {
          e.globalDropZone.classList?.remove("is-dragover");
        });
        e.globalDropZone.addEventListener("drop", (ev) => {
          ev.preventDefault?.();
          e.globalDropZone.classList?.remove("is-dragover");
          const files = ev.dataTransfer?.files;
          if (files && files.length > 0) {
            this.uploadAutoArchive(files[0]);
          }
        });
      }

      // Phase 4.2: Online Mod Gallery
      e.btnGalleryUseCurrent?.addEventListener("click", () => this.useCurrentTelemetryVehicle());
      e.inputGalleryVehicle?.addEventListener("input", () => this._scheduleVehicleSuggest());
      e.inputGalleryVehicle?.addEventListener("focus", () => this._scheduleVehicleSuggest());
      e.galleryVehicleDropdown?.addEventListener("click", (ev) => this._handleVehicleDropdownClick(ev));
      e.btnGallerySearch?.addEventListener("click", () => this.searchGallery({ reset: true }));
      e.inputGalleryQuery?.addEventListener("keydown", (ev) => {
        if (ev.key === "Enter") this.searchGallery({ reset: true });
      });
      e.galleryCategoryGroup?.addEventListener("click", (ev) => {
        const btn = ev.target?.closest?.(".mod-cat-btn");
        if (!btn) return;
        const cat = btn.getAttribute("data-cat");
        if (cat) this.setGalleryCategory(cat);
      });
      e.galleryExternalShortcuts?.addEventListener("click", (ev) => {
        const btn = ev.target?.closest?.(".mod-ext-btn");
        if (!btn) return;
        const site = btn.getAttribute("data-ext");
        if (site) this.openExternalSiteSearch(site);
      });
      e.gallerySourceBadges?.addEventListener("click", (ev) => this._handleSourceBadgeClick(ev));
      e.galleryFeed?.addEventListener("click", (ev) => this._handleGalleryFeedClick(ev));
      e.btnGalleryLoadMore?.addEventListener("click", () => this.searchGallery({ loadMore: true }));

      if (typeof global.addEventListener === "function") {
        global.addEventListener("focus", this._boundOnFocusOrVis);
      }
      if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
        document.addEventListener("visibilitychange", this._boundOnFocusOrVis);
      }
      this._syncExternalShortcutTitles();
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
      for (const t of this._galleryJobTimers.values()) {
        clearInterval(t);
      }
      this._galleryJobTimers.clear();
      this.els.modal?.classList.add("hidden");
    }

    switchTab(tab) {
      this.activeTab = tab;
      const panes = {
        skins: this.els.paneSkins,
        sights: this.els.paneSights,
        sounds: this.els.paneSounds,
        gallery: this.els.paneGallery,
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
        if (tab === "gallery") this._onGalleryTabShown();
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
        if (typeof this.els.galleryFeed?.querySelectorAll === "function") {
          for (const btn of this.els.galleryFeed.querySelectorAll(".mod-gallery-install-btn")) {
            if (!btn.dataset.installing && !btn.dataset.installedState) {
              btn.disabled = false;
              btn.textContent = locked ? "下载存入仓库" : "一键安装";
            }
          }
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
        const err = new Error(data.error || `请求失败 (HTTP ${res.status})`);
        err.status = res.status;
        err.errorCode = data.error_code || "";
        err.data = data;
        throw err;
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
          this.loadInstalledGalleryState();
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
          this.loadInstalledGalleryState();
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
          this.loadInstalledGalleryState();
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

    // ---- Phase 4.2: Global Drop Auto-Import ----
    async uploadAutoArchive(file) {
      if (!file) return;
      if (this.els.lblAutoImportStatus) {
        this.els.lblAutoImportStatus.textContent = `正在解析并导入 ${file.name}…`;
      }
      try {
        const fd = new FormData();
        fd.append("file", file);
        if (this._galleryVehicleKey) {
          fd.append("vehicle", this._galleryVehicleKey);
        }
        const data = await this._apiJson("/api/mods/import-auto", { method: "POST", body: fd });
        const res = data.result || {};
        const msg = res.message || `已导入 ${file.name}`;
        if (this.els.lblAutoImportStatus) {
          this.els.lblAutoImportStatus.textContent = msg;
        }
        this.showToast(msg);
        if (res.category === "skin" && this.activeTab === "skins") await this.loadSkins();
        if (res.category === "sight" && this.activeTab === "sights") await this.loadSights();
        if (res.category === "sound" && this.activeTab === "sounds") await this.loadSounds();
      } catch (err) {
        if (this.els.lblAutoImportStatus) {
          this.els.lblAutoImportStatus.textContent = `导入失败：${err.message}`;
        }
        this.showToast(err.message, true);
      }
    }

    // ---- Phase 4.2: Online Mod Gallery (Streamed First-Come-First-Render) ----
    _galleryItemKey(source, id) {
      const src = String(source || "").trim().toLowerCase();
      const itemId = String(id || "").trim();
      if (!src || !itemId) return "";
      return `${src}:${itemId}`;
    }

    _applyInstallBtnState(btn, instState) {
      if (!btn || btn.dataset.installing) return;
      if (instState === "installed" || instState === "stashed") {
        btn.dataset.installedState = instState;
        btn.disabled = true;
        btn.textContent = instState === "stashed" ? "已暂存 ✓" : "已安装 ✓";
        btn.classList?.toggle("is-installed", instState === "installed");
        btn.classList?.toggle("is-stashed", instState === "stashed");
      } else {
        delete btn.dataset.installedState;
        btn.disabled = false;
        btn.textContent = this.gameRunning ? "下载存入仓库" : "一键安装";
        btn.classList?.remove("is-installed", "is-stashed");
      }
    }

    _syncGalleryInstalledButtons() {
      const feed = this.els.galleryFeed;
      if (!feed) return;
      const cards =
        typeof feed.querySelectorAll === "function"
          ? Array.from(feed.querySelectorAll(".mod-gallery-card"))
          : Array.from(feed.children || []);
      for (const card of cards) {
        if (!card) continue;
        const id = card.getAttribute("data-id") || "";
        const src = card.getAttribute("data-source") || "";
        const key = this._galleryItemKey(src, id);
        const btn = card.querySelector ? card.querySelector(".mod-gallery-install-btn") : null;
        if (btn) {
          this._applyInstallBtnState(btn, this._installedGalleryMap.get(key) || "");
        }
      }
    }

    async loadInstalledGalleryState() {
      try {
        const data = await this._apiJson("/api/mods/gallery/installed", { cache: "no-store" });
        const recMap = data && data.installed && typeof data.installed === "object" ? data.installed : null;
        if (!recMap) return;
        this._installedGalleryMap.clear();
        for (const [k, rec] of Object.entries(recMap)) {
          if (rec && (rec.state === "installed" || rec.state === "stashed")) {
            this._installedGalleryMap.set(k, rec.state);
          }
        }
        this._syncGalleryInstalledButtons();
      } catch (_) {}
    }

    _onGalleryTabShown() {
      this.loadInstalledGalleryState();
      if (this._galleryItems.length === 0 && !this.els.inputGalleryQuery?.value?.trim()) {
        const cur = (this.getCurrentVehicle() || "").trim();
        if (cur) {
          this.useCurrentTelemetryVehicle({ autoSearch: true });
        }
      }
    }

    setGalleryCategory(cat) {
      this._galleryCategory = cat;
      if (typeof this.els.galleryCategoryGroup?.querySelectorAll === "function") {
        for (const btn of this.els.galleryCategoryGroup.querySelectorAll(".mod-cat-btn")) {
          btn.classList.toggle("active", btn.getAttribute("data-cat") === cat);
        }
      }
      this._syncExternalShortcutTitles();
      if (this.els.inputGalleryQuery?.value?.trim() || this._galleryVehicleKey) {
        this.searchGallery({ reset: true });
      }
    }

    async useCurrentTelemetryVehicle(opts) {
      const cur = (this.getCurrentVehicle() || "").trim();
      if (!cur) {
        this.showToast("当前未检测到有效遥测载具，请在右侧搜索框选择载具", true);
        return;
      }
      await this.selectGalleryVehicle(cur, opts);
    }

    async selectGalleryVehicle(vehicleKey, opts) {
      this._galleryVehicleKey = vehicleKey;
      try {
        const data = await this._apiJson(`/api/mods/gallery/keywords?vehicle=${encodeURIComponent(vehicleKey)}`, { cache: "no-store" });
        const kw = data.keywords || {};
        if (this.els.inputGalleryVehicle) {
          this.els.inputGalleryVehicle.value = kw.display_name || vehicleKey;
        }
        if (this.els.inputGalleryQuery) {
          this.els.inputGalleryQuery.value = kw.en_query || kw.zh_query || vehicleKey;
        }
      } catch (_) {
        if (this.els.inputGalleryVehicle) this.els.inputGalleryVehicle.value = vehicleKey;
        if (this.els.inputGalleryQuery) this.els.inputGalleryQuery.value = vehicleKey;
      }
      this.els.galleryVehicleDropdown?.classList.add("hidden");
      if (!opts || opts.autoSearch !== false) {
        this.searchGallery({ reset: true });
      }
    }

    _scheduleVehicleSuggest() {
      if (this._galleryVehiclesTimer) {
        clearTimeout(this._galleryVehiclesTimer);
      }
      this._galleryVehiclesTimer = setTimeout(() => this._loadVehicleSuggest(), 160);
    }

    async _loadVehicleSuggest() {
      const box = this.els.galleryVehicleDropdown;
      if (!box) return;
      const q = (this.els.inputGalleryVehicle?.value || "").trim();
      try {
        const data = await this._apiJson(`/api/mods/gallery/vehicles?q=${encodeURIComponent(q)}&limit=30`, { cache: "no-store" });
        const list = Array.isArray(data.vehicles) ? data.vehicles : [];
        if (list.length === 0) {
          box.innerHTML = `<div class="mod-gallery-veh-opt">未找到匹配载具</div>`;
        } else {
          box.innerHTML = list
            .map(
              (v) => `
              <div class="mod-gallery-veh-opt" data-key="${escHtml(v.key)}" data-en="${escHtml(v.en_query)}" data-disp="${escHtml(v.display_name)}">
                <span><b>${escHtml(v.display_name)}</b> <span class="meta-line">${escHtml(v.name_en)}</span></span>
                <span class="badge badge-muted">${escHtml(v.army === "ground" ? "陆战" : v.army === "heli" ? "直升机" : "空战")}</span>
              </div>`
            )
            .join("");
        }
        box.classList.remove("hidden");
      } catch (_) {
        box.classList.add("hidden");
      }
    }

    _handleVehicleDropdownClick(ev) {
      const opt = ev.target?.closest?.(".mod-gallery-veh-opt");
      if (!opt) return;
      const key = opt.getAttribute("data-key");
      const enQ = opt.getAttribute("data-en");
      const disp = opt.getAttribute("data-disp");
      if (!key) return;
      this._galleryVehicleKey = key;
      if (this.els.inputGalleryVehicle) this.els.inputGalleryVehicle.value = disp || key;
      if (this.els.inputGalleryQuery) this.els.inputGalleryQuery.value = enQ || disp || key;
      this.els.galleryVehicleDropdown?.classList.add("hidden");
      this.searchGallery({ reset: true });
    }

    _getEnabledGallerySources() {
      const sources = [];
      if (this.els.chkGallerySrcWtlive?.checked) sources.push("wtlive");
      if (this.els.chkGallerySrcWtliker?.checked) sources.push("wtliker");
      if (this.els.chkGallerySrcNexus?.checked) sources.push("nexus");
      return sources;
    }

    _sourceLabel(src) {
      if (src === "wtlive") return "WT Live";
      if (src === "wtliker") return "WTLiker";
      if (src === "nexus") return "Nexus";
      return src;
    }

    searchGallery(opts) {
      const reset = !opts || !opts.loadMore;
      const sources = this._getEnabledGallerySources();
      if (sources.length === 0) {
        this.showToast("请至少勾选一个模组数据源", true);
        return;
      }
      const query = (this.els.inputGalleryQuery?.value || this.els.inputGalleryVehicle?.value || "").trim();
      if (!query && !this._galleryVehicleKey) {
        this.showToast("请先选择载具或输入搜索关键词", true);
        return;
      }

      this.els.galleryVehicleDropdown?.classList.add("hidden");
      const seq = ++this._gallerySearchSeq;
      if (reset) {
        this._galleryPage = 1;
        this._galleryItems = [];
        this._galleryItemMap.clear();
        this._gallerySourceFilter = "all";
        this._gallerySourceState = {};
        if (this.els.galleryFeed) {
          this.els.galleryFeed.innerHTML = "";
        }
      } else {
        this._galleryPage += 1;
      }
      const page = this._galleryPage;

      for (const src of sources) {
        const prevCount = reset ? 0 : (this._gallerySourceState[src]?.count || 0);
        this._gallerySourceState[src] = {
          status: "loading",
          count: prevCount,
          error: "",
          errorCode: "",
          errorShort: "",
          fallbackUrl: "",
          hasMore: false,
        };
      }
      this._renderGalleryBadges();

      // Launch independent concurrent fetches: whichever source resolves first renders immediately at top;
      // slower sources append cleanly at the bottom without shifting user's current viewport.
      for (const src of sources) {
        this._fetchGallerySingleSource(seq, src, query, this._galleryVehicleKey, this._galleryCategory, page);
      }
    }

    async _fetchGallerySingleSource(seq, src, query, vehicleKey, category, page) {
      const url = `/api/mods/gallery/search?source=${encodeURIComponent(src)}&q=${encodeURIComponent(query)}&vehicle=${encodeURIComponent(vehicleKey)}&category=${encodeURIComponent(category)}&page=${page}`;
      try {
        const res = await fetch(url, { cache: "no-store" });
        const data = await res.json();
        if (seq !== this._gallerySearchSeq) return;

        const r = data.result || {};
        if (r.error) {
          this._gallerySourceState[src] = {
            status: "error",
            count: this._gallerySourceState[src]?.count || 0,
            error: r.error,
            errorCode: r.error_code || "",
            errorShort: r.error_short || "",
            fallbackUrl: r.fallback_url || "",
            hasMore: false,
          };
          this._renderGalleryBadges();
          return;
        }

        const items = Array.isArray(r.items) ? r.items : [];
        const prevCount = this._gallerySourceState[src]?.count || 0;
        this._gallerySourceState[src] = {
          status: "done",
          count: prevCount + items.length,
          error: "",
          errorCode: "",
          errorShort: "",
          fallbackUrl: r.fallback_url || "",
          hasMore: Boolean(r.has_more),
        };
        this._appendGalleryItems(items);
        this._renderGalleryBadges();
      } catch (err) {
        if (seq !== this._gallerySearchSeq) return;
        this._gallerySourceState[src] = {
          status: "error",
          count: this._gallerySourceState[src]?.count || 0,
          error: err.message || "网络超时",
          errorCode: "network_error",
          errorShort: "网络异常",
          fallbackUrl: "",
          hasMore: false,
        };
        this._renderGalleryBadges();
      }
    }

    _appendGalleryItems(items) {
      const feed = this.els.galleryFeed;
      if (!feed) return;
      for (const it of items) {
        if (!it || !it.id || this._galleryItemMap.has(it.id)) continue;
        this._galleryItemMap.set(it.id, it);
        this._galleryItems.push(it);
        const cardEl = this._buildGalleryCardEl(it);
        if (this._gallerySourceFilter !== "all" && it.source !== this._gallerySourceFilter) {
          cardEl.classList.add("hidden");
        }
        feed.appendChild(cardEl);
      }
      const anyMore = Object.values(this._gallerySourceState).some((st) => st && st.hasMore);
      this.els.btnGalleryLoadMore?.classList.toggle("hidden", !anyMore);
    }

    _buildGalleryCardEl(it) {
      const card = document.createElement("div");
      card.className = "mod-gallery-card";
      card.setAttribute("data-id", it.id);
      card.setAttribute("data-source", it.source || "");

      const thumbSrc = it.thumb_proxy_url || it.thumb_url || "";
      const thumbHtml = thumbSrc
        ? `<div class="mod-gallery-thumb-wrap">
             <img class="mod-gallery-thumb" src="${escHtml(thumbSrc)}" alt="${escHtml(it.title)}" loading="lazy" onload="this.parentElement.classList.add('is-loaded')" onerror="this.parentElement.classList.add('is-empty');this.style.display='none'">
             <span class="mod-gallery-source-pill">${escHtml(this._sourceLabel(it.source))}</span>
           </div>`
        : `<div class="mod-gallery-thumb-wrap is-empty">
             <span class="mod-gallery-source-pill">${escHtml(this._sourceLabel(it.source))}</span>
           </div>`;

      const key = this._galleryItemKey(it.source, it.id);
      const instState = it.installed_state || this._installedGalleryMap.get(key) || "";
      if (key && instState) {
        this._installedGalleryMap.set(key, instState);
      }
      const installLabel =
        instState === "stashed"
          ? "已暂存 ✓"
          : instState === "installed"
            ? "已安装 ✓"
            : this.gameRunning
              ? "下载存入仓库"
              : "一键安装";
      const instClass = instState === "stashed" ? " is-stashed" : instState === "installed" ? " is-installed" : "";
      const instAttr = instState ? ` disabled data-installed-state="${escHtml(instState)}"` : "";
      const primaryAction = it.can_direct_install
        ? `<button type="button" class="btn btn-xs btn-primary mod-gallery-install-btn${instClass}" data-action="install"${instAttr}>${installLabel}</button>`
        : `<button type="button" class="btn btn-xs btn-secondary" data-action="open-page">打开原页下载</button>`;

      const statsParts = [];
      if (it.author) statsParts.push(`by ${it.author}`);
      if (it.likes > 0) statsParts.push(`♥ ${it.likes}`);
      if (it.downloads > 0) statsParts.push(`↓ ${it.downloads}`);

      card.innerHTML = `
        ${thumbHtml}
        <div class="mod-gallery-body">
          <div class="mod-gallery-title" title="${escHtml(it.title)}">${escHtml(it.title)}</div>
          <div class="meta-line">${escHtml(statsParts.join(" · ") || "社区模组")}</div>
          <div class="mod-gallery-progress hidden"><div class="mod-gallery-progress-fill" style="width:0%"></div></div>
          <div class="mod-gallery-progress-text hidden"></div>
          <div class="mod-card-actions">
            ${primaryAction}
            ${it.can_direct_install && it.page_url ? `<button type="button" class="btn btn-xs btn-secondary" data-action="open-page">原页</button>` : ""}
          </div>
        </div>`;
      return card;
    }

    _renderGalleryBadges() {
      const box = this.els.gallerySourceBadges;
      if (!box) return;
      const entries = Object.entries(this._gallerySourceState);
      if (entries.length === 0) {
        box.innerHTML = "";
        return;
      }
      const totalCnt = this._galleryItems.length;
      const parts = [
        `<button type="button" class="mod-source-badge ${this._gallerySourceFilter === "all" ? "is-active" : ""}" data-filter="all">全部 ${totalCnt}</button>`,
      ];
      const diagLines = [];
      for (const [src, st] of entries) {
        const lbl = this._sourceLabel(src);
        const activeCls = this._gallerySourceFilter === src ? "is-active" : "";
        if (st.status === "loading") {
          parts.push(`<button type="button" class="mod-source-badge ${activeCls}" data-filter="${escHtml(src)}">${escHtml(lbl)} 加载中…</button>`);
        } else if (st.status === "error") {
          const shortTag = st.errorShort ? ` · ${st.errorShort}` : " 失败";
          parts.push(
            `<button type="button" class="mod-source-badge is-err ${activeCls}" data-retry="${escHtml(src)}" title="${escHtml(st.error)}">${escHtml(lbl)}${escHtml(shortTag)} [重试]</button>`
          );
          if (st.fallbackUrl) {
            parts.push(
              `<button type="button" class="mod-source-jump-btn" data-open-fallback="${escHtml(st.fallbackUrl)}" title="在浏览器打开 ${escHtml(lbl)}">直达 ↗</button>`
            );
          }
          if (st.error) {
            const jumpBtn = st.fallbackUrl
              ? ` <button type="button" class="mod-source-jump-btn" data-open-fallback="${escHtml(st.fallbackUrl)}">打开 ${escHtml(lbl)} ↗</button>`
              : "";
            diagLines.push(
              `<div class="mod-gallery-diag-item"><span class="mod-gallery-diag-text">${escHtml(lbl)}：${escHtml(st.error)}</span>${jumpBtn}</div>`
            );
          }
        } else {
          parts.push(
            `<button type="button" class="mod-source-badge is-ok ${activeCls}" data-filter="${escHtml(src)}">${escHtml(lbl)} ${st.count} ✓</button>`
          );
        }
      }
      const diagHtml = diagLines.length > 0 ? `<div class="mod-gallery-diag-list">${diagLines.join("")}</div>` : "";
      box.innerHTML = `${parts.join("")}${diagHtml}`;
    }

    _handleSourceBadgeClick(ev) {
      const jumpBtn = ev.target?.closest?.("button[data-open-fallback]");
      if (jumpBtn) {
        const fbUrl = jumpBtn.getAttribute("data-open-fallback");
        if (fbUrl) this.openExternalURL(fbUrl);
        return;
      }
      const btn = ev.target?.closest?.("button[data-filter], button[data-retry]");
      if (!btn) return;
      const retrySrc = btn.getAttribute("data-retry");
      if (retrySrc) {
        const query = (this.els.inputGalleryQuery?.value || this.els.inputGalleryVehicle?.value || "").trim();
        this._gallerySourceState[retrySrc] = {
          status: "loading",
          count: this._gallerySourceState[retrySrc]?.count || 0,
          error: "",
          errorCode: "",
          errorShort: "",
          fallbackUrl: "",
          hasMore: false,
        };
        this._renderGalleryBadges();
        this._fetchGallerySingleSource(this._gallerySearchSeq, retrySrc, query, this._galleryVehicleKey, this._galleryCategory, this._galleryPage);
        return;
      }
      const filter = btn.getAttribute("data-filter") || "all";
      this._gallerySourceFilter = filter;
      this._renderGalleryBadges();
      const cards = this.els.galleryFeed?.children || [];
      for (const card of cards) {
        if (!card || !card.classList) continue;
        const src = card.getAttribute("data-source");
        card.classList.toggle("hidden", filter !== "all" && src !== filter);
      }
    }

    async _handleGalleryFeedClick(ev) {
      const btn = ev.target?.closest?.("button[data-action]");
      if (!btn) return;
      const card = btn.closest(".mod-gallery-card");
      if (!card) return;
      const id = card.getAttribute("data-id") || "";
      const item = this._galleryItemMap.get(id);
      if (!item) return;

      const action = btn.getAttribute("data-action");
      if (action === "open-page") {
        await this.openExternalURL(item.page_url);
      } else if (action === "install") {
        await this._installGalleryItem(item, card, btn);
      }
    }

    _formatInstallProgressText(job) {
      if (!job) return "准备中…";
      if (job.stage === "resolving") return "解析直链中…";
      if (job.stage === "installing") return "解压安装中…";
      if (job.stage === "downloading") {
        const dl = Number(job.downloaded_bytes || 0);
        const tot = Number(job.total_bytes || 0);
        if (tot > 0) return `下载中 ${fmtBytes(dl)} / ${fmtBytes(tot)}`;
        if (dl > 0) return `下载中 ${fmtBytes(dl)}`;
        return "连接下载中…";
      }
      return job.message || "处理中…";
    }

    async _installGalleryItem(item, card, btn) {
      if (!item || !btn) return;
      if (btn.dataset.installing || btn.dataset.installedState) return;

      const key = this._galleryItemKey(item.source, item.id);
      btn.disabled = true;
      btn.dataset.installing = "1";
      btn.textContent = "准备下载…";
      const progWrap = card.querySelector ? card.querySelector(".mod-gallery-progress") : null;
      const progFill = card.querySelector ? card.querySelector(".mod-gallery-progress-fill") : null;
      const progText = card.querySelector ? card.querySelector(".mod-gallery-progress-text") : null;
      if (progWrap) progWrap.classList.remove("hidden");
      if (progFill) progFill.style.width = "5%";
      if (progText) {
        progText.classList.remove("hidden");
        progText.textContent = "正在连接服务器…";
      }

      const resetProgressUI = () => {
        if (progWrap) progWrap.classList.add("hidden");
        if (progFill) progFill.style.width = "0%";
        if (progText) {
          progText.classList.add("hidden");
          progText.textContent = "";
        }
      };

      try {
        const data = await this._apiJson("/api/mods/gallery/install", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            source: item.source,
            item_id: item.id || "",
            title: item.title,
            vehicle: this._galleryVehicleKey || item.vehicle || "",
            category: item.category || this._galleryCategory,
            page_url: item.page_url || "",
            download_url: item.download_url || "",
            thumb_url: item.thumb_url || "",
          }),
        });
        const jobId = data.job?.job_id;
        if (!jobId) throw new Error("未返回安装任务 ID");

        const startedAt = Date.now();
        let consecutiveErrors = 0;
        const timer = setInterval(async () => {
          try {
            if (Date.now() - startedAt > 5 * 60 * 1000) {
              clearInterval(timer);
              this._galleryJobTimers.delete(jobId);
              delete btn.dataset.installing;
              resetProgressUI();
              this._applyInstallBtnState(btn, "");
              this.showToast("下载或安装超时，请重试或打开原页下载", true);
              return;
            }
            const stResp = await this._apiJson(`/api/mods/gallery/install/status?job_id=${encodeURIComponent(jobId)}`, { cache: "no-store" });
            consecutiveErrors = 0;
            const job = stResp.job || {};
            const pct = Math.max(0, Math.min(100, Number(job.progress_pct || 0)));
            if (progFill) progFill.style.width = `${pct}%`;
            const stageText = this._formatInstallProgressText(job);
            if (!job.done) {
              btn.textContent = job.stage === "installing" ? "解压安装中…" : `下载中 ${pct}%`;
              if (progText) progText.textContent = stageText;
              return;
            }

            clearInterval(timer);
            this._galleryJobTimers.delete(jobId);
            delete btn.dataset.installing;
            resetProgressUI();

            if (job.stage === "done") {
              const stashed = Boolean(job.result?.stashed_only);
              const instState = stashed ? "stashed" : "installed";
              if (key) this._installedGalleryMap.set(key, instState);
              this._applyInstallBtnState(btn, instState);
              const fallbackMsg = stashed
                ? "已下载暂存至仓库，关闭游戏后可一键启用"
                : "安装完成";
              this.showToast(job.message || fallbackMsg);
              const doneCat = job.result?.category || item.category || this._galleryCategory;
              if (doneCat === "skin") this.loadSkins();
              else if (doneCat === "sight") this.loadSights();
              else if (doneCat === "sound") this.loadSounds();
            } else {
              this._applyInstallBtnState(btn, "");
              this.showToast(job.error || "安装失败", true);
            }
          } catch (pollErr) {
            consecutiveErrors += 1;
            if (consecutiveErrors >= 6 || pollErr?.status === 404) {
              clearInterval(timer);
              this._galleryJobTimers.delete(jobId);
              delete btn.dataset.installing;
              resetProgressUI();
              this._applyInstallBtnState(btn, "");
              this.showToast(pollErr?.message || "安装状态轮询失败，请重试", true);
            }
          }
        }, 350);
        this._galleryJobTimers.set(jobId, timer);
      } catch (err) {
        delete btn.dataset.installing;
        resetProgressUI();
        if (err && err.errorCode === "already_installed") {
          const instState = err.data?.installed_state === "stashed" ? "stashed" : "installed";
          if (key) this._installedGalleryMap.set(key, instState);
          this._applyInstallBtnState(btn, instState);
          this.showToast(err.message);
        } else {
          this._applyInstallBtnState(btn, "");
          this.showToast(err.message, true);
        }
      }
    }

    async openExternalURL(rawUrl) {
      if (!rawUrl) return;
      try {
        await this._apiJson("/api/mods/open-external", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ url: rawUrl }),
        });
      } catch (_) {
        if (typeof global.open === "function") {
          global.open(rawUrl, "_blank", "noopener");
        }
      }
    }

    static getExternalCategorySuffix(category) {
      switch (String(category || "").toLowerCase().trim()) {
        case "sight":
          return { suffix: "瞄具", aliases: ["瞄具"] };
        case "sound":
          return { suffix: "音效包", aliases: ["音效包", "音效"] };
        default:
          return { suffix: "涂装", aliases: ["涂装"] };
      }
    }

    static buildExternalSearchKeyword(rawQuery, category) {
      const q = String(rawQuery || "").trim();
      const { suffix, aliases } = WTModCenterModal.getExternalCategorySuffix(category);
      if (!q) return `战争雷霆 ${suffix}`;
      const hasPrefix = q.startsWith("战争雷霆");
      const hasSuffix = aliases.some((a) => q.endsWith(a));
      return `${hasPrefix ? q : `战争雷霆 ${q}`}${hasSuffix ? "" : ` ${suffix}`}`;
    }

    static buildExternalSearchURL(site, rawQuery, category) {
      const kw = encodeURIComponent(WTModCenterModal.buildExternalSearchKeyword(rawQuery, category));
      if (site === "bilibili") return `https://search.bilibili.com/all?keyword=${kw}`;
      if (site === "tieba") return `https://tieba.baidu.com/f/search/res?ie=utf-8&qw=${kw}`;
      if (site === "xiaoheihe") return `https://www.xiaoheihe.cn/app/bbs/search?q=${kw}`;
      return "";
    }

    _syncExternalShortcutTitles() {
      const wrap = this.els.galleryExternalShortcuts;
      if (!wrap || typeof wrap.querySelectorAll !== "function") return;
      const { suffix } = WTModCenterModal.getExternalCategorySuffix(this._galleryCategory);
      const labels = { bilibili: "B站", tieba: "贴吧", xiaoheihe: "小黑盒" };
      for (const btn of wrap.querySelectorAll(".mod-ext-btn")) {
        const site = btn.getAttribute("data-ext") || "";
        const siteName = labels[site] || site;
        btn.title = `在${siteName}搜索（自动附加「${suffix}」关键词）`;
      }
    }

    async openExternalSiteSearch(site) {
      const q = (this.els.inputGalleryQuery?.value || this.els.inputGalleryVehicle?.value || "").trim();
      const target = WTModCenterModal.buildExternalSearchURL(site, q, this._galleryCategory);
      if (target) await this.openExternalURL(target);
    }
  }

  global.WTModCenterModal = WTModCenterModal;
})(window);
