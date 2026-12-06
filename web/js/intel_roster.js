/* [SLICE-3E: INTEL TRACKER] Dynamic Enemy Roster Panel & Demo Controller */
(function (global) {
  "use strict";

  function escapeHtml(s) {
    return String(s || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function formatAgo(lastActionMs, nowMs) {
    if (!lastActionMs || lastActionMs <= 0) return "--";
    const sec = Math.max(0, Math.floor((nowMs - lastActionMs) / 1000));
    if (sec < 60) return `${sec}s前`;
    const min = Math.floor(sec / 60);
    return `${min}m前`;
  }

  function formatTimeHms(ms) {
    if (!ms || ms <= 0) return "--:--:--";
    const d = new Date(ms);
    const pad = (n) => String(n).padStart(2, "0");
    return `${pad(d.getHours())}:${pad(d.getMinutes())}:${pad(d.getSeconds())}`;
  }

  const FACTION_STATUS_LABEL = {
    enemy_kill_ally: { text: "敌方击杀", cls: "badge-bad" },
    enemy_damage_ally: { text: "敌方重创", cls: "badge-warn" },
    ally_kill_enemy: { text: "我方击杀", cls: "badge-ok" },
    ally_damage_enemy: { text: "我方重创", cls: "badge-ok" },
    enemy_crash: { text: "敌机坠毁", cls: "badge-ok" },
    ally_crash: { text: "友军损毁", cls: "badge-muted" },
    teamkill: { text: "友军误伤", cls: "badge-muted" },
    pending: { text: "待判阵营", cls: "badge-warn" },
    unparsed: { text: "未解析", cls: "badge-muted" },
  };

  const COORD_STATUS_LABEL = {
    anchored_high: { text: "精确标点", cls: "badge-cyan" },
    anchored_low: { text: "多点标点", cls: "badge-warn" },
    anchored_converged: { text: "收敛标点", cls: "badge-cyan" },
    waiting: { text: "等待蓝点消失", cls: "badge-muted" },
    missed: { text: "未命中坐标", cls: "badge-muted" },
    na: { text: "无需标点", cls: "badge-muted" },
  };

  class WTIntelRoster {
    constructor(opts) {
      this.listEl = opts?.listEl || null;
      this.countBadgeEl = opts?.countBadgeEl || null;
      this.airAlertBadgeEl = opts?.airAlertBadgeEl || null;
      this.mockBannerEl = opts?.mockBannerEl || null;
      this.mockBtnEl = opts?.mockBtnEl || null;
      this.mobileBtnEl = opts?.mobileBtnEl || null;
      this.logModalEl = opts?.logModalEl || null;
      this.logSummaryEl = opts?.logSummaryEl || null;
      this.logListEl = opts?.logListEl || null;
      this.logFiltersEl = opts?.logFiltersEl || null;
      this.logRefreshBtnEl = opts?.logRefreshBtnEl || null;
      this.logCloseBtnEl = opts?.logCloseBtnEl || null;
      this.logFooterCloseBtnEl = opts?.logFooterCloseBtnEl || null;
      this.onHighlightChange = typeof opts?.onHighlightChange === "function" ? opts.onHighlightChange : () => {};
      this.onMockAction = typeof opts?.onMockAction === "function" ? opts.onMockAction : () => {};

      this.enabled = true;
      this.latestState = null;
      this.pinnedId = "";
      this.hoveredId = "";
      this._lastSig = "";
      this.logFilter = "all";
      this._logDiagData = null;
      this._logPollTimer = null;

      if (this.listEl) {
        this._bindListEvents();
      }
      if (this.mockBtnEl) {
        this.mockBtnEl.addEventListener("click", () => this.toggleMockDemo());
      }
      this._bindLogModalEvents();
      setInterval(() => {
        if (this.latestState && Array.isArray(this.latestState.enemies) && this.latestState.enemies.length > 0) {
          this._renderList(true);
        }
      }, 1000);
    }

    _bindLogModalEvents() {
      if (this.countBadgeEl) {
        this.countBadgeEl.addEventListener("click", () => this.openLogModal());
        this.countBadgeEl.addEventListener("keydown", (ev) => {
          if (ev.key === "Enter" || ev.key === " ") {
            ev.preventDefault?.();
            this.openLogModal();
          }
        });
      }
      if (this.logRefreshBtnEl) {
        this.logRefreshBtnEl.addEventListener("click", () => this.refreshLogModal());
      }
      if (this.logCloseBtnEl) {
        this.logCloseBtnEl.addEventListener("click", () => this.closeLogModal());
      }
      if (this.logFooterCloseBtnEl) {
        this.logFooterCloseBtnEl.addEventListener("click", () => this.closeLogModal());
      }
      if (this.logModalEl) {
        this.logModalEl.addEventListener("click", (ev) => {
          if (ev.target === this.logModalEl) {
            this.closeLogModal();
          }
        });
      }
      if (this.logFiltersEl) {
        this.logFiltersEl.addEventListener("click", (ev) => {
          const btn = ev.target && ev.target.closest ? ev.target.closest("[data-filter]") : null;
          if (!btn) return;
          this.logFilter = btn.dataset?.filter || btn.getAttribute?.("data-filter") || "all";
          this.logFiltersEl.querySelectorAll?.("[data-filter]")?.forEach?.((b) => {
            const f = b.dataset?.filter || b.getAttribute?.("data-filter") || "";
            b.classList?.toggle?.("active", f === this.logFilter);
          });
          this._renderLogModal();
        });
      }
      if (typeof document !== "undefined" && typeof document.addEventListener === "function") {
        document.addEventListener("keydown", (ev) => {
          if (ev.key === "Escape" && this.isLogModalOpen()) {
            this.closeLogModal();
          }
        });
      }
    }

    isLogModalOpen() {
      return Boolean(this.logModalEl && !this.logModalEl.classList.contains("hidden"));
    }

    openLogModal() {
      if (!this.logModalEl) return;
      if (typeof document !== "undefined") {
        const rootCls = document.documentElement?.classList;
        const bodyCls = document.body?.classList;
        if (rootCls?.contains("mode-overlay") || rootCls?.contains("is-mobile") || bodyCls?.contains("is-mobile")) {
          return;
        }
      }
      this.logModalEl.classList.remove("hidden");
      this.refreshLogModal();
      if (!this._logPollTimer) {
        this._logPollTimer = setInterval(() => {
          if (this.isLogModalOpen()) {
            this.refreshLogModal();
          }
        }, 2000);
      }
    }

    closeLogModal() {
      if (this._logPollTimer) {
        clearInterval(this._logPollTimer);
        this._logPollTimer = null;
      }
      this.logModalEl?.classList?.add?.("hidden");
    }

    async refreshLogModal() {
      if (typeof fetch !== "function") return null;
      try {
        const res = await fetch("/api/debug/intel_diag", { cache: "no-store" });
        if (!res.ok) return null;
        const data = await res.json();
        this._logDiagData = data || null;
        this._renderLogModal();
        return data;
      } catch (_) {
        if (this.logSummaryEl && !this._logDiagData) {
          this.logSummaryEl.textContent = "读取战报诊断失败，请确认本地服务已运行。";
        }
        return null;
      }
    }

    _renderLogModal() {
      const diag = this._logDiagData;
      if (!diag) return;
      if (this.logSummaryEl) {
        const raw = Number(diag.rawDmgReceived || 0);
        const parsed = Number(diag.parsedEvents || 0);
        const anchored = Number(diag.anchoredKillsCount || 0);
        const pending = Number(diag.pendingEventsCount || 0);
        const enemies = Number(diag.knownEnemiesCount || 0);
        const allies = Number(diag.knownFriendliesCount || 0);
        const tracked = Number(diag.trackedAlliesCount || 0);
        const disappeared = Number(diag.disappearBufCount || 0);
        this.logSummaryEl.innerHTML = [
          `<span>已捕获: <b>${raw}</b> 条</span>`,
          `<span>已解析: <b>${parsed}</b> 条</span>`,
          `<span>已标点: <b>${anchored}</b> 次</span>`,
          `<span>待判阵营: <b>${pending}</b></span>`,
          `<span>阵营图: 敌 <b>${enemies}</b> / 友 <b>${allies}</b></span>`,
          `<span>蓝点跟踪: <b>${tracked}</b>（消失缓冲 <b>${disappeared}</b>）</span>`,
        ].join("");
      }
      if (!this.logListEl) return;

      const rawLogs = Array.isArray(diag.recentLogs) ? diag.recentLogs.slice().reverse() : [];
      if (rawLogs.length === 0) {
        const unparsed = Array.isArray(diag.unparsedSamples) ? diag.unparsedSamples : [];
        const unresolved = Array.isArray(diag.unresolvedFactionSamples) ? diag.unresolvedFactionSamples : [];
        if (unparsed.length === 0 && unresolved.length === 0) {
          this.logListEl.innerHTML = '<div class="intel-empty">暂无战报记录（进图捕获 /hudmsg 战报后将在此实时显示明细）。</div>';
          return;
        }
        const fallbackHtml = [
          ...unresolved.slice().reverse().map((m) => `<div class="intel-log-item"><div class="intel-log-raw">${escapeHtml(m)}</div><div class="intel-log-parsed"><span class="badge badge-warn">待判阵营</span></div></div>`),
          ...unparsed.slice().reverse().map((m) => `<div class="intel-log-item"><div class="intel-log-raw">${escapeHtml(m)}</div><div class="intel-log-parsed"><span class="badge badge-muted">未解析</span></div></div>`),
        ].join("");
        this.logListEl.innerHTML = fallbackHtml;
        return;
      }

      const filtered = rawLogs.filter((it) => {
        if (!it) return false;
        const fs = it.faction_status || "";
        const cs = it.coord_status || "";
        switch (this.logFilter) {
          case "parsed":
            return fs !== "unparsed";
          case "pending":
            return fs === "pending";
          case "unparsed":
            return fs === "unparsed";
          case "anchored":
            return cs === "anchored_high" || cs === "anchored_low" || cs === "anchored_converged";
          default:
            return true;
        }
      });

      if (filtered.length === 0) {
        this.logListEl.innerHTML = '<div class="intel-empty">当前筛选条件下暂无战报。</div>';
        return;
      }

      this.logListEl.innerHTML = filtered
        .map((it) => {
          const fMeta = FACTION_STATUS_LABEL[it.faction_status] || { text: it.faction_status || "未知", cls: "badge-muted" };
          const cMeta = COORD_STATUS_LABEL[it.coord_status] || { text: it.coord_status || "--", cls: "badge-muted" };
          const hasCoord = typeof it.coord_x === "number" && typeof it.coord_y === "number";
          const coordText = hasCoord ? `${cMeta.text} (${it.coord_x.toFixed(2)}, ${it.coord_y.toFixed(2)})` : cMeta.text;

          const killerStr = it.killer_name
            ? `${escapeHtml(it.killer_name)}${it.killer_vehicle ? ` (${escapeHtml(it.killer_vehicle)})` : ""}`
            : "";
          const victimStr = it.victim_name
            ? `${escapeHtml(it.victim_name)}${it.victim_vehicle ? ` (${escapeHtml(it.victim_vehicle)})` : ""}`
            : "";
          const weaponStr = it.weapon ? `<span class="intel-veh-tag">${escapeHtml(it.weapon)}</span>` : "";

          let parsedHtml = '<span class="meta-line">未能提取交战双方</span>';
          if (killerStr && victimStr) {
            parsedHtml = `<span>${killerStr}</span><span class="intel-veh-arrow">→</span>${weaponStr}${weaponStr ? '<span class="intel-veh-arrow">→</span>' : ""}<span>${victimStr}</span>`;
          } else if (victimStr) {
            parsedHtml = `<span>单方事件: ${victimStr}</span>`;
          }

          return `
            <div class="intel-log-item">
              <div class="intel-log-item-top">
                <span class="intel-log-meta">#${it.hud_id || 0} · ${formatTimeHms(it.time_ms)} · ${escapeHtml(it.action || "unknown")}</span>
                <div class="intel-log-badges">
                  <span class="badge ${fMeta.cls}">${escapeHtml(fMeta.text)}</span>
                  <span class="badge ${cMeta.cls}">${escapeHtml(coordText)}</span>
                </div>
              </div>
              <div class="intel-log-raw">${escapeHtml(it.raw_msg)}</div>
              <div class="intel-log-parsed">${parsedHtml}</div>
            </div>
          `;
        })
        .join("");
    }

    _bindListEvents() {
      this.listEl.addEventListener("mouseover", (e) => {
        const item = e.target.closest("[data-enemy-id]");
        if (!item) return;
        const id = item.dataset.enemyId || "";
        if (id !== this.hoveredId) {
          this.hoveredId = id;
          this._emitHighlight();
        }
      });
      this.listEl.addEventListener("mouseleave", () => {
        if (this.hoveredId) {
          this.hoveredId = "";
          this._emitHighlight();
        }
      });
      this.listEl.addEventListener("click", (e) => {
        const item = e.target.closest("[data-enemy-id]");
        if (!item) return;
        const id = item.dataset.enemyId || "";
        this.pinnedId = this.pinnedId === id ? "" : id;
        this._emitHighlight();
        this._renderList(true);
      });
    }

    _emitHighlight() {
      this.onHighlightChange(this.hoveredId || this.pinnedId || "");
    }

    setEnabled(enabled) {
      this.enabled = Boolean(enabled);
      this._renderList(true);
    }

    update(intelState) {
      this.latestState = intelState || null;
      const enemies = Array.isArray(intelState?.enemies) ? intelState.enemies : [];
      if (this.pinnedId && !enemies.some((e) => e.id === this.pinnedId)) {
        this.pinnedId = "";
        this._emitHighlight();
      }
      this._syncBadges();
      this._renderList(false);
    }

    _syncBadges() {
      const st = this.latestState;
      const enemies = Array.isArray(st?.enemies) ? st.enemies : [];
      const airCount = Number(st?.active_air_count || 0);
      const aliveCount = Number(st?.active_alive_count || 0);
      const mockActive = Boolean(st?.mock_active);

      if (this.countBadgeEl) {
        const inMatch = Boolean(st?.in_match);
        const rawDmg = Number(st?.raw_dmg_received || 0);
        if (!this.enabled) {
          this.countBadgeEl.textContent = "已关闭";
          this.countBadgeEl.className = "badge badge-muted intel-count-trigger";
          this.countBadgeEl.title = "战报追踪已关闭 · 点击仍可查看历史诊断明细";
        } else if (enemies.length > 0) {
          this.countBadgeEl.textContent = `存活 ${aliveCount}/${enemies.length}`;
          this.countBadgeEl.className = (aliveCount > 0 ? "badge badge-cyan" : "badge badge-muted") + " intel-count-trigger";
          this.countBadgeEl.title = `已捕获 ${rawDmg} 条战报 · 点击查看战报明细`;
        } else if (inMatch && rawDmg > 0) {
          this.countBadgeEl.textContent = `监控中 · ${rawDmg}条战报`;
          this.countBadgeEl.className = "badge badge-cyan intel-count-trigger";
          this.countBadgeEl.title = `已捕获 ${rawDmg} 条战报 · 点击查看解析与标点明细`;
        } else if (inMatch) {
          this.countBadgeEl.textContent = "对局监控中";
          this.countBadgeEl.className = "badge badge-cyan intel-count-trigger";
          this.countBadgeEl.title = "正在监控 /hudmsg · 点击查看战报明细";
        } else {
          this.countBadgeEl.textContent = "待命中";
          this.countBadgeEl.className = "badge badge-muted intel-count-trigger";
          this.countBadgeEl.title = "点击查看战报捕获与解析明细";
        }
      }

      if (this.airAlertBadgeEl) {
        this.airAlertBadgeEl.classList.toggle("hidden", !this.enabled || airCount <= 0);
        if (airCount > 0) {
          this.airAlertBadgeEl.textContent = `✈ 空情活跃 ×${airCount}`;
        }
      }

      if (this.mockBannerEl) {
        this.mockBannerEl.classList.toggle("hidden", !mockActive);
        if (mockActive) {
          this.mockBannerEl.textContent = st.mock_stage || "正在运行战报追踪离线演示…";
        }
      }

      if (this.mockBtnEl) {
        this.mockBtnEl.textContent = mockActive ? "停止演练" : "运行战报追踪演示";
        this.mockBtnEl.classList.toggle("btn-danger-soft", mockActive);
      }

      if (this.mobileBtnEl) {
        if (!this.enabled) {
          this.mobileBtnEl.textContent = "态势:关";
          this.mobileBtnEl.classList.remove("has-air-alert");
        } else if (airCount > 0) {
          this.mobileBtnEl.textContent = `✈ 空情(${airCount})`;
          this.mobileBtnEl.classList.add("has-air-alert");
        } else if (aliveCount > 0) {
          this.mobileBtnEl.textContent = `态势(${aliveCount})`;
          this.mobileBtnEl.classList.remove("has-air-alert");
        } else {
          this.mobileBtnEl.textContent = "态势";
          this.mobileBtnEl.classList.remove("has-air-alert");
        }
      }
    }

    _renderList(force) {
      if (!this.listEl) return;
      if (!this.enabled) {
        const sig = "disabled";
        if (force || sig !== this._lastSig) {
          this._lastSig = sig;
          this.listEl.innerHTML = '<div class="intel-empty">战报态势追踪已关闭，开启总开关后自动记录敌方动态。</div>';
        }
        return;
      }

      const enemies = Array.isArray(this.latestState?.enemies) ? this.latestState.enemies : [];
      if (enemies.length === 0) {
        const inMatch = Boolean(this.latestState?.in_match);
        const rawDmg = Number(this.latestState?.raw_dmg_received || 0);
        const pendingCnt = Number(this.latestState?.pending_events_count || 0);
        const sig = `empty|${inMatch ? 1 : 0}|${rawDmg}|${pendingCnt}`;
        if (force || sig !== this._lastSig) {
          this._lastSig = sig;
          if (inMatch && rawDmg > 0) {
            this.listEl.innerHTML = `<div class="intel-empty">对局监控中：已捕获 ${rawDmg} 条战报（待判阵营 ${pendingCnt} 条），蓝点消失或阵营确立后将自动回溯补算。</div>`;
          } else if (inMatch) {
            this.listEl.innerHTML = '<div class="intel-empty">对局监控中：等待战报事件与蓝点消失关联…</div>';
          } else {
            this.listEl.innerHTML = '<div class="intel-empty">暂无已暴露敌方记录（进图捕获战报或点击「运行战报追踪演示」）。</div>';
          }
        }
        return;
      }

      const nowMs = Date.now();
      const sig = JSON.stringify(
        enemies.map((e) => [e.id, e.isAlive, e.isAirUnit, e.currentVehicle, e.kills, e.deaths, e.lastActionTimeMs, e.vehiclesHistory?.length || 0])
      ) + "|" + this.pinnedId;
      if (!force && sig === this._lastSig) {
        // Update only relative timestamps cheaply
        this.listEl.querySelectorAll("[data-ago-ms]").forEach((el) => {
          const ms = Number(el.dataset.agoMs || 0);
          el.textContent = formatAgo(ms, nowMs);
        });
        return;
      }
      this._lastSig = sig;

      const html = enemies
        .map((e) => {
          const isAir = Boolean(e.isAirUnit && e.isAlive);
          const isStreak = Boolean(e.isAlive && (e.currentLifeKills || 0) >= 2);
          const isPinned = this.pinnedId === e.id;
          const rowCls = [
            "intel-row",
            e.isAlive ? "is-alive" : "is-dead",
            isAir ? "is-air" : "",
            isStreak ? "is-streak" : "",
            isPinned ? "is-pinned" : "",
          ]
            .filter(Boolean)
            .join(" ");

          let statusPill = '<span class="intel-pill dead">已阵亡</span>';
          if (isAir) {
            statusPill = '<span class="intel-pill air">✈ 空情活跃</span>';
          } else if (isStreak) {
            statusPill = `<span class="intel-pill streak">${e.currentLifeKills}连杀</span>`;
          } else if (e.isAlive) {
            statusPill = '<span class="intel-pill alive">存活</span>';
          }

          const vehList = Array.isArray(e.vehiclesHistory) && e.vehiclesHistory.length > 0
            ? e.vehiclesHistory
            : e.currentVehicle
            ? [e.currentVehicle]
            : [];
          const vehTags = vehList
            .map((v) => {
              const isCur = v === e.currentVehicle;
              return `<span class="intel-veh-tag${isCur ? " current" : ""}">${escapeHtml(v)}</span>`;
            })
            .join('<span class="intel-veh-arrow">→</span>');

          const ago = formatAgo(e.lastActionTimeMs, nowMs);
          const hasChain = Array.isArray(e.historyKillChain) && e.historyKillChain.length > 0;

          return `
            <div class="${rowCls}" data-enemy-id="${escapeHtml(e.id)}" title="${hasChain ? "悬停或点击可在地图高亮历史击杀链" : "暂无定位点"}">
              <div class="intel-row-top">
                <span class="intel-name">${escapeHtml(e.name)}</span>
                <div class="intel-row-badges">
                  <span class="intel-kd">${e.kills || 0}/${e.deaths || 0}</span>
                  <span class="intel-ago" data-ago-ms="${e.lastActionTimeMs || 0}">${ago}</span>
                </div>
              </div>
              <div class="intel-row-bottom">
                ${statusPill}
                <div class="intel-row-vehs">${vehTags || '<span class="intel-veh-tag">未知载具</span>'}</div>
              </div>
            </div>
          `;
        })
        .join("");

      this.listEl.innerHTML = html;
    }

    async toggleMockDemo() {
      const running = Boolean(this.latestState?.mock_active);
      const action = running ? "stop" : "start";
      try {
        const res = await fetch("/api/debug/intel_mock", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ action }),
        });
        const data = await res.json().catch(() => null);
        if (data?.intel_tracker) {
          this.update(data.intel_tracker);
        }
        this.onMockAction(action, data);
      } catch (_) {
        // Ignore transient offline error
      }
    }
  }

  global.WTIntelRoster = WTIntelRoster;
})(window);
