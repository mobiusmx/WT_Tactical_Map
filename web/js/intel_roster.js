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

  class WTIntelRoster {
    constructor(opts) {
      this.listEl = opts?.listEl || null;
      this.countBadgeEl = opts?.countBadgeEl || null;
      this.airAlertBadgeEl = opts?.airAlertBadgeEl || null;
      this.mockBannerEl = opts?.mockBannerEl || null;
      this.mockBtnEl = opts?.mockBtnEl || null;
      this.mobileBtnEl = opts?.mobileBtnEl || null;
      this.onHighlightChange = typeof opts?.onHighlightChange === "function" ? opts.onHighlightChange : () => {};
      this.onMockAction = typeof opts?.onMockAction === "function" ? opts.onMockAction : () => {};

      this.enabled = true;
      this.latestState = null;
      this.pinnedId = "";
      this.hoveredId = "";
      this._lastSig = "";

      if (this.listEl) {
        this._bindListEvents();
      }
      if (this.mockBtnEl) {
        this.mockBtnEl.addEventListener("click", () => this.toggleMockDemo());
      }
      setInterval(() => {
        if (this.latestState && Array.isArray(this.latestState.enemies) && this.latestState.enemies.length > 0) {
          this._renderList(true);
        }
      }, 1000);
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
          this.countBadgeEl.className = "badge badge-muted";
        } else if (enemies.length > 0) {
          this.countBadgeEl.textContent = `存活 ${aliveCount}/${enemies.length}`;
          this.countBadgeEl.className = aliveCount > 0 ? "badge badge-cyan" : "badge badge-muted";
        } else if (inMatch && rawDmg > 0) {
          this.countBadgeEl.textContent = `监控中 · ${rawDmg}条战报`;
          this.countBadgeEl.className = "badge badge-cyan";
        } else if (inMatch) {
          this.countBadgeEl.textContent = "对局监控中";
          this.countBadgeEl.className = "badge badge-cyan";
        } else {
          this.countBadgeEl.textContent = "待命中";
          this.countBadgeEl.className = "badge badge-muted";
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
