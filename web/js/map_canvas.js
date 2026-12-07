/* High-DPI HTML5 Canvas tactical map renderer & interaction handler */

(function (global) {
  "use strict";

  const TRAIL_JUMP_THRESHOLD = 0.06;

  const ENEMY_ICON_NAMES = {
    HeavyTank: "重坦",
    MediumTank: "中坦",
    LightTank: "轻坦",
    TankDestroyer: "坦歼",
    SPAA: "防空",
    Fighter: "战机",
    Bomber: "轰炸机",
    Assault: "攻击机",
  };

  function clamp(val, min, max) {
    return Math.max(min, Math.min(max, val));
  }

  function computeEffectiveOverlayParams(params) {
    const p = params || {};
    if (!p.overlayMode) {
      return {
        effectiveMapBgOpacity: 1.0,
        effectiveTacticalOpacity: 1.0,
        effectiveDedupeNativeIcons: false,
        effectiveInnerScale: 1.0,
        effectiveInnerOffsetX: 0,
        effectiveInnerOffsetY: 0,
        airContextActive: false,
        airAutoRestored: false,
        airManualActive: false,
        airBgAutoOverridden: false,
        bgVisible: true,
      };
    }

    const rawBg = typeof p.baseMapBgOpacity === "number" && Number.isFinite(p.baseMapBgOpacity)
      ? p.baseMapBgOpacity
      : 0.88;
    const baseBg = clamp(rawBg, 0.0, 1.0);
    const rawRestore = typeof p.lastNonZeroBgOpacity === "number" && Number.isFinite(p.lastNonZeroBgOpacity) && p.lastNonZeroBgOpacity >= 0.25
      ? p.lastNonZeroBgOpacity
      : 0.85;
    const restoreBg = clamp(rawRestore, 0.25, 1.0);
    const rawTac = typeof p.baseTacticalOpacity === "number" && Number.isFinite(p.baseTacticalOpacity)
      ? p.baseTacticalOpacity
      : 1.0;
    const baseTac = clamp(rawTac, 0.2, 1.0);
    const baseScale = typeof p.baseInnerScale === "number" && Number.isFinite(p.baseInnerScale) && p.baseInnerScale > 0
      ? clamp(p.baseInnerScale, 0.75, 4.0)
      : 1.0;
    const baseOffX = typeof p.baseInnerOffsetX === "number" && Number.isFinite(p.baseInnerOffsetX)
      ? clamp(p.baseInnerOffsetX, -3200, 3200)
      : 0;
    const baseOffY = typeof p.baseInnerOffsetY === "number" && Number.isFinite(p.baseInnerOffsetY)
      ? clamp(p.baseInnerOffsetY, -3200, 3200)
      : 0;
    const baseHasInnerCal =
      Math.abs(baseScale - 1.0) > 1e-4 ||
      Math.abs(baseOffX) > 0.1 ||
      Math.abs(baseOffY) > 0.1;

    const manualCalibrating = Boolean(p.manualCalibrating);
    const twoPointAlignActive = Boolean(p.twoPointAlignActive);
    const calibratingOrTwoPoint = manualCalibrating || twoPointAlignActive;
    const autoRestoreBgInAir = p.autoRestoreBgInAir !== false;
    const isAirOverlayContext = Boolean(p.isAirOverlayContext);
    const hasAirManualBgOpacity =
      typeof p.airManualBgOpacity === "number" && Number.isFinite(p.airManualBgOpacity);
    const airManualBgOverride = p.airManualBgOverride === "hide" || p.airManualBgOverride === "show"
      ? p.airManualBgOverride
      : null;
    const airContextActive = Boolean(autoRestoreBgInAir && isAirOverlayContext && !calibratingOrTwoPoint);

    let effectiveMapBgOpacity = baseBg;
    let effectiveInnerScale = baseScale;
    let effectiveInnerOffsetX = baseOffX;
    let effectiveInnerOffsetY = baseOffY;
    let airAutoRestored = false;
    let airManualActive = false;

    if (calibratingOrTwoPoint) {
      effectiveMapBgOpacity = manualCalibrating ? Math.max(0.35, baseBg) : baseBg;
      airAutoRestored = false;
    } else if (airContextActive) {
      effectiveInnerScale = 1.0;
      effectiveInnerOffsetX = 0;
      effectiveInnerOffsetY = 0;
      if (hasAirManualBgOpacity) {
        effectiveMapBgOpacity = clamp(p.airManualBgOpacity, 0.0, 1.0);
        airAutoRestored = false;
        airManualActive = true;
      } else if (airManualBgOverride === "hide") {
        effectiveMapBgOpacity = 0.0;
        airAutoRestored = false;
        airManualActive = true;
      } else {
        effectiveMapBgOpacity = baseBg < 0.25 ? restoreBg : baseBg;
        airAutoRestored = Boolean(baseBg < 0.25 || baseHasInnerCal || p.baseDedupeNativeIcons);
      }
    }

    const effectiveDedupeNativeIcons = Boolean(
      p.baseDedupeNativeIcons && !manualCalibrating && effectiveMapBgOpacity < 0.25
    );
    const airBgAutoOverridden = Boolean(
      airContextActive && airAutoRestored && Math.abs(effectiveMapBgOpacity - baseBg) > 0.005
    );

    return {
      effectiveMapBgOpacity,
      effectiveTacticalOpacity: baseTac,
      effectiveDedupeNativeIcons,
      effectiveInnerScale,
      effectiveInnerOffsetX,
      effectiveInnerOffsetY,
      airContextActive,
      airAutoRestored,
      airManualActive,
      airBgAutoOverridden,
      bgVisible: effectiveMapBgOpacity > 0.01,
    };
  }

  function detectMobilePerfMode() {
    const coarse =
      typeof window.matchMedia === "function" && window.matchMedia("(pointer: coarse)").matches;
    const narrow = typeof window.innerWidth === "number" && window.innerWidth <= 900;
    return Boolean(coarse || narrow);
  }

  function normalizeAngle(rad) {
    return Math.atan2(Math.sin(rad), Math.cos(rad));
  }

  function hexToRgba(hex, alpha) {
    if (!hex || typeof hex !== "string") {
      return `rgba(56, 189, 248, ${alpha})`;
    }
    const clean = hex.trim().replace("#", "");
    if (clean.length === 6) {
      const r = parseInt(clean.slice(0, 2), 16);
      const g = parseInt(clean.slice(2, 4), 16);
      const b = parseInt(clean.slice(4, 6), 16);
      if (!Number.isNaN(r) && !Number.isNaN(g) && !Number.isNaN(b)) {
        return `rgba(${r}, ${g}, ${b}, ${alpha})`;
      }
    }
    return `rgba(56, 189, 248, ${alpha})`;
  }

  class TacticalCanvas {
    constructor(canvas, callbacks) {
      this.canvas = canvas;
      this.ctx = canvas.getContext("2d");
      this.callbacks = callbacks || {};

      this.zoom = 1.0;
      this.minZoom = 0.6;
      this.maxZoom = 8.0;
      this.panX = 0;
      this.panY = 0;

      this.followPlayer = false;
      this.headingUp = false;
      this._mapRotation = 0; // radians, applied around the canvas center
      this._lastFrameTs = 0;
      this.showAllies = true;
      this.showEnemies = true;
      this.showCaps = true;
      this.showSpawns = true;
      this.showTrail = true;
      this.drawMode = "browse";

      this.mapImg = null;
      this.mapImgLoaded = false;
      this.mapImgCrop = [0, 0, 1, 1];
      this._mapImgLoading = false;
      this._mapImgReqId = 0;
      this._mapImgError = false;
      this._mapImgTimeout = null;
      this._imgCache = new Map();
      this._autoFitPending = true;
      this._lastCombatFit = null;
      this._overlayManualPan = false;
      this._overlayManualZoom = false;
      this._overlayMinimapHoverActive = false;
      this._overlayDragging = false;
      this._overlayDragLastX = 0;
      this._overlayDragLastY = 0;
      this._overlayDragMoved = 0;
      this._overlayDragStartedAt = 0;
      this._overlayDragButton = -1;
      this._overlayLastRClickAt = 0;
      this.pngCache = new Map();

      this.vectorLayers = [];
      this.pngLayers = [];
      this.editorDraft = null;
      this._hoveredElement = null;
      this.maxSightlineNormLen = 0.14;

      this.objects = [];
      this.mapInfo = null;
      this.refBounds = null;
      this.waypoint = null;
      this._recentPings = [];
      this._pingSeq = 0;
      this.lockedTarget = null;
      this._lastTargetNotifyKey = "";

      this.allyAlertEnabled = true;
      this.allyAlertRadiusM = 100;
      this._trackedAllies = [];
      this._allyTrackSeq = 0;
      this._allyTrackResetAt = Date.now();
      this._allyAlerts = [];
      this._allyAlertSeq = 0;
      this._pendingAllyLosses = [];
      this._activeDangerZoneKeys = new Set();
      this._groundRoutesSuppressed = false;
      this._momentumState = null;
      this._lastCollectiveRevokeAt = 0;

      // v2.0 tactical state: BWiki SVG icons, wrecks, yellow danger zones, frontline & 3-tier recommendations
      this.showFrontline = true;
      this.wreckDangerRadiusM = 90;
      this.dangerZoneMode = "intersect"; // "intersect" | "circle"
      this.dangerZoneTtlMs = 120000;
      this.strategyTier = "off"; // "off" | "conservative" | "balanced" | "aggressive"
      this.airFilterMode = "auto"; // "auto" | "on" | "off"
      this.airModeActive = false;
      this.subMode = "ground"; // "ground" | "heli" | "air"
      this.showAirEnvelopes = true;
      this.showGroundRangeRings = true;
      this.groundRangeRingsM = [300, 600, 1000];
      this.groundRangeRingColors = ["#38bdf8", "#e2e8f0", "#fbbf24"];
      this.groundRangeRingAlpha = 0.75;
      this.showNotchGuides = true;
      this.showAirThreatBand = true;
      this.airThreatBandWidthPct = 12;
      this.airThreatBandOffsetPct = 0;
      this.showCasCorridors = true;
      this.bombingGuideEnabled = false;
      this._bombTargetPickMode = false;
      this._airEnvelope = null;
      this._airThreatBand = null;
      this._casCorridors = null;
      this._bombingGuidance = null;
      this._playerLifeState = "waiting_spawn";
      this._validFalseSince = 0;
      this._lastSelfDeathAt = 0;
      this._consumedDeathKeys = new Set();
      this._activeMatchId = "";
      this._lockedBattleMode = null; // null | "ground" | "air"
      this._excludePlayerFromFrontline = false;
      this.theme = "default"; // "default" | "kimi"
      this._customBgActive = false;
      this._customBgOpacity = 0.32;
      this.overlayMode = false;
      this.overlayMapOpacity = 0.88;
      this.overlayMapBgOpacity = 0.88;
      this.overlayTacticalOpacity = 1.0;
      this.overlayDedupeNativeIcons = false;
      this.overlayManualCalibrating = false;
      this.overlayTwoPointAlignActive = false;
      this.overlayAutoRestoreBgInAir = true;
      this.overlayAirContext = false;
      this.overlayAirManualBgOverride = null;
      this.overlayAirManualBgOpacity = null;
      this.overlayLastNonZeroBgOpacity = 0.85;
      this.mapInnerScale = 1.0;
      this.mapInnerOffsetX = 0;
      this.mapInnerOffsetY = 0;
      this._lastAirBadgeKey = "";
      this._lastState = null;
      // [SLICE-3E: INTEL TRACKER]
      this._intelEnabled = true;
      this._intelState = null;
      this._intelHighlightedId = "";
      this._allyWrecks = [];
      this._selfWrecks = [];
      this._selfWreckSeq = 0;
      this._dangerZones = [];
      this._dangerVersion = -1;
      this._dangerCacheKey = "";
      this._notifiedWreckKeys = new Set();
      this._frontlinePoints = null;
      this._recommendedIds = new Set();
      this._dynamicRoutes = [];
      this._activeSpawn = null;
      this._lastRecTip = "";
      this._playerMeta = { shortName: "", groundClass: "medium_tank", mobility: "medium" };
      this._wasPlayerAlive = false;
      this._playerAbsentFrames = 0;
      this._lastAlivePlayerPos = null;
      this._lastAliveModel = "";
      this._droneControlActive = false;
      this._droneFlightActive = false;
      this._droneGraceUntil = 0;
      this._wasGroundPlayer = false;
      this._lastGroundPlayerPos = null;
      this._groundAnchor = null;
      this._groundAnchorHistory = [];
      this._lastPlayerSample = null;
      this._fastFlightFrames = 0;
      this._classIconImgs = new Map();
      this._tintedIconCache = new Map();

      this.playerTrail = []; // Array of segments: Array<Array<[x, y]>>
      this.trailMaxLen = 45;
      this.lastPlayerHeading = -Math.PI / 2;
      this.lastPlayerPos = null;
      this._playerWasAbsent = false;
      this._lastVehicleKey = null;

      this._isPanning = false;
      this._panStartX = 0;
      this._panStartY = 0;
      this._panOrigX = 0;
      this._panOrigY = 0;
      this._hasDragged = false;
      this._panStartedAt = 0;
      this._panMovedPx = 0;
      this._pendingBombPickTimer = null;
      this._rightClickStartedAt = 0;
      this._rightClickStartX = 0;
      this._rightClickStartY = 0;
      this._rightClickMovedPx = 0;

      // Touch gesture state (mobile / tablet)
      this._touchMode = null; // "pan" | "pinch" | "longpress"
      this._touchStart = null;
      this._touchMoved = false;
      this._panOriginX = 0;
      this._panOriginY = 0;
      this._pinch = null;
      this._longPressTimer = null;
      this._lastTouchEnd = 0;
      this._multiTouchSession = false; // true from first 2-finger contact until all fingers lift
      this._touchLast = null;

      // While the user is dragging/pinching, the map rotation is frozen so the
      // content under the finger never swings (heading-up animation jitter fix).
      this._gestureActive = false;
      this._panLastX = 0;
      this._panLastY = 0;
      this._spacePressed = false;
      this._isEditorDragging = false;

      // Render-time smoothed entity positions & headings (timestamp-based Lerp at display refresh rate).
      this._renderPlayer = null;
      this._renderPlayerHeading = null;
      this._playerInterp = null;
      this._unitRenderStates = new Map();
      this._unitStateSeq = 0;
      this._lastLivePerfTs = 0;
      this._interpDurationMs = 95;

      this._width = 800;
      this._height = 600;
      this._mobilePerfMode = detectMobilePerfMode();
      this._dirty = true;
      this._standbyPaused = false;
      this._lastRenderAt = 0;
      this._lastTacticalRecomputeAt = 0;
      this._lastLiveFingerprint = "";
      this._curveCache = new WeakMap();
      this._baseCacheCanvas = null;
      this._baseCacheKey = "";
      this._dangerCacheCanvas = null;
      this._lastRecMeta = { tacticalState: "", policy: "", suppressed: false };
      this._dpr = this._getEffectiveDpr();
      this._rafId = null;

      this._preloadClassIcons();
      this._bindEvents();
      this.resize();
      this._startLoop();
    }

    _getEffectiveDpr() {
      const raw = window.devicePixelRatio || 1;
      return this._mobilePerfMode ? Math.min(raw, 1.5) : Math.min(raw, 2);
    }

    isMobilePerfMode() {
      return this._mobilePerfMode;
    }

    markDirty() {
      this._dirty = true;
    }

    setStandbyPaused(paused) {
      const next = Boolean(paused);
      if (this._standbyPaused !== next) {
        this._standbyPaused = next;
        if (!next) {
          this.markDirty();
        }
      }
    }

    _bindEvents() {
      this._onResize = () => this.resize();
      window.addEventListener("resize", this._onResize);

      if (typeof ResizeObserver !== "undefined" && this.canvas.parentElement) {
        this._resizeObserver = new ResizeObserver(() => this.resize());
        this._resizeObserver.observe(this.canvas.parentElement);
      }

      this.canvas.addEventListener("wheel", (e) => {
        e.preventDefault();
        if (this.overlayMode) {
          if (!this._isOverlayMapInteractive()) return;
          e.stopPropagation();
          const rect = this.canvas.getBoundingClientRect();
          const sx = e.clientX - rect.left;
          const sy = e.clientY - rect.top;
          const ax = rect.width > 0 ? sx / rect.width : 0.5;
          const ay = rect.height > 0 ? sy / rect.height : 0.5;
          this.applyOverlayWheelZoom(e.deltaY < 0 ? 120 : -120, ax, ay);
          return;
        }
        this._autoFitPending = false;
        const rect = this.canvas.getBoundingClientRect();
        const sx = e.clientX - rect.left;
        const sy = e.clientY - rect.top;

        const factor = e.deltaY < 0 ? 1.14 : 1 / 1.14;
        const nextZoom = clamp(this.zoom * factor, this.minZoom, this.maxZoom);
        if (Math.abs(nextZoom - this.zoom) < 1e-4) {
          return;
        }

        const norm = this.screenToMap(sx, sy);
        const anchor = this._unrotateScreen(sx, sy);
        const { baseW, baseH } = this._getBaseSize();
        const nextDrawW = baseW * nextZoom;
        const nextDrawH = baseH * nextZoom;

        this._autoFitPending = false;
        this.zoom = nextZoom;
        if (!this.followPlayer) {
          this.panX = anchor.x - norm.x * nextDrawW - this._width / 2 + nextDrawW / 2;
          this.panY = anchor.y - norm.y * nextDrawH - this._height / 2 + nextDrawH / 2;
        }
        this.markDirty();
        this.callbacks.onZoomChange?.(Math.round(this.zoom * 100));
      }, { passive: false });

      this.canvas.addEventListener("mousedown", (e) => {
        if (this.overlayMode) {
          if (!this._isOverlayMapInteractive()) return;
          e.preventDefault();
          e.stopPropagation();
          if (e.button === 1) {
            this.resetOverlayView();
            return;
          }
          if (e.button === 0 || e.button === 2) {
            this._overlayDragging = true;
            this._overlayDragButton = e.button;
            this._overlayDragLastX = e.clientX;
            this._overlayDragLastY = e.clientY;
            this._overlayDragMoved = 0;
            this._overlayDragStartedAt = Date.now();
            this.canvas.classList.add("ov-map-grabbing");
          }
          return;
        }
        if (Date.now() - this._lastTouchEnd < 700) return; // ignore synthetic mouse after touch
        const rect = this.canvas.getBoundingClientRect();
        const sx = e.clientX - rect.left;
        const sy = e.clientY - rect.top;

        // In draw mode (polyline/curve/ellipse/marker/zone):
        // - Middle button OR Space + Left button OR Alt + Left button => pan map
        // - Plain Left click => plot point / 3-point ellipse / marker / zone directly
        if (this.drawMode !== "browse") {
          const wantPan =
            e.button === 1 ||
            (e.button === 0 && (this._spacePressed || e.altKey));
          if (wantPan) {
            e.preventDefault();
            this._isPanning = true;
            this._gestureActive = true;
            this._hasDragged = false;
            this._panStartX = e.clientX;
            this._panStartY = e.clientY;
            this._panLastX = e.clientX;
            this._panLastY = e.clientY;
            this._panOrigX = this.panX;
            this._panOrigY = this.panY;
            this.canvas.classList.add("dragging");
            return;
          }
          if (e.button === 0 && !e.ctrlKey) {
            e.preventDefault();
            const norm = this.screenToMap(sx, sy);
            const nx = clamp(norm.x, 0, 1);
            const ny = clamp(norm.y, 0, 1);
            this.callbacks.onEditorClick?.(nx, ny, e);
            return;
          }
        }

        // Ctrl + Left Click OR Middle Click => Place temporary tactical waypoint
        if (e.button === 1 || (e.button === 0 && e.ctrlKey)) {
          e.preventDefault();
          const norm = this.screenToMap(sx, sy);
          this.setWaypoint({
            x: clamp(norm.x, 0, 1),
            y: clamp(norm.y, 0, 1),
          });
          return;
        }

        // Explicit bomb target pick button mode
        if (e.button === 0 && this.drawMode === "browse" && this._bombTargetPickMode) {
          e.preventDefault();
          const norm = this.screenToMap(sx, sy);
          const nx = clamp(norm.x, 0, 1);
          const ny = clamp(norm.y, 0, 1);
          this.setBombTargetPickMode(false);
          this.callbacks.onBombTargetPicked?.(nx, ny);
          return;
        }
        if (e.button === 2 && this._bombTargetPickMode) {
          e.preventDefault();
          this.setBombTargetPickMode(false);
          return;
        }
        if (e.button === 2 && this._isDirectBombingClickActive()) {
          this._rightClickStartedAt = Date.now();
          this._rightClickStartX = e.clientX;
          this._rightClickStartY = e.clientY;
          this._rightClickMovedPx = 0;
          return;
        }

        if (e.button === 0) {
          this._isPanning = true;
          this._gestureActive = true;
          this._hasDragged = false;
          this._panStartedAt = Date.now();
          this._panMovedPx = 0;
          this._panStartX = e.clientX;
          this._panStartY = e.clientY;
          this._panLastX = e.clientX;
          this._panLastY = e.clientY;
          this._panOrigX = this.panX;
          this._panOrigY = this.panY;
          this.canvas.classList.add("dragging");
        }
      });

      window.addEventListener("mousemove", (e) => {
        if (this.overlayMode) {
          if (this._overlayDragging) {
            if (!this._isOverlayMapInteractive()) {
              this._endOverlayDrag();
              return;
            }
            const dx = e.clientX - this._overlayDragLastX;
            const dy = e.clientY - this._overlayDragLastY;
            this._overlayDragLastX = e.clientX;
            this._overlayDragLastY = e.clientY;
            this._overlayDragMoved += Math.hypot(dx, dy);
            this.applyOverlayPan(dx, dy);
            return;
          }
          if (this._isPanning || this._gestureActive) {
            this._isPanning = false;
            this._gestureActive = false;
            this.canvas.classList.remove("dragging");
          }
          return;
        }
        const rect = this.canvas.getBoundingClientRect();
        const sx = e.clientX - rect.left;
        const sy = e.clientY - rect.top;

        if (this._rightClickStartedAt > 0) {
          const rDist = Math.hypot(e.clientX - this._rightClickStartX, e.clientY - this._rightClickStartY);
          if (rDist > this._rightClickMovedPx) this._rightClickMovedPx = rDist;
        }

        if (this._isPanning) {
          this._autoFitPending = false;
          const dx = e.clientX - this._panStartX;
          const dy = e.clientY - this._panStartY;
          const distPx = Math.hypot(dx, dy);
          if (distPx > this._panMovedPx) this._panMovedPx = distPx;
          if ((distPx >= 5 || Date.now() - this._panStartedAt >= 220) && !this._hasDragged) {
            this._hasDragged = true;
            this._autoFitPending = false;
            if (this.followPlayer) {
              this.followPlayer = false;
              this.callbacks.onFollowBreak?.();
            }
          }
          // Incremental delta: each step is rotated by the angle in effect for that
          // step, so a rotation change mid-drag can never make the map jump.
          const step = this._rotateDelta(e.clientX - this._panLastX, e.clientY - this._panLastY);
          this._panLastX = e.clientX;
          this._panLastY = e.clientY;
          this.panX += step.x;
          this.panY += step.y;
          this.markDirty();
          return;
        }

        if (this._isEditorDragging) {
          const norm = this.screenToMap(sx, sy);
          this.callbacks.onEditorDragMove?.(clamp(norm.x, 0, 1), clamp(norm.y, 0, 1), {
            fromCenter: e.altKey,
            equalRatio: e.shiftKey,
          });
          this.markDirty();
          return;
        }

        if (this.drawMode !== "browse") {
          const norm = this.screenToMap(sx, sy);
          this.callbacks.onEditorMove?.(clamp(norm.x, 0, 1), clamp(norm.y, 0, 1));
          this.markDirty();
        }
      });

      window.addEventListener("mouseup", (e) => {
        if (this.overlayMode) {
          if (this._overlayDragging) {
            const elapsed = Date.now() - this._overlayDragStartedAt;
            const isShortLeftClick =
              this._overlayDragButton === 0 &&
              this._overlayDragMoved < 5 &&
              elapsed < 220;
            const isShortRightClick =
              this._overlayDragButton === 2 &&
              this._overlayDragMoved <= 6 &&
              elapsed <= 350;
            if (isShortLeftClick && this._isDirectBombingClickActive()) {
              const rect = this.canvas.getBoundingClientRect();
              const sx = e.clientX - rect.left;
              const sy = e.clientY - rect.top;
              if (sx >= 0 && sy >= 0 && sx <= rect.width && sy <= rect.height) {
                const norm = this.screenToMap(sx, sy);
                const nx = clamp(norm.x, 0, 1);
                const ny = clamp(norm.y, 0, 1);
                if (this._pendingBombPickTimer) clearTimeout(this._pendingBombPickTimer);
                this._pendingBombPickTimer = setTimeout(() => {
                  this._pendingBombPickTimer = null;
                  this.callbacks.onBombTargetPicked?.(nx, ny);
                }, 200);
              }
            } else if (isShortRightClick && this._isDirectBombingClickActive() && elapsed < 220 && this._overlayDragMoved < 5) {
              this._overlayLastRClickAt = 0;
              this.callbacks.onBombTargetCleared?.();
            } else if (isShortRightClick) {
              const now = Date.now();
              if (now - this._overlayLastRClickAt <= 380) {
                this._overlayLastRClickAt = 0;
                this.resetOverlayView();
              } else {
                this._overlayLastRClickAt = now;
              }
            } else {
              this._overlayLastRClickAt = 0;
            }
            this._endOverlayDrag();
          }
          return;
        }
        if (e.button === 2 && this._rightClickStartedAt > 0) {
          const rElapsed = Date.now() - this._rightClickStartedAt;
          const rMoved = Math.max(
            this._rightClickMovedPx,
            Math.hypot(e.clientX - this._rightClickStartX, e.clientY - this._rightClickStartY)
          );
          this._rightClickStartedAt = 0;
          if (this._isDirectBombingClickActive() && rElapsed < 220 && rMoved < 5) {
            this.callbacks.onBombTargetCleared?.();
            return;
          }
        }
        if (this._isEditorDragging) {
          this._isEditorDragging = false;
          const rect = this.canvas.getBoundingClientRect();
          const sx = e.clientX - rect.left;
          const sy = e.clientY - rect.top;
          const norm = this.screenToMap(sx, sy);
          this.callbacks.onEditorDragEnd?.(clamp(norm.x, 0, 1), clamp(norm.y, 0, 1), {
            fromCenter: e.altKey,
            equalRatio: e.shiftKey,
          });
          return;
        }
        if (this._isPanning) {
          const elapsed = Date.now() - this._panStartedAt;
          const wasClick =
            !this._hasDragged &&
            this._panMovedPx < 5 &&
            elapsed < 220 &&
            e.button === 0 &&
            !e.ctrlKey;
          this._isPanning = false;
          this._gestureActive = false;
          this.canvas.classList.remove("dragging");
          if (wasClick && this.drawMode === "browse" && Date.now() - this._lastTouchEnd >= 700) {
            const rect = this.canvas.getBoundingClientRect();
            const sx = e.clientX - rect.left;
            const sy = e.clientY - rect.top;
            if (sx >= 0 && sy >= 0 && sx <= rect.width && sy <= rect.height) {
              if (this._isDirectBombingClickActive()) {
                const norm = this.screenToMap(sx, sy);
                const nx = clamp(norm.x, 0, 1);
                const ny = clamp(norm.y, 0, 1);
                if (this._pendingBombPickTimer) clearTimeout(this._pendingBombPickTimer);
                this._pendingBombPickTimer = setTimeout(() => {
                  this._pendingBombPickTimer = null;
                  this.callbacks.onBombTargetPicked?.(nx, ny);
                }, 200);
              } else {
                this._handleTargetClickAt(sx, sy, 22);
              }
            }
          }
        }
      });

      window.addEventListener("blur", () => {
        if (this.overlayMode && this._overlayDragging) {
          this._endOverlayDrag();
        }
      });

      this.canvas.addEventListener("auxclick", (e) => {
        if (e.button === 1) {
          e.preventDefault();
        }
      });

      this.canvas.addEventListener("contextmenu", (e) => {
        if (this.overlayMode) {
          e.preventDefault();
          return;
        }
        if (this._isDirectBombingClickActive() || this._bombTargetPickMode) {
          e.preventDefault();
          return;
        }
        if (this._touchMode === "longpress" || Date.now() - this._lastTouchEnd < 1200) {
          e.preventDefault(); // suppress Android/iOS long-press menu
          return;
        }
        if (this.drawMode === "polyline" || this.drawMode === "curve") {
          e.preventDefault();
          this.callbacks.onEditorFinish?.();
        }
      });

      this.canvas.addEventListener("dblclick", (e) => {
        if (this._pendingBombPickTimer) {
          clearTimeout(this._pendingBombPickTimer);
          this._pendingBombPickTimer = null;
        }
        if (this.overlayMode) {
          if (this._isOverlayMapInteractive()) {
            e.preventDefault();
            e.stopPropagation();
            this.resetOverlayView();
          }
          return;
        }
        if (e.ctrlKey) return;
        if (Date.now() - this._lastTouchEnd < 700) return;
        if (this.drawMode === "polyline" || this.drawMode === "curve") {
          this.callbacks.onEditorFinish?.();
        } else if (this.drawMode === "browse") {
          this.resetView();
        }
      });

      // Touch gestures: drag = pan, pinch = zoom, 500ms hold = waypoint
      this.canvas.addEventListener("touchstart", (e) => this._handleTouchStart(e), { passive: false });
      this.canvas.addEventListener("touchmove", (e) => this._handleTouchMove(e), { passive: false });
      this.canvas.addEventListener("touchend", (e) => this._handleTouchEnd(e), { passive: false });
      this.canvas.addEventListener("touchcancel", (e) => this._handleTouchEnd(e), { passive: false });

      window.addEventListener("keydown", (e) => {
        if (e.code === "Space" && this.drawMode !== "browse") {
          const tag = e.target && e.target.tagName ? e.target.tagName.toUpperCase() : "";
          if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") return;
          e.preventDefault();
          if (!this._spacePressed) {
            this._spacePressed = true;
            this.canvas.classList.add("pan-ready");
          }
        }
      });

      window.addEventListener("keyup", (e) => {
        if (e.code === "Space" && this._spacePressed) {
          this._spacePressed = false;
          this.canvas.classList.remove("pan-ready");
        }
      });

      window.addEventListener("blur", () => {
        if (this._spacePressed) {
          this._spacePressed = false;
          this.canvas.classList.remove("pan-ready");
        }
      });
    }

    // ---------------- touch gestures (mobile / tablet) ----------------
    _touchPoint(touch) {
      const rect = this.canvas.getBoundingClientRect();
      return { x: touch.clientX - rect.left, y: touch.clientY - rect.top };
    }

    _cancelLongPress() {
      if (this._longPressTimer) {
        clearTimeout(this._longPressTimer);
        this._longPressTimer = null;
      }
    }

    _breakFollowForTouch() {
      if (!this.followPlayer) return;
      this.followPlayer = false;
      this.callbacks.onFollowBreak?.();
    }

    /** Rotated screen position of a normalized map point (labels/hit-testing). */
    _screenPoint(nx, ny) {
      const base = this.mapToScreen(nx, ny);
      if (!this._mapRotation) return base;
      const cx = this._width / 2;
      const cy = this._height / 2;
      const dx = base.x - cx;
      const dy = base.y - cy;
      const cos = Math.cos(this._mapRotation);
      const sin = Math.sin(this._mapRotation);
      return { x: cx + dx * cos - dy * sin, y: cy + dx * sin + dy * cos };
    }

    _toggleWaypointAt(sx, sy) {
      if (this.waypoint) {
        const wp = this._screenPoint(this.waypoint.x, this.waypoint.y);
        if (Math.hypot(wp.x - sx, wp.y - sy) <= 26) {
          this.clearWaypoint();
          return;
        }
      }
      const norm = this.screenToMap(sx, sy);
      this.setWaypoint({ x: clamp(norm.x, 0, 1), y: clamp(norm.y, 0, 1) });
    }

    _beginTouchPan(pt) {
      this._cancelLongPress();
      this._touchMode = "pan";
      this._touchStart = pt;
      this._touchLast = pt;
      this._touchMoved = false;
      this._panOriginX = this.panX;
      this._panOriginY = this.panY;
      // After a pinch, the finger left on the glass must never turn into a
      // long-press waypoint; only a fresh single-finger contact may.
      if (this._multiTouchSession) return;
      this._longPressTimer = setTimeout(() => {
        this._longPressTimer = null;
        if (this._touchMode !== "pan" || this._touchMoved || this._multiTouchSession) return;
        if (this.drawMode !== "browse") return; // drawing taps must stay taps
        this._touchMode = "longpress";
        // Same behaviour as PC Ctrl+Left click: set, or clear when tapping the marker.
        this._toggleWaypointAt(this._touchStart.x, this._touchStart.y);
        if (navigator.vibrate) {
          try {
            navigator.vibrate(25);
          } catch (_) {
            /* ignore */
          }
        }
      }, 500);
    }

    _beginPinch(touches) {
      this._cancelLongPress();
      this._touchMode = "pinch";
      this._multiTouchSession = true;
      this._autoFitPending = false;
      const a = this._touchPoint(touches[0]);
      const b = this._touchPoint(touches[1]);
      const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
      this._pinch = {
        startDist: Math.max(1, Math.hypot(a.x - b.x, a.y - b.y)),
        startZoom: this.zoom,
        // In follow mode (incl. heading-up) the camera stays locked on the player:
        // pinch only changes zoom, so the rotation pivot never moves under the fingers.
        followLocked: this.followPlayer,
        norm: this.screenToMap(mid.x, mid.y),
      };
    }

    _handleTouchStart(e) {
      if (this.overlayMode) return;
      if (e.cancelable) e.preventDefault();
      this._lastTouchEnd = 0;
      this._gestureActive = true;
      const touches = Array.from(e.touches || []);
      if (touches.length >= 2) {
        this._beginPinch(touches);
      } else if (touches.length === 1) {
        this._multiTouchSession = false;
        this._beginTouchPan(this._touchPoint(touches[0]));
      }
    }

    _handleTouchMove(e) {
      if (this.overlayMode) return;
      if (e.cancelable) e.preventDefault();
      const touches = Array.from(e.touches || []);
      if (this._touchMode === "pinch" && this._pinch && touches.length >= 2) {
        const a = this._touchPoint(touches[0]);
        const b = this._touchPoint(touches[1]);
        const mid = { x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 };
        const dist = Math.hypot(a.x - b.x, a.y - b.y);
        const nextZoom = clamp(
          this._pinch.startZoom * (dist / this._pinch.startDist),
          this.minZoom,
          this.maxZoom
        );
        this._autoFitPending = false;
        this.zoom = nextZoom;
        if (!(this._pinch.followLocked && this.followPlayer)) {
          const { baseW, baseH } = this._getBaseSize();
          const drawW = baseW * nextZoom;
          const drawH = baseH * nextZoom;
          const anchor = this._unrotateScreen(mid.x, mid.y);
          this.panX = anchor.x - this._pinch.norm.x * drawW - this._width / 2 + drawW / 2;
          this.panY = anchor.y - this._pinch.norm.y * drawH - this._height / 2 + drawH / 2;
        }
        this.markDirty();
        this.callbacks.onZoomChange?.(Math.round(nextZoom * 100));
        return;
      }
      if (this._touchMode === "pan" && touches.length === 1 && this._touchStart) {
        const pt = this._touchPoint(touches[0]);
        const dx = pt.x - this._touchStart.x;
        const dy = pt.y - this._touchStart.y;
        if (!this._touchMoved && Math.hypot(dx, dy) > 6) {
          this._touchMoved = true;
          this._autoFitPending = false;
          this._cancelLongPress();
          this._breakFollowForTouch();
        }
        if (this._touchMoved) {
          const last = this._touchLast || pt;
          const step = this._rotateDelta(pt.x - last.x, pt.y - last.y);
          this.panX += step.x;
          this.panY += step.y;
          this.markDirty();
        }
        this._touchLast = pt;
      }
    }

    _handleTouchEnd(e) {
      if (this.overlayMode) return;
      if (e.cancelable) e.preventDefault();
      this._cancelLongPress();
      const remaining = Array.from(e.touches || []);
      const wasTap =
        this._touchMode === "pan" && !this._touchMoved && !this._multiTouchSession && this._touchStart;

      if (remaining.length === 1 && this._touchMode !== "longpress") {
        this._beginTouchPan(this._touchPoint(remaining[0]));
        this._lastTouchEnd = 0;
        return;
      }

      // Touch drawing: a clean single-finger tap = one editor click; in browse mode = target lock toggle.
      if (remaining.length === 0 && wasTap) {
        if (this.drawMode !== "browse") {
          const norm = this.screenToMap(this._touchStart.x, this._touchStart.y);
          this.callbacks.onEditorClick?.(clamp(norm.x, 0, 1), clamp(norm.y, 0, 1), e);
          this.callbacks.onEditorMove?.(clamp(norm.x, 0, 1), clamp(norm.y, 0, 1));
        } else if (this._bombTargetPickMode || this._isDirectBombingClickActive()) {
          const norm = this.screenToMap(this._touchStart.x, this._touchStart.y);
          if (this._bombTargetPickMode) {
            this.setBombTargetPickMode(false);
          }
          this.callbacks.onBombTargetPicked?.(clamp(norm.x, 0, 1), clamp(norm.y, 0, 1));
        } else {
          this._handleTargetClickAt(this._touchStart.x, this._touchStart.y, 28);
        }
      }

      if (remaining.length === 0) {
        this._touchMode = null;
        this._pinch = null;
        this._touchStart = null;
        this._touchLast = null;
        this._multiTouchSession = false;
        this._gestureActive = false;
        this._lastTouchEnd = Date.now();
      }
    }

    resize() {
      const parent = this.canvas.parentElement;
      if (!parent) return;
      this._mobilePerfMode = detectMobilePerfMode();
      const rect = parent.getBoundingClientRect();
      const rawW = parent.clientWidth > 0 ? parent.clientWidth : Math.floor(rect.width);
      const rawH = parent.clientHeight > 0 ? parent.clientHeight : Math.floor(rect.height);
      if (rawW <= 0 || rawH <= 0) {
        return;
      }
      const w = Math.max(100, Math.round(rawW));
      const h = Math.max(100, Math.round(rawH));
      const dpr = this._getEffectiveDpr();
      const targetCanvasW = Math.max(100, Math.round(w * dpr));
      const targetCanvasH = Math.max(100, Math.round(h * dpr));
      // Mobile URL-bar show/hide fires many resize events; skip no-op reallocations.
      if (
        w === this._width &&
        h === this._height &&
        dpr === this._dpr &&
        this.canvas.width === targetCanvasW &&
        this.canvas.height === targetCanvasH
      ) {
        return;
      }
      const prevW = this._width || w;
      const prevH = this._height || h;
      this._width = w;
      this._height = h;
      this._dpr = dpr;
      this.canvas.width = targetCanvasW;
      this.canvas.height = targetCanvasH;
      this.markDirty();
      if (this.overlayMode) {
        if (this._overlayManualZoom || this._overlayManualPan) {
          if (prevW > 0 && prevH > 0) {
            this.panX *= w / prevW;
            this.panY *= h / prevH;
            const maxPanX = w * 0.65 * this.zoom;
            const maxPanY = h * 0.65 * this.zoom;
            this.panX = Math.max(-maxPanX, Math.min(maxPanX, this.panX));
            this.panY = Math.max(-maxPanY, Math.min(maxPanY, this.panY));
          }
        } else {
          this.fitCombatZone();
        }
        if (typeof this._render === "function") {
          this._render(performance.now());
        }
      }
    }

    _getBaseSize() {
      const pad = this.overlayMode ? 1.0 : 0.94;
      const maxW = this._width * pad;
      const maxH = this._height * pad;
      let aspect = 1.0;
      if (this.mapImgLoaded && this.mapImg && this.mapImg.naturalHeight > 0) {
        aspect = this.mapImg.naturalWidth / this.mapImg.naturalHeight;
      }
      let baseW = maxW;
      let baseH = baseW / aspect;
      if (baseH > maxH) {
        baseH = maxH;
        baseW = baseH * aspect;
      }
      return { baseW, baseH };
    }

    getEffectiveOverlayParams() {
      return computeEffectiveOverlayParams({
        overlayMode: this.overlayMode,
        baseMapBgOpacity: this.overlayMapBgOpacity,
        baseTacticalOpacity: this.overlayTacticalOpacity,
        baseDedupeNativeIcons: this.overlayDedupeNativeIcons,
        baseInnerScale: this.mapInnerScale,
        baseInnerOffsetX: this.mapInnerOffsetX,
        baseInnerOffsetY: this.mapInnerOffsetY,
        manualCalibrating: this.overlayManualCalibrating,
        twoPointAlignActive: this.overlayTwoPointAlignActive,
        autoRestoreBgInAir: this.overlayAutoRestoreBgInAir,
        isAirOverlayContext: this.overlayAirContext,
        airManualBgOverride: this.overlayAirManualBgOverride,
        airManualBgOpacity: this.overlayAirManualBgOpacity,
        lastNonZeroBgOpacity: this.overlayLastNonZeroBgOpacity,
      });
    }

    _hasInnerCalibration() {
      if (!this.overlayMode) return false;
      const eff = this.getEffectiveOverlayParams();
      return (
        Math.abs((eff.effectiveInnerScale || 1) - 1.0) > 1e-4 ||
        Math.abs(eff.effectiveInnerOffsetX || 0) > 0.1 ||
        Math.abs(eff.effectiveInnerOffsetY || 0) > 0.1
      );
    }

    _isFollowSuppressedForOverlay(eff) {
      if (!this.overlayMode) return false;
      const e = eff || this.getEffectiveOverlayParams();
      const isGroundOverlay = !this.airModeActive && !(e && e.airContextActive);
      const bgHidden = Boolean(e && !e.bgVisible);
      return Boolean(isGroundOverlay && bgHidden);
    }

    _isEffectiveFollowPlayer(eff) {
      return Boolean(this.followPlayer && !this._isFollowSuppressedForOverlay(eff));
    }

    _getMapRect() {
      const { baseW, baseH } = this._getBaseSize();
      const eff = this.getEffectiveOverlayParams();
      const innerScale = this.overlayMode ? clamp(Number(eff.effectiveInnerScale) || 1.0, 0.75, 2.5) : 1.0;
      const innerOffX = this.overlayMode ? clamp(Number(eff.effectiveInnerOffsetX) || 0, -1600, 1600) : 0;
      const innerOffY = this.overlayMode ? clamp(Number(eff.effectiveInnerOffsetY) || 0, -1600, 1600) : 0;
      const drawW = baseW * this.zoom * innerScale;
      const drawH = baseH * this.zoom * innerScale;

      if (this._isEffectiveFollowPlayer(eff) && !this._overlayManualPan) {
        const player = this._renderPlayer || this.objects.find((o) => o.role === "player");
        if (player && typeof player.x === "number" && typeof player.y === "number") {
          this.panX = (0.5 - player.x) * drawW;
          this.panY = (0.5 - player.y) * drawH;
        }
      }

      let panX = this.panX;
      let panY = this.panY;
      if (this._isFollowSuppressedForOverlay(eff) && !this._overlayManualPan && this._hasInnerCalibration()) {
        panX = 0;
        panY = 0;
      }
      if (this.overlayMode && !this._hasInnerCalibration()) {
        // Clamp pan so zoomed combat zone fills all 4 edges without blank gaps
        const maxPanX = Math.max(0, (drawW - this._width) / 2);
        const maxPanY = Math.max(0, (drawH - this._height) / 2);
        panX = clamp(panX, -maxPanX, maxPanX);
        panY = clamp(panY, -maxPanY, maxPanY);
      }

      const x = this._width / 2 - drawW / 2 + panX + innerOffX;
      const y = this._height / 2 - drawH / 2 + panY + innerOffY;
      return { x, y, w: drawW, h: drawH };
    }

    mapToScreen(nx, ny, rect) {
      const r = rect || this._getMapRect();
      return {
        x: r.x + nx * r.w,
        y: r.y + ny * r.h,
      };
    }

    /** Rotate a screen point back into the unrotated (map) frame. */
    _unrotateScreen(sx, sy) {
      if (!this._mapRotation) return { x: sx, y: sy };
      const cx = this._width / 2;
      const cy = this._height / 2;
      const dx = sx - cx;
      const dy = sy - cy;
      const cos = Math.cos(this._mapRotation);
      const sin = Math.sin(this._mapRotation);
      return { x: cx + dx * cos + dy * sin, y: cy - dx * sin + dy * cos };
    }

    /** Rotate a screen-space delta into the unrotated (pan) frame. */
    _rotateDelta(dx, dy) {
      if (!this._mapRotation) return { x: dx, y: dy };
      const cos = Math.cos(this._mapRotation);
      const sin = Math.sin(this._mapRotation);
      return { x: dx * cos + dy * sin, y: -dx * sin + dy * cos };
    }

    /** Draw a label at (x,y) while cancelling the map rotation so text stays upright. */
    _withUpright(ctx, x, y, drawFn) {
      if (!this._mapRotation) {
        drawFn(ctx, x, y);
        return;
      }
      ctx.save();
      ctx.translate(x, y);
      ctx.rotate(-this._mapRotation);
      drawFn(ctx, 0, 0);
      ctx.restore();
    }

    screenToMap(sx, sy) {
      const p = this._unrotateScreen(sx, sy);
      const r = this._getMapRect();
      return {
        x: (p.x - r.x) / (r.w || 1),
        y: (p.y - r.y) / (r.h || 1),
      };
    }

    fitToViewport() {
      this._autoFitPending = false;
      this.fitCombatZone();
    }

    armAutoFit() {
      if (this.overlayMode && (this._overlayManualZoom || this._overlayManualPan)) {
        return;
      }
      this._autoFitPending = true;
      this.fitCombatZone();
    }

    _computeCombatZoneView() {
      const eff = this.overlayMode ? this.getEffectiveOverlayParams() : null;
      if (this.overlayMode && (this.airModeActive || (eff && eff.airContextActive) || this._hasInnerCalibration())) {
        return null;
      }
      const anchors = [];
      let hasBattleAnchors = false;

      const engine = global.WTTacticalEngine;
      const groundSp = !this.airModeActive && engine && engine.extractGroundSpawns
        ? engine.extractGroundSpawns(this.objects, this.objects.filter((o) => o && o.role === "capture_zone"), [], null)
        : null;
      const validGroundSpawns = groundSp ? new Set([...groundSp.allySpawns, ...groundSp.enemySpawns]) : null;

      for (const obj of this.objects) {
        if (!obj || typeof obj.x !== "number" || typeof obj.y !== "number") continue;
        if (obj.x < 0 || obj.x > 1 || obj.y < 0 || obj.y > 1) continue;
        const isTankSpawn =
          (obj.role === "spawn_ally" || obj.role === "spawn_enemy") &&
          (!validGroundSpawns || validGroundSpawns.has(obj)) &&
          !/fighter|bomber|heli|airfield|aircraft/.test(String(obj.type || "").toLowerCase());
        if (obj.role === "capture_zone" || isTankSpawn) {
          anchors.push([obj.x, obj.y]);
          hasBattleAnchors = true;
        }
      }

      if (!hasBattleAnchors) {
        // Fallback when 8111 live spawns/caps are absent: frame visible preset vector routes
        for (const layer of this.vectorLayers) {
          if (!layer || !layer.visible || !Array.isArray(layer.elements)) continue;
          for (const el of layer.elements) {
            if (!el) continue;
            if ((el.kind === "polyline" || el.kind === "curve") && Array.isArray(el.points)) {
              for (const p of el.points) {
                if (Array.isArray(p) && p.length >= 2) {
                  anchors.push(this._refToDisplayNorm(p[0], p[1]));
                }
              }
            } else if ((el.kind === "marker" || el.kind === "zone" || el.kind === "ellipse") && Array.isArray(el.point)) {
              anchors.push(this._refToDisplayNorm(el.point[0], el.point[1]));
            }
          }
        }
      }

      if (anchors.length < 2) return null;

      let minX = 1, maxX = 0, minY = 1, maxY = 0;
      for (const [x, y] of anchors) {
        if (x < minX) minX = x;
        if (x > maxX) maxX = x;
        if (y < minY) minY = y;
        if (y > maxY) maxY = y;
      }

      const span = Math.max(maxX - minX, maxY - minY, 0.12);
      const pad = Math.max(0.05, span * 0.18);
      const pMinX = clamp(minX - pad, 0, 1);
      const pMaxX = clamp(maxX + pad, 0, 1);
      const pMinY = clamp(minY - pad, 0, 1);
      const pMaxY = clamp(maxY + pad, 0, 1);

      const boxW = Math.max(0.14, pMaxX - pMinX);
      const boxH = Math.max(0.14, pMaxY - pMinY);
      const { baseW, baseH } = this._getBaseSize();
      const viewW = this._width || baseW;
      const viewH = this._height || baseH;
      const targetZoom = clamp(Math.min(viewW / (boxW * baseW), viewH / (boxH * baseH)), 1.0, 4.0);
      if (targetZoom < 1.12) return null;

      const centerX = (pMinX + pMaxX) / 2;
      const centerY = (pMinY + pMaxY) / 2;
      return {
        zoom: targetZoom,
        panX: (0.5 - centerX) * baseW * targetZoom,
        panY: (0.5 - centerY) * baseH * targetZoom,
        centerX,
        centerY,
      };
    }

    fitCombatZone() {
      const view = this._computeCombatZoneView();
      if (view) {
        this.zoom = view.zoom;
        if (!this._isEffectiveFollowPlayer()) {
          this.panX = view.panX;
          this.panY = view.panY;
        }
        this._lastCombatFit = view;
        this.markDirty();
        this.callbacks.onZoomChange?.(Math.round(this.zoom * 100));
        return true;
      }
      this.zoom = 1.0;
      this.panX = 0;
      this.panY = 0;
      this._lastCombatFit = null;
      this.markDirty();
      this.callbacks.onZoomChange?.(100);
      return false;
    }

    resetView() {
      this._autoFitPending = false;
      const combatView = this._computeCombatZoneView();
      if (combatView) {
        const atCombatFit =
          Math.abs(this.zoom - combatView.zoom) < 0.05 &&
          Math.hypot(this.panX - combatView.panX, this.panY - combatView.panY) < 12;
        if (!atCombatFit) {
          this.zoom = combatView.zoom;
          if (!this._isEffectiveFollowPlayer()) {
            this.panX = combatView.panX;
            this.panY = combatView.panY;
          }
          this._lastCombatFit = combatView;
          this.markDirty();
          this.callbacks.onZoomChange?.(Math.round(this.zoom * 100));
          return;
        }
      }
      this.zoom = 1.0;
      this.panX = 0;
      this.panY = 0;
      this._lastCombatFit = null;
      this._overlayManualPan = false;
      this._overlayManualZoom = false;
      this._overlayMinimapHoverActive = false;
      this._overlayDragging = false;
      this._overlayDragLastX = 0;
      this._overlayDragLastY = 0;
      this._overlayDragMoved = 0;
      this._overlayDragStartedAt = 0;
      this._overlayDragButton = -1;
      this._overlayLastRClickAt = 0;
      this.markDirty();
      this.callbacks.onZoomChange?.(100);
    }

    applyOverlayWheelZoom(delta, anchorNormX, anchorNormY) {
      if (!this.overlayMode || !delta) return;
      const steps = clamp(delta / 120, -3, 3);
      const factor = Math.pow(1.16, steps);
      const nextZoom = clamp(this.zoom * factor, 1.0, this.maxZoom);
      if (Math.abs(nextZoom - this.zoom) < 1e-4) {
        return;
      }

      const effectiveFollow = this._isEffectiveFollowPlayer();
      if (effectiveFollow && !this._overlayManualPan) {
        this._getMapRect();
      }
      const ax = clamp(Number.isFinite(anchorNormX) ? anchorNormX : 0.5, 0, 1);
      const ay = clamp(Number.isFinite(anchorNormY) ? anchorNormY : 0.5, 0, 1);
      const sx = ax * (this._width || 1);
      const sy = ay * (this._height || 1);

      const norm = this.screenToMap(sx, sy);
      const anchor = this._unrotateScreen(sx, sy);
      const { baseW, baseH } = this._getBaseSize();
      const nextDrawW = baseW * nextZoom;
      const nextDrawH = baseH * nextZoom;

      this._autoFitPending = false;
      this._overlayManualZoom = true;
      this.zoom = nextZoom;

      if (!effectiveFollow || this._overlayManualPan) {
        const maxPanX = Math.max(0, (nextDrawW - this._width) / 2);
        const maxPanY = Math.max(0, (nextDrawH - this._height) / 2);
        const rawPanX = anchor.x - norm.x * nextDrawW - this._width / 2 + nextDrawW / 2;
        const rawPanY = anchor.y - norm.y * nextDrawH - this._height / 2 + nextDrawH / 2;
        this.panX = clamp(rawPanX, -maxPanX, maxPanX);
        this.panY = clamp(rawPanY, -maxPanY, maxPanY);
      }

      this.markDirty();
      this.callbacks.onZoomChange?.(Math.round(this.zoom * 100));
    }

    applyOverlayPan(dx, dy) {
      if (!this.overlayMode) return;
      if (!Number.isFinite(dx) || !Number.isFinite(dy)) return;
      if (this._isEffectiveFollowPlayer() && !this._overlayManualPan) {
        this._getMapRect();
      }
      this._autoFitPending = false;
      this._overlayManualPan = true;

      const { baseW, baseH } = this._getBaseSize();
      const drawW = baseW * this.zoom;
      const drawH = baseH * this.zoom;
      const maxPanX = Math.max(0, (drawW - this._width) / 2);
      const maxPanY = Math.max(0, (drawH - this._height) / 2);
      const step = this._rotateDelta(dx, dy);

      this.panX = clamp(this.panX + step.x, -maxPanX, maxPanX);
      this.panY = clamp(this.panY + step.y, -maxPanY, maxPanY);
      this.markDirty();
    }

    resetOverlayView() {
      if (!this.overlayMode) return;
      this.resize();
      this._overlayManualPan = false;
      this._overlayManualZoom = false;
      this._autoFitPending = false;
      this.fitCombatZone();
      this.markDirty();
    }

    _isOverlayMapInteractive() {
      if (!this.overlayMode) return false;
      return !document.documentElement.classList.contains("overlay-interactive");
    }

    _endOverlayDrag() {
      this._overlayDragging = false;
      this._overlayDragButton = -1;
      this.canvas.classList.remove("ov-map-grabbing");
    }

    setOverlayMinimapHoverActive(active) {
      const next = Boolean(active);
      if (this._overlayMinimapHoverActive === next) return;
      this._overlayMinimapHoverActive = next;
      if (!next && this._overlayDragging) {
        this._endOverlayDrag();
      }
    }

    setDrawMode(mode) {
      this.drawMode = mode || "browse";
      this.canvas.classList.toggle("drawing", this.drawMode !== "browse");
      if (this.drawMode === "browse") {
        this._spacePressed = false;
        this.canvas.classList.remove("pan-ready");
      }
      this.markDirty();
    }

    setFollowPlayer(enabled) {
      this.followPlayer = !!enabled;
      this.markDirty();
    }

    /**
     * Toggle "heading up" (player nose points to 12 o'clock).
     * snap=true jumps straight to the target angle (used when entering the editor,
     * where an animated map would make drawing inaccurate).
     */
    setHeadingUp(enabled, snap) {
      this.headingUp = !!enabled;
      if (snap && !this.headingUp) {
        this._mapRotation = 0;
      }
      this.markDirty();
    }

    _headingUpTarget() {
      if (this.overlayMode || !this.headingUp) return 0;
      return normalizeAngle(-Math.PI / 2 - this.lastPlayerHeading);
    }

    _updateRotation(dt) {
      // Freeze rotation while a manual drag / anchored pinch is in progress:
      // otherwise the heading-up animation rotates the map under the finger.
      if (this._gestureActive && !this.followPlayer) {
        return;
      }

      const target = this._headingUpTarget();
      const diff = normalizeAngle(target - this._mapRotation);
      if (Math.abs(diff) < 0.0015) {
        this._mapRotation = target;
        return;
      }
      // Exponential smoothing: fast enough to follow turns, slow enough to
      // swallow the per-frame jitter of dx/dy while the hull creeps around.
      const alpha = 1 - Math.exp(-dt * 7);
      this._mapRotation = normalizeAngle(this._mapRotation + diff * alpha);
    }

    /**
     * Timestamp-based linear interpolation (Lerp) for player and ally/enemy vehicles.
     * Smoothly bridges 10-20 Hz telemetry updates at 60/120 Hz without rubber-banding on respawns.
     */
    _updateEntityInterpolation(nowMs) {
      const tNow = typeof nowMs === "number" && Number.isFinite(nowMs) ? nowMs : 0;
      const pi = this._playerInterp;
      if (pi) {
        const dur = Math.max(16, pi.dur || 95);
        const u = clamp((tNow - pi.startTs) / dur, 0, 1);
        const curX = pi.startX + (pi.targetX - pi.startX) * u;
        const curY = pi.startY + (pi.targetY - pi.startY) * u;
        const curH = normalizeAngle(pi.startH + normalizeAngle(pi.targetH - pi.startH) * u);
        this._renderPlayer = { x: curX, y: curY };
        this._renderPlayerHeading = curH;
      } else {
        this._renderPlayer = null;
        this._renderPlayerHeading = null;
      }

      if (this._unitRenderStates && this._unitRenderStates.size > 0) {
        for (const st of this._unitRenderStates.values()) {
          const dur = Math.max(16, st.dur || 95);
          const u = clamp((tNow - st.startTs) / dur, 0, 1);
          st.curX = st.startX + (st.targetX - st.startX) * u;
          st.curY = st.startY + (st.targetY - st.startY) * u;
          if (st.hasHeading) {
            st.curH = normalizeAngle(st.startH + normalizeAngle(st.targetH - st.startH) * u);
          }
        }
      }
    }

    _syncUnitInterpolationTargets(objects, sampleNow, durMs) {
      if (!this._unitRenderStates) {
        this._unitRenderStates = new Map();
      }
      const prevMap = this._unitRenderStates;
      const nextMap = new Map();
      const buckets = new Map();

      for (const [k, st] of prevMap.entries()) {
        if (!buckets.has(st.group)) buckets.set(st.group, []);
        buckets.get(st.group).push({ key: k, st, used: false });
      }

      const maxMatchDist = 0.06;
      for (const obj of objects) {
        if (!obj || (obj.role !== "ally" && obj.role !== "enemy")) continue;
        if (typeof obj.x !== "number" || typeof obj.y !== "number") continue;
        const group = `${obj.role}|${String(obj.type || "").toLowerCase()}|${String(obj.icon || "").toLowerCase()}`;
        const hasHeading =
          typeof obj.dx === "number" &&
          typeof obj.dy === "number" &&
          (Math.abs(obj.dx) > 1e-4 || Math.abs(obj.dy) > 1e-4);
        const targetH = hasHeading ? Math.atan2(obj.dy, obj.dx) : -Math.PI / 2;

        let matched = null;
        const list = buckets.get(group);
        if (list) {
          let bestDist = maxMatchDist;
          for (const cand of list) {
            if (cand.used) continue;
            const d = Math.hypot(obj.x - cand.st.targetX, obj.y - cand.st.targetY);
            if (d < bestDist) {
              bestDist = d;
              matched = cand;
            }
          }
        }

        let key;
        if (matched) {
          matched.used = true;
          key = matched.key;
          const prev = matched.st;
          const startX = typeof prev.curX === "number" ? prev.curX : prev.targetX;
          const startY = typeof prev.curY === "number" ? prev.curY : prev.targetY;
          const startH = prev.hasHeading ? (typeof prev.curH === "number" ? prev.curH : prev.targetH) : targetH;
          nextMap.set(key, {
            group,
            startX,
            startY,
            targetX: obj.x,
            targetY: obj.y,
            curX: startX,
            curY: startY,
            hasHeading,
            startH,
            targetH,
            curH: startH,
            startTs: sampleNow,
            dur: durMs,
          });
        } else {
          this._unitStateSeq += 1;
          key = `u_${this._unitStateSeq}`;
          nextMap.set(key, {
            group,
            startX: obj.x,
            startY: obj.y,
            targetX: obj.x,
            targetY: obj.y,
            curX: obj.x,
            curY: obj.y,
            hasHeading,
            startH: targetH,
            targetH,
            curH: targetH,
            startTs: sampleNow,
            dur: 0,
          });
        }
        obj._interpKey = key;
      }

      this._unitRenderStates = nextMap;
    }

    _trimPlayerTrail() {
      let total = 0;
      for (const seg of this.playerTrail) total += seg.length;
      while (total > this.trailMaxLen && this.playerTrail.length > 0) {
        const oldest = this.playerTrail[0];
        if (oldest.length > 0) {
          oldest.shift();
          total -= 1;
        }
        if (oldest.length === 0) {
          this.playerTrail.shift();
        }
      }
    }

    setTrailMaxLength(len) {
      this.trailMaxLen = Math.max(5, Number(len) || 45);
      this._trimPlayerTrail();
    }

    clearPlayerTrail() {
      this.playerTrail = [];
      this.lastPlayerPos = null;
      this._renderPlayer = null;
      this._renderPlayerHeading = null;
      this._playerInterp = null;
      if (this._unitRenderStates) this._unitRenderStates.clear();
      this._playerWasAbsent = false;
      this._lastVehicleKey = null;
      this._activeSpawn = null;
      this._dynamicRoutes = [];
      this._recentPings = [];
      this._lastLiveFingerprint = "";
      this._lastTacticalRecomputeAt = 0;
      this._overlayManualPan = false;
      this._overlayManualZoom = false;
      this._overlayMinimapHoverActive = false;
      this._overlayDragging = false;
      this._overlayDragLastX = 0;
      this._overlayDragLastY = 0;
      this._overlayDragMoved = 0;
      this._overlayDragStartedAt = 0;
      this._overlayDragButton = -1;
      this._overlayLastRClickAt = 0;
      this.resetAllyTracking();
      this.armAutoFit();
      this.markDirty();
    }

    setAllyAlertEnabled(enabled) {
      this.allyAlertEnabled = !!enabled;
      if (!this.allyAlertEnabled) {
        this._allyAlerts = [];
      }
    }

    // [SLICE-3E: INTEL TRACKER]
    setIntelEnabled(enabled) {
      const next = !!enabled;
      if (this._intelEnabled !== next) {
        this._intelEnabled = next;
        this.markDirty();
      }
    }

    setIntelState(intelState) {
      this._intelState = intelState || null;
      this.markDirty();
    }

    setIntelHighlight(enemyId) {
      const next = String(enemyId || "");
      if (this._intelHighlightedId !== next) {
        this._intelHighlightedId = next;
        this.markDirty();
      }
    }

    setAllyAlertRadius(meters) {
      const val = Number(meters);
      if (!Number.isNaN(val)) {
        this.allyAlertRadiusM = clamp(Math.round(val), 40, 300);
      }
    }

    resetAllyTracking() {
      this._trackedAllies = [];
      this._allyAlerts = [];
      this._pendingAllyLosses = [];
      this._groundRoutesSuppressed = false;
      this._momentumState = null;
      this._lastCollectiveRevokeAt = 0;
      this._allyWrecks = [];
      this._selfWrecks = [];
      this._selfWreckSeq = 0;
      this._dangerZones = [];
      this._dangerVersion = -1;
      this._dangerCacheKey = "";
      if (this._notifiedWreckKeys) {
        this._notifiedWreckKeys.clear();
      } else {
        this._notifiedWreckKeys = new Set();
      }
      if (this._activeDangerZoneKeys) {
        this._activeDangerZoneKeys.clear();
      } else {
        this._activeDangerZoneKeys = new Set();
      }
      this._frontlinePoints = null;
      this._wasPlayerAlive = false;
      this._playerAbsentFrames = 0;
      this._lastAlivePlayerPos = null;
      this._lastAliveModel = "";
      this._droneControlActive = false;
      this._droneFlightActive = false;
      this._droneGraceUntil = 0;
      this._wasGroundPlayer = false;
      this._lastGroundPlayerPos = null;
      this._groundAnchor = null;
      this._groundAnchorHistory = [];
      this._lastPlayerSample = null;
      this._fastFlightFrames = 0;
      this._lockedBattleMode = null;
      this.subMode = "ground";
      this._airEnvelope = null;
      this._playerLifeState = "waiting_spawn";
      this._validFalseSince = 0;
      this._lastSelfDeathAt = 0;
      this._consumedDeathKeys = new Set();
      this._activeMatchId = "";
      this._excludePlayerFromFrontline = false;
      this._lastAirBadgeKey = "";
      this._allyTrackResetAt = Date.now();
    }

    setStrategyTier(tier) {
      this.strategyTier = tier || "off";
      this._recomputeRecommendations();
      this.markDirty();
    }

    setShowFrontline(enabled) {
      this.showFrontline = !!enabled;
      this.markDirty();
    }

    setShowAirEnvelopes(enabled) {
      this.showAirEnvelopes = !!enabled;
      this.markDirty();
    }

    setShowGroundRangeRings(enabled) {
      this.showGroundRangeRings = !!enabled;
      this.markDirty();
    }

    setGroundRangeRings(rings) {
      const defaults = [300, 600, 1000];
      const list = Array.isArray(rings) ? rings : Array.from(arguments);
      const next = defaults.map((def, idx) => {
        const raw = list[idx];
        if (raw === undefined || raw === null || raw === "") {
          return def;
        }
        const n = Number(raw);
        if (!Number.isFinite(n)) return def;
        return clamp(Math.round(n), 0, 4000);
      });
      this.groundRangeRingsM = next;
      this.markDirty();
    }

    _normalizeHexColor(raw, fallback) {
      if (typeof raw !== "string") return fallback;
      const s = raw.trim().toLowerCase();
      if (/^#[0-9a-f]{6}$/.test(s)) return s;
      if (/^#[0-9a-f]{3}$/.test(s)) {
        return `#${s[1]}${s[1]}${s[2]}${s[2]}${s[3]}${s[3]}`;
      }
      return fallback;
    }

    _hexToRgba(hex, alpha) {
      const norm = this._normalizeHexColor(hex, "#38bdf8");
      const r = parseInt(norm.slice(1, 3), 16);
      const g = parseInt(norm.slice(3, 5), 16);
      const b = parseInt(norm.slice(5, 7), 16);
      const a = Math.round(clamp(Number(alpha) || 0, 0, 1) * 1000) / 1000;
      return `rgba(${r}, ${g}, ${b}, ${a})`;
    }

    setGroundRangeRingColors(colors) {
      const defaults = ["#38bdf8", "#e2e8f0", "#fbbf24"];
      const list = Array.isArray(colors) ? colors : Array.from(arguments);
      this.groundRangeRingColors = defaults.map((def, idx) => this._normalizeHexColor(list[idx], def));
      this.markDirty();
    }

    setGroundRangeRingAlpha(alpha) {
      const n = Number(alpha);
      if (Number.isFinite(n)) {
        this.groundRangeRingAlpha = Math.round(clamp(n, 0.15, 1.0) * 100) / 100;
        this.markDirty();
      }
    }

    getGroundRangeRingsConfig() {
      return {
        enabled: this.showGroundRangeRings,
        rings: Array.isArray(this.groundRangeRingsM) ? [...this.groundRangeRingsM] : [300, 600, 1000],
        colors: Array.isArray(this.groundRangeRingColors)
          ? [...this.groundRangeRingColors]
          : ["#38bdf8", "#e2e8f0", "#fbbf24"],
        alpha: Number.isFinite(this.groundRangeRingAlpha) ? this.groundRangeRingAlpha : 0.75,
      };
    }

    setShowNotchGuides(enabled) {
      this.showNotchGuides = !!enabled;
      this.markDirty();
    }

    _recomputeAirFrontlineAndThreatBand(nowMs) {
      if (!this.airModeActive || !global.WTTacticalEngine) {
        this._airThreatBand = null;
        return;
      }
      const hud = this._lastState && this._lastState.hud_events;
      const hudCombatActive = Boolean(
        hud && ((Number(hud.hud_kills) || 0) > 0 || (Array.isArray(hud.recent_ally_deaths) && hud.recent_ally_deaths.length > 0))
      );
      this._airThreatBand = global.WTTacticalEngine.computeAirThreatBand(this.objects, this._airThreatBand, {
        widthPct: this.airThreatBandWidthPct,
        offsetPct: this.airThreatBandOffsetPct,
        nowMs: Number.isFinite(nowMs) ? nowMs : Date.now(),
        hudCombatActive,
      });
      this._frontlinePoints =
        this._airThreatBand && Array.isArray(this._airThreatBand.frontlinePoints)
          ? this._airThreatBand.frontlinePoints
          : null;
    }

    setShowAirThreatBand(enabled) {
      this.showAirThreatBand = !!enabled;
      if (this.showAirThreatBand && this.airModeActive) {
        this._recomputeAirFrontlineAndThreatBand(Date.now());
      }
      this.markDirty();
    }

    setAirThreatBandWidth(pct) {
      const next = clamp(Math.round(Number(pct) || 12), 4, 30);
      this.airThreatBandWidthPct = next;
      if (this.airModeActive) {
        this._recomputeAirFrontlineAndThreatBand(Date.now());
      }
      this.markDirty();
    }

    setAirThreatBandOffset(pct) {
      const next = clamp(Math.round(Number(pct) || 0), -30, 30);
      this.airThreatBandOffsetPct = next;
      if (this.airModeActive) {
        this._recomputeAirFrontlineAndThreatBand(Date.now());
      }
      this.markDirty();
    }

    setShowCasCorridors(enabled) {
      this.showCasCorridors = !!enabled;
      this.markDirty();
    }

    _isDirectBombingClickActive() {
      return Boolean(this.subMode === "air" && this.bombingGuideEnabled && this.drawMode === "browse");
    }

    setBombingGuideEnabled(enabled) {
      this.bombingGuideEnabled = !!enabled;
      if (!this.bombingGuideEnabled && this._bombTargetPickMode) {
        this.setBombTargetPickMode(false);
      }
      this.markDirty();
    }

    setBombTargetPickMode(active) {
      const next = Boolean(active);
      if (this._bombTargetPickMode === next) return;
      this._bombTargetPickMode = next;
      if (this.canvas && this.canvas.classList) {
        this.canvas.classList.toggle("bomb-pick-mode", next);
      }
      this.callbacks.onBombTargetPickModeChange?.(next);
    }

    setTheme(theme) {
      this.theme = theme === "kimi" ? "kimi" : "default";
      this.markDirty();
    }

    setCustomBackground(active, opacity) {
      this._customBgActive = Boolean(active);
      this._customBgOpacity = clamp(Number(opacity) || 0.32, 0.1, 0.85);
      this.markDirty();
    }

    setOverlayMode(enabled, mapOpacity) {
      const next = Boolean(enabled);
      const enteringOverlay = next && !this.overlayMode;
      this.overlayMode = next;
      if (typeof mapOpacity === "number" && Number.isFinite(mapOpacity)) {
        this.overlayMapOpacity = clamp(mapOpacity, 0.0, 1.0);
        this.overlayMapBgOpacity = this.overlayMapOpacity;
      }
      if (this.overlayMode) {
        this._isPanning = false;
        this._gestureActive = false;
        this.canvas.classList.remove("dragging");
        if (enteringOverlay) {
          this._mapRotation = 0;
          this.resize();
          this.armAutoFit();
        }
      }
      this.markDirty();
    }

    setOverlayAlignmentConfig(opts) {
      if (!opts || typeof opts !== "object") return;
      const prevEff = this.overlayMode ? this.getEffectiveOverlayParams() : null;
      if (typeof opts.mapBgOpacity === "number" && Number.isFinite(opts.mapBgOpacity)) {
        this.overlayMapBgOpacity = clamp(opts.mapBgOpacity, 0.0, 1.0);
        this.overlayMapOpacity = this.overlayMapBgOpacity;
      }
      if (typeof opts.tacticalOpacity === "number" && Number.isFinite(opts.tacticalOpacity)) {
        this.overlayTacticalOpacity = clamp(opts.tacticalOpacity, 0.2, 1.0);
      }
      if (typeof opts.dedupeNativeIcons === "boolean") {
        this.overlayDedupeNativeIcons = opts.dedupeNativeIcons;
      }
      if (typeof opts.manualCalibrating === "boolean") {
        this.overlayManualCalibrating = opts.manualCalibrating;
      }
      if (typeof opts.twoPointAlignActive === "boolean") {
        this.overlayTwoPointAlignActive = opts.twoPointAlignActive;
      }
      if (typeof opts.autoRestoreBgInAir === "boolean") {
        this.overlayAutoRestoreBgInAir = opts.autoRestoreBgInAir;
      }
      if (typeof opts.isAirOverlayContext === "boolean") {
        this.overlayAirContext = opts.isAirOverlayContext;
      }
      if (opts.airManualBgOverride !== undefined) {
        this.overlayAirManualBgOverride =
          opts.airManualBgOverride === "hide" || opts.airManualBgOverride === "show"
            ? opts.airManualBgOverride
            : null;
      }
      if (opts.airManualBgOpacity !== undefined) {
        this.overlayAirManualBgOpacity =
          typeof opts.airManualBgOpacity === "number" && Number.isFinite(opts.airManualBgOpacity)
            ? clamp(opts.airManualBgOpacity, 0.0, 1.0)
            : null;
      }
      if (typeof opts.lastNonZeroBgOpacity === "number" && Number.isFinite(opts.lastNonZeroBgOpacity) && opts.lastNonZeroBgOpacity >= 0.25) {
        this.overlayLastNonZeroBgOpacity = clamp(opts.lastNonZeroBgOpacity, 0.25, 1.0);
      }
      let innerCalChanged = false;
      if (typeof opts.mapInnerScale === "number" && Number.isFinite(opts.mapInnerScale)) {
        const nextScale = clamp(opts.mapInnerScale, 0.75, 4.0);
        if (Math.abs(nextScale - this.mapInnerScale) > 1e-4) innerCalChanged = true;
        this.mapInnerScale = nextScale;
      }
      if (typeof opts.mapInnerOffsetX === "number" && Number.isFinite(opts.mapInnerOffsetX)) {
        const nextOffX = clamp(opts.mapInnerOffsetX, -3200, 3200);
        if (Math.abs(nextOffX - this.mapInnerOffsetX) > 0.2) innerCalChanged = true;
        this.mapInnerOffsetX = nextOffX;
      }
      if (typeof opts.mapInnerOffsetY === "number" && Number.isFinite(opts.mapInnerOffsetY)) {
        const nextOffY = clamp(opts.mapInnerOffsetY, -3200, 3200);
        if (Math.abs(nextOffY - this.mapInnerOffsetY) > 0.2) innerCalChanged = true;
        this.mapInnerOffsetY = nextOffY;
      }
      if (this.overlayMode) {
        if (innerCalChanged && !this.overlayManualCalibrating) {
          this._overlayManualZoom = false;
          this._overlayManualPan = false;
        }
        const nextEff = this.getEffectiveOverlayParams();
        if (!this._overlayManualZoom && !this._overlayManualPan) {
          if (nextEff.airContextActive || this._hasInnerCalibration()) {
            this.zoom = 1.0;
            this.panX = 0;
            this.panY = 0;
          } else if (prevEff && prevEff.airContextActive && !nextEff.airContextActive) {
            this.fitCombatZone();
          }
        }
      }
      this.markDirty();
    }

    getNavigationSnapshot() {
      const st = this._lastState || {};
      return {
        status: st.status || "standby",
        playerPos: this.lastPlayerPos ? { ...this.lastPlayerPos } : null,
        renderPlayer: (!this._standbyPaused && this._renderPlayer) ? { ...this._renderPlayer } : (this.lastPlayerPos ? { ...this.lastPlayerPos } : null),
        headingRad: this.lastPlayerHeading,
        headingDeg: st.telemetry ? st.telemetry.heading_deg : null,
        airModeActive: Boolean(this.airModeActive),
        subMode: this.subMode || "ground",
        isCASMode: Boolean(!this.airModeActive && (this.subMode === "air" || this.subMode === "heli")),
        dangerZones: Array.isArray(this._dangerZones) ? this._dangerZones : [],
        strategyTier: this.strategyTier,
        dynamicRoutes: Array.isArray(this._dynamicRoutes) ? this._dynamicRoutes : [],
        manualWaypoint: this.manualWaypoint ? { ...this.manualWaypoint } : null,
        objects: Array.isArray(this.objects) ? this.objects : [],
        mapInfo: this.mapInfo || null,
        telemetry: st.telemetry || null,
        bombingGuidance: this._bombingGuidance || null,
      };
    }

    setWreckDangerRadius(meters) {
      const val = Number(meters);
      if (!Number.isNaN(val)) {
        this.wreckDangerRadiusM = clamp(Math.round(val), 40, 200);
        this._dangerCacheKey = "";
        this._recomputeDangerZones();
        this.markDirty();
      }
    }

    setDangerZoneMode(mode) {
      this.dangerZoneMode = mode === "circle" ? "circle" : "intersect";
      this._dangerCacheKey = "";
      if (!this.airModeActive) {
        this._recomputeDangerZones();
        this._recomputeRecommendations();
      }
      this.markDirty();
    }

    _preloadClassIcons() {
      const meta = global.WTVehicleMeta;
      if (!meta || !meta.CLASS_ICONS) return;
      for (const [cls, url] of Object.entries(meta.CLASS_ICONS)) {
        const img = new Image();
        const entry = { img, loaded: false };
        img.onload = () => {
          entry.loaded = true;
          this.markDirty();
        };
        img.src = url;
        this._classIconImgs.set(cls, entry);
      }
    }

    _getTintedClassIcon(groundClass, tintColor) {
      const entry = this._classIconImgs.get(groundClass || "medium_tank");
      if (!entry || !entry.loaded) return null;
      const key = `${groundClass || "medium_tank"}|${tintColor}`;
      let cached = this._tintedIconCache.get(key);
      if (cached) return cached;

      const size = 28;
      const off = document.createElement("canvas");
      off.width = size;
      off.height = size;
      const octx = off.getContext("2d");
      octx.drawImage(entry.img, 2, 2, size - 4, size - 4);
      octx.globalCompositeOperation = "source-in";
      octx.fillStyle = tintColor;
      octx.fillRect(0, 0, size, size);
      this._tintedIconCache.set(key, off);
      return off;
    }

    _recomputeDangerZones() {
      const engine = global.WTTacticalEngine;
      if (!engine) return;
      const combined = [...this._allyWrecks, ...this._selfWrecks];
      this._dangerZones = engine.computeDangerZones(
        combined,
        this.mapInfo,
        this.wreckDangerRadiusM,
        Date.now(),
        { mode: this.dangerZoneMode, ttlMs: this.dangerZoneTtlMs }
      );
    }

    setAirFilterMode(mode) {
      this.airFilterMode = mode === "on" || mode === "off" ? mode : "auto";
      this._syncAirMode(this._lastState);
      if (this.airModeActive) {
        this._dangerZones = [];
      } else {
        this._recomputeDangerZones();
      }
      if (global.WTTacticalEngine && this._lastState) {
        if (this.airModeActive) {
          this._recomputeAirFrontlineAndThreatBand(Date.now());
        } else {
          this._frontlinePoints = global.WTTacticalEngine.computeFrontline(
            this.objects,
            this._frontlinePoints,
            0.24,
            this._dangerZones,
            { airMode: false, excludePlayer: this._excludePlayerFromFrontline }
          );
          this._airThreatBand = null;
        }
      }
      this._recomputeRecommendations();
      this.markDirty();
    }

    resetBattleModeLock() {
      this._lockedBattleMode = null;
      this.subMode = "ground";
      this._airEnvelope = null;
      this._lastAirBadgeKey = "";
      const nextActive = this.airFilterMode === "on";
      this.airModeActive = nextActive;
      this.markDirty();
      this.callbacks.onAirModeChange?.(nextActive, this.airFilterMode, null, this.subMode);
    }

    _syncAirMode(state) {
      const lc = state && state.lifecycle ? state.lifecycle : null;
      if (state && state.in_match === false) {
        this._lockedBattleMode = null;
        this.subMode = "ground";
      } else {
        if (lc && lc.sub_mode) {
          this.subMode = lc.sub_mode;
        }
        if (this._lockedBattleMode === null && global.WTTacticalEngine && state) {
          const initial = global.WTTacticalEngine.classifyInitialSpawnMode(state);
          if (initial === "ground" || initial === "air") {
            this._lockedBattleMode = initial;
          }
        }
      }
      const autoAirActive = this._lockedBattleMode === "air" && this.subMode === "air";
      const nextActive =
        this.airFilterMode === "on" ? true : this.airFilterMode === "off" ? false : autoAirActive;
      this.airModeActive = nextActive;
      const badgeKey = `${this.airFilterMode}:${nextActive ? 1 : 0}:${this._lockedBattleMode || "pending"}:${this.subMode}`;
      if (badgeKey !== this._lastAirBadgeKey) {
        this._lastAirBadgeKey = badgeKey;
        this.callbacks.onAirModeChange?.(nextActive, this.airFilterMode, this._lockedBattleMode, this.subMode);
      }
    }

    _isPureAirMap() {
      if (this.airModeActive) return true;
      const objs = Array.isArray(this.objects) ? this.objects : [];
      const hasGroundCap = objs.some((o) => o && o.role === "capture_zone");
      const hasGroundSpawn = objs.some(
        (o) =>
          o &&
          (o.role === "spawn_ally" || o.role === "spawn_enemy") &&
          !/(fighter|bomber|assault|heli|airfield)/i.test(`${o.icon || ""} ${o.type || ""}`)
      );
      return !hasGroundCap && !hasGroundSpawn && (this.subMode === "air" || this._lockedBattleMode === "air");
    }

    _recomputeRecommendations() {
      if (this._isPureAirMap()) {
        this._recommendedIds = new Set();
        this._dynamicRoutes = [];
        const meta = { tacticalState: "pure_air_hidden", policy: "", suppressed: true };
        if (
          this._lastRecTip !== "" ||
          meta.tacticalState !== this._lastRecMeta.tacticalState ||
          meta.suppressed !== this._lastRecMeta.suppressed
        ) {
          this._lastRecTip = "";
          this._lastRecMeta = meta;
          this.callbacks.onRecommendationChange?.("", this.strategyTier, meta);
        }
        return;
      }
      if (this._groundRoutesSuppressed) {
        this._recommendedIds = new Set();
        this._dynamicRoutes = [];
        const tip = "无人机/空中单位操控中 · 已暂停地面推荐路线";
        const meta = { tacticalState: "uav_suppressed", policy: "", suppressed: true };
        if (
          tip !== this._lastRecTip ||
          meta.tacticalState !== this._lastRecMeta.tacticalState ||
          meta.suppressed !== this._lastRecMeta.suppressed
        ) {
          this._lastRecTip = tip;
          this._lastRecMeta = meta;
          this.callbacks.onRecommendationChange?.(tip, this.strategyTier, meta);
        }
        return;
      }
      const engine = global.WTTacticalEngine;
      if (!engine) return;
      const res = engine.recommendRoutes(
        this.strategyTier,
        this.vectorLayers,
        this.objects,
        this._dangerZones,
        this._playerMeta,
        this.mapInfo,
        this._activeSpawn,
        {
          airMode: this.airModeActive,
          nowMs: Date.now(),
          allyWrecks: this._allyWrecks,
          momentumState: this._momentumState,
          lastCollectiveRevokeAt: this._lastCollectiveRevokeAt,
        }
      );
      if (res.nextMomentumState) {
        this._momentumState = res.nextMomentumState;
      }
      this._recommendedIds = res.ids || new Set();
      this._dynamicRoutes = Array.isArray(res.dynamicRoutes) ? res.dynamicRoutes : [];
      const meta = {
        tacticalState: res.tacticalState || "",
        policy: res.policy || "",
        suppressed: false,
      };
      if (
        res.tip !== this._lastRecTip ||
        meta.tacticalState !== this._lastRecMeta.tacticalState ||
        meta.policy !== this._lastRecMeta.policy ||
        meta.suppressed !== this._lastRecMeta.suppressed
      ) {
        this._lastRecTip = res.tip;
        this._lastRecMeta = meta;
        this.callbacks.onRecommendationChange?.(res.tip, this.strategyTier, meta);
      }
    }

    loadMapImage(url, fallbackUrl) {
      this._lastAirBadgeKey = "";
      const reqId = ++this._mapImgReqId;
      clearTimeout(this._mapImgTimeout);
      this._mapImgTimeout = null;
      this._mapImgError = false;
      this.mapImg = null;
      this.mapImgLoaded = false;
      this._mapImgLoading = Boolean(url);
      this.markDirty();
      if (!url) {
        return;
      }
      if (url.startsWith("/api/preset_map_img") && this._imgCache.has(url)) {
        const cached = this._imgCache.get(url);
        this._imgCache.delete(url);
        this._imgCache.set(url, cached);
        this.mapImg = cached;
        this.mapImgLoaded = true;
        this._mapImgLoading = false;
        this._mapImgError = false;
        this.fitToViewport();
        this.markDirty();
        return;
      }
      const img = new Image();
      this._mapImgTimeout = setTimeout(() => {
        if (reqId !== this._mapImgReqId || !this._mapImgLoading) return;
        if (fallbackUrl) {
          this.loadMapImage(fallbackUrl, null);
          return;
        }
        this.mapImg = null;
        this.mapImgLoaded = false;
        this._mapImgLoading = false;
        this._mapImgError = true;
        this.markDirty();
      }, 7000);
      img.onload = () => {
        if (reqId !== this._mapImgReqId) return;
        clearTimeout(this._mapImgTimeout);
        this._mapImgTimeout = null;
        this._mapImgError = false;
        if (url.startsWith("/api/preset_map_img")) {
          if (this._imgCache.has(url)) this._imgCache.delete(url);
          this._imgCache.set(url, img);
          if (this._imgCache.size > 32) {
            const oldestKey = this._imgCache.keys().next().value;
            this._imgCache.delete(oldestKey);
          }
        }
        this.mapImg = img;
        this.mapImgLoaded = true;
        this._mapImgLoading = false;
        this.fitToViewport();
        this.markDirty();
      };
      img.onerror = () => {
        if (reqId !== this._mapImgReqId) return;
        clearTimeout(this._mapImgTimeout);
        this._mapImgTimeout = null;
        if (fallbackUrl) {
          this.loadMapImage(fallbackUrl, null);
          return;
        }
        this.mapImg = null;
        this.mapImgLoaded = false;
        this._mapImgLoading = false;
        this._mapImgError = true;
        this.markDirty();
      };
      img.src = url;
    }

    setMapImageCrop(crop) {
      let next = [0, 0, 1, 1];
      if (Array.isArray(crop) && crop.length === 4) {
        const vals = crop.map(Number);
        if (
          vals.every((v) => Number.isFinite(v)) &&
          vals[0] >= 0 &&
          vals[1] >= 0 &&
          vals[2] <= 1 &&
          vals[3] <= 1 &&
          vals[2] - vals[0] >= 0.01 &&
          vals[3] - vals[1] >= 0.01
        ) {
          next = vals;
        }
      }
      const prev = this.mapImgCrop || [0, 0, 1, 1];
      if (
        Math.abs(prev[0] - next[0]) > 1e-4 ||
        Math.abs(prev[1] - next[1]) > 1e-4 ||
        Math.abs(prev[2] - next[2]) > 1e-4 ||
        Math.abs(prev[3] - next[3]) > 1e-4
      ) {
        this.mapImgCrop = next;
        this.markDirty();
      }
    }

    resetViewportCaches() {
      this.playerTrail = [];
      this.lastPlayerPos = null;
      this._renderPlayer = null;
      this._renderPlayerHeading = null;
      this._playerInterp = null;
      if (this._unitRenderStates) this._unitRenderStates.clear();
      this._lastPlayerSample = null;
      this._playerWasAbsent = false;
      this._frontlinePoints = null;
      this._airThreatBand = null;
      this._casCorridors = null;
      this._dynamicRoutes = [];
      this._trackedAllies = [];
      this._pendingAllyLosses = [];
      this._recentPings = [];
      this._lastLiveFingerprint = "";
      this._lastTacticalRecomputeAt = 0;
      this._overlayManualPan = false;
      this._overlayManualZoom = false;
      this._overlayMinimapHoverActive = false;
      this._overlayDragging = false;
      this._overlayDragLastX = 0;
      this._overlayDragLastY = 0;
      this._overlayDragMoved = 0;
      this._overlayDragStartedAt = 0;
      this._overlayDragButton = -1;
      this._overlayLastRClickAt = 0;
      this.armAutoFit();
      this.markDirty();
    }

    clearMapImage() {
      this._lockedBattleMode = null;
      this._lastAirBadgeKey = "";
      this._mapImgReqId += 1;
      clearTimeout(this._mapImgTimeout);
      this._mapImgTimeout = null;
      this.mapImg = null;
      this.mapImgLoaded = false;
      this.mapImgCrop = [0, 0, 1, 1];
      this._mapImgLoading = false;
      this._mapImgError = false;
      this.markDirty();
    }

    setLayers(vectorLayers, pngLayers) {
      this.vectorLayers = Array.isArray(vectorLayers) ? vectorLayers : [];
      this.pngLayers = Array.isArray(pngLayers) ? pngLayers : [];
      this._recomputeRecommendations();
      this._reconcileLockedTarget();
      this.markDirty();
    }

    setEditorDraft(draft) {
      this.editorDraft = draft;
      this.markDirty();
    }

    setHoveredElement(layerId, index) {
      this._hoveredElement =
        layerId && typeof index === "number" && index >= 0 ? { layerId, index } : null;
      this.markDirty();
    }

    setWaypoint(wp) {
      this.waypoint = wp;
      this._notifyWaypointDistance();
      this._reconcileLockedTarget();
      this.markDirty();
    }

    clearWaypoint() {
      this.waypoint = null;
      this.callbacks.onWaypointChange?.(null, null);
      this._reconcileLockedTarget();
      this.markDirty();
    }

    _computeDistanceMeters(ax, ay, bx, by) {
      const info = this.mapInfo;
      if (info && Array.isArray(info.map_min) && Array.isArray(info.map_max)) {
        const wMeters = Math.abs(Number(info.map_max[0]) - Number(info.map_min[0]));
        const hMeters = Math.abs(Number(info.map_max[1]) - Number(info.map_min[1]));
        if (wMeters > 0 && hMeters > 0) {
          const dxM = (bx - ax) * wMeters;
          const dyM = (by - ay) * hMeters;
          return Math.round(Math.hypot(dxM, dyM));
        }
      }
      return null;
    }

    _computeRelativeBearing(px, py, tx, ty) {
      const targetAngle = Math.atan2(ty - py, tx - px);
      const relRad = normalizeAngle(targetAngle - this.lastPlayerHeading);
      const deg = Math.round((relRad * 180) / Math.PI);
      const clock = ((Math.round(deg / 30) % 12) + 12) % 12 || 12;
      let sector = "正前";
      if (Math.abs(deg) >= 165) sector = "正后";
      else if (deg > 120) sector = "右后";
      else if (deg < -120) sector = "左后";
      else if (deg > 60) sector = "右侧";
      else if (deg < -60) sector = "左侧";
      else if (deg > 15) sector = "右前";
      else if (deg < -15) sector = "左前";
      const signDeg = deg > 0 ? `+${deg}°` : `${deg}°`;
      return {
        deg,
        clock,
        sector,
        text: `${sector} ${clock}点 (${signDeg})`,
      };
    }

    _enemyDisplayName(obj) {
      const typeName = ENEMY_ICON_NAMES[obj.icon];
      return typeName ? `敌军·${typeName}` : "点亮敌军";
    }

    /**
     * Collect rangefinder targets (capture_zone A/B/C are intentionally excluded):
     * 1) Live 8111 spotted/scouted enemies (on-map);
     * 2) Live 8111 squad/team pings;
     * 3) User custom tactical markers & temporary waypoint.
     */
    getCandidateTargets() {
      const player = this._renderPlayer || this.objects.find((o) => o.role === "player");
      const hasPlayer = player && typeof player.x === "number" && typeof player.y === "number";
      const list = [];

      if (this.showEnemies) {
        this.objects.forEach((obj, idx) => {
          if (
            obj.role === "enemy" &&
            typeof obj.x === "number" &&
            typeof obj.y === "number" &&
            obj.x >= -0.25 &&
            obj.x <= 1.25 &&
            obj.y >= -0.25 &&
            obj.y <= 1.25
          ) {
            if (
              this.airModeActive &&
              global.WTTacticalEngine &&
              (!global.WTTacticalEngine.isAirUnit(obj) || global.WTTacticalEngine.isBomberUnit(obj))
            ) {
              return;
            }
            list.push({
              id: `enemy:${idx}`,
              kind: "enemy",
              label: this._enemyDisplayName(obj),
              color: "#ef4444",
              icon: obj.icon || "",
              x: obj.x,
              y: obj.y,
            });
          }
        });
      }

      for (const layer of this.vectorLayers) {
        if (!layer || !layer.visible) continue;
        const elements = Array.isArray(layer.elements) ? layer.elements : [];
        elements.forEach((el, elIdx) => {
          if (el && el.kind === "marker" && Array.isArray(el.point)) {
            if (layer.id === "workbench_reference_routes" && !el.label) {
              return;
            }
            list.push({
              id: `marker:${layer.id}:${elIdx}`,
              kind: "marker",
              label: el.label || "卡点标记",
              color: el.color || layer.color || "#38bdf8",
              icon: el.icon || "sniper",
              x: el.point[0],
              y: el.point[1],
            });
          }
        });
      }

      if (this.waypoint) {
        list.push({
          id: "waypoint",
          kind: "waypoint",
          label: "临时路标",
          color: "#f59e0b",
          icon: "waypoint",
          x: this.waypoint.x,
          y: this.waypoint.y,
        });
      }

      const pingNow = Date.now();
      this._recentPings = this._recentPings.filter((p) => p.expiresAt > pingNow);
      for (const ping of this._recentPings) {
        list.push({
          id: ping.id,
          kind: "ping",
          label: ping.label,
          color: ping.color || "#facc15",
          icon: "ping",
          x: ping.x,
          y: ping.y,
        });
      }

      for (const item of list) {
        if (hasPlayer) {
          item.normDist = Math.hypot(item.x - player.x, item.y - player.y);
          item.distM = this._computeDistanceMeters(player.x, player.y, item.x, item.y);
        } else {
          item.normDist = 0;
          item.distM = null;
        }
      }

      if (hasPlayer) {
        list.sort((a, b) => a.normDist - b.normDist);
      }
      return list;
    }

    _findLockedIndex(candidates, locked) {
      if (!locked || !candidates.length) return -1;
      if (locked.kind !== "enemy") {
        return candidates.findIndex((c) => c.id === locked.id);
      }
      // Track spotted enemy by nearest proximity (handles array index shifts across 8Hz polls)
      let bestIdx = -1;
      let bestScore = Infinity;
      for (let i = 0; i < candidates.length; i++) {
        const c = candidates[i];
        if (c.kind !== "enemy") continue;
        const d = Math.hypot(c.x - locked.x, c.y - locked.y);
        if (d > 0.045) continue;
        const score = d + (c.icon === locked.icon ? 0 : 0.01);
        if (score < bestScore) {
          bestScore = score;
          bestIdx = i;
        }
      }
      return bestIdx;
    }

    _reconcileLockedTarget() {
      if (!this.lockedTarget) {
        this._notifyTargetChange();
        return;
      }
      const candidates = this.getCandidateTargets();
      const idx = this._findLockedIndex(candidates, this.lockedTarget);
      if (idx >= 0) {
        this.lockedTarget = candidates[idx];
      } else {
        this.lockedTarget = candidates.length > 0 ? candidates[0] : null;
      }
      this._notifyTargetChange();
    }

    clearTargetLock() {
      if (!this.lockedTarget) return;
      this.lockedTarget = null;
      this._notifyTargetChange();
      this.markDirty();
    }

    cycleTarget(step) {
      const candidates = this.getCandidateTargets();
      if (candidates.length === 0) {
        this.clearTargetLock();
        return null;
      }
      const idx = this._findLockedIndex(candidates, this.lockedTarget);
      let nextIdx = 0;
      if (idx < 0) {
        nextIdx = step >= 0 ? 0 : candidates.length - 1;
      } else {
        nextIdx = (idx + step + candidates.length) % candidates.length;
      }
      this.lockedTarget = candidates[nextIdx];
      this._notifyTargetChange();
      this.markDirty();
      return this.lockedTarget;
    }

    _handleTargetClickAt(sx, sy, hitRadiusPx) {
      const candidates = this.getCandidateTargets();
      let best = null;
      let bestDist = hitRadiusPx;
      for (const c of candidates) {
        const pt = this._screenPoint(c.x, c.y);
        const d = Math.hypot(pt.x - sx, pt.y - sy);
        if (d <= bestDist) {
          bestDist = d;
          best = c;
        }
      }
      if (!best) {
        if (this.lockedTarget) this.clearTargetLock();
        return;
      }
      const sameTarget =
        this.lockedTarget &&
        (best.kind !== "enemy"
          ? this.lockedTarget.id === best.id
          : this.lockedTarget.kind === "enemy" &&
            Math.hypot(this.lockedTarget.x - best.x, this.lockedTarget.y - best.y) < 0.005);
      if (sameTarget) {
        this.clearTargetLock();
      } else {
        this.lockedTarget = best;
        this._notifyTargetChange();
        this.markDirty();
      }
    }

    _notifyTargetChange() {
      if (!this.lockedTarget) {
        if (this._lastTargetNotifyKey !== "") {
          this._lastTargetNotifyKey = "";
          this.callbacks.onTargetChange?.(null);
        }
        return;
      }
      const candidates = this.getCandidateTargets();
      const idx = this._findLockedIndex(candidates, this.lockedTarget);
      const player = this._renderPlayer || this.objects.find((o) => o.role === "player");
      const hasPlayer = player && typeof player.x === "number" && typeof player.y === "number";
      const distM = hasPlayer
        ? this._computeDistanceMeters(player.x, player.y, this.lockedTarget.x, this.lockedTarget.y)
        : null;
      const bearing = hasPlayer
        ? this._computeRelativeBearing(player.x, player.y, this.lockedTarget.x, this.lockedTarget.y)
        : null;

      const key = `${this.lockedTarget.id}|${this.lockedTarget.label}|${distM}|${bearing ? bearing.deg : ""}|${idx}|${candidates.length}`;
      if (key === this._lastTargetNotifyKey) return;
      this._lastTargetNotifyKey = key;
      this.callbacks.onTargetChange?.({
        target: this.lockedTarget,
        distM,
        bearing,
        index: idx >= 0 ? idx + 1 : 1,
        total: candidates.length,
      });
    }

    getWaypointDistanceMeters() {
      if (!this.waypoint) return null;
      const player = this.objects.find((o) => o.role === "player");
      if (!player) return null;

      const info = this.mapInfo;
      if (info && Array.isArray(info.map_min) && Array.isArray(info.map_max)) {
        const wMeters = Math.abs(Number(info.map_max[0]) - Number(info.map_min[0]));
        const hMeters = Math.abs(Number(info.map_max[1]) - Number(info.map_min[1]));
        if (wMeters > 0 && hMeters > 0) {
          const dxM = (this.waypoint.x - player.x) * wMeters;
          const dyM = (this.waypoint.y - player.y) * hMeters;
          return Math.round(Math.hypot(dxM, dyM));
        }
      }
      return null;
    }

    _notifyWaypointDistance() {
      if (!this.waypoint) {
        this.callbacks.onWaypointChange?.(null, null);
        return;
      }
      this.callbacks.onWaypointChange?.(this.waypoint, this.getWaypointDistanceMeters());
    }

    _syncMapPings(objects) {
      const now = Date.now();
      for (const obj of objects) {
        if (obj.role !== "ping" || typeof obj.x !== "number" || typeof obj.y !== "number") {
          continue;
        }
        const existing = this._recentPings.find(
          (p) => Math.hypot(p.x - obj.x, p.y - obj.y) < 0.018
        );
        const pingLabel =
          obj.ping_kind === "bomb_target"
            ? "轰炸目标·游戏标点"
            : obj.ping_kind === "squad"
              ? "小队标点"
              : this.subMode === "air" && /^#?(ff|ef|f8|e[0-9a-f])/i.test(String(obj.color || ""))
                ? "游戏内指示标"
                : "队友报点";
        if (existing) {
          existing.x = obj.x;
          existing.y = obj.y;
          existing.label = pingLabel;
          existing.lastSeenAt = now;
          existing.expiresAt = now + 5000;
        } else {
          this._recentPings.push({
            id: `ping:${++this._pingSeq}`,
            x: obj.x,
            y: obj.y,
            color: obj.color || "#facc15",
            label: pingLabel,
            createdAt: now,
            lastSeenAt: now,
            expiresAt: now + 5000,
          });
        }
      }
      this._recentPings = this._recentPings.filter((p) => p.expiresAt > now);
    }

    isDroneWindowActive() {
      return Boolean(this._droneControlActive || this._droneFlightActive);
    }

    getDangerZones() {
      return Array.isArray(this._dangerZones) ? this._dangerZones : [];
    }

    getLastGroundPlayerPos() {
      return this._lastGroundPlayerPos ? { ...this._lastGroundPlayerPos } : null;
    }

    _buildLiveStateFingerprint(state) {
      if (!state) return "null";
      if (state.in_match === false) return "out";
      const mi = state.map_info;
      const miKey =
        mi && Array.isArray(mi.map_min) && Array.isArray(mi.map_max)
          ? `${mi.map_min[0]},${mi.map_min[1]},${mi.map_max[0]},${mi.map_max[1]}`
          : "";
      const tel = state.telemetry || {};
      const telKey = `${tel.valid === false ? 0 : 1}|${tel.vehicle_type || ""}|${tel.army || ""}|${tel.is_uav ? 1 : 0}|${tel.is_recon_uav ? 1 : 0}|${Math.round(Number(tel.speed_kmh) || 0)}`;
      const lc = state.lifecycle || {};
      const lcKey = `${lc.sub_mode || state.sub_mode || ""}|${lc.player_life_state || ""}|${lc.is_uav ? 1 : 0}|${lc.is_recon_uav ? 1 : 0}`;
      const objs = Array.isArray(state.objects) ? state.objects : [];
      let objKey = String(objs.length);
      for (let i = 0; i < objs.length; i++) {
        const o = objs[i];
        if (!o) continue;
        objKey += `;${o.role || ""},${Math.round((o.x || 0) * 2000)},${Math.round((o.y || 0) * 2000)},${Math.round((o.dx || 0) * 50)},${Math.round((o.dy || 0) * 50)},${o.color || ""},${o.blink || 0},${o.scouted ? 1 : 0},${o.type || ""}`;
      }
      const bg = state.bombing_guidance;
      const bgKey = bg
        ? `${bg.enabled ? 1 : 0},${bg.target_source || ""},${Math.round((bg.target_x || 0) * 1000)},${Math.round((bg.target_y || 0) * 1000)},${Math.round((bg.release_x || 0) * 1000)},${Math.round((bg.release_y || 0) * 1000)},${Math.round(bg.dist_to_target_m || 0)},${Math.round(bg.release_range_m || 0)}`
        : "";
      return `${miKey}#${telKey}#${lcKey}#${bgKey}#${objKey}`;
    }

    updateLiveState(state) {
      const fp = this._buildLiveStateFingerprint(state);
      const hasTimedOverlays =
        this._recentPings.length > 0 ||
        this._allyAlerts.length > 0 ||
        this._pendingAllyLosses.length > 0;
      if (fp === this._lastLiveFingerprint && !hasTimedOverlays) {
        return;
      }
      this._lastLiveFingerprint = fp;
      this.markDirty();

      const prevSuppressed = this._groundRoutesSuppressed;
      const prevSubMode = this.subMode;
      const prevInMatch = this._lastState ? this._lastState.in_match !== false : false;
      this._lastState = state;
      if (state && state.in_match === false) {
        this._wasPlayerAlive = false;
        this._playerAbsentFrames = 0;
        this._droneControlActive = false;
        this._droneFlightActive = false;
        this._lastPlayerSample = null;
        this._lockedBattleMode = null;
        this._overlayManualPan = false;
        this._overlayManualZoom = false;
        this._frontlinePoints = null;
        this._airThreatBand = null;
        this._casCorridors = null;
        this._bombingGuidance = null;
        this._activeBombs = [];
        this._recentPings = [];
        this.waypoint = null;
        this._dynamicRoutes = [];
        this._dangerZones = [];
        this._selfWrecks = [];
        this._baseCacheCanvas = null;
        this._baseCacheKey = "";
        this._dangerCacheCanvas = null;
        this._dangerCacheKey = "";
        this._renderPlayer = null;
        this._renderPlayerHeading = null;
        this._playerInterp = null;
        if (this._unitRenderStates) this._unitRenderStates.clear();
      }
      this.mapInfo = state.map_info || null;
      this.objects = Array.isArray(state.objects) ? state.objects : [];
      const sampleNow =
        typeof performance !== "undefined" && typeof performance.now === "function"
          ? performance.now()
          : Date.now();
      if (this._lastLivePerfTs > 0) {
        const gap = sampleNow - this._lastLivePerfTs;
        if (gap >= 25 && gap <= 250) {
          this._interpDurationMs = clamp(gap * 1.15, 80, 120);
        }
      }
      this._lastLivePerfTs = sampleNow;
      this._syncUnitInterpolationTargets(this.objects, sampleNow, this._interpDurationMs);
      this._airEnvelope = state && state.in_match !== false && state.air_envelope ? state.air_envelope : null;
      this._bombingGuidance = state && state.in_match !== false && state.bombing_guidance ? state.bombing_guidance : null;
      this._activeBombs = state && state.in_match !== false && Array.isArray(state.active_bombs) ? state.active_bombs : [];
      this._syncAirMode(state);
      this._syncMapPings(this.objects);

      const overlayManualLock = this.overlayMode && (this._overlayManualPan || this._overlayManualZoom);
      if (
        !overlayManualLock &&
        this._autoFitPending &&
        this.objects.some((o) => o && (o.role === "spawn_ally" || o.role === "spawn_enemy" || o.role === "capture_zone"))
      ) {
        this.fitCombatZone();
        this._autoFitPending = false;
      }

      const player = this.objects.find((o) => o.role === "player");
      const metaApi = global.WTVehicleMeta;
      const tel = state.telemetry || {};
      this._playerMeta = metaApi
        ? metaApi.resolvePlayerVehicle(tel.vehicle_type, player ? player.icon : "")
        : { shortName: "", groundClass: "medium_tank", mobility: "medium" };

      const playerOnMap = Boolean(
        player &&
          typeof player.x === "number" &&
          typeof player.y === "number" &&
          player.x >= 0 &&
          player.x <= 1 &&
          player.y >= 0 &&
          player.y <= 1
      );
      const telemetryValid = tel.valid !== false;
      const playerAliveNow = playerOnMap && telemetryValid;

      const nowWall = Date.now();
      const engine = global.WTTacticalEngine;
      const explicitDrone = Boolean(engine && engine.isDroneVehicle && engine.isDroneVehicle(tel.vehicle_type, player));
      const telArmyAir = /air|heli/i.test(String(tel.army || ""));
      const playerIsAir = Boolean(player && engine && engine.isAirUnit && engine.isAirUnit(player));
      const tempAirSubUnit = !this.airModeActive && this._wasGroundPlayer && (telArmyAir || playerIsAir);

      const speedKmh =
        typeof tel.speed_kmh === "number" && Number.isFinite(tel.speed_kmh) ? tel.speed_kmh : 0;
      let impliedSpeedMps = 0;
      if (playerAliveNow && this._lastPlayerSample) {
        const dtSec = (nowWall - this._lastPlayerSample.ts) / 1000;
        if (dtSec >= 0.04 && dtSec <= 2.5) {
          const stepM = this._computeDistanceMeters(
            this._lastPlayerSample.x,
            this._lastPlayerSample.y,
            player.x,
            player.y
          );
          if (stepM !== null) {
            impliedSpeedMps = stepM / dtSec;
          }
        }
      }
      const distFromGroundAnchorM =
        playerAliveNow && this._groundAnchor
          ? this._computeDistanceMeters(this._groundAnchor.x, this._groundAnchor.y, player.x, player.y)
          : null;
      const kinematicHit = Boolean(
        engine &&
          engine.isKinematicDroneFlight &&
          engine.isKinematicDroneFlight({
            airModeActive: this.airModeActive,
            wasGroundPlayer: this._wasGroundPlayer,
            speedKmh,
            impliedSpeedMps,
            distFromGroundAnchorM,
          })
      );
      this._fastFlightFrames = playerAliveNow && kinematicHit ? this._fastFlightFrames + 1 : 0;
      const kinematicDrone =
        !this.airModeActive &&
        this._wasGroundPlayer &&
        (speedKmh >= 115 || this._fastFlightFrames >= 3);

      const isDroneNow = explicitDrone || kinematicDrone;
      this._excludePlayerFromFrontline = Boolean(
        !this.airModeActive &&
          (this._droneControlActive ||
            this._droneFlightActive ||
            isDroneNow ||
            telArmyAir ||
            playerIsAir ||
            (this._wasGroundPlayer && (speedKmh >= 85 || impliedSpeedMps >= 22)))
      );

      const lc = state && state.lifecycle ? state.lifecycle : null;
      if (lc && lc.match_id && lc.match_id !== this._activeMatchId) {
        this._activeMatchId = lc.match_id;
        this._consumedDeathKeys.clear();
        this._validFalseSince = 0;
        this._lastSelfDeathAt = 0;
        this._recentPings = [];
        this.waypoint = null;
      }

      if (lc && typeof lc.player_life_state === "string") {
        // Pipeline A (authoritative backend 4-state self-death FSM + 10s dedup)
        this._playerLifeState = lc.player_life_state;
        this._wasPlayerAlive =
          lc.player_life_state === "alive" || lc.player_life_state === "pending_dead";
        const deathEvents = Array.isArray(lc.death_events) ? lc.death_events : [];
        for (const ev of deathEvents) {
          if (!ev) continue;
          const dKey = `${lc.match_id || "m"}:${ev.seq}`;
          if (this._consumedDeathKeys.has(dKey)) continue;
          this._consumedDeathKeys.add(dKey);
          let wk = null;
          if (
            !ev.off_map &&
            typeof ev.x === "number" &&
            typeof ev.y === "number" &&
            ev.x >= 0 &&
            ev.x <= 1 &&
            ev.y >= 0 &&
            ev.y <= 1
          ) {
            this._selfWreckSeq += 1;
            wk = {
              seq: this._selfWreckSeq,
              x: ev.x,
              y: ev.y,
              model: ev.model || this._lastAliveModel || this._playerMeta.shortName || "载具",
              ts: nowWall,
              isSelf: true,
              source: ev.source || "lifecycle",
            };
            this._selfWrecks.push(wk);
            this._recomputeDangerZones();
          }
          this.callbacks.onSelfWreck?.(wk);
        }
        if (playerAliveNow && !isDroneNow) {
          this._lastAlivePlayerPos = { x: player.x, y: player.y };
          if (this._playerMeta.shortName) {
            this._lastAliveModel = this._playerMeta.shortName;
          }
          if (!telArmyAir && !playerIsAir && impliedSpeedMps < 26) {
            this._wasGroundPlayer = true;
            this._lastGroundPlayerPos = { x: player.x, y: player.y };
            this._groundAnchor = { x: player.x, y: player.y, ts: nowWall };
          }
          this._lastPlayerSample = { x: player.x, y: player.y, ts: nowWall };
        } else if (lc.player_life_state === "waiting_spawn" || lc.player_life_state === "dead") {
          this._lastPlayerSample = null;
        }
      } else {
        // Fallback state-driven Pipeline A (for offline/unit tests without backend lifecycle)
        const telValid = tel.valid === true || (tel.valid !== false && playerOnMap);
        if (this._playerLifeState === "waiting_spawn") {
          this._validFalseSince = 0;
          if (telValid && !isDroneNow) {
            this._playerLifeState = "alive";
            this._wasPlayerAlive = true;
            if (playerOnMap) {
              this._lastAlivePlayerPos = { x: player.x, y: player.y };
              this._lastPlayerSample = { x: player.x, y: player.y, ts: nowWall };
            }
            if (this._playerMeta.shortName) {
              this._lastAliveModel = this._playerMeta.shortName;
            }
          } else {
            this._lastPlayerSample = null;
          }
        } else {
          if (telValid) {
            this._validFalseSince = 0;
            if (!isDroneNow && playerOnMap) {
              this._lastAlivePlayerPos = { x: player.x, y: player.y };
              this._lastPlayerSample = { x: player.x, y: player.y, ts: nowWall };
              if (this._playerMeta.shortName) {
                this._lastAliveModel = this._playerMeta.shortName;
              }
            }
          } else if (!this._droneControlActive && !this._droneFlightActive && nowWall >= this._droneGraceUntil && !isDroneNow) {
            if (!this._validFalseSince) {
              this._validFalseSince = nowWall;
            } else if (nowWall - this._validFalseSince >= 2000) {
              if (!this._lastSelfDeathAt || nowWall - this._lastSelfDeathAt > 10000) {
                this._lastSelfDeathAt = nowWall;
                let wk = null;
                if (this._lastAlivePlayerPos) {
                  this._selfWreckSeq += 1;
                  wk = {
                    seq: this._selfWreckSeq,
                    x: this._lastAlivePlayerPos.x,
                    y: this._lastAlivePlayerPos.y,
                    model: this._lastAliveModel || this._playerMeta.shortName || "载具",
                    ts: nowWall,
                    isSelf: true,
                  };
                  this._selfWrecks.push(wk);
                  this._recomputeDangerZones();
                }
                this.callbacks.onSelfWreck?.(wk);
              }
              this._playerLifeState = "waiting_spawn";
              this._wasPlayerAlive = false;
              this._lastAlivePlayerPos = null;
              this._lastPlayerSample = null;
              this._validFalseSince = 0;
            }
          }
        }
      }

      if (isDroneNow) {
        this._droneFlightActive = true;
        if (!this._droneControlActive) {
          this._droneControlActive = true;
          this.callbacks.onDroneControlChange?.(true, tel.vehicle_type || "");
        }
        this._droneGraceUntil = nowWall + 3500;
      } else if (this._droneControlActive || this._droneFlightActive) {
        this._droneFlightActive = false;
        this._droneControlActive = false;
        this._droneGraceUntil = nowWall + 2500;
        this.callbacks.onDroneControlChange?.(false, "");
      }

      this._groundRoutesSuppressed = Boolean(
        !this.airModeActive &&
          (this.subMode !== "ground" ||
            this._droneControlActive ||
            this._droneFlightActive ||
            isDroneNow ||
            telArmyAir ||
            playerIsAir ||
            tempAirSubUnit ||
            nowWall < this._droneGraceUntil)
      );

      if (!player || typeof player.x !== "number" || typeof player.y !== "number") {
        this._playerWasAbsent = true;
        this._renderPlayer = null;
        this._renderPlayerHeading = null;
        this._playerInterp = null;
        if (this.waypoint) {
          this._notifyWaypointDistance();
        }
        return;
      }

      const vehicleKey = `${player.type || ""}|${state.telemetry?.vehicle_type || ""}|${state.telemetry?.army || ""}`;
      const currentSeg = this.playerTrail[this.playerTrail.length - 1];
      const lastTrail = currentSeg && currentSeg.length ? currentSeg[currentSeg.length - 1] : null;
      const distFromLastPos = this.lastPlayerPos
        ? Math.hypot(player.x - this.lastPlayerPos.x, player.y - this.lastPlayerPos.y)
        : 0;
      const distFromLastTrail = lastTrail
        ? Math.hypot(player.x - lastTrail[0], player.y - lastTrail[1])
        : 0;

      const teleported =
        (this.lastPlayerPos && distFromLastPos > TRAIL_JUMP_THRESHOLD) ||
        (lastTrail && distFromLastTrail > TRAIL_JUMP_THRESHOLD);
      const vehicleChanged = this._lastVehicleKey !== null && vehicleKey !== this._lastVehicleKey;
      const needNewSegment = !currentSeg || this._playerWasAbsent || teleported || vehicleChanged;

      // Heading from dx/dy, or movement delta only within the same continuous segment
      if (
        typeof player.dx === "number" &&
        typeof player.dy === "number" &&
        (Math.abs(player.dx) > 1e-4 || Math.abs(player.dy) > 1e-4)
      ) {
        this.lastPlayerHeading = Math.atan2(player.dy, player.dx);
      } else if (!needNewSegment && this.lastPlayerPos) {
        const mdx = player.x - this.lastPlayerPos.x;
        const mdy = player.y - this.lastPlayerPos.y;
        if (Math.hypot(mdx, mdy) > 0.0015) {
          this.lastPlayerHeading = Math.atan2(mdy, mdx);
        }
      }

      if (needNewSegment) {
        if (currentSeg && currentSeg.length < 2) {
          this.playerTrail.pop();
        }
        this.playerTrail.push([[player.x, player.y]]);
        // Snap render-time interpolation immediately on respawn/teleport/vehicle switch
        this._renderPlayer = { x: player.x, y: player.y };
        this._renderPlayerHeading = this.lastPlayerHeading;
        this._playerInterp = {
          startX: player.x,
          startY: player.y,
          targetX: player.x,
          targetY: player.y,
          startH: this.lastPlayerHeading,
          targetH: this.lastPlayerHeading,
          startTs: sampleNow,
          dur: 0,
        };
      } else {
        if (this._standbyPaused) {
          this._renderPlayer = { x: player.x, y: player.y };
          this._renderPlayerHeading = this.lastPlayerHeading;
        }
        const curX = this._renderPlayer ? this._renderPlayer.x : player.x;
        const curY = this._renderPlayer ? this._renderPlayer.y : player.y;
        const curH = this._renderPlayerHeading !== null ? this._renderPlayerHeading : this.lastPlayerHeading;
        this._playerInterp = {
          startX: curX,
          startY: curY,
          targetX: player.x,
          targetY: player.y,
          startH: curH,
          targetH: this.lastPlayerHeading,
          startTs: sampleNow,
          dur: this._interpDurationMs,
        };
        if (distFromLastTrail > 0.004) {
          currentSeg.push([player.x, player.y]);
        }
      }

      if (!this._droneControlActive && (needNewSegment || !this._activeSpawn)) {
        let bestSpawn = null;
        let bestDist = Infinity;
        for (const obj of this.objects) {
          if (obj && obj.role === "spawn_ally" && typeof obj.x === "number" && typeof obj.y === "number") {
            const d = Math.hypot(obj.x - player.x, obj.y - player.y);
            if (d < bestDist) {
              bestDist = d;
              bestSpawn = { x: obj.x, y: obj.y };
            }
          }
        }
        this._activeSpawn = bestSpawn || { x: player.x, y: player.y };
      }

      this._trimPlayerTrail();
      this._playerWasAbsent = false;
      this._lastVehicleKey = vehicleKey;
      this.lastPlayerPos = { x: player.x, y: player.y };
      const inMatchChanged = (state && state.in_match !== false) !== prevInMatch;
      const suppressedChanged = this._groundRoutesSuppressed !== prevSuppressed;
      const td = state && state.tactical_danger ? state.tactical_danger : null;
      if (td && typeof td === "object") {
        this._syncBackendDangerState(td, player, nowWall, state);
      } else if (state && state.lifecycle && Array.isArray(state.lifecycle.death_events)) {
        this._syncBackendDangerState({ self_wrecks: [] }, player, nowWall, state);
      }

      const subModeChanged = this.subMode !== prevSubMode;
      const needImmediateTactical =
        needNewSegment ||
        inMatchChanged ||
        suppressedChanged ||
        subModeChanged ||
        !this._frontlinePoints ||
        (this.strategyTier !== "off" && !this._groundRoutesSuppressed && this._dynamicRoutes.length === 0) ||
        nowWall - this._lastTacticalRecomputeAt >= 400;

      if (needImmediateTactical) {
        this._lastTacticalRecomputeAt = nowWall;
        if (this.airModeActive) {
          this._dangerZones = [];
        } else if (!td) {
          const groundPlayerRef =
            this._droneControlActive && this._lastGroundPlayerPos ? this._lastGroundPlayerPos : player;
          this._trackAllyDisappearances(this.objects, groundPlayerRef);
          this._recomputeDangerZones();
        }
        if (global.WTTacticalEngine) {
          if (this.airModeActive) {
            this._recomputeAirFrontlineAndThreatBand(nowWall);
            this._casCorridors = null;
          } else {
            this._frontlinePoints = global.WTTacticalEngine.computeFrontline(
              this.objects,
              this._frontlinePoints,
              0.24,
              this._dangerZones,
              { airMode: false, excludePlayer: this._excludePlayerFromFrontline }
            );
            this._airThreatBand = null;
            if (this.subMode === "air" || this.subMode === "heli") {
              const tel = this._lastState && this._lastState.telemetry ? this._lastState.telemetry : null;
              this._casCorridors = global.WTTacticalEngine.computeCasCorridors(this.objects, this._dangerZones, player, {
                isGroundScale: Boolean(this._lastState && this._lastState.is_ground_scale),
                mapInfo: this.mapInfo,
                subMode: this.subMode,
                telemetry: tel,
                aircraftSpec: tel && tel.aircraft_spec ? tel.aircraft_spec : null,
                bombingGuidance: this._bombingGuidance,
              });
            } else {
              this._casCorridors = null;
            }
          }
        }
        this._recomputeRecommendations();
      }

      if (this.waypoint) {
        this._notifyWaypointDistance();
      }
      this._checkDangerZoneProximity(player, nowWall);
      this._reconcileLockedTarget();
    }

    _checkDangerZoneProximity(player, nowWall) {
      if (
        !this.allyAlertEnabled ||
        this.airModeActive ||
        this.subMode !== "ground" ||
        !player ||
        typeof player.x !== "number" ||
        typeof player.y !== "number"
      ) {
        this._activeDangerZoneKeys?.clear();
        return;
      }
      if (!Array.isArray(this._dangerZones) || this._dangerZones.length === 0) {
        this._activeDangerZoneKeys?.clear();
        return;
      }

      const nextActive = new Set();
      let triggered = null;

      for (const dz of this._dangerZones) {
        if (!dz || typeof dz.x !== "number" || typeof dz.y !== "number") continue;
        if (typeof dz.alpha === "number" && dz.alpha <= 0.15) continue;
        const rNorm = typeof dz.radiusNorm === "number" && dz.radiusNorm > 0 ? dz.radiusNorm : 0.04;
        const distNorm = Math.hypot(dz.x - player.x, dz.y - player.y);
        const key = `${Math.round(dz.x * 50)}_${Math.round(dz.y * 50)}`;
        const inside = distNorm <= rNorm * 1.25;
        const wasInside = this._activeDangerZoneKeys?.has(key);

        if (inside || (wasInside && distNorm <= rNorm * 1.55)) {
          nextActive.add(key);
          if (!wasInside && !triggered) {
            const bearing = this._computeRelativeBearing(player.x, player.y, dz.x, dz.y);
            const distM = this._computeDistanceMeters(player.x, player.y, dz.x, dz.y);
            triggered = {
              zoneKey: key,
              distM: distM !== null ? distM : 0,
              count: dz.count || 2,
              relDeg: bearing ? bearing.deg : 0,
              sector: bearing ? bearing.sector : "前方",
              clock: bearing ? bearing.clock : 12,
              bearingText: bearing ? `${bearing.sector} ${bearing.clock}点` : "",
              ts: nowWall,
            };
          }
        }
      }

      this._activeDangerZoneKeys = nextActive;
      if (triggered) {
        this.callbacks.onDangerZoneAlert?.(triggered);
      }
    }

    _syncBackendDangerState(td, player, nowWall, liveState) {
      this._allyWrecks = Array.isArray(td.ally_wrecks) ? td.ally_wrecks : [];
      const mergedSelf = [];
      const seenSeqs = new Set();
      const addSelf = (item) => {
        if (!item || item.off_map || typeof item.x !== "number" || typeof item.y !== "number") return;
        if (item.x < 0 || item.x > 1 || item.y < 0 || item.y > 1) return;
        const seq = typeof item.seq === "number" && item.seq > 0 ? item.seq : mergedSelf.length + 1;
        if (seenSeqs.has(seq)) return;
        seenSeqs.add(seq);
        const tsMs =
          typeof item.ts === "number"
            ? item.ts
            : typeof item.timestamp === "number"
              ? Math.round(item.timestamp * 1000)
              : nowWall;
        mergedSelf.push({
          x: item.x,
          y: item.y,
          ts: tsMs,
          isSelf: true,
          model: item.model || "",
          seq,
        });
      };
      if (Array.isArray(td.self_wrecks)) {
        for (const w of td.self_wrecks) addSelf(w);
      }
      const lcDeaths = liveState?.lifecycle?.death_events;
      if (Array.isArray(lcDeaths)) {
        for (const ev of lcDeaths) addSelf(ev);
      }
      mergedSelf.sort((a, b) => a.seq - b.seq);
      this._selfWrecks = mergedSelf;
      if (typeof td.version === "number" && td.version !== this._dangerVersion) {
        this._dangerVersion = td.version;
        this._dangerCacheKey = "";
      }
      if (this.airModeActive) {
        this._dangerZones = [];
      } else if (
        typeof td.radius_m === "number" &&
        this.wreckDangerRadiusM === td.radius_m
      ) {
        this._dangerZones =
          this.dangerZoneMode === "circle"
            ? Array.isArray(td.danger_zones_circle)
              ? td.danger_zones_circle
              : []
            : Array.isArray(td.danger_zones)
              ? td.danger_zones
              : [];
      } else {
        this._recomputeDangerZones();
      }

      if (!this.allyAlertEnabled || !player || typeof player.x !== "number" || typeof player.y !== "number") {
        return;
      }
      const triggered = [];
      for (const wk of this._allyWrecks) {
        if (!wk || typeof wk.x !== "number" || typeof wk.y !== "number") continue;
        const key = `${Math.round(wk.x * 1000)}_${Math.round(wk.y * 1000)}_${wk.ts || 0}`;
        if (this._notifiedWreckKeys.has(key)) continue;
        this._notifiedWreckKeys.add(key);
        if (wk.confidence && wk.confidence !== "high") continue;
        const distM = this._computeDistanceMeters(player.x, player.y, wk.x, wk.y);
        if (distM === null || distM > this.allyAlertRadiusM) continue;
        const bearing = this._computeRelativeBearing(player.x, player.y, wk.x, wk.y);
        const bearingText = bearing ? `${bearing.sector} ${bearing.clock}点` : "";
        const alertObj = {
          id: `ally_loss:${++this._allyAlertSeq}`,
          x: wk.x,
          y: wk.y,
          distM,
          relDeg: bearing ? bearing.deg : 0,
          sector: bearing ? bearing.sector : "前方",
          clock: bearing ? bearing.clock : 12,
          bearingText,
          count: 1,
          confidence: wk.confidence || "high",
          createdAt: nowWall,
          expiresAt: nowWall + 6500,
        };
        this._allyAlerts.push(alertObj);
        triggered.push(alertObj);
      }
      if (triggered.length > 0) {
        let nearest = triggered[0];
        for (const item of triggered) {
          if (item.distM < nearest.distM) nearest = item;
        }
        this.callbacks.onNearbyAllyLost?.({
          alerts: triggered,
          nearest,
          count: triggered.length,
        });
      }
    }

    _trackAllyDisappearances(objects, player) {
      const now = Date.now();
      const engine = global.WTTacticalEngine;
      const groundAllies = [];
      for (const obj of objects) {
        if (!obj || obj.role !== "ally") continue;
        if (typeof obj.x !== "number" || typeof obj.y !== "number") continue;
        if (obj.x < -0.1 || obj.x > 1.1 || obj.y < -0.1 || obj.y > 1.1) continue;
        if (obj.is_uav || (engine && engine.isDroneVehicle && engine.isDroneVehicle("", obj))) continue;
        if (player && typeof player.x === "number" && typeof player.y === "number" && Math.hypot(obj.x - player.x, obj.y - player.y) < 1e-4) {
          continue;
        }
        const typeLow = String(obj.type || "").toLowerCase();
        const iconStr = String(obj.icon || "");
        if (typeLow === "aircraft" || /fighter|bomber|assault|heli/i.test(iconStr)) {
          continue;
        }
        groundAllies.push(obj);
      }

      let matchThresh = 0.03;
      let moveThresh = 0.00055;
      const info = this.mapInfo;
      if (info && Array.isArray(info.map_min) && Array.isArray(info.map_max)) {
        const wMeters = Math.abs(Number(info.map_max[0]) - Number(info.map_min[0]));
        if (wMeters > 0) {
          matchThresh = clamp(55 / wMeters, 0.018, 0.045);
          moveThresh = clamp(1.8 / wMeters, 0.00035, 0.00085);
        }
      }

      const prevTrackCount = this._trackedAllies.length;
      const pairs = [];
      for (let ti = 0; ti < this._trackedAllies.length; ti++) {
        const tr = this._trackedAllies[ti];
        for (let ai = 0; ai < groundAllies.length; ai++) {
          const al = groundAllies[ai];
          const d = Math.hypot(tr.x - al.x, tr.y - al.y);
          if (d <= matchThresh) {
            const iconPenalty = tr.icon && al.icon && tr.icon !== al.icon ? 0.008 : 0;
            const typePenalty = tr.type && al.type && tr.type !== al.type ? 0.008 : 0;
            const colorPenalty = tr.color && al.color && tr.color !== al.color ? 0.006 : 0;
            pairs.push({ ti, ai, d, cost: d + iconPenalty + typePenalty + colorPenalty });
          }
        }
      }
      pairs.sort((a, b) => a.cost - b.cost);

      const matchedTracks = new Set();
      const matchedAllies = new Set();
      for (const p of pairs) {
        if (matchedTracks.has(p.ti) || matchedAllies.has(p.ai)) continue;
        matchedTracks.add(p.ti);
        matchedAllies.add(p.ai);
        const tr = this._trackedAllies[p.ti];
        const al = groundAllies[p.ai];
        if (typeof tr.anchorX !== "number" || typeof tr.anchorY !== "number") {
          tr.anchorX = tr.x;
          tr.anchorY = tr.y;
        }
        const cdx = al.x - tr.anchorX;
        const cdy = al.y - tr.anchorY;
        const cumDist = Math.hypot(cdx, cdy);
        if (cumDist >= moveThresh) {
          const ux = cdx / cumDist;
          const uy = cdy / cumDist;
          if (tr.hasHeading) {
            const bx = tr.dx * 0.55 + ux * 0.45;
            const by = tr.dy * 0.55 + uy * 0.45;
            const bl = Math.hypot(bx, by) || 1;
            tr.dx = bx / bl;
            tr.dy = by / bl;
          } else {
            tr.dx = ux;
            tr.dy = uy;
          }
          tr.hasHeading = true;
          tr.moving = true;
          tr.stillFrames = 0;
          tr.anchorX = al.x;
          tr.anchorY = al.y;
        } else {
          tr.stillFrames = (tr.stillFrames || 0) + 1;
          if (tr.stillFrames >= 8) {
            tr.moving = false;
            tr.anchorX = al.x;
            tr.anchorY = al.y;
          }
        }
        if (
          tr.moving &&
          tr.hasHeading &&
          (typeof al.dx !== "number" || typeof al.dy !== "number" || (Math.abs(al.dx) <= 1e-4 && Math.abs(al.dy) <= 1e-4))
        ) {
          al.dx = tr.dx;
          al.dy = tr.dy;
        }
        tr.x = al.x;
        tr.y = al.y;
        tr.icon = al.icon || "";
        tr.type = al.type || "";
        tr.color = al.color || "";
        tr.lastSeenAt = now;
        tr.missedFrames = 0;
        tr.seenFrames += 1;
      }

      const activeTracks = [];
      const expiredTracks = [];
      for (let ti = 0; ti < this._trackedAllies.length; ti++) {
        const tr = this._trackedAllies[ti];
        if (!matchedTracks.has(ti)) {
          tr.missedFrames += 1;
        }
        if (tr.missedFrames >= 3) {
          expiredTracks.push(tr);
        } else {
          activeTracks.push(tr);
        }
      }

      for (let ai = 0; ai < groundAllies.length; ai++) {
        if (matchedAllies.has(ai)) continue;
        const al = groundAllies[ai];
        activeTracks.push({
          id: ++this._allyTrackSeq,
          x: al.x,
          y: al.y,
          bornAt: now,
          bornX: al.x,
          bornY: al.y,
          anchorX: al.x,
          anchorY: al.y,
          dx: 0,
          dy: 0,
          hasHeading: false,
          moving: false,
          stillFrames: 0,
          icon: al.icon || "",
          type: al.type || "",
          color: al.color || "",
          lastSeenAt: now,
          seenFrames: 1,
          missedFrames: 0,
        });
      }
      this._trackedAllies = activeTracks;

      if (now - this._allyTrackResetAt >= 1500) {
        for (const tr of expiredTracks) {
          if (tr.seenFrames < 4) continue;
          this._pendingAllyLosses.push({
            id: tr.id,
            x: tr.x,
            y: tr.y,
            icon: tr.icon || "",
            type: tr.type || "",
            seenFrames: tr.seenFrames,
            lastSeenAt: tr.lastSeenAt || now,
            queuedAt: now,
          });
        }
      }

      if (!engine || !engine.resolveAllyLossQueue || this._pendingAllyLosses.length === 0) {
        return;
      }

      const distM = (ax, ay, bx, by) => {
        const m = this._computeDistanceMeters(ax, ay, bx, by);
        return m === null ? Math.hypot(bx - ax, by - ay) * 2048 : m;
      };
      const hudAllyDeaths = this._lastState?.hud_events?.recent_ally_deaths || [];
      const lcState = this._lastState?.lifecycle?.state || "";
      const res = engine.resolveAllyLossQueue(this._pendingAllyLosses, this._trackedAllies, now, {
        distM,
        confirmMs: 1500,
        hudAllyDeaths,
        hudCrossWindowMs: 2500,
        fallbackConfirmMs: 3500,
        matchEnding: lcState === "grace_period" || lcState === "settling",
      });
      this._pendingAllyLosses = res.pending;
      this._allyLossStats = this._allyLossStats || { confirmed: 0, flash: 0, adjacent: 0, collective: 0 };
      this._allyLossStats.confirmed += res.confirmed.length;
      for (const r of res.revoked) {
        this._allyLossStats[r.reason] = (this._allyLossStats[r.reason] || 0) + 1;
        if (r.reason === "collective") {
          this._lastCollectiveRevokeAt = now;
        }
      }
      if (res.confirmed.length === 0) {
        return;
      }

      const triggered = [];
      for (const tr of res.confirmed) {
        this._allyWrecks.push({
          x: tr.x,
          y: tr.y,
          ts: now,
          isSelf: false,
          confidence: tr.confidence || "low",
        });
        if (this._allyWrecks.length > 64) {
          this._allyWrecks.shift();
        }

        if (!this.allyAlertEnabled) continue;
        if (!player || typeof player.x !== "number" || typeof player.y !== "number") continue;

        const distM = this._computeDistanceMeters(player.x, player.y, tr.x, tr.y);
        if (distM === null || distM > this.allyAlertRadiusM) continue;

        const bearing = this._computeRelativeBearing(player.x, player.y, tr.x, tr.y);
        const bearingText = bearing ? `${bearing.sector} ${bearing.clock}点` : "";

        const existing = this._allyAlerts.find(
          (a) => now - a.createdAt < 1800 && Math.hypot(a.x - tr.x, a.y - tr.y) < 0.015
        );
        if (existing) {
          existing.count += 1;
          existing.distM = Math.min(existing.distM, distM);
          if (bearingText) existing.bearingText = bearingText;
          existing.expiresAt = now + 6500;
          existing.confidence = tr.confidence === "high" ? "high" : existing.confidence;
          triggered.push(existing);
        } else {
          const alertObj = {
            id: `ally_loss:${++this._allyAlertSeq}`,
            x: tr.x,
            y: tr.y,
            distM,
            bearingText,
            count: 1,
            confidence: tr.confidence || "low",
            createdAt: now,
            expiresAt: now + 6500,
          };
          this._allyAlerts.push(alertObj);
          triggered.push(alertObj);
        }
      }

      const highTriggered = triggered.filter((a) => a.confidence === "high");
      if (highTriggered.length > 0 || (triggered.length > 0 && hudAllyDeaths.length === 0)) {
        const listForCb = highTriggered.length > 0 ? highTriggered : triggered;
        let nearest = listForCb[0];
        for (const item of listForCb) {
          if (item.distM < nearest.distM) nearest = item;
        }
        this.callbacks.onNearbyAllyLost?.({
          alerts: listForCb,
          nearest,
          count: listForCb.length,
        });
      }
    }

    _getCachedOverlayImg(filePath) {
      let entry = this.pngCache.get(filePath);
      if (!entry) {
        const img = new Image();
        entry = { img, loaded: false, error: false };
        img.onload = () => {
          entry.loaded = true;
          this.markDirty();
        };
        img.onerror = () => { entry.error = true; };
        img.src = "/" + String(filePath).replace(/^\/+/, "");
        this.pngCache.set(filePath, entry);
      }
      return entry;
    }

    _hasActiveEasing(now) {
      if (this.headingUp && Math.abs(normalizeAngle(this._headingUpTarget() - this._mapRotation)) > 0.004) {
        return true;
      }
      const tNow = typeof now === "number" && Number.isFinite(now) ? now : 0;
      const pi = this._playerInterp;
      if (pi && pi.dur > 0 && tNow < pi.startTs + pi.dur + 8) {
        return true;
      }
      if (this._unitRenderStates && this._unitRenderStates.size > 0) {
        for (const st of this._unitRenderStates.values()) {
          if (st.dur > 0 && tNow < st.startTs + st.dur + 8) {
            return true;
          }
        }
      }
      return false;
    }

    _sampleCurveCached(points, segs) {
      if (!Array.isArray(points) || points.length < 2) return points || [];
      const engine = global.WTTacticalEngine;
      if (!engine || typeof engine.sampleCurve !== "function") return points;
      const effSegs = this._mobilePerfMode ? Math.max(4, Math.round(segs * 0.5)) : segs;
      const first = points[0];
      const last = points[points.length - 1];
      const sig = `${effSegs}|${points.length}|${first ? first[0] : 0},${first ? first[1] : 0}|${last ? last[0] : 0},${last ? last[1] : 0}`;
      const cached = this._curveCache.get(points);
      if (cached && cached.sig === sig) {
        return cached.sampled;
      }
      const sampled = engine.sampleCurve(points, effSegs);
      this._curveCache.set(points, { sig, sampled });
      return sampled;
    }

    _startLoop() {
      const frame = (now) => {
        this._rafId = requestAnimationFrame(frame);
        if (typeof document !== "undefined" && document.hidden) {
          return;
        }
        if (this._standbyPaused) {
          return;
        }

        const elapsed = now - this._lastRenderAt;
        const gesturing = this._gestureActive || this._isPanning || this._isEditorDragging;
        const hasAnim =
          this._recentPings.length > 0 ||
          this._allyAlerts.length > 0 ||
          this._recommendedIds.size > 0 ||
          this.objects.some((o) => o && Number(o.blink) > 0);
        let shouldRender = false;
        const hasIntelAnim =
          global.WTIntelLayer?.hasActiveAnimations?.(this._intelState, this._intelEnabled, Date.now()) ||
          Boolean(this._intelState && this._intelState.mock_active);
        if (this._dirty || gesturing) {
          shouldRender = this._mobilePerfMode ? (gesturing ? elapsed >= 14 : elapsed >= 16) : true;
        } else if (this._hasActiveEasing(now) || this._mapImgLoading) {
          shouldRender = this._mobilePerfMode ? elapsed >= 32 : true;
        } else if (hasAnim || hasIntelAnim) {
          shouldRender = elapsed >= (this._mobilePerfMode ? 160 : 80);
        } else if (this._dangerZones.length > 0) {
          shouldRender = elapsed >= 1000;
        }

        if (shouldRender) {
          this._dirty = false;
          this._lastRenderAt = now;
          this._render(now);
        }
      };
      this._rafId = requestAnimationFrame(frame);
    }

    _getBaseOffscreenCanvas() {
      if (!this.mapImgLoaded || !this.mapImg) return null;
      const crop = Array.isArray(this.mapImgCrop) && this.mapImgCrop.length === 4 ? this.mapImgCrop : [0, 0, 1, 1];
      const iw = this.mapImg.naturalWidth || this.mapImg.width || 0;
      const ih = this.mapImg.naturalHeight || this.mapImg.height || 0;
      if (iw <= 0 || ih <= 0) return null;

      const visiblePngs = [];
      if (!this._mapImgLoading) {
        for (const layer of this.pngLayers) {
          if (!layer || !layer.visible || !layer.file) continue;
          const cached = this._getCachedOverlayImg(layer.file);
          if (cached.loaded) {
            visiblePngs.push({ file: layer.file, opacity: clamp(Number(layer.opacity ?? 0.8), 0, 1), img: cached.img });
          }
        }
      }
      const pngKey = visiblePngs.map((p) => `${p.file}:${p.opacity.toFixed(2)}`).join("|");
      const cacheKey = `${this.mapImg.src}|${iw}x${ih}|${crop.map((v) => v.toFixed(4)).join(",")}|${this._customBgActive ? this._customBgOpacity.toFixed(2) : "0"}|${pngKey}`;

      if (this._baseCacheCanvas && this._baseCacheKey === cacheKey) {
        return this._baseCacheCanvas;
      }

      const maxDim = this._mobilePerfMode ? 1024 : 1536;
      const scale = Math.min(1, maxDim / Math.max(iw, ih));
      const cw = Math.max(64, Math.round(iw * scale));
      const ch = Math.max(64, Math.round(ih * scale));
      if (!this._baseCacheCanvas) {
        this._baseCacheCanvas = document.createElement("canvas");
      }
      this._baseCacheCanvas.width = cw;
      this._baseCacheCanvas.height = ch;
      const bctx = this._baseCacheCanvas.getContext("2d");
      bctx.clearRect(0, 0, cw, ch);

      bctx.save();
      if (this._customBgActive) {
        bctx.globalAlpha = clamp(1 - this._customBgOpacity * 0.42, 0.62, 0.96);
      }
      if (crop[0] > 0.001 || crop[1] > 0.001 || crop[2] < 0.999 || crop[3] < 0.999) {
        bctx.drawImage(
          this.mapImg,
          crop[0] * iw,
          crop[1] * ih,
          (crop[2] - crop[0]) * iw,
          (crop[3] - crop[1]) * ih,
          0,
          0,
          cw,
          ch
        );
      } else {
        bctx.drawImage(this.mapImg, 0, 0, cw, ch);
      }
      bctx.restore();

      for (const p of visiblePngs) {
        bctx.save();
        bctx.globalAlpha = p.opacity;
        bctx.drawImage(p.img, 0, 0, cw, ch);
        bctx.restore();
      }

      this._baseCacheKey = cacheKey;
      return this._baseCacheCanvas;
    }

    _render(now) {
      if (this.overlayMode) {
        const parent = this.canvas.parentElement;
        if (parent) {
          const pw = parent.clientWidth > 0 ? Math.round(parent.clientWidth) : Math.round(parent.getBoundingClientRect().width || 0);
          const ph = parent.clientHeight > 0 ? Math.round(parent.clientHeight) : Math.round(parent.getBoundingClientRect().height || 0);
          const curDpr = this._getEffectiveDpr();
          if ((pw >= 100 && pw !== this._width) || (ph >= 100 && ph !== this._height) || curDpr !== this._dpr) {
            this.resize();
            return;
          }
        }
      }
      const ctx = this.ctx;
      ctx.save();
      const sx = this._width > 0 ? this.canvas.width / this._width : this._dpr;
      const sy = this._height > 0 ? this.canvas.height / this._height : this._dpr;
      ctx.setTransform(sx, 0, 0, sy, 0, 0);
      ctx.clearRect(0, 0, this._width, this._height);

      const dt = this._lastFrameTs
        ? Math.min(0.1, Math.max(0.001, (now - this._lastFrameTs) / 1000))
        : 0.016;
      this._lastFrameTs = now;
      this._updateEntityInterpolation(now);
      this._updateRotation(dt);
      const rect = this._getMapRect();

      // Whole map layer (image, routes, units, trail) rotates around canvas center;
      // text labels cancel this rotation inside _withUpright().
      ctx.save();
      if (Math.abs(this._mapRotation) > 1e-6) {
        ctx.translate(this._width / 2, this._height / 2);
        ctx.rotate(this._mapRotation);
        ctx.translate(-this._width / 2, -this._height / 2);
      }

      // 1. Base map image + PNG overlays (offscreen cached) or offline tactical grid
      const eff = this.getEffectiveOverlayParams();
      const effBgOpacity = eff.effectiveMapBgOpacity;
      const effTacticalOpacity = eff.effectiveTacticalOpacity;
      const dedupeNative = eff.effectiveDedupeNativeIcons;

      const baseOffscreen = this._getBaseOffscreenCanvas();
      if (baseOffscreen) {
        if (!this.overlayMode || effBgOpacity > 0.01) {
          if (this.overlayMode && effBgOpacity < 0.99) {
            ctx.save();
            ctx.globalAlpha = effBgOpacity;
            ctx.drawImage(baseOffscreen, rect.x, rect.y, rect.w, rect.h);
            ctx.restore();
          } else {
            ctx.drawImage(baseOffscreen, rect.x, rect.y, rect.w, rect.h);
          }
        }
      } else if (!this.overlayMode) {
        this._drawOfflineGrid(ctx, rect);
      } else if (effBgOpacity > 0.01) {
        this._drawOverlayStandbyGrid(ctx, rect, now);
      }

      // Subtle frame border around map (skip when overlay is in 0% see-through mode)
      if (!this.overlayMode || effBgOpacity > 0.01) {
        ctx.strokeStyle = "rgba(56, 189, 248, 0.25)";
        ctx.lineWidth = 1.5;
        ctx.strokeRect(rect.x, rect.y, rect.w, rect.h);
      }

      if (this._mapImgLoading) {
        this._drawPillLabel(ctx, rect.x + rect.w / 2, rect.y + rect.h / 2, "正在加载底图...", "#38bdf8");
      } else if (this._mapImgError) {
        this._drawPillLabel(ctx, rect.x + rect.w / 2, rect.y + rect.h / 2, "底图加载失败（网络较慢或离线，可重试）", "#ef4444");
      }

      if (this.overlayMode && effTacticalOpacity < 0.99) {
        ctx.save();
        ctx.globalAlpha = effTacticalOpacity;
      }

      // 2. Tactical overlays (wait until base map finishes loading so routes never float alone)
      if (!this._mapImgLoading) {

        // 2b. Yellow overlapping wreck danger zones (ground mode only)
        if (!this.airModeActive && this._dangerZones.length > 0) {
          this._drawDangerZones(ctx, rect, now);
        }

        // 3. Vector route layers (dimmed when live dynamic recommendation is active)
        const pureAir = this._isPureAirMap();
        const dimPresets =
          !pureAir &&
          this.strategyTier !== "off" &&
          !this._groundRoutesSuppressed &&
          Array.isArray(this._dynamicRoutes) &&
          this._dynamicRoutes.length > 0;
        for (const layer of this.vectorLayers) {
          if (!layer || !layer.visible) continue;
          const layerColor = layer.color || "#00e5ff";
          const elements = Array.isArray(layer.elements) ? layer.elements : [];
          elements.forEach((el, elIdx) => {
            const isRec = this._recommendedIds.has(`${layer.id}:${elIdx}`);
            const isHovered = Boolean(
              this._hoveredElement &&
                this._hoveredElement.layerId === layer.id &&
                this._hoveredElement.index === elIdx
            );
            if (dimPresets && !isHovered) {
              ctx.save();
              ctx.globalAlpha = 0.42;
              this._drawVectorElement(ctx, rect, el, layerColor, isRec, now, isHovered);
              ctx.restore();
            } else {
              this._drawVectorElement(ctx, rect, el, layerColor, isRec, now, isHovered);
            }
          });
        }

        // 3a. Recommended routes: alternate (amber dashed) then primary (cyan solid) — above presets, below all unit icons/labels (hidden while UAV/CAS/air control or pure air)
        if (!pureAir && this.strategyTier !== "off" && !this._groundRoutesSuppressed && Array.isArray(this._dynamicRoutes)) {
          const avoidBoxes = [];
          for (const obj of this.objects) {
            if (!obj || typeof obj.x !== "number" || typeof obj.y !== "number") continue;
            if (obj.role === "spawn_ally" || obj.role === "spawn_enemy" || obj.role === "capture_zone" || obj.role === "player") {
              const sp = this.mapToScreen(obj.x, obj.y, rect);
              avoidBoxes.push({ x: sp.x - 26, y: sp.y - 26, w: 52, h: 52 });
            }
          }
          for (const dyn of this._dynamicRoutes) {
            this._drawDynamicRoute(ctx, rect, dyn, now, avoidBoxes);
          }
        }
      }

      // 3b. Dynamic frontline band & Air Missile Envelope (below Double Yellow Bands) & Double Yellow Threat Bands
      if (this.showFrontline && Array.isArray(this._frontlinePoints) && this._frontlinePoints.length >= 2) {
        this._drawFrontline(ctx, rect, now);
      }
      if (this.airModeActive && this.showAirEnvelopes && !this._mapImgLoading) {
        const player = this.objects.find((o) => o.role === "player");
        if (player) {
          const drawn = this._renderPlayer ? { ...player, x: this._renderPlayer.x, y: this._renderPlayer.y } : player;
          this._drawAirMissileEnvelopeLayer(ctx, rect, drawn);
        }
      }
      if (this.airModeActive && this.showAirThreatBand && this._airThreatBand && !this._mapImgLoading) {
        this._drawAirThreatBand(ctx, rect, now);
      }

      // 3b-ground. Ground mode self-vehicle range rings (syncs main panel & overlay)
      if (!this.airModeActive && this.showGroundRangeRings && !this._mapImgLoading) {
        const playerObj = this.objects.find((o) => o.role === "player");
        if (playerObj) {
          const drawn = this._renderPlayer ? { ...playerObj, x: this._renderPlayer.x, y: this._renderPlayer.y } : playerObj;
          this._drawGroundRangeRingsLayer(ctx, rect, drawn);
        }
      }

      // 3c. CAS Tactical Ground-Zone Overlay (Air/Heli CAS in ground RB)
      if (!this.airModeActive && (this.subMode === "air" || this.subMode === "heli") && !this._mapImgLoading) {
        this._drawCasOverlayEnhancements(ctx, rect, now);
      }

      // 4. Live drawing draft preview
      if (this.editorDraft) {
        this._drawEditorDraft(ctx, rect, this.editorDraft);
      }

      // 5. Spawn points & Capture zones
      if (this.showSpawns) {
        for (const obj of this.objects) {
          if (obj.role === "spawn_ally" || obj.role === "spawn_enemy") {
            this._drawSpawn(ctx, rect, obj);
          }
        }
      }

      if (this.showCaps && !dedupeNative) {
        const capLabels = ["A", "B", "C", "D", "E"];
        let capIdx = 0;
        for (const obj of this.objects) {
          if (obj.role === "capture_zone") {
            const label = capLabels[capIdx] || String(capIdx + 1);
            capIdx += 1;
            this._drawCaptureZone(ctx, rect, obj, label, now);
          }
        }
      }

      // 6. Allies & Spotted Enemies (in air mode, ignore ground/naval units and bombers)
      if (this.showAllies && !dedupeNative) {
        for (const obj of this.objects) {
          if (obj.role === "ally") {
            if (
              this.airModeActive &&
              global.WTTacticalEngine &&
              (!global.WTTacticalEngine.isAirUnit(obj) || global.WTTacticalEngine.isBomberUnit(obj))
            ) {
              continue;
            }
            this._drawUnitMarker(ctx, rect, obj, obj.color || "#3b82f6", false, now);
          }
        }
      }

      if (this.showEnemies) {
        for (const obj of this.objects) {
          if (obj.role === "enemy") {
            if (obj.is_own_uav) continue;
            if (
              this.airModeActive &&
              global.WTTacticalEngine &&
              (!global.WTTacticalEngine.isAirUnit(obj) || global.WTTacticalEngine.isBomberUnit(obj))
            ) {
              continue;
            }
            this._drawUnitMarker(ctx, rect, obj, "#ef4444", true, now);
          }
        }
      }

      // 6b. Squad / Team Map Pings (kept briefly with pulse + fade; skip if already rendered as active bombing target)
      const wallNow = Date.now();
      this._recentPings = this._recentPings.filter((p) => p.expiresAt > wallNow);
      const activeBg = this._bombingGuidance;
      const activeInGameTgt =
        activeBg && activeBg.enabled && activeBg.target_source === "ingame_marker" &&
        typeof activeBg.target_x === "number" && typeof activeBg.target_y === "number"
          ? activeBg
          : null;
      for (const ping of this._recentPings) {
        if (activeInGameTgt && Math.hypot(ping.x - activeInGameTgt.target_x, ping.y - activeInGameTgt.target_y) < 0.015) {
          continue;
        }
        this._drawMapPing(ctx, rect, ping, now, wallNow);
      }

      // 6c. Nearby Ally Disappearance Alerts (pure-rule proximity pulse + fade)
      this._allyAlerts = this._allyAlerts.filter((a) => a.expiresAt > wallNow);
      if (this.allyAlertEnabled) {
        for (const alert of this._allyAlerts) {
          this._drawAllyLossAlert(ctx, rect, alert, now, wallNow);
        }
      }

      // [SLICE-3E: INTEL TRACKER] 6d. Independent Kill-Chain & Threat Ring Layer
      if (global.WTIntelLayer && this._intelEnabled && this._intelState) {
        const isMockStandby = Boolean(this._intelState.mock_active && (!this._lastState || this._lastState.status !== "active"));
        global.WTIntelLayer.render(ctx, rect, {
          enabled: this._intelEnabled,
          intelState: this._intelState,
          highlightedEnemyId: this._intelHighlightedId,
          overlayMode: this.overlayMode,
          wallNowMs: wallNow,
          drawMockUnits: isMockStandby,
          viewportW: this._width,
          viewportH: this._height,
          mapToScreen: (nx, ny, r) => this.mapToScreen(nx, ny, r),
          withUpright: (c, x, y, fn) => this._withUpright(c, x, y, fn),
        });
      }

      // 7. Player trail & Player arrow
      if (this.showTrail && this.playerTrail.length > 0) {
        this._drawPlayerTrail(ctx, rect);
      }

      const player = this.objects.find((o) => o.role === "player");
      this._drawBombingZonesLayer(ctx, rect, now);
      this._drawActiveBombImpactsLayer(ctx, rect, now);
      if (player) {
        // Draw at the eased position so the arrow glides with the follow camera.
        const drawn = this._renderPlayer ? { ...player, x: this._renderPlayer.x, y: this._renderPlayer.y } : player;
        this._drawAirCombatTacticalLayer(ctx, rect, drawn);
        this._drawBombingGuidanceLayer(ctx, rect, drawn, now);
        this._drawPlayerMarker(ctx, rect, drawn);
      }

      // 8. Temporary tactical waypoint
      if (this.waypoint) {
        this._drawWaypoint(ctx, rect, this.waypoint, player, now);
      }

      // 9. Locked target rangefinder overlay
      if (this.lockedTarget) {
        const drawnPlayer = player
          ? (this._renderPlayer ? { ...player, x: this._renderPlayer.x, y: this._renderPlayer.y } : player)
          : null;
        this._drawTargetRangefinder(ctx, rect, this.lockedTarget, drawnPlayer, now);
      }

      // 10. Topmost Layer: Permanent Player Self-Death Wrecks (immune to TTL, danger zones & air mode)
      for (const wk of this._selfWrecks) {
        this._drawSelfWreck(ctx, rect, wk, wallNow);
      }

      if (this.overlayMode && effTacticalOpacity < 0.99) {
        ctx.restore(); // tactical opacity
      }

      ctx.restore(); // rotation
      ctx.restore(); // dpr transform
    }

    _drawCasOverlayEnhancements(ctx, rect) {
      // 1) Ground combat zone outline when flying on a wide air-scale map
      const isGroundScale = Boolean(this._lastState && this._lastState.is_ground_scale);
      if (!isGroundScale) {
        const groundPts = [];
        for (const obj of this.objects) {
          if (!obj || typeof obj.x !== "number" || typeof obj.y !== "number") continue;
          if (obj.role === "capture_zone") {
            groundPts.push(obj);
          } else if (obj.role === "spawn_ally" || obj.role === "spawn_enemy") {
            const s = `${obj.icon || ""} ${obj.type || ""}`.toLowerCase();
            if (!/(fighter|bomber|assault|heli|airfield)/.test(s)) {
              groundPts.push(obj);
            }
          }
        }
        if (groundPts.length >= 2) {
          let minX = 1;
          let maxX = 0;
          let minY = 1;
          let maxY = 0;
          for (const p of groundPts) {
            if (p.x < minX) minX = p.x;
            if (p.x > maxX) maxX = p.x;
            if (p.y < minY) minY = p.y;
            if (p.y > maxY) maxY = p.y;
          }
          const pad = Math.max(0.02, Math.max(maxX - minX, maxY - minY) * 0.14);
          const tl = this.mapToScreen(clamp(minX - pad, 0, 1), clamp(minY - pad, 0, 1), rect);
          const br = this.mapToScreen(clamp(maxX + pad, 0, 1), clamp(maxY + pad, 0, 1), rect);
          const bw = Math.max(18, br.x - tl.x);
          const bh = Math.max(18, br.y - tl.y);
          ctx.save();
          ctx.strokeStyle = "rgba(56, 189, 248, 0.52)";
          ctx.lineWidth = 1.4;
          ctx.setLineDash([6, 4]);
          ctx.strokeRect(tl.x, tl.y, bw, bh);
          ctx.setLineDash([]);
          this._withUpright(ctx, tl.x + 4, tl.y - 8, (c, tx, ty) => {
            c.font = "700 10px 'Host Grotesk', 'Microsoft YaHei UI', sans-serif";
            c.fillStyle = "rgba(125, 211, 252, 0.9)";
            c.textAlign = "left";
            c.textBaseline = "bottom";
            c.fillText("地面战区", tx, ty);
          });
          ctx.restore();
        }
      }

      // 2) Top 2 danger zone hotspot tags for quick CAS target acquisition
      if (Array.isArray(this._dangerZones) && this._dangerZones.length > 0) {
        const sorted = [...this._dangerZones]
          .filter((d) => d && typeof d.x === "number" && typeof d.y === "number" && (d.alpha ?? 1) > 0.15)
          .sort((a, b) => (b.count || 0) - (a.count || 0))
          .slice(0, 2);
        for (const dz of sorted) {
          const sp = this.mapToScreen(dz.x, dz.y, rect);
          this._withUpright(ctx, sp.x, sp.y - 10, (c, tx, ty) => {
            const label = `热点 ×${dz.count || 2}`;
            c.font = "700 10px 'JetBrains Mono', 'Microsoft YaHei UI', sans-serif";
            const tw = c.measureText(label).width;
            c.fillStyle = "rgba(15, 23, 42, 0.84)";
            c.beginPath();
            c.roundRect(tx - tw / 2 - 5, ty - 8, tw + 10, 16, 4);
            c.fill();
            c.strokeStyle = "rgba(251, 191, 36, 0.78)";
            c.lineWidth = 1;
            c.stroke();
            c.fillStyle = "#fde68a";
            c.textAlign = "center";
            c.textBaseline = "middle";
            c.fillText(label, tx, ty);
          });
        }
      }

      // 3) CAS Extended Ingress / Egress Corridors & Enemy Spawn AA Avoidance
      if (this.showCasCorridors && this._casCorridors && Array.isArray(this._casCorridors.corridors)) {
        const aaPts = Array.isArray(this._casCorridors.aaAvoidPoints) ? this._casCorridors.aaAvoidPoints : [];
        const aaRadiusPx = isGroundScale ? 22 : 14;
        for (const aa of aaPts) {
          const sp = this.mapToScreen(aa.x, aa.y, rect);
          ctx.save();
          ctx.fillStyle = "rgba(239, 68, 68, 0.09)";
          ctx.strokeStyle = "rgba(239, 68, 68, 0.55)";
          ctx.lineWidth = 1.2;
          ctx.setLineDash([4, 3]);
          ctx.beginPath();
          ctx.arc(sp.x, sp.y, aaRadiusPx, 0, Math.PI * 2);
          ctx.fill();
          ctx.stroke();
          ctx.setLineDash([]);
          ctx.restore();
        }

        const drawArrowHead = (x1, y1, x2, y2, color, size) => {
          const ang = Math.atan2(y2 - y1, x2 - x1);
          ctx.save();
          ctx.fillStyle = color;
          ctx.beginPath();
          ctx.moveTo(x2, y2);
          ctx.lineTo(x2 - size * Math.cos(ang - 0.45), y2 - size * Math.sin(ang - 0.45));
          ctx.lineTo(x2 - size * Math.cos(ang + 0.45), y2 - size * Math.sin(ang + 0.45));
          ctx.closePath();
          ctx.fill();
          ctx.restore();
        };

        const toScreenPts = (pts) => {
          if (!Array.isArray(pts)) return [];
          const out = [];
          for (const pt of pts) {
            if (!Array.isArray(pt) || pt.length < 2) continue;
            out.push(this.mapToScreen(pt[0], pt[1], rect));
          }
          return out;
        };

        const strokePolyline = (pts) => {
          if (pts.length < 2) return;
          ctx.beginPath();
          ctx.moveTo(pts[0].x, pts[0].y);
          for (let i = 1; i < pts.length; i++) {
            ctx.lineTo(pts[i].x, pts[i].y);
          }
          ctx.stroke();
        };

        const drawPolylineEndArrow = (pts, color, size) => {
          if (pts.length < 2) return;
          const end = pts[pts.length - 1];
          for (let i = pts.length - 2; i >= 0; i--) {
            if (Math.hypot(end.x - pts[i].x, end.y - pts[i].y) >= 2) {
              drawArrowHead(pts[i].x, pts[i].y, end.x, end.y, color, size);
              break;
            }
          }
        };

        for (const cor of this._casCorridors.corridors) {
          if (!cor || !cor.ingress || !cor.turnIn || !cor.egress) continue;
          const inPts =
            Array.isArray(cor.ingressPoints) && cor.ingressPoints.length >= 2
              ? cor.ingressPoints
              : [cor.ingress, cor.turnIn];
          const atkPts =
            Array.isArray(cor.attackRunPoints) && cor.attackRunPoints.length >= 2 ? cor.attackRunPoints : null;
          const outPts =
            Array.isArray(cor.egressPoints) && cor.egressPoints.length >= 2
              ? cor.egressPoints
              : [cor.turnIn, cor.egress];

          const inScreen = toScreenPts(inPts);
          const atkScreen = atkPts ? toScreenPts(atkPts) : [];
          const outScreen = toScreenPts(outPts);
          const alphaScale = cor.primary ? 1.0 : 0.42;

          ctx.save();
          ctx.globalAlpha = alphaScale;
          ctx.lineCap = "round";
          ctx.lineJoin = "round";

          // Ingress leg (smooth curved approach)
          ctx.strokeStyle = "rgba(34, 211, 238, 0.88)";
          ctx.lineWidth = cor.primary ? 2.2 : 1.5;
          ctx.setLineDash([8, 5]);
          strokePolyline(inScreen);
          if (!atkScreen.length) {
            drawPolylineEndArrow(inScreen, "rgba(34, 211, 238, 0.92)", cor.primary ? 8 : 6);
          }

          // Attack run straight segment
          if (atkScreen.length >= 2) {
            ctx.strokeStyle = "rgba(56, 189, 248, 0.96)";
            ctx.lineWidth = cor.primary ? 2.6 : 1.7;
            ctx.setLineDash([]);
            strokePolyline(atkScreen);
            drawPolylineEndArrow(atkScreen, "rgba(56, 189, 248, 0.98)", cor.primary ? 8 : 6);
          }

          // Smooth wide-radius pull-out arc + egress leg
          ctx.strokeStyle = "rgba(52, 211, 153, 0.88)";
          ctx.lineWidth = cor.primary ? 2.1 : 1.3;
          ctx.setLineDash([6, 4]);
          strokePolyline(outScreen);
          drawPolylineEndArrow(outScreen, "rgba(52, 211, 153, 0.92)", cor.primary ? 7 : 5.5);

          ctx.setLineDash([]);
          ctx.restore();

          if (cor.primary && inScreen.length >= 2 && outScreen.length >= 2) {
            const inLabelPt = inScreen[Math.floor((inScreen.length - 1) * 0.35)];
            const outLabelPt = outScreen[Math.floor((outScreen.length - 1) * 0.82)];
            const bg = this._bombingGuidance;
            const bgTgtSp =
              bg && bg.enabled && typeof bg.target_x === "number" && typeof bg.target_y === "number"
                ? this.mapToScreen(bg.target_x, bg.target_y, rect)
                : null;
            const nearBgTgt = (pt) => Boolean(bgTgtSp && Math.hypot(pt.x - bgTgtSp.x, pt.y - bgTgtSp.y) < 46);
            const closeBetween = Math.hypot(inLabelPt.x - outLabelPt.x, inLabelPt.y - outLabelPt.y) < 56;
            const inOffY = nearBgTgt(inLabelPt) ? 18 : -14;
            const outOffY = closeBetween ? (inOffY < 0 ? 16 : -16) : (nearBgTgt(outLabelPt) ? 18 : -10);
            if (!nearBgTgt(inLabelPt) || Math.hypot(inLabelPt.x - bgTgtSp.x, inLabelPt.y - bgTgtSp.y) >= 24) {
              this._drawPillLabel(ctx, inLabelPt.x, inLabelPt.y, "CAS 进入", "#22d3ee", inOffY);
            }
            const radiusTag = cor.turnRadiusMeters > 0 ? `脱离 R${cor.turnRadiusMeters}m` : "脱离";
            if (!nearBgTgt(outLabelPt) || Math.hypot(outLabelPt.x - bgTgtSp.x, outLabelPt.y - bgTgtSp.y) >= 24) {
              this._drawPillLabel(ctx, outLabelPt.x, outLabelPt.y, radiusTag, "#34d399", outOffY);
            }
          }
        }
      }
    }

    _drawOverlayStandbyGrid(ctx, rect, now) {
      const bgAlpha = Math.max(0.14, Math.min(0.65, 0.36 * this.overlayMapOpacity));
      ctx.save();
      ctx.fillStyle = `rgba(10, 16, 24, ${bgAlpha.toFixed(3)})`;
      ctx.fillRect(rect.x, rect.y, rect.w, rect.h);

      const cols = 8;
      ctx.strokeStyle = "rgba(56, 189, 248, 0.16)";
      ctx.lineWidth = 1;
      for (let i = 1; i < cols; i++) {
        const gx = rect.x + (rect.w * i) / cols;
        const gy = rect.y + (rect.h * i) / cols;
        ctx.beginPath();
        ctx.moveTo(gx, rect.y);
        ctx.lineTo(gx, rect.y + rect.h);
        ctx.moveTo(rect.x, gy);
        ctx.lineTo(rect.x + rect.w, gy);
        ctx.stroke();
      }

      const cx = rect.x + rect.w / 2;
      const cy = rect.y + rect.h / 2;
      const rad = Math.min(rect.w, rect.h) * 0.32;
      ctx.strokeStyle = "rgba(56, 189, 248, 0.24)";
      ctx.beginPath();
      ctx.arc(cx, cy, rad, 0, Math.PI * 2);
      ctx.stroke();

      ctx.font = "700 10px 'Host Grotesk', Consolas, sans-serif";
      ctx.fillStyle = "rgba(245, 158, 11, 0.9)";
      ctx.textAlign = "center";
      ctx.textBaseline = "top";
      ctx.fillText("N", cx, rect.y + 6);

      const isInteractive = document.documentElement.classList.contains("overlay-interactive");
      const pillText = isInteractive ? "交互调整中 · 拖拽/缩放" : "战术小地图 · 等待进图";
      this._drawPillLabel(ctx, cx, cy, pillText, "#38bdf8");
      ctx.restore();
    }

    _drawOfflineGrid(ctx, rect) {
      ctx.fillStyle = "#101720";
      ctx.fillRect(rect.x, rect.y, rect.w, rect.h);

      ctx.strokeStyle = "rgba(148, 163, 184, 0.14)";
      ctx.lineWidth = 1;
      const cols = 8;
      ctx.font = "11px Consolas, monospace";
      ctx.fillStyle = "rgba(148, 163, 184, 0.45)";
      const letters = "ABCDEFGH";

      for (let i = 0; i <= cols; i++) {
        const gx = rect.x + (rect.w * i) / cols;
        const gy = rect.y + (rect.h * i) / cols;
        ctx.beginPath();
        ctx.moveTo(gx, rect.y);
        ctx.lineTo(gx, rect.y + rect.h);
        ctx.stroke();

        ctx.beginPath();
        ctx.moveTo(rect.x, gy);
        ctx.lineTo(rect.x + rect.w, gy);
        ctx.stroke();

        if (i < cols) {
          this._withUpright(ctx, gx + 5, rect.y + 14, (c, tx, ty) => {
            c.fillText(String(i + 1), tx, ty);
          });
          this._withUpright(ctx, rect.x + 5, gy + 16, (c, tx, ty) => {
            c.fillText(letters[i], tx, ty);
          });
        }
      }
    }

    _drawPillLabel(ctx, x, y, text, borderColor, offsetY, style) {
      if (!text) return;
      const dy = Number(offsetY) || 0;
      const st = style || {};
      const font = st.font || "600 11.5px 'Microsoft YaHei', sans-serif";
      const bg = st.bg || "rgba(10, 15, 22, 0.85)";
      const textColor = st.textColor || "#e6edf3";
      const boxH = Number(st.boxH) || 20;
      const padX = Number(st.padX) || 7;
      const lineWidth = Number(st.lineWidth) || 1;
      const glow = st.glow || "";
      // offsetY is applied in *screen* space (after cancelling map rotation), so a
      // label meant to sit "above" a marker stays above it in heading-up mode.
      this._withUpright(ctx, x, y, (c, tx, ty0) => {
        const ty = ty0 + dy;
        c.save();
        c.font = font;
        const metrics = c.measureText(text);
        const boxW = metrics.width + padX * 2;
        const bx = tx - boxW / 2;
        const by = ty - boxH / 2;

        c.fillStyle = bg;
        c.strokeStyle = borderColor || "rgba(255, 255, 255, 0.25)";
        c.lineWidth = lineWidth;
        const useGlow = Boolean(glow && !this._mobilePerfMode && !this.overlayMode);
        if (useGlow) {
          c.shadowColor = glow;
          c.shadowBlur = 6;
        }
        c.beginPath();
        c.roundRect ? c.roundRect(bx, by, boxW, boxH, 4) : c.rect(bx, by, boxW, boxH);
        c.fill();
        c.stroke();

        if (useGlow) {
          c.shadowBlur = 0;
          c.shadowColor = "transparent";
        }

        c.fillStyle = textColor;
        c.textAlign = "center";
        c.textBaseline = "middle";
        c.fillText(text, tx, ty + 0.5);
        c.restore();
      });
    }

    _drawArrowHead(ctx, x, y, angle, size, color) {
      ctx.save();
      ctx.translate(x, y);
      ctx.rotate(angle);
      ctx.fillStyle = color;
      ctx.beginPath();
      ctx.moveTo(0, 0);
      ctx.lineTo(-size, -size * 0.48);
      ctx.lineTo(-size * 0.72, 0);
      ctx.lineTo(-size, size * 0.48);
      ctx.closePath();
      ctx.fill();
      ctx.restore();
    }

    setReferenceBounds(hint) {
      if (
        hint &&
        Array.isArray(hint.map_min) &&
        Array.isArray(hint.map_max) &&
        hint.map_min.length >= 2 &&
        hint.map_max.length >= 2
      ) {
        this.refBounds = {
          map_min: [Number(hint.map_min[0]), Number(hint.map_min[1])],
          map_max: [Number(hint.map_max[0]), Number(hint.map_max[1])],
        };
      } else {
        this.refBounds = null;
      }
    }

    _refToDisplayNorm(nx, ny) {
      const live = this.mapInfo;
      const ref = this.refBounds;
      if (
        !live ||
        !ref ||
        !Array.isArray(live.map_min) ||
        !Array.isArray(live.map_max) ||
        live.map_min.length < 2 ||
        live.map_max.length < 2
      ) {
        return [nx, ny];
      }
      const rMinX = ref.map_min[0];
      const rMinY = ref.map_min[1];
      const rMaxX = ref.map_max[0];
      const rMaxY = ref.map_max[1];
      const lMinX = Number(live.map_min[0]);
      const lMinY = Number(live.map_min[1]);
      const lMaxX = Number(live.map_max[0]);
      const lMaxY = Number(live.map_max[1]);

      if (
        Math.abs(rMinX - lMinX) <= 1 &&
        Math.abs(rMinY - lMinY) <= 1 &&
        Math.abs(rMaxX - lMaxX) <= 1 &&
        Math.abs(rMaxY - lMaxY) <= 1
      ) {
        return [nx, ny];
      }
      const rW = rMaxX - rMinX;
      const rH = rMaxY - rMinY;
      const lW = lMaxX - lMinX;
      const lH = lMaxY - lMinY;
      if (!Number.isFinite(rW) || !Number.isFinite(rH) || !Number.isFinite(lW) || !Number.isFinite(lH) || Math.abs(lW) < 1 || Math.abs(lH) < 1) {
        return [nx, ny];
      }
      const wx = rMinX + nx * rW;
      const wy = rMinY + ny * rH;
      return [(wx - lMinX) / lW, (wy - lMinY) / lH];
    }

    _refScaleFactors() {
      const live = this.mapInfo;
      const ref = this.refBounds;
      if (
        !live ||
        !ref ||
        !Array.isArray(live.map_min) ||
        !Array.isArray(live.map_max) ||
        live.map_min.length < 2 ||
        live.map_max.length < 2
      ) {
        return { sx: 1, sy: 1 };
      }
      const rW = Math.abs(ref.map_max[0] - ref.map_min[0]);
      const rH = Math.abs(ref.map_max[1] - ref.map_min[1]);
      const lW = Math.abs(Number(live.map_max[0]) - Number(live.map_min[0]));
      const lH = Math.abs(Number(live.map_max[1]) - Number(live.map_min[1]));
      if (lW < 1 || lH < 1 || rW < 1 || rH < 1) {
        return { sx: 1, sy: 1 };
      }
      return { sx: rW / lW, sy: rH / lH };
    }

    _isYellowSightline(el, color) {
      if (!el || el.kind !== "polyline" || el.arrow === false) return false;
      if (!Array.isArray(el.points) || el.points.length !== 2) return false;
      const c = String(color || "").trim().toLowerCase();
      if (
        c === "#fff143" ||
        c === "#f59e0b" ||
        c === "#facc15" ||
        c === "#fde047" ||
        c === "#fbbf24" ||
        c === "#eab308"
      ) {
        return true;
      }
      const m = /^#([0-9a-f]{6})$/.exec(c);
      if (!m) return false;
      const r = parseInt(m[1].slice(0, 2), 16);
      const g = parseInt(m[1].slice(2, 4), 16);
      const b = parseInt(m[1].slice(4, 6), 16);
      return r >= 220 && g >= 165 && b <= 110;
    }

    _drawVectorElement(ctx, rect, el, fallbackColor, isRecommended, now, isHovered) {
      if (!el || !el.kind) return;
      const color = el.color || fallbackColor;

      if (el.kind === "ellipse" && Array.isArray(el.point)) {
        const [cx, cy] = this._refToDisplayNorm(el.point[0], el.point[1]);
        const { sx, sy } = this._refScaleFactors();
        const center = this.mapToScreen(cx, cy, rect);
        const rxPx = Math.max(4, (Number(el.rx) || 0.06) * sx * rect.w);
        const ryPx = Math.max(4, (Number(el.ry) || 0.04) * sy * rect.h);
        const rot = Number(el.rotation) || 0;
        ctx.save();
        if (isHovered) {
          ctx.strokeStyle = "rgba(250, 204, 21, 0.9)";
          ctx.lineWidth = 7;
          ctx.beginPath();
          ctx.ellipse(center.x, center.y, rxPx, ryPx, rot, 0, Math.PI * 2);
          ctx.stroke();
        }
        ctx.fillStyle = hexToRgba(color, isHovered ? 0.28 : 0.16);
        ctx.strokeStyle = hexToRgba(color, isHovered ? 1 : 0.9);
        ctx.lineWidth = isHovered ? 3 : 2.2;
        if (el.dashed) ctx.setLineDash([7, 5]);
        ctx.beginPath();
        ctx.ellipse(center.x, center.y, rxPx, ryPx, rot, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
        ctx.restore();
        if (el.label) {
          this._drawPillLabel(ctx, center.x, center.y, el.label, color);
        }
        return;
      }

      if (el.kind === "zone" && Array.isArray(el.point)) {
        const [cx, cy] = this._refToDisplayNorm(el.point[0], el.point[1]);
        const { sx } = this._refScaleFactors();
        const center = this.mapToScreen(cx, cy, rect);
        const radiusPx = Math.max(10, (Number(el.radius) || 0.06) * sx * rect.w);
        ctx.save();
        if (isHovered) {
          ctx.strokeStyle = "rgba(250, 204, 21, 0.9)";
          ctx.lineWidth = 6.5;
          ctx.beginPath();
          ctx.arc(center.x, center.y, radiusPx, 0, Math.PI * 2);
          ctx.stroke();
        }
        ctx.fillStyle = hexToRgba(color, isHovered ? 0.28 : 0.16);
        ctx.strokeStyle = hexToRgba(color, isHovered ? 1 : 0.85);
        ctx.lineWidth = isHovered ? 2.8 : 2;
        ctx.setLineDash([6, 4]);
        ctx.beginPath();
        ctx.arc(center.x, center.y, radiusPx, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
        ctx.restore();
        if (el.label) {
          this._drawPillLabel(ctx, center.x, center.y, el.label, color);
        }
        return;
      }

      if (el.kind === "marker" && Array.isArray(el.point)) {
        const [mx, my] = this._refToDisplayNorm(el.point[0], el.point[1]);
        const pt = this.mapToScreen(mx, my, rect);
        ctx.save();
        if (isHovered) {
          ctx.strokeStyle = "rgba(250, 204, 21, 0.92)";
          ctx.lineWidth = 7.5;
          ctx.beginPath();
          ctx.arc(pt.x, pt.y, 11, 0, Math.PI * 2);
          ctx.stroke();
        }
        ctx.strokeStyle = "#0b0f14";
        ctx.lineWidth = 4;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 7, 0, Math.PI * 2);
        ctx.stroke();

        ctx.fillStyle = color;
        ctx.strokeStyle = "#ffffff";
        ctx.lineWidth = 1.5;
        ctx.beginPath();
        ctx.moveTo(pt.x, pt.y - 8);
        ctx.lineTo(pt.x + 8, pt.y);
        ctx.lineTo(pt.x, pt.y + 8);
        ctx.lineTo(pt.x - 8, pt.y);
        ctx.closePath();
        ctx.fill();
        ctx.stroke();
        ctx.restore();
        if (el.label) {
          this._drawPillLabel(ctx, pt.x, pt.y, el.label, color, -20);
        }
        return;
      }

      if ((el.kind === "polyline" || el.kind === "curve") && Array.isArray(el.points) && el.points.length >= 2) {
        if (!isRecommended && this._isYellowSightline(el, color)) {
          const p0 = this._refToDisplayNorm(el.points[0][0], el.points[0][1]);
          const p1 = this._refToDisplayNorm(el.points[1][0], el.points[1][1]);
          const dx = p1[0] - p0[0];
          const dy = p1[1] - p0[1];
          const dist = Math.hypot(dx, dy);
          const { sx, sy } = this._refScaleFactors();
          const maxLen = (Number(el.maxLen) > 0 ? Number(el.maxLen) : this.maxSightlineNormLen) * ((sx + sy) * 0.5);
          const clamped = dist > maxLen && dist > 1e-6;
          const endNorm = clamped
            ? [p0[0] + (dx / dist) * maxLen, p0[1] + (dy / dist) * maxLen]
            : p1;
          const pStart = this.mapToScreen(p0[0], p0[1], rect);
          const pEnd = this.mapToScreen(endNorm[0], endNorm[1], rect);
          const width = clamp(Number(el.width) || 3, 1.5, 8);

          ctx.save();
          ctx.lineCap = "round";
          if (el.dashed) ctx.setLineDash([8, 6]);

          if (this._mobilePerfMode) {
            ctx.strokeStyle = "rgba(8, 12, 18, 0.35)";
            ctx.lineWidth = width + 2;
            ctx.beginPath();
            ctx.moveTo(pStart.x, pStart.y);
            ctx.lineTo(pEnd.x, pEnd.y);
            ctx.stroke();

            ctx.strokeStyle = hexToRgba(color, clamped ? 0.65 : 0.78);
            ctx.lineWidth = width;
            ctx.beginPath();
            ctx.moveTo(pStart.x, pStart.y);
            ctx.lineTo(pEnd.x, pEnd.y);
            ctx.stroke();
          } else {
            const haloGrad = ctx.createLinearGradient(pStart.x, pStart.y, pEnd.x, pEnd.y);
            haloGrad.addColorStop(0, "rgba(8, 12, 18, 0.45)");
            haloGrad.addColorStop(1, "rgba(8, 12, 18, 0.08)");
            ctx.strokeStyle = haloGrad;
            ctx.lineWidth = width + 2;
            ctx.beginPath();
            ctx.moveTo(pStart.x, pStart.y);
            ctx.lineTo(pEnd.x, pEnd.y);
            ctx.stroke();

            const shaftGrad = ctx.createLinearGradient(pStart.x, pStart.y, pEnd.x, pEnd.y);
            shaftGrad.addColorStop(0, hexToRgba(color, 0.92));
            shaftGrad.addColorStop(0.55, hexToRgba(color, 0.72));
            shaftGrad.addColorStop(1, hexToRgba(color, clamped ? 0.22 : 0.38));
            ctx.strokeStyle = shaftGrad;
            ctx.lineWidth = width;
            ctx.beginPath();
            ctx.moveTo(pStart.x, pStart.y);
            ctx.lineTo(pEnd.x, pEnd.y);
            ctx.stroke();
          }
          ctx.restore();

          const angle = Math.atan2(pEnd.y - pStart.y, pEnd.x - pStart.x);
          this._drawArrowHead(ctx, pEnd.x, pEnd.y, angle, 10, hexToRgba(color, 0.82));

          if (el.label) {
            this._drawPillLabel(
              ctx,
              (pStart.x + pEnd.x) / 2,
              (pStart.y + pEnd.y) / 2,
              el.label,
              color,
              -16
            );
          }
          return;
        }

        const rawNorm =
          el.kind === "curve" && global.WTTacticalEngine
            ? this._sampleCurveCached(el.points, 10)
            : el.points;
        const pts = rawNorm.map((p) => {
          const [nx, ny] = this._refToDisplayNorm(p[0], p[1]);
          return this.mapToScreen(nx, ny, rect);
        });
        const width = clamp(Number(el.width) || 3, 1.5, 8);

        ctx.save();
        ctx.lineCap = "round";
        ctx.lineJoin = "round";

        if (isHovered) {
          ctx.strokeStyle = "rgba(250, 204, 21, 0.88)";
          ctx.lineWidth = width + 8;
          ctx.beginPath();
          pts.forEach((p, idx) => (idx === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
          ctx.stroke();
        }

        if (isRecommended) {
          const pulse = 0.55 + 0.45 * Math.sin((now || 0) * 0.006);
          ctx.strokeStyle = `rgba(16, 185, 129, ${(0.35 + pulse * 0.35).toFixed(2)})`;
          ctx.lineWidth = width + 7;
          ctx.beginPath();
          pts.forEach((p, idx) => (idx === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
          ctx.stroke();
        }

        // Subtle dark halo for readability over bright map regions
        ctx.strokeStyle = "rgba(8, 12, 18, 0.72)";
        ctx.lineWidth = width + 3;
        if (el.dashed) ctx.setLineDash([8, 6]);
        ctx.beginPath();
        pts.forEach((p, idx) => (idx === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
        ctx.stroke();

        ctx.strokeStyle = isRecommended ? "#34d399" : color;
        ctx.lineWidth = isRecommended ? width + 1 : width;
        ctx.beginPath();
        pts.forEach((p, idx) => (idx === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
        ctx.stroke();
        ctx.restore();

        if (el.arrow !== false) {
          const pPrev = pts[pts.length - 2];
          const pLast = pts[pts.length - 1];
          const angle = Math.atan2(pLast.y - pPrev.y, pLast.x - pPrev.x);
          this._drawArrowHead(ctx, pLast.x, pLast.y, angle, 12, isRecommended ? "#34d399" : color);
        }

        if (el.label || isRecommended) {
          const midIdx = Math.floor(pts.length / 2);
          const anchor = pts[midIdx];
          const lbl = isRecommended ? `★ ${el.label || "推荐路线"}` : el.label;
          this._drawPillLabel(ctx, anchor.x, anchor.y, lbl, isRecommended ? "#34d399" : color, -16);
        }
      }
    }

    _pickSafeLabelAnchor(pts, rect, avoidBoxes, preferredT) {
      if (!pts || pts.length === 0) return { x: 0, y: 0 };
      const cands = [preferredT, 0.5, 0.62, 0.38, 0.7, 0.32];
      const pad = 24;
      const minX = (rect ? rect.x : 0) + pad;
      const maxX = (rect ? rect.x + rect.w : this.canvas.width) - pad;
      const minY = (rect ? rect.y : 0) + pad;
      const maxY = (rect ? rect.y + rect.h : this.canvas.height) - pad;

      let bestPt = pts[Math.min(pts.length - 1, Math.floor(pts.length * preferredT))];
      let bestCost = Infinity;
      for (const t of cands) {
        const idx = Math.max(0, Math.min(pts.length - 1, Math.floor(pts.length * t)));
        const p = pts[idx];
        let cost = Math.abs(t - preferredT) * 20;
        if (p.x < minX || p.x > maxX || p.y < minY || p.y > maxY) {
          cost += 120;
        }
        for (const b of avoidBoxes || []) {
          if (p.x >= b.x - 40 && p.x <= b.x + b.w + 40 && p.y >= b.y - 16 && p.y <= b.y + b.h + 16) {
            cost += 80;
          }
        }
        if (cost < bestCost) {
          bestCost = cost;
          bestPt = p;
        }
      }
      return bestPt;
    }

    _drawDynamicRoute(ctx, rect, route, now, avoidBoxes) {
      if (!route || !Array.isArray(route.points) || route.points.length < 2) return;
      const sampled = global.WTTacticalEngine
        ? this._sampleCurveCached(route.points, 12)
        : route.points;
      const pts = sampled.map((p) => this.mapToScreen(p[0], p[1], rect));
      if (pts.length < 2) return;

      const isAlt = route.role === "alternate";
      const tracePath = () => {
        ctx.beginPath();
        pts.forEach((p, idx) => (idx === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
      };

      const pPrev = pts[pts.length - 2];
      const pLast = pts[pts.length - 1];
      const angle = Math.atan2(pLast.y - pPrev.y, pLast.x - pPrev.x);

      if (isAlt) {
        const altColor = "rgba(250, 204, 21, 0.75)";
        ctx.save();
        ctx.lineCap = "round";
        ctx.lineJoin = "round";
        ctx.setLineDash([8, 6]);

        ctx.strokeStyle = "rgba(8, 12, 18, 0.55)";
        ctx.lineWidth = 5;
        tracePath();
        ctx.stroke();

        ctx.strokeStyle = altColor;
        ctx.lineWidth = 2.8;
        tracePath();
        ctx.stroke();
        ctx.restore();

        this._drawArrowHead(ctx, pLast.x, pLast.y, angle, 11, altColor);

        if (route.label) {
          const anchor = this._pickSafeLabelAnchor(pts, rect, avoidBoxes, 0.45);
          this._drawPillLabel(ctx, anchor.x, anchor.y, route.label, "rgba(250, 204, 21, 0.55)", -16, {
            font: "500 10.5px 'Microsoft YaHei', sans-serif",
            bg: "rgba(10, 15, 22, 0.6)",
            textColor: "rgba(230, 237, 243, 0.78)",
            boxH: 18,
            padX: 6,
          });
          if (Array.isArray(avoidBoxes)) {
            avoidBoxes.push({ x: anchor.x - 75, y: anchor.y - 26, w: 150, h: 22 });
          }
        }
        return;
      }

      const isRetreat = route.policy === "tactical_retreat";
      const tierKey = route.tier || this.strategyTier || "balanced";
      const primaryColor =
        tierKey === "conservative" ? "#34D399" : tierKey === "aggressive" ? "#FF6B4A" : "#00E5FF";
      const glowRgba =
        tierKey === "conservative"
          ? "rgba(52, 211, 153, 0.52)"
          : tierKey === "aggressive"
            ? "rgba(255, 107, 74, 0.56)"
            : "rgba(0, 229, 255, 0.55)";
      const haloTintRgba =
        tierKey === "conservative"
          ? "rgba(52, 211, 153, 0.22)"
          : tierKey === "aggressive"
            ? "rgba(255, 107, 74, 0.22)"
            : "rgba(0, 229, 255, 0.22)";
      const labelBorder = isRetreat ? "#FF9100" : primaryColor;
      const labelGlow = isRetreat ? "rgba(255, 145, 0, 0.6)" : glowRgba;
      ctx.save();
      ctx.lineCap = "round";
      ctx.lineJoin = "round";
      ctx.setLineDash([]);

      // Subtle outer glow for primary recommended route
      if (this._mobilePerfMode || this.overlayMode) {
        ctx.strokeStyle = haloTintRgba;
        ctx.lineWidth = 10;
        tracePath();
        ctx.stroke();
      } else {
        ctx.save();
        ctx.shadowColor = glowRgba;
        ctx.shadowBlur = 10;
        ctx.strokeStyle = haloTintRgba;
        ctx.lineWidth = 12;
        tracePath();
        ctx.stroke();
        ctx.restore();
      }

      // Dark halo for contrast
      ctx.strokeStyle = "rgba(8, 12, 18, 0.80)";
      ctx.lineWidth = 8;
      tracePath();
      ctx.stroke();

      // Bold solid primary line
      ctx.strokeStyle = primaryColor;
      ctx.lineWidth = 5;
      tracePath();
      ctx.stroke();
      ctx.restore();

      this._drawArrowHead(ctx, pLast.x, pLast.y, angle, 15, primaryColor);

      if (route.label) {
        const anchor = this._pickSafeLabelAnchor(pts, rect, avoidBoxes, 0.55);
        this._drawPillLabel(ctx, anchor.x, anchor.y, route.label, labelBorder, -20, {
          font: "700 12px 'Microsoft YaHei', sans-serif",
          lineWidth: 1.5,
          glow: labelGlow,
        });
        if (Array.isArray(avoidBoxes)) {
          avoidBoxes.push({ x: anchor.x - 95, y: anchor.y - 32, w: 190, h: 24 });
        }
      }
    }

    _drawEditorDraft(ctx, rect, draft) {
      if ((draft.kind === "polyline" || draft.kind === "curve") && Array.isArray(draft.points) && draft.points.length > 0) {
        const ctrlNorm = draft.hoverPoint ? [...draft.points, draft.hoverPoint] : [...draft.points];
        const sampled =
          draft.kind === "curve" && ctrlNorm.length >= 2 && global.WTTacticalEngine
            ? global.WTTacticalEngine.sampleCurve(ctrlNorm, 10)
            : ctrlNorm;
        const pts = sampled.map((p) => this.mapToScreen(p[0], p[1], rect));
        const ctrlPts = draft.points.map((p) => this.mapToScreen(p[0], p[1], rect));

        ctx.save();
        ctx.strokeStyle = draft.color || "#00e5ff";
        ctx.lineWidth = 3;
        if (draft.dashed) ctx.setLineDash([8, 6]);
        ctx.beginPath();
        pts.forEach((p, idx) => (idx === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
        ctx.stroke();

        ctx.fillStyle = "#ffffff";
        for (const p of ctrlPts) {
          ctx.beginPath();
          ctx.arc(p.x, p.y, 4, 0, Math.PI * 2);
          ctx.fill();
        }
        ctx.restore();
      } else if (draft.kind === "ellipse" && Array.isArray(draft.point)) {
        const c = this.mapToScreen(draft.point[0], draft.point[1], rect);
        const rxPx = Math.max(4, (Number(draft.rx) || 0) * rect.w);
        const ryPx = Math.max(4, (Number(draft.ry) || 0) * rect.h);
        const rot = Number(draft.rotation) || 0;
        ctx.save();
        ctx.fillStyle = hexToRgba(draft.color || "#00e5ff", 0.18);
        ctx.strokeStyle = draft.color || "#00e5ff";
        ctx.lineWidth = 2;
        if (draft.dashed) ctx.setLineDash([6, 4]);
        ctx.beginPath();
        ctx.ellipse(c.x, c.y, rxPx, ryPx, rot, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();

        // Major axis & minor axis guide lines + center marker
        ctx.translate(c.x, c.y);
        ctx.rotate(rot);
        ctx.strokeStyle = "rgba(255, 255, 255, 0.5)";
        ctx.lineWidth = 1.1;
        ctx.setLineDash([4, 4]);
        ctx.beginPath();
        ctx.moveTo(-rxPx, 0);
        ctx.lineTo(rxPx, 0);
        if (draft.stage === 2) {
          ctx.moveTo(0, -ryPx);
          ctx.lineTo(0, ryPx);
        }
        ctx.stroke();
        ctx.fillStyle = "#ffffff";
        ctx.beginPath();
        ctx.arc(0, 0, 3.2, 0, Math.PI * 2);
        ctx.fill();
        ctx.restore();
      } else if (draft.kind === "zone" && Array.isArray(draft.center)) {
        const c = this.mapToScreen(draft.center[0], draft.center[1], rect);
        const h = draft.hoverPoint ? this.mapToScreen(draft.hoverPoint[0], draft.hoverPoint[1], rect) : c;
        const radiusPx = Math.max(12, Math.hypot(h.x - c.x, h.y - c.y));
        ctx.save();
        ctx.fillStyle = hexToRgba(draft.color || "#ef4444", 0.18);
        ctx.strokeStyle = draft.color || "#ef4444";
        ctx.lineWidth = 2;
        ctx.setLineDash([5, 4]);
        ctx.beginPath();
        ctx.arc(c.x, c.y, radiusPx, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
        ctx.restore();
      }
    }

    _drawSpawn(ctx, rect, obj) {
      const pt = this.mapToScreen(obj.x, obj.y, rect);
      const isEnemy = obj.role === "spawn_enemy";
      const fill = isEnemy ? "rgba(239, 68, 68, 0.24)" : "rgba(59, 130, 246, 0.24)";
      const stroke = isEnemy ? "rgba(239, 68, 68, 0.82)" : "rgba(59, 130, 246, 0.82)";
      const isOwnReconUav = !isEnemy && Boolean(obj.is_own_uav || obj.is_recon_uav);
      if (isOwnReconUav) {
        ctx.save();
        ctx.fillStyle = color || "#facc15";
        ctx.strokeStyle = "#090d12";
        ctx.lineWidth = 1.4;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 4.5, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
        ctx.restore();
        return;
      }

      const isAir = String(obj.type || "").includes("fighter") || String(obj.type || "").includes("bomber");
      const r = clamp(2.8 + (this.zoom - 1) * 1.0, 2.6, 5.2);

      ctx.save();
      ctx.fillStyle = fill;
      ctx.strokeStyle = stroke;
      ctx.lineWidth = 1.15;
      ctx.beginPath();
      if (isAir) {
        ctx.moveTo(pt.x, pt.y - r * 1.25);
        ctx.lineTo(pt.x + r * 1.15, pt.y + r * 0.95);
        ctx.lineTo(pt.x - r * 1.15, pt.y + r * 0.95);
      } else {
        ctx.moveTo(pt.x, pt.y - r);
        ctx.lineTo(pt.x + r, pt.y);
        ctx.lineTo(pt.x, pt.y + r);
        ctx.lineTo(pt.x - r, pt.y);
      }
      ctx.closePath();
      ctx.fill();
      ctx.stroke();

      ctx.fillStyle = stroke;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 1.1, 0, Math.PI * 2);
      ctx.fill();
      ctx.restore();
    }

    _drawCaptureZone(ctx, rect, obj, label, now) {
      const pt = this.mapToScreen(obj.x, obj.y, rect);
      const rawColor = obj.color || "#ffffff";
      const isNeutral = rawColor.toLowerCase() === "#ffffff" || rawColor.toLowerCase() === "#eeeeee";
      const borderColor = isNeutral ? "#e2e8f0" : rawColor;

      ctx.save();
      if (Number(obj.blink) > 0) {
        const pulse = 0.5 + 0.5 * Math.sin(now * 0.009);
        ctx.strokeStyle = hexToRgba("#f59e0b", 0.35 + pulse * 0.55);
        ctx.lineWidth = 2.5;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 17 + pulse * 6, 0, Math.PI * 2);
        ctx.stroke();
      }

      ctx.fillStyle = "rgba(11, 15, 20, 0.85)";
      ctx.strokeStyle = borderColor;
      ctx.lineWidth = 2.2;
      ctx.beginPath();
      ctx.moveTo(pt.x, pt.y - 13);
      ctx.lineTo(pt.x + 13, pt.y);
      ctx.lineTo(pt.x, pt.y + 13);
      ctx.lineTo(pt.x - 13, pt.y);
      ctx.closePath();
      ctx.fill();
      ctx.stroke();

      this._withUpright(ctx, pt.x, pt.y + 0.5, (c, tx, ty) => {
        c.fillStyle = borderColor;
        c.font = "bold 12px Consolas, sans-serif";
        c.textAlign = "center";
        c.textBaseline = "middle";
        c.fillText(label, tx, ty);
      });
      ctx.restore();
    }

    _drawKimiCatUnit(ctx, ptX, ptY, radius, angle, hasHeading, ringColor, fillBg, groundClass, iconTint) {
      const rot = (hasHeading ? angle : -Math.PI / 2) + Math.PI / 2;
      const rx = radius * 1.14;
      const ry = radius * 0.90;
      const isEnemy = ringColor === "#ef4444";
      const innerEarClr = isEnemy ? "rgba(251, 113, 133, 0.85)" : "rgba(253, 164, 175, 0.88)";

      ctx.save();
      ctx.translate(ptX, ptY);
      ctx.rotate(rot);

      // Hand-drawn cat head silhouette: two pointed ears pointing forward (-Y) + rounded chubby face
      const drawCatPath = () => {
        ctx.beginPath();
        // Start between ears at top center
        ctx.moveTo(-rx * 0.30, -ry * 0.86);
        // Left pointed ear
        ctx.quadraticCurveTo(-rx * 0.62, -ry * 1.56, -rx * 0.84, -ry * 1.60);
        ctx.quadraticCurveTo(-rx * 0.96, -ry * 1.15, -rx * 0.88, -ry * 0.50);
        // Left cheek -> chin -> right cheek
        ctx.bezierCurveTo(-rx * 1.16, -ry * 0.05, -rx * 1.05, ry * 0.92, 0, ry * 0.96);
        ctx.bezierCurveTo(rx * 1.05, ry * 0.92, rx * 1.16, -ry * 0.05, rx * 0.88, -ry * 0.50);
        // Right pointed ear
        ctx.quadraticCurveTo(rx * 0.96, -ry * 1.15, rx * 0.84, -ry * 1.60);
        ctx.quadraticCurveTo(rx * 0.62, -ry * 1.56, rx * 0.30, -ry * 0.86);
        // Forehead bridge between ears
        ctx.quadraticCurveTo(0, -ry * 0.95, -rx * 0.30, -ry * 0.86);
        ctx.closePath();
      };

      ctx.lineJoin = "round";
      ctx.lineCap = "round";
      drawCatPath();
      ctx.fillStyle = fillBg;
      ctx.fill();
      ctx.strokeStyle = "#090d12";
      ctx.lineWidth = 3.2;
      ctx.stroke();

      drawCatPath();
      ctx.strokeStyle = ringColor;
      ctx.lineWidth = 1.9;
      ctx.stroke();

      // Inner ear triangles
      ctx.fillStyle = innerEarClr;
      ctx.beginPath();
      ctx.moveTo(-rx * 0.42, -ry * 0.92);
      ctx.lineTo(-rx * 0.72, -ry * 1.38);
      ctx.lineTo(-rx * 0.74, -ry * 0.76);
      ctx.closePath();
      ctx.fill();

      ctx.beginPath();
      ctx.moveTo(rx * 0.42, -ry * 0.92);
      ctx.lineTo(rx * 0.72, -ry * 1.38);
      ctx.lineTo(rx * 0.74, -ry * 0.76);
      ctx.closePath();
      ctx.fill();
      ctx.restore();

      // Upright vehicle class / tank model icon in the center of the cat's face
      const tinted = this._getTintedClassIcon(groundClass, iconTint);
      this._withUpright(ctx, ptX, ptY + 0.5, (c, tx, ty) => {
        if (tinted) {
          const iconSize = radius * 1.32;
          c.drawImage(tinted, tx - iconSize / 2, ty - iconSize / 2, iconSize, iconSize);
        } else {
          // Clean miniature tank silhouette fallback (never an empty box)
          const s = radius * 0.55;
          c.fillStyle = iconTint || ringColor;
          c.fillRect(tx - s, ty - s * 0.15, s * 2, s * 0.65);
          c.fillRect(tx - s * 0.55, ty - s * 0.55, s * 1.1, s * 0.42);
          c.fillRect(tx + s * 0.45, ty - s * 0.42, s * 0.85, s * 0.18);
        }
      });
    }

    _drawTacticalUnitRing(ctx, ptX, ptY, radius, angle, hasHeading, ringColor, fillBg, groundClass, iconTint) {
      if (this.theme === "kimi") {
        this._drawKimiCatUnit(ctx, ptX, ptY, radius, angle, hasHeading, ringColor, fillBg, groundClass, iconTint);
        return;
      }
      ctx.save();
      ctx.translate(ptX, ptY);

      // Outer circular frame
      ctx.fillStyle = fillBg;
      ctx.strokeStyle = "#090d12";
      ctx.lineWidth = 3.2;
      ctx.beginPath();
      ctx.arc(0, 0, radius, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();

      ctx.strokeStyle = ringColor;
      ctx.lineWidth = 1.9;
      ctx.beginPath();
      ctx.arc(0, 0, radius, 0, Math.PI * 2);
      ctx.stroke();
      ctx.restore();

      // Upright BWiki ground class SVG inside circle (never upside-down)
      const tinted = this._getTintedClassIcon(groundClass, iconTint);
      if (tinted) {
        this._withUpright(ctx, ptX, ptY, (c, tx, ty) => {
          const iconSize = radius * 1.48;
          c.drawImage(tinted, tx - iconSize / 2, ty - iconSize / 2, iconSize, iconSize);
        });
      }

      // Draw directional pointer last so it sits cleanly atop the outer rim and never gets occluded
      if (hasHeading) {
        ctx.save();
        ctx.translate(ptX, ptY);
        ctx.rotate(angle);
        ctx.fillStyle = ringColor;
        ctx.strokeStyle = "#090d12";
        ctx.lineWidth = 1.6;
        ctx.lineJoin = "round";
        ctx.beginPath();
        ctx.moveTo(radius + 7.8, 0);
        ctx.lineTo(radius - 0.5, -5.2);
        ctx.lineTo(radius + 1.2, 0);
        ctx.lineTo(radius - 0.5, 5.2);
        ctx.closePath();
        ctx.fill();
        ctx.stroke();
        ctx.restore();
      }
    }

    _drawUnitMarker(ctx, rect, obj, color, isEnemy, now) {
      const interp = obj._interpKey && this._unitRenderStates ? this._unitRenderStates.get(obj._interpKey) : null;
      const ux = interp ? interp.curX : obj.x;
      const uy = interp ? interp.curY : obj.y;
      const pt = this.mapToScreen(ux, uy, rect);
      const rawHasHeading =
        typeof obj.dx === "number" &&
        typeof obj.dy === "number" &&
        (Math.abs(obj.dx) > 1e-4 || Math.abs(obj.dy) > 1e-4);
      const hasHeading = interp ? interp.hasHeading : rawHasHeading;
      const angle = interp && interp.hasHeading
        ? interp.curH
        : rawHasHeading
          ? Math.atan2(obj.dy, obj.dx)
          : -Math.PI / 2;

      const isOwnReconUav = !isEnemy && Boolean(obj.is_own_uav || obj.is_recon_uav);
      if (isOwnReconUav) {
        ctx.save();
        ctx.fillStyle = color || "#facc15";
        ctx.strokeStyle = "#090d12";
        ctx.lineWidth = 1.4;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 4.5, 0, Math.PI * 2);
        ctx.fill();
        ctx.stroke();
        ctx.restore();
        return;
      }

      const isAir =
        String(obj.type || "").toLowerCase() === "aircraft" ||
        /fighter|bomber|assault|heli/i.test(String(obj.icon || ""));

      ctx.save();
      if (isEnemy) {
        const pulse = this._mobilePerfMode ? 0.72 : 0.4 + 0.6 * Math.abs(Math.sin(now * 0.006));
        ctx.strokeStyle = hexToRgba("#ef4444", pulse * 0.65);
        ctx.lineWidth = 1.8;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 13.5, 0, Math.PI * 2);
        ctx.stroke();

        if (obj.scouted || Number(obj.blink) > 0) {
          ctx.strokeStyle = hexToRgba("#facc15", 0.5 + pulse * 0.45);
          ctx.lineWidth = 1.6;
          ctx.beginPath();
          ctx.arc(pt.x, pt.y, 17, 0, Math.PI * 2);
          ctx.stroke();
        }
      }

      if (isAir) {
        ctx.translate(pt.x, pt.y);
        ctx.rotate(angle);
        ctx.fillStyle = color;
        ctx.strokeStyle = "#090d12";
        ctx.lineWidth = 1.4;
        ctx.beginPath();
        ctx.moveTo(8, 0);
        ctx.lineTo(-6, -5.5);
        ctx.lineTo(-3.5, 0);
        ctx.lineTo(-6, 5.5);
        ctx.closePath();
        ctx.fill();
        ctx.stroke();
      } else {
        const gc =
          obj.ground_class ||
          (global.WTVehicleMeta
            ? global.WTVehicleMeta.inferClassFromIcon(obj.icon, "medium_tank")
            : "medium_tank");
        const ringColor = isEnemy ? "#ef4444" : color || "#3b82f6";
        const bg = isEnemy ? "rgba(45, 12, 16, 0.88)" : "rgba(11, 20, 34, 0.88)";
        this._drawTacticalUnitRing(ctx, pt.x, pt.y, 10.0, angle, hasHeading, ringColor, bg, gc, ringColor);
      }
      ctx.restore();
    }

    _drawPlayerTrail(ctx, rect) {
      let totalEdges = 0;
      for (const seg of this.playerTrail) {
        if (seg.length >= 2) totalEdges += seg.length - 1;
      }
      if (totalEdges === 0) return;

      ctx.save();
      ctx.lineCap = "round";
      ctx.lineJoin = "round";
      ctx.lineWidth = 2.4;

      if (this._mobilePerfMode) {
        // Batch into 3 opacity buckets on mobile to avoid 45+ individual stroke() calls
        const buckets = [
          { alpha: "0.24", segs: [] },
          { alpha: "0.48", segs: [] },
          { alpha: "0.72", segs: [] },
        ];
        let edgeIdx = 0;
        for (const seg of this.playerTrail) {
          if (seg.length < 2) continue;
          const pts = seg.map((p) => this.mapToScreen(p[0], p[1], rect));
          for (let i = 1; i < pts.length; i++) {
            edgeIdx += 1;
            const ratio = edgeIdx / totalEdges;
            const bIdx = ratio < 0.34 ? 0 : ratio < 0.68 ? 1 : 2;
            buckets[bIdx].segs.push(pts[i - 1], pts[i]);
          }
        }
        for (const b of buckets) {
          if (b.segs.length === 0) continue;
          ctx.strokeStyle = `rgba(250, 204, 21, ${b.alpha})`;
          ctx.beginPath();
          for (let i = 0; i < b.segs.length; i += 2) {
            ctx.moveTo(b.segs[i].x, b.segs[i].y);
            ctx.lineTo(b.segs[i + 1].x, b.segs[i + 1].y);
          }
          ctx.stroke();
        }
        ctx.restore();
        return;
      }

      let edgeIdx = 0;
      for (const seg of this.playerTrail) {
        if (seg.length < 2) continue;
        const pts = seg.map((p) => this.mapToScreen(p[0], p[1], rect));
        for (let i = 1; i < pts.length; i++) {
          edgeIdx += 1;
          const alpha = (edgeIdx / totalEdges) * 0.72;
          ctx.strokeStyle = `rgba(250, 204, 21, ${alpha.toFixed(2)})`;
          ctx.beginPath();
          ctx.moveTo(pts[i - 1].x, pts[i - 1].y);
          ctx.lineTo(pts[i].x, pts[i].y);
          ctx.stroke();
        }
      }
      ctx.restore();
    }

    _getMapPhysicalMeters() {
      const info = this.mapInfo;
      if (info && Array.isArray(info.map_min) && Array.isArray(info.map_max) && info.map_min.length >= 2 && info.map_max.length >= 2) {
        const w = Math.abs(Number(info.map_max[0]) - Number(info.map_min[0]));
        const h = Math.abs(Number(info.map_max[1]) - Number(info.map_min[1]));
        if (w > 100 && h > 100) return { w, h };
      }
      if (info && Array.isArray(info.grid_size) && info.grid_size.length >= 2) {
        const w = Math.abs(Number(info.grid_size[0]));
        const h = Math.abs(Number(info.grid_size[1]));
        if (w > 100 && h > 100) return { w, h };
      }
      return null;
    }

    _fmtDistKmOrM(meters) {
      if (!Number.isFinite(meters) || meters <= 0) return "";
      if (meters >= 1000) {
        const km = meters / 1000;
        return km >= 10 ? `${Math.round(km)}km` : `${km.toFixed(1)}km`;
      }
      return `${Math.round(meters)}m`;
    }

    _traceSmoothClosedPolygon(ctx, pts) {
      const n = pts.length;
      if (n < 3) return;
      const mid0x = (pts[n - 1].x + pts[0].x) * 0.5;
      const mid0y = (pts[n - 1].y + pts[0].y) * 0.5;
      ctx.beginPath();
      ctx.moveTo(mid0x, mid0y);
      for (let i = 0; i < n; i++) {
        const cur = pts[i];
        const next = pts[(i + 1) % n];
        const mx = (cur.x + next.x) * 0.5;
        const my = (cur.y + next.y) * 0.5;
        ctx.quadraticCurveTo(cur.x, cur.y, mx, my);
      }
      ctx.closePath();
    }

    _getAirEnvelopeOuterPxR(rect) {
      const phys = this._getMapPhysicalMeters();
      if (!phys) return 0;
      const pe = this._airEnvelope && this._airEnvelope.physics_envelope;
      if (pe && Array.isArray(pe.sectors) && pe.sectors.length > 0) {
        let maxM = 0;
        for (const s of pe.sectors) {
          if (s && s.r_max_m > maxM) maxM = s.r_max_m;
        }
        return Math.max((maxM / phys.w) * rect.w, (maxM / phys.h) * rect.h);
      }
      const preset = this._airEnvelope && this._airEnvelope.active_preset;
      const outerM = (preset && Number(preset.outer_radius_m)) || 0;
      if (outerM <= 0) return 0;
      return Math.max((outerM / phys.w) * rect.w, (outerM / phys.h) * rect.h);
    }

    _formatRangeRingLabel(meters) {
      if (!Number.isFinite(meters) || meters <= 0) return "";
      if (meters >= 1000) {
        if (meters % 1000 === 0) return `${meters / 1000}km`;
        if (meters % 100 === 0) return `${(meters / 1000).toFixed(1)}km`;
        return `${(meters / 1000).toFixed(2).replace(/0$/, "")}km`;
      }
      return `${Math.round(meters)}m`;
    }

    _shouldDrawGroundRangeRings(player) {
      if (!this.showGroundRangeRings) return false;
      const st = this._lastState;
      if (!st || st.in_match === false) return false;
      if (st.status && st.status !== "active") return false;
      if (this.airModeActive) return false;

      const lc = st.lifecycle || null;
      const tel = st.telemetry || null;
      const subMode = (lc && lc.sub_mode) || st.sub_mode || this.subMode || "ground";
      if (subMode !== "ground") return false;
      if (this._isPureAirMap()) return false;

      if (this._droneControlActive || this._droneFlightActive) return false;
      if (lc && (lc.is_uav || lc.is_recon_uav)) return false;
      if (tel && (tel.is_uav || tel.is_recon_uav)) return false;
      const engine = global.WTTacticalEngine;
      if (engine && engine.isDroneVehicle && engine.isDroneVehicle(tel ? tel.vehicle_type : "", player)) {
        return false;
      }

      if (!player || typeof player.x !== "number" || typeof player.y !== "number") return false;
      if (!Number.isFinite(player.x) || !Number.isFinite(player.y)) return false;
      if (player.x < 0 || player.x > 1 || player.y < 0 || player.y > 1) return false;

      if (this._playerLifeState !== "alive") return false;
      if (tel && tel.valid === false) return false;
      if (tel && /air|heli|ship|boat|naval/i.test(String(tel.army || ""))) return false;
      if (engine && engine.isAirUnit && engine.isAirUnit(player)) return false;
      const pType = String(player.type || "").toLowerCase();
      if (pType === "aircraft" || pType === "helicopter" || pType === "ship") return false;

      return true;
    }

    computeGroundRangeRings(rect, player) {
      let p = player;
      if (!p) {
        const rawPlayer = this.objects.find((o) => o && o.role === "player");
        if (rawPlayer) {
          p = this._renderPlayer ? { ...rawPlayer, x: this._renderPlayer.x, y: this._renderPlayer.y } : rawPlayer;
        }
      }
      if (!this._shouldDrawGroundRangeRings(p)) return [];
      const phys = this._getMapPhysicalMeters();
      if (!phys) return [];
      const r = rect || this._getMapRect();
      if (!r || !(r.w > 0) || !(r.h > 0)) return [];

      const pt = this.mapToScreen(p.x, p.y, r);
      const rot = this._mapRotation || 0;
      const cxV = (this._width || 0) / 2;
      const cyV = (this._height || 0) / 2;
      const cosR = Math.cos(rot);
      const sinR = Math.sin(rot);
      const toView = (x, y) => {
        if (Math.abs(rot) <= 1e-6) return { x, y };
        const dx = x - cxV;
        const dy = y - cyV;
        return { x: cxV + dx * cosR - dy * sinR, y: cyV + dx * sinR + dy * cosR };
      };

      const ptVis = toView(pt.x, pt.y);
      const viewW = this._width || 0;
      const viewH = this._height || 0;
      let maxCornerDist = 0;
      for (const [kx, ky] of [[0, 0], [viewW, 0], [0, viewH], [viewW, viewH]]) {
        const d = Math.hypot(kx - ptVis.x, ky - ptVis.y);
        if (d > maxCornerDist) maxCornerDist = d;
      }

      const topAngle = -Math.PI / 2 - rot;
      const defaultColors = ["#38bdf8", "#e2e8f0", "#fbbf24"];
      const dashes = [[4, 4], [5, 4], [6, 5]];
      const alpha = clamp(Number(this.groundRangeRingAlpha) || 0.75, 0.15, 1.0);
      const textAlpha = Math.min(1, Math.max(0.55, alpha + 0.18));
      const colors = Array.isArray(this.groundRangeRingColors) ? this.groundRangeRingColors : defaultColors;
      const styles = defaultColors.map((def, i) => {
        const hex = this._normalizeHexColor(colors[i], def);
        return {
          color: hex,
          alpha,
          stroke: this._hexToRgba(hex, alpha),
          text: this._hexToRgba(hex, textAlpha),
          dash: dashes[i],
        };
      });

      const list = Array.isArray(this.groundRangeRingsM) ? this.groundRangeRingsM : [300, 600, 1000];
      const maxViewDim = Math.max(viewW, viewH, 1);
      const acceptedLabels = [];
      const out = [];

      for (let idx = 0; idx < 3; idx++) {
        const meters = Number(list[idx]) || 0;
        if (!(meters > 0)) continue;
        const rNormX = meters / phys.w;
        const rNormY = meters / phys.h;
        const rx = rNormX * r.w;
        const ry = rNormY * r.h;
        const minR = Math.min(rx, ry);
        const maxR = Math.max(rx, ry);

        if (minR < 2 || minR > maxCornerDist + 8) continue;
        if (
          ptVis.x + maxR < -4 ||
          ptVis.x - maxR > viewW + 4 ||
          ptVis.y + maxR < -4 ||
          ptVis.y - maxR > viewH + 4
        ) {
          continue;
        }

        const labelX = pt.x + rx * Math.cos(topAngle);
        const labelY = pt.y + ry * Math.sin(topAngle);
        const vis = toView(labelX, labelY);

        let showLabel =
          minR >= 6 &&
          maxR <= maxViewDim * 1.15 &&
          vis.x >= 14 &&
          vis.x <= viewW - 14 &&
          vis.y >= 10 &&
          vis.y <= viewH - 10;

        if (showLabel) {
          for (const prev of acceptedLabels) {
            if (Math.abs(prev.visY - vis.y) < 10 && Math.abs(prev.visX - vis.x) < 36) {
              showLabel = false;
              break;
            }
          }
        }
        if (showLabel) {
          acceptedLabels.push({ visX: vis.x, visY: vis.y });
        }

        out.push({
          slot: idx,
          meters,
          rNormX,
          rNormY,
          cx: pt.x,
          cy: pt.y,
          rx,
          ry,
          label: this._formatRangeRingLabel(meters),
          labelX,
          labelY,
          visX: vis.x,
          visY: vis.y,
          showLabel,
          style: styles[idx] || styles[0],
        });
      }
      return out;
    }

    _drawGroundRangeRingsLayer(ctx, rect, player) {
      const rings = this.computeGroundRangeRings(rect, player);
      if (!rings.length) return;

      ctx.save();
      ctx.lineWidth = 1.25;
      for (const ring of rings) {
        ctx.strokeStyle = ring.style.stroke;
        ctx.setLineDash(ring.style.dash);
        ctx.beginPath();
        ctx.ellipse(ring.cx, ring.cy, ring.rx, ring.ry, 0, 0, Math.PI * 2);
        ctx.stroke();
      }
      ctx.setLineDash([]);

      for (const ring of rings) {
        if (!ring.showLabel || !ring.label) continue;
        this._withUpright(ctx, ring.labelX, ring.labelY, (c, tx, ty) => {
          c.font = "600 10px 'JetBrains Mono', 'Microsoft YaHei UI', sans-serif";
          c.lineWidth = 2.6;
          c.lineJoin = "round";
          c.strokeStyle = "rgba(9, 13, 18, 0.88)";
          c.fillStyle = ring.style.text;
          c.textAlign = "center";
          c.textBaseline = "bottom";
          c.strokeText(ring.label, tx, ty - 2);
          c.fillText(ring.label, tx, ty - 2);
        });
      }
      ctx.restore();
    }

    _drawAirMissileEnvelopeLayer(ctx, rect, player) {
      if (!this.showAirEnvelopes) return;
      const st = this._lastState;
      if (!st || st.status !== "active" || st.in_match === false) return;
      if (this.subMode !== "air") return;
      if (st.lifecycle && st.lifecycle.is_uav) return;
      if (this._playerLifeState === "waiting_spawn" || this._playerLifeState === "dead") return;
      if (!player || typeof player.x !== "number" || typeof player.y !== "number") return;

      const pt = this.mapToScreen(player.x, player.y, rect);
      const phys = this._getMapPhysicalMeters();
      if (!phys) return;

      const pe = this._airEnvelope && this._airEnvelope.physics_envelope;
      if (pe && Array.isArray(pe.sectors) && pe.sectors.length >= 8) {
        const heading =
          this._renderPlayerHeading !== null && typeof this._renderPlayerHeading === "number"
            ? this._renderPlayerHeading
            : typeof this.lastPlayerHeading === "number"
              ? this.lastPlayerHeading
              : -Math.PI / 2;

        const isThreat = pe.role === "threat";
        const outerPts = [];
        const nezPts = [];
        let headOuterPt = null;
        let maxPx = 0;

        for (const s of pe.sectors) {
          const rad = heading + ((Number(s.angle_deg) || 0) * Math.PI) / 180;
          const cosA = Math.cos(rad);
          const sinA = Math.sin(rad);
          const rMax = Math.max(0, Number(s.r_max_m) || 0);
          const rNez = Math.max(0, Number(s.r_nez_m) || 0);
          const ox = pt.x + ((rMax * cosA) / phys.w) * rect.w;
          const oy = pt.y + ((rMax * sinA) / phys.h) * rect.h;
          const nx = pt.x + ((rNez * cosA) / phys.w) * rect.w;
          const ny = pt.y + ((rNez * sinA) / phys.h) * rect.h;
          const pxLen = Math.hypot(ox - pt.x, oy - pt.y);
          if (pxLen > maxPx) maxPx = pxLen;
          outerPts.push({ x: ox, y: oy });
          nezPts.push({ x: nx, y: ny });
          if (Number(s.angle_deg) === 0) {
            headOuterPt = { x: ox, y: oy, cosA, sinA };
          }
        }

        if (maxPx >= 6) {
          ctx.save();
          // Outer r_max: restrained translucent dashed contour
          ctx.strokeStyle = isThreat ? "rgba(248, 113, 113, 0.56)" : "rgba(56, 189, 248, 0.50)";
          ctx.lineWidth = 1.25;
          ctx.setLineDash([6, 4]);
          this._traceSmoothClosedPolygon(ctx, outerPts);
          ctx.stroke();
          ctx.setLineDash([]);

          // Inner r_nez: crisp solid line + light translucent fill
          ctx.fillStyle = isThreat ? "rgba(239, 68, 68, 0.10)" : "rgba(249, 115, 22, 0.08)";
          ctx.strokeStyle = isThreat ? "rgba(239, 68, 68, 0.84)" : "rgba(249, 115, 22, 0.80)";
          ctx.lineWidth = 1.3;
          this._traceSmoothClosedPolygon(ctx, nezPts);
          ctx.fill();
          ctx.stroke();

          // Label active missile name & head-on range along nose direction
          if (headOuterPt) {
            const prefix = isThreat ? "[敌威胁] " : "";
            const mName = pe.display_name || pe.name_en || pe.missile_id || "";
            const rMaxTxt = this._fmtDistKmOrM(pe.head_on_r_max_m || 0);
            const rNezTxt = this._fmtDistKmOrM(pe.head_on_r_nez_m || 0);
            const tag = `${prefix}${mName} ${rMaxTxt} · NEZ ${rNezTxt}`;
            const lx = headOuterPt.x + headOuterPt.cosA * 10;
            const ly = headOuterPt.y + headOuterPt.sinA * 10;
            this._withUpright(ctx, lx, ly, (c, tx, ty) => {
              c.font = "600 10px 'JetBrains Mono', 'Microsoft YaHei UI', sans-serif";
              c.fillStyle = isThreat ? "rgba(254, 202, 202, 0.92)" : "rgba(186, 230, 253, 0.90)";
              c.textAlign = "center";
              c.textBaseline = "middle";
              c.fillText(tag, tx, ty);
            });
          }
          ctx.restore();
        }
        return;
      }

      // Fallback: original circular dual-ring preset (user custom / BYOK / builtin)
      const preset = this._airEnvelope && this._airEnvelope.active_preset;
      if (!preset) return;
      const innerM = Number(preset.inner_radius_m) || 0;
      const outerM = Number(preset.outer_radius_m) || 0;

      if (outerM > 0) {
        const rx = (outerM / phys.w) * rect.w;
        const ry = (outerM / phys.h) * rect.h;
        if (rx >= 6 && ry >= 6) {
          ctx.save();
          ctx.strokeStyle = "rgba(56, 189, 248, 0.44)";
          ctx.lineWidth = 1.25;
          ctx.beginPath();
          ctx.ellipse(pt.x, pt.y, rx, ry, 0, 0, Math.PI * 2);
          ctx.stroke();

          const outerTag = `${preset.outer_label || preset.name || "中距"} ${this._fmtDistKmOrM(outerM)}`.trim();
          this._withUpright(ctx, pt.x + rx * 0.68, pt.y - ry * 0.72, (c, tx, ty) => {
            c.font = "600 10px 'JetBrains Mono', 'Microsoft YaHei UI', sans-serif";
            c.fillStyle = "rgba(125, 211, 252, 0.88)";
            c.textAlign = "left";
            c.textBaseline = "middle";
            c.fillText(outerTag, tx + 3, ty);
          });
          ctx.restore();
        }
      }

      if (innerM > 0) {
        const rx = (innerM / phys.w) * rect.w;
        const ry = (innerM / phys.h) * rect.h;
        if (rx >= 4 && ry >= 4) {
          ctx.save();
          ctx.strokeStyle = "rgba(249, 115, 22, 0.56)";
          ctx.lineWidth = 1.15;
          ctx.setLineDash([5, 3]);
          ctx.beginPath();
          ctx.ellipse(pt.x, pt.y, rx, ry, 0, 0, Math.PI * 2);
          ctx.stroke();
          ctx.setLineDash([]);

          const innerTag = `${preset.inner_label || "NEZ"} ${this._fmtDistKmOrM(innerM)}`.trim();
          this._withUpright(ctx, pt.x, pt.y + ry + 9, (c, tx, ty) => {
            c.font = "600 9.5px 'JetBrains Mono', 'Microsoft YaHei UI', sans-serif";
            c.fillStyle = "rgba(253, 186, 116, 0.9)";
            c.textAlign = "center";
            c.textBaseline = "middle";
            c.fillText(innerTag, tx, ty);
          });
          ctx.restore();
        }
      }
    }

    // Decoupled persistent bombing-zone icon layer: always renders all enemy bombing zones
    // regardless of manual targets or in-game bombing markers.
    _drawBombingZonesLayer(ctx, rect, now) {
      if (this._mapImgLoading || !Array.isArray(this.objects) || this.objects.length === 0) return;
      const bg = this._bombingGuidance;
      const activeAutoX = bg && bg.enabled && bg.target_source === "auto_base" && typeof bg.target_x === "number" ? bg.target_x : null;
      const activeAutoY = bg && bg.enabled && bg.target_source === "auto_base" && typeof bg.target_y === "number" ? bg.target_y : null;

      ctx.save();
      for (const o of this.objects) {
        if (!o || typeof o.x !== "number" || typeof o.y !== "number") continue;
        const tLow = String(o.type || "").toLowerCase();
        const iLow = String(o.icon || "").toLowerCase();
        if (tLow !== "bombing_point" && !iLow.includes("bombing")) continue;

        // Skip clearly friendly (blue) defending points unless hostile
        const col = Array.isArray(o["color[]"]) ? o["color[]"] : null;
        const isFriendly = col && col.length >= 3 && col[2] > col[0] + 35 && tLow === "defending_point";
        const sp = this.mapToScreen(o.x, o.y, rect);
        if (sp.x < -32 || sp.x > rect.w + 32 || sp.y < -32 || sp.y > rect.h + 32) continue;

        const isActiveAuto =
          activeAutoX !== null && activeAutoY !== null && Math.hypot(o.x - activeAutoX, o.y - activeAutoY) < 0.015;
        const baseColor = isFriendly ? "#60a5fa" : "#f87171";

        ctx.fillStyle = "rgba(15, 23, 42, 0.82)";
        ctx.strokeStyle = baseColor;
        ctx.lineWidth = isActiveAuto ? 2.1 : 1.5;
        ctx.beginPath();
        ctx.moveTo(sp.x, sp.y - 6);
        ctx.lineTo(sp.x + 6, sp.y);
        ctx.lineTo(sp.x, sp.y + 6);
        ctx.lineTo(sp.x - 6, sp.y);
        ctx.closePath();
        ctx.fill();
        ctx.stroke();

        // Crosshair ticks inside bombing zone icon
        ctx.beginPath();
        ctx.moveTo(sp.x - 3, sp.y);
        ctx.lineTo(sp.x + 3, sp.y);
        ctx.moveTo(sp.x, sp.y - 3);
        ctx.lineTo(sp.x, sp.y + 3);
        ctx.stroke();

        if (isActiveAuto) {
          const pulse = 10 + 1.5 * Math.sin(now / 220);
          ctx.strokeStyle = "rgba(248, 113, 113, 0.72)";
          ctx.lineWidth = 1.4;
          ctx.strokeRect(sp.x - pulse, sp.y - pulse, pulse * 2, pulse * 2);
        } else {
          this._drawPillLabel(ctx, sp.x, sp.y, isFriendly ? "友方战区" : "战区", baseColor, -12);
        }
      }
      ctx.restore();
    }

    _drawActiveBombImpactsLayer(ctx, rect, now) {
      if (this._mapImgLoading || !Array.isArray(this._activeBombs) || this._activeBombs.length === 0) return;
      ctx.save();
      for (const d of this._activeBombs) {
        if (!d || typeof d.impact_x !== "number" || typeof d.impact_y !== "number") continue;
        const sp = this.mapToScreen(d.impact_x, d.impact_y, rect);
        if (sp.x < -40 || sp.x > rect.w + 40 || sp.y < -40 || sp.y > rect.h + 40) continue;

        const total = Math.max(0.5, Number(d.total_flight_sec || 1) + Number(d.fuze_delay_sec || 0));
        const rem = Math.max(0, Number(d.remain_detonate_sec ?? d.remain_impact_sec ?? 0));
        const frac = Math.min(1, Math.max(0, rem / total));

        if (d.just_detonated) {
          const flash = 0.5 + 0.5 * Math.sin(now / 65);
          const rFlash = 11 + 8 * (1 - flash);
          ctx.strokeStyle = `rgba(251, 191, 36, ${(0.35 + 0.55 * flash).toFixed(2)})`;
          ctx.lineWidth = 2.2;
          ctx.beginPath();
          ctx.arc(sp.x, sp.y, rFlash, 0, Math.PI * 2);
          ctx.stroke();
          this._drawPillLabel(ctx, sp.x, sp.y, "起爆!", "#fde047", 14);
        } else {
          const rRing = 5 + 15 * frac;
          ctx.strokeStyle = "rgba(250, 204, 21, 0.52)";
          ctx.fillStyle = "rgba(250, 204, 21, 0.10)";
          ctx.lineWidth = 1.4;
          ctx.beginPath();
          ctx.arc(sp.x, sp.y, rRing, 0, Math.PI * 2);
          ctx.fill();
          ctx.stroke();
          const tag = d.fuze_delay_sec > 0 ? `爆 ${rem.toFixed(1)}s` : `落 ${rem.toFixed(1)}s`;
          this._drawPillLabel(ctx, sp.x, sp.y, tag, "#fde68a", 14);
        }
      }
      ctx.restore();
    }

    _drawBombingGuidanceLayer(ctx, rect, player, now) {
      const bg = this._bombingGuidance;
      if (!bg || !bg.enabled || !bg.valid || this.subMode !== "air" || this._mapImgLoading) return;
      if (!player || typeof player.x !== "number" || typeof player.y !== "number") return;

      const pSp = this.mapToScreen(player.x, player.y, rect);
      const hasCcip = typeof bg.ccip_x === "number" && typeof bg.ccip_y === "number";
      const hasTarget = typeof bg.target_x === "number" && typeof bg.target_y === "number";
      const hasRelease = typeof bg.release_x === "number" && typeof bg.release_y === "number";

      ctx.save();
      let cSp = null;
      const showCcip = hasCcip && (!hasTarget || bg.target_aligned !== false);
      if (showCcip) {
        const candSp = this.mapToScreen(bg.ccip_x, bg.ccip_y, rect);
        const inCanvas =
          candSp.x >= rect.x - 40 &&
          candSp.x <= rect.x + rect.w + 40 &&
          candSp.y >= rect.y - 40 &&
          candSp.y <= rect.y + rect.h + 40;
        if (hasTarget || inCanvas) {
          cSp = candSp;
          const dropColor = bg.in_release_window ? "#4ade80" : "#38bdf8";

          ctx.strokeStyle = bg.in_release_window ? "rgba(74, 222, 128, 0.82)" : "rgba(56, 189, 248, 0.65)";
          ctx.lineWidth = 1.6;
          ctx.setLineDash([6, 4]);
          ctx.beginPath();
          ctx.moveTo(pSp.x, pSp.y);
          ctx.lineTo(cSp.x, cSp.y);
          ctx.stroke();
          ctx.setLineDash([]);

          const rCross = 7;
          ctx.strokeStyle = dropColor;
          ctx.lineWidth = 2;
          ctx.beginPath();
          ctx.arc(cSp.x, cSp.y, rCross, 0, Math.PI * 2);
          ctx.moveTo(cSp.x - rCross - 4, cSp.y);
          ctx.lineTo(cSp.x + rCross + 4, cSp.y);
          ctx.moveTo(cSp.x, cSp.y - rCross - 4);
          ctx.lineTo(cSp.x, cSp.y + rCross + 4);
          ctx.stroke();

          const rLabel = typeof bg.drop_range_m === "number" ? `CCIP 落点 ${Math.round(bg.drop_range_m)}m` : "CCIP 落点";
          this._drawPillLabel(ctx, cSp.x, cSp.y, rLabel, dropColor, 20);
        }
      }

      if (hasTarget) {
        const tSp = this.mapToScreen(bg.target_x, bg.target_y, rect);
        const isManual = bg.target_source === "manual";
        const isInGame = bg.target_source === "ingame_marker";
        const blocked = bg.dive_too_steep || bg.lateral_zone === "red";
        const ringColor = blocked
          ? "rgba(239, 68, 68, 0.90)"
          : bg.in_release_window
            ? "rgba(74, 222, 128, 0.92)"
            : isManual
              ? "rgba(251, 191, 36, 0.78)"
              : isInGame
                ? "rgba(251, 146, 60, 0.86)"
                : "rgba(248, 113, 113, 0.78)";

        const ringRangeM =
          typeof bg.release_range_m === "number" && bg.release_range_m > 0
            ? bg.release_range_m
            : bg.drop_range_m;

        const phys = this._getMapPhysicalMeters();
        if (phys && ringRangeM > 0) {
          const rx = (ringRangeM / phys.w) * rect.w;
          const ry = (ringRangeM / phys.h) * rect.h;
          if (rx >= 4 || ry >= 4) {
            const pulse = !blocked && bg.in_release_window ? 1 + 0.04 * Math.sin(now / 120) : 1;
            ctx.strokeStyle = ringColor;
            ctx.lineWidth = !blocked && bg.in_release_window ? 2.2 : 1.5;
            ctx.setLineDash([7, 5]);
            ctx.beginPath();
            ctx.ellipse(tSp.x, tSp.y, rx * pulse, ry * pulse, 0, 0, Math.PI * 2);
            ctx.stroke();
            ctx.setLineDash([]);
          }
        }

        if (hasRelease && bg.target_aligned !== false) {
          const rSp = this.mapToScreen(bg.release_x, bg.release_y, rect);
          ctx.fillStyle = "rgba(15, 23, 42, 0.92)";
          ctx.strokeStyle = bg.in_release_window ? "#4ade80" : "#fbbf24";
          ctx.lineWidth = 1.9;
          ctx.beginPath();
          ctx.moveTo(rSp.x, rSp.y - 6);
          ctx.lineTo(rSp.x + 6, rSp.y);
          ctx.lineTo(rSp.x, rSp.y + 6);
          ctx.lineTo(rSp.x - 6, rSp.y);
          ctx.closePath();
          ctx.fill();
          ctx.stroke();

          const closeToCcip = cSp && Math.hypot(rSp.x - cSp.x, rSp.y - cSp.y) < 44;
          const relOffsetY = closeToCcip ? -18 : -16;
          const distRelText =
            bg.in_release_window
              ? "投弹点 DROP!"
              : typeof bg.dist_to_release_m === "number" && bg.dist_to_release_m >= 0
                ? `投弹点 距${this._fmtDistKmOrM(bg.dist_to_release_m)}`
                : "投弹点";
          this._drawPillLabel(ctx, rSp.x, rSp.y, distRelText, bg.in_release_window ? "#4ade80" : "#fbbf24", relOffsetY);
        }

        const markerColor = isManual ? "#fbbf24" : isInGame ? "#fb923c" : "#f87171";
        ctx.fillStyle = "rgba(15, 23, 42, 0.88)";
        ctx.strokeStyle = markerColor;
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.moveTo(tSp.x, tSp.y - 7);
        ctx.lineTo(tSp.x + 7, tSp.y);
        ctx.lineTo(tSp.x, tSp.y + 7);
        ctx.lineTo(tSp.x - 7, tSp.y);
        ctx.closePath();
        ctx.fill();
        ctx.stroke();

        const baseName =
          bg.target_name ||
          (isManual ? "轰炸目标·手动标点" : isInGame ? "轰炸目标·游戏标点" : "轰炸目标·敌方基地");
        const distPart =
          typeof bg.dist_to_target_m === "number" && Number.isFinite(bg.dist_to_target_m)
            ? ` ${this._fmtDistKmOrM(bg.dist_to_target_m)}`
            : "";
        this._drawPillLabel(ctx, tSp.x, tSp.y, `${baseName}${distPart}`, isManual ? "#fbbf24" : isInGame ? "#fdba74" : "#fca5a5", -20);
      }
      ctx.restore();
    }

    _drawAirCombatTacticalLayer(ctx, rect, player) {
      if (!this.showNotchGuides) return;
      const st = this._lastState;
      if (!st || st.status !== "active" || st.in_match === false) return;
      if (this.subMode !== "air") return;
      if (st.lifecycle && st.lifecycle.is_uav) return;
      if (this._playerLifeState === "waiting_spawn" || this._playerLifeState === "dead") return;
      if (!player || typeof player.x !== "number" || typeof player.y !== "number") return;

      const pt = this.mapToScreen(player.x, player.y, rect);
      const outerPxR = this._getAirEnvelopeOuterPxR(rect);

      // 3-9 O'Clock Notch Guides (perpendicular to player heading)
      if (this.showNotchGuides) {
        const heading = typeof this.lastPlayerHeading === "number" ? this.lastPlayerHeading : -Math.PI / 2;
        const notchLen = clamp(
          outerPxR > 24 ? Math.max(outerPxR * 1.12, 90) : Math.min(rect.w, rect.h) * 0.24,
          75,
          380
        );
        const angleRight = heading + Math.PI / 2;
        const angleLeft = heading - Math.PI / 2;
        const rx = pt.x + Math.cos(angleRight) * notchLen;
        const ry = pt.y + Math.sin(angleRight) * notchLen;
        const lx = pt.x + Math.cos(angleLeft) * notchLen;
        const ly = pt.y + Math.sin(angleLeft) * notchLen;

        ctx.save();
        ctx.strokeStyle = "rgba(167, 243, 208, 0.50)";
        ctx.lineWidth = 1.15;
        ctx.setLineDash([6, 5]);
        ctx.beginPath();
        ctx.moveTo(lx, ly);
        ctx.lineTo(rx, ry);
        ctx.stroke();
        ctx.setLineDash([]);

        this._withUpright(ctx, rx + Math.cos(angleRight) * 10, ry + Math.sin(angleRight) * 10, (c, tx, ty) => {
          c.font = "700 9.5px 'JetBrains Mono', 'Microsoft YaHei UI', sans-serif";
          c.fillStyle = "rgba(167, 243, 208, 0.85)";
          c.textAlign = "center";
          c.textBaseline = "middle";
          c.fillText("3点", tx, ty);
        });
        this._withUpright(ctx, lx + Math.cos(angleLeft) * 10, ly + Math.sin(angleLeft) * 10, (c, tx, ty) => {
          c.font = "700 9.5px 'JetBrains Mono', 'Microsoft YaHei UI', sans-serif";
          c.fillStyle = "rgba(167, 243, 208, 0.85)";
          c.textAlign = "center";
          c.textBaseline = "middle";
          c.fillText("9点", tx, ty);
        });
        ctx.restore();
      }
    }

    _drawPlayerMarker(ctx, rect, player) {
      const pt = this.mapToScreen(player.x, player.y, rect);
      const angle = this._renderPlayerHeading !== null ? this._renderPlayerHeading : this.lastPlayerHeading;

      ctx.save();
      ctx.translate(pt.x, pt.y);
      ctx.rotate(angle);

      // Subtle vision cone
      if (this._mobilePerfMode) {
        ctx.fillStyle = "rgba(250, 204, 21, 0.14)";
      } else {
        const grad = ctx.createRadialGradient(0, 0, 4, 0, 0, 48);
        grad.addColorStop(0, "rgba(250, 204, 21, 0.24)");
        grad.addColorStop(1, "rgba(250, 204, 21, 0)");
        ctx.fillStyle = grad;
      }
      ctx.beginPath();
      ctx.moveTo(0, 0);
      ctx.arc(0, 0, 48, -0.38, 0.38);
      ctx.closePath();
      ctx.fill();
      ctx.restore();

      const isPlayerAir =
        this.airModeActive || (global.WTTacticalEngine && global.WTTacticalEngine.isAirUnit(player));
      if (isPlayerAir) {
        ctx.save();
        ctx.translate(pt.x, pt.y);
        ctx.rotate(angle);
        ctx.fillStyle = "#facc15";
        ctx.strokeStyle = "#090d12";
        ctx.lineWidth = 1.6;
        ctx.beginPath();
        ctx.moveTo(10, 0);
        ctx.lineTo(-7, -6.5);
        ctx.lineTo(-4, 0);
        ctx.lineTo(-7, 6.5);
        ctx.closePath();
        ctx.fill();
        ctx.stroke();
        ctx.restore();
      } else {
        const gc = (this._playerMeta && this._playerMeta.groundClass) || "medium_tank";
        this._drawTacticalUnitRing(
          ctx,
          pt.x,
          pt.y,
          12.0,
          angle,
          true,
          "#facc15",
          "rgba(20, 18, 10, 0.92)",
          gc,
          "#fde047"
        );
      }

      if (this._playerMeta && this._playerMeta.shortName) {
        this._drawPillLabel(ctx, pt.x, pt.y, this._playerMeta.shortName, "#facc15", 22);
      }
    }

    _drawSelfWreck(ctx, rect, wk, wallNow) {
      if (!wk || typeof wk.x !== "number" || typeof wk.y !== "number" || wk.x < 0 || wk.x > 1 || wk.y < 0 || wk.y > 1) {
        return;
      }
      const pt = this.mapToScreen(wk.x, wk.y, rect);
      const ageMs = typeof wk.ts === "number" && wallNow ? Math.max(0, wallNow - wk.ts) : 99999;

      ctx.save();
      // Brief 8s post-death pulse ring so the player spots where they died immediately
      if (ageMs < 8000) {
        const phase = (ageMs % 1600) / 1600;
        const pulseR = 11 + phase * 14;
        const pulseAlpha = Math.max(0, 0.72 * (1 - phase));
        ctx.strokeStyle = `rgba(255, 255, 255, ${pulseAlpha.toFixed(3)})`;
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, pulseR, 0, Math.PI * 2);
        ctx.stroke();
      }

      // Drop shadow for crisp separation above danger zones & map tiles (skip blur in overlay/mobile perf mode)
      if (!this.overlayMode && !this._mobilePerfMode) {
        ctx.shadowColor = "rgba(0, 0, 0, 0.85)";
        ctx.shadowBlur = 6;
      }

      // White-bordered dark crimson/charcoal badge
      ctx.fillStyle = "#7f1d1d";
      ctx.strokeStyle = "#ffffff";
      ctx.lineWidth = 2.2;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 10, 0, Math.PI * 2);
      ctx.fill();
      ctx.stroke();

      ctx.shadowBlur = 0;
      ctx.fillStyle = "#262020";
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 7.2, 0, Math.PI * 2);
      ctx.fill();

      // Bold white + crimson cross
      ctx.strokeStyle = "#fecaca";
      ctx.lineWidth = 2.4;
      ctx.lineCap = "round";
      ctx.beginPath();
      ctx.moveTo(pt.x - 4.4, pt.y - 4.4);
      ctx.lineTo(pt.x + 4.4, pt.y + 4.4);
      ctx.moveTo(pt.x + 4.4, pt.y - 4.4);
      ctx.lineTo(pt.x - 4.4, pt.y + 4.4);
      ctx.stroke();
      ctx.restore();

      const lbl = `#${wk.seq} 阵亡${wk.model ? " · " + wk.model : ""}`;
      this._drawPillLabel(ctx, pt.x, pt.y, lbl, "#fecaca", -21);
    }

    _getDangerOffscreenCanvas(wallNow) {
      if (!Array.isArray(this._dangerZones) || this._dangerZones.length === 0) return null;
      const fadeFn = global.WTTacticalEngine && global.WTTacticalEngine.computeDangerFade;
      const bucket = Math.floor(wallNow / 1500);
      const size = this._mobilePerfMode ? 512 : 768;
      const key = `${this._dangerVersion}|${this.dangerZoneMode}|${this.wreckDangerRadiusM}|${this._dangerZones.length}|${bucket}|${size}`;
      if (this._dangerCacheCanvas && this._dangerCacheKey === key) {
        return this._dangerCacheCanvas;
      }
      if (!this._dangerCacheCanvas) {
        this._dangerCacheCanvas = document.createElement("canvas");
      }
      this._dangerCacheCanvas.width = size;
      this._dangerCacheCanvas.height = size;
      const dctx = this._dangerCacheCanvas.getContext("2d");
      dctx.clearRect(0, 0, size, size);

      for (const dz of this._dangerZones) {
        const fade =
          typeof fadeFn === "function" && typeof dz.latestTs === "number"
            ? fadeFn(wallNow - dz.latestTs, dz.ttlMs || this.dangerZoneTtlMs)
            : typeof dz.alpha === "number"
              ? dz.alpha
              : 1;
        if (fade <= 0.01) continue;

        if ((dz.mode === "intersect" || dz.mode === "overlap") && Array.isArray(dz.pairs) && dz.pairs.length > 0) {
          const strokeAlpha = Math.min(0.95, 0.92 * fade);
          if (Array.isArray(dz.hull) && dz.hull.length >= 3) {
            const hPts = dz.hull.map((p) => ({ x: p[0] * size, y: p[1] * size }));
            dctx.save();
            dctx.fillStyle = `rgba(250, 204, 21, ${(0.22 * fade).toFixed(3)})`;
            dctx.strokeStyle = `rgba(250, 204, 21, ${strokeAlpha.toFixed(3)})`;
            dctx.lineWidth = 2.0;
            if (!this._mobilePerfMode) dctx.setLineDash([7, 4]);
            dctx.beginPath();
            const n = hPts.length;
            dctx.moveTo((hPts[n - 1].x + hPts[0].x) * 0.5, (hPts[n - 1].y + hPts[0].y) * 0.5);
            for (let i = 0; i < n; i++) {
              const cur = hPts[i];
              const next = hPts[(i + 1) % n];
              dctx.quadraticCurveTo(cur.x, cur.y, (cur.x + next.x) * 0.5, (cur.y + next.y) * 0.5);
            }
            dctx.closePath();
            dctx.fill();
            dctx.stroke();
            dctx.restore();
          } else {
            dctx.save();
            dctx.fillStyle = `rgba(250, 204, 21, ${(0.23 * fade).toFixed(3)})`;
            dctx.strokeStyle = `rgba(250, 204, 21, ${strokeAlpha.toFixed(3)})`;
            dctx.lineWidth = 2;
            if (!this._mobilePerfMode) dctx.setLineDash([6, 4]);
            for (const pr of dz.pairs) {
              const x1 = pr.x1 * size, y1 = pr.y1 * size;
              const x2 = pr.x2 * size, y2 = pr.y2 * size;
              const rPx = Math.max(8, pr.rNorm * size);
              const d = Math.hypot(x2 - x1, y2 - y1);
              if (d >= rPx * 1.995) continue;
              dctx.beginPath();
              if (d <= 1) {
                dctx.arc(x1, y1, rPx, 0, Math.PI * 2);
              } else {
                const theta = Math.atan2(y2 - y1, x2 - x1);
                const halfAngle = Math.acos(clamp(d / (2 * rPx), -1, 1));
                dctx.arc(x1, y1, rPx, theta - halfAngle, theta + halfAngle);
                dctx.arc(x2, y2, rPx, theta + Math.PI - halfAngle, theta + Math.PI + halfAngle);
                dctx.closePath();
              }
              dctx.fill();
              dctx.stroke();
            }
            dctx.restore();
          }
        } else {
          const rPx = Math.max(10, dz.radiusNorm * size);
          dctx.save();
          dctx.fillStyle = `rgba(250, 204, 21, ${(0.19 * fade).toFixed(3)})`;
          dctx.strokeStyle = `rgba(250, 204, 21, ${(0.95 * fade).toFixed(3)})`;
          dctx.lineWidth = 2;
          dctx.setLineDash([6, 4]);
          dctx.beginPath();
          dctx.arc(dz.x * size, dz.y * size, rPx, 0, Math.PI * 2);
          dctx.fill();
          dctx.stroke();
          dctx.restore();
        }
      }
      this._dangerCacheKey = key;
      return this._dangerCacheCanvas;
    }

    _drawDangerZones(ctx, rect, now) {
      const wallNow = Date.now();
      const off = this._getDangerOffscreenCanvas(wallNow);
      if (off) {
        ctx.drawImage(off, rect.x, rect.y, rect.w, rect.h);
      }
      const fadeFn = global.WTTacticalEngine && global.WTTacticalEngine.computeDangerFade;
      for (const dz of this._dangerZones) {
        const fade =
          typeof fadeFn === "function" && typeof dz.latestTs === "number"
            ? fadeFn(wallNow - dz.latestTs, dz.ttlMs || this.dangerZoneTtlMs)
            : typeof dz.alpha === "number"
              ? dz.alpha
              : 1;
        if (fade <= 0.01) continue;

        if ((dz.mode === "intersect" || dz.mode === "overlap") && Array.isArray(dz.pairs) && dz.pairs.length > 0) {
          if (Array.isArray(dz.hull) && dz.hull.length >= 3) {
            let sumX = 0;
            let minY = Infinity;
            for (const p of dz.hull) {
              const hp = this.mapToScreen(p[0], p[1], rect);
              sumX += hp.x;
              if (hp.y < minY) minY = hp.y;
            }
            ctx.save();
            ctx.globalAlpha = clamp(fade, 0.15, 1);
            this._drawPillLabel(ctx, sumX / dz.hull.length, minY, `高危交集区 ×${dz.count}`, "#facc15", -14);
            ctx.restore();
          } else {
            const pt = this.mapToScreen(dz.x, dz.y, rect);
            const lblOffset = -Math.max(16, dz.radiusNorm * rect.w * 0.65) - 10;
            ctx.save();
            ctx.globalAlpha = clamp(fade, 0.15, 1);
            this._drawPillLabel(ctx, pt.x, pt.y, `高危交集区 ×${dz.count}`, "#facc15", lblOffset);
            ctx.restore();
          }
        } else {
          const pt = this.mapToScreen(dz.x, dz.y, rect);
          const rPx = Math.max(16, dz.radiusNorm * rect.w);
          ctx.save();
          ctx.globalAlpha = clamp(fade, 0.15, 1);
          this._drawPillLabel(ctx, pt.x, pt.y, `高危交火区 ×${dz.count}`, "#facc15", -rPx - 10);
          ctx.restore();
        }
      }
    }

    _drawFrontline(ctx, rect, now) {
      const sampled = global.WTTacticalEngine
        ? this._sampleCurveCached(this._frontlinePoints, 12)
        : this._frontlinePoints;
      if (!sampled || sampled.length < 2) return;
      const pts = sampled.map((p) => this.mapToScreen(p[0], p[1], rect));
      const pulse = this._mobilePerfMode ? 0.5 : 0.5 + 0.5 * Math.sin(now * 0.003);

      ctx.save();
      ctx.lineCap = "round";
      ctx.lineJoin = "round";

      ctx.strokeStyle = `rgba(251, 146, 60, ${(0.18 + pulse * 0.08).toFixed(2)})`;
      ctx.lineWidth = this._mobilePerfMode ? 11 : 14;
      ctx.beginPath();
      pts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
      ctx.stroke();

      ctx.strokeStyle = "rgba(251, 146, 60, 0.85)";
      ctx.lineWidth = 2.2;
      ctx.setLineDash(this._mobilePerfMode ? [12, 8] : [9, 6]);
      ctx.beginPath();
      pts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
      ctx.stroke();
      ctx.restore();
    }

    _pickAirThreatLabelAnchor(centerPts, rect, playerPt) {
      const toVisual = (pt) => {
        if (!this._mapRotation) return { x: pt.x, y: pt.y };
        const cx = this._width / 2;
        const cy = this._height / 2;
        const dx = pt.x - cx;
        const dy = pt.y - cy;
        const cos = Math.cos(this._mapRotation);
        const sin = Math.sin(this._mapRotation);
        return { x: cx + dx * cos - dy * sin, y: cy + dx * sin + dy * cos };
      };

      const padX = Math.min(64, rect.w * 0.16);
      const padY = Math.min(26, rect.h * 0.1);
      const minVX = rect.x + padX;
      const maxVX = rect.x + rect.w - padX;
      const minVY = rect.y + padY;
      const maxVY = rect.y + rect.h - padY;
      const targetTopY = rect.y + rect.h * 0.25;
      const centerX = rect.x + rect.w * 0.5;
      const avoidR = 96;
      const vPlayer = playerPt ? toVisual(playerPt) : null;

      const visualPts = centerPts.map((p) => toVisual(p));
      const inBox = visualPts.filter((v) => v.x >= minVX && v.x <= maxVX && v.y >= minVY && v.y <= maxVY);
      const candidates = inBox.length > 0 ? inBox : visualPts;

      let bestV = candidates[0] || { x: rect.x + rect.w * 0.25, y: targetTopY };
      let bestCost = Infinity;
      for (const v of candidates) {
        let cost = Math.abs(v.y - targetTopY);
        // Gentle bias away from exact horizontal center if curve is nearly flat
        const centerDist = Math.abs(v.x - centerX);
        if (centerDist < rect.w * 0.12) {
          cost += (rect.w * 0.12 - centerDist) * 0.35;
        }
        if (vPlayer) {
          const distP = Math.hypot(v.x - vPlayer.x, v.y - vPlayer.y);
          if (distP < avoidR) {
            cost += 600 + (avoidR - distP) * 14;
          }
        }
        if (cost < bestCost) {
          bestCost = cost;
          bestV = v;
        }
      }

      let outVx = clamp(bestV.x, minVX, maxVX);
      let outVy = clamp(bestV.y, minVY, maxVY);
      if (vPlayer) {
        const dx = outVx - vPlayer.x;
        const dy = outVy - vPlayer.y;
        const d = Math.hypot(dx, dy);
        if (d < avoidR) {
          const ux = d > 1e-4 ? dx / d : 0;
          const uy = d > 1e-4 ? dy / d : -1;
          outVx = clamp(vPlayer.x + ux * avoidR, minVX, maxVX);
          outVy = clamp(vPlayer.y + uy * avoidR, minVY, maxVY);
          if (Math.hypot(outVx - vPlayer.x, outVy - vPlayer.y) < avoidR * 0.85) {
            const altY = vPlayer.y > rect.y + rect.h * 0.35 ? targetTopY : rect.y + rect.h * 0.16;
            outVy = clamp(altY, minVY, maxVY);
          }
        }
      }

      return this._unrotateScreen(outVx, outVy);
    }

    _drawAirThreatBand(ctx, rect, now) {
      const band = this._airThreatBand;
      if (!band) return;
      const rawNear = Array.isArray(band.nearCurve) && band.nearCurve.length >= 2 ? band.nearCurve : band.nearLine;
      const rawFar = Array.isArray(band.farCurve) && band.farCurve.length >= 2 ? band.farCurve : band.farLine;
      const rawCenter =
        Array.isArray(band.centerCurve) && band.centerCurve.length >= 2
          ? band.centerCurve
          : Array.isArray(band.centerPoint)
            ? [band.centerPoint]
            : null;
      if (!Array.isArray(rawNear) || rawNear.length < 2 || !Array.isArray(rawFar) || rawFar.length < 2) return;

      const sampledNear =
        global.WTTacticalEngine && rawNear.length > 2 ? this._sampleCurveCached(rawNear, 6) : rawNear;
      const sampledFar =
        global.WTTacticalEngine && rawFar.length > 2 ? this._sampleCurveCached(rawFar, 6) : rawFar;
      const nearPts = sampledNear.map((p) => this.mapToScreen(p[0], p[1], rect));
      const farPts = sampledFar.map((p) => this.mapToScreen(p[0], p[1], rect));
      const centerPts = rawCenter
        ? rawCenter.map((p) => this.mapToScreen(p[0], p[1], rect))
        : nearPts.map((np, i) => {
            const fp = farPts[Math.min(i, farPts.length - 1)] || np;
            return { x: (np.x + fp.x) * 0.5, y: (np.y + fp.y) * 0.5 };
          });

      const pulse = this._mobilePerfMode ? 0.5 : 0.5 + 0.5 * Math.sin(now * 0.0035);

      ctx.save();
      ctx.lineCap = "round";
      ctx.lineJoin = "round";

      // Translucent amber hazard corridor between the two yellow curves
      ctx.fillStyle = band.engaged
        ? `rgba(250, 204, 21, ${(0.1 + pulse * 0.04).toFixed(3)})`
        : "rgba(250, 204, 21, 0.075)";
      ctx.beginPath();
      nearPts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
      for (let i = farPts.length - 1; i >= 0; i--) {
        ctx.lineTo(farPts[i].x, farPts[i].y);
      }
      ctx.closePath();
      ctx.fill();

      const drawYellowCurve = (pts) => {
        ctx.strokeStyle = "rgba(250, 204, 21, 0.22)";
        ctx.lineWidth = this._mobilePerfMode ? 4 : 5.5;
        ctx.setLineDash([]);
        ctx.beginPath();
        pts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
        ctx.stroke();

        ctx.strokeStyle = band.engaged ? "rgba(250, 204, 21, 0.94)" : "rgba(250, 204, 21, 0.78)";
        ctx.lineWidth = 2;
        ctx.setLineDash(band.engaged ? [14, 5] : [9, 6]);
        ctx.beginPath();
        pts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
        ctx.stroke();
      };

      drawYellowCurve(nearPts);
      drawYellowCurve(farPts);
      ctx.setLineDash([]);
      ctx.restore();

      const playerObj = Array.isArray(this.objects) ? this.objects.find((o) => o && o.role === "player") : null;
      const playerPt =
        playerObj && typeof playerObj.x === "number" && typeof playerObj.y === "number"
          ? this.mapToScreen(playerObj.x, playerObj.y, rect)
          : null;
      const anchor = this._pickAirThreatLabelAnchor(centerPts, rect, playerPt);
      const offTxt = band.offsetPct !== 0 ? ` ${band.offsetPct > 0 ? "+" : ""}${band.offsetPct}%` : "";
      this._drawPillLabel(ctx, anchor.x, anchor.y, `${band.modeLabel}${offTxt}`, "#facc15", 0);
    }

    _drawWaypoint(ctx, rect, wp, player, now) {
      const pt = this.mapToScreen(wp.x, wp.y, rect);

      // Dashed vector line from player to temporary waypoint (skip if rangefinder already draws it)
      if (player && (!this.lockedTarget || this.lockedTarget.kind !== "waypoint")) {
        const pPt = this.mapToScreen(player.x, player.y, rect);
        ctx.save();
        ctx.strokeStyle = "rgba(245, 158, 11, 0.72)";
        ctx.lineWidth = 1.8;
        ctx.setLineDash([6, 5]);
        ctx.beginPath();
        ctx.moveTo(pPt.x, pPt.y);
        ctx.lineTo(pt.x, pt.y);
        ctx.stroke();
        ctx.restore();
      }

      const pulse = this._mobilePerfMode ? 0.65 : 0.5 + 0.5 * Math.sin(now * 0.008);
      ctx.save();
      // Outer pulsing ring
      ctx.strokeStyle = hexToRgba("#f59e0b", 0.45 + pulse * 0.5);
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 13 + pulse * 5, 0, Math.PI * 2);
      ctx.stroke();

      // Inner target crosshair
      ctx.strokeStyle = "#fde047";
      ctx.lineWidth = 1.8;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 6, 0, Math.PI * 2);
      ctx.moveTo(pt.x - 10, pt.y);
      ctx.lineTo(pt.x + 10, pt.y);
      ctx.moveTo(pt.x, pt.y - 10);
      ctx.lineTo(pt.x, pt.y + 10);
      ctx.stroke();
      ctx.restore();

      const dist = this.getWaypointDistanceMeters();
      const label = dist !== null ? `路标 ${dist}m` : "临时路标";
      this._drawPillLabel(ctx, pt.x, pt.y, label, "#f59e0b", -24);
    }

    _drawTargetRangefinder(ctx, rect, target, player, now) {
      const tPt = this.mapToScreen(target.x, target.y, rect);
      const accent = target.kind === "enemy" ? "#ef4444" : target.color || "#38bdf8";
      const pulse = this._mobilePerfMode ? 0.65 : 0.5 + 0.5 * Math.sin(now * 0.008);

      // Lock brackets around target
      ctx.save();
      ctx.strokeStyle = accent;
      ctx.lineWidth = 2;
      const r = 13 + pulse * 2.5;
      const arm = 5;
      ctx.beginPath();
      // Top-left
      ctx.moveTo(tPt.x - r, tPt.y - r + arm);
      ctx.lineTo(tPt.x - r, tPt.y - r);
      ctx.lineTo(tPt.x - r + arm, tPt.y - r);
      // Top-right
      ctx.moveTo(tPt.x + r - arm, tPt.y - r);
      ctx.lineTo(tPt.x + r, tPt.y - r);
      ctx.lineTo(tPt.x + r, tPt.y - r + arm);
      // Bottom-right
      ctx.moveTo(tPt.x + r, tPt.y + r - arm);
      ctx.lineTo(tPt.x + r, tPt.y + r);
      ctx.lineTo(tPt.x + r - arm, tPt.y + r);
      // Bottom-left
      ctx.moveTo(tPt.x - r + arm, tPt.y + r);
      ctx.lineTo(tPt.x - r, tPt.y + r);
      ctx.lineTo(tPt.x - r, tPt.y + r - arm);
      ctx.stroke();
      ctx.restore();

      if (!player) return;

      const pPt = this.mapToScreen(player.x, player.y, rect);
      ctx.save();
      ctx.strokeStyle = hexToRgba(accent, 0.85);
      ctx.lineWidth = 2;
      ctx.setLineDash([6, 4]);
      ctx.beginPath();
      ctx.moveTo(pPt.x, pPt.y);
      ctx.lineTo(tPt.x, tPt.y);
      ctx.stroke();
      ctx.restore();

      const distM = this._computeDistanceMeters(player.x, player.y, target.x, target.y);
      const bearing = this._computeRelativeBearing(player.x, player.y, target.x, target.y);
      const distText = distM !== null ? `${distM}m` : "--m";
      const midX = (pPt.x + tPt.x) / 2;
      const midY = (pPt.y + tPt.y) / 2;
      this._drawPillLabel(ctx, midX, midY, `${distText} · ${bearing.clock}点`, accent, -12);
    }

    _drawMapPing(ctx, rect, ping, now, wallNow) {
      const pt = this.mapToScreen(ping.x, ping.y, rect);
      const remaining = Math.max(0, ping.expiresAt - wallNow);
      const fade = remaining < 1500 ? remaining / 1500 : 1.0;
      const color = ping.color || "#facc15";
      const ripple = ((now * 0.0016) % 1);
      const rippleR = 6 + ripple * 16;

      ctx.save();
      ctx.globalAlpha = fade;

      // Expanding pulse ripple
      ctx.strokeStyle = hexToRgba("#fb923c", (1 - ripple) * 0.9);
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, rippleR, 0, Math.PI * 2);
      ctx.stroke();

      // High-contrast target ring & center crosshair
      ctx.strokeStyle = "#0b0f14";
      ctx.lineWidth = 4;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 8, 0, Math.PI * 2);
      ctx.stroke();

      ctx.strokeStyle = color;
      ctx.lineWidth = 2;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 8, 0, Math.PI * 2);
      ctx.moveTo(pt.x - 11, pt.y);
      ctx.lineTo(pt.x - 4, pt.y);
      ctx.moveTo(pt.x + 4, pt.y);
      ctx.lineTo(pt.x + 11, pt.y);
      ctx.moveTo(pt.x, pt.y - 11);
      ctx.lineTo(pt.x, pt.y - 4);
      ctx.moveTo(pt.x, pt.y + 4);
      ctx.lineTo(pt.x, pt.y + 11);
      ctx.stroke();

      ctx.fillStyle = color;
      ctx.beginPath();
      ctx.arc(pt.x, pt.y, 2.2, 0, Math.PI * 2);
      ctx.fill();

      this._drawPillLabel(ctx, pt.x, pt.y, ping.label || "小队标点", color, -20);
      ctx.restore();
    }

    _drawAllyLossAlert(ctx, rect, alert, now, wallNow) {
      const pt = this.mapToScreen(alert.x, alert.y, rect);
      const remaining = Math.max(0, alert.expiresAt - wallNow);
      const fade = remaining < 2000 ? remaining / 2000 : 1.0;
      const r1 = (now * 0.0018) % 1;
      const r2 = (now * 0.0018 + 0.5) % 1;

      ctx.save();
      ctx.globalAlpha = fade;

      // Two staggered expanding crimson/amber alert rings (single static ring on mobile)
      if (this._mobilePerfMode) {
        ctx.strokeStyle = "rgba(244, 63, 94, 0.78)";
        ctx.lineWidth = 2;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 16, 0, Math.PI * 2);
        ctx.stroke();
      } else {
        ctx.strokeStyle = hexToRgba("#f43f5e", (1 - r1) * 0.92);
        ctx.lineWidth = 2.2;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 7 + r1 * 20, 0, Math.PI * 2);
        ctx.stroke();

        ctx.strokeStyle = hexToRgba("#fb923c", (1 - r2) * 0.78);
        ctx.lineWidth = 1.6;
        ctx.beginPath();
        ctx.arc(pt.x, pt.y, 7 + r2 * 20, 0, Math.PI * 2);
        ctx.stroke();
      }

      // High-contrast dark-haloed warning X + diamond
      ctx.strokeStyle = "#0b0f14";
      ctx.lineWidth = 4.4;
      ctx.beginPath();
      ctx.moveTo(pt.x - 6, pt.y - 6);
      ctx.lineTo(pt.x + 6, pt.y + 6);
      ctx.moveTo(pt.x + 6, pt.y - 6);
      ctx.lineTo(pt.x - 6, pt.y + 6);
      ctx.stroke();

      ctx.strokeStyle = "#fb7185";
      ctx.lineWidth = 2.2;
      ctx.beginPath();
      ctx.moveTo(pt.x - 6, pt.y - 6);
      ctx.lineTo(pt.x + 6, pt.y + 6);
      ctx.moveTo(pt.x + 6, pt.y - 6);
      ctx.lineTo(pt.x - 6, pt.y + 6);
      ctx.stroke();

      ctx.strokeStyle = "#f43f5e";
      ctx.lineWidth = 1.4;
      ctx.beginPath();
      ctx.moveTo(pt.x, pt.y - 10);
      ctx.lineTo(pt.x + 10, pt.y);
      ctx.lineTo(pt.x, pt.y + 10);
      ctx.lineTo(pt.x - 10, pt.y);
      ctx.closePath();
      ctx.stroke();

      const countTag = alert.count > 1 ? ` ×${alert.count}` : "";
      const bearingTag = alert.bearingText ? ` · ${alert.bearingText}` : "";
      const label = `友军消失 ${alert.distM}m${bearingTag}${countTag}`;
      this._drawPillLabel(ctx, pt.x, pt.y, label, "#f43f5e", -24);
      ctx.restore();
    }
  }

  TacticalCanvas.computeEffectiveOverlayParams = computeEffectiveOverlayParams;
  global.computeEffectiveOverlayParams = computeEffectiveOverlayParams;
  global.TacticalCanvas = TacticalCanvas;
})(window);
