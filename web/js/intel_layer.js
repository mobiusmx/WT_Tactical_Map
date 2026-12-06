/* [SLICE-3E: INTEL TRACKER] Independent Tactical Intel Canvas Layer (Kill Chains & Expanding Threat Rings) */
(function (global) {
  "use strict";

  const FADE_HOLD_SEC = 20;
  const FADE_MAX_SEC = 60;

  function clamp(v, lo, hi) {
    return v < lo ? lo : v > hi ? hi : v;
  }

  function compactVehicleLabel(raw) {
    const s = String(raw || "").trim();
    if (!s) return "未知载具";
    return s.length > 18 ? s.slice(0, 17) + "…" : s;
  }

  function drawArrowHead(ctx, x0, y0, x1, y1, size, color, alpha) {
    const dx = x1 - x0;
    const dy = y1 - y0;
    const len = Math.hypot(dx, dy);
    if (len < 12) return;
    const ux = dx / len;
    const uy = dy / len;
    const mx = x0 + dx * 0.52;
    const my = y0 + dy * 0.52;
    const angle = Math.atan2(uy, ux);
    ctx.save();
    ctx.globalAlpha = alpha;
    ctx.translate(mx, my);
    ctx.rotate(angle);
    ctx.beginPath();
    ctx.moveTo(size * 0.95, 0);
    ctx.lineTo(-size * 0.7, -size * 0.6);
    ctx.lineTo(-size * 0.35, 0);
    ctx.lineTo(-size * 0.7, size * 0.6);
    ctx.closePath();
    ctx.lineWidth = 2.2;
    ctx.strokeStyle = "rgba(15, 23, 42, 0.78)";
    ctx.stroke();
    ctx.fillStyle = color;
    ctx.fill();
    ctx.restore();
  }

  function drawWreckCross(ctx, sx, sy, radius, strokeColor, alpha, isLowConf) {
    ctx.save();
    ctx.globalAlpha = alpha;
    if (isLowConf) {
      ctx.setLineDash([2.5, 2.5]);
    }
    ctx.strokeStyle = "rgba(15, 23, 42, 0.75)";
    ctx.lineWidth = isLowConf ? 2.4 : 3.0;
    ctx.beginPath();
    ctx.arc(sx, sy, radius + 2.5, 0, Math.PI * 2);
    ctx.stroke();

    ctx.strokeStyle = strokeColor;
    ctx.lineWidth = isLowConf ? 1.3 : 1.8;
    ctx.beginPath();
    ctx.arc(sx, sy, radius + 2.5, 0, Math.PI * 2);
    ctx.stroke();

    ctx.setLineDash([]);
    ctx.strokeStyle = "rgba(15, 23, 42, 0.8)";
    ctx.lineWidth = 3.0;
    ctx.beginPath();
    ctx.moveTo(sx - radius, sy - radius);
    ctx.lineTo(sx + radius, sy + radius);
    ctx.moveTo(sx + radius, sy - radius);
    ctx.lineTo(sx - radius, sy + radius);
    ctx.stroke();

    ctx.strokeStyle = strokeColor;
    ctx.lineWidth = 1.8;
    ctx.beginPath();
    ctx.moveTo(sx - radius, sy - radius);
    ctx.lineTo(sx + radius, sy + radius);
    ctx.moveTo(sx + radius, sy - radius);
    ctx.lineTo(sx - radius, sy + radius);
    ctx.stroke();
    ctx.restore();
  }

  function drawSequenceBadge(ctx, x, y, seqNum, color, alpha, withUpright) {
    const drawFn = (c, tx, ty) => {
      c.save();
      c.globalAlpha = alpha;
      const bx = tx + 6;
      const by = ty + 6;
      c.fillStyle = "rgba(15, 23, 42, 0.9)";
      c.strokeStyle = color;
      c.lineWidth = 1;
      c.beginPath();
      c.arc(bx, by, 6.5, 0, Math.PI * 2);
      c.fill();
      c.stroke();

      c.fillStyle = "#f8fafc";
      c.font = '700 9px "Microsoft YaHei UI", sans-serif';
      c.textAlign = "center";
      c.textBaseline = "middle";
      c.fillText(String(seqNum), bx, by + 0.5);
      c.restore();
    };
    if (typeof withUpright === "function") {
      withUpright(ctx, x, y, drawFn);
    } else {
      drawFn(ctx, x, y);
    }
  }

  function drawAirThreatIcon(ctx, x, y, alpha, overlayMode, withUpright) {
    const drawFn = (c, tx, ty) => {
      c.save();
      c.globalAlpha = alpha;
      const s = overlayMode ? 0.85 : 1.05;
      c.translate(tx, ty - 1);
      c.scale(s, s);
      c.beginPath();
      c.moveTo(0, -8);
      c.lineTo(2.2, -2.5);
      c.lineTo(8.5, 1.5);
      c.lineTo(8.5, 3.2);
      c.lineTo(2.0, 1.2);
      c.lineTo(1.5, 5.5);
      c.lineTo(4.0, 7.2);
      c.lineTo(4.0, 8.4);
      c.lineTo(0, 7.2);
      c.lineTo(-4.0, 8.4);
      c.lineTo(-4.0, 7.2);
      c.lineTo(-1.5, 5.5);
      c.lineTo(-2.0, 1.2);
      c.lineTo(-8.5, 3.2);
      c.lineTo(-8.5, 1.5);
      c.lineTo(-2.2, -2.5);
      c.closePath();
      c.lineWidth = 2.0;
      c.strokeStyle = "rgba(15, 23, 42, 0.85)";
      c.stroke();
      c.fillStyle = "#fbbf24";
      c.fill();
      c.restore();
    };
    if (typeof withUpright === "function") {
      withUpright(ctx, x, y, drawFn);
    } else {
      drawFn(ctx, x, y);
    }
  }

  function drawCompactTag(ctx, x, y, text, isAir, alpha, overlayMode, withUpright, offsetY, viewportW, viewportH) {
    const drawFn = (c, tx, ty) => {
      c.save();
      c.globalAlpha = alpha;
      c.font = overlayMode
        ? '600 10px "Microsoft YaHei UI", sans-serif'
        : '600 11px "Microsoft YaHei UI", sans-serif';
      const padX = 6;
      const boxH = overlayMode ? 17 : 19;
      const metrics = c.measureText(text);
      const boxW = metrics.width + padX * 2;
      const off = typeof offsetY === "number" ? offsetY : 11;
      let bx = tx - boxW / 2;
      let by = ty - boxH - off;

      // Clamp label inside viewport in unrotated frame so overlay edges never clip tags
      if (typeof viewportW === "number" && viewportW > 20 && Math.abs(tx - x) < 1 && Math.abs(ty - y) < 1) {
        const maxBx = Math.max(2, viewportW - boxW - 2);
        bx = clamp(bx, 2, maxBx);
        if (by < 2) {
          by = ty + off;
        }
        if (typeof viewportH === "number" && viewportH > 20 && by + boxH > viewportH - 2) {
          by = Math.max(2, viewportH - boxH - 2);
        }
      }

      c.fillStyle = isAir ? "rgba(69, 26, 3, 0.90)" : "rgba(15, 23, 42, 0.88)";
      c.strokeStyle = isAir ? "rgba(251, 191, 36, 0.92)" : "rgba(255, 77, 79, 0.88)";
      c.lineWidth = 1.1;
      c.beginPath();
      if (typeof c.roundRect === "function") {
        c.roundRect(bx, by, boxW, boxH, 4);
      } else {
        c.rect(bx, by, boxW, boxH);
      }
      c.fill();
      c.stroke();

      c.fillStyle = isAir ? "#fef08a" : "#fee2e2";
      c.textAlign = "center";
      c.textBaseline = "middle";
      c.fillText(text, bx + boxW / 2, by + boxH / 2 + 0.5);
      c.restore();
    };

    if (typeof withUpright === "function") {
      withUpright(ctx, x, y, drawFn);
    } else {
      drawFn(ctx, x, y);
    }
  }

  function drawSpottedCalibration(ctx, rect, enemy, latestPt, primaryColor, alpha, overlayMode, mapToScreen, withUpright, viewportW, viewportH) {
    const ref = enemy.lastSpottedRef;
    if (!ref || typeof ref.x !== "number" || typeof ref.y !== "number") return;
    const refSp = mapToScreen(ref.x, ref.y, rect);

    // Dotted connector from latest kill site to spotted enemy calibration point
    ctx.save();
    ctx.globalAlpha = alpha * 0.85;
    ctx.strokeStyle = "#fbbf24";
    ctx.lineWidth = 1.4;
    ctx.setLineDash([2, 4]);
    ctx.beginPath();
    ctx.moveTo(latestPt.sp.x, latestPt.sp.y);
    ctx.lineTo(refSp.x, refSp.y);
    ctx.stroke();
    ctx.restore();

    // Calibration diamond + ring
    ctx.save();
    ctx.globalAlpha = alpha * 0.95;
    ctx.strokeStyle = "rgba(15, 23, 42, 0.85)";
    ctx.lineWidth = 2.6;
    ctx.beginPath();
    ctx.arc(refSp.x, refSp.y, 6, 0, Math.PI * 2);
    ctx.stroke();

    ctx.strokeStyle = "#fbbf24";
    ctx.fillStyle = "#ef4444";
    ctx.lineWidth = 1.5;
    ctx.beginPath();
    ctx.arc(refSp.x, refSp.y, 6, 0, Math.PI * 2);
    ctx.stroke();
    ctx.beginPath();
    ctx.arc(refSp.x, refSp.y, 3.2, 0, Math.PI * 2);
    ctx.fill();
    ctx.restore();

    const vehShort = compactVehicleLabel(enemy.currentVehicle);
    const label = overlayMode ? `疑似 · ${vehShort}` : `疑似位置 · ${vehShort}`;
    drawCompactTag(ctx, refSp.x, refSp.y, label, true, alpha * 0.95, overlayMode, withUpright, 10, viewportW, viewportH);
  }

  function drawMockReferenceUnits(ctx, rect, mockObjects, enemies, mapToScreen) {
    if (!Array.isArray(mockObjects) || mockObjects.length === 0) return;
    const spottedRefs = [];
    if (Array.isArray(enemies)) {
      for (const e of enemies) {
        if (e && e.isAlive && e.lastSpottedRef && typeof e.lastSpottedRef.x === "number") {
          spottedRefs.push(e.lastSpottedRef);
        }
      }
    }

    for (const obj of mockObjects) {
      if (!obj || typeof obj.x !== "number" || typeof obj.y !== "number") continue;
      if (obj.role === "enemy") {
        // Avoid drawing an unnamed red dot when it is already represented by a spotted calibration link
        const covered = spottedRefs.some((r) => Math.hypot(r.x - obj.x, r.y - obj.y) < 0.015);
        if (covered) continue;
      }
      const sp = mapToScreen(obj.x, obj.y, rect);
      ctx.save();
      if (obj.role === "enemy") {
        ctx.fillStyle = "rgba(239, 68, 68, 0.85)";
        ctx.strokeStyle = "rgba(254, 202, 202, 0.9)";
        ctx.lineWidth = 1.2;
        ctx.beginPath();
        ctx.arc(sp.x, sp.y, 4.5, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
      } else if (obj.role === "player") {
        ctx.fillStyle = "rgba(250, 204, 21, 0.92)";
        ctx.strokeStyle = "#18181b";
        ctx.lineWidth = 1.2;
        ctx.beginPath();
        ctx.arc(sp.x, sp.y, 5, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
      } else if (obj.role === "ally") {
        ctx.fillStyle = "rgba(59, 130, 246, 0.72)";
        ctx.strokeStyle = "rgba(191, 219, 254, 0.8)";
        ctx.lineWidth = 1;
        ctx.beginPath();
        ctx.arc(sp.x, sp.y, 3.8, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
      }
      ctx.restore();
    }
  }

  function drawHighlightedHistory(ctx, rect, enemy, mapToScreen, withUpright) {
    const chain = Array.isArray(enemy.historyKillChain) ? enemy.historyKillChain : [];
    if (chain.length === 0 && !enemy.lastSpottedRef) return;

    const pts = chain.map((n) => ({
      node: n,
      sp: mapToScreen(n.x, n.y, rect),
    }));

    if (pts.length >= 2) {
      ctx.save();
      ctx.strokeStyle = "rgba(15, 23, 42, 0.75)";
      ctx.lineWidth = 4.0;
      ctx.setLineDash([7, 5]);
      ctx.beginPath();
      ctx.moveTo(pts[0].sp.x, pts[0].sp.y);
      for (let i = 1; i < pts.length; i++) {
        ctx.lineTo(pts[i].sp.x, pts[i].sp.y);
      }
      ctx.stroke();

      ctx.strokeStyle = "rgba(56, 189, 248, 0.96)";
      ctx.lineWidth = 2.2;
      ctx.beginPath();
      ctx.moveTo(pts[0].sp.x, pts[0].sp.y);
      for (let i = 1; i < pts.length; i++) {
        ctx.lineTo(pts[i].sp.x, pts[i].sp.y);
      }
      ctx.stroke();
      ctx.restore();

      for (let i = 1; i < pts.length; i++) {
        drawArrowHead(ctx, pts[i - 1].sp.x, pts[i - 1].sp.y, pts[i].sp.x, pts[i].sp.y, 8, "#38bdf8", 0.98);
      }
    }

    pts.forEach((p, idx) => {
      drawWreckCross(ctx, p.sp.x, p.sp.y, 4.6, "#38bdf8", 0.98, p.node.confidence === "low");
      const seqLabel = `#${idx + 1} ${compactVehicleLabel(p.node.victimVehicle || "")}`;
      if (typeof withUpright === "function") {
        withUpright(ctx, p.sp.x, p.sp.y, (c, tx, ty) => {
          c.save();
          c.font = '600 10px "Microsoft YaHei UI", sans-serif';
          c.fillStyle = "rgba(12, 18, 28, 0.9)";
          const w = c.measureText(seqLabel).width + 8;
          c.fillRect(tx - w / 2, ty + 8, w, 16);
          c.strokeStyle = "rgba(56, 189, 248, 0.85)";
          c.lineWidth = 1;
          c.strokeRect(tx - w / 2, ty + 8, w, 16);
          c.fillStyle = "#bae6fd";
          c.textAlign = "center";
          c.textBaseline = "middle";
          c.fillText(seqLabel, tx, ty + 16);
          c.restore();
        });
      }
    });

    if (enemy.lastSpottedRef && typeof enemy.lastSpottedRef.x === "number") {
      const refSp = mapToScreen(enemy.lastSpottedRef.x, enemy.lastSpottedRef.y, rect);
      ctx.save();
      ctx.strokeStyle = "rgba(251, 191, 36, 0.95)";
      ctx.lineWidth = 1.6;
      ctx.setLineDash([3, 3]);
      ctx.beginPath();
      ctx.arc(refSp.x, refSp.y, 8.5, 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();
    }
  }

  function render(ctx, rect, opts) {
    if (!ctx || !rect || !opts || !opts.enabled || !opts.intelState) {
      return;
    }
    const intel = opts.intelState;
    if (intel.enabled === false) {
      return;
    }

    const mapToScreen = opts.mapToScreen;
    if (typeof mapToScreen !== "function") return;
    const withUpright = opts.withUpright;
    const overlayMode = Boolean(opts.overlayMode);
    const viewportW = opts.viewportW;
    const viewportH = opts.viewportH;
    const wallNowMs = typeof opts.wallNowMs === "number" ? opts.wallNowMs : Date.now();
    const highlightedId = opts.highlightedEnemyId || "";
    const enemies = Array.isArray(intel.enemies) ? intel.enemies : [];

    if (opts.drawMockUnits && intel.mock_active && Array.isArray(intel.mock_objects)) {
      drawMockReferenceUnits(ctx, rect, intel.mock_objects, enemies, mapToScreen);
    }

    for (const enemy of enemies) {
      if (!enemy || !enemy.isAlive) continue;
      const chain = Array.isArray(enemy.killChain) ? enemy.killChain : [];
      if (chain.length === 0) continue;

      const lastNode = chain[chain.length - 1];
      const lastKillMs = Number(lastNode.time_ms || enemy.lastKillTimeMs || 0);
      const elapsedSec = lastKillMs > 0 ? Math.max(0, (wallNowMs - lastKillMs) / 1000) : 0;
      if (elapsedSec > FADE_MAX_SEC) continue;

      let alpha = 0.96;
      if (elapsedSec > FADE_HOLD_SEC) {
        const t = clamp((elapsedSec - FADE_HOLD_SEC) / (FADE_MAX_SEC - FADE_HOLD_SEC), 0, 1);
        alpha = 0.96 * (1 - t);
      }
      if (alpha <= 0.03) continue;

      const isAir = Boolean(enemy.isAirUnit);
      const primaryColor = isAir ? "#fbbf24" : "#ff4d4f";
      const fillRingColor = isAir ? "rgba(251, 191, 36, " : "rgba(255, 77, 79, ";
      const pts = chain.map((n) => ({
        node: n,
        sp: mapToScreen(n.x, n.y, rect),
      }));

      // 1. Expanding uncertainty ring around the most recent kill location (+ gentle inner pulse)
      const latestPt = pts[pts.length - 1];
      const maxExpandNorm = isAir ? 0.14 : 0.105;
      const expandNorm = clamp(0.018 + elapsedSec * (isAir ? 0.003 : 0.0022), 0.018, maxExpandNorm);
      const ringRadiusPx = expandNorm * Math.min(rect.w, rect.h);
      const pulseFrac = (wallNowMs % 2400) / 2400;

      ctx.save();
      ctx.fillStyle = `${fillRingColor}${(0.11 * alpha).toFixed(3)})`;
      ctx.strokeStyle = `${fillRingColor}${(0.62 * alpha).toFixed(3)})`;
      ctx.lineWidth = 1.6;
      ctx.setLineDash([6, 4]);
      ctx.beginPath();
      ctx.arc(latestPt.sp.x, latestPt.sp.y, ringRadiusPx, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();

      // Subtle inner pulse ring
      ctx.setLineDash([]);
      ctx.strokeStyle = `${fillRingColor}${((1 - pulseFrac) * 0.42 * alpha).toFixed(3)})`;
      ctx.lineWidth = 1.2;
      ctx.beginPath();
      ctx.arc(latestPt.sp.x, latestPt.sp.y, Math.max(6, ringRadiusPx * pulseFrac), 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();

      // 2. High-contrast directed dashed kill chain if >= 2 kills in current life
      if (pts.length >= 2) {
        ctx.save();
        ctx.globalAlpha = alpha * 0.92;
        ctx.strokeStyle = "rgba(15, 23, 42, 0.72)";
        ctx.lineWidth = overlayMode ? 3.2 : 3.8;
        ctx.setLineDash([7, 5]);
        ctx.beginPath();
        ctx.moveTo(pts[0].sp.x, pts[0].sp.y);
        for (let i = 1; i < pts.length; i++) {
          ctx.lineTo(pts[i].sp.x, pts[i].sp.y);
        }
        ctx.stroke();

        ctx.strokeStyle = primaryColor;
        ctx.lineWidth = overlayMode ? 1.8 : 2.2;
        ctx.beginPath();
        ctx.moveTo(pts[0].sp.x, pts[0].sp.y);
        for (let i = 1; i < pts.length; i++) {
          ctx.lineTo(pts[i].sp.x, pts[i].sp.y);
        }
        ctx.stroke();
        ctx.restore();

        for (let i = 1; i < pts.length; i++) {
          drawArrowHead(
            ctx,
            pts[i - 1].sp.x,
            pts[i - 1].sp.y,
            pts[i].sp.x,
            pts[i].sp.y,
            overlayMode ? 6.5 : 7.5,
            primaryColor,
            alpha * 0.96
          );
        }
      }

      // 3. Restrained ally wreck cross markers (increasing brightness by recency + seq badge)
      const totalPts = pts.length;
      pts.forEach((p, idx) => {
        const recencyFactor = totalPts <= 1 ? 1.0 : 0.72 + (0.28 * idx) / (totalPts - 1);
        const isLow = p.node.confidence === "low";
        drawWreckCross(
          ctx,
          p.sp.x,
          p.sp.y,
          overlayMode ? 3.8 : 4.5,
          primaryColor,
          alpha * recencyFactor * (isLow ? 0.72 : 1.0),
          isLow
        );
        if (totalPts >= 2) {
          drawSequenceBadge(ctx, p.sp.x, p.sp.y, idx + 1, primaryColor, alpha * recencyFactor, withUpright);
        }
      });

      // 4. Spotted enemy calibration line + label
      if (enemy.lastSpottedRef) {
        drawSpottedCalibration(ctx, rect, enemy, latestPt, primaryColor, alpha, overlayMode, mapToScreen, withUpright, viewportW, viewportH);
      }

      // 5. Air unit icon + compact vehicle/kill pill near latest kill site
      if (isAir) {
        drawAirThreatIcon(ctx, latestPt.sp.x, latestPt.sp.y, alpha, overlayMode, withUpright);
      }
      const kills = enemy.currentLifeKills || chain.length;
      const veh = compactVehicleLabel(enemy.currentVehicle);
      const tagText = isAir
        ? kills > 1
          ? `✈ ${veh} · 空情 ${kills}杀`
          : `✈ ${veh} · 空情`
        : `${veh} · ${kills}杀`;
      drawCompactTag(ctx, latestPt.sp.x, latestPt.sp.y, tagText, isAir, alpha, overlayMode, withUpright, isAir ? 13 : 11, viewportW, viewportH);
    }

    // 6. Optional roster hover/click highlight (main/mobile view)
    if (!overlayMode && highlightedId) {
      const target = enemies.find((e) => e && e.id === highlightedId);
      if (target) {
        drawHighlightedHistory(ctx, rect, target, mapToScreen, withUpright);
      }
    }
  }

  function hasActiveAnimations(intelState, enabled, wallNowMs) {
    if (!enabled || !intelState || intelState.enabled === false) return false;
    const nowMs = typeof wallNowMs === "number" ? wallNowMs : Date.now();
    const enemies = Array.isArray(intelState.enemies) ? intelState.enemies : [];
    for (const e of enemies) {
      if (!e || !e.isAlive || !Array.isArray(e.killChain) || e.killChain.length === 0) continue;
      const last = e.killChain[e.killChain.length - 1];
      const elapsedSec = (nowMs - Number(last.time_ms || e.lastKillTimeMs || 0)) / 1000;
      if (elapsedSec >= 0 && elapsedSec <= FADE_MAX_SEC) {
        return true;
      }
    }
    return false;
  }

  global.WTIntelLayer = {
    render,
    hasActiveAnimations,
  };
})(window);
