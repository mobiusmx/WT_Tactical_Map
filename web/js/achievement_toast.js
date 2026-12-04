/* Real-Time Non-Blocking Achievement Toast Overlay (Normal Brass & Legendary Dark-Gold Shimmer) */

(function (global) {
  "use strict";

  const BADGE_SVG_NORMAL =
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">' +
    '<path d="M12 3l7 3.5v5.5c0 4.5-3 8.1-7 9.5-4-1.4-7-5-7-9.5V6.5L12 3z"/>' +
    '<path d="M9 12l2 2 4-4"/>' +
    "</svg>";

  const BADGE_SVG_LEGENDARY =
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" aria-hidden="true">' +
    '<circle cx="12" cy="12" r="9"/>' +
    '<path d="M12 7v5l3.5 2"/>' +
    '<path d="M12 3v2m0 14v2M3 12h2m14 0h2"/>' +
    "</svg>";

  class WTAchievementToast {
    constructor(layerEl, getAudioCtxFn) {
      this.layer = layerEl;
      this.getAudioCtx = typeof getAudioCtxFn === "function" ? getAudioCtxFn : () => null;
      this.enabled = true;
      this.soundEnabled = true;
      this.position = "top-center";
      this.compassOffsetY = 44;
      this.queue = [];
      this.showing = false;
      this.lastSeq = null;
      this._hideTimer = 0;
    }

    setConfig(cfg) {
      if (!cfg) return;
      if (typeof cfg.enabled === "boolean") this.enabled = cfg.enabled;
      if (typeof cfg.soundEnabled === "boolean") this.soundEnabled = cfg.soundEnabled;
      if (cfg.position === "top-right" || cfg.position === "top-center") {
        this.position = cfg.position;
      }
      if (typeof cfg.compassOffsetY === "number" && Number.isFinite(cfg.compassOffsetY)) {
        this.compassOffsetY = cfg.compassOffsetY;
      }
      this._applyPosition();
    }

    _applyPosition() {
      if (!this.layer) return;
      this.layer.classList.toggle("pos-top-right", this.position === "top-right");
      this.layer.classList.toggle("pos-top-center", this.position !== "top-right");
      if (this.position === "top-right") {
        this.layer.style.top = "20px";
      } else {
        this.layer.style.top = `${Math.max(72, this.compassOffsetY + 66)}px`;
      }
    }

    consumeEvents(events, currentSeq) {
      if (!Array.isArray(events) || events.length === 0) {
        if (typeof currentSeq === "number" && this.lastSeq === null) {
          this.lastSeq = currentSeq;
        }
        return;
      }
      // On initial connect, adopt currentSeq so historical toasts don't replay
      if (this.lastSeq === null) {
        this.lastSeq = typeof currentSeq === "number" ? currentSeq : events[events.length - 1].seq;
        return;
      }
      for (const evt of events) {
        if (!evt || typeof evt.seq !== "number") continue;
        if (evt.seq > this.lastSeq) {
          this.lastSeq = evt.seq;
          this.enqueue(evt);
        }
      }
    }

    enqueue(evt) {
      if (!this.enabled || !this.layer || !evt) return;
      this.queue.push(evt);
      if (!this.showing) {
        this._pumpNext();
      }
    }

    preview(tier) {
      const isLeg = tier === "legendary";
      this.enqueue({
        seq: -Date.now(),
        tier: isLeg ? "legendary" : "normal",
        title: isLeg ? "末日审判 · 战术核弹就绪" : "钢雨洗礼 · 完美侧翼切入",
        subtitle: isLeg ? "累计战果达成 2500 分 · 载具已挂载战术核武" : "连续命中弱点并成功牵制敌军主力",
        badge: isLeg ? "LEGENDARY" : "TACTICAL",
        duration_ms: isLeg ? 5000 : 4500,
      });
    }

    _playMetallicChime(tier) {
      if (!this.soundEnabled) return;
      try {
        const ctx = this.getAudioCtx();
        if (!ctx) return;
        if (ctx.state === "suspended") {
          ctx.resume().catch(() => {});
        }
        const now = ctx.currentTime;
        const notes = tier === "legendary" ? [523.25, 659.25, 783.99, 1046.5] : [660, 880];
        notes.forEach((freq, idx) => {
          const osc = ctx.createOscillator();
          const gain = ctx.createGain();
          osc.type = tier === "legendary" ? "triangle" : "sine";
          const start = now + idx * 0.065;
          const dur = tier === "legendary" ? 0.38 : 0.22;
          osc.frequency.setValueAtTime(freq, start);
          gain.gain.setValueAtTime(0.001, start);
          gain.gain.exponentialRampToValueAtTime(tier === "legendary" ? 0.11 : 0.075, start + 0.015);
          gain.gain.exponentialRampToValueAtTime(0.0008, start + dur);
          osc.connect(gain);
          gain.connect(ctx.destination);
          osc.start(start);
          osc.stop(start + dur + 0.02);
        });
      } catch (_) {}
    }

    _pumpNext() {
      if (!this.layer || this.queue.length === 0) {
        this.showing = false;
        return;
      }
      this.showing = true;
      this._applyPosition();
      const evt = this.queue.shift();
      const tier = evt.tier === "legendary" ? "legendary" : "normal";
      const durationMs = Math.max(2500, Math.min(8000, Number(evt.duration_ms) || (tier === "legendary" ? 5000 : 4500)));

      const card = document.createElement("div");
      card.className = `ach-toast tier-${tier}`;

      const badgeIcon = document.createElement("div");
      badgeIcon.className = "ach-badge-icon";
      badgeIcon.innerHTML = tier === "legendary" ? BADGE_SVG_LEGENDARY : BADGE_SVG_NORMAL;

      const body = document.createElement("div");
      body.className = "ach-body";

      const tagRow = document.createElement("div");
      tagRow.className = "ach-tag-row";
      const tag = document.createElement("span");
      tag.className = "ach-tier-tag";
      tag.textContent = evt.badge || (tier === "legendary" ? "史诗荣誉" : "战地铭牌");
      tagRow.appendChild(tag);

      const titleEl = document.createElement("div");
      titleEl.className = "ach-title";
      titleEl.textContent = evt.title || "战术成就达成";

      body.appendChild(tagRow);
      body.appendChild(titleEl);
      if (evt.subtitle) {
        const subEl = document.createElement("div");
        subEl.className = "ach-subtitle";
        subEl.textContent = evt.subtitle;
        body.appendChild(subEl);
      }

      card.appendChild(badgeIcon);
      card.appendChild(body);
      this.layer.innerHTML = "";
      this.layer.appendChild(card);

      this._playMetallicChime(tier);

      requestAnimationFrame(() => {
        card.classList.add("show");
      });

      clearTimeout(this._hideTimer);
      this._hideTimer = setTimeout(() => {
        card.classList.remove("show");
        card.classList.add("fade-out");
        setTimeout(() => {
          if (card.parentNode === this.layer) {
            this.layer.removeChild(card);
          }
          this._pumpNext();
        }, 360);
      }, durationMs);
    }
  }

  global.WTAchievementToast = WTAchievementToast;
})(window);
