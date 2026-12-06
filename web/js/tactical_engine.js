/* Pure-rule v2.0 tactical computation engine (zero AI):
 * - Catmull-Rom smooth curve interpolation
 * - Multi-wreck overlapping yellow high-danger zones
 * - Time-smoothed dynamic frontline band
 * - 3-tier dynamic route recommendation (conservative / balanced / aggressive)
 */

(function (global) {
  "use strict";

  function clamp(v, min, max) {
    return Math.max(min, Math.min(max, v));
  }

  /**
   * Catmull-Rom spline sampler for smooth flank curves.
   */
  function sampleCurve(points, segsPerSpan) {
    if (!Array.isArray(points) || points.length < 2) return points || [];
    if (points.length === 2) return points;
    const segs = Math.max(4, segsPerSpan || 10);
    const out = [];
    for (let i = 0; i < points.length - 1; i++) {
      const p0 = points[Math.max(0, i - 1)];
      const p1 = points[i];
      const p2 = points[i + 1];
      const p3 = points[Math.min(points.length - 1, i + 2)];
      const steps = i === points.length - 2 ? segs : segs - 1;
      for (let s = 0; s <= steps; s++) {
        const t = s / segs;
        const t2 = t * t;
        const t3 = t2 * t;
        const x =
          0.5 *
          (2 * p1[0] +
            (-p0[0] + p2[0]) * t +
            (2 * p0[0] - 5 * p1[0] + 4 * p2[0] - p3[0]) * t2 +
            (-p0[0] + 3 * p1[0] - 3 * p2[0] + p3[0]) * t3);
        const y =
          0.5 *
          (2 * p1[1] +
            (-p0[1] + p2[1]) * t +
            (2 * p0[1] - 5 * p1[1] + 4 * p2[1] - p3[1]) * t2 +
            (-p0[1] + 3 * p1[1] - 3 * p2[1] + p3[1]) * t3);
        out.push([clamp(x, 0, 1), clamp(y, 0, 1)]);
      }
    }
    return out;
  }

  function mapMetersSize(mapInfo) {
    if (mapInfo && Array.isArray(mapInfo.map_min) && Array.isArray(mapInfo.map_max)) {
      const w = Math.abs(Number(mapInfo.map_max[0]) - Number(mapInfo.map_min[0]));
      const h = Math.abs(Number(mapInfo.map_max[1]) - Number(mapInfo.map_min[1]));
      if (w > 0 && h > 0) return { w, h };
    }
    return { w: 2048, h: 2048 };
  }

  /**
   * Smooth time-based fade curve for danger zones (default 120s total TTL).
   * Holds clear in the first 40% (1.0 -> 0.92), then eases out smoothly to 0.
   */
  function computeDangerFade(ageMs, ttlMs) {
    const ttl = Math.max(1000, Number(ttlMs) || 120000);
    const progress = clamp((Number(ageMs) || 0) / ttl, 0, 1);
    if (progress >= 1) return 0;
    if (progress <= 0.4) {
      return 1 - progress * 0.2;
    }
    const t = (progress - 0.4) / 0.6;
    return 0.92 * Math.pow(1 - t, 1.5);
  }

  function sampleLensPoints(x1, y1, x2, y2, rNorm, steps = 8) {
    const d = Math.hypot(x2 - x1, y2 - y1);
    const pts = [];
    if (d <= 1e-5) {
      for (let i = 0; i < 12; i++) {
        const a = (i / 12) * Math.PI * 2;
        pts.push([x1 + Math.cos(a) * rNorm, y1 + Math.sin(a) * rNorm]);
      }
      return pts;
    }
    if (d >= rNorm * 1.995) return pts;
    const theta = Math.atan2(y2 - y1, x2 - x1);
    const halfAngle = Math.acos(clamp(d / (2 * rNorm), -1, 1));
    for (let i = 0; i <= steps; i++) {
      const a = theta - halfAngle + (2 * halfAngle * i) / steps;
      pts.push([x1 + Math.cos(a) * rNorm, y1 + Math.sin(a) * rNorm]);
    }
    for (let i = 0; i <= steps; i++) {
      const a = theta + Math.PI - halfAngle + (2 * halfAngle * i) / steps;
      pts.push([x2 + Math.cos(a) * rNorm, y2 + Math.sin(a) * rNorm]);
    }
    return pts;
  }

  function computeConvexHull(points) {
    if (!Array.isArray(points) || points.length < 3) return [];
    const sorted = points
      .slice()
      .sort((a, b) => (a[0] !== b[0] ? a[0] - b[0] : a[1] - b[1]));
    const cross = (o, a, b) => (a[0] - o[0]) * (b[1] - o[1]) - (a[1] - o[1]) * (b[0] - o[0]);
    const lower = [];
    for (const p of sorted) {
      while (lower.length >= 2 && cross(lower[lower.length - 2], lower[lower.length - 1], p) <= 0) {
        lower.pop();
      }
      lower.push(p);
    }
    const upper = [];
    for (let i = sorted.length - 1; i >= 0; i--) {
      const p = sorted[i];
      while (upper.length >= 2 && cross(upper[upper.length - 2], upper[upper.length - 1], p) <= 0) {
        upper.pop();
      }
      upper.push(p);
    }
    lower.pop();
    upper.pop();
    return lower.concat(upper);
  }

  /**
   * Detect danger zones from wrecks in two modes:
   * - "intersect" (default): draw circles of adapted radius around wrecks, extract overlapping
   *   lens intersections, and cluster-merge adjacent/shared intersections into unified zones.
   * - "circle": original large-circle connected-component cluster danger zones (capped <= 150m).
   */
  function computeDangerZones(wrecks, mapInfo, radiusM, nowMs, options) {
    const now = nowMs || Date.now();
    const rawMode = options && options.mode;
    const mode = rawMode === "circle" || rawMode === "cluster" ? "circle" : "intersect";
    const ttlMs = clamp(Number(options && options.ttlMs) || 120000, 20000, 300000);
    const rMeters = clamp(Number(radiusM) || 90, 30, 250);
    const { w } = mapMetersSize(mapInfo);
    const largeMapScale = w > 2000 ? clamp(1 + ((w - 2000) / 2200) * 0.85, 1.0, 2.0) : 1.0;
    const effectiveRMeters = rMeters * largeMapScale;
    const rNorm = clamp(effectiveRMeters / w, 0.028, 0.15);

    const valid = (wrecks || []).filter(
      (wk) =>
        wk &&
        typeof wk.x === "number" &&
        typeof wk.y === "number" &&
        typeof wk.ts === "number" &&
        now - wk.ts >= 0 &&
        now - wk.ts <= ttlMs
    );
    if (valid.length < 2) return [];

    const zones = [];

    if (mode === "intersect") {
      const overlapEdge = rNorm * 1.98;
      const allPairs = [];
      for (let i = 0; i < valid.length; i++) {
        for (let j = i + 1; j < valid.length; j++) {
          const a = valid[i];
          const b = valid[j];
          if (Math.hypot(a.x - b.x, a.y - b.y) < overlapEdge) {
            allPairs.push({
              i,
              j,
              x1: a.x,
              y1: a.y,
              x2: b.x,
              y2: b.y,
              mx: (a.x + b.x) * 0.5,
              my: (a.y + b.y) * 0.5,
              rNorm,
              latestTs: Math.max(a.ts, b.ts),
            });
          }
        }
      }
      if (allPairs.length === 0) return [];

      const mergeDist = Math.max(rNorm * 1.65, clamp(135 / w, 0.042, 0.12));
      const visitedPairs = new Array(allPairs.length).fill(false);

      for (let pi = 0; pi < allPairs.length; pi++) {
        if (visitedPairs[pi]) continue;
        const queue = [pi];
        visitedPairs[pi] = true;
        const groupPairs = [];

        while (queue.length > 0) {
          const curIdx = queue.shift();
          const p = allPairs[curIdx];
          groupPairs.push(p);
          for (let pj = 0; pj < allPairs.length; pj++) {
            if (visitedPairs[pj]) continue;
            const q = allPairs[pj];
            const sharesWreck = p.i === q.i || p.i === q.j || p.j === q.i || p.j === q.j;
            const nearMid = Math.hypot(p.mx - q.mx, p.my - q.my) <= mergeDist;
            if (sharesWreck || nearMid) {
              visitedPairs[pj] = true;
              queue.push(pj);
            }
          }
        }

        const memberSet = new Set();
        let hasSelf = false;
        let latestTs = 0;
        let sx = 0;
        let sy = 0;
        for (const pr of groupPairs) {
          memberSet.add(pr.i);
          memberSet.add(pr.j);
          if (valid[pr.i].isSelf || valid[pr.j].isSelf) hasSelf = true;
          if (pr.latestTs > latestTs) latestTs = pr.latestTs;
          sx += pr.mx;
          sy += pr.my;
        }
        const alpha = computeDangerFade(now - latestTs, ttlMs);
        if (alpha <= 0.01) continue;

        const cx = sx / groupPairs.length;
        const cy = sy / groupPairs.length;
        let maxMidDist = 0;
        for (const pr of groupPairs) {
          const dMid = Math.hypot(pr.mx - cx, pr.my - cy);
          if (dMid > maxMidDist) maxMidDist = dMid;
        }

        let hull = null;
        if (groupPairs.length >= 2) {
          const allPts = [];
          for (const pr of groupPairs) {
            const pts = sampleLensPoints(pr.x1, pr.y1, pr.x2, pr.y2, pr.rNorm, 8);
            for (const pt of pts) allPts.push(pt);
          }
          const h = computeConvexHull(allPts);
          if (h.length >= 3) hull = h;
        }

        zones.push({
          mode: "intersect",
          x: cx,
          y: cy,
          radiusNorm: clamp(maxMidDist + rNorm * 0.55, rNorm * 0.45, 0.18),
          rNorm,
          count: memberSet.size,
          hasSelf,
          latestTs,
          ttlMs,
          alpha,
          pairs: groupPairs,
          hull,
        });
      }
      return zones;
    }

    // Mode 2 ("circle"): original large-circle connected-component clusters (strictly capped <= 150m)
    const maxCircleMeters = clamp(Math.max(135, rMeters * 1.45), 130, 150);
    const maxCircleNorm = clamp(maxCircleMeters / w, 0.032, 0.105);
    const overlapDist = Math.min(rNorm * 2.0, maxCircleNorm * 1.6);
    const visited = new Array(valid.length).fill(false);

    for (let i = 0; i < valid.length; i++) {
      if (visited[i]) continue;
      const seed = valid[i];
      const queue = [i];
      visited[i] = true;
      const cluster = [];
      while (queue.length > 0) {
        const idx = queue.shift();
        cluster.push(valid[idx]);
        for (let j = 0; j < valid.length; j++) {
          if (visited[j]) continue;
          if (
            Math.hypot(valid[idx].x - valid[j].x, valid[idx].y - valid[j].y) <= overlapDist &&
            Math.hypot(valid[j].x - seed.x, valid[j].y - seed.y) <= maxCircleNorm * 1.35
          ) {
            visited[j] = true;
            queue.push(j);
          }
        }
      }
      if (cluster.length < 2) continue;

      let sx = 0;
      let sy = 0;
      let hasSelf = false;
      let latestTs = 0;
      for (const c of cluster) {
        sx += c.x;
        sy += c.y;
        if (c.isSelf) hasSelf = true;
        if (c.ts > latestTs) latestTs = c.ts;
      }
      const alpha = computeDangerFade(now - latestTs, ttlMs);
      if (alpha <= 0.01) continue;

      const cx = sx / cluster.length;
      const cy = sy / cluster.length;
      const minR = Math.min(rNorm, maxCircleNorm);
      let maxR = minR;
      for (const c of cluster) {
        maxR = Math.max(maxR, Math.hypot(c.x - cx, c.y - cy) + minR * 0.72);
      }
      zones.push({
        mode: "circle",
        x: cx,
        y: cy,
        radiusNorm: clamp(maxR, minR, maxCircleNorm),
        count: cluster.length,
        hasSelf,
        latestTs,
        ttlMs,
        alpha,
      });
    }
    return zones;
  }

  function parseHexOrRgb(color) {
    if (!color) return null;
    if (Array.isArray(color) && color.length >= 3) {
      return [Number(color[0]) || 0, Number(color[1]) || 0, Number(color[2]) || 0];
    }
    if (typeof color !== "string") return null;
    const h = color.trim().replace("#", "");
    if (h.length !== 6) return null;
    const r = parseInt(h.slice(0, 2), 16);
    const g = parseInt(h.slice(2, 4), 16);
    const b = parseInt(h.slice(4, 6), 16);
    if (Number.isNaN(r) || Number.isNaN(g) || Number.isNaN(b)) return null;
    return [r, g, b];
  }

  function isHostileHex(color) {
    const rgb = parseHexOrRgb(color);
    if (!rgb) return false;
    const [r, g, b] = rgb;
    return r >= 150 && r > b + 50 && r > g + 35;
  }

  function isFriendlyCapHex(color) {
    if (isHostileHex(color)) return false;
    const rgb = parseHexOrRgb(color);
    if (!rgb) return false;
    const [r, g, b] = rgb;
    return (b >= 135 && b > r + 25) || (g >= 145 && b >= 145 && r < 110);
  }

  function isAirOrNonGroundSpawn(o) {
    if (!o) return false;
    const s = `${o.type || ""} ${o.icon || ""}`.toLowerCase();
    return /fighter|bomber|assault|heli|airfield|aircraft|plane|jet|uav|drone|ship|boat|naval/.test(s);
  }

  /**
   * Extract ground spawns with whitelist preference (respawn_base_tank) and
   * spatial outlier rejection against capture zones / allies so large airfields
   * on big maps (e.g. Eastern Europe) never warp the ground advance axis.
   */
  function extractGroundSpawns(objects, caps, allies, player) {
    const rawAlly = [];
    const rawEnemy = [];
    for (const o of objects || []) {
      if (!o || typeof o.x !== "number" || typeof o.y !== "number") continue;
      if (isAirUnit(o) || isAirOrNonGroundSpawn(o)) continue;
      if (o.role === "spawn_ally") rawAlly.push(o);
      else if (o.role === "spawn_enemy") rawEnemy.push(o);
    }

    const refPts =
      caps && caps.length > 0
        ? caps
        : allies && allies.length > 0
          ? allies
          : player
            ? [player]
            : [];

    let refC = null;
    let maxDist = Infinity;
    if (refPts.length > 0) {
      refC = {
        x: refPts.reduce((s, p) => s + p.x, 0) / refPts.length,
        y: refPts.reduce((s, p) => s + p.y, 0) / refPts.length,
      };
      let refSpread = 0.2;
      if (refPts.length >= 2) {
        let mx = 0;
        for (let i = 0; i < refPts.length; i++) {
          for (let j = i + 1; j < refPts.length; j++) {
            const d = Math.hypot(refPts[i].x - refPts[j].x, refPts[i].y - refPts[j].y);
            if (d > mx) mx = d;
          }
        }
        refSpread = Math.max(0.12, mx);
      }
      maxDist = Math.max(0.28, refSpread * 2.3);
    }

    const filterSide = (arr) => {
      if (arr.length === 0) return [];
      let list = arr;
      if (list.some((o) => String(o.type || "").toLowerCase().includes("tank"))) {
        list = list.filter((o) => String(o.type || "").toLowerCase().includes("tank"));
      }
      if (list.length >= 2 && refC) {
        const near = list.filter((o) => Math.hypot(o.x - refC.x, o.y - refC.y) <= maxDist);
        if (near.length > 0) {
          list = near;
        } else {
          let best = list[0];
          let bestD = Infinity;
          for (const o of list) {
            const d = Math.hypot(o.x - refC.x, o.y - refC.y);
            if (d < bestD) {
              bestD = d;
              best = o;
            }
          }
          list = [best];
        }
      }
      return list;
    };

    return {
      allySpawns: filterSide(rawAlly),
      enemySpawns: filterSide(rawEnemy),
    };
  }

  function isDroneVehicle(vehicleType, obj) {
    if (obj && typeof obj === "object" && obj.is_uav === true) {
      return true;
    }
    const parts = [vehicleType];
    if (obj && typeof obj === "object") {
      parts.push(obj.type, obj.icon, obj.name, obj.shortName);
    }
    const text = parts
      .filter((v) => v !== undefined && v !== null && v !== "")
      .join(" ")
      .toLowerCase();
    if (!text) return false;
    return /(uav|ucav|drone|recon_micro|micro_uav|scout_uav|mq[_-]?1|mq[_-]?9|predator|(?:uav|ucav|drone)[_-]?reaper|reaper[_-]?(?:uav|ucav|drone)|orion|wing[_-]?loong|wingloong|forpost|lancet|switchblade|bayraktar|tb2|hermes|korsar|granat|orlan)/.test(
      text
    );
  }

  /**
   * Detect scout/attack drone flight from ground-mode kinematics:
   * - speedKmh >= 115 (ground tanks never sustain 115+ km/h)
   * - sustained >= 29 m/s (~105 km/h) map velocity
   */
  function isKinematicDroneFlight(opts) {
    if (!opts || opts.airModeActive || !opts.wasGroundPlayer) return false;
    const speedKmh = Number(opts.speedKmh) || 0;
    const impliedSpeedMps = Number(opts.impliedSpeedMps) || 0;
    if (speedKmh >= 115) return true;
    if (impliedSpeedMps >= 29 && impliedSpeedMps <= 220) {
      return true;
    }
    return false;
  }

  /**
   * Classify a single player position delta into "ground" | "drone" | "jump"
   * using exact floating-point meters so slow 8Hz movement is never lost to rounding.
   */
  function classifyGroundStep(opts) {
    if (!opts) return { kind: "jump", meters: 0 };
    const dx = Number(opts.dxNorm) || 0;
    const dy = Number(opts.dyNorm) || 0;
    const mapWidthM = Math.max(100, Number(opts.mapWidthM) || 2048);
    const dtSec = Number(opts.dtSec) || 0;
    const speedKmh = Number(opts.speedKmh) || 0;
    const airModeActive = Boolean(opts.airModeActive);
    const droneWindowActive = Boolean(opts.droneWindowActive);

    const stepM = Math.hypot(dx, dy) * mapWidthM;
    if (!Number.isFinite(stepM) || stepM <= 0 || stepM > 180 || dtSec <= 0 || dtSec > 5.0) {
      return { kind: "jump", meters: 0 };
    }
    const impliedMps = dtSec >= 0.04 ? stepM / dtSec : 0;
    if (droneWindowActive || (!airModeActive && (speedKmh >= 115 || impliedMps >= 29))) {
      return { kind: "drone", meters: stepM };
    }
    return { kind: "ground", meters: stepM };
  }

  function isAirUnit(obj) {
    if (!obj || typeof obj !== "object") return false;
    const typeLow = String(obj.type || "").toLowerCase();
    const iconLow = String(obj.icon || "").toLowerCase();
    if (typeLow === "aircraft" || typeLow === "helicopter") return true;
    if (/(airdefence|spaa|aa_gun|flak|tank|ship|boat|destroyer|cruiser|battleship|bunker|pillbox)/.test(`${typeLow} ${iconLow}`)) {
      return false;
    }
    return /(fighter|bomber|assault|attacker|interceptor|heli|plane|aircraft)/.test(iconLow);
  }

  function isBomberUnit(obj) {
    if (!obj || typeof obj !== "object") return false;
    const role = String(obj.role || "").toLowerCase();
    if (
      role === "player" ||
      role === "spawn_ally" ||
      role === "spawn_enemy" ||
      role === "airfield" ||
      role === "capture_zone" ||
      role === "bombing_point" ||
      role === "defending_point"
    ) {
      return false;
    }
    if (!isAirUnit(obj)) return false;
    const typeLow = String(obj.type || "").toLowerCase();
    const iconLow = String(obj.icon || "").toLowerCase();
    return typeLow === "bomber" || /\bbomber\b|bomber/i.test(iconLow);
  }

  function detectAirBattle(state) {
    if (!state || state.status !== "active") return false;
    const tel = state.telemetry || {};
    const army = String(tel.army || "").toLowerCase();
    if (army.includes("air") || army.includes("heli")) return true;
    if (typeof tel.speed_kmh === "number" && tel.speed_kmh >= 170) return true;

    const objs = Array.isArray(state.objects) ? state.objects : [];
    const player = objs.find((o) => o && o.role === "player");
    if (player && isAirUnit(player)) return true;

    const info = state.map_info;
    if (info && Array.isArray(info.map_min) && Array.isArray(info.map_max)) {
      const wMeters = Math.abs(Number(info.map_max[0]) - Number(info.map_min[0]));
      if (wMeters >= 14000) return true;
    }

    let hasAirObj = false;
    let hasGroundSpawn = false;
    for (const o of objs) {
      if (!o) continue;
      const tLow = String(o.type || "").toLowerCase();
      if (o.role === "airfield" || tLow === "airfield" || tLow === "bombing_point" || tLow === "defending_point") {
        hasAirObj = true;
      }
      if ((o.role === "spawn_ally" || o.role === "spawn_enemy") && tLow.includes("tank")) {
        hasGroundSpawn = true;
      }
    }
    return hasAirObj && !hasGroundSpawn;
  }

  /**
   * Classify the first valid spawned vehicle of a match ("ground" | "air" | null).
   * Returns null while still on the spawn selection screen or in a drone.
   */
  function classifyInitialSpawnMode(state) {
    if (!state || state.status !== "active") return null;
    const tel = state.telemetry || {};
    const lc = state.lifecycle || {};
    const objs = Array.isArray(state.objects) ? state.objects : [];

    // 1. Ground capture zones or ground spawns definitively indicate a ground battle
    const hasCaptureZone = objs.some((o) => o && o.role === "capture_zone");
    if (hasCaptureZone) return "ground";

    const hasGroundSpawn = objs.some((o) => {
      if (!o) return false;
      const role = String(o.role || "").toLowerCase();
      if (role !== "spawn_ally" && role !== "spawn_enemy") return false;
      const icon = String(o.icon || "").toLowerCase();
      const objType = String(o.type || "").toLowerCase();
      return !/(fighter|bomber|assault|heli|airfield)/.test(icon + " " + objType);
    });
    if (hasGroundSpawn) return "ground";

    const player = objs.find((o) => o && o.role === "player");
    const playerOnMap = Boolean(
      player &&
        typeof player.x === "number" &&
        typeof player.y === "number" &&
        player.x >= 0 &&
        player.x <= 1 &&
        player.y >= 0 &&
        player.y <= 1
    );
    const hasTelVehicle = tel.valid !== false && Boolean(tel.vehicle_type || tel.army);
    const army = String(tel.army || "").toLowerCase();

    // 2. If no ground cap/spawn exists and player is an aircraft/heli (e.g. Air RB / Test Flight with airfield AAA), classify as "air"
    if (
      (playerOnMap || hasTelVehicle) &&
      !isDroneVehicle(tel.vehicle_type, player) &&
      (lc.sub_mode === "air" ||
        lc.sub_mode === "heli" ||
        /(air|heli)/.test(army) ||
        (player && isAirUnit(player)))
    ) {
      return "air";
    }

    // 3. Fallback: ground/naval allies indicate a ground battle
    const hasGroundAlly = objs.some(
      (o) => o && o.role === "ally" && !isAirUnit(o) && !isDroneVehicle("", o)
    );
    if (hasGroundAlly) return "ground";

    if (!playerOnMap && !hasTelVehicle) return null;
    if (isDroneVehicle(tel.vehicle_type, player)) return null;

    if (/(tank|ground|ship|navy|fleet|boat)/.test(army)) return "ground";
    if (typeof tel.speed_kmh === "number" && tel.speed_kmh >= 170) return "air";
    return "ground";
  }

  /**
   * Decide whether a match settlement should be recorded in history:
   * - Filters zero/negligible-move empty transitional records (e.g. just spawned / map load)
   * - Filters placeholder vehicle/map records without real activity
   * - Deduplicates rapid repeated settlements for the same map + vehicle
   */
  function shouldRecordMatchSettlement(payload, lastSettled, options) {
    if (!payload || typeof payload !== "object") {
      return { accept: false, reason: "empty_zero_move" };
    }
    const now = Number(options && options.nowMs) || Date.now();
    const durSec = Math.max(0, Number(payload.duration_sec) || 0);
    const distM = Math.max(0, Number(payload.distance_m) || 0);
    const deaths = Math.max(0, Number(payload.self_deaths) || 0);
    const allyLosses = Math.max(0, Number(payload.nearby_ally_losses) || 0);
    const mapName = String(payload.map_name || "").trim();
    const vehicle = String(payload.vehicle || "").trim();
    const vLow = vehicle.toLowerCase();

    const isPlaceholderVehicle =
      !vLow ||
      /^[a-z0-9]$/i.test(vLow) ||
      vLow === "未知载具" ||
      vLow === "unknown" ||
      vLow === "tankmodel" ||
      vLow === "tankmodels" ||
      vLow === "dummy_plane" ||
      vLow === "载具" ||
      vLow === "陆战载具" ||
      /\(未知\)$/.test(vehicle);
    const aliveSec = typeof payload.alive_sec === "number" ? Math.max(0, payload.alive_sec) : durSec;
    const hudKills = Math.max(0, Number(payload.hud_kills) || 0);
    const capSec = Math.max(0, Number(payload.cap_presence_sec) || 0);
    const capFlip = Math.max(0, Number(payload.cap_flip_nearby) || 0);
    const hasCombatEvent = deaths > 0 || hudKills > 0 || capSec >= 5 || capFlip > 0;
    const everValidAlive =
      payload.ever_valid_alive !== undefined
        ? Boolean(payload.ever_valid_alive)
        : !isPlaceholderVehicle && aliveSec > 0;
    const isManual = Boolean(options && options.forceManual);

    if (!isManual) {
      // 精准空壳幽灵过滤：仅同时满足有效存活 < 15s AND 位移 < 50m AND（从未进入有效载具存活态 或 占位载具 或 无任何击杀/占点/阵亡事件）才丢弃。
      // 只要在有效载具中游玩 >= 15s（无论地图名是否为“未知地图”），一律正常保留并结算。
      if (aliveSec < 15 && distM < 50 && (!everValidAlive || isPlaceholderVehicle || !hasCombatEvent)) {
        return { accept: false, reason: "ghost_empty_session" };
      }
    }

    if (lastSettled && typeof lastSettled.ts === "number") {
      const elapsed = now - lastSettled.ts;
      const sameMap =
        mapName.toLowerCase() === String(lastSettled.map_name || "").trim().toLowerCase();
      const sameVehicle =
        vLow === String(lastSettled.vehicle || "").trim().toLowerCase();
      if (elapsed >= 0 && sameMap && sameVehicle) {
        if (
          elapsed <= 20000 &&
          (deaths === 0 ||
            (deaths === (Number(lastSettled.self_deaths) || 0) &&
              Math.abs(distM - (Number(lastSettled.distance_m) || 0)) <= 15))
        ) {
          return { accept: false, reason: "duplicate_short_window" };
        }
        if (
          deaths === 0 &&
          elapsed <= 60000 &&
          Math.abs(distM - (Number(lastSettled.distance_m) || 0)) <= 15 &&
          deaths === (Number(lastSettled.self_deaths) || 0)
        ) {
          return { accept: false, reason: "duplicate_near_identical" };
        }
      }
    }

    return { accept: true, reason: "ok" };
  }

  /**
   * Determine whether live telemetry still belongs to the same active match session
   * (e.g. brief 8111 flicker or camera switch when launching / losing a scout UAV),
   * vs a genuinely new match (map reload, map signature change, or >=8s standby in hangar).
   */
  function shouldContinueSameMatch(session, live, nowMs) {
    if (!session || !session.active) return false;
    const lc = live && live.lifecycle ? live.lifecycle : null;
    if (session.matchId && lc && lc.match_id) {
      return session.matchId === lc.match_id;
    }
    if (lc && lc.state === "grace_period" && session.matchId && lc.match_id === session.matchId) {
      return true;
    }
    const now = Number(nowMs) || Date.now();
    const standbyElapsed = session.standbySinceTs
      ? Math.max(0, now - session.standbySinceTs)
      : 0;
    if (standbyElapsed >= 8000) return false;

    const sigA = String(session.mapSignature || "");
    const sigB = String((live && live.map_signature) || "");
    if (sigA && sigB && sigA !== sigB) return false;

    const genA = session.mapGeneration;
    const genB = live ? live.map_generation : null;
    if (
      genA !== null &&
      genA !== undefined &&
      genB !== null &&
      genB !== undefined &&
      genA !== genB
    ) {
      return false;
    }

    const idA = String(session.mapId || "");
    const idB = String((live && live.matched_map_id) || "");
    if (idA && idB && idA !== idB) return false;

    return true;
  }

  /**
   * Compute a time-smoothed frontline curve anchored strictly ahead of the forward-most
   * ground allies along frontDir = normalize(enemyCenter - allyCenter), bowing inward
   * only in unheld corridors or danger-zone gaps.
   */
  function computeFrontline(objects, prevPoints, alpha, dangerZones, options) {
    const airMode = Boolean(options && options.airMode);
    const excludePlayer = Boolean(options && options.excludePlayer);
    const list = Array.isArray(objects) ? objects : [];
    const allySpawns = [];
    const enemySpawns = [];
    const allies = [];
    const enemies = [];
    const caps = [];

    let playerObj = null;

    for (const o of list) {
      if (!o || typeof o.x !== "number" || typeof o.y !== "number") continue;
      if (isDroneVehicle("", o)) continue;
      const typeLow = String(o.type || "").toLowerCase();
      const iconLow = String(o.icon || "").toLowerCase();
      const isAir = isAirUnit(o);
      const isAirSpawn = /fighter|bomber|assault|heli|airfield/.test(`${typeLow} ${iconLow}`);
      if (airMode) {
        if (o.role === "spawn_ally" || (o.role === "airfield" && !isHostileHex(o.color))) {
          if (isAirSpawn || o.role === "airfield") allySpawns.push(o);
        } else if (o.role === "spawn_enemy" || (o.role === "airfield" && isHostileHex(o.color))) {
          if (isAirSpawn || o.role === "airfield") enemySpawns.push(o);
        } else if (o.role === "capture_zone") {
          caps.push(o);
        } else if (o.role === "enemy") {
          if (isAir && !isBomberUnit(o)) enemies.push(o);
        } else if (o.role === "ally" || o.role === "player") {
          if (o.role === "ally" && (!isAir || isBomberUnit(o))) continue;
          allies.push({ x: o.x, y: o.y, w: 1.0 });
        }
        continue;
      }

      if (o.role === "capture_zone") {
        caps.push(o);
      } else if (o.role === "enemy") {
        if (!isAir) enemies.push(o);
      } else if (o.role === "ally" || o.role === "player") {
        if (isAir) continue;
        if (o.role === "player") playerObj = o;
        if (o.role === "player" && excludePlayer) continue;
        let w = 1.0;
        if (o.ground_class === "spaa" || iconLow.includes("spaa")) w = 0.25;
        else if (o.ground_class === "heavy_tank" || o.ground_class === "medium_tank") w = 1.25;
        else if (o.role === "player") w = 1.0;
        allies.push({ x: o.x, y: o.y, w });
      }
    }

    if (!airMode) {
      const groundSp = extractGroundSpawns(list, caps, allies, playerObj);
      allySpawns.push(...groundSp.allySpawns);
      enemySpawns.push(...groundSp.enemySpawns);
    }

    if (allies.length === 0 && caps.length === 0) return null;

    // 1. Dynamic allyCenter & enemyCenter -> frontDir = normalize(enemyCenter - allyCenter)
    let allyCenter = null;
    if (allySpawns.length > 0) {
      allyCenter = {
        x: allySpawns.reduce((s, p) => s + p.x, 0) / allySpawns.length,
        y: allySpawns.reduce((s, p) => s + p.y, 0) / allySpawns.length,
      };
    } else if (allies.length > 0) {
      allyCenter = {
        x: allies.reduce((s, p) => s + p.x, 0) / allies.length,
        y: allies.reduce((s, p) => s + p.y, 0) / allies.length,
      };
    } else {
      allyCenter = { x: 0.5, y: 0.85 };
    }

    let enemyCenter = null;
    if (enemySpawns.length > 0) {
      enemyCenter = {
        x: enemySpawns.reduce((s, p) => s + p.x, 0) / enemySpawns.length,
        y: enemySpawns.reduce((s, p) => s + p.y, 0) / enemySpawns.length,
      };
    } else {
      const hostileCaps = caps.filter((c) => isHostileHex(c.color));
      const refCaps = hostileCaps.length > 0 ? hostileCaps : caps;
      if (refCaps.length > 0) {
        const cx = refCaps.reduce((s, c) => s + c.x, 0) / refCaps.length;
        const cy = refCaps.reduce((s, c) => s + c.y, 0) / refCaps.length;
        const dx = cx - allyCenter.x;
        const dy = cy - allyCenter.y;
        const len = Math.hypot(dx, dy);
        if (len > 0.04) {
          enemyCenter = {
            x: clamp(allyCenter.x + dx * 1.5, 0.05, 0.95),
            y: clamp(allyCenter.y + dy * 1.5, 0.05, 0.95),
          };
        }
      }
      if (!enemyCenter && enemies.length > 0) {
        enemyCenter = {
          x: enemies.reduce((s, e) => s + e.x, 0) / enemies.length,
          y: enemies.reduce((s, e) => s + e.y, 0) / enemies.length,
        };
      }
      if (!enemyCenter) {
        enemyCenter = { x: 1 - allyCenter.x, y: 1 - allyCenter.y };
      }
    }

    const rawDx = enemyCenter.x - allyCenter.x;
    const rawDy = enemyCenter.y - allyCenter.y;
    const rawLen = Math.hypot(rawDx, rawDy);
    const axX = rawLen > 0.04 ? rawDx / rawLen : 0;
    const axY = rawLen > 0.04 ? rawDy / rawLen : -1;
    const latX = -axY;
    const latY = axX;
    const battleSpan = Math.max(0.14, rawLen);
    const centerX = (allyCenter.x + enemyCenter.x) / 2;
    const centerY = (allyCenter.y + enemyCenter.y) / 2;

    const toLocal = (px, py) => {
      const rx = px - centerX;
      const ry = py - centerY;
      return {
        lat: rx * latX + ry * latY,
        fwd: rx * axX + ry * axY,
      };
    };

    // Ground combat bounding box & dynamic lateral span
    const groundAnchors = [...allySpawns, ...enemySpawns, ...caps, ...allies, ...enemies];
    let gMinX = 1, gMaxX = 0, gMinY = 1, gMaxY = 0;
    let latMin = Infinity, latMax = -Infinity;
    for (const g of groundAnchors) {
      if (g.x < gMinX) gMinX = g.x;
      if (g.x > gMaxX) gMaxX = g.x;
      if (g.y < gMinY) gMinY = g.y;
      if (g.y > gMaxY) gMaxY = g.y;
      const loc = toLocal(g.x, g.y);
      if (loc.lat < latMin) latMin = loc.lat;
      if (loc.lat > latMax) latMax = loc.lat;
    }
    gMinX = clamp(gMinX - 0.025, 0.03, 0.97);
    gMaxX = clamp(gMaxX + 0.025, 0.03, 0.97);
    gMinY = clamp(gMinY - 0.025, 0.03, 0.97);
    gMaxY = clamp(gMaxY + 0.025, 0.03, 0.97);
    if (!Number.isFinite(latMin) || !Number.isFinite(latMax) || latMax - latMin < 0.08) {
      latMin = -0.25;
      latMax = 0.25;
    } else {
      latMin = clamp(latMin - 0.02, -0.44, 0.44);
      latMax = clamp(latMax + 0.02, -0.44, 0.44);
    }

    const allyLocals = allies.map((a) => ({ ...toLocal(a.x, a.y), w: a.w }));
    const capLocals = caps.map((c) => ({
      ...toLocal(c.x, c.y),
      hostile: isHostileHex(c.color),
    }));
    const dzLocals = (airMode ? [] : Array.isArray(dangerZones) ? dangerZones : []).map((dz) => ({
      ...toLocal(dz.x, dz.y),
      r: Math.max(0.05, Number(dz.radiusNorm) || 0.07),
      count: Number(dz.count) || 2,
    }));

    const allyRearFwd = allySpawns.length > 0
      ? allySpawns.reduce((s, p) => s + toLocal(p.x, p.y).fwd, 0) / allySpawns.length
      : (allyLocals.length > 0 ? Math.min(...allyLocals.map((a) => a.fwd)) - 0.05 * battleSpan : -0.4 * battleSpan);
    const enemyRearFwd = enemySpawns.length > 0
      ? enemySpawns.reduce((s, p) => s + toLocal(p.x, p.y).fwd, 0) / enemySpawns.length
      : (capLocals.length > 0 ? Math.max(...capLocals.map((c) => c.fwd)) + 0.15 * battleSpan : 0.4 * battleSpan);
    const minFwdBound = allyRearFwd + 0.05 * battleSpan;
    const maxFwdBound = Math.max(minFwdBound + 0.05, enemyRearFwd - 0.04 * battleSpan);

    // 2. Per-slice forward vanguard envelope (15 slices across [latMin, latMax])
    const slices = 15;
    const bandW = clamp((latMax - latMin) * 0.12, 0.024, 0.068);
    const maxAllyFwds = new Array(slices).fill(null);

    for (let i = 0; i < slices; i++) {
      const latTarget = latMin + ((latMax - latMin) * i) / (slices - 1);
      let bestFwd = -Infinity;
      for (const a of allyLocals) {
        if (Math.abs(a.lat - latTarget) <= bandW * 1.35 && a.fwd > bestFwd) {
          bestFwd = a.fwd;
        }
      }
      if (Number.isFinite(bestFwd)) {
        maxAllyFwds[i] = bestFwd;
      }
    }

    const supportedIndices = [];
    for (let i = 0; i < slices; i++) {
      if (maxAllyFwds[i] !== null) supportedIndices.push(i);
    }
    const supportedSorted = supportedIndices.map((i) => maxAllyFwds[i] + 0.025 * battleSpan).sort((a, b) => a - b);
    const medianFwd = supportedSorted.length > 0
      ? supportedSorted[Math.floor(supportedSorted.length / 2)]
      : 0;

    const baseFwds = new Array(slices);
    for (let i = 0; i < slices; i++) {
      const latTarget = latMin + ((latMax - latMin) * i) / (slices - 1);
      if (maxAllyFwds[i] !== null) {
        baseFwds[i] = maxAllyFwds[i] + 0.025 * battleSpan;
      } else {
        // Interpolate between nearest left and right supported slices, then pull inward toward allyCenter
        let leftIdx = -1;
        let rightIdx = -1;
        for (let k = i - 1; k >= 0; k--) {
          if (maxAllyFwds[k] !== null) { leftIdx = k; break; }
        }
        for (let k = i + 1; k < slices; k++) {
          if (maxAllyFwds[k] !== null) { rightIdx = k; break; }
        }
        let interpFwd = medianFwd;
        if (leftIdx >= 0 && rightIdx >= 0) {
          const t = (i - leftIdx) / (rightIdx - leftIdx);
          const lf = maxAllyFwds[leftIdx] + 0.025 * battleSpan;
          const rf = maxAllyFwds[rightIdx] + 0.025 * battleSpan;
          interpFwd = lf + (rf - lf) * t;
        } else if (leftIdx >= 0) {
          interpFwd = maxAllyFwds[leftIdx] + 0.025 * battleSpan;
        } else if (rightIdx >= 0) {
          interpFwd = maxAllyFwds[rightIdx] + 0.025 * battleSpan;
        }

        let fwd = interpFwd - 0.13 * battleSpan;
        for (const dz of dzLocals) {
          const dLat = Math.abs(latTarget - dz.lat);
          const spanR = Math.max(bandW * 1.4, dz.r * 1.2);
          if (dLat < spanR * 2.0) {
            const pressure = clamp(0.06 + dz.count * 0.015, 0.07, 0.15) * battleSpan;
            fwd -= Math.exp(-(dLat * dLat) / (2 * spanR * spanR)) * pressure;
          }
        }
        baseFwds[i] = fwd;
      }
    }

    // Light 3-point spatial smoothing, then hard re-enforce forward vanguard invariant
    const rawPts = [];
    for (let i = 0; i < slices; i++) {
      const latTarget = latMin + ((latMax - latMin) * i) / (slices - 1);
      const prevF = baseFwds[Math.max(0, i - 1)];
      const curF = baseFwds[i];
      const nextF = baseFwds[Math.min(slices - 1, i + 1)];
      let fwd = 0.2 * prevF + 0.6 * curF + 0.2 * nextF;

      if (maxAllyFwds[i] !== null) {
        fwd = Math.max(fwd, maxAllyFwds[i] + 0.018 * battleSpan);
      }

      const upperBound = maxAllyFwds[i] !== null
        ? Math.max(maxFwdBound, maxAllyFwds[i] + 0.018 * battleSpan)
        : maxFwdBound;
      fwd = clamp(fwd, minFwdBound, upperBound);

      const wx = clamp(centerX + latTarget * latX + fwd * axX, gMinX, gMaxX);
      const wy = clamp(centerY + latTarget * latY + fwd * axY, gMinY, gMaxY);
      rawPts.push([wx, wy]);
    }

    const smoothAlpha = clamp(Number(alpha) || 0.24, 0.05, 0.5);
    if (!Array.isArray(prevPoints) || prevPoints.length !== rawPts.length) {
      return rawPts;
    }
    return rawPts.map((pt, idx) => [
      prevPoints[idx][0] + (pt[0] - prevPoints[idx][0]) * smoothAlpha,
      prevPoints[idx][1] + (pt[1] - prevPoints[idx][1]) * smoothAlpha,
    ]);
  }

  function minDistToPoints(pt, candidates) {
    let best = Infinity;
    for (const c of candidates) {
      const d = Math.hypot(pt[0] - c.x, pt[1] - c.y);
      if (d < best) best = d;
    }
    return best;
  }

  /**
   * Debounce ally disappearances: pending entries wait confirmMs; revoke on flash/adjacent
   * reappearance or collective (network stall) vanish. No spawn-point exemption on purpose.
   * pending: [{ id, x, y, icon, type, seenFrames, lastSeenAt, queuedAt }]
   * tracks:  live tracks [{ id, bornAt, bornX, bornY, icon, type, seenFrames }]
   * Returns { pending, confirmed, revoked:[{entry, reason:"collective"|"flash"|"adjacent", trackId?}] }
   * Side effect: a reappeared track inherits seenFrames = max(track.seenFrames, entry.seenFrames).
   */
  function resolveAllyLossQueue(pending, tracks, now, opts) {
    const o = opts || {};
    const confirmMs = Number.isFinite(o.confirmMs) ? o.confirmMs : 1500;
    const hasHudList = Array.isArray(o.hudAllyDeaths);
    const hudAllyDeaths = hasHudList ? o.hudAllyDeaths : [];
    const hudCrossWindowMs = Number.isFinite(o.hudCrossWindowMs) ? o.hudCrossWindowMs : 2500;
    const fallbackConfirmMs = Number.isFinite(o.fallbackConfirmMs) ? o.fallbackConfirmMs : Math.max(confirmMs, 3500);
    const matchEnding = Boolean(o.matchEnding);
    const collectiveWindowMs = Number.isFinite(o.collectiveWindowMs) ? o.collectiveWindowMs : 1500;
    const collectiveMin = Number.isFinite(o.collectiveMin) ? o.collectiveMin : 3;
    const adjacentM = Number.isFinite(o.adjacentM) ? o.adjacentM : 80;
    const groundMaxMps = Number.isFinite(o.groundMaxMps) ? o.groundMaxMps : 28;
    const minDtSec = Number.isFinite(o.minDtSec) ? o.minDtSec : 0.125;
    const distM = o.distM;

    const list = Array.isArray(pending) ? pending.slice() : [];
    list.sort((a, b) => (a.lastSeenAt || 0) - (b.lastSeenAt || 0));

    const revoked = [];
    const collectiveIdx = new Set();

    // 1. Collective vanish (sliding window over lastSeenAt)
    for (let i = 0; i < list.length; i++) {
      let j = i;
      const startTs = list[i].lastSeenAt || 0;
      while (j + 1 < list.length && (list[j + 1].lastSeenAt || 0) - startTs <= collectiveWindowMs) {
        j++;
      }
      if (j - i + 1 >= collectiveMin) {
        for (let k = i; k <= j; k++) {
          collectiveIdx.add(k);
        }
      }
    }

    const remainingAfterCollective = [];
    for (let i = 0; i < list.length; i++) {
      if (collectiveIdx.has(i)) {
        revoked.push({ entry: list[i], reason: "collective" });
      } else {
        remainingAfterCollective.push(list[i]);
      }
    }

    // 2. Flash / adjacent reappearance
    const liveTracks = Array.isArray(tracks) ? tracks : [];
    const claimedTrackIds = new Set();
    const nextPending = [];
    const confirmed = [];

    for (const p of remainingAfterCollective) {
      const pLast = p.lastSeenAt || 0;
      let bestTrack = null;
      let bestReason = "";
      let bestBornAt = Infinity;

      for (const t of liveTracks) {
        if (!t || claimedTrackIds.has(t.id)) continue;
        const bornAt = t.bornAt;
        if (typeof bornAt !== "number" || bornAt <= pLast || bornAt > pLast + confirmMs) continue;
        if (p.icon && t.icon && p.icon !== t.icon) continue;
        if (p.type && t.type && p.type !== t.type) continue;

        const d = distM(p.x, p.y, t.bornX, t.bornY);
        const dt = Math.max(minDtSec, (bornAt - pLast) / 1000);
        let reason = "";
        if (d <= adjacentM) {
          reason = "adjacent";
        } else if (d / dt > groundMaxMps) {
          reason = "flash";
        }
        if (reason && bornAt < bestBornAt) {
          bestBornAt = bornAt;
          bestTrack = t;
          bestReason = reason;
        }
      }

      if (bestTrack) {
        claimedTrackIds.add(bestTrack.id);
        bestTrack.seenFrames = Math.max(bestTrack.seenFrames || 0, p.seenFrames || 0);
        revoked.push({ entry: p, reason: bestReason, trackId: bestTrack.id });
      } else if (now - pLast >= confirmMs) {
        const hudHit = hasHudList
          ? hudAllyDeaths.some(
              (ev) => ev && typeof ev.ts_ms === "number" && Math.abs(ev.ts_ms - pLast) <= hudCrossWindowMs
            )
          : false;
        if (hudHit) {
          confirmed.push({ ...p, confidence: "high", verifiedBy: "hudmsg" });
        } else if (!hasHudList) {
          confirmed.push({ ...p, confidence: "low", verifiedBy: "timeout" });
        } else if (matchEnding) {
          revoked.push({ entry: p, reason: "match_ending" });
        } else if (now - pLast >= fallbackConfirmMs) {
          confirmed.push({ ...p, confidence: "low", verifiedBy: "timeout" });
        } else {
          nextPending.push(p);
        }
      } else {
        nextPending.push(p);
      }
    }

    return { pending: nextPending, confirmed, revoked };
  }

  function createMomentumState() {
    return {
      samples: [],
      emaP75: null,
      state: "contested",
      stateSince: 0,
      counterPushSince: 0,
      meltdownHoldSince: 0,
      lastCollectiveRevokeAt: 0,
    };
  }

  /**
   * 5-state tactical policy FSM with asymmetric hysteresis:
   * P0 collapse_retreat > P1 stalled_hold > P2 dominating > P3 defensive > P4 contested
   */
  function evaluateTacticalState(ctx, prevState, nowMs) {
    const hasHistoryState = Boolean(prevState && typeof prevState === "object");
    const st = hasHistoryState
      ? {
          ...prevState,
          samples: Array.isArray(prevState.samples) ? prevState.samples.slice() : [],
        }
      : createMomentumState();

    const now = Number.isFinite(nowMs) && nowMs > 0 ? nowMs : 0;
    if (ctx.lastCollectiveRevokeAt && ctx.lastCollectiveRevokeAt > (st.lastCollectiveRevokeAt || 0)) {
      st.lastCollectiveRevokeAt = ctx.lastCollectiveRevokeAt;
    }

    const caps = Array.isArray(ctx.caps) ? ctx.caps : [];
    const allies = Array.isArray(ctx.allies) ? ctx.allies : [];
    const allySpawns = Array.isArray(ctx.allySpawns) ? ctx.allySpawns : [];
    const allyWrecks = Array.isArray(ctx.allyWrecks) ? ctx.allyWrecks : [];
    const dangerZones = Array.isArray(ctx.dangerZones) ? ctx.dangerZones : [];
    const aRef = ctx.aRef || { x: 0.5, y: 0.85 };
    const axX = ctx.axX || 0;
    const axY = ctx.axY || -1;
    const battleSpan = Math.max(0.16, ctx.battleSpan || 0.5);

    const calcProg = (pt) => ((pt.x - aRef.x) * axX + (pt.y - aRef.y) * axY) / battleSpan;

    const progs = [];
    let currFrontAlive = 0;
    for (const a of allies) {
      const p = clamp(calcProg(a), 0, 1.15);
      progs.push(p);
      const iconLow = String(a.icon || "").toLowerCase();
      const isSpaa = a.ground_class === "spaa" || iconLow.includes("spaa");
      const nearSpawn = allySpawns.length > 0 && minDistToPoints([a.x, a.y], allySpawns) <= 0.12;
      if (!isSpaa && p >= 0.3 && !nearSpawn) {
        currFrontAlive += 1;
      }
    }
    progs.sort((a, b) => a - b);
    const p75Prog = progs.length > 0 ? progs[Math.min(progs.length - 1, Math.floor((progs.length - 1) * 0.75))] : 0;
    const dtEmaSec = now > 0 && st.lastEmaTs ? Math.max(0.05, (now - st.lastEmaTs) / 1000) : 0.125;
    const emaAlpha = st.emaP75 === null ? 1.0 : clamp(dtEmaSec / 4.0, 0.25, 0.85);
    const emaP75 = st.emaP75 === null ? p75Prog : st.emaP75 * (1 - emaAlpha) + p75Prog * emaAlpha;
    st.emaP75 = emaP75;
    if (now > 0) st.lastEmaTs = now;

    const totalCaps = caps.length;
    let friendlyCaps = 0;
    let hostileCaps = 0;
    let maxCapProg = 0.5;
    let minFriendlyCapProg = 0.4;
    if (totalCaps > 0) {
      const capProgs = [];
      const friendlyCapProgs = [];
      for (const c of caps) {
        const cp = calcProg(c);
        capProgs.push(cp);
        if (isFriendlyCapHex(c.color)) {
          friendlyCaps += 1;
          friendlyCapProgs.push(cp);
        } else if (isHostileHex(c.color)) {
          hostileCaps += 1;
        }
      }
      maxCapProg = Math.max(...capProgs);
      if (friendlyCapProgs.length > 0) {
        minFriendlyCapProg = Math.min(...friendlyCapProgs);
      }
    }

    const pastCapsRatio =
      allies.length > 0
        ? allies.filter((a) => calcProg(a) >= maxCapProg - 0.02).length / allies.length
        : 0;

    if (now > 0) {
      const lastSample = st.samples[st.samples.length - 1];
      if (!lastSample || now - lastSample.ts >= 5000) {
        st.samples.push({
          ts: now,
          p75Prog,
          emaP75,
          frontlineAlive: currFrontAlive,
          friendlyCaps,
          totalCaps,
          pastCapsRatio,
        });
      }
      while (st.samples.length > 0 && (now - st.samples[0].ts > 150000 || st.samples.length > 30)) {
        st.samples.shift();
      }
    }

    const recentFrontLosses =
      now > 0
        ? allyWrecks.filter((w) => w && !w.isSelf && now - w.ts <= 35000 && calcProg(w) >= 0.28).length
        : 0;

    const win35 = now > 0 ? st.samples.filter((s) => now - s.ts <= 35000) : [];
    const peakFrontAlive = Math.max(currFrontAlive, ...win35.map((s) => s.frontlineAlive));
    const dropCount = peakFrontAlive - currFrontAlive;
    const dropRatio = peakFrontAlive > 0 ? dropCount / peakFrontAlive : 0;
    const collectiveExempt =
      now > 0 && st.lastCollectiveRevokeAt > 0 && now - st.lastCollectiveRevokeAt <= 6000;

    let sustainedMeltdown = false;
    if (!collectiveExempt && now > 0 && peakFrontAlive >= 4 && dropCount >= 3 && dropRatio >= 0.4) {
      if (!st.meltdownHoldSince) st.meltdownHoldSince = now;
      sustainedMeltdown = now - st.meltdownHoldSince >= 3500;
    } else {
      st.meltdownHoldSince = 0;
    }

    const wantMeltdown =
      !collectiveExempt &&
      (recentFrontLosses >= 4 ||
        (recentFrontLosses >= 3 &&
          (peakFrontAlive < 4 || recentFrontLosses / Math.max(1, peakFrontAlive) >= 0.35)) ||
        (sustainedMeltdown && recentFrontLosses >= 2));

    const rawDominating =
      (totalCaps >= 2 && friendlyCaps === totalCaps && allies.length >= 4) ||
      (totalCaps >= 1 &&
        friendlyCaps >= Math.ceil(totalCaps * 0.67) &&
        pastCapsRatio >= 0.45 &&
        allies.length >= 3);

    // Counter-push and stalled-push detection on sliding window
    let counterPush = false;
    let stalledPush = false;
    if (now > 0) {
      const win20_60 = st.samples.filter((s) => now - s.ts >= 15000 && now - s.ts <= 60000);
      if (win20_60.length >= 3) {
        const peakProg = Math.max(...win20_60.map((s) => s.p75Prog));
        const peakCaps = Math.max(...win20_60.map((s) => s.friendlyCaps));
        if (emaP75 - peakProg <= -0.045 || friendlyCaps < peakCaps) {
          if (!st.counterPushSince) st.counterPushSince = now;
          if (now - st.counterPushSince >= 10000 || friendlyCaps < peakCaps) {
            counterPush = true;
          }
        } else {
          st.counterPushSince = 0;
        }
      } else {
        st.counterPushSince = 0;
      }

      const win90 = st.samples.filter((s) => now - s.ts <= 90000);
      if (win90.length >= 10 && now - win90[0].ts >= 55000) {
        const oldest = win90[0];
        const netGain = emaP75 - oldest.p75Prog;
        const progVals = win90.map((s) => s.p75Prog);
        const progSpan = Math.max(...progVals) - Math.min(...progVals);
        const recentWreck60 = allyWrecks.filter(
          (w) => w && !w.isSelf && now - w.ts <= 60000 && calcProg(w) >= 0.28
        ).length;
        const hasResistance = dangerZones.some((dz) => calcProg(dz) >= 0.3) || recentWreck60 >= 2;
        if (
          rawDominating &&
          emaP75 >= (totalCaps > 0 ? maxCapProg : 0.45) &&
          emaP75 < 0.82 &&
          netGain <= 0.025 &&
          progSpan <= 0.06 &&
          hasResistance
        ) {
          stalledPush = true;
        }
      }
    }

    const win30 = now > 0 ? st.samples.filter((s) => now - s.ts <= 30000) : [];
    const netGain30s = win30.length >= 2 ? emaP75 - win30[0].p75Prog : 0;
    const rawDefensive = hostileCaps > friendlyCaps && p75Prog < 0.35;

    let nextStateName = st.state || "contested";
    let subReason = "";

    if (!hasHistoryState || now <= 0) {
      if (wantMeltdown) {
        nextStateName = "collapse_retreat";
        subReason = "meltdown";
      } else if (rawDominating) {
        nextStateName = "dominating";
        subReason = totalCaps > 0 && friendlyCaps === totalCaps ? "all_caps" : "front_pushed";
      } else if (rawDefensive) {
        nextStateName = "defensive";
        subReason = "behind_caps";
      } else {
        nextStateName = "contested";
        subReason = "normal";
      }
    } else {
      const dwellMs = st.stateSince ? now - st.stateSince : Infinity;

      // P0: Emergency preempt for frontline meltdown
      if (wantMeltdown) {
        nextStateName = "collapse_retreat";
        subReason = "meltdown";
      } else if (st.state === "collapse_retreat") {
        if (dwellMs >= 18000 && recentFrontLosses <= 1 && netGain30s >= -0.01) {
          nextStateName = rawDominating ? "dominating" : rawDefensive ? "defensive" : "contested";
          subReason = "recovered";
        } else {
          nextStateName = "collapse_retreat";
          subReason = "meltdown_hold";
        }
      } else if (
        (counterPush || stalledPush) &&
        (rawDominating || st.state === "dominating" || st.state === "stalled_hold")
      ) {
        // P1: Downgrade from dominating when pushed back or stalled
        nextStateName = "stalled_hold";
        subReason = counterPush ? "counter_push" : "stalled_push";
      } else if (st.state === "stalled_hold") {
        if (dwellMs < 15000) {
          nextStateName = "stalled_hold";
          subReason = counterPush ? "counter_push" : "stalled_hold";
        } else if (rawDominating && netGain30s >= 0.05 && recentFrontLosses <= 1) {
          nextStateName = "dominating";
          subReason = "push_resumed";
        } else if (!rawDominating) {
          nextStateName = rawDefensive ? "defensive" : "contested";
          subReason = "normal";
        } else {
          nextStateName = "stalled_hold";
          subReason = "stalled_hold";
        }
      } else if (rawDominating) {
        // P2: Dominating
        nextStateName = "dominating";
        subReason = totalCaps > 0 && friendlyCaps === totalCaps ? "all_caps" : "front_pushed";
      } else if (st.state === "dominating") {
        const lostDominance =
          totalCaps > 0
            ? friendlyCaps < Math.ceil(totalCaps * 0.67) && pastCapsRatio < 0.3
            : pastCapsRatio < 0.3;
        if (dwellMs >= 10000 && lostDominance) {
          nextStateName = rawDefensive ? "defensive" : "contested";
          subReason = "normal";
        } else {
          nextStateName = "dominating";
          subReason = "dominating_hold";
        }
      } else {
        // P3 / P4: Defensive vs Contested
        const desired = rawDefensive ? "defensive" : "contested";
        if (desired !== st.state && dwellMs < 8000) {
          nextStateName = st.state;
        } else {
          nextStateName = desired;
        }
        subReason = nextStateName === "defensive" ? "behind_caps" : "normal";
      }
    }

    if (nextStateName !== st.state || !st.stateSince) {
      st.state = nextStateName;
      st.stateSince = now;
    }

    return {
      state: st.state,
      subReason,
      metrics: {
        p75Prog,
        emaP75,
        friendlyCaps,
        totalCaps,
        hostileCaps,
        pastCapsRatio,
        currFrontAlive,
        peakFrontAlive,
        recentFrontLosses,
        sustainedMeltdown,
        counterPush,
        stalledPush,
        maxCapProg,
        minFriendlyCapProg,
      },
      nextState: st,
    };
  }

  /**
   * Score live 8111 corridors from surviving ally distribution & active spawn,
   * generate dynamic flank/push/retreat routes based on 5-state tactical FSM.
   */
  function recommendRoutes(tier, vectorLayers, objects, dangerZones, playerMeta, mapInfo, activeSpawn, options) {
    if (!tier || tier === "off") {
      return { ids: new Set(), dynamicRoutes: [], bestId: "", tip: "" };
    }
    const opts = options || {};
    const airMode = Boolean(opts.airMode);
    const nowMs = Number.isFinite(opts.nowMs) ? opts.nowMs : 0;
    const activeDangerZones = airMode ? [] : Array.isArray(dangerZones) ? dangerZones : [];

    const allies = [];
    const allySpawns = [];
    const enemySpawns = [];
    const caps = [];
    let player = null;

    for (const o of objects || []) {
      if (!o || typeof o.x !== "number" || typeof o.y !== "number") continue;
      if (isDroneVehicle("", o)) continue;
      const typeLow = String(o.type || "").toLowerCase();
      const iconLow = String(o.icon || "").toLowerCase();
      const isAir = isAirUnit(o);
      const isAirSpawn = /fighter|bomber|assault|heli|airfield/.test(`${typeLow} ${iconLow}`);
      if (o.role === "player") {
        player = o;
      } else if (airMode) {
        if (o.role === "spawn_ally" || (o.role === "airfield" && !isHostileHex(o.color))) {
          if (isAirSpawn || o.role === "airfield") allySpawns.push(o);
        } else if (o.role === "spawn_enemy" || (o.role === "airfield" && isHostileHex(o.color))) {
          if (isAirSpawn || o.role === "airfield") enemySpawns.push(o);
        } else if (o.role === "capture_zone") {
          caps.push(o);
        } else if (o.role === "ally" && isAir && !isBomberUnit(o)) {
          allies.push(o);
        }
      } else {
        if (o.role === "capture_zone") caps.push(o);
        else if (o.role === "ally" && !isAir && !isDroneVehicle("", o)) allies.push(o);
      }
    }

    if (!airMode) {
      const groundSp = extractGroundSpawns(objects, caps, allies, player);
      allySpawns.push(...groundSp.allySpawns);
      enemySpawns.push(...groundSp.enemySpawns);
    }

    const origin = player || activeSpawn || (allySpawns.length > 0 ? allySpawns[0] : null);
    if (!origin) {
      return { ids: new Set(), dynamicRoutes: [], bestId: "", tip: "等待 8111 己方位置或出生点数据..." };
    }

    const meanOf = (arr) => ({
      x: arr.reduce((s, p) => s + p.x, 0) / arr.length,
      y: arr.reduce((s, p) => s + p.y, 0) / arr.length,
    });

    // Unified advance axis: geometric center of all ground ally spawns -> enemy spawn center
    const aRef =
      allySpawns.length > 0
        ? meanOf(allySpawns)
        : activeSpawn || { x: origin.x, y: origin.y };

    const capC = caps.length > 0 ? meanOf(caps) : null;
    const eMirror = capC
      ? { x: clamp(2 * capC.x - aRef.x, 0.08, 0.92), y: clamp(2 * capC.y - aRef.y, 0.08, 0.92) }
      : null;
    const enemyPartial = enemySpawns.length > 0 && allySpawns.length >= 2 && enemySpawns.length < allySpawns.length;

    let eRef = null;
    let eSource = "fallback";
    if (enemySpawns.length > 0 && !enemyPartial) {
      eRef = meanOf(enemySpawns);
      eSource = "spawns";
    } else if (enemyPartial && eMirror) {
      const mDx = eMirror.x - aRef.x;
      const mDy = eMirror.y - aRef.y;
      const mLen = Math.hypot(mDx, mDy);
      if (mLen > 0.05) {
        const ux = mDx / mLen;
        const uy = mDy / mLen;
        const eMean = meanOf(enemySpawns);
        const depth = Math.max(0.05, (eMean.x - aRef.x) * ux + (eMean.y - aRef.y) * uy);
        eRef = {
          x: clamp(aRef.x + ux * depth, 0.03, 0.97),
          y: clamp(aRef.y + uy * depth, 0.03, 0.97),
        };
        eSource = "partial+caps";
      } else {
        eRef = meanOf(enemySpawns);
        eSource = "spawns";
      }
    } else if (enemySpawns.length > 0) {
      eRef = meanOf(enemySpawns);
      eSource = "spawns";
    } else if (eMirror) {
      eRef = eMirror;
      eSource = "caps-mirror";
    } else {
      eRef = { x: clamp(1 - aRef.x, 0.1, 0.9), y: clamp(1 - aRef.y, 0.1, 0.9) };
      eSource = "fallback";
    }

    const rawDx = eRef.x - aRef.x;
    const rawDy = eRef.y - aRef.y;
    const rawLen = Math.hypot(rawDx, rawDy);
    const axX = rawLen > 0.05 ? rawDx / rawLen : 0;
    const axY = rawLen > 0.05 ? rawDy / rawLen : -1;
    const latX = -axY;
    const latY = axX;
    const battleSpan = Math.max(0.16, rawLen);
    const centerX = (aRef.x + eRef.x) / 2;
    const centerY = (aRef.y + eRef.y) / 2;
    const fwdMin = -battleSpan / 2;
    const fwdMax = battleSpan / 2;

    const toLocal = (px, py) => {
      const rx = px - centerX;
      const ry = py - centerY;
      return {
        lat: rx * latX + ry * latY,
        fwd: rx * axX + ry * axY,
      };
    };
    const fromLocal = (lat, fwd) => [
      centerX + lat * latX + fwd * axX,
      centerY + lat * latY + fwd * axY,
    ];

    const LAT_SPREAD_MIN = 0.04;
    const latSpan = (pts) => {
      if (pts.length < 2) return { spread: 0, mid: 0 };
      const ls = pts.map((p) => toLocal(p.x, p.y).lat);
      const mn = Math.min(...ls);
      const mx = Math.max(...ls);
      return { spread: mx - mn, mid: (mn + mx) / 2 };
    };
    const allySp = latSpan(allySpawns);
    const capSp = latSpan(caps);
    let layout, baseHalf, latMid;
    if (allySpawns.length >= 2 && allySp.spread > LAT_SPREAD_MIN) {
      layout = "dual";
      baseHalf = allySp.spread / 2;
      latMid = allySp.mid;
    } else if (caps.length >= 2 && capSp.spread > LAT_SPREAD_MIN) {
      layout = "single-caps";
      baseHalf = capSp.spread / 2;
      latMid = capSp.mid;
    } else {
      layout = "single-axis";
      baseHalf = battleSpan * 0.275;
      latMid = 0;
    }
    baseHalf = clamp(baseHalf, 0.05, Math.min(0.36, battleSpan * 0.45));
    latMid = clamp(latMid, -baseHalf * 0.5, baseHalf * 0.5);

    const ts = !airMode
      ? evaluateTacticalState(
          {
            caps,
            allies,
            allySpawns,
            allyWrecks: opts.allyWrecks,
            dangerZones: activeDangerZones,
            aRef,
            axX,
            axY,
            battleSpan,
            lastCollectiveRevokeAt: opts.lastCollectiveRevokeAt || 0,
          },
          opts.momentumState || null,
          nowMs
        )
      : {
          state: "contested",
          subReason: "air_mode",
          metrics: {
            p75Prog: 0,
            emaP75: 0,
            friendlyCaps: 0,
            totalCaps: caps.length,
            hostileCaps: 0,
            pastCapsRatio: 0,
            currFrontAlive: allies.length,
            peakFrontAlive: allies.length,
            recentFrontLosses: 0,
            sustainedMeltdown: false,
            counterPush: false,
            stalledPush: false,
            maxCapProg: 0.5,
            minFriendlyCapProg: 0.4,
          },
          nextState: opts.momentumState || null,
        };

    const tacState = ts.state;
    const m = ts.metrics;
    const maxCapFwd = fwdMin + (m.maxCapProg || 0.5) * battleSpan;
    const minFriendlyCapFwd = fwdMin + (m.minFriendlyCapProg || 0.4) * battleSpan;
    const emaP75Fwd = fwdMin + (m.emaP75 || 0.5) * battleSpan;

    const gClass = String((playerMeta && playerMeta.groundClass) || "").toLowerCase();
    const mob = String((playerMeta && playerMeta.mobility) || "medium").toLowerCase();
    const isFast = mob === "fast" || gClass === "light_tank";
    const isHeavy = mob === "heavy" || gClass === "heavy_tank";
    const isSupport = gClass === "spaa" || gClass === "tank_destroyer";

    const getTierProfile = (t) => {
      if (t === "conservative") {
        return {
          tier: "conservative",
          expand: 0.86,
          hardLatLimitScale: 1.04,
          dangerMargin: 0.088,
          dangerPush: 0.032,
          dangerRetreatPush: 0.022,
          p1LatMix: 0.52,
          p2LatExtra: 0,
          dzLaneW: 3.4,
          dangerRimW: 6.8,
          dangerCoreW: 9.0,
          travelLenW: 1.15,
          rimRadiusScale: 1.25,
        };
      }
      if (t === "aggressive") {
        return {
          tier: "aggressive",
          expand: isFast ? 1.27 : isHeavy || isSupport ? 1.18 : 1.23,
          hardLatLimitScale: isFast ? 1.32 : 1.26,
          dangerMargin: 0.022,
          dangerPush: 0.012,
          dangerRetreatPush: 0,
          p1LatMix: 0.92,
          p2LatExtra: isFast ? 0.14 : 0.08,
          dzLaneW: 0.75,
          dangerRimW: 2.0,
          dangerCoreW: 5.8,
          travelLenW: 0.15,
          rimRadiusScale: 0.94,
        };
      }
      return {
        tier: "balanced",
        expand: 1.06,
        hardLatLimitScale: 1.15,
        dangerMargin: 0.048,
        dangerPush: 0.020,
        dangerRetreatPush: 0.006,
        p1LatMix: 0.75,
        p2LatExtra: 0,
        dzLaneW: 1.9,
        dangerRimW: 4.0,
        dangerCoreW: 6.5,
        travelLenW: 0.55,
        rimRadiusScale: 1.05,
      };
    };

    const profile = getTierProfile(tier);

    let endFwdMax = fwdMax - battleSpan * (tier === "conservative" ? 0.26 : tier === "aggressive" ? (isFast ? 0.06 : 0.09) : 0.14);
    if (tacState === "stalled_hold") {
      if (tier === "conservative") {
        endFwdMax = clamp(
          Math.min(emaP75Fwd - 0.10 * battleSpan, maxCapFwd - 0.03 * battleSpan),
          fwdMin + 0.24 * battleSpan,
          fwdMax - 0.34 * battleSpan
        );
      } else if (tier === "aggressive") {
        const pushExtra = isFast ? 0.16 : isHeavy || isSupport ? 0.09 : 0.12;
        endFwdMax = clamp(
          Math.max(maxCapFwd + pushExtra * battleSpan, emaP75Fwd + 0.09 * battleSpan),
          fwdMin + 0.48 * battleSpan,
          fwdMax - 0.11 * battleSpan
        );
      } else {
        endFwdMax = clamp(
          Math.max(maxCapFwd + 0.03 * battleSpan, emaP75Fwd - 0.04 * battleSpan),
          fwdMin + 0.36 * battleSpan,
          fwdMax - 0.24 * battleSpan
        );
      }
    } else if (tacState === "dominating") {
      if (tier === "conservative") {
        endFwdMax = clamp(maxCapFwd + 0.05 * battleSpan, fwdMin + 0.42 * battleSpan, fwdMax - 0.24 * battleSpan);
      } else if (tier === "aggressive") {
        endFwdMax = fwdMax - battleSpan * (isFast ? 0.06 : 0.09);
      } else {
        endFwdMax = fwdMax - battleSpan * 0.15;
      }
    }

    const flankLatMag = baseHalf * profile.expand;
    const hardLatLimit = baseHalf * profile.hardLatLimitScale;
    const laneThresh = baseHalf * 0.35;

    const classifyLane = (lat) => {
      const d = lat - latMid;
      if (d < -laneThresh) return "left";
      if (d > laneThresh) return "right";
      return "center";
    };

    const MAP_MIN = 0.04;
    const MAP_MAX = 0.96;
    const boundPt = (pt, fwdHi = fwdMax) => {
      const loc = toLocal(pt[0], pt[1]);
      const w = fromLocal(
        clamp(loc.lat, latMid - flankLatMag, latMid + flankLatMag),
        clamp(loc.fwd, fwdMin, fwdHi)
      );
      return [clamp(w[0], MAP_MIN, MAP_MAX), clamp(w[1], MAP_MIN, MAP_MAX)];
    };

    // Weighted ally density per corridor (discount spawn-lingering allies, emphasize forward units)
    const laneStats = {
      left: { name: "左翼", allyCount: 0, heavyCount: 0, capPull: 0, hasHostileCap: false, hasFriendlyCap: false, hasNeutralCap: false, dangerZones: 0, dangerWrecks: 0 },
      center: { name: "中路", allyCount: 0, heavyCount: 0, capPull: 0, hasHostileCap: false, hasFriendlyCap: false, hasNeutralCap: false, dangerZones: 0, dangerWrecks: 0 },
      right: { name: "右翼", allyCount: 0, heavyCount: 0, capPull: 0, hasHostileCap: false, hasFriendlyCap: false, hasNeutralCap: false, dangerZones: 0, dangerWrecks: 0 },
    };

    for (const a of allies) {
      const iconLow = String(a.icon || "").toLowerCase();
      let classW = 0.85;
      let isHeavyMid = false;
      if (a.ground_class === "spaa" || iconLow.includes("spaa")) {
        classW = 0.3;
      } else if (
        a.ground_class === "heavy_tank" ||
        a.ground_class === "medium_tank" ||
        iconLow.includes("heavy") ||
        iconLow.includes("medium")
      ) {
        classW = 1.0;
        isHeavyMid = true;
      }

      const prog = ((a.x - aRef.x) * axX + (a.y - aRef.y) * axY) / battleSpan;
      const nearSpawn = allySpawns.length > 0 && minDistToPoints([a.x, a.y], allySpawns) < 0.12;
      let progW = 1.0;
      if (prog < 0.18 || nearSpawn) progW = 0.35;
      else if (prog >= 0.32) progW = 1.15;

      const loc = toLocal(a.x, a.y);
      const lane = classifyLane(loc.lat);
      laneStats[lane].allyCount += classW * progW;
      if (isHeavyMid && prog >= 0.18) {
        laneStats[lane].heavyCount += 1;
      }
    }

    const capsByLane = { left: [], center: [], right: [] };
    for (const c of caps) {
      const loc = toLocal(c.x, c.y);
      const lane = classifyLane(loc.lat);
      const hostile = isHostileHex(c.color);
      const friendly = isFriendlyCapHex(c.color);
      if (hostile) laneStats[lane].hasHostileCap = true;
      else if (friendly) laneStats[lane].hasFriendlyCap = true;
      else laneStats[lane].hasNeutralCap = true;
      const pull = hostile ? 1.35 : friendly ? 0.55 : 0.95;
      laneStats[lane].capPull = Math.max(laneStats[lane].capPull, pull);
      capsByLane[lane].push({ cap: c, hostile, friendly, lat: loc.lat, fwd: loc.fwd });
    }

    for (const dz of activeDangerZones) {
      const loc = toLocal(dz.x, dz.y);
      const lane = classifyLane(loc.lat);
      laneStats[lane].dangerZones += 1;
      laneStats[lane].dangerWrecks += Number(dz.count) || 2;
    }

    const lanes = ["left", "center", "right"];
    const dynamicCandidates = [];

    const originLoc = toLocal(origin.x, origin.y);
    const originProg = clamp((originLoc.fwd - fwdMin) / battleSpan, 0, 1.15);
    const isRetreatMode = tacState === "collapse_retreat" && originProg >= 0.42;
    const isFallbackMode = tacState === "collapse_retreat" && originProg < 0.42;
    const routeDir = isRetreatMode ? -1 : 1;

    // Identify main push lane for dominating/follow-main policies
    let mainLane = "center";
    let bestMainStrength = -1;
    for (const l of lanes) {
      const s = laneStats[l];
      const str = s.allyCount + s.heavyCount * 0.8;
      if (str > bestMainStrength) {
        bestMainStrength = str;
        mainLane = l;
      }
    }

    const deflectDanger = (pt, fwdHi = fwdMax) => {
      let [x, y] = boundPt(pt, fwdHi);
      for (const dz of activeDangerZones) {
        const dx = x - dz.x;
        const dy = y - dz.y;
        const d = Math.hypot(dx, dy);
        const safeR = dz.radiusNorm + profile.dangerMargin;
        if (d < safeR) {
          const latProj = dx * latX + dy * latY;
          let sign = latProj >= 0 ? 1 : -1;
          if (Math.abs(latProj) < 0.015) {
            const dzLoc = toLocal(dz.x, dz.y);
            sign = dzLoc.lat >= latMid ? -1 : 1;
          }
          const push = safeR - d + profile.dangerPush;
          const nx = x + sign * latX * push - axX * profile.dangerRetreatPush;
          const ny = y + sign * latY * push - axY * profile.dangerRetreatPush;
          [x, y] = boundPt([nx, ny], fwdHi);
        }
      }
      return [x, y];
    };

    for (const lane of lanes) {
      const st = laneStats[lane];
      const latTarget = lane === "left" ? latMid - flankLatMag : lane === "right" ? latMid + flankLatMag : latMid;
      const isFlank = lane !== "center";

      let endPt;
      const laneCaps = capsByLane[lane];

      if (isRetreatMode) {
        const retreatOffset = tier === "conservative" ? 0.18 : tier === "aggressive" ? 0.04 : 0.11;
        const retreatFwd = clamp(
          minFriendlyCapFwd - retreatOffset * battleSpan,
          fwdMin + 0.14 * battleSpan,
          originLoc.fwd - (tier === "aggressive" ? 0.08 : 0.14) * battleSpan
        );
        endPt = boundPt(fromLocal(latTarget, retreatFwd), originLoc.fwd - 0.05 * battleSpan);
      } else if (isFallbackMode) {
        const fbHi = tier === "conservative" ? 0.38 : tier === "aggressive" ? 0.56 : 0.47;
        const fbOffset = tier === "conservative" ? 0.18 : tier === "aggressive" ? 0.04 : 0.11;
        const fallbackFwd = clamp(
          maxCapFwd - fbOffset * battleSpan,
          fwdMin + 0.20 * battleSpan,
          fwdMin + fbHi * battleSpan
        );
        endPt = boundPt(fromLocal(latTarget, fallbackFwd), endFwdMax);
      } else if (tacState === "dominating") {
        let pushFwd = endFwdMax;
        if (tier === "conservative") {
          pushFwd = Math.min(endFwdMax, maxCapFwd + 0.04 * battleSpan);
        } else if (tier === "balanced") {
          pushFwd = Math.min(endFwdMax, fwdMax - 0.15 * battleSpan);
        } else {
          pushFwd = endFwdMax;
        }
        endPt = boundPt(fromLocal(latTarget, pushFwd), endFwdMax);
      } else if (tacState === "stalled_hold") {
        let stallFwd = endFwdMax;
        if (tier === "conservative") {
          stallFwd = clamp(endFwdMax - 0.03 * battleSpan, fwdMin + 0.24 * battleSpan, endFwdMax);
        } else if (tier === "aggressive") {
          const bonus = (st.hasHostileCap || st.allyCount <= 1.1 ? 0.03 : -0.02) * battleSpan;
          stallFwd = clamp(endFwdMax + bonus, fwdMin + 0.46 * battleSpan, fwdMax - 0.10 * battleSpan);
        }
        endPt = boundPt(fromLocal(latTarget, stallFwd), endFwdMax);
      } else if (laneCaps.length > 0) {
        laneCaps.sort((a, b) => Number(b.hostile) - Number(a.hostile));
        const chosen = laneCaps[0];
        const chosenFwd = chosen.fwd;
        let targetFwd = chosenFwd;
        let latOffset = (latTarget - latMid) * 0.14;
        if (tier === "conservative") {
          targetFwd = Math.max(fwdMin + 0.22 * battleSpan, chosenFwd - 0.12 * battleSpan);
          latOffset = (latTarget - latMid) * 0.06;
        } else if (tier === "aggressive") {
          const depthShift = isFast ? 0.14 : isHeavy || isSupport ? 0.07 : 0.10;
          targetFwd = Math.min(endFwdMax, chosenFwd + depthShift * battleSpan);
          latOffset = (latTarget - latMid) * 0.28;
        }
        const rawEnd = fromLocal(clamp(chosen.lat + latOffset, latMid - flankLatMag, latMid + flankLatMag), targetFwd);
        endPt = boundPt(rawEnd, endFwdMax);
      } else {
        const endFwdFrac =
          tier === "conservative"
            ? 0.38
            : tier === "aggressive"
              ? isFast ? 0.72 : isHeavy || isSupport ? 0.60 : 0.66
              : 0.54;
        const endFwd = fwdMin + endFwdFrac * battleSpan;
        endPt = boundPt(fromLocal(latTarget, endFwd), endFwdMax);
      }

      let endLoc = toLocal(endPt[0], endPt[1]);
      // Directional monotonic guard: prevent backward fold when advancing
      if (routeDir === 1 && endLoc.fwd < originLoc.fwd + battleSpan * 0.08) {
        if (originLoc.fwd < endFwdMax - 0.04) {
          const targetFwd = Math.min(endFwdMax, originLoc.fwd + battleSpan * 0.12);
          endPt = boundPt(fromLocal(endLoc.lat, targetFwd), endFwdMax);
          endLoc = toLocal(endPt[0], endPt[1]);
        } else {
          const holdFwd = clamp(originLoc.fwd + 0.02 * battleSpan, fwdMin, fwdMax - 0.04 * battleSpan);
          endPt = boundPt(fromLocal(latTarget, holdFwd), fwdMax - 0.04 * battleSpan);
          endLoc = toLocal(endPt[0], endPt[1]);
        }
      }

      const p1Fwd = originLoc.fwd + (endLoc.fwd - originLoc.fwd) * 0.34;
      const p2Fwd = originLoc.fwd + (endLoc.fwd - originLoc.fwd) * 0.68;

      const p1Lat = originLoc.lat * (1 - profile.p1LatMix) + latTarget * profile.p1LatMix;
      const p2LatBase = latTarget + (lane === "left" ? -1 : lane === "right" ? 1 : 0) * baseHalf * profile.p2LatExtra;
      const rawP1 = fromLocal(p1Lat, p1Fwd);
      const rawP2 = fromLocal(clamp(p2LatBase, latMid - flankLatMag, latMid + flankLatMag), p2Fwd);

      const p0 = [clamp(origin.x, MAP_MIN, MAP_MAX), clamp(origin.y, MAP_MIN, MAP_MAX)];
      const fwdCeiling = isRetreatMode ? originLoc.fwd : routeDir === 1 ? Math.max(originLoc.fwd + 0.02, endLoc.fwd) : fwdMax;
      let p1 = deflectDanger(rawP1, fwdCeiling);
      let p2 = deflectDanger(rawP2, fwdCeiling);
      let p3 = boundPt(
        deflectDanger(endPt, isRetreatMode ? originLoc.fwd - 0.04 * battleSpan : endFwdMax),
        isRetreatMode ? originLoc.fwd - 0.04 * battleSpan : endFwdMax
      );

      // Enforce monotonic fwd ordering on control points
      const enforceFwdOrder = (pts) => {
        const f0 = toLocal(pts[0][0], pts[0][1]).fwd;
        const f3 = toLocal(pts[3][0], pts[3][1]).fwd;
        for (const [idx, frac] of [[1, 0.34], [2, 0.68]]) {
          const L = toLocal(pts[idx][0], pts[idx][1]);
          let f = L.fwd;
          if (routeDir === 1) {
            if (f < f0 || f > f3) f = f0 + (f3 - f0) * frac;
          } else {
            if (f > f0 || f < f3) f = f0 + (f3 - f0) * frac;
          }
          pts[idx] = boundPt(fromLocal(L.lat, f), fwdMax);
        }
      };

      const ctrlPts = [p0, p1, p2, p3];
      enforceFwdOrder(ctrlPts);

      for (let it = 0; it < 3; it++) {
        const s = sampleCurve(ctrlPts, 12);
        let maxDev = 0;
        for (const q of s) {
          maxDev = Math.max(maxDev, Math.abs(toLocal(q[0], q[1]).lat - latMid));
        }
        if (maxDev <= hardLatLimit) break;
        const k = (hardLatLimit / maxDev) * 0.98;
        for (const i of [1, 2]) {
          const L = toLocal(ctrlPts[i][0], ctrlPts[i][1]);
          ctrlPts[i] = fromLocal(latMid + (L.lat - latMid) * k, L.fwd);
        }
      }
      const sampled = sampleCurve(ctrlPts, 10);

      let dangerCoreHits = 0;
      let dangerHeavyCoreHits = 0;
      let dangerRimHits = 0;
      for (const dz of activeDangerZones) {
        let hitCore = false;
        let hitRim = false;
        for (const p of sampled) {
          const dist = Math.hypot(p[0] - dz.x, p[1] - dz.y);
          if (dist <= dz.radiusNorm * 0.78) {
            hitCore = true;
            break;
          }
          if (dist <= dz.radiusNorm * profile.rimRadiusScale) {
            hitRim = true;
          }
        }
        if (hitCore) {
          dangerCoreHits += 1;
          if (Number(dz.count) >= 4) dangerHeavyCoreHits += 1;
        } else if (hitRim) {
          dangerRimHits += 1;
        }
      }
      const dangerPenalty =
        st.dangerZones * profile.dzLaneW +
        dangerRimHits * profile.dangerRimW +
        dangerCoreHits * profile.dangerCoreW +
        dangerHeavyCoreHits * 1.6;
      const travelLen = Math.hypot(ctrlPts[1][0] - ctrlPts[0][0], ctrlPts[1][1] - ctrlPts[0][1]) +
        Math.hypot(ctrlPts[3][0] - ctrlPts[1][0], ctrlPts[3][1] - ctrlPts[1][1]);

      let score = 0;
      let policy = "contested_standard";
      let reasonTag = `可走${st.name}支援 · 交叉火力`;
      const ac = st.allyCount;

      if (isRetreatMode) {
        policy = "tactical_retreat";
        if (tier === "conservative") {
          score = 3.2 + Math.min(3.0, ac * 0.85) + (st.hasFriendlyCap ? 0.9 : 0) - dangerPenalty;
          reasonTag = `前线减员过快 · 经${st.name}深退二线掩护`;
        } else if (tier === "aggressive") {
          score = 2.8 + (isFlank ? 1.1 : 0.2) + (dangerCoreHits === 0 ? 0.9 : 0) - dangerPenalty * 0.85;
          reasonTag = `前线减员过快 · 退守${st.name}侧翼反打位`;
        } else {
          score = 3.0 + Math.min(2.4, ac * 0.6) - dangerPenalty;
          if (!isFlank) score += 0.3;
          reasonTag = `前线减员过快 · 经${st.name}收缩二线重整`;
        }
      } else if (isFallbackMode) {
        policy = "defensive_fallback";
        if (tier === "conservative") {
          score = 2.8 + Math.min(2.6, ac * 0.75) + (st.hasFriendlyCap ? 0.8 : 0) - dangerPenalty;
          reasonTag = `前线速减 · 依托${st.name}二线稳守`;
        } else if (tier === "aggressive") {
          score = 2.4 + (isFlank ? 1.2 : 0.3) + (st.hasHostileCap ? 0.6 : 0) - dangerPenalty * 0.85;
          reasonTag = `前线速减 · ${st.name}侧翼卡位截击`;
        } else {
          score = 2.5 + Math.min(2.0, ac * 0.5) - dangerPenalty;
          reasonTag = `前线速减 · ${st.name}二线卡位止损`;
        }
      } else if (tacState === "stalled_hold") {
        if (tier === "conservative") {
          policy = "hold_push";
          score = 2.2 - dangerPenalty - travelLen * profile.travelLenW;
          if (ac >= 1.0 && ac <= 3.6) score += 2.4 + st.heavyCount * 1.1;
          else if (ac < 0.8) score -= 2.2;
          else score -= (ac - 3.4) * 1.0;
          if (st.hasFriendlyCap) score += 0.9;
          if (!isFlank) score += 0.4;
          reasonTag =
            ts.subReason === "counter_push"
              ? `战线略微反推 · ${st.name}二线稳固架枪`
              : `推进受阻 · 依托${st.name}友军二线架点`;
        } else if (tier === "aggressive") {
          policy = isFlank ? "fast_flank_cut" : "spawn_cutoff";
          score = 2.0 - dangerPenalty - travelLen * profile.travelLenW;
          if (ac <= 1.1) score += 3.8 + (isFast ? 1.5 : isHeavy || isSupport ? 0.3 : 0.9);
          else if (ac < 2.0) score += 1.0;
          else score -= (ac - 1.6) * 1.8;
          if (st.hasHostileCap) score += 2.6;
          if (isFlank && dangerCoreHits === 0) score += 1.3;
          reasonTag = st.hasHostileCap
            ? `推进受阻 · ${st.name}强插敌点破局`
            : ac <= 1.1
              ? `推进受阻 · ${st.name}空虚缺口浅纵深切入`
              : `推进受阻 · ${st.name}侧翼主动破局`;
        } else {
          policy = isFlank ? "spawn_cutoff" : "hold_push";
          score = 2.1 + (isFlank ? 0.9 : 0.4) - dangerPenalty - travelLen * profile.travelLenW;
          if (ac >= 4.0) score -= (ac - 3.0) * 1.2;
          else if (ac >= 1.2 && ac <= 3.2) score += 0.9;
          if (st.hasHostileCap) score += 0.8;
          reasonTag =
            ts.subReason === "counter_push"
              ? `战线略微反推 · 稳固${st.name}卡位`
              : `正面推进受阻 · 转${st.name}掩体架点`;
        }
      } else if (tacState === "dominating") {
        const capTag = m.totalCaps > 0 && m.friendlyCaps === m.totalCaps ? "三点全控" : "过点压制";
        if (tier === "conservative") {
          policy = "spawn_cutoff";
          score = 2.5 + (isFlank ? 0.7 : 0.9) + Math.min(2.0, ac * 0.45) + (st.hasFriendlyCap ? 0.6 : 0) - dangerPenalty;
          reasonTag = `优势稳控 · ${st.name}二线防反打`;
        } else if (tier === "aggressive") {
          if (isFlank && dangerCoreHits === 0) {
            policy = "fast_flank_cut";
            score = 5.6 + (lane !== mainLane ? 1.1 : 0.3) + (isFast ? 1.0 : 0) - dangerPenalty;
            reasonTag = `${capTag} · ${st.name}外翼深切断援`;
          } else {
            policy = lane === mainLane ? "follow_main_push" : "fast_flank_cut";
            score = 3.8 + (lane !== mainLane ? 0.6 : 0.2) - dangerPenalty;
            reasonTag = `${capTag} · ${st.name}纵深压制`;
          }
        } else {
          if (lane === mainLane) {
            policy = "follow_main_push";
            score = 5.4 + Math.min(1.5, ac * 0.15) - dangerPenalty;
            reasonTag = `${capTag} · 随主力顺${st.name}稳步前压`;
          } else if (isFlank && dangerCoreHits === 0) {
            policy = "spawn_cutoff";
            score = 3.8 - dangerPenalty;
            reasonTag = `${capTag} · ${st.name}侧翼切入封锁`;
          } else {
            policy = "spawn_cutoff";
            score = 2.0 - dangerPenalty;
            reasonTag = `${st.name}侧翼推进支援`;
          }
        }
      } else {
        // Conventional CONTESTED / DEFENSIVE corridor scoring
        if (tier === "conservative") {
          if (ac >= 1.0 && ac <= 3.6) {
            score += 2.6 + st.heavyCount * 1.4;
          } else if (ac < 0.8) {
            score -= 2.4;
          } else if (ac <= 1.0) {
            score += 0.6;
          } else {
            score -= (ac - 3.4) * 1.4;
          }
          if (st.hasFriendlyCap) score += 0.9;
          score += st.capPull * 0.55;
          score -= dangerPenalty;
          score -= travelLen * profile.travelLenW;
          reasonTag =
            ac >= 1.0
              ? `保守控线 · ${st.name}依托友军二线架点`
              : `保守控线 · ${st.name}谨慎外线警戒`;
        } else if (tier === "aggressive") {
          policy = isFlank ? "fast_flank_cut" : "contested_standard";
          if (ac <= 1.1) {
            score += 4.5 + (isFast ? 1.8 : isHeavy || isSupport ? 0.4 : 1.0) + (isFlank ? 1.4 : 0);
          } else if (ac < 2.2) {
            score += 1.0 + (isFlank ? 0.6 : 0);
          } else {
            score -= 1.6 + (ac - 1.8) * 2.1;
          }
          if (st.hasHostileCap) score += 2.4;
          if (st.hasNeutralCap) score += 1.0;
          score += st.capPull * 1.45;
          score -= dangerPenalty;
          score -= travelLen * profile.travelLenW;
          reasonTag = st.hasHostileCap
            ? `激进穿插 · ${st.name}直切敌点侧后`
            : ac <= 1.1
              ? `激进穿插 · ${st.name}空虚外翼深切`
              : `激进压迫 · ${st.name}前压拉扯`;
        } else {
          if (ac <= 1.0) {
            score += 1.8 + (isFast ? 0.6 : 0) + (isFlank ? 0.3 : 0);
          } else if (ac < 3.2) {
            score += 1.4 + st.heavyCount * 0.6;
          } else {
            score -= 1.4 + (ac - 3.0) * 1.8;
          }
          score += st.capPull * 1.4;
          score -= dangerPenalty;
          score -= travelLen * profile.travelLenW;
          if (ac <= 1.0) {
            reasonTag = isFlank ? `均衡补防 · ${st.name}空间较大可补位` : `均衡推进 · ${st.name}缺口适度补位`;
          } else if (ac >= 3.2) {
            reasonTag = `均衡推进 · ${st.name}偏挤谨慎跟进`;
          } else {
            reasonTag = `均衡推进 · 沿${st.name}协同交叉火力`;
          }
        }
      }

      dynamicCandidates.push({
        id: `dyn:${lane}`,
        lane,
        laneName: st.name,
        tier,
        allyCount: ac,
        points: ctrlPts,
        score,
        policy,
        reason: reasonTag,
      });
    }

    dynamicCandidates.sort((a, b) => b.score - a.score);
    const ranked = dynamicCandidates.filter((c) => Number.isFinite(c.score));
    const primary = ranked[0] || null;
    let alternate = null;
    if (primary) {
      const pEnd = primary.points[primary.points.length - 1];
      const validAlts = ranked.slice(1).filter((cand) => {
        if (cand.lane === primary.lane) return false;
        const cEnd = cand.points[cand.points.length - 1];
        return Math.hypot(pEnd[0] - cEnd[0], pEnd[1] - cEnd[1]) >= baseHalf * 0.45;
      });
      if (primary.policy === "fast_flank_cut") {
        alternate = validAlts.find((c) => c.policy === "follow_main_push") || validAlts[0] || null;
      } else {
        alternate = validAlts[0] || null;
      }
    }

    const bestDyn = primary;
    if (bestDyn && (tacState === "contested" || tacState === "defensive")) {
      const avoidDangerLane = lanes
        .filter((l) => l !== bestDyn.lane && laneStats[l].dangerWrecks > 0)
        .map((l) => ({ lane: l, ...laneStats[l] }))
        .sort((a, b) => b.dangerWrecks - a.dangerWrecks)[0];
      const crowdedLane = lanes
        .filter((l) => l !== bestDyn.lane && laneStats[l].allyCount >= 3.0)
        .map((l) => ({ lane: l, ...laneStats[l] }))
        .sort((a, b) => b.allyCount - a.allyCount)[0];

      const chosenSt = laneStats[bestDyn.lane];
      if (tier === "conservative" && avoidDangerLane) {
        bestDyn.reason = `保守避险(${avoidDangerLane.name}高危) · ${bestDyn.laneName}二线稳守`;
      } else if (tier === "aggressive" && avoidDangerLane && chosenSt.allyCount <= 1.1) {
        bestDyn.reason = `绕开${avoidDangerLane.name}高危 · ${bestDyn.laneName}外翼深切`;
      } else if (avoidDangerLane && chosenSt.allyCount <= 1.0) {
        bestDyn.reason = `避开${avoidDangerLane.name}高危 · 可走${bestDyn.laneName}补防`;
      } else if (avoidDangerLane) {
        bestDyn.reason = `避开${avoidDangerLane.name}高危 · 可走${bestDyn.laneName}支援`;
      } else if (crowdedLane && chosenSt.allyCount <= 1.0) {
        bestDyn.reason = `避开${crowdedLane.name}偏挤 · ${bestDyn.laneName}可补防`;
      }
      bestDyn._avoidDangerLane = avoidDangerLane || null;
      bestDyn._crowdedLane = crowdedLane || null;
    }
    if (primary) {
      primary.role = "primary";
      const tierBadge = tier === "conservative" ? "[保守]" : tier === "aggressive" ? "[激进]" : "[平衡]";
      const prefix = primary.policy === "tactical_retreat" ? `★ 战术回撤${tierBadge}` : `★ 推荐${tierBadge}`;
      primary.label = `${prefix} · ${primary.reason}`;
    }
    if (alternate) {
      alternate.role = "alternate";
      if (isRetreatMode) {
        alternate.label = `备选 · 后撤依托${alternate.laneName}掩体`;
      } else if (tacState === "stalled_hold") {
        alternate.label =
          tier === "conservative"
            ? `备选 · ${alternate.laneName}二线协防`
            : tier === "aggressive"
              ? `备选 · ${alternate.laneName}侧翼牵制`
              : `备选 · ${alternate.laneName}侧翼防反推`;
      } else {
        alternate.label = `备选 · ${alternate.reason}`;
      }
    }
    const dynamicRoutes = [];
    if (alternate) dynamicRoutes.push(alternate); // drawn first => below primary
    if (primary) dynamicRoutes.push(primary);

    const ids = new Set();

    const vName = playerMeta && playerMeta.shortName ? playerMeta.shortName : airMode ? "当前战机" : "当前载具";
    const unitNoun = airMode ? "机" : "人";
    const modePrefix = airMode ? "空域 " : "";
    const tierTag = tier === "conservative" ? "保守" : tier === "aggressive" ? "激进" : "平衡";
    const summary = `${modePrefix}左${laneStats.left.allyCount.toFixed(1)}/中${laneStats.center.allyCount.toFixed(1)}/右${laneStats.right.allyCount.toFixed(1)}${unitNoun}`;
    let tip = "";
    if (bestDyn) {
      if (tacState === "collapse_retreat") {
        tip = `${vName} (${summary} · 前线速减) · [${tierTag}] ${bestDyn.reason}`;
      } else if (tacState === "stalled_hold") {
        tip = `${vName} (${summary} · 推进受阻) · [${tierTag}] ${bestDyn.reason}`;
      } else if (tacState === "dominating") {
        const capTag = m.totalCaps > 0 && m.friendlyCaps === m.totalCaps ? "三点全控" : "优势压制";
        tip = `${vName} (${summary} · ${capTag}) · [${tierTag}] ${bestDyn.reason}`;
      } else {
        tip = `${vName} (${summary}) · [${tierTag}] ${bestDyn.reason}`;
      }
    }

    return {
      ids,
      dynamicRoutes,
      allCandidates: dynamicCandidates,
      bestId: primary ? primary.id : "",
      alternateId: alternate ? alternate.id : "",
      tip,
      tacticalState: tacState,
      subReason: ts.subReason,
      policy: primary ? primary.policy : "",
      nextMomentumState: ts.nextState,
      momentumMetrics: m,
      geometry: {
        layout,
        baseHalf,
        flankLatMag,
        hardLatLimit,
        latMid,
        aRef,
        eRef,
        eSource,
        center: { x: centerX, y: centerY },
        axis: { x: axX, y: axY },
        lat: { x: latX, y: latY },
        fwdMin,
        fwdMax,
        endFwdMax,
      },
    };
  }

  function scoreLayerForLayout(layer, matchedLayout, objects) {
    if (!layer || !matchedLayout) return 0;
    const text = `${layer.id || ""} ${layer.name || ""} ${layer.file || ""}`.toLowerCase();
    let score = 0;
    const mode = matchedLayout.mode || "unknown";
    if (mode === "domination" && /(dom|三点|支配)/.test(text)) score += 6;
    else if (mode === "battle" && /(bttl|battle|双基地|战区)/.test(text)) score += 6;
    else if (mode === "conquest" && /(conq|单点)/.test(text)) score += 6;

    const scale = matchedLayout.scale_variant || "";
    if (scale === "compact" && /(城区|小图|compact)/.test(text)) score += 4;
    else if (scale === "large" && /(大图|大东欧|欧洲省|province|large)/.test(text)) score += 4;

    if (Array.isArray(layer.elements) && layer.elements.length > 0 && Array.isArray(objects)) {
      const caps = objects.filter((o) => o && o.role === "capture_zone" && typeof o.x === "number" && typeof o.y === "number");
      if (caps.length > 0) {
        let nearCount = 0;
        for (const el of layer.elements) {
          const pts = Array.isArray(el?.points) ? el.points : el?.point ? [el.point] : [];
          for (const pt of pts) {
            if (!Array.isArray(pt) || pt.length < 2) continue;
            if (caps.some((c) => Math.hypot(pt[0] - c.x, pt[1] - c.y) <= 0.14)) {
              nearCount++;
              break;
            }
          }
        }
        if (nearCount > 0) score += Math.min(5, nearCount);
      }
    }
    return score;
  }

  function clipLineToBox(cx, cy, dx, dy, minV, maxV) {
    if (Math.abs(dx) < 1e-8 && Math.abs(dy) < 1e-8) return null;
    let tMin = -Infinity;
    let tMax = Infinity;
    if (Math.abs(dx) >= 1e-8) {
      const tx1 = (minV - cx) / dx;
      const tx2 = (maxV - cx) / dx;
      tMin = Math.max(tMin, Math.min(tx1, tx2));
      tMax = Math.min(tMax, Math.max(tx1, tx2));
    } else if (cx < minV || cx > maxV) {
      return null;
    }
    if (Math.abs(dy) >= 1e-8) {
      const ty1 = (minV - cy) / dy;
      const ty2 = (maxV - cy) / dy;
      tMin = Math.max(tMin, Math.min(ty1, ty2));
      tMax = Math.min(tMax, Math.max(ty1, ty2));
    } else if (cy < minV || cy > maxV) {
      return null;
    }
    if (!Number.isFinite(tMin) || !Number.isFinite(tMax) || tMax <= tMin) return null;
    return [
      [cx + dx * tMin, cy + dy * tMin],
      [cx + dx * tMax, cy + dy * tMax],
    ];
  }

  /**
   * Unified two-phase Air Combat Frontline & Double Yellow Threat Band:
   * - Phase 1 ("static"): before main non-bomber forces enter the band (or solo test flight / scouts),
   *   both frontlinePoints and the double yellow lines stay strictly straight along the opposing spawn midline.
   * - Phase 2 ("dynamic"): once main fighter/attacker forces enter the band (with enter/exit hysteresis)
   *   or air combat events occur, smoothly blends into a curved dynamic frontline and expands symmetrically
   *   along each node's unit normal by +/- halfW.
   */
  function computeAirThreatBand(objects, prevState, options) {
    const list = Array.isArray(objects) ? objects : [];
    const opts = options || {};
    const nowMs = Number.isFinite(opts.nowMs) ? opts.nowMs : Date.now();
    const widthPct = clamp(Number.isFinite(opts.widthPct) ? opts.widthPct : 12, 4, 30);
    const offsetPct = clamp(Number.isFinite(opts.offsetPct) ? opts.offsetPct : 0, -30, 30);
    const hudCombatActive = Boolean(opts.hudCombatActive);

    const allyAnchors = [];
    const enemyAnchors = [];
    const allyFighters = [];
    const enemyFighters = [];

    for (const o of list) {
      if (!o || typeof o.x !== "number" || typeof o.y !== "number") continue;
      if (isDroneVehicle("", o)) continue;
      const typeLow = String(o.type || "").toLowerCase();
      const iconLow = String(o.icon || "").toLowerCase();
      const isAirSpawn = /fighter|bomber|assault|heli|airfield/.test(`${typeLow} ${iconLow}`);

      if (o.role === "spawn_ally" || (o.role === "airfield" && !isHostileHex(o.color))) {
        if (isAirSpawn || o.role === "airfield") allyAnchors.push(o);
      } else if (o.role === "spawn_enemy" || (o.role === "airfield" && isHostileHex(o.color))) {
        if (isAirSpawn || o.role === "airfield") enemyAnchors.push(o);
      } else if (o.role === "ally" || o.role === "player") {
        if (isAirUnit(o) && !isBomberUnit(o)) allyFighters.push(o);
      } else if (o.role === "enemy") {
        if (isAirUnit(o) && !isBomberUnit(o)) enemyFighters.push(o);
      }
    }

    const meanPts = (arr) => ({
      x: arr.reduce((s, p) => s + p.x, 0) / arr.length,
      y: arr.reduce((s, p) => s + p.y, 0) / arr.length,
    });

    let aCenter = allyAnchors.length > 0 ? meanPts(allyAnchors) : null;
    let eCenter = enemyAnchors.length > 0 ? meanPts(enemyAnchors) : null;
    if (!aCenter && eCenter) {
      aCenter = { x: clamp(1 - eCenter.x, 0.05, 0.95), y: clamp(1 - eCenter.y, 0.05, 0.95) };
    } else if (aCenter && !eCenter) {
      eCenter = { x: clamp(1 - aCenter.x, 0.05, 0.95), y: clamp(1 - aCenter.y, 0.05, 0.95) };
    } else if (!aCenter && !eCenter) {
      if (allyFighters.length === 0 || enemyFighters.length === 0) return null;
      aCenter = meanPts(allyFighters);
      eCenter = meanPts(enemyFighters);
    }

    const dx = eCenter.x - aCenter.x;
    const dy = eCenter.y - aCenter.y;
    const span = Math.hypot(dx, dy);
    if (!Number.isFinite(span) || span < 0.06) return null;

    const axX = dx / span;
    const axY = dy / span;
    const latX = -axY;
    const latY = axX;
    const midX = (aCenter.x + eCenter.x) / 2;
    const midY = (aCenter.y + eCenter.y) / 2;

    const projFwd = (p) => (p.x - midX) * axX + (p.y - midY) * axY;
    const projLat = (p) => (p.x - midX) * latX + (p.y - midY) * latY;

    const midClip = clipLineToBox(midX, midY, latX, latY, 0.03, 0.97);
    if (!midClip) return null;
    const latA = (midClip[0][0] - midX) * latX + (midClip[0][1] - midY) * latY;
    const latB = (midClip[1][0] - midX) * latX + (midClip[1][1] - midY) * latY;
    const latMin = Math.min(latA, latB);
    const latMax = Math.max(latA, latB);

    const nodeCount = 15;
    const staticCurve = [];
    const latCoords = [];
    for (let i = 0; i < nodeCount; i++) {
      const t = i / (nodeCount - 1);
      const l = latMin + (latMax - latMin) * t;
      latCoords.push(l);
      staticCurve.push([clamp(midX + latX * l, 0.02, 0.98), clamp(midY + latY * l, 0.02, 0.98)]);
    }

    // Two-phase state machine with non-bomber main force detection and hysteresis
    const initHalfW = Math.max(0.025, (widthPct / 100) * Math.max(0.55, span) * 0.5);
    const entryHalfW = Math.max(initHalfW * 1.15, span * 0.14);
    const holdHalfW = entryHalfW * 1.35;

    const allyInBand = allyFighters.filter((a) => projFwd(a) >= -entryHalfW).length;
    const enemyInBand = enemyFighters.filter((e) => projFwd(e) <= entryHalfW).length;
    const allyMainIn =
      allyFighters.length >= 2 && (allyInBand >= 2 || allyInBand / allyFighters.length >= 0.4);
    const enemyMainIn =
      enemyFighters.length >= 2 && (enemyInBand >= 2 || enemyInBand / enemyFighters.length >= 0.4);
    const bothMainEntered = allyMainIn && enemyMainIn;

    const contactThresh = Math.max(0.11, span * 0.24);
    const closePairs = [];
    const closeAllySet = new Set();
    const closeEnemySet = new Set();
    for (let ai = 0; ai < allyFighters.length; ai++) {
      const a = allyFighters[ai];
      for (let ei = 0; ei < enemyFighters.length; ei++) {
        const e = enemyFighters[ei];
        const d = Math.hypot(a.x - e.x, a.y - e.y);
        if (d <= contactThresh) {
          closePairs.push({ d, a, e });
          closeAllySet.add(ai);
          closeEnemySet.add(ei);
        }
      }
    }
    closePairs.sort((p, q) => p.d - q.d);
    const multiDogfight = closeAllySet.size >= 2 && closeEnemySet.size >= 2;
    const hasAirCombatEvent = hudCombatActive && allyFighters.length >= 1 && enemyFighters.length >= 1;

    const rawEnter = bothMainEntered || multiDogfight || hasAirCombatEvent;
    const allyInHold = allyFighters.filter((a) => projFwd(a) >= -holdHalfW).length;
    const enemyInHold = enemyFighters.filter((e) => projFwd(e) <= holdHalfW).length;
    const rawHold = (allyInHold >= 1 && enemyInHold >= 1) || closePairs.length >= 1 || hasAirCombatEvent;

    const prevEngaged = Boolean(prevState && prevState.engaged);
    let enterHoldSince = prevState && Number.isFinite(prevState.enterHoldSince) ? prevState.enterHoldSince : 0;
    let lastContactAt = prevState && Number.isFinite(prevState.lastContactAt) ? prevState.lastContactAt : 0;
    let engaged = prevEngaged;

    if (!prevEngaged) {
      if (hasAirCombatEvent) {
        engaged = true;
        enterHoldSince = enterHoldSince || nowMs;
        lastContactAt = nowMs;
      } else if (rawEnter) {
        if (!enterHoldSince) enterHoldSince = nowMs;
        if (nowMs - enterHoldSince >= 1500) {
          engaged = true;
          lastContactAt = nowMs;
        }
      } else {
        enterHoldSince = 0;
      }
    } else {
      if (rawHold) {
        lastContactAt = nowMs;
      } else if (nowMs - lastContactAt >= 12000) {
        engaged = false;
        enterHoldSince = 0;
      }
    }

    const targetBlend = engaged ? 1 : 0;
    let blend = targetBlend;
    if (prevState && Number.isFinite(prevState.blend)) {
      blend = prevState.blend + (targetBlend - prevState.blend) * 0.16;
      if (Math.abs(blend - targetBlend) < 0.01) {
        blend = targetBlend;
      }
    }

    // Dynamic curved frontline along the 15 lateral slices (used in Phase 2 / transition)
    const allyLocals = allyFighters.map((u) => ({ lat: projLat(u), fwd: projFwd(u) }));
    const enemyLocals = enemyFighters.map((u) => ({ lat: projLat(u), fwd: projFwd(u) }));

    let globalFwd = 0;
    if (closePairs.length > 0) {
      const topPairs = closePairs.slice(0, 4);
      globalFwd = topPairs.reduce((s, p) => s + 0.5 * (projFwd(p.a) + projFwd(p.e)), 0) / topPairs.length;
    } else if (allyLocals.length > 0 && enemyLocals.length > 0) {
      const topA = allyLocals.map((u) => u.fwd).sort((a, b) => b - a).slice(0, 3);
      const topE = enemyLocals.map((u) => u.fwd).sort((a, b) => a - b).slice(0, 3);
      globalFwd =
        (topA.reduce((s, v) => s + v, 0) / topA.length + topE.reduce((s, v) => s + v, 0) / topE.length) * 0.5;
    }
    globalFwd = clamp(globalFwd, -span * 0.32, span * 0.32);

    const sliceW = Math.max(0.06, (latMax - latMin) * 0.16);
    const rawSliceFwds = new Array(nodeCount).fill(null);
    for (let i = 0; i < nodeCount; i++) {
      const lTarget = latCoords[i];
      const aSlice = allyLocals.filter((u) => Math.abs(u.lat - lTarget) <= sliceW).map((u) => u.fwd).sort((a, b) => b - a);
      const eSlice = enemyLocals.filter((u) => Math.abs(u.lat - lTarget) <= sliceW).map((u) => u.fwd).sort((a, b) => a - b);
      if (aSlice.length > 0 && eSlice.length > 0) {
        const aTop = aSlice.slice(0, 2);
        const eTop = eSlice.slice(0, 2);
        const aV = aTop.reduce((s, v) => s + v, 0) / aTop.length;
        const eV = eTop.reduce((s, v) => s + v, 0) / eTop.length;
        rawSliceFwds[i] = (aV + eV) * 0.5;
      } else if (aSlice.length > 0) {
        rawSliceFwds[i] = (aSlice[0] + globalFwd) * 0.5;
      } else if (eSlice.length > 0) {
        rawSliceFwds[i] = (eSlice[0] + globalFwd) * 0.5;
      }
    }

    const filledFwds = new Array(nodeCount);
    for (let i = 0; i < nodeCount; i++) {
      if (rawSliceFwds[i] !== null) {
        filledFwds[i] = rawSliceFwds[i];
      } else {
        let lIdx = -1;
        let rIdx = -1;
        for (let k = i - 1; k >= 0; k--) {
          if (rawSliceFwds[k] !== null) {
            lIdx = k;
            break;
          }
        }
        for (let k = i + 1; k < nodeCount; k++) {
          if (rawSliceFwds[k] !== null) {
            rIdx = k;
            break;
          }
        }
        if (lIdx >= 0 && rIdx >= 0) {
          const t = (i - lIdx) / (rIdx - lIdx);
          filledFwds[i] = rawSliceFwds[lIdx] + (rawSliceFwds[rIdx] - rawSliceFwds[lIdx]) * t;
        } else if (lIdx >= 0) {
          filledFwds[i] = rawSliceFwds[lIdx] * 0.65 + globalFwd * 0.35;
        } else if (rIdx >= 0) {
          filledFwds[i] = rawSliceFwds[rIdx] * 0.65 + globalFwd * 0.35;
        } else {
          filledFwds[i] = globalFwd;
        }
      }
      filledFwds[i] = clamp(filledFwds[i], -span * 0.38, span * 0.38);
    }

    // Two passes of 3-point spatial smoothing
    let smoothFwds = filledFwds;
    for (let pass = 0; pass < 2; pass++) {
      const next = new Array(nodeCount);
      for (let i = 0; i < nodeCount; i++) {
        const p = smoothFwds[Math.max(0, i - 1)];
        const c = smoothFwds[i];
        const n = smoothFwds[Math.min(nodeCount - 1, i + 1)];
        next[i] = clamp(0.25 * p + 0.5 * c + 0.25 * n, -span * 0.38, span * 0.38);
      }
      smoothFwds = next;
    }

    const rawDynamicCurve = [];
    for (let i = 0; i < nodeCount; i++) {
      const l = latCoords[i];
      const f = smoothFwds[i];
      rawDynamicCurve.push([
        clamp(midX + latX * l + axX * f, 0.02, 0.98),
        clamp(midY + latY * l + axY * f, 0.02, 0.98),
      ]);
    }

    let smoothedDynamicCurve = rawDynamicCurve;
    if (
      prevState &&
      Array.isArray(prevState.smoothedDynamicCurve) &&
      prevState.smoothedDynamicCurve.length === nodeCount
    ) {
      const emaAlpha = 0.18;
      smoothedDynamicCurve = rawDynamicCurve.map((pt, idx) => [
        prevState.smoothedDynamicCurve[idx][0] + (pt[0] - prevState.smoothedDynamicCurve[idx][0]) * emaAlpha,
        prevState.smoothedDynamicCurve[idx][1] + (pt[1] - prevState.smoothedDynamicCurve[idx][1]) * emaAlpha,
      ]);
    }

    // Unified frontline points: static midline in Phase 1, smoothly blended to curved frontline in Phase 2
    const frontlinePoints = staticCurve.map((stPt, i) => {
      if (blend <= 0) return [stPt[0], stPt[1]];
      if (blend >= 1) return [smoothedDynamicCurve[i][0], smoothedDynamicCurve[i][1]];
      return [
        stPt[0] + (smoothedDynamicCurve[i][0] - stPt[0]) * blend,
        stPt[1] + (smoothedDynamicCurve[i][1] - stPt[1]) * blend,
      ];
    });

    // Expand double yellow lines symmetrically along each frontline node's unit normal
    const manualOff = (offsetPct / 100) * span;
    const halfW = initHalfW;
    const centerCurve = [];
    const nearCurve = [];
    const farCurve = [];

    for (let i = 0; i < frontlinePoints.length; i++) {
      const pPrev = frontlinePoints[Math.max(0, i - 1)];
      const pNext = frontlinePoints[Math.min(frontlinePoints.length - 1, i + 1)];
      const tx = pNext[0] - pPrev[0];
      const ty = pNext[1] - pPrev[1];
      const tLen = Math.hypot(tx, ty);
      let nx = axX;
      let ny = axY;
      if (tLen > 1e-6) {
        nx = -ty / tLen;
        ny = tx / tLen;
        if (nx * axX + ny * axY < 0) {
          nx = -nx;
          ny = -ny;
        }
      }
      const cx = clamp(frontlinePoints[i][0] + nx * manualOff, 0.01, 0.99);
      const cy = clamp(frontlinePoints[i][1] + ny * manualOff, 0.01, 0.99);
      centerCurve.push([cx, cy]);
      nearCurve.push([clamp(cx - nx * halfW, 0.01, 0.99), clamp(cy - ny * halfW, 0.01, 0.99)]);
      farCurve.push([clamp(cx + nx * halfW, 0.01, 0.99), clamp(cy + ny * halfW, 0.01, 0.99)]);
    }

    return {
      phase: engaged ? "dynamic" : "static",
      engaged,
      blend,
      modeLabel: engaged ? "动态交战威胁带" : "静态警戒带",
      frontlinePoints,
      centerCurve,
      nearCurve,
      farCurve,
      nearLine: [nearCurve[0], nearCurve[nearCurve.length - 1]],
      farLine: [farCurve[0], farCurve[farCurve.length - 1]],
      centerPoint: centerCurve[Math.floor(centerCurve.length / 2)],
      widthPct,
      offsetPct,
      enterHoldSince,
      lastContactAt,
      smoothedDynamicCurve,
      fighterContactCount: closePairs.length,
      allyInBand,
      enemyInBand,
    };
  }

  /**
   * Compute CAS extended flank ingress/attack-run/egress lanes for Ground RB (Air / Heli CAS).
   * Builds a C1-smooth lateral approach -> straight 800m-1200m attack run -> wide-radius (600m-900m)
   * safe pull-out arc away from enemy ground spawn AA and friendly concentrations.
   */
  function computeCasCorridors(objects, dangerZones, player, options) {
    const list = Array.isArray(objects) ? objects : [];
    const caps = [];
    const groundAllies = [];
    const allyAirfields = [];
    for (const o of list) {
      if (!o || typeof o.x !== "number" || typeof o.y !== "number") continue;
      if (isDroneVehicle("", o)) continue;
      if (o.role === "capture_zone") {
        caps.push(o);
      } else if (o.role === "ally" && !isAirUnit(o)) {
        groundAllies.push(o);
      } else if (
        (o.role === "airfield" && !isHostileHex(o.color)) ||
        (o.role === "spawn_ally" && isAirUnit(o))
      ) {
        allyAirfields.push(o);
      }
    }

    const groundSp = extractGroundSpawns(list, caps, groundAllies, null);
    const allySpawns = groundSp.allySpawns;
    const enemySpawns = groundSp.enemySpawns;
    const activeDanger = (Array.isArray(dangerZones) ? dangerZones : []).filter(
      (d) => d && typeof d.x === "number" && typeof d.y === "number" && (d.alpha ?? 1) > 0.15
    );

    const anchors = [...caps, ...allySpawns, ...enemySpawns, ...activeDanger];
    if (anchors.length < 2) return null;

    let minX = 1;
    let maxX = 0;
    let minY = 1;
    let maxY = 0;
    for (const a of anchors) {
      if (a.x < minX) minX = a.x;
      if (a.x > maxX) maxX = a.x;
      if (a.y < minY) minY = a.y;
      if (a.y > maxY) maxY = a.y;
    }
    const battleC = { x: (minX + maxX) / 2, y: (minY + maxY) / 2 };
    const gSpan = Math.max(0.06, Math.hypot(maxX - minX, maxY - minY));

    const meanPts = (arr) => ({
      x: arr.reduce((s, p) => s + p.x, 0) / arr.length,
      y: arr.reduce((s, p) => s + p.y, 0) / arr.length,
    });

    let axX = 0;
    let axY = -1;
    if (allySpawns.length > 0 && enemySpawns.length > 0) {
      const aM = meanPts(allySpawns);
      const eM = meanPts(enemySpawns);
      const len = Math.hypot(eM.x - aM.x, eM.y - aM.y);
      if (len > 0.03) {
        axX = (eM.x - aM.x) / len;
        axY = (eM.y - aM.y) / len;
      }
    } else if (player && typeof player.x === "number" && typeof player.y === "number") {
      const len = Math.hypot(battleC.x - player.x, battleC.y - player.y);
      if (len > 0.03) {
        axX = (battleC.x - player.x) / len;
        axY = (battleC.y - player.y) / len;
      }
    }
    const latX = -axY;
    const latY = axX;

    let halfLat = gSpan * 0.35;
    for (const a of [...caps, ...allySpawns, ...enemySpawns]) {
      const l = Math.abs((a.x - battleC.x) * latX + (a.y - battleC.y) * latY);
      if (l > halfLat) halfLat = l;
    }

    let target = battleC;
    if (activeDanger.length > 0) {
      const topDz = [...activeDanger].sort((a, b) => (b.count || 0) - (a.count || 0))[0];
      if (topDz) target = topDz;
    } else if (caps.length > 0) {
      const hostileCap = caps.find((c) => isHostileHex(c.color));
      target = hostileCap || caps[0];
    }

    const isWideScale = Boolean(options && !options.isGroundScale);
    let mapW = 0;
    let mapH = 0;
    const mapInfo = options && options.mapInfo;
    if (mapInfo && Array.isArray(mapInfo.map_min) && Array.isArray(mapInfo.map_max) && mapInfo.map_min.length >= 2 && mapInfo.map_max.length >= 2) {
      const w = Math.abs(Number(mapInfo.map_max[0]) - Number(mapInfo.map_min[0]));
      const h = Math.abs(Number(mapInfo.map_max[1]) - Number(mapInfo.map_min[1]));
      if (w > 100 && h > 100) {
        mapW = w;
        mapH = h;
      }
    }
    if ((mapW <= 100 || mapH <= 100) && mapInfo && Array.isArray(mapInfo.grid_size) && mapInfo.grid_size.length >= 2) {
      const w = Math.abs(Number(mapInfo.grid_size[0]));
      const h = Math.abs(Number(mapInfo.grid_size[1]));
      if (w > 100 && h > 100) {
        mapW = w;
        mapH = h;
      }
    }
    if (mapW <= 100 || mapH <= 100) {
      const fallbackSize = clamp(
        (isWideScale ? 2200 : 1800) / Math.max(gSpan, 0.06),
        isWideScale ? 8000 : 1600,
        32768
      );
      mapW = fallbackSize;
      mapH = fallbackSize;
    }
    const mapSizeM = (mapW + mapH) * 0.5;
    const metersToNorm = 1 / mapSizeM;

    const SAFE_MIN = 0.04;
    const SAFE_MAX = 0.96;
    const ARC_MIN = 0.05;
    const ARC_MAX = 0.95;
    const ATK_MIN = 0.07;
    const ATK_MAX = 0.93;

    const atkLenDesiredM = clamp(gSpan * mapSizeM * 0.52, 800, 1200);
    const atkLenNorm = clamp(atkLenDesiredM * metersToNorm, 0.025, 0.42);

    // Adaptive pull-out turn radius from aircraft_specs.json + live speed
    const spec = options && options.aircraftSpec ? options.aircraftSpec : null;
    const tel = options && options.telemetry ? options.telemetry : null;
    const isHeli = (options && options.subMode) === "heli" || (spec && spec.category === "helicopter");
    let liveSpdKmh = 0;
    if (tel) {
      if (typeof tel.tas_kmh === "number" && tel.tas_kmh > 40) liveSpdKmh = tel.tas_kmh;
      else if (typeof tel.ias_kmh === "number" && tel.ias_kmh > 40) liveSpdKmh = tel.ias_kmh;
      else if (typeof tel.speed_kmh === "number" && tel.speed_kmh > 40) liveSpdKmh = tel.speed_kmh;
    }

    let adaptiveRadiusM = 0;
    let adaptiveRadiusSource = "fallback";
    if (isHeli) {
      const spdMps = liveSpdKmh > 30 ? liveSpdKmh / 3.6 : 65;
      const rDyn = (spdMps * spdMps) / (9.81 * 1.15);
      adaptiveRadiusM = clamp(rDyn, 220, 650);
      if (liveSpdKmh > 30) adaptiveRadiusSource = "spec_dynamic";
    } else if (spec || liveSpdKmh > 80) {
      const spdMps = liveSpdKmh > 80 ? liveSpdKmh / 3.6 : 165;
      const pullG = clamp(Number(spec && spec.ref_pullout_g) || 3.2, 1.8, 6.0);
      const latG = Math.sqrt(Math.max(0.5, pullG * pullG - 1.0));
      const rDyn = (spdMps * spdMps) / (9.81 * latG);
      const refTurn = Number(spec && spec.ref_turn_radius_m) || 0;
      const blended = refTurn > 50 ? 0.35 * refTurn + 0.65 * rDyn : rDyn;
      adaptiveRadiusM = clamp(blended, 380, 1800);
      adaptiveRadiusSource = "spec_dynamic";
    }

    const turnRadiusMinM = isHeli ? 220 : 380;
    const turnRadiusMinNorm = turnRadiusMinM * metersToNorm;
    const fallbackDesiredM = clamp(gSpan * mapSizeM * 0.38, 700, 900);
    const turnRadiusDesiredM = adaptiveRadiusM > 0 ? adaptiveRadiusM : fallbackDesiredM;
    const maxMapRadiusNorm = isWideScale ? 0.24 : 0.32;
    const turnRadiusDesiredNorm = Math.min(
      maxMapRadiusNorm,
      Math.max(
        turnRadiusDesiredM * metersToNorm,
        adaptiveRadiusM > 0 ? 0 : (isWideScale ? gSpan * 0.24 : 0)
      )
    );

    const bombing = options && options.bombingGuidance ? options.bombingGuidance : null;
    const bombDropM =
      bombing && bombing.valid && typeof bombing.drop_range_m === "number" && bombing.drop_range_m > 0
        ? bombing.drop_range_m
        : 0;

    const rayBoxMaxT = (px, py, ux, uy, minB, maxB) => {
      let maxT = Infinity;
      if (ux > 1e-6) maxT = Math.min(maxT, (maxB - px) / ux);
      else if (ux < -1e-6) maxT = Math.min(maxT, (minB - px) / ux);
      if (uy > 1e-6) maxT = Math.min(maxT, (maxB - py) / uy);
      else if (uy < -1e-6) maxT = Math.min(maxT, (minB - py) / uy);
      return Math.max(0, maxT);
    };

    const maxArcRadiusInBox = (px, py, ux, uy, nx, ny, sweepRad, minB, maxB) => {
      if (px < minB || px > maxB || py < minB || py > maxB) return 0;
      let maxR = Infinity;
      const samples = 16;
      for (let i = 1; i <= samples; i++) {
        const phi = (sweepRad * i) / samples;
        const dx = nx * (1 - Math.cos(phi)) + ux * Math.sin(phi);
        const dy = ny * (1 - Math.cos(phi)) + uy * Math.sin(phi);
        const rHere = rayBoxMaxT(px, py, dx, dy, minB, maxB);
        if (rHere < maxR) maxR = rHere;
      }
      return Math.max(0, maxR);
    };

    const sampleCircularArc = (px, py, ux, uy, nx, ny, radius, sweepRad, steps) => {
      const pts = [];
      for (let i = 0; i <= steps; i++) {
        const phi = (sweepRad * i) / steps;
        const x = px + radius * (nx * (1 - Math.cos(phi)) + ux * Math.sin(phi));
        const y = py + radius * (ny * (1 - Math.cos(phi)) + uy * Math.sin(phi));
        pts.push([x, y]);
      }
      return pts;
    };

    const pointToSegDist = (px, py, ax, ay, bx, by) => {
      const vx = bx - ax;
      const vy = by - ay;
      const lenSq = vx * vx + vy * vy;
      if (lenSq <= 1e-12) return Math.hypot(px - ax, py - ay);
      const t = clamp(((px - ax) * vx + (py - ay) * vy) / lenSq, 0, 1);
      return Math.hypot(px - (ax + vx * t), py - (ay + vy * t));
    };

    const rotateVec = (vx, vy, rad) => {
      const c = Math.cos(rad);
      const s = Math.sin(rad);
      return [vx * c - vy * s, vx * s + vy * c];
    };

    let safeRefX = -axX;
    let safeRefY = -axY;
    if (enemySpawns.length > 0) {
      const eMean = meanPts(enemySpawns);
      const toEx = eMean.x - target.x;
      const toEy = eMean.y - target.y;
      if (toEx * safeRefX + toEy * safeRefY > 0) {
        safeRefX = -safeRefX;
        safeRefY = -safeRefY;
      }
    }

    const targetLat = (target.x - battleC.x) * latX + (target.y - battleC.y) * latY;
    const playerLat =
      player && typeof player.x === "number" && typeof player.y === "number"
        ? (player.x - battleC.x) * latX + (player.y - battleC.y) * latY
        : 0;
    const safeAaDist = Math.max(0.04, 650 * metersToNorm);

    const buildCandidate = (side, tiltDeg, latOffset) => {
      // Base attack vector runs laterally across the flank so we never charge head-on into enemy spawn AA.
      const baseX = -side * latX;
      const baseY = -side * latY;
      let nX = -baseY;
      let nY = baseX;
      if (nX * safeRefX + nY * safeRefY < 0) {
        nX = -nX;
        nY = -nY;
      }
      const crossZ = baseX * nY - baseY * nX;
      const tiltRad = ((tiltDeg * Math.PI) / 180) * (crossZ >= 0 ? 1 : -1);
      const [uAtkX, uAtkY] = rotateVec(baseX, baseY, tiltRad);
      let nSafeX = -uAtkY;
      let nSafeY = uAtkX;
      if (nSafeX * safeRefX + nSafeY * safeRefY < 0) {
        nSafeX = -nSafeX;
        nSafeY = -nSafeY;
      }

      const cx = clamp(target.x + nSafeX * latOffset, ATK_MIN, ATK_MAX);
      const cy = clamp(target.y + nSafeY * latOffset, ATK_MIN, ATK_MAX);

      const maxFwd = rayBoxMaxT(cx, cy, uAtkX, uAtkY, ATK_MIN, ATK_MAX);
      const maxBack = rayBoxMaxT(cx, cy, -uAtkX, -uAtkY, ATK_MIN, ATK_MAX);
      const actualAtkLen = Math.min(atkLenNorm, maxFwd + maxBack);
      if (actualAtkLen < 0.015) return null;

      let fwdLen = Math.min(actualAtkLen * 0.44, maxFwd);
      let backLen = actualAtkLen - fwdLen;
      if (backLen > maxBack) {
        backLen = maxBack;
        fwdLen = Math.min(actualAtkLen - backLen, maxFwd);
      }

      const attackRunStart = [cx - uAtkX * backLen, cy - uAtkY * backLen];
      const attackRunEnd = [cx + uAtkX * fwdLen, cy + uAtkY * fwdLen];

      // Determine desired pull-out sweep angle toward safe flank / friendly airfield
      let sweepOut = (64 * Math.PI) / 180;
      let nearestAf = null;
      let bestAfDist = Infinity;
      for (const af of allyAirfields) {
        const d = Math.hypot(af.x - attackRunEnd[0], af.y - attackRunEnd[1]);
        if (d < bestAfDist) {
          bestAfDist = d;
          nearestAf = af;
        }
      }
      if (nearestAf && bestAfDist > 0.03) {
        const toAfX = (nearestAf.x - attackRunEnd[0]) / bestAfDist;
        const toAfY = (nearestAf.y - attackRunEnd[1]) / bestAfDist;
        if (toAfX * nSafeX + toAfY * nSafeY > 0.15) {
          const cosA = clamp(toAfX * uAtkX + toAfY * uAtkY, -1, 1);
          const ang = Math.acos(cosA);
          sweepOut = clamp(ang, (52 * Math.PI) / 180, (128 * Math.PI) / 180);
        }
      }

      let rMaxOut = maxArcRadiusInBox(
        attackRunEnd[0],
        attackRunEnd[1],
        uAtkX,
        uAtkY,
        nSafeX,
        nSafeY,
        sweepOut,
        ARC_MIN,
        ARC_MAX
      );
      if (rMaxOut < turnRadiusMinNorm) {
        let bestSweep = sweepOut;
        let bestR = rMaxOut;
        for (const deg of [55, 70, 85, 100, 115]) {
          const rad = (deg * Math.PI) / 180;
          const rCand = maxArcRadiusInBox(
            attackRunEnd[0],
            attackRunEnd[1],
            uAtkX,
            uAtkY,
            nSafeX,
            nSafeY,
            rad,
            ARC_MIN,
            ARC_MAX
          );
          if (rCand > bestR) {
            bestR = rCand;
            bestSweep = rad;
          }
        }
        sweepOut = bestSweep;
        rMaxOut = bestR;
      }

      const radiusOut = Math.min(turnRadiusDesiredNorm, rMaxOut);
      if (radiusOut < 0.01) return null;

      const turnArcPoints = sampleCircularArc(
        attackRunEnd[0],
        attackRunEnd[1],
        uAtkX,
        uAtkY,
        nSafeX,
        nSafeY,
        radiusOut,
        sweepOut,
        18
      );
      const arcEnd = turnArcPoints[turnArcPoints.length - 1];
      const uOutX = uAtkX * Math.cos(sweepOut) + nSafeX * Math.sin(sweepOut);
      const uOutY = uAtkY * Math.cos(sweepOut) + nSafeY * Math.sin(sweepOut);

      const egressMaxT = rayBoxMaxT(arcEnd[0], arcEnd[1], uOutX, uOutY, SAFE_MIN, SAFE_MAX);
      let egressDesiredLen = Math.max(gSpan * 0.48, isWideScale ? 0.08 : 0.14);
      if (nearestAf) {
        const projAf = (nearestAf.x - arcEnd[0]) * uOutX + (nearestAf.y - arcEnd[1]) * uOutY;
        if (projAf > 0.04) egressDesiredLen = Math.min(Math.max(egressDesiredLen, projAf * 0.7), 0.42);
      }
      const egressLen = Math.min(egressMaxT, egressDesiredLen);
      const egressEnd = [arcEnd[0] + uOutX * egressLen, arcEnd[1] + uOutY * egressLen];
      const egressPoints = egressLen > 0.006 ? [...turnArcPoints, egressEnd] : turnArcPoints;

      // Smooth lateral ingress arc leading tangentially into attackRunStart
      const sweepIn = (52 * Math.PI) / 180;
      const rMaxIn = maxArcRadiusInBox(
        attackRunStart[0],
        attackRunStart[1],
        -uAtkX,
        -uAtkY,
        nSafeX,
        nSafeY,
        sweepIn,
        ARC_MIN,
        ARC_MAX
      );
      let ingressPoints;
      if (rMaxIn >= 0.015) {
        const radiusIn = Math.min(turnRadiusDesiredNorm * 0.9, rMaxIn);
        const revArc = sampleCircularArc(
          attackRunStart[0],
          attackRunStart[1],
          -uAtkX,
          -uAtkY,
          nSafeX,
          nSafeY,
          radiusIn,
          sweepIn,
          14
        );
        const arcStart = revArc[revArc.length - 1];
        const uInRevX = -uAtkX * Math.cos(sweepIn) + nSafeX * Math.sin(sweepIn);
        const uInRevY = -uAtkY * Math.cos(sweepIn) + nSafeY * Math.sin(sweepIn);
        const inExtMax = rayBoxMaxT(arcStart[0], arcStart[1], uInRevX, uInRevY, SAFE_MIN, SAFE_MAX);
        const inExtDesired = Math.max(gSpan * 0.55, isWideScale ? 0.09 : 0.15);
        const inExt = Math.min(inExtMax, inExtDesired);
        const entryStart = [arcStart[0] + uInRevX * inExt, arcStart[1] + uInRevY * inExt];
        const fwdArc = revArc.slice().reverse();
        ingressPoints = inExt > 0.006 ? [entryStart, ...fwdArc] : fwdArc;
      } else {
        const inExtMax = rayBoxMaxT(attackRunStart[0], attackRunStart[1], -uAtkX, -uAtkY, SAFE_MIN, SAFE_MAX);
        const inExt = Math.min(inExtMax, Math.max(gSpan * 0.75, isWideScale ? 0.11 : 0.18));
        const entryStart = [attackRunStart[0] - uAtkX * inExt, attackRunStart[1] - uAtkY * inExt];
        ingressPoints = [entryStart, attackRunStart];
      }

      const fullPts = [...ingressPoints, attackRunEnd, ...egressPoints.slice(1)];
      let minAaDist = 1;
      for (const sp of enemySpawns) {
        for (let i = 0; i < fullPts.length - 1; i++) {
          const d = pointToSegDist(sp.x, sp.y, fullPts[i][0], fullPts[i][1], fullPts[i + 1][0], fullPts[i + 1][1]);
          if (d < minAaDist) minAaDist = d;
        }
      }

      let allyOverlapPenalty = 0;
      for (const al of groundAllies) {
        const d = pointToSegDist(al.x, al.y, attackRunStart[0], attackRunStart[1], attackRunEnd[0], attackRunEnd[1]);
        if (d < 0.03) allyOverlapPenalty += (0.03 - d) * 6;
      }

      const radiusRatio = clamp(radiusOut / Math.max(turnRadiusDesiredNorm, 1e-4), 0, 1);
      const aaPenalty = minAaDist < safeAaDist ? (safeAaDist - minAaDist) * 18 : 0;
      const distToTarget = pointToSegDist(target.x, target.y, attackRunStart[0], attackRunStart[1], attackRunEnd[0], attackRunEnd[1]);
      const score =
        minAaDist * 1.4 -
        aaPenalty -
        allyOverlapPenalty +
        radiusRatio * 0.55 -
        distToTarget * 2.0 -
        Math.abs(tiltDeg) * 0.005;

      // Authoritative CCRP release point is computed in world coordinates by backend bombing_guidance;
      // do not synthesize a conflicting virtual releasePoint along the flank corridor.
      const releasePoint = null;

      return {
        side,
        ingress: ingressPoints[0],
        turnIn: attackRunEnd,
        egress: egressPoints[egressPoints.length - 1],
        ingressPoints,
        attackRunPoints: [attackRunStart, attackRunEnd],
        turnArcPoints,
        egressPoints,
        attackRunMeters: Math.round(actualAtkLen * mapSizeM),
        turnRadiusMeters: Math.round(radiusOut * mapSizeM),
        adaptiveRadiusSource,
        releasePoint,
        turnAngleDeg: Math.round((sweepOut * 180) / Math.PI),
        entryExitAngleDeg: Math.round(180 - (sweepOut * 180) / Math.PI),
        score,
        primary: false,
        label: "",
      };
    };

    const corridors = [-1, 1]
      .map((side) => {
        let best = null;
        for (const tiltDeg of [0, 10, 18, -8]) {
          for (const latOffset of [0, 0.012, -0.012]) {
            const cand = buildCandidate(side, tiltDeg, latOffset);
            if (cand && (!best || cand.score > best.score)) {
              best = cand;
            }
          }
        }
        if (!best) return null;
        const sameTargetSide = side * targetLat > 0 ? 0.15 : 0;
        const samePlayerSide = side * playerLat > 0 ? 0.08 : 0;
        best.score += sameTargetSide + samePlayerSide;
        return best;
      })
      .filter(Boolean);

    if (corridors.length === 0) return null;

    corridors.sort((a, b) => b.score - a.score);
    corridors[0].primary = true;
    corridors[0].label = "CAS 主进入通道";
    if (corridors[1]) {
      corridors[1].primary = false;
      corridors[1].label = "备用侧翼通道";
    }

    return {
      corridors,
      aaAvoidPoints: enemySpawns.map((s) => ({ x: s.x, y: s.y })),
      targetPoint: { x: target.x, y: target.y },
      gSpan,
    };
  }

  function buildReplayTrackSegments(rawPoints) {
    if (!Array.isArray(rawPoints) || rawPoints.length === 0) return [];
    const valid = [];
    for (const p of rawPoints) {
      if (!p || typeof p.x !== "number" || typeof p.y !== "number" || !Number.isFinite(p.x) || !Number.isFinite(p.y)) {
        continue;
      }
      valid.push(p);
    }
    if (valid.length === 0) return [];

    // Remove isolated single-point teleport spikes (e.g. legacy UAV camera glitches that bounce back)
    const cleaned = [];
    for (let i = 0; i < valid.length; i++) {
      const cur = valid[i];
      if (cleaned.length > 0 && i + 1 < valid.length) {
        const prev = cleaned[cleaned.length - 1];
        const next = valid[i + 1];
        const dIn = Math.hypot(cur.x - prev.x, cur.y - prev.y);
        const dRound = Math.hypot(next.x - prev.x, next.y - prev.y);
        const dtSpan = Math.abs((Number(next.t_sec) || 0) - (Number(prev.t_sec) || 0));
        if (dIn > 0.12 && dRound < 0.06 && dtSpan <= 12) {
          continue;
        }
      }
      cleaned.push(cur);
    }
    if (cleaned.length === 0) return [];

    const segments = [];
    let curSeg = {
      subMode: cleaned[0].sub_mode || "ground",
      points: [cleaned[0]],
    };
    for (let i = 1; i < cleaned.length; i++) {
      const a = cleaned[i - 1];
      const b = cleaned[i];
      const modeA = a.sub_mode || "ground";
      const modeB = b.sub_mode || "ground";
      const distNorm = Math.hypot(b.x - a.x, b.y - a.y);
      const dtSec = Math.abs((Number(b.t_sec) || 0) - (Number(a.t_sec) || 0));
      const explicitBreak = Boolean(b.segment_break || b.segmentBreak);
      const modeSwitch = modeA !== modeB;
      const abnormalJump =
        (distNorm > 0.12 && (dtSec <= 8 || (modeA === "ground" && modeB === "ground" && dtSec <= 15))) ||
        (distNorm > 0.08 && dtSec <= 2);

      if (explicitBreak || modeSwitch || abnormalJump) {
        segments.push(curSeg);
        curSeg = { subMode: modeB, points: [b] };
      } else {
        curSeg.points.push(b);
      }
    }
    segments.push(curSeg);
    return segments;
  }

  global.WTTacticalEngine = {
    sampleCurve,
    isDroneVehicle,
    isKinematicDroneFlight,
    classifyGroundStep,
    buildReplayTrackSegments,
    isAirUnit,
    isBomberUnit,
    detectAirBattle,
    classifyInitialSpawnMode,
    shouldRecordMatchSettlement,
    shouldContinueSameMatch,
    computeDangerFade,
    computeDangerZones,
    computeFrontline,
    computeAirThreatBand,
    computeCasCorridors,
    resolveAllyLossQueue,
    extractGroundSpawns,
    createMomentumState,
    evaluateTacticalState,
    recommendRoutes,
    scoreLayerForLayout,
  };
})(window);
