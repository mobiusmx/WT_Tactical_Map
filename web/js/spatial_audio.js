/* Web Audio API Spatial Azimuth Audio & Tactical Alert Coordinator (PC Web / Overlay / Mobile) */
(function (global) {
  "use strict";

  const STORAGE_LOCAL_OVERRIDE_KEY = "wt_spatial_audio_local_override";
  const STORAGE_LEASE_KEY = "wt_spatial_audio_pc_lease";
  const CHANNEL_NAME = "wt_tactical_audio_v1";

  const COOLDOWNS_MS = {
    ally_death: 4500,
    danger_zone: 12000,
    flight_fuel: 25000,
    flight_overheat: 18000,
    flight_risk: 6000,
    high_g: 4500,
    vne_overspeed: 10000,
    bomb_overspeed: 10000,
    voice: 6000,
  };

  const PULLUP_REPEAT_MS = 1350; // 1.2~1.5s loop cadence during continuous pull-up risk
  const PULLUP_MAX_CYCLES = 6; // Consecutive loop cap before entering anti-spam cooldown
  const PULLUP_CAP_COOLDOWN_MS = 10000;

  function clamp(v, min, max) {
    return Math.max(min, Math.min(max, v));
  }

  class WTSpatialAudioEngine {
    constructor(opts) {
      this.getAudioCtx = typeof opts?.getAudioCtx === "function" ? opts.getAudioCtx : () => null;
      this.clientRole = opts?.clientRole || "pc_web"; // "overlay_host" | "pc_web" | "mobile"
      this.tabId = "tab_" + Math.random().toString(36).slice(2, 8) + "_" + Date.now().toString(36).slice(-4);

      this.settings = {
        masterVolume: 75,
        muted: false,
        allyLossSound: true,
        dangerZoneSound: true,
        flightAlertSound: true,
        structuralWarnEnabled: true,
        bombingAudioEnabled: true,
        pullupAlertMode: "combat",
        voiceEnabled: false,
        outputMode: "auto_single", // "auto_single" | "all"
      };
      this.overlayRunning = false;
      this.localOverride = this._loadLocalOverride();

      this._lastPlayedAt = {};
      this._burstTimers = {};
      this._burstBuffers = {};
      this._channel = null;
      this._leaseTimer = 0;
      this._cachedFemaleVoice = null;
      this._pullupState = {
        count: 0,
        lastAt: 0,
        cooldownUntil: 0,
        activePriority: 0,
        activeReason: "",
      };
      this._bombingCueState = {
        targetKey: "",
        fired: { c3: false, c2: false, c1: false, drop: false },
        lastStage: "",
        lastAt: 0,
      };
      this._flightAlertSeqs = { overheat: 0, fuel: 0 };

      this._initCoordinator();
      this._initVoiceCache();
    }

    _loadLocalOverride() {
      try {
        const v = localStorage.getItem(STORAGE_LOCAL_OVERRIDE_KEY);
        if (v === "force_on" || v === "force_mute") return v;
      } catch (_) {}
      return "auto";
    }

    setLocalOverride(mode) {
      const m = mode === "force_on" || mode === "force_mute" ? mode : "auto";
      this.localOverride = m;
      try {
        localStorage.setItem(STORAGE_LOCAL_OVERRIDE_KEY, m);
      } catch (_) {}
    }

    setOverlayRunning(running) {
      this.overlayRunning = Boolean(running);
    }

    applySettings(partial) {
      if (!partial || typeof partial !== "object") return;
      if (typeof partial.audio_master_volume === "number") {
        this.settings.masterVolume = clamp(Math.round(partial.audio_master_volume), 0, 100);
      }
      if (typeof partial.audio_muted === "boolean") {
        this.settings.muted = partial.audio_muted;
      }
      if (typeof partial.ally_loss_sound === "boolean") {
        this.settings.allyLossSound = partial.ally_loss_sound;
      }
      if (typeof partial.danger_zone_sound === "boolean") {
        this.settings.dangerZoneSound = partial.danger_zone_sound;
      }
      if (typeof partial.flight_alert_sound === "boolean") {
        this.settings.flightAlertSound = partial.flight_alert_sound;
      }
      if (typeof partial.structural_warn_enabled === "boolean") {
        this.settings.structuralWarnEnabled = partial.structural_warn_enabled;
      }
      if (typeof partial.bombing_audio_enabled === "boolean") {
        this.settings.bombingAudioEnabled = partial.bombing_audio_enabled;
      }
      if (partial.pullup_alert_mode === "combat" || partial.pullup_alert_mode === "cruise" || partial.pullup_alert_mode === "visual_only") {
        this.settings.pullupAlertMode = partial.pullup_alert_mode;
      }
      if (typeof partial.voice_alert_enabled === "boolean") {
        this.settings.voiceEnabled = partial.voice_alert_enabled;
      }
      if (partial.audio_output_mode === "all" || partial.audio_output_mode === "auto_single") {
        this.settings.outputMode = partial.audio_output_mode;
      }
    }

    _initCoordinator() {
      if (this.clientRole !== "pc_web") return;
      try {
        if (typeof BroadcastChannel !== "undefined") {
          this._channel = new BroadcastChannel(CHANNEL_NAME);
        }
      } catch (_) {
        this._channel = null;
      }
      const claim = () => {
        if (document.visibilityState === "hidden") return;
        this._writeLease();
      };
      claim();
      document.addEventListener("visibilitychange", claim);
      window.addEventListener("focus", claim);
      this._leaseTimer = setInterval(() => {
        if (document.visibilityState === "visible") {
          this._writeLease();
        }
      }, 2500);
      window.addEventListener("beforeunload", () => {
        try {
          const cur = JSON.parse(localStorage.getItem(STORAGE_LEASE_KEY) || "null");
          if (cur && cur.tabId === this.tabId) {
            localStorage.removeItem(STORAGE_LEASE_KEY);
          }
        } catch (_) {}
      });
    }

    _writeLease() {
      try {
        localStorage.setItem(STORAGE_LEASE_KEY, JSON.stringify({ tabId: this.tabId, ts: Date.now() }));
      } catch (_) {}
    }

    _isLeaseOwner() {
      try {
        const cur = JSON.parse(localStorage.getItem(STORAGE_LEASE_KEY) || "null");
        if (!cur || !cur.tabId) {
          this._writeLease();
          return true;
        }
        if (Date.now() - Number(cur.ts || 0) > 6000) {
          this._writeLease();
          return true;
        }
        return cur.tabId === this.tabId;
      } catch (_) {
        return true;
      }
    }

    shouldPlayHere(force) {
      if (force) return true;
      if (this.settings.muted || this.settings.masterVolume <= 0) return false;
      if (this.localOverride === "force_mute") return false;
      if (this.localOverride === "force_on") return true;
      if (this.settings.outputMode === "all") return true;

      // auto_single coordinator
      if (this.clientRole === "overlay_host") {
        return true;
      }
      if (this.clientRole === "mobile") {
        return false;
      }
      // pc_web yields to active desktop overlay host and avoids multi-tab echo
      if (this.overlayRunning) {
        return false;
      }
      return this._isLeaseOwner();
    }

    getOutputStatusText() {
      if (this.settings.muted || this.settings.masterVolume <= 0) {
        return "当前状态：全局已静音";
      }
      if (this.localOverride === "force_mute") {
        return "当前状态：本端已单独静音";
      }
      if (this.localOverride === "force_on") {
        return "当前状态：本端强制出声";
      }
      if (this.settings.outputMode === "all") {
        return "当前状态：多端同步出声";
      }
      if (this.clientRole === "overlay_host") {
        return "当前状态：由桌面悬浮窗主控出声";
      }
      if (this.clientRole === "mobile") {
        return "当前状态：手机副屏默认静默（可切本端出声）";
      }
      if (this.overlayRunning) {
        return "当前状态：已自动让位给桌面悬浮窗（防重）";
      }
      return this._isLeaseOwner()
        ? "当前状态：本标签页单端出声"
        : "当前状态：已让位给其他活跃标签页";
    }

    static azimuthToPan(relDeg) {
      if (typeof relDeg !== "number" || !Number.isFinite(relDeg)) return 0;
      const rad = (relDeg * Math.PI) / 180;
      return clamp(Math.sin(rad) * 0.95, -1, 1);
    }

    _canTrigger(kind, force) {
      if (force) return true;
      const cd = COOLDOWNS_MS[kind] || 4000;
      const now = Date.now();
      const last = this._lastPlayedAt[kind] || 0;
      if (now - last < cd) return false;
      this._lastPlayedAt[kind] = now;
      return true;
    }

    _playToneBurst(tones, relDeg, force) {
      const ctx = this.getAudioCtx();
      if (!ctx) return false;
      const vol = clamp(this.settings.masterVolume / 100, 0, 1);
      if (vol <= 0.005) return false;

      const scheduleNow = () => {
        try {
          const t0 = ctx.currentTime + 0.015;
          const master = ctx.createGain();
          master.gain.setValueAtTime(force ? vol * 0.85 : vol * 0.55, t0);

          let outNode = master;
          const absDeg = Math.abs(Number(relDeg) || 0);
          if (absDeg > 110) {
            const lpf = ctx.createBiquadFilter();
            lpf.type = "lowpass";
            lpf.frequency.setValueAtTime(1450, t0);
            lpf.connect(master);
            outNode = lpf;
          }

          if (typeof ctx.createStereoPanner === "function") {
            const panner = ctx.createStereoPanner();
            panner.pan.setValueAtTime(WTSpatialAudioEngine.azimuthToPan(relDeg), t0);
            panner.connect(outNode);
            outNode = panner;
          }

          master.connect(ctx.destination);

          for (const t of tones) {
            const startAt = t0 + Math.max(0, t.offset || 0);
            const dur = Math.max(0.04, t.duration || 0.09);
            const attackEnd = startAt + Math.min(0.008, dur * 0.25);
            const holdEnd = Math.max(attackEnd + 0.004, startAt + dur - 0.012);
            const releaseEnd = startAt + dur;
            const osc = ctx.createOscillator();
            const g = ctx.createGain();
            osc.type = t.type || "sine";
            osc.frequency.setValueAtTime(t.freq || 1000, startAt);
            if (t.freqEnd && t.freqEnd !== t.freq) {
              osc.frequency.exponentialRampToValueAtTime(Math.max(60, t.freqEnd), releaseEnd);
            }
            const peak = clamp(t.gain || 0.36, 0.02, 0.95);
            g.gain.setValueAtTime(0.0001, startAt);
            g.gain.exponentialRampToValueAtTime(peak, attackEnd);
            g.gain.setValueAtTime(peak, holdEnd);
            g.gain.exponentialRampToValueAtTime(0.0001, releaseEnd);
            osc.connect(g);
            g.connect(outNode);
            osc.start(startAt);
            osc.stop(releaseEnd + 0.02);
          }
          return true;
        } catch (err) {
          console.warn("[WTSpatialAudio] schedule failed:", err);
          return false;
        }
      };

      if (ctx.state === "suspended" && typeof ctx.resume === "function") {
        ctx
          .resume()
          .then(() => {
            scheduleNow();
          })
          .catch((err) => {
            console.warn("[WTSpatialAudio] AudioContext resume failed:", err);
          });
        return true;
      }
      return scheduleNow();
    }

    _initVoiceCache() {
      try {
        const synth = typeof window !== "undefined" ? window.speechSynthesis : null;
        if (!synth) return;
        const refresh = () => {
          this._cachedFemaleVoice = null;
          this._pickAvionicsFemaleVoice();
        };
        if (typeof synth.addEventListener === "function") {
          synth.addEventListener("voiceschanged", refresh);
        } else if ("onvoiceschanged" in synth) {
          synth.onvoiceschanged = refresh;
        }
        refresh();
      } catch (_) {}
    }

    _pickAvionicsFemaleVoice() {
      if (this._cachedFemaleVoice) return this._cachedFemaleVoice;
      try {
        const synth = typeof window !== "undefined" ? window.speechSynthesis : null;
        if (!synth || typeof synth.getVoices !== "function") return null;
        const voices = synth.getVoices();
        if (!Array.isArray(voices) || voices.length === 0) return null;

        let best = null;
        let bestScore = -1;
        for (const v of voices) {
          if (!v) continue;
          const name = String(v.name || "");
          const lang = String(v.lang || "").toLowerCase();
          const isZh =
            lang.startsWith("zh") ||
            /(chinese|mandarin|普通话|中文|xiaoxiao|huihui|xiaoyi|yaoyao|xiaohan|ting-?ting|meijia)/i.test(name);
          if (!isZh) continue;

          let score = 10;
          if (lang === "zh-cn" || lang === "zh_cn") score += 20;
          if (/microsoft\s*xiaoxiao/i.test(name)) {
            score += 100;
          } else if (/microsoft\s*(huihui|xiaoyi|yaoyao|xiaohan|xiaoxuan|xiaorui|xiaomo)/i.test(name)) {
            score += 85;
          } else if (/(ting-?ting|meijia|sin-?ji|google\s*普通话)/i.test(name)) {
            score += 70;
          } else if (
            /(female|xiao|hui|yao|ting|mei|女)/i.test(name) &&
            !/(male|yunxi|yunjian|yunyang|kangkang|男)/i.test(name)
          ) {
            score += 55;
          } else if (/(male|yunxi|yunjian|yunyang|kangkang|男)/i.test(name)) {
            score -= 20;
          }
          if (/natural|online/i.test(name)) score += 12;

          if (score > bestScore) {
            bestScore = score;
            best = v;
          }
        }
        this._cachedFemaleVoice = best;
        return best;
      } catch (_) {
        return null;
      }
    }

    resetPullupRisk() {
      this._pullupState.count = 0;
      this._pullupState.lastAt = 0;
      this._pullupState.cooldownUntil = 0;
      this._pullupState.activePriority = 0;
      this._pullupState.activeReason = "";
    }

    resetFlightAlerts() {
      this.resetPullupRisk();
      this._flightAlertSeqs = { overheat: 0, fuel: 0 };
    }

    resetBombingCue() {
      this._bombingCueState.targetKey = "";
      this._bombingCueState.fired = { c3: false, c2: false, c1: false, drop: false };
      this._bombingCueState.lastStage = "";
      this._bombingCueState.lastAt = 0;
    }

    getBombingCueState() {
      return {
        targetKey: this._bombingCueState.targetKey,
        fired: { ...this._bombingCueState.fired },
        lastStage: this._bombingCueState.lastStage,
        lastAt: this._bombingCueState.lastAt,
      };
    }

    updateBombingCue(bg, tel, ccrpState) {
      if (!bg || !bg.enabled || !bg.valid || !this.settings.bombingAudioEnabled) {
        this.resetBombingCue();
        return false;
      }
      if (!bg.target_source || bg.target_source === "none") {
        this.resetBombingCue();
        return false;
      }
      if (tel && tel.pullup_risk) {
        return false;
      }
      const now = Date.now();
      if (now - (this._pullupState.lastAt || 0) < 1500) {
        return false;
      }
      if (!this.shouldPlayHere(false)) return false;

      const errAbs = typeof bg.heading_error_deg === "number" ? Math.abs(bg.heading_error_deg) : 999;
      if (errAbs > 25) {
        return false;
      }

      // Bombing overspeed single-shot prompt inside final approach window
      if (bg.bomb_overspeed && errAbs < 15) {
        if (this._canTrigger("bomb_overspeed", false)) {
          this._playToneBurst(
            [
              { type: "triangle", freq: 1240, offset: 0.0, duration: 0.06, gain: 0.24 },
              { type: "triangle", freq: 980, offset: 0.09, duration: 0.07, gain: 0.24 },
            ],
            0,
            false
          );
          this._speakBrief("超速，开减速板", false, {
            avionics: true,
            bypassVoiceToggle: true,
            bypassCooldown: true,
          });
        }
      }

      if (bg.dive_too_steep || bg.lateral_zone === "red" || bg.release_blocked_reason === "lateral_off") {
        return false;
      }

      const tgtKey = `${bg.target_source}:${typeof bg.target_x === "number" ? bg.target_x.toFixed(3) : ""}:${typeof bg.target_y === "number" ? bg.target_y.toFixed(3) : ""}`;
      if ((this._bombingCueState.targetKey && this._bombingCueState.targetKey !== tgtKey) || bg.drop_completed === true) {
        this._bombingCueState.fired = { c3: false, c2: false, c1: false, drop: false };
        this._bombingCueState.lastStage = "";
      }
      this._bombingCueState.targetKey = tgtKey;

      let effTTR = null;
      if (ccrpState && typeof ccrpState.displayTRel === "number" && Number.isFinite(ccrpState.displayTRel)) {
        effTTR = ccrpState.displayTRel;
      } else if (typeof bg.time_to_release_sec === "number" && Number.isFinite(bg.time_to_release_sec)) {
        effTTR = bg.time_to_release_sec;
      } else if (bg.in_release_window) {
        effTTR = 0;
      }
      if (effTTR === null) {
        return false;
      }

      if (effTTR > 4.2) {
        this._bombingCueState.fired = { c3: false, c2: false, c1: false, drop: false };
        this._bombingCueState.lastStage = "";
        return false;
      }

      // Standard 4-beat single-shot latch: 3s -> 2s -> 1s -> 0s (drop)
      let stage = "";
      const fired = this._bombingCueState.fired;
      if (effTTR <= 0.05 && effTTR >= -0.45) {
        if (!fired.drop) {
          stage = "drop";
          fired.c3 = true;
          fired.c2 = true;
          fired.c1 = true;
          fired.drop = true;
        }
      } else if (effTTR > 0.05 && effTTR <= 1.0) {
        if (!fired.c1) {
          stage = "c1";
          fired.c3 = true;
          fired.c2 = true;
          fired.c1 = true;
        }
      } else if (effTTR > 1.0 && effTTR <= 2.0) {
        if (!fired.c2) {
          stage = "c2";
          fired.c3 = true;
          fired.c2 = true;
        }
      } else if (effTTR > 2.0 && effTTR <= 3.0) {
        if (!fired.c3) {
          stage = "c3";
          fired.c3 = true;
        }
      }

      if (!stage) {
        return false;
      }
      this._bombingCueState.lastStage = stage;
      this._bombingCueState.lastAt = now;

      if (stage === "drop") {
        return this._playToneBurst(
          [
            { type: "sine", freq: 1680, offset: 0.0, duration: 0.28, gain: 0.36 },
            { type: "triangle", freq: 2520, offset: 0.0, duration: 0.24, gain: 0.14 },
          ],
          0,
          false
        );
      }
      const freq = stage === "c1" ? 1220 : stage === "c2" ? 980 : 780;
      const dur = stage === "c1" ? 0.07 : 0.065;
      const gain = stage === "c1" ? 0.3 : stage === "c2" ? 0.28 : 0.26;
      return this._playToneBurst(
        [{ type: "sine", freq, offset: 0.0, duration: dur, gain }],
        0,
        false
      );
    }

    _speakBrief(text, force, opts) {
      const bypassVoiceToggle = Boolean(opts && opts.bypassVoiceToggle);
      const bypassCooldown = Boolean(opts && opts.bypassCooldown);
      const avionics = Boolean(opts && opts.avionics);
      if (!bypassVoiceToggle && !this.settings.voiceEnabled && !force) return false;
      if (!this.shouldPlayHere(force)) return false;

      const vol = clamp(this.settings.masterVolume / 100, 0, 1);
      if (this.settings.muted || vol <= 0.005) return false;

      const now = Date.now();
      if (!force && !bypassCooldown && now - (this._lastPlayedAt.voice || 0) < COOLDOWNS_MS.voice) return false;
      this._lastPlayedAt.voice = now;
      try {
        if (window.speechSynthesis && typeof SpeechSynthesisUtterance !== "undefined") {
          window.speechSynthesis.cancel();
          const u = new SpeechSynthesisUtterance(text);
          u.lang = "zh-CN";
          if (avionics) {
            const femaleVoice = this._pickAvionicsFemaleVoice();
            if (femaleVoice) u.voice = femaleVoice;
            u.rate = 1.42;
            u.pitch = 1.12;
          } else {
            u.rate = 1.18;
            u.pitch = 1.0;
          }
          u.volume = vol;
          window.speechSynthesis.speak(u);
          return true;
        }
      } catch (_) {}
      return false;
    }

    // Queue ally death spatial pulse with 600ms burst coalescing
    triggerAllyDeath(info, force) {
      if (!force && !this.settings.allyLossSound) return false;
      if (!this.shouldPlayHere(force)) return false;

      const relDeg = typeof info?.relDeg === "number" ? info.relDeg : 0;
      if (force) {
        return this._playToneBurst(
          [
            { type: "triangle", freq: 1320, offset: 0, duration: 0.095, gain: 0.48 },
            { type: "sine", freq: 1560, offset: 0.125, duration: 0.115, gain: 0.45 },
          ],
          relDeg,
          true
        );
      }

      if (!this._burstBuffers.ally_death) {
        this._burstBuffers.ally_death = [];
      }
      this._burstBuffers.ally_death.push(info || {});
      if (this._burstTimers.ally_death) return true;

      this._burstTimers.ally_death = setTimeout(() => {
        this._burstTimers.ally_death = 0;
        const batch = this._burstBuffers.ally_death || [];
        this._burstBuffers.ally_death = [];
        if (batch.length === 0 || !this._canTrigger("ally_death", false)) return;
        let chosen = batch[0];
        for (const item of batch) {
          if ((item.distM ?? 99999) < (chosen.distM ?? 99999)) chosen = item;
        }
        const deg = typeof chosen.relDeg === "number" ? chosen.relDeg : 0;
        this._playToneBurst(
          [
            { type: "triangle", freq: 1320, offset: 0, duration: 0.065, gain: 0.34 },
            { type: "sine", freq: 1560, offset: 0.095, duration: 0.085, gain: 0.32 },
          ],
          deg,
          false
        );
        if (this.settings.voiceEnabled) {
          const dir = chosen.sector || "";
          this._speakBrief(`${dir}友军阵亡`, false);
        }
      }, 280);
      return true;
    }

    triggerDangerZone(info, force) {
      if (!force && !this.settings.dangerZoneSound) return false;
      if (!this.shouldPlayHere(force)) return false;
      if (!this._canTrigger("danger_zone", force)) return false;

      const relDeg = typeof info?.relDeg === "number" ? info.relDeg : 0;
      const ok = this._playToneBurst(
        [
          { type: "triangle", freq: 620, freqEnd: 520, offset: 0, duration: 0.095, gain: 0.32 },
          { type: "triangle", freq: 520, freqEnd: 440, offset: 0.13, duration: 0.11, gain: 0.28 },
        ],
        relDeg,
        force
      );
      if (ok && this.settings.voiceEnabled && info?.sector) {
        this._speakBrief(`进入${info.sector}高危区`, false);
      }
      return ok;
    }

    triggerFlightAlert(kind, tel, force) {
      if (!force && !this.settings.flightAlertSound) return false;
      if (!this.shouldPlayHere(force)) return false;

      const afRel =
        tel && tel.nearest_airfield && typeof tel.nearest_airfield.rel_bearing_deg === "number"
          ? tel.nearest_airfield.rel_bearing_deg
          : 0;

      if (kind === "flight_risk") {
        if (tel && tel.pullup_risk) {
          if (!force && (this.settings.pullupAlertMode === "visual_only" || tel.pullup_voice_muted)) {
            return false;
          }
          const now = Date.now();
          const isRidge = tel.pullup_reason === "terrain_ridge" || tel.pullup_reason === "terrain_profile";
          const reason = isRidge ? "terrain_ridge" : "ground_dive";
          const prio = isRidge ? 2 : 1;
          const escalated = prio > (this._pullupState.activePriority || 0);
          if (!force) {
            if (!escalated) {
              if (now < this._pullupState.cooldownUntil) return false;
              if (now - this._pullupState.lastAt < PULLUP_REPEAT_MS) return false;
              if (typeof window !== "undefined" && window.speechSynthesis && window.speechSynthesis.speaking) {
                return false;
              }
            } else if (now - this._pullupState.lastAt < 250) {
              return false;
            }
            this._pullupState.count = escalated ? 1 : this._pullupState.count + 1;
            this._pullupState.lastAt = now;
            this._pullupState.activePriority = prio;
            this._pullupState.activeReason = reason;
            this._pullupState.cooldownUntil = 0;
            if (this._pullupState.count >= PULLUP_MAX_CYCLES) {
              this._pullupState.cooldownUntil = now + PULLUP_CAP_COOLDOWN_MS;
              this._pullupState.count = 0;
            }
          }
          // Constant-frequency crisp avionics pulse (no pitch/altitude sweep)
          const ok = this._playToneBurst(
            [
              { type: "square", freq: 1480, offset: 0.0, duration: 0.05, gain: 0.25 },
              { type: "square", freq: 1480, offset: 0.08, duration: 0.05, gain: 0.25 },
            ],
            0,
            force
          );
          if (ok) {
            const voiceText = reason === "terrain_ridge" ? "前方山体，拉起，拉起" : "俯冲过低，拉起，拉起";
            this._speakBrief(voiceText, force, {
              avionics: true,
              bypassVoiceToggle: true,
              bypassCooldown: true,
            });
          }
          return ok;
        }

        if (tel && tel.high_g_risk) {
          if (!force && !this.settings.structuralWarnEnabled) return false;
          if (!this._canTrigger("high_g", force)) return false;
          const okG = this._playToneBurst(
            [
              { type: "square", freq: 1360, offset: 0.0, duration: 0.055, gain: 0.28 },
              { type: "square", freq: 1620, offset: 0.08, duration: 0.065, gain: 0.30 },
            ],
            0,
            force
          );
          if (okG) {
            this._speakBrief("过载，减速松杆", force, {
              avionics: true,
              bypassVoiceToggle: true,
              bypassCooldown: true,
            });
          }
          return okG;
        }

        if (tel && tel.overspeed_risk && !tel.stall_risk) {
          if (!force && !this.settings.structuralWarnEnabled) return false;
          if (!this._canTrigger("vne_overspeed", force)) return false;
          const okVne = this._playToneBurst(
            [
              { type: "triangle", freq: 1320, offset: 0.0, duration: 0.06, gain: 0.25 },
              { type: "triangle", freq: 1120, offset: 0.095, duration: 0.07, gain: 0.25 },
            ],
            0,
            force
          );
          if (okVne) {
            this._speakBrief("极速，减速", force, {
              avionics: true,
              bypassVoiceToggle: true,
              bypassCooldown: true,
            });
          }
          return okVne;
        }

        if (!this._canTrigger("flight_risk", force)) return false;
        // Constant-frequency urgent repeated double-burst (no pitch/altitude sweep)
        const ok = this._playToneBurst(
          [
            { type: "square", freq: 1480, offset: 0.0, duration: 0.055, gain: 0.28 },
            { type: "square", freq: 1480, offset: 0.085, duration: 0.055, gain: 0.28 },
            { type: "square", freq: 1480, offset: 0.26, duration: 0.055, gain: 0.28 },
            { type: "square", freq: 1480, offset: 0.345, duration: 0.055, gain: 0.28 },
          ],
          0,
          force
        );
        if (ok && (force || this.settings.voiceEnabled)) {
          const msg = tel?.stall_risk ? "注意失速" : "注意超速";
          this._speakBrief(msg, force);
        }
        return ok;
      }

      if (kind === "flight_overheat") {
        if (!force && tel && tel.physics_mode_effective === "ab") return false;
        const seq = typeof tel?.overheat_alert_seq === "number" ? tel.overheat_alert_seq : null;
        if (!force && seq !== null) {
          if (seq <= 0 || seq === this._flightAlertSeqs.overheat) return false;
          this._flightAlertSeqs.overheat = seq;
        } else if (!this._canTrigger("flight_overheat", force)) {
          return false;
        }
        const ok = this._playToneBurst(
          [
            { type: "sawtooth", freq: 1040, offset: 0, duration: 0.075, gain: 0.22 },
            { type: "sawtooth", freq: 820, offset: 0.11, duration: 0.095, gain: 0.22 },
          ],
          afRel * 0.45,
          force
        );
        if (ok && (force || this.settings.voiceEnabled)) {
          this._speakBrief("发动机过热", force, { bypassCooldown: seq !== null });
        }
        return ok;
      }

      if (kind === "flight_fuel") {
        const seq = typeof tel?.fuel_alert_seq === "number" ? tel.fuel_alert_seq : null;
        if (!force && seq !== null) {
          if (seq <= 0 || seq === this._flightAlertSeqs.fuel) return false;
          this._flightAlertSeqs.fuel = seq;
        } else if (!this._canTrigger("flight_fuel", force)) {
          return false;
        }
        const ok = this._playToneBurst(
          [
            { type: "sine", freq: 880, offset: 0, duration: 0.09, gain: 0.28 },
            { type: "sine", freq: 660, offset: 0.13, duration: 0.12, gain: 0.26 },
          ],
          afRel * 0.45,
          force
        );
        if (ok && (force || this.settings.voiceEnabled)) {
          const fuelMsg = tel && tel.fuel_low_tier >= 2 ? "油量紧急请立即返航" : "油量偏低请返航";
          this._speakBrief(fuelMsg, force, { bypassCooldown: seq !== null });
        }
        return ok;
      }

      return false;
    }

    testSpatial(direction) {
      if (!this.shouldPlayHere(false)) {
        return { ok: false, blockedReason: this.getOutputStatusText() };
      }
      if (direction === "flight") {
        const ok = this.triggerFlightAlert("flight_risk", { pullup_risk: true }, true);
        return { ok };
      }
      if (direction === "back") {
        // Balanced stereo + low-pass + deeper short double-pulse to distinguish rear (180 deg) from front (0 deg)
        const ok = this._playToneBurst(
          [
            { type: "triangle", freq: 880, offset: 0, duration: 0.08, gain: 0.45 },
            { type: "triangle", freq: 740, offset: 0.11, duration: 0.095, gain: 0.42 },
          ],
          180,
          true
        );
        return { ok };
      }
      const deg = direction === "left" ? -90 : direction === "right" ? 90 : 0;
      const sector = direction === "left" ? "左侧" : direction === "right" ? "右侧" : "正前";
      const ok = this.triggerAllyDeath({ relDeg: deg, sector }, true);
      return { ok };
    }
  }

  global.WTSpatialAudioEngine = WTSpatialAudioEngine;
})(window);
