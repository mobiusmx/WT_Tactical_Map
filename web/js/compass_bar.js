/* Top Horizontal Compass Bar for V3.0 Overlay Mode (Ground 150-300m Lookahead + Air Climb/Airfield Beacons) */

(function (global) {
  "use strict";

  const CARDINALS = [
    { deg: 0, label: "N", major: true },
    { deg: 45, label: "NE", major: false },
    { deg: 90, label: "E", major: true },
    { deg: 135, label: "SE", major: false },
    { deg: 180, label: "S", major: true },
    { deg: 225, label: "SW", major: false },
    { deg: 270, label: "W", major: true },
    { deg: 315, label: "NW", major: false },
  ];

  function wrapDeg360(deg) {
    return ((deg % 360) + 360) % 360;
  }

  function signedAngleDiffDeg(targetDeg, baseDeg) {
    let d = ((targetDeg - baseDeg + 540) % 360) - 180;
    if (d < -180) d += 360;
    return d;
  }

  function radToCompassDeg(rad) {
    return wrapDeg360((rad * 180) / Math.PI + 90);
  }

  function getMapMetersSize(mapInfo) {
    if (mapInfo && Array.isArray(mapInfo.map_min) && Array.isArray(mapInfo.map_max) && mapInfo.map_min.length >= 2 && mapInfo.map_max.length >= 2) {
      const w = Math.abs(Number(mapInfo.map_max[0]) - Number(mapInfo.map_min[0]));
      const h = Math.abs(Number(mapInfo.map_max[1]) - Number(mapInfo.map_min[1]));
      if (Number.isFinite(w) && w > 100 && Number.isFinite(h) && h > 100) {
        return { w, h };
      }
    }
    if (mapInfo && Array.isArray(mapInfo.grid_size) && mapInfo.grid_size.length >= 2) {
      const w = Math.abs(Number(mapInfo.grid_size[0]));
      const h = Math.abs(Number(mapInfo.grid_size[1]));
      if (Number.isFinite(w) && w > 100 && Number.isFinite(h) && h > 100) {
        return { w, h };
      }
    }
    return { w: 2000, h: 2000 };
  }

  function formatDistMeters(m) {
    if (!Number.isFinite(m) || m < 0) return "";
    if (m >= 10000) return `${(m / 1000).toFixed(1)}km`;
    if (m >= 1500) return `${(m / 1000).toFixed(2)}km`;
    return `${Math.round(m)}m`;
  }

  function isHostileColor(color) {
    if (!color || typeof color !== "string") return false;
    const hex = color.trim().replace("#", "");
    if (hex.length !== 6) return false;
    const r = parseInt(hex.slice(0, 2), 16);
    const g = parseInt(hex.slice(2, 4), 16);
    const b = parseInt(hex.slice(4, 6), 16);
    return (r >= 150 && r > b + 50 && r > g + 35) || (r >= 180 && g <= 145 && b <= 110);
  }

  class WTCompassBar {
    constructor(canvasEl, getSnapshotFn) {
      this.canvas = canvasEl;
      this.ctx = canvasEl ? canvasEl.getContext("2d") : null;
      this.getSnapshot = typeof getSnapshotFn === "function" ? getSnapshotFn : () => null;
      this.enabled = true;
      this.visible = false;
      this.interactivePreview = false;
      this.groundCompassMode = "tape"; // "tape" | "compact_abs"
      this.fovDeg = 120;
      this.smoothHeadingDeg = 0;
      this.hasHeading = false;
      this._rafId = 0;
      this._lastTs = 0;
      this._ccrpState = null;
      this._routeTrackers = {
        primary: { routeSig: "", idx: 0, sx: null, sy: null },
        alternate: { routeSig: "", idx: 0, sx: null, sy: null },
      };
    }

    setCcrpState(st) {
      this._ccrpState = st && typeof st === "object" ? st : null;
    }

    setConfig(opts) {
      if (!opts) return;
      if (typeof opts.enabled === "boolean") this.enabled = opts.enabled;
      if (typeof opts.visible === "boolean") this.visible = opts.visible;
      if (typeof opts.interactivePreview === "boolean") this.interactivePreview = opts.interactivePreview;
      if (typeof opts.fovDeg === "number" && Number.isFinite(opts.fovDeg)) {
        this.fovDeg = Math.max(80, Math.min(160, opts.fovDeg));
      }
      if (opts.groundCompassMode === "compact_abs" || opts.groundCompassMode === "tape") {
        this.groundCompassMode = opts.groundCompassMode;
      }
      this._syncLoop();
    }

    setGroundCompassMode(mode) {
      this.groundCompassMode = mode === "compact_abs" ? "compact_abs" : "tape";
    }

    _bearingToCardinal(deg) {
      const d = wrapDeg360(deg);
      const dirs = ["N", "NE", "E", "SE", "S", "SW", "W", "NW"];
      return dirs[Math.round(d / 45) % 8];
    }

    start() {
      this._syncLoop();
    }

    stop() {
      if (this._rafId) {
        cancelAnimationFrame(this._rafId);
        this._rafId = 0;
      }
    }

    _syncLoop() {
      if (this.enabled && this.visible && this.canvas && this.ctx) {
        if (!this._rafId) {
          this._lastTs = performance.now();
          const tick = (now) => {
            if (!this.enabled || !this.visible) {
              this._rafId = 0;
              return;
            }
            this._drawFrame(now);
            this._rafId = requestAnimationFrame(tick);
          };
          this._rafId = requestAnimationFrame(tick);
        }
      } else {
        this.stop();
      }
    }

    _resolveLookaheadPoint(roleKey, route, playerPos, mapSize, dt) {
      if (!route || !Array.isArray(route.points) || route.points.length < 2 || !playerPos) {
        return null;
      }
      const engine = global.WTTacticalEngine;
      const sampled =
        engine && typeof engine.sampleCurve === "function"
          ? engine.sampleCurve(route.points, 12)
          : route.points;
      if (!Array.isArray(sampled) || sampled.length < 2) return null;

      const cumDist = new Array(sampled.length).fill(0);
      for (let i = 1; i < sampled.length; i++) {
        const dxM = (sampled[i][0] - sampled[i - 1][0]) * mapSize.w;
        const dyM = (sampled[i][1] - sampled[i - 1][1]) * mapSize.h;
        cumDist[i] = cumDist[i - 1] + Math.hypot(dxM, dyM);
      }

      // Project player onto sampled polyline to determine current progress
      let bestIdx = 0;
      let bestDistM = Infinity;
      for (let i = 0; i < sampled.length; i++) {
        const d = Math.hypot((sampled[i][0] - playerPos.x) * mapSize.w, (sampled[i][1] - playerPos.y) * mapSize.h);
        if (d < bestDistM) {
          bestDistM = d;
          bestIdx = i;
        }
      }

      const sig = `${route.id || roleKey}:${sampled.length}:${sampled[0][0].toFixed(3)},${sampled[0][1].toFixed(3)}`;
      const tr = this._routeTrackers[roleKey] || (this._routeTrackers[roleKey] = { routeSig: "", idx: 0, sx: null, sy: null });
      const playerArc = cumDist[bestIdx];

      if (tr.routeSig !== sig) {
        tr.routeSig = sig;
        tr.idx = bestIdx;
        while (tr.idx < sampled.length - 1 && cumDist[tr.idx] - playerArc < 190) {
          tr.idx++;
        }
        tr.sx = sampled[tr.idx][0];
        tr.sy = sampled[tr.idx][1];
      } else {
        if (tr.idx < bestIdx) tr.idx = bestIdx;
        const curNode = sampled[Math.min(tr.idx, sampled.length - 1)];
        const distToCurrentNode = Math.hypot((curNode[0] - playerPos.x) * mapSize.w, (curNode[1] - playerPos.y) * mapSize.h);
        // Smoothly advance to next lookahead node when < 60m from current node
        if (distToCurrentNode < 60 || cumDist[tr.idx] - playerArc < 140) {
          while (tr.idx < sampled.length - 1 && cumDist[tr.idx] - playerArc < 210) {
            tr.idx++;
          }
        }
        // Clamp lookahead within 300m ahead of player along path if possible
        while (tr.idx > bestIdx + 1 && cumDist[tr.idx] - playerArc > 300) {
          tr.idx--;
        }
      }

      const target = sampled[Math.min(tr.idx, sampled.length - 1)];
      if (tr.sx === null || tr.sy === null) {
        tr.sx = target[0];
        tr.sy = target[1];
      } else {
        const k = 1 - Math.exp(-Math.max(0.005, dt) * 8.0);
        tr.sx += (target[0] - tr.sx) * k;
        tr.sy += (target[1] - tr.sy) * k;
      }

      const distM = Math.hypot((tr.sx - playerPos.x) * mapSize.w, (tr.sy - playerPos.y) * mapSize.h);
      const bearingDeg = radToCompassDeg(Math.atan2(tr.sy - playerPos.y, tr.sx - playerPos.x));
      return { bearingDeg, distM };
    }

    _resolveEnemyAirfields(snap, playerPos, mapSize) {
      const tel = snap.telemetry || {};
      let enemyFixed = null;
      let enemyHeli = null;

      if (tel.enemy_airfield_fixed && typeof tel.enemy_airfield_fixed.x === "number" && typeof tel.enemy_airfield_fixed.y === "number") {
        enemyFixed = {
          x: tel.enemy_airfield_fixed.x,
          y: tel.enemy_airfield_fixed.y,
          distM:
            typeof tel.enemy_airfield_fixed.dist_m === "number"
              ? tel.enemy_airfield_fixed.dist_m
              : Math.hypot((tel.enemy_airfield_fixed.x - playerPos.x) * mapSize.w, (tel.enemy_airfield_fixed.y - playerPos.y) * mapSize.h),
        };
      }
      if (tel.enemy_airfield_heli && typeof tel.enemy_airfield_heli.x === "number" && typeof tel.enemy_airfield_heli.y === "number") {
        enemyHeli = {
          x: tel.enemy_airfield_heli.x,
          y: tel.enemy_airfield_heli.y,
          distM:
            typeof tel.enemy_airfield_heli.dist_m === "number"
              ? tel.enemy_airfield_heli.dist_m
              : Math.hypot((tel.enemy_airfield_heli.x - playerPos.x) * mapSize.w, (tel.enemy_airfield_heli.y - playerPos.y) * mapSize.h),
        };
      }

      // Fallback scan from objects only if backend telemetry didn't carry either field
      if (!enemyFixed && !enemyHeli && !("enemy_airfield_fixed" in tel)) {
        const objs = Array.isArray(snap.objects) ? snap.objects : [];
        let bestFixedDist = Infinity;
        let bestHeliDist = Infinity;
        let bestSpawnFixedDist = Infinity;
        let bestSpawnFixed = null;
        let bestSpawnHeliDist = Infinity;
        let bestSpawnHeli = null;

        for (const o of objs) {
          if (!o || !isHostileColor(o.color)) continue;
          const tLow = String(o.type || "").toLowerCase().trim();
          const iLow = String(o.icon || "").toLowerCase().trim();
          if (o.role === "airfield" || tLow === "airfield") {
            const hasSeg =
              typeof o.sx === "number" && typeof o.sy === "number" && typeof o.ex === "number" && typeof o.ey === "number";
            let ax = o.x;
            let ay = o.y;
            if (typeof ax !== "number" || typeof ay !== "number") {
              if (hasSeg) {
                ax = (o.sx + o.ex) / 2;
                ay = (o.sy + o.ey) / 2;
              } else {
                continue;
              }
            }
            const dM = Math.hypot((ax - playerPos.x) * mapSize.w, (ay - playerPos.y) * mapSize.h);
            if (hasSeg) {
              const lenM = Math.hypot((o.ex - o.sx) * mapSize.w, (o.ey - o.sy) * mapSize.h);
              if (lenM >= 400 && dM < bestFixedDist) {
                bestFixedDist = dM;
                enemyFixed = { x: ax, y: ay, distM: dM };
              } else if (lenM < 350 && dM < bestHeliDist) {
                bestHeliDist = dM;
                enemyHeli = { x: ax, y: ay, distM: dM };
              }
            } else if (iLow.includes("heli") || tLow.includes("heli")) {
              if (dM < bestHeliDist) {
                bestHeliDist = dM;
                enemyHeli = { x: ax, y: ay, distM: dM };
              }
            } else if (dM < bestFixedDist) {
              bestFixedDist = dM;
              enemyFixed = { x: ax, y: ay, distM: dM };
            }
          } else if (o.role === "spawn_enemy" || tLow.startsWith("respawn_base")) {
            if (typeof o.x !== "number" || typeof o.y !== "number") continue;
            const dM = Math.hypot((o.x - playerPos.x) * mapSize.w, (o.y - playerPos.y) * mapSize.h);
            if (tLow.includes("heli") || iLow.includes("heli")) {
              if (dM < bestSpawnHeliDist) {
                bestSpawnHeliDist = dM;
                bestSpawnHeli = { x: o.x, y: o.y, distM: dM };
              }
            } else if (/(fighter|bomber|assault|attacker)/.test(`${tLow} ${iLow}`)) {
              if (dM < bestSpawnFixedDist) {
                bestSpawnFixedDist = dM;
                bestSpawnFixed = { x: o.x, y: o.y, distM: dM };
              }
            }
          }
        }
        if (!enemyFixed) enemyFixed = bestSpawnFixed;
        if (!enemyHeli) enemyHeli = bestSpawnHeli;
      }

      const out = [];
      if (enemyFixed) {
        out.push({
          kind: "red-enemy-fixed",
          bearingDeg: radToCompassDeg(Math.atan2(enemyFixed.y - playerPos.y, enemyFixed.x - playerPos.x)),
          distM: enemyFixed.distM,
          tag: "敌固",
          blink: false,
          isAirfield: true,
        });
      }
      if (enemyHeli) {
        out.push({
          kind: "red-enemy-heli",
          bearingDeg: radToCompassDeg(Math.atan2(enemyHeli.y - playerPos.y, enemyHeli.x - playerPos.x)),
          distM: enemyHeli.distM,
          tag: "敌直",
          blink: false,
          isAirfield: true,
        });
      }
      return out;
    }

    _computeAirBeacons(snap, playerPos, mapSize, dt) {
      const beacons = [];
      const routes = Array.isArray(snap.dynamicRoutes) ? snap.dynamicRoutes : [];
      const primary = routes.find((r) => r && r.role === "primary");

      if (primary && Array.isArray(primary.points) && primary.points.length >= 2) {
        const endPt = primary.points[primary.points.length - 1];
        const distM = Math.hypot((endPt[0] - playerPos.x) * mapSize.w, (endPt[1] - playerPos.y) * mapSize.h);
        const bearingDeg = radToCompassDeg(Math.atan2(endPt[1] - playerPos.y, endPt[0] - playerPos.x));
        beacons.push({
          kind: "blue-solid",
          bearingDeg,
          distM,
          tag: "爬升/侧翼",
          blink: false,
        });
      } else {
        // Synthesize climb/flank heading offset ~28 deg from ally->enemy axis
        const objs = Array.isArray(snap.objects) ? snap.objects : [];
        const enemyAir = objs.filter(
          (o) =>
            o &&
            (o.role === "enemy" || o.role === "spawn_enemy") &&
            typeof o.x === "number" &&
            typeof o.y === "number" &&
            !(global.WTTacticalEngine && global.WTTacticalEngine.isBomberUnit(o))
        );
        if (enemyAir.length > 0) {
          let ex = 0;
          let ey = 0;
          for (const e of enemyAir) {
            ex += e.x;
            ey += e.y;
          }
          ex /= enemyAir.length;
          ey /= enemyAir.length;
          const axisAngle = Math.atan2(ey - playerPos.y, ex - playerPos.x) + (28 * Math.PI) / 180;
          beacons.push({
            kind: "blue-solid",
            bearingDeg: radToCompassDeg(axisAngle),
            distM: 2500,
            tag: "侧翼爬升",
            blink: false,
          });
        }
      }

      // Nearest friendly airfield -> Green beacon (prefer backend telemetry, fallback to objects scan)
      const tel = snap.telemetry || {};
      let bestAf = null;
      if (tel.nearest_airfield && typeof tel.nearest_airfield.x === "number" && typeof tel.nearest_airfield.y === "number") {
        bestAf = {
          x: tel.nearest_airfield.x,
          y: tel.nearest_airfield.y,
          distM:
            typeof tel.nearest_airfield.dist_m === "number"
              ? tel.nearest_airfield.dist_m
              : Math.hypot((tel.nearest_airfield.x - playerPos.x) * mapSize.w, (tel.nearest_airfield.y - playerPos.y) * mapSize.h),
        };
      } else {
        const objs = Array.isArray(snap.objects) ? snap.objects : [];
        let bestDist = Infinity;
        for (const o of objs) {
          if (!o || o.role !== "airfield") continue;
          if (isHostileColor(o.color)) continue;
          let ax = o.x;
          let ay = o.y;
          if (typeof ax !== "number" || typeof ay !== "number") {
            if (typeof o.sx === "number" && typeof o.sy === "number" && typeof o.ex === "number" && typeof o.ey === "number") {
              ax = (o.sx + o.ex) / 2;
              ay = (o.sy + o.ey) / 2;
            } else {
              continue;
            }
          }
          const dM = Math.hypot((ax - playerPos.x) * mapSize.w, (ay - playerPos.y) * mapSize.h);
          if (dM < bestDist) {
            bestDist = dM;
            bestAf = { x: ax, y: ay, distM: dM };
          }
        }
      }

      if (bestAf) {
        const fuelLow = Boolean(tel.fuel_low);
        const overheat = Boolean(tel.engine_overheat || tel.overheat_level === "critical");
        const pullup = Boolean(tel.pullup_risk);
        const warnTag = pullup ? "拉起警示" : fuelLow ? "低油返航" : overheat ? "过热返航" : "友军机场";
        beacons.push({
          kind: "green-airfield",
          bearingDeg: radToCompassDeg(Math.atan2(bestAf.y - playerPos.y, bestAf.x - playerPos.x)),
          distM: bestAf.distM,
          tag: warnTag,
          blink: fuelLow || overheat || pullup,
          isAirfield: true,
        });
      }

      // Nearest hostile fixed-wing & heli airfields (red)
      beacons.push(...this._resolveEnemyAirfields(snap, playerPos, mapSize));

      // CAS hotspot beacon when ground danger zones exist
      if (snap.isCASMode && Array.isArray(snap.dangerZones) && snap.dangerZones.length > 0) {
        let topDz = null;
        for (const dz of snap.dangerZones) {
          if (!dz || typeof dz.x !== "number" || typeof dz.y !== "number") continue;
          if (!topDz || (dz.count || 0) > (topDz.count || 0)) {
            topDz = dz;
          }
        }
        if (topDz) {
          const dzDist = Math.hypot((topDz.x - playerPos.x) * mapSize.w, (topDz.y - playerPos.y) * mapSize.h);
          beacons.push({
            kind: "blue-hollow",
            bearingDeg: radToCompassDeg(Math.atan2(topDz.y - playerPos.y, topDz.x - playerPos.x)),
            distM: dzDist,
            tag: `热点×${topDz.count || 2}`,
            blink: false,
          });
        }
      }

      // Bombing target beacon (unified with backend world coordinates & flight HUD)
      const bg = snap.bombingGuidance;
      if (bg && bg.enabled && typeof bg.target_x === "number" && typeof bg.target_y === "number") {
        const bgDist =
          typeof bg.dist_to_target_m === "number" && Number.isFinite(bg.dist_to_target_m)
            ? bg.dist_to_target_m
            : Math.hypot((bg.target_x - playerPos.x) * mapSize.w, (bg.target_y - playerPos.y) * mapSize.h);
        const bgBearing =
          typeof bg.bearing_deg === "number" && Number.isFinite(bg.bearing_deg)
            ? wrapDeg360(bg.bearing_deg)
            : radToCompassDeg(Math.atan2(bg.target_y - playerPos.y, bg.target_x - playerPos.x));
        const inGreen = this._ccrpState ? Boolean(this._ccrpState.inGreen) : Boolean(bg.in_release_window);
        beacons.push({
          kind: inGreen ? "green-airfield" : "blue-solid",
          bearingDeg: bgBearing,
          distM: bgDist,
          tag: bg.target_source_tag || "轰炸目标",
          blink: inGreen,
        });
      }

      return beacons;
    }

    _collectBeacons(snap, dt) {
      if (!snap || snap.status !== "active" || !snap.playerPos) {
        if (this.interactivePreview) {
          return [
            { kind: "blue-solid", bearingDeg: 18, distM: 215, tag: "主推", blink: false },
            { kind: "blue-hollow", bearingDeg: 332, distM: 248, tag: "侧翼", blink: false },
            { kind: "green-airfield", bearingDeg: 195, distM: 4200, tag: "机场", blink: false },
          ];
        }
        return [];
      }

      const pos = snap.renderPlayer || snap.playerPos;
      const mapSize = getMapMetersSize(snap.mapInfo);

      if (snap.airModeActive || snap.subMode === "air" || snap.subMode === "heli") {
        return this._computeAirBeacons(snap, pos, mapSize, dt);
      }

      const beacons = [];
      const routes = Array.isArray(snap.dynamicRoutes) ? snap.dynamicRoutes : [];
      const primary = routes.find((r) => r && r.role === "primary");
      const alternate = routes.find((r) => r && r.role === "alternate");

      if (alternate) {
        const altInfo = this._resolveLookaheadPoint("alternate", alternate, pos, mapSize, dt);
        if (altInfo) {
          beacons.push({
            kind: "blue-hollow",
            bearingDeg: altInfo.bearingDeg,
            distM: altInfo.distM,
            tag: "侧翼",
            blink: false,
          });
        }
      }
      if (primary) {
        const priInfo = this._resolveLookaheadPoint("primary", primary, pos, mapSize, dt);
        if (priInfo) {
          beacons.push({
            kind: "blue-solid",
            bearingDeg: priInfo.bearingDeg,
            distM: priInfo.distM,
            tag: "主推",
            blink: false,
          });
        }
      }
      beacons.push(...this._resolveEnemyAirfields(snap, pos, mapSize));
      return beacons;
    }

    _drawMiniFixedWingIcon(ctx, x, y) {
      ctx.save();
      ctx.translate(x, y);
      ctx.fillStyle = "#ef4444";
      ctx.strokeStyle = "#fecaca";
      ctx.lineWidth = 1.0;
      ctx.beginPath();
      ctx.moveTo(0, -6);
      ctx.lineTo(1.6, -1.8);
      ctx.lineTo(6.2, 1.2);
      ctx.lineTo(6.2, 2.7);
      ctx.lineTo(1.5, 1.3);
      ctx.lineTo(1.3, 4.3);
      ctx.lineTo(3.2, 5.5);
      ctx.lineTo(3.2, 6.4);
      ctx.lineTo(0, 5.4);
      ctx.lineTo(-3.2, 6.4);
      ctx.lineTo(-3.2, 5.5);
      ctx.lineTo(-1.3, 4.3);
      ctx.lineTo(-1.5, 1.3);
      ctx.lineTo(-6.2, 2.7);
      ctx.lineTo(-6.2, 1.2);
      ctx.lineTo(-1.6, -1.8);
      ctx.closePath();
      ctx.fill();
      ctx.stroke();
      ctx.restore();
    }

    _drawMiniHeliIcon(ctx, x, y) {
      ctx.save();
      ctx.translate(x, y);
      ctx.strokeStyle = "#fecaca";
      ctx.fillStyle = "#ef4444";
      ctx.lineWidth = 1.25;
      // Main rotor blades
      ctx.beginPath();
      ctx.moveTo(-6.2, -3.5);
      ctx.lineTo(6.2, -3.5);
      ctx.moveTo(0, -3.5);
      ctx.lineTo(0, -1.5);
      ctx.stroke();
      // Fuselage pod + tail boom
      ctx.beginPath();
      ctx.ellipse(0, 1.2, 3.2, 2.6, 0, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();
      ctx.beginPath();
      ctx.moveTo(0, 3.8);
      ctx.lineTo(0, 6.2);
      ctx.moveTo(-2.0, 5.8);
      ctx.lineTo(2.0, 5.8);
      ctx.stroke();
      ctx.restore();
    }

    _drawFrame(now) {
      const canvas = this.canvas;
      const ctx = this.ctx;
      if (!canvas || !ctx) return;

      const dpr = Math.min(2, window.devicePixelRatio || 1);
      const cssW = canvas.clientWidth || 560;
      const cssH = canvas.clientHeight || 56;
      const needW = Math.round(cssW * dpr);
      const needH = Math.round(cssH * dpr);
      if (canvas.width !== needW || canvas.height !== needH) {
        canvas.width = needW;
        canvas.height = needH;
      }

      const dt = this._lastTs ? Math.min(0.1, Math.max(0.001, (now - this._lastTs) / 1000)) : 0.016;
      this._lastTs = now;

      const snap = this.getSnapshot();
      let targetHeading = 0;
      if (snap && snap.status === "active") {
        if (typeof snap.headingRad === "number" && Number.isFinite(snap.headingRad)) {
          targetHeading = radToCompassDeg(snap.headingRad);
        } else if (typeof snap.headingDeg === "number" && Number.isFinite(snap.headingDeg)) {
          targetHeading = wrapDeg360(snap.headingDeg);
        }
      } else if (this.interactivePreview) {
        targetHeading = 12;
      }

      if (!this.hasHeading) {
        this.smoothHeadingDeg = targetHeading;
        this.hasHeading = true;
      } else {
        const diff = signedAngleDiffDeg(targetHeading, this.smoothHeadingDeg);
        const k = 1 - Math.exp(-dt * 14);
        this.smoothHeadingDeg = wrapDeg360(this.smoothHeadingDeg + diff * k);
      }

      ctx.save();
      ctx.setTransform(dpr, 0, 0, dpr, 0, 0);
      ctx.clearRect(0, 0, cssW, cssH);

      const padX = 28;
      const trackW = Math.max(120, cssW - padX * 2);
      const centerX = cssW / 2;
      const halfFov = this.fovDeg / 2;
      const pxPerDeg = trackW / this.fovDeg;

      // Sleek rounded semi-transparent tactical backdrop strip (per-pixel alpha)
      ctx.fillStyle = "rgba(12, 16, 22, 0.78)";
      ctx.beginPath();
      ctx.roundRect(4, 2, cssW - 8, cssH - 4, 8);
      ctx.fill();
      ctx.strokeStyle = "rgba(148, 163, 184, 0.30)";
      ctx.lineWidth = 1;
      ctx.stroke();

      const isGroundActive = Boolean(
        snap &&
          snap.status === "active" &&
          !snap.airModeActive &&
          snap.subMode !== "air" &&
          snap.subMode !== "heli"
      );
      const beacons = this._collectBeacons(snap, dt);

      if (isGroundActive && this.groundCompassMode === "compact_abs") {
        const hdgNorm = Math.round(this.smoothHeadingDeg) % 360;
        const hdgCard = this._bearingToCardinal(hdgNorm);
        const parts = [
          {
            text: `车体 ${hdgCard} ${String(hdgNorm).padStart(3, "0")}°`,
            color: "#fde68a",
          },
        ];
        for (const b of beacons) {
          if (!b) continue;
          const bDeg = Math.round(wrapDeg360(b.bearingDeg)) % 360;
          const bCard = this._bearingToCardinal(bDeg);
          const distStr = formatDistMeters(b.distM);
          const col =
            b.kind === "red-enemy-fixed" || b.kind === "red-enemy-heli"
              ? "#fca5a5"
              : b.kind === "green-airfield"
                ? "#86efac"
                : b.kind === "blue-hollow"
                  ? "#bae6fd"
                  : "#7dd3fc";
          parts.push({
            text: `${b.tag || "目标"} ${bCard} ${String(bDeg).padStart(3, "0")}°${distStr ? " " + distStr : ""}`,
            color: col,
          });
        }

        ctx.font = "700 11.5px 'JetBrains Mono', 'Microsoft YaHei UI', monospace";
        ctx.textBaseline = "middle";
        const sep = "  |  ";
        const fullText = parts.map((p) => p.text).join(sep);
        const totalW = ctx.measureText(fullText).width;
        let curX = Math.max(16, (cssW - totalW) / 2);
        const midY = cssH / 2;

        ctx.save();
        ctx.beginPath();
        ctx.rect(10, 4, cssW - 20, cssH - 8);
        ctx.clip();
        ctx.textAlign = "left";
        for (let i = 0; i < parts.length; i++) {
          if (i > 0) {
            ctx.fillStyle = "rgba(148, 163, 184, 0.55)";
            ctx.fillText(sep, curX, midY);
            curX += ctx.measureText(sep).width;
          }
          ctx.fillStyle = parts[i].color;
          ctx.fillText(parts[i].text, curX, midY);
          curX += ctx.measureText(parts[i].text).width;
        }
        ctx.restore();
        ctx.restore();
        return;
      }

      if (isGroundActive) {
        ctx.font = "700 9.5px 'Microsoft YaHei UI', sans-serif";
        ctx.fillStyle = "rgba(250, 204, 21, 0.85)";
        ctx.textAlign = "left";
        ctx.textBaseline = "middle";
        ctx.fillText("车体", 12, 12);
      }

      // Clip ticks inside track
      ctx.save();
      ctx.beginPath();
      ctx.rect(padX - 6, 4, trackW + 12, cssH - 8);
      ctx.clip();

      const baselineY = 23;
      const startDeg = Math.floor((this.smoothHeadingDeg - halfFov - 5) / 5) * 5;
      const endDeg = Math.ceil((this.smoothHeadingDeg + halfFov + 5) / 5) * 5;

      ctx.textAlign = "center";
      ctx.textBaseline = "middle";

      for (let d = startDeg; d <= endDeg; d += 5) {
        const normD = wrapDeg360(d);
        const delta = d - this.smoothHeadingDeg;
        const x = centerX + delta * pxPerDeg;
        if (x < padX - 4 || x > cssW - padX + 4) continue;

        const is45 = normD % 45 === 0;
        const is15 = normD % 15 === 0;

        ctx.strokeStyle = is45
          ? "rgba(241, 245, 249, 0.88)"
          : is15
            ? "rgba(203, 213, 225, 0.56)"
            : "rgba(148, 163, 184, 0.32)";
        ctx.lineWidth = is45 ? 1.6 : 1;
        const tickH = is45 ? 8 : is15 ? 5.5 : 3.5;

        ctx.beginPath();
        ctx.moveTo(x, baselineY - tickH);
        ctx.lineTo(x, baselineY);
        ctx.stroke();

        if (is45) {
          const card = CARDINALS.find((c) => c.deg === normD);
          if (card) {
            ctx.font = card.major ? "700 12px 'Host Grotesk', 'Microsoft YaHei UI', sans-serif" : "600 10px 'Host Grotesk', sans-serif";
            ctx.fillStyle = card.deg === 0 ? "#f59e0b" : card.major ? "#f8fafc" : "#cbd5e1";
            ctx.fillText(card.label, x, 11);
          }
        } else if (is15) {
          ctx.font = "500 9px 'JetBrains Mono', Consolas, monospace";
          ctx.fillStyle = "rgba(148, 163, 184, 0.72)";
          ctx.fillText(String(normD), x, 11);
        }
      }
      ctx.restore();

      // Center lubber triangle & heading readout
      ctx.fillStyle = "#f59e0b";
      ctx.beginPath();
      ctx.moveTo(centerX, baselineY + 1);
      ctx.lineTo(centerX - 4.5, baselineY + 7);
      ctx.lineTo(centerX + 4.5, baselineY + 7);
      ctx.closePath();
      ctx.fill();

      const hdgNumStr = `${String(Math.round(this.smoothHeadingDeg) % 360).padStart(3, "0")}°`;
      const hdgText = isGroundActive ? `车体 ${hdgNumStr}` : hdgNumStr;
      ctx.font = "700 11px 'JetBrains Mono', Consolas, monospace";
      ctx.fillStyle = "#fde68a";
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText(hdgText, centerX, baselineY + 16);

      // Navigation Beacons (stagger vertically when airfield markers are within <6 deg)
      const afMeta = beacons
        .filter((b) => b && b.isAirfield)
        .map((b) => {
          const diff = signedAngleDiffDeg(b.bearingDeg, this.smoothHeadingDeg);
          return { b, diff, clamped: diff < -halfFov ? -1 : diff > halfFov ? 1 : 0, lane: 0 };
        })
        .sort((a, c) => a.diff - c.diff);
      for (let i = 1; i < afMeta.length; i++) {
        const prev = afMeta[i - 1];
        const cur = afMeta[i];
        const nearAngle = Math.abs(cur.diff - prev.diff) < 6.0;
        const sameEdge = cur.clamped !== 0 && cur.clamped === prev.clamped;
        if (nearAngle || sameEdge) {
          cur.lane = prev.lane === 0 ? 1 : 0;
        }
      }
      const laneByBeacon = new Map(afMeta.map((m) => [m.b, m.lane]));

      for (const b of beacons) {
        const diff = signedAngleDiffDeg(b.bearingDeg, this.smoothHeadingDeg);
        const clampedLeft = diff < -halfFov;
        const clampedRight = diff > halfFov;
        const rawX = centerX + diff * pxPerDeg;
        const bx = clampedLeft ? padX + 4 : clampedRight ? cssW - padX - 4 : rawX;
        const lane = laneByBeacon.get(b) || 0;
        const by = baselineY + (lane === 1 ? 19 : 9);

        let alpha = 1.0;
        if (b.blink) {
          alpha = 0.35 + 0.65 * (0.5 + 0.5 * Math.sin(now * 0.014));
        }

        ctx.save();
        ctx.globalAlpha = alpha;

        const isGreen = b.kind === "green-airfield";
        const isRedFixed = b.kind === "red-enemy-fixed";
        const isRedHeli = b.kind === "red-enemy-heli";
        const isRed = isRedFixed || isRedHeli;
        const isHollow = b.kind === "blue-hollow";
        const strokeColor = isGreen ? "#22c55e" : isRed ? "#ef4444" : isHollow ? "#7dd3fc" : "#38bdf8";
        const fillColor = isGreen ? "#22c55e" : isRed ? "#ef4444" : "#38bdf8";

        if (b.blink && isGreen) {
          ctx.shadowColor = "rgba(239, 68, 68, 0.9)";
          ctx.shadowBlur = 10;
        } else {
          ctx.shadowColor = isGreen
            ? "rgba(34, 197, 94, 0.55)"
            : isRed
              ? "rgba(239, 68, 68, 0.60)"
              : "rgba(56, 189, 248, 0.55)";
          ctx.shadowBlur = 6;
        }

        if (isRedFixed) {
          this._drawMiniFixedWingIcon(ctx, bx, by);
        } else if (isRedHeli) {
          this._drawMiniHeliIcon(ctx, bx, by);
        } else {
          // Diamond marker
          const r = 5.5;
          ctx.beginPath();
          ctx.moveTo(bx, by - r);
          ctx.lineTo(bx + r, by);
          ctx.lineTo(bx, by + r);
          ctx.lineTo(bx - r, by);
          ctx.closePath();

          if (isHollow) {
            ctx.fillStyle = "rgba(12, 16, 22, 0.85)";
            ctx.fill();
            ctx.lineWidth = 2;
            ctx.strokeStyle = strokeColor;
            ctx.stroke();
          } else {
            ctx.fillStyle = fillColor;
            ctx.fill();
            ctx.lineWidth = 1.2;
            ctx.strokeStyle = "#f8fafc";
            ctx.stroke();
          }
        }

        // Edge clamp arrows + distance readout
        const distLabel = formatDistMeters(b.distM);
        let label = distLabel;
        if (isRed) {
          label = clampedLeft ? `◀ ${b.tag} ${distLabel}` : clampedRight ? `${b.tag} ${distLabel} ▶` : `${b.tag} ${distLabel}`;
        } else {
          label = clampedLeft
            ? `◀ ${distLabel}`
            : clampedRight
              ? `${distLabel} ▶`
              : b.blink
                ? `${b.tag} ${distLabel}`
                : distLabel;
        }

        ctx.shadowBlur = 0;
        ctx.font = "700 10px 'JetBrains Mono', Consolas, monospace";
        ctx.fillStyle = b.blink || isRed ? "#fca5a5" : isGreen ? "#86efac" : isHollow ? "#bae6fd" : "#e0f2fe";
        ctx.textAlign = clampedLeft ? "left" : clampedRight ? "right" : "center";
        ctx.textBaseline = "middle";
        const textX = clampedLeft ? bx + 9 : clampedRight ? bx - 9 : bx;
        const textY = clampedLeft || clampedRight || lane === 1 ? by + (lane === 1 && !clampedLeft && !clampedRight ? 11 : 0) : by + 13;
        ctx.fillText(label, textX, textY);

        ctx.restore();
      }

      ctx.restore();
    }
  }

  global.WTCompassBar = WTCompassBar;
})(window);
