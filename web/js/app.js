/* Main controller: 8Hz polling, standby/active switching, route persistence & shortcuts */

(function () {
  "use strict";

  const appShell = document.getElementById("appRoot");
  const canvasEl = document.getElementById("mapCanvas");
  const standbyOverlay = document.getElementById("standbyOverlay");
  const standbySubtitle = document.getElementById("standbySubtitle");
  const standbyLanBar = document.getElementById("standbyLanBar");
  const btnCopyLanUrl = document.getElementById("btnCopyLanUrl");
  const btnSwitchLanUrl = document.getElementById("btnSwitchLanUrl");
  const btnStandbyLanQr = document.getElementById("btnStandbyLanQr");
  const btnStandbyLanRefresh = document.getElementById("btnStandbyLanRefresh");
  const standbyLanQrPanel = document.getElementById("standbyLanQrPanel");
  const standbyLanQrTarget = document.getElementById("standbyLanQrTarget");
  const sidebarLanBox = document.getElementById("sidebarLanBox");
  const sidebarLanEmptyHint = document.getElementById("sidebarLanEmptyHint");
  const sidebarLanGroup = document.querySelector('#sidebar .sidebar-group[data-group-id="lan_connect"]');
  const btnSidebarCopyLan = document.getElementById("btnSidebarCopyLan");
  const btnSidebarSwitchLan = document.getElementById("btnSidebarSwitchLan");
  const btnSidebarLanQr = document.getElementById("btnSidebarLanQr");
  const btnSidebarLanOthers = document.getElementById("btnSidebarLanOthers");
  const btnSidebarRefreshLan = document.getElementById("btnSidebarRefreshLan");
  const sidebarLanQrPanel = document.getElementById("sidebarLanQrPanel");
  const sidebarLanQrTarget = document.getElementById("sidebarLanQrTarget");
  const sidebarLanOthersList = document.getElementById("sidebarLanOthersList");
  const sidebarBackdrop = document.getElementById("sidebarBackdrop");
  const mobileQuickBar = document.getElementById("mobileQuickBar");
  const mobilePolicyStrip = document.getElementById("mobilePolicyStrip");
  const mobileDrawToolsStrip = document.getElementById("mobileDrawToolsStrip");
  const btnMobileFinishLine = document.getElementById("btnMobileFinishLine");
  const btnMobileSaveRoutes = document.getElementById("btnMobileSaveRoutes");
  const btnMobileStrategy = document.getElementById("btnMobileStrategy");
  const btnMobileFollow = document.getElementById("btnMobileFollow");
  const btnMobileDraw = document.getElementById("btnMobileDraw");
  const btnMobileUndo = document.getElementById("btnMobileUndo");
  const btnMobileClearDraw = document.getElementById("btnMobileClearDraw");
  const historyDetailDetails = document.getElementById("historyDetailDetails");

  const hudStatusDot = document.getElementById("hudStatusDot");
  const hudMapName = document.getElementById("hudMapName");
  const hudMatchBadge = document.getElementById("hudMatchBadge");
  const hudZoomLabel = document.getElementById("hudZoomLabel");
  const hudWaypointWrap = document.getElementById("hudWaypointWrap");
  const hudWaypointDist = document.getElementById("hudWaypointDist");
  const btnClearWaypointHud = document.getElementById("btnClearWaypointHud");
  const btnRestoreSidebar = document.getElementById("btnRestoreSidebar");

  const hudSpeedValue = document.getElementById("hudSpeedValue");
  const hudGearBadge = document.getElementById("hudGearBadge");
  const hudSpeedLabel = document.getElementById("hudSpeedLabel");
  const hudAltWrap = document.getElementById("hudAltWrap");
  const hudAltLabel = document.getElementById("hudAltLabel");
  const hudAltValue = document.getElementById("hudAltValue");
  const hudClimbWrap = document.getElementById("hudClimbWrap");
  const hudClimbValue = document.getElementById("hudClimbValue");
  const hudThrottleWrap = document.getElementById("hudThrottleWrap");
  const hudThrottleLabel = document.getElementById("hudThrottleLabel");
  const hudThrottleValue = document.getElementById("hudThrottleValue");
  const hudSubModeBadge = document.getElementById("hudSubModeBadge");
  const hudLayoutBadge = document.getElementById("hudLayoutBadge");
  const proxyWarnBanner = document.getElementById("proxyWarnBanner");
  const proxyWarnText = document.getElementById("proxyWarnText");
  const btnProxyRecheck = document.getElementById("btnProxyRecheck");
  const btnDismissProxyWarn = document.getElementById("btnDismissProxyWarn");

  const targetRangeHud = document.getElementById("targetRangeHud");
  const targetRangeDot = document.getElementById("targetRangeDot");
  const targetRangeName = document.getElementById("targetRangeName");
  const targetRangeIndex = document.getElementById("targetRangeIndex");
  const targetRangeDist = document.getElementById("targetRangeDist");
  const targetRangeBearing = document.getElementById("targetRangeBearing");
  const btnTargetPrev = document.getElementById("btnTargetPrev");
  const btnTargetNext = document.getElementById("btnTargetNext");
  const btnTargetClear = document.getElementById("btnTargetClear");

  const drawBanner = document.getElementById("drawBanner");
  const drawBannerText = document.getElementById("drawBannerText");
  const btnFinishLineBanner = document.getElementById("btnFinishLineBanner");
  const btnExitDrawBanner = document.getElementById("btnExitDrawBanner");
  const toastContainer = document.getElementById("toastContainer");

  const pollRateBadge = document.getElementById("pollRateBadge");
  const freshnessBadge = document.getElementById("freshnessBadge");
  const sourceAlertBadge = document.getElementById("sourceAlertBadge");
  const standbyAlert = document.getElementById("standbyAlert");
  const btnHideSidebar = document.getElementById("btnHideSidebar");
  const btnPreviewMaps = document.getElementById("btnPreviewMaps");
  const btnFullscreen = document.getElementById("btnFullscreen");
  const btnResetView = document.getElementById("btnResetView");
  const chkFollowPlayer = document.getElementById("chkFollowPlayer");
  const chkHeadingUp = document.getElementById("chkHeadingUp");
  const headingUpHint = document.getElementById("headingUpHint");
  const btnClearWaypoint = document.getElementById("btnClearWaypoint");

  const sidebarMatchState = document.getElementById("sidebarMatchState");
  const mapMetaInfo = document.getElementById("mapMetaInfo");
  const mapSelect = document.getElementById("mapSelect");
  const btnBindCurrentMap = document.getElementById("btnBindCurrentMap");
  const btnToggleNewMap = document.getElementById("btnToggleNewMap");
  const newMapForm = document.getElementById("newMapForm");
  const inputNewMapName = document.getElementById("inputNewMapName");
  const inputNewMapId = document.getElementById("inputNewMapId");
  const btnConfirmNewMap = document.getElementById("btnConfirmNewMap");
  const btnCancelNewMap = document.getElementById("btnCancelNewMap");

  const chkShowAllies = document.getElementById("chkShowAllies");
  const chkShowEnemies = document.getElementById("chkShowEnemies");
  const chkShowCaps = document.getElementById("chkShowCaps");
  const chkShowSpawns = document.getElementById("chkShowSpawns");
  const chkShowTrail = document.getElementById("chkShowTrail");
  const chkShowFrontline = document.getElementById("chkShowFrontline");
  const strategySeg = document.getElementById("strategySeg");
  const strategyStatusBadge = document.getElementById("strategyStatusBadge");
  const strategyTipBanner = document.getElementById("strategyTipBanner");
  const airModeSeg = document.getElementById("airModeSeg");
  const airModeStatusBadge = document.getElementById("airModeStatusBadge");
  const chkShowAirEnvelopes = document.getElementById("chkShowAirEnvelopes");
  const chkShowNotchGuides = document.getElementById("chkShowNotchGuides");
  const chkShowAirThreatBand = document.getElementById("chkShowAirThreatBand");
  const chkShowCasCorridors = document.getElementById("chkShowCasCorridors");
  const chkBombingGuide = document.getElementById("chkBombingGuide");
  const chkFollowInGameMarker = document.getElementById("chkFollowInGameMarker");
  const chkStructuralWarn = document.getElementById("chkStructuralWarn");
  const chkPullupCanopy = document.getElementById("chkPullupCanopy");
  const lblPullupCanopyCoverage = document.getElementById("lblPullupCanopyCoverage");
  const selFlightPhysicsMode = document.getElementById("selFlightPhysicsMode");
  const selPullupAlertMode = document.getElementById("selPullupAlertMode");
  const rangePullupMargin = document.getElementById("rangePullupMargin");
  const lblPullupMargin = document.getElementById("lblPullupMargin");
  const rangeBombLeadMs = document.getElementById("rangeBombLeadMs");
  const numBombLeadMs = document.getElementById("numBombLeadMs");
  const lblBombLeadMs = document.getElementById("lblBombLeadMs");
  const sidebarBombChips = document.getElementById("sidebarBombChips");
  const lblSidebarBombModel = document.getElementById("lblSidebarBombModel");
  const btnSidebarConfigBombs = document.getElementById("btnSidebarConfigBombs");
  const lblSidebarBombSpec = document.getElementById("lblSidebarBombSpec");
  const selBombFuzeDelay = document.getElementById("selBombFuzeDelay");
  const selBombReleaseKey = document.getElementById("selBombReleaseKey");
  const selBombSeriesKey = document.getElementById("selBombSeriesKey");
  const btnOpenHelpGuide = document.getElementById("btnOpenHelpGuide");
  const btnOpenHelpGuideCard = document.getElementById("btnOpenHelpGuideCard");
  const helpGuideModal = document.getElementById("helpGuideModal");
  const btnCloseHelpGuide = document.getElementById("btnCloseHelpGuide");
  const btnCloseHelpGuideFooter = document.getElementById("btnCloseHelpGuideFooter");
  const rangeAirBandWidth = document.getElementById("rangeAirBandWidth");
  const lblAirBandWidth = document.getElementById("lblAirBandWidth");
  const rangeAirBandOffset = document.getElementById("rangeAirBandOffset");
  const lblAirBandOffset = document.getElementById("lblAirBandOffset");
  const btnResetAirBand = document.getElementById("btnResetAirBand");
  const chkAllyLossAlert = document.getElementById("chkAllyLossAlert");
  const chkShowGroundRangeRings = document.getElementById("chkShowGroundRangeRings");
  const groundRangeRingsInputs = document.getElementById("groundRangeRingsInputs");
  const numGroundRangeRing1 = document.getElementById("numGroundRangeRing1");
  const numGroundRangeRing2 = document.getElementById("numGroundRangeRing2");
  const numGroundRangeRing3 = document.getElementById("numGroundRangeRing3");
  const colorGroundRangeRing1 = document.getElementById("colorGroundRangeRing1");
  const colorGroundRangeRing2 = document.getElementById("colorGroundRangeRing2");
  const colorGroundRangeRing3 = document.getElementById("colorGroundRangeRing3");
  const groundRangeRingsAlphaRow = document.getElementById("groundRangeRingsAlphaRow");
  const rangeGroundRangeRingAlpha = document.getElementById("rangeGroundRangeRingAlpha");
  const lblGroundRangeRingAlpha = document.getElementById("lblGroundRangeRingAlpha");
  const btnResetGroundRangeRings = document.getElementById("btnResetGroundRangeRings");
  // [SLICE-3E: INTEL TRACKER]
  const chkIntelTrackerEnabled = document.getElementById("chkIntelTrackerEnabled");
  const chkOverlayMapIntelTracker = document.getElementById("chkOverlayMapIntelTracker");
  const chkOverlayInlineIntelTracker = document.getElementById("chkOverlayInlineIntelTracker");
  const chkOverlayModalIntelTracker = document.getElementById("chkOverlayModalIntelTracker");
  const btnOverlayModalIntelMock = document.getElementById("btnOverlayModalIntelMock");
  const btnMobileIntel = document.getElementById("btnMobileIntel");
  const intelRosterCard = document.getElementById("intelRosterCard");
  const chkAllyLossSound = document.getElementById("chkAllyLossSound");
  const btnAudioMuteAll = document.getElementById("btnAudioMuteAll");
  const rangeAudioVolume = document.getElementById("rangeAudioVolume");
  const lblAudioVolume = document.getElementById("lblAudioVolume");
  const chkDangerZoneSound = document.getElementById("chkDangerZoneSound");
  const chkFlightAlertSound = document.getElementById("chkFlightAlertSound");
  const chkBombingAudio = document.getElementById("chkBombingAudio");
  const chkVoiceAlert = document.getElementById("chkVoiceAlert");
  const selAudioOutputMode = document.getElementById("selAudioOutputMode");
  const selAudioLocalOverride = document.getElementById("selAudioLocalOverride");
  const lblAudioOutputStatus = document.getElementById("lblAudioOutputStatus");
  const btnTestAudioLeft = document.getElementById("btnTestAudioLeft");
  const btnTestAudioCenter = document.getElementById("btnTestAudioCenter");
  const btnTestAudioRight = document.getElementById("btnTestAudioRight");
  const btnTestAudioBack = document.getElementById("btnTestAudioBack");
  const btnTestAudioFlight = document.getElementById("btnTestAudioFlight");
  const rangeAllyAlertRadius = document.getElementById("rangeAllyAlertRadius");
  const lblAllyAlertRadius = document.getElementById("lblAllyAlertRadius");
  const rangeWreckDangerRadius = document.getElementById("rangeWreckDangerRadius");
  const lblWreckDangerRadius = document.getElementById("lblWreckDangerRadius");
  const dangerZoneModeSeg = document.getElementById("dangerZoneModeSeg");

  const btnToggleNewLayer = document.getElementById("btnToggleNewLayer");
  const newLayerForm = document.getElementById("newLayerForm");
  const inputNewLayerName = document.getElementById("inputNewLayerName");
  const inputNewLayerColor = document.getElementById("inputNewLayerColor");
  const btnConfirmNewLayer = document.getElementById("btnConfirmNewLayer");
  const btnCancelNewLayer = document.getElementById("btnCancelNewLayer");
  const vectorLayersList = document.getElementById("vectorLayersList");
  const pngLayersList = document.getElementById("pngLayersList");

  const btnToggleDrawMode = document.getElementById("btnToggleDrawMode");
  const editorPanel = document.getElementById("editorPanel");
  const editLayerSelect = document.getElementById("editLayerSelect");
  const editLabelInput = document.getElementById("editLabelInput");
  const chkEditDashed = document.getElementById("chkEditDashed");
  const btnEditorUndo = document.getElementById("btnEditorUndo");
  const btnEditorFinishLine = document.getElementById("btnEditorFinishLine");
  const btnEditorClearLayer = document.getElementById("btnEditorClearLayer");
  const layerElementsList = document.getElementById("layerElementsList");
  const btnSaveRoutes = document.getElementById("btnSaveRoutes");
  const btnSaveDefaultPreset = document.getElementById("btnSaveDefaultPreset");

  const btnOneClickWin = document.getElementById("btnOneClickWin");
  const winConfirmModal = document.getElementById("winConfirmModal");
  const btnCloseWinConfirm = document.getElementById("btnCloseWinConfirm");
  const btnCancelWinConfirm = document.getElementById("btnCancelWinConfirm");
  const btnAcceptWinConfirm = document.getElementById("btnAcceptWinConfirm");
  const winResultModal = document.getElementById("winResultModal");
  const linkVictoryNext = document.getElementById("linkVictoryNext");
  const btnCloseWinResult = document.getElementById("btnCloseWinResult");
  const btnCloseWinResultFooter = document.getElementById("btnCloseWinResultFooter");

  const btnAboutModal = document.getElementById("btnAboutModal");
  const aboutModal = document.getElementById("aboutModal");
  const btnCloseAboutModal = document.getElementById("btnCloseAboutModal");
  const btnCloseAboutFooter = document.getElementById("btnCloseAboutFooter");

  const themeSeg = document.getElementById("themeSeg");
  const btnToggleKimiFold = document.getElementById("btnToggleKimiFold");
  const kimiFoldChevron = document.getElementById("kimiFoldChevron");
  const kimiFoldStatusBadge = document.getElementById("kimiFoldStatusBadge");
  const kimiFoldBody = document.getElementById("kimiFoldBody");
  const brandAccentText = document.getElementById("brandAccentText");
  const aboutModalTitle = document.getElementById("aboutModalTitle");
  const customBackdrop = document.getElementById("customBackdrop");
  const customAudioList = document.getElementById("customAudioList");
  const btnUploadCustomAudio = document.getElementById("btnUploadCustomAudio");
  const btnResetCustomAudio = document.getElementById("btnResetCustomAudio");
  const inputCustomAudio = document.getElementById("inputCustomAudio");
  const customBgList = document.getElementById("customBgList");
  const btnUploadCustomBg = document.getElementById("btnUploadCustomBg");
  const btnResetCustomBg = document.getElementById("btnResetCustomBg");
  const inputCustomBg = document.getElementById("inputCustomBg");
  const customBgControls = document.getElementById("customBgControls");
  const rangeCustomBgOpacity = document.getElementById("rangeCustomBgOpacity");
  const lblCustomBgOpacity = document.getElementById("lblCustomBgOpacity");
  const btnToggleCustomBgFit = document.getElementById("btnToggleCustomBgFit");
  const btnOpenHistory = document.getElementById("btnOpenHistory");
  const btnSettleMatch = document.getElementById("btnSettleMatch");
  const historyModal = document.getElementById("historyModal");
  const btnCloseHistoryModal = document.getElementById("btnCloseHistoryModal");
  const kpiLatestScore = document.getElementById("kpiLatestScore");
  const kpiLatestSource = document.getElementById("kpiLatestSource");
  const kpiDeltaScore = document.getElementById("kpiDeltaScore");
  const kpiTrendText = document.getElementById("kpiTrendText");
  const kpiAvgScore = document.getElementById("kpiAvgScore");
  const kpiSessionSub = document.getElementById("kpiSessionSub");
  const historyAlertBar = document.getElementById("historyAlertBar");
  const historyAlertText = document.getElementById("historyAlertText");
  const btnAlertSwitchConservative = document.getElementById("btnAlertSwitchConservative");
  const latestCommentBox = document.getElementById("latestCommentBox");
  const latestMetaRow = document.getElementById("latestMetaRow");
  const historyScopeGroup = document.getElementById("historyScopeGroup");
  const scoreTrendCanvas = document.getElementById("scoreTrendCanvas");
  const scoreTrendTooltip = document.getElementById("scoreTrendTooltip");
  const historyViewTabs = document.getElementById("historyViewTabs");
  const historyTableHead = document.getElementById("historyTableHead");
  const historyTableBody = document.getElementById("historyTableBody");
  const btnCopyMatchSummary = document.getElementById("btnCopyMatchSummary");
  const btnCopySessionSummary = document.getElementById("btnCopySessionSummary");
  const btnExportHistoryCsv = document.getElementById("btnExportHistoryCsv");
  const btnClearHistory = document.getElementById("btnClearHistory");
  const matchReplaySection = document.getElementById("matchReplaySection");
  const matchReplayCanvas = document.getElementById("matchReplayCanvas");
  const chkReplayBaseTrack = document.getElementById("chkReplayBaseTrack");
  const chkReplayAirEvents = document.getElementById("chkReplayAirEvents");
  const btnExportReplayPng = document.getElementById("btnExportReplayPng");
  const replayMatchMeta = document.getElementById("replayMatchMeta");
  const replayTitlesRow = document.getElementById("replayTitlesRow");
  const replayAirSummaryBar = document.getElementById("replayAirSummaryBar");
  const replayCommentBox = document.getElementById("replayCommentBox");
  const replayAirEventTimeline = document.getElementById("replayAirEventTimeline");

  const btnCopyShareCode = document.getElementById("btnCopyShareCode");
  const btnImportShareCode = document.getElementById("btnImportShareCode");
  const shareModal = document.getElementById("shareModal");
  const shareModalTitle = document.getElementById("shareModalTitle");
  const shareModalDesc = document.getElementById("shareModalDesc");
  const shareCodeInput = document.getElementById("shareCodeInput");
  const shareModalError = document.getElementById("shareModalError");
  const btnCloseShareModal = document.getElementById("btnCloseShareModal");
  const btnCancelShareModal = document.getElementById("btnCancelShareModal");
  const btnConfirmShareImport = document.getElementById("btnConfirmShareImport");

  const state = {
    pollMs: 125,
    defaultsApplied: false,
    routesConfig: { maps: {} },
    availableOverlays: [],
    latestLive: null,
    sourceAlertToastAt: 0,
    lastGeneration: null,
    lastSignature: "",
    lastViewSignature: "",
    lastMapImgVersion: 0,
    lastMatchSeq: null,
    lastControlSeq: null,
    lastLocalTargetAction: { action: "", ts: 0 },
    activeMapId: "",
    manualMapOverride: false,
    previewOffline: false,
    unsavedChanges: false,
    wasNarrow: null,
    sidebarAutoHidden: false,
  };

  function isMobileClient() {
    const narrow = window.innerWidth <= 900;
    const coarse =
      typeof window.matchMedia === "function" && window.matchMedia("(pointer: coarse)").matches;
    return narrow || (coarse && window.innerWidth <= 1024);
  }

  function syncDeviceClasses() {
    const touch =
      (typeof window.matchMedia === "function" && window.matchMedia("(pointer: coarse)").matches) ||
      "ontouchstart" in window ||
      (navigator.maxTouchPoints || 0) > 0;
    const mob = isMobileClient();
    document.documentElement.classList.toggle("is-touch", Boolean(touch));
    document.documentElement.classList.toggle("is-mobile", Boolean(mob));
    if (btnRestoreSidebar) {
      btnRestoreSidebar.textContent = mob ? "面板" : "[H] 显示面板";
    }
    if (historyDetailDetails) {
      if (mob && !historyDetailDetails.dataset.userToggled) {
        historyDetailDetails.open = false;
      } else if (!mob) {
        historyDetailDetails.open = true;
      }
    }
  }
  syncDeviceClasses();
  if (historyDetailDetails) {
    historyDetailDetails.addEventListener("toggle", () => {
      historyDetailDetails.dataset.userToggled = "1";
    });
  }

  let headingUpSuspended = false;
  let lastRecTipText = "";
  let lastRecPolicy = "";
  let lastRecTier = "off";
  const STRATEGY_ORDER = ["off", "conservative", "balanced", "aggressive"];
  const STRATEGY_SHORT = { off: "策略:关", conservative: "策略:保", balanced: "策略:平", aggressive: "策略:激" };

  const ALLY_ALERT_STORAGE_KEY = "wt_tactical_ally_alert_v1";
  const ALLY_ALERT_SOUND_COOLDOWN_MS = 2500;
  let audioCtx = null;
  let lastAllyAlertSoundAt = 0;
  let lastAllyAlertToastAt = 0;

  function loadAllyAlertPrefs() {
    const defaults = { enabled: true, sound: true, radiusM: 100 };
    try {
      const raw = localStorage.getItem(ALLY_ALERT_STORAGE_KEY);
      if (!raw) return defaults;
      const parsed = JSON.parse(raw);
      return {
        enabled: parsed.enabled !== false,
        sound: parsed.sound !== false,
        radiusM: Math.min(300, Math.max(40, Number(parsed.radiusM) || 100)),
      };
    } catch (_) {
      return defaults;
    }
  }

  function saveAllyAlertPrefs() {
    try {
      localStorage.setItem(
        ALLY_ALERT_STORAGE_KEY,
        JSON.stringify({
          enabled: chkAllyLossAlert.checked,
          sound: chkAllyLossSound.checked,
          radiusM: Number(rangeAllyAlertRadius.value) || 100,
        })
      );
    } catch (_) {
      /* ignore storage errors */
    }
  }

  function ensureAudioContext() {
    const Ctor = window.AudioContext || window.webkitAudioContext;
    if (!Ctor) return null;
    if (!audioCtx) {
      audioCtx = new Ctor();
    }
    if (audioCtx.state === "suspended") {
      audioCtx.resume().catch(() => {});
    }
    return audioCtx;
  }

  let currentTheme = "default";
  let customAlertAudio = null;
  let laowuAudio = null;
  function getLaowuAudio() {
    if (!laowuAudio) {
      try {
        laowuAudio = new Audio("/assets/audio/laowu_cat.mp3");
        laowuAudio.preload = "none";
        laowuAudio.volume = 0.92;
      } catch (_) {
        laowuAudio = null;
      }
    }
    return laowuAudio;
  }

  function playLaowuFallback() {
    try {
      if (window.speechSynthesis && typeof SpeechSynthesisUtterance !== "undefined") {
        window.speechSynthesis.cancel();
        const u = new SpeechSynthesisUtterance("老吴");
        u.lang = "zh-CN";
        u.rate = 1.15;
        u.volume = 0.9;
        window.speechSynthesis.speak(u);
        return;
      }
    } catch (_) {
      /* fallback to synth chirp */
    }
    try {
      const ctx = ensureAudioContext();
      if (!ctx) return;
      const t0 = ctx.currentTime;
      const osc = ctx.createOscillator();
      const g = ctx.createGain();
      osc.type = "triangle";
      osc.frequency.setValueAtTime(780, t0);
      osc.frequency.exponentialRampToValueAtTime(1180, t0 + 0.14);
      g.gain.setValueAtTime(0.001, t0);
      g.gain.exponentialRampToValueAtTime(0.28, t0 + 0.02);
      g.gain.exponentialRampToValueAtTime(0.0001, t0 + 0.22);
      osc.connect(g);
      g.connect(ctx.destination);
      osc.start(t0);
      osc.stop(t0 + 0.24);
    } catch (_) {
      /* ignore */
    }
  }

  function playBuiltinAlertSound() {
    if (currentTheme === "kimi") {
      const catAudio = getLaowuAudio();
      if (catAudio) {
        try {
          catAudio.currentTime = 0;
          const p = catAudio.play();
          if (p && typeof p.catch === "function") {
            p.catch(() => playLaowuFallback());
          }
          return true;
        } catch (_) {
          playLaowuFallback();
          return true;
        }
      }
      playLaowuFallback();
      return true;
    }
    try {
      const ctx = ensureAudioContext();
      if (!ctx) return false;

      const t0 = ctx.currentTime;
      const compressor = ctx.createDynamicsCompressor();
      compressor.threshold.setValueAtTime(-14, t0);
      compressor.knee.setValueAtTime(6, t0);
      compressor.ratio.setValueAtTime(10, t0);
      compressor.attack.setValueAtTime(0.002, t0);
      compressor.release.setValueAtTime(0.08, t0);

      const masterGain = ctx.createGain();
      masterGain.gain.setValueAtTime(0.72, t0);
      compressor.connect(masterGain);
      masterGain.connect(ctx.destination);

      const schedulePulse = (freq, startOffset, duration, sqPeak, sawPeak) => {
        const startAt = t0 + startOffset;
        const layers = [
          { type: "square", freq, peak: sqPeak },
          { type: "sawtooth", freq: freq + 14, peak: sawPeak },
        ];
        for (const layer of layers) {
          const osc = ctx.createOscillator();
          const gain = ctx.createGain();
          osc.type = layer.type;
          osc.frequency.setValueAtTime(layer.freq, startAt);
          gain.gain.setValueAtTime(0.0001, startAt);
          gain.gain.exponentialRampToValueAtTime(layer.peak, startAt + 0.003);
          gain.gain.setValueAtTime(layer.peak, startAt + Math.max(0.008, duration - 0.01));
          gain.gain.exponentialRampToValueAtTime(0.0001, startAt + duration);
          osc.connect(gain);
          gain.connect(compressor);
          osc.start(startAt);
          osc.stop(startAt + duration + 0.012);
        }
      };

      // RWR radar-lock style urgent 4-pulse burst ("嘀-嘀-嘀-嘀！") ~0.34s total
      schedulePulse(2450, 0.0, 0.052, 0.55, 0.28);
      schedulePulse(2450, 0.092, 0.052, 0.55, 0.28);
      schedulePulse(2650, 0.184, 0.052, 0.6, 0.3);
      schedulePulse(2650, 0.276, 0.064, 0.6, 0.3);
      return true;
    } catch (_) {
      return false;
    }
  }

  function playAllyAlertSound(force) {
    const now = Date.now();
    if (!force && now - lastAllyAlertSoundAt < ALLY_ALERT_SOUND_COOLDOWN_MS) {
      return false;
    }
    lastAllyAlertSoundAt = now;
    if (customAlertAudio) {
      try {
        customAlertAudio.currentTime = 0;
        const p = customAlertAudio.play();
        if (p && typeof p.catch === "function") {
          p.catch(() => playBuiltinAlertSound());
        }
        return true;
      } catch (_) {
        return playBuiltinAlertSound();
      }
    }
    return playBuiltinAlertSound();
  }

  const unlockAudioOnce = () => {
    ensureAudioContext();
  };
  window.addEventListener("pointerdown", unlockAudioOnce, { once: true, passive: true });
  window.addEventListener("keydown", unlockAudioOnce, { once: true, passive: true });

  function showToast(msg, isError) {
    const el = document.createElement("div");
    el.className = "toast" + (isError ? " error" : "");
    el.textContent = msg;
    toastContainer.appendChild(el);
    setTimeout(() => {
      el.remove();
    }, 3000);
  }

  function getActiveMapEntry() {
    if (!state.activeMapId || !state.routesConfig.maps) return null;
    return state.routesConfig.maps[state.activeMapId] || null;
  }

  var airFollowCtrl = null;
  const tacticalCanvas = new TacticalCanvas(canvasEl, {
    onZoomChange(pct) {
      hudZoomLabel.textContent = pct + "%";
    },
    onFollowBreak() {
      chkFollowPlayer.checked = false;
      airFollowCtrl?.onUserManualFollowChange(false);
      if (chkHeadingUp.checked) {
        chkHeadingUp.checked = false;
        headingUpSuspended = false;
        tacticalCanvas.setHeadingUp(false);
        syncHeadingUpHint();
      }
      syncMobileQuickBar();
    },
    onWaypointChange(wp, distMeters) {
      if (!wp) {
        hudWaypointWrap.classList.add("hidden");
        btnClearWaypoint.disabled = true;
      } else {
        hudWaypointWrap.classList.remove("hidden");
        hudWaypointDist.textContent = distMeters !== null ? `路标 ${distMeters}m` : "路标已标记";
        btnClearWaypoint.disabled = false;
      }
    },
    onTargetChange(info) {
      if (!info || !info.target) {
        targetRangeHud.classList.add("hidden");
        return;
      }
      targetRangeHud.classList.remove("hidden");
      targetRangeDot.style.background = info.target.color || "#38bdf8";
      targetRangeName.textContent = info.target.label || "目标";
      targetRangeIndex.textContent = `${info.index}/${info.total}`;
      targetRangeDist.textContent = info.distM !== null ? `${info.distM}m` : "--m";
      targetRangeBearing.textContent = info.bearing ? info.bearing.text : "等待玩家位置";
    },
    onEditorClick(nx, ny) {
      routeEditor.handleClick(nx, ny);
    },
    onEditorMove(nx, ny) {
      routeEditor.handleMove(nx, ny);
    },
    onEditorFinish() {
      routeEditor.finishLine();
    },
    onEditorDragStart(nx, ny, opts) {
      routeEditor.handleDragStart(nx, ny, opts);
    },
    onEditorDragMove(nx, ny, opts) {
      routeEditor.handleDragMove(nx, ny, opts);
    },
    onEditorDragEnd(nx, ny, opts) {
      routeEditor.handleDragEnd(nx, ny, opts);
    },
    onNearbyAllyLost(evt) {
      if (chkAllyLossSound.checked) {
        if (customAlertAudio || currentTheme === "kimi") {
          if (!spatialAudio || spatialAudio.shouldPlayHere(false)) {
            playAllyAlertSound(false);
          }
        } else if (spatialAudio) {
          spatialAudio.triggerAllyDeath(evt?.nearest || { relDeg: 0, sector: "前方" }, false);
        } else {
          playAllyAlertSound(false);
        }
      }
      if (matchStats.active) {
        matchStats.nearbyAllyLosses += evt ? Math.max(1, Number(evt.count) || 1) : 1;
        matchStats.recentAllyLossUntil = Date.now() + 25000;
      }
      const now = Date.now();
      if (now - lastAllyAlertToastAt >= ALLY_ALERT_SOUND_COOLDOWN_MS && evt && evt.nearest) {
        lastAllyAlertToastAt = now;
        const n = evt.nearest;
        const dir = n.bearingText ? ` (${n.bearingText})` : "";
        const extra = evt.count > 1 ? ` 等${evt.count}处` : "";
        showToast(`近距友军消失：${n.distM}m${dir}${extra}`, true);
      }
    },
    onDangerZoneAlert(evt) {
      if (spatialAudio) {
        spatialAudio.triggerDangerZone(evt, false);
      }
      if (evt && evt.bearingText) {
        showToast(`进入高危交集区：${evt.bearingText} · 含 ${evt.count || 2} 处残骸`, true);
      }
    },
    onRecommendationChange(tip, tier, meta) {
      lastRecTier = tier || "off";
      lastRecTipText = tip || "";
      lastRecPolicy = (meta && meta.policy) || "";
      if (!tier || tier === "off" || !tip) {
        strategyTipBanner.classList.add("hidden");
        strategyTipBanner.textContent = "";
      } else {
        strategyTipBanner.textContent = tip;
        strategyTipBanner.classList.remove("hidden");
      }
      syncMobileQuickBar();
    },
    onSelfWreck(wk) {
      if (
        matchStats.droneControlActive ||
        tacticalCanvas.isDroneWindowActive() ||
        (wk && window.WTVehicleMeta && window.WTTacticalEngine?.isDroneVehicle?.(wk.model))
      ) {
        return;
      }
      if (matchStats.active) {
        matchStats.selfDeaths += 1;
        matchStats.currentLifeSec = 0;
      }
      if (wk) {
        showToast(`已标记己方残骸 #${wk.seq}${wk.model ? " · " + wk.model : ""}`, true);
      }
    },
    onDroneControlChange(active) {
      matchStats.droneControlActive = Boolean(active);
      matchStats.droneGraceUntil = active ? Date.now() + 3500 : Date.now() + 2000;
    },
    onDroneCrashExempt() {
      matchStats.droneGraceUntil = Date.now() + 3500;
      showToast("侦察无人机被打坠/切回坦克视角（已豁免，不计入坦克战损）", false);
    },
    onSelfWreckRevoked() {
      if (matchStats.active && matchStats.selfDeaths > 0) {
        matchStats.selfDeaths -= 1;
      }
      matchStats.droneGraceUntil = Date.now() + 3500;
      showToast("侦察无人机被打坠/切回坦克视角（已撤销误判战损）", false);
    },
    onAirModeChange(isActive, mode, lockedMode, subMode) {
      const effectiveAir =
        mode === "on" ||
        (mode !== "off" && (Boolean(isActive) || subMode === "air" || subMode === "heli"));
      const live = state.latestLive;
      const inMatch = Boolean(live && live.status === "active" && live.in_match !== false);
      const matchId = (live && (live.match_id || live.lifecycle?.match_id)) || "";
      const forceGroundOff = mode === "off" || (lockedMode === "ground" && subMode === "ground");
      airFollowCtrl?.onModeTransition(effectiveAir, {
        inMatch,
        matchId,
        force: forceGroundOff,
        reason: effectiveAir ? "enter_air" : "enter_ground",
      });
      if (!airModeStatusBadge) return;
      if (mode === "on") {
        airModeStatusBadge.textContent = "强制空战";
        airModeStatusBadge.className = "badge badge-cyan";
      } else if (mode === "off") {
        airModeStatusBadge.textContent = "已关闭";
        airModeStatusBadge.className = "badge badge-muted";
      } else if (subMode === "heli") {
        airModeStatusBadge.textContent = "自动 · 直升机";
        airModeStatusBadge.className = "badge badge-cyan";
      } else if (subMode === "air" || isActive) {
        airModeStatusBadge.textContent = "自动 · 固定翼";
        airModeStatusBadge.className = "badge badge-cyan";
      } else if (lockedMode === "ground" || subMode === "ground") {
        airModeStatusBadge.textContent = "自动 · 陆战";
        airModeStatusBadge.className = "badge badge-muted";
      } else {
        airModeStatusBadge.textContent = "自动 · 待首发";
        airModeStatusBadge.className = "badge badge-muted";
      }
    },
    onBombTargetPicked(nx, ny) {
      uiStateSync?.patch({
        bombing_guide_enabled: true,
        bombing_manual_target_x: nx,
        bombing_manual_target_y: ny,
      });
      showToast("已标定手动投弹目标点");
    },
    onBombTargetCleared() {
      uiStateSync?.patch({
        bombing_manual_target_x: null,
        bombing_manual_target_y: null,
      });
      showToast("已清除手动目标，恢复自动锁靶");
    },
    onBombTargetPickModeChange(active) {
      airLoadoutModal?.setBombTargetPickActive(active);
    },
  });

  const routeEditor = new RouteEditor({
    onChange() {
      state.unsavedChanges = true;
      syncCanvasLayers();
      renderLayerLists();
      renderElementsList();
      syncMobileQuickBar();
    },
    onDraftChange(draft) {
      tacticalCanvas.setEditorDraft(draft);
      updateDrawBanner();
      syncMobileQuickBar();
    },
    onToolChange(tool) {
      tacticalCanvas.setDrawMode(tool);
      document.querySelectorAll(".tool-btn").forEach((btn) => {
        btn.classList.toggle("active", btn.dataset.tool === tool);
      });
      updateDrawBanner();
      syncMobileQuickBar();
    },
    onToast(msg) {
      showToast(msg, false);
    },
  });

  const compassBar =
    typeof window.WTCompassBar === "function"
      ? new window.WTCompassBar(document.getElementById("compassBarCanvas"), () =>
          tacticalCanvas.getNavigationSnapshot()
        )
      : null;

  const flightHud =
    typeof window.WTFlightHud === "function"
      ? new window.WTFlightHud(document.getElementById("flightHudBar"))
      : null;

  function isLocalHostAccess() {
    const h = String(window.location.hostname || "")
      .trim()
      .toLowerCase()
      .replace(/^\[|\]$/g, "");
    return h === "localhost" || h === "127.0.0.1" || h === "::1" || h === "0:0:0:0:0:0:0:1";
  }
  const isLocalClient = isLocalHostAccess();

  const clientUrlParams = new URLSearchParams(window.location.search);
  const spatialAudioRole =
    clientUrlParams.get("overlay_host") === "1"
      ? "overlay_host"
      : isLocalClient
        ? "pc_web"
        : "mobile";

  const spatialAudio =
    typeof window.WTSpatialAudioEngine === "function"
      ? new window.WTSpatialAudioEngine({
          getAudioCtx: ensureAudioContext,
          clientRole: spatialAudioRole,
        })
      : null;

  const aiHubModal =
    typeof window.WTAiHubModal === "function"
      ? new window.WTAiHubModal({ showToast })
      : null;

  const modCenterModal =
    typeof window.WTModCenterModal === "function"
      ? new window.WTModCenterModal({
          showToast,
          getCurrentVehicle: () => {
            const liveTel = state.latestLive && state.latestLive.telemetry;
            const rawType = liveTel && typeof liveTel.vehicle_type === "string" ? liveTel.vehicle_type.trim() : "";
            if (rawType && !window.WTVehicleMeta?.isPlaceholderVehicle?.(rawType)) {
              return rawType;
            }
            if (typeof matchStats === "object" && matchStats && matchStats.vehicle && !window.WTVehicleMeta?.isPlaceholderVehicle?.(matchStats.vehicle)) {
              return matchStats.vehicle;
            }
            return "";
          },
          onOfflineReloaded: () => {
            if (airLoadoutModal && typeof airLoadoutModal.load === "function") {
              airLoadoutModal.load();
            }
            refreshCanopyCoverageHint();
          },
        })
      : null;

  const airLoadoutModal =
    typeof window.WTAirLoadoutModal === "function"
      ? new window.WTAirLoadoutModal({
          showToast,
          onOpenAiHub: () => aiHubModal?.open(),
          onRequestBombTargetPick: (active) => {
            tacticalCanvas.setBombTargetPickMode(active);
            if (active) {
              showToast("请在地图上点击标定投弹目标（右键或 Esc 取消）");
            }
          },
        })
      : null;

  function refreshAudioOutputStatus() {
    if (!lblAudioOutputStatus || !spatialAudio) return;
    lblAudioOutputStatus.textContent = spatialAudio.getOutputStatusText();
  }

  const achievementToast =
    typeof window.WTAchievementToast === "function"
      ? new window.WTAchievementToast(document.getElementById("achievementToastLayer"), ensureAudioContext)
      : null;

  const overlayController =
    typeof window.WTOverlayController === "function"
      ? new window.WTOverlayController({
          mapCanvas: tacticalCanvas,
          compassBar,
          achievementToast,
          showToast,
          onAirContextChange(isAir, meta) {
            const mode = tacticalCanvas.airFilterMode || "auto";
            const effectiveAir =
              mode === "on" || (mode !== "off" && (Boolean(isAir) || Boolean(tacticalCanvas.airModeActive)));
            const inMatch = Boolean(meta && meta.inMatch);
            airFollowCtrl?.onModeTransition(effectiveAir, {
              inMatch,
              matchId: (meta && meta.matchId) || "",
              force: !effectiveAir && inMatch,
              reason: effectiveAir ? "enter_air" : "enter_ground",
            });
          },
          onGroundAlignComplete(source) {
            airFollowCtrl?.enforceGroundOff(source || "ground_align");
          },
        })
      : null;

  if (typeof window.WTOverlayController?.AirFollowController === "function") {
    airFollowCtrl = new window.WTOverlayController.AirFollowController({
      getFollow: () => Boolean(chkFollowPlayer.checked),
      setFollowAndSync(nextFollow) {
        chkFollowPlayer.checked = Boolean(nextFollow);
        tacticalCanvas.setFollowPlayer(Boolean(nextFollow));
        if (!nextFollow && chkHeadingUp.checked) {
          chkHeadingUp.checked = false;
          headingUpSuspended = false;
          tacticalCanvas.setHeadingUp(false);
          syncHeadingUpHint();
        }
        if (uiStateSync) {
          uiStateSync.patch({
            follow_player: chkFollowPlayer.checked,
            heading_up: chkHeadingUp.checked,
          });
        } else {
          overlayController?.syncTacticalPrefs({
            minimap_follow_player: chkFollowPlayer.checked,
            minimap_heading_up: chkHeadingUp.checked,
          });
        }
        syncMobileQuickBar();
      },
      restoreGroundView(restoredFollow) {
        if (overlayController?.isOverlayMode) {
          tacticalCanvas.resetOverlayView?.();
        } else if (!restoredFollow) {
          const objs = tacticalCanvas.objects || [];
          const hasZone = objs.some((o) => o && (o.role === "spawn_ally" || o.role === "spawn_enemy" || o.role === "capture_zone"));
          if (hasZone) {
            tacticalCanvas.fitCombatZone();
          } else {
            tacticalCanvas.resetView();
          }
        }
      },
    });
  }

  const tierLabels = { off: "关闭", conservative: "保守", balanced: "平衡", aggressive: "激进" };

  function applyLayerVisibilityMap(layerVis) {
    if (!layerVis || typeof layerVis !== "object") return false;
    const mapId = state.activeMapId;
    if (!mapId) return false;
    const visForMap = layerVis[mapId];
    if (!visForMap || typeof visForMap !== "object") return false;
    const entry = getActiveMapEntry();
    if (!entry) return false;
    let changed = false;
    for (const l of entry.vector_layers || []) {
      if (l && l.id && typeof visForMap[l.id] === "boolean" && l.visible !== visForMap[l.id]) {
        l.visible = visForMap[l.id];
        changed = true;
      }
    }
    for (const p of entry.png_layers || []) {
      if (p && p.id && typeof visForMap[p.id] === "boolean" && p.visible !== visForMap[p.id]) {
        p.visible = visForMap[p.id];
        changed = true;
      }
    }
    return changed;
  }

  const DEFAULT_GROUND_RING_COLORS = ["#38bdf8", "#e2e8f0", "#fbbf24"];
  const DEFAULT_GROUND_RING_ALPHA = 0.75;

  function clampRangeRingMeters(raw, fallback) {
    if (raw === undefined || raw === null || raw === "") {
      return fallback;
    }
    const n = Number(raw);
    if (!Number.isFinite(n)) return fallback;
    return Math.min(4000, Math.max(0, Math.round(n)));
  }

  function normalizeRangeRingColor(raw, fallback) {
    if (typeof raw !== "string") return fallback;
    const s = raw.trim().toLowerCase();
    if (/^#[0-9a-f]{6}$/.test(s)) return s;
    if (/^#[0-9a-f]{3}$/.test(s)) {
      return `#${s[1]}${s[1]}${s[2]}${s[2]}${s[3]}${s[3]}`;
    }
    return fallback;
  }

  function clampRangeRingAlpha(raw, fallback = DEFAULT_GROUND_RING_ALPHA) {
    if (raw === undefined || raw === null || raw === "") return fallback;
    const n = Number(raw);
    if (!Number.isFinite(n)) return fallback;
    return Math.round(Math.min(1.0, Math.max(0.15, n)) * 100) / 100;
  }

  function applySharedUIState(st) {
    if (!st || typeof st !== "object") return;

    if (typeof st.strategy_tier === "string") {
      const tier = st.strategy_tier;
      strategySeg?.querySelectorAll(".strategy-btn").forEach((b) => {
        b.classList.toggle("active", b.dataset.tier === tier);
      });
      if (strategyStatusBadge) {
        strategyStatusBadge.textContent = tierLabels[tier] || "关闭";
        strategyStatusBadge.className = tier === "off" ? "badge badge-muted" : "badge badge-green";
      }
      tacticalCanvas.setStrategyTier(tier);
    }

    if (typeof st.air_mode === "string") {
      const air = st.air_mode === "on" || st.air_mode === "off" ? st.air_mode : "auto";
      airModeSeg?.querySelectorAll("[data-air-mode]").forEach((b) => {
        b.classList.toggle("active", b.dataset.airMode === air);
      });
      tacticalCanvas.setAirFilterMode(air);
      overlayController?.setAirFilterMode?.(air);
      if (air === "off" && chkFollowPlayer.checked) {
        airFollowCtrl?.enforceGroundOff("remote_air_mode_off");
      }
    }

    if (typeof st.show_allies === "boolean") {
      chkShowAllies.checked = st.show_allies;
      tacticalCanvas.showAllies = st.show_allies;
    }
    if (typeof st.show_enemies === "boolean") {
      chkShowEnemies.checked = st.show_enemies;
      tacticalCanvas.showEnemies = st.show_enemies;
    }
    if (typeof st.show_caps === "boolean") {
      chkShowCaps.checked = st.show_caps;
      tacticalCanvas.showCaps = st.show_caps;
    }
    if (typeof st.show_spawns === "boolean") {
      chkShowSpawns.checked = st.show_spawns;
      tacticalCanvas.showSpawns = st.show_spawns;
    }
    if (typeof st.show_trail === "boolean") {
      chkShowTrail.checked = st.show_trail;
      tacticalCanvas.showTrail = st.show_trail;
    }
    if (typeof st.show_frontline === "boolean") {
      chkShowFrontline.checked = st.show_frontline;
      tacticalCanvas.setShowFrontline(st.show_frontline);
    }
    if (typeof st.show_air_envelopes === "boolean") {
      if (chkShowAirEnvelopes) chkShowAirEnvelopes.checked = st.show_air_envelopes;
      tacticalCanvas.setShowAirEnvelopes(st.show_air_envelopes);
    }
    if (typeof st.show_notch_guides === "boolean") {
      if (chkShowNotchGuides) chkShowNotchGuides.checked = st.show_notch_guides;
      tacticalCanvas.setShowNotchGuides(st.show_notch_guides);
    }
    if (typeof st.show_air_threat_band === "boolean") {
      if (chkShowAirThreatBand) chkShowAirThreatBand.checked = st.show_air_threat_band;
      tacticalCanvas.setShowAirThreatBand(st.show_air_threat_band);
    }
    if (typeof st.show_cas_corridors === "boolean") {
      if (chkShowCasCorridors) chkShowCasCorridors.checked = st.show_cas_corridors;
      tacticalCanvas.setShowCasCorridors(st.show_cas_corridors);
    }
    if (typeof st.bombing_guide_enabled === "boolean") {
      if (chkBombingGuide) chkBombingGuide.checked = st.bombing_guide_enabled;
      tacticalCanvas.setBombingGuideEnabled(st.bombing_guide_enabled);
    }
    if (typeof st.bombing_audio_enabled === "boolean" && chkBombingAudio) {
      chkBombingAudio.checked = st.bombing_audio_enabled;
    }
    if (typeof st.bombing_follow_ingame_marker === "boolean" && chkFollowInGameMarker) {
      chkFollowInGameMarker.checked = st.bombing_follow_ingame_marker;
    }
    if (typeof st.structural_warn_enabled === "boolean") {
      if (chkStructuralWarn) chkStructuralWarn.checked = st.structural_warn_enabled;
      spatialAudio?.applySettings({ structural_warn_enabled: st.structural_warn_enabled });
    }
    if (typeof st.pullup_canopy_enabled === "boolean" && chkPullupCanopy) {
      chkPullupCanopy.checked = st.pullup_canopy_enabled;
    }
    if (typeof st.flight_physics_mode === "string" && selFlightPhysicsMode) {
      selFlightPhysicsMode.value = st.flight_physics_mode;
    }
    if (typeof st.bombing_release_lead_ms === "number" && Number.isFinite(st.bombing_release_lead_ms)) {
      const leadMs = Math.round(Math.min(800, Math.max(0, Number(st.bombing_release_lead_ms))) / 10) * 10;
      if (rangeBombLeadMs && document.activeElement !== rangeBombLeadMs) {
        rangeBombLeadMs.value = String(leadMs);
      }
      if (numBombLeadMs && document.activeElement !== numBombLeadMs) {
        numBombLeadMs.value = String(leadMs);
      }
      if (lblBombLeadMs) lblBombLeadMs.textContent = `${leadMs}ms`;
    }
    if (typeof st.bombing_selected_bomb_id === "string") {
      sidebarBombState.selectedBombId = st.bombing_selected_bomb_id;
    }
    if (st.bombing_bomb_by_vehicle && typeof st.bombing_bomb_by_vehicle === "object") {
      sidebarBombState.bombByVehicle = { ...st.bombing_bomb_by_vehicle };
    }
    if (st.bombing_bombs_by_vehicle && typeof st.bombing_bombs_by_vehicle === "object") {
      sidebarBombState.bombsByVehicle = { ...st.bombing_bombs_by_vehicle };
    }
    renderSidebarBombSelector();
    if (typeof st.bombing_fuze_delay_sec === "number" && selBombFuzeDelay) {
      selBombFuzeDelay.value = String(st.bombing_fuze_delay_sec);
    }
    if (typeof st.bombing_release_key === "string" && selBombReleaseKey) {
      selBombReleaseKey.value = st.bombing_release_key || "Space";
    }
    if (typeof st.bombing_series_key === "string" && selBombSeriesKey) {
      selBombSeriesKey.value = st.bombing_series_key || "";
    }
    if (typeof st.pullup_alert_mode === "string" && selPullupAlertMode) {
      selPullupAlertMode.value = st.pullup_alert_mode;
    }
    if (typeof st.pullup_margin_sec === "number") {
      const pm = Math.min(3.0, Math.max(-0.3, Number(st.pullup_margin_sec)));
      if (rangePullupMargin && document.activeElement !== rangePullupMargin) {
        rangePullupMargin.value = String(pm);
      }
      if (lblPullupMargin) lblPullupMargin.textContent = `${pm.toFixed(1)}s`;
    }
    if (typeof st.ground_compass_mode === "string") {
      compassBar?.setGroundCompassMode?.(st.ground_compass_mode);
    }
    airLoadoutModal?.setBombingUIState(st);
    if (typeof st.air_threat_band_width_pct === "number") {
      const bw = Math.min(30, Math.max(4, Math.round(st.air_threat_band_width_pct)));
      if (rangeAirBandWidth && document.activeElement !== rangeAirBandWidth) {
        rangeAirBandWidth.value = String(bw);
      }
      if (lblAirBandWidth) lblAirBandWidth.textContent = `${bw}%`;
      tacticalCanvas.setAirThreatBandWidth(bw);
    }
    if (typeof st.air_threat_band_offset_pct === "number") {
      const bo = Math.min(30, Math.max(-30, Math.round(st.air_threat_band_offset_pct)));
      if (rangeAirBandOffset && document.activeElement !== rangeAirBandOffset) {
        rangeAirBandOffset.value = String(bo);
      }
      if (lblAirBandOffset) lblAirBandOffset.textContent = `${bo > 0 ? "+" : ""}${bo}%`;
      tacticalCanvas.setAirThreatBandOffset(bo);
    }

    if (typeof st.ally_loss_alert === "boolean") {
      chkAllyLossAlert.checked = st.ally_loss_alert;
      tacticalCanvas.setAllyAlertEnabled(st.ally_loss_alert);
    }
    if (typeof st.show_ground_range_rings === "boolean") {
      const en = st.show_ground_range_rings;
      if (chkShowGroundRangeRings) chkShowGroundRangeRings.checked = en;
      if (groundRangeRingsInputs) groundRangeRingsInputs.classList.toggle("is-disabled", !en);
      if (groundRangeRingsAlphaRow) groundRangeRingsAlphaRow.classList.toggle("is-disabled", !en);
      tacticalCanvas.setShowGroundRangeRings(en);
    }
    if (
      typeof st.ground_range_ring_1_m === "number" ||
      typeof st.ground_range_ring_2_m === "number" ||
      typeof st.ground_range_ring_3_m === "number"
    ) {
      const curCfg = tacticalCanvas.getGroundRangeRingsConfig();
      const r1 = clampRangeRingMeters(st.ground_range_ring_1_m, curCfg.rings[0] ?? 300);
      const r2 = clampRangeRingMeters(st.ground_range_ring_2_m, curCfg.rings[1] ?? 600);
      const r3 = clampRangeRingMeters(st.ground_range_ring_3_m, curCfg.rings[2] ?? 1000);
      if (numGroundRangeRing1 && document.activeElement !== numGroundRangeRing1) {
        numGroundRangeRing1.value = String(r1);
      }
      if (numGroundRangeRing2 && document.activeElement !== numGroundRangeRing2) {
        numGroundRangeRing2.value = String(r2);
      }
      if (numGroundRangeRing3 && document.activeElement !== numGroundRangeRing3) {
        numGroundRangeRing3.value = String(r3);
      }
      tacticalCanvas.setGroundRangeRings([r1, r2, r3]);
    }
    if (
      typeof st.ground_range_ring_1_color === "string" ||
      typeof st.ground_range_ring_2_color === "string" ||
      typeof st.ground_range_ring_3_color === "string"
    ) {
      const curCfg = tacticalCanvas.getGroundRangeRingsConfig();
      const c1 = normalizeRangeRingColor(st.ground_range_ring_1_color, curCfg.colors[0] ?? DEFAULT_GROUND_RING_COLORS[0]);
      const c2 = normalizeRangeRingColor(st.ground_range_ring_2_color, curCfg.colors[1] ?? DEFAULT_GROUND_RING_COLORS[1]);
      const c3 = normalizeRangeRingColor(st.ground_range_ring_3_color, curCfg.colors[2] ?? DEFAULT_GROUND_RING_COLORS[2]);
      if (colorGroundRangeRing1 && document.activeElement !== colorGroundRangeRing1) {
        colorGroundRangeRing1.value = c1;
      }
      if (colorGroundRangeRing2 && document.activeElement !== colorGroundRangeRing2) {
        colorGroundRangeRing2.value = c2;
      }
      if (colorGroundRangeRing3 && document.activeElement !== colorGroundRangeRing3) {
        colorGroundRangeRing3.value = c3;
      }
      tacticalCanvas.setGroundRangeRingColors([c1, c2, c3]);
    }
    if (typeof st.ground_range_ring_alpha === "number") {
      const alpha = clampRangeRingAlpha(st.ground_range_ring_alpha, DEFAULT_GROUND_RING_ALPHA);
      if (rangeGroundRangeRingAlpha && document.activeElement !== rangeGroundRangeRingAlpha) {
        rangeGroundRangeRingAlpha.value = String(alpha);
      }
      if (lblGroundRangeRingAlpha) {
        lblGroundRangeRingAlpha.textContent = `${Math.round(alpha * 100)}%`;
      }
      tacticalCanvas.setGroundRangeRingAlpha(alpha);
    }
    // [SLICE-3E: INTEL TRACKER]
    if (typeof st.intel_tracker_enabled === "boolean") {
      const en = st.intel_tracker_enabled;
      if (chkIntelTrackerEnabled) chkIntelTrackerEnabled.checked = en;
      if (chkOverlayMapIntelTracker) chkOverlayMapIntelTracker.checked = en;
      if (chkOverlayInlineIntelTracker) chkOverlayInlineIntelTracker.checked = en;
      if (chkOverlayModalIntelTracker) chkOverlayModalIntelTracker.checked = en;
      tacticalCanvas.setIntelEnabled?.(en);
      intelRoster?.setEnabled?.(en);
    }
    if (typeof st.ally_loss_sound === "boolean") {
      chkAllyLossSound.checked = st.ally_loss_sound;
    }
    if (typeof st.audio_master_volume === "number") {
      const vol = Math.min(100, Math.max(0, Math.round(st.audio_master_volume)));
      if (rangeAudioVolume && document.activeElement !== rangeAudioVolume) {
        rangeAudioVolume.value = String(vol);
      }
      if (lblAudioVolume) lblAudioVolume.textContent = `${vol}%`;
    }
    if (typeof st.audio_muted === "boolean" && btnAudioMuteAll) {
      btnAudioMuteAll.classList.toggle("is-muted-active", st.audio_muted);
      btnAudioMuteAll.textContent = st.audio_muted ? "已静音" : "静音";
    }
    if (typeof st.danger_zone_sound === "boolean" && chkDangerZoneSound) {
      chkDangerZoneSound.checked = st.danger_zone_sound;
    }
    if (typeof st.flight_alert_sound === "boolean" && chkFlightAlertSound) {
      chkFlightAlertSound.checked = st.flight_alert_sound;
    }
    if (typeof st.voice_alert_enabled === "boolean" && chkVoiceAlert) {
      chkVoiceAlert.checked = st.voice_alert_enabled;
    }
    if (typeof st.audio_output_mode === "string" && selAudioOutputMode) {
      selAudioOutputMode.value = st.audio_output_mode === "all" ? "all" : "auto_single";
    }
    spatialAudio?.applySettings(st);
    refreshAudioOutputStatus();
    if (typeof st.ally_alert_radius_m === "number") {
      const ar = Math.min(300, Math.max(40, Math.round(st.ally_alert_radius_m)));
      if (document.activeElement !== rangeAllyAlertRadius) {
        rangeAllyAlertRadius.value = String(ar);
      }
      lblAllyAlertRadius.textContent = `${ar}m`;
      tacticalCanvas.setAllyAlertRadius(ar);
    }

    if (typeof st.wreck_danger_radius_m === "number") {
      const wr = Math.min(200, Math.max(40, Math.round(st.wreck_danger_radius_m)));
      if (document.activeElement !== rangeWreckDangerRadius) {
        rangeWreckDangerRadius.value = String(wr);
      }
      lblWreckDangerRadius.textContent = `${wr}m`;
      tacticalCanvas.setWreckDangerRadius(wr);
    }
    if (typeof st.danger_zone_mode === "string") {
      const dm = st.danger_zone_mode === "circle" ? "circle" : "intersect";
      dangerZoneModeSeg?.querySelectorAll("[data-danger-mode]").forEach((b) => {
        b.classList.toggle("active", b.dataset.dangerMode === dm);
      });
      tacticalCanvas.setDangerZoneMode(dm);
    }

    if (typeof st.follow_player === "boolean") {
      chkFollowPlayer.checked = st.follow_player;
      tacticalCanvas.setFollowPlayer(st.follow_player);
      airFollowCtrl?.onRemoteFollowChange(st.follow_player);
    }
    if (typeof st.heading_up === "boolean") {
      chkHeadingUp.checked = st.heading_up && st.follow_player !== false;
      if (!chkHeadingUp.checked) headingUpSuspended = false;
      applyHeadingUp();
    }

    let mapOrLayerChanged = false;
    if (st.manual_map_override && st.active_map_id && state.routesConfig?.maps?.[st.active_map_id]) {
      if (state.activeMapId !== st.active_map_id || !state.manualMapOverride) {
        state.activeMapId = st.active_map_id;
        state.manualMapOverride = true;
        if (mapSelect) mapSelect.value = st.active_map_id;
        loadPresetMapImage(st.active_map_id);
        mapOrLayerChanged = true;
      }
    } else if (st.manual_map_override === false && state.manualMapOverride) {
      state.manualMapOverride = false;
      const live = state.latestLive;
      if (live && live.status === "active") {
        const autoId = live.matched_map_id || "";
        if (autoId !== state.activeMapId) {
          state.activeMapId = autoId;
          if (mapSelect) mapSelect.value = autoId;
          loadPresetMapImage(autoId);
          mapOrLayerChanged = true;
        }
      }
    }

    if (applyLayerVisibilityMap(st.layer_visibility) || mapOrLayerChanged) {
      syncCanvasLayers();
      renderLayerLists();
    }

    overlayController?.applySharedUIState(st);
    syncMobileQuickBar();
    tacticalCanvas.markDirty();
  }

  const uiStateSync =
    typeof window.WTUIStateSync === "function"
      ? new window.WTUIStateSync({ onApply: applySharedUIState })
      : null;
  // [SLICE-3E: INTEL TRACKER]
  const intelRoster =
    typeof window.WTIntelRoster === "function"
      ? new window.WTIntelRoster({
          listEl: document.getElementById("intelRosterList"),
          countBadgeEl: document.getElementById("intelCountBadge"),
          airAlertBadgeEl: document.getElementById("intelAirAlertBadge"),
          mockBannerEl: document.getElementById("intelMockBanner"),
          mockBtnEl: document.getElementById("btnIntelMockDemo"),
          mobileBtnEl: btnMobileIntel,
          logModalEl: document.getElementById("intelLogModal"),
          logSummaryEl: document.getElementById("intelLogSummary"),
          logListEl: document.getElementById("intelLogList"),
          logFiltersEl: document.getElementById("intelLogFilters"),
          logRefreshBtnEl: document.getElementById("btnRefreshIntelLog"),
          logCloseBtnEl: document.getElementById("btnCloseIntelLogModal"),
          logFooterCloseBtnEl: document.getElementById("btnCloseIntelLogFooter"),
          onHighlightChange: (enemyId) => {
            tacticalCanvas.setIntelHighlight?.(enemyId);
          },
          onMockAction: (action) => {
            if (action === "start") {
              tacticalCanvas.setIntelEnabled?.(true);
              uiStateSync?.patch({ intel_tracker_enabled: true });
            }
          },
        })
      : null;
  function bindIntelToggleEl(el) {
    if (!el) return;
    el.addEventListener("change", () => {
      const en = Boolean(el.checked);
      if (chkIntelTrackerEnabled) chkIntelTrackerEnabled.checked = en;
      if (chkOverlayMapIntelTracker) chkOverlayMapIntelTracker.checked = en;
      if (chkOverlayInlineIntelTracker) chkOverlayInlineIntelTracker.checked = en;
      if (chkOverlayModalIntelTracker) chkOverlayModalIntelTracker.checked = en;
      tacticalCanvas.setIntelEnabled?.(en);
      intelRoster?.setEnabled?.(en);
      uiStateSync?.patch({ intel_tracker_enabled: en });
    });
  }
  bindIntelToggleEl(chkIntelTrackerEnabled);
  bindIntelToggleEl(chkOverlayMapIntelTracker);
  bindIntelToggleEl(chkOverlayInlineIntelTracker);
  bindIntelToggleEl(chkOverlayModalIntelTracker);
  if (btnOverlayModalIntelMock) {
    btnOverlayModalIntelMock.addEventListener("click", () => {
      intelRoster?.toggleMockDemo?.();
    });
  }
  if (btnMobileIntel) {
    btnMobileIntel.addEventListener("click", () => {
      setSidebarHidden(false);
      setTimeout(() => {
        intelRosterCard?.scrollIntoView?.({ behavior: "smooth", block: "nearest" });
      }, 60);
    });
  }
  overlayController?.setUIStateSync(uiStateSync);
  airLoadoutModal?.setUIStateSync(uiStateSync);

  if (chkShowGroundRangeRings) {
    chkShowGroundRangeRings.addEventListener("change", () => {
      const en = Boolean(chkShowGroundRangeRings.checked);
      if (groundRangeRingsInputs) groundRangeRingsInputs.classList.toggle("is-disabled", !en);
      if (groundRangeRingsAlphaRow) groundRangeRingsAlphaRow.classList.toggle("is-disabled", !en);
      tacticalCanvas.setShowGroundRangeRings(en);
      uiStateSync?.patch({ show_ground_range_rings: en });
    });
  }

  const ringInputs = [
    { el: numGroundRangeRing1, key: "ground_range_ring_1_m", idx: 0, def: 300 },
    { el: numGroundRangeRing2, key: "ground_range_ring_2_m", idx: 1, def: 600 },
    { el: numGroundRangeRing3, key: "ground_range_ring_3_m", idx: 2, def: 1000 },
  ];
  for (const item of ringInputs) {
    if (!item.el) continue;
    item.el.addEventListener("input", () => {
      const rawStr = String(item.el.value || "").trim();
      if (rawStr === "") return;
      const val = clampRangeRingMeters(rawStr, item.def);
      const next = [...tacticalCanvas.getGroundRangeRingsConfig().rings];
      next[item.idx] = val;
      tacticalCanvas.setGroundRangeRings(next);
      uiStateSync?.patch({ [item.key]: val }, { immediate: false });
    });
    item.el.addEventListener("change", () => {
      const rawStr = String(item.el.value || "").trim();
      const val = rawStr === "" ? 0 : clampRangeRingMeters(rawStr, item.def);
      item.el.value = String(val);
      const next = [...tacticalCanvas.getGroundRangeRingsConfig().rings];
      next[item.idx] = val;
      tacticalCanvas.setGroundRangeRings(next);
      uiStateSync?.patch({ [item.key]: val });
    });
  }

  const ringColorInputs = [
    { el: colorGroundRangeRing1, key: "ground_range_ring_1_color", idx: 0, def: DEFAULT_GROUND_RING_COLORS[0] },
    { el: colorGroundRangeRing2, key: "ground_range_ring_2_color", idx: 1, def: DEFAULT_GROUND_RING_COLORS[1] },
    { el: colorGroundRangeRing3, key: "ground_range_ring_3_color", idx: 2, def: DEFAULT_GROUND_RING_COLORS[2] },
  ];
  for (const item of ringColorInputs) {
    if (!item.el) continue;
    item.el.addEventListener("input", () => {
      const col = normalizeRangeRingColor(item.el.value, item.def);
      const next = [...tacticalCanvas.getGroundRangeRingsConfig().colors];
      next[item.idx] = col;
      tacticalCanvas.setGroundRangeRingColors(next);
      uiStateSync?.patch({ [item.key]: col }, { immediate: false });
    });
    item.el.addEventListener("change", () => {
      const col = normalizeRangeRingColor(item.el.value, item.def);
      item.el.value = col;
      const next = [...tacticalCanvas.getGroundRangeRingsConfig().colors];
      next[item.idx] = col;
      tacticalCanvas.setGroundRangeRingColors(next);
      uiStateSync?.patch({ [item.key]: col });
    });
  }

  if (rangeGroundRangeRingAlpha) {
    rangeGroundRangeRingAlpha.addEventListener("input", () => {
      const alpha = clampRangeRingAlpha(rangeGroundRangeRingAlpha.value, DEFAULT_GROUND_RING_ALPHA);
      if (lblGroundRangeRingAlpha) lblGroundRangeRingAlpha.textContent = `${Math.round(alpha * 100)}%`;
      tacticalCanvas.setGroundRangeRingAlpha(alpha);
      uiStateSync?.patch({ ground_range_ring_alpha: alpha }, { immediate: false });
    });
    rangeGroundRangeRingAlpha.addEventListener("change", () => {
      const alpha = clampRangeRingAlpha(rangeGroundRangeRingAlpha.value, DEFAULT_GROUND_RING_ALPHA);
      rangeGroundRangeRingAlpha.value = String(alpha);
      if (lblGroundRangeRingAlpha) lblGroundRangeRingAlpha.textContent = `${Math.round(alpha * 100)}%`;
      tacticalCanvas.setGroundRangeRingAlpha(alpha);
      uiStateSync?.patch({ ground_range_ring_alpha: alpha });
    });
  }

  if (btnResetGroundRangeRings) {
    btnResetGroundRangeRings.addEventListener("click", () => {
      if (numGroundRangeRing1) numGroundRangeRing1.value = "300";
      if (numGroundRangeRing2) numGroundRangeRing2.value = "600";
      if (numGroundRangeRing3) numGroundRangeRing3.value = "1000";
      if (colorGroundRangeRing1) colorGroundRangeRing1.value = DEFAULT_GROUND_RING_COLORS[0];
      if (colorGroundRangeRing2) colorGroundRangeRing2.value = DEFAULT_GROUND_RING_COLORS[1];
      if (colorGroundRangeRing3) colorGroundRangeRing3.value = DEFAULT_GROUND_RING_COLORS[2];
      if (rangeGroundRangeRingAlpha) rangeGroundRangeRingAlpha.value = String(DEFAULT_GROUND_RING_ALPHA);
      if (lblGroundRangeRingAlpha) lblGroundRangeRingAlpha.textContent = "75%";
      tacticalCanvas.setGroundRangeRings([300, 600, 1000]);
      tacticalCanvas.setGroundRangeRingColors([...DEFAULT_GROUND_RING_COLORS]);
      tacticalCanvas.setGroundRangeRingAlpha(DEFAULT_GROUND_RING_ALPHA);
      uiStateSync?.patch({
        ground_range_ring_1_m: 300,
        ground_range_ring_2_m: 600,
        ground_range_ring_3_m: 1000,
        ground_range_ring_1_color: DEFAULT_GROUND_RING_COLORS[0],
        ground_range_ring_2_color: DEFAULT_GROUND_RING_COLORS[1],
        ground_range_ring_3_color: DEFAULT_GROUND_RING_COLORS[2],
        ground_range_ring_alpha: DEFAULT_GROUND_RING_ALPHA,
      });
      showToast("测距环已重置为默认距离、配色与透明度");
    });
  }

  function updateDrawBanner() {
    if (!routeEditor.enabled) {
      drawBanner.classList.add("hidden");
      return;
    }
    drawBanner.classList.remove("hidden");
    const tool = routeEditor.tool;
    const hasDraftLine =
      routeEditor.draft &&
      (routeEditor.draft.kind === "polyline" || routeEditor.draft.kind === "curve") &&
      routeEditor.draft.points.length >= 2;
    btnFinishLineBanner.classList.toggle("hidden", !hasDraftLine);

    if (tool === "browse") {
      drawBannerText.textContent = "浏览模式：左键拖拽平移、滚轮缩放，点击右侧工具开始绘制";
    } else if (tool === "polyline") {
      drawBannerText.textContent = "画折线：左键点击地图落点画线，右键 / Enter / 双击结束当前线段（按住空格或中键拖动平移）";
    } else if (tool === "curve") {
      drawBannerText.textContent = "画曲线：左键连续添加控制点自动平滑插值，右键 / Enter / 双击结束（按住空格或中键拖动平移）";
    } else if (tool === "ellipse") {
      if (routeEditor.draft && routeEditor.draft.kind === "ellipse") {
        drawBannerText.textContent =
          routeEditor.draft.stage === 2
            ? "画椭圆 [第3步]：移动调整短轴宽度，左键点击完成（右键/Esc 取消）"
            : "画椭圆 [第2步]：移动确定倾斜方向与长轴，左键点击锁定（右键/Esc 取消）";
      } else {
        drawBannerText.textContent =
          "画椭圆：1定中心 · 2定方向长轴 · 3定短轴宽度（右键/Esc 取消，空格/中键平移）";
      }
    } else if (tool === "marker") {
      drawBannerText.textContent = "插卡点：左键点击地图放置架枪/卡点标记（按住空格或中键拖动平移）";
    } else if (tool === "zone") {
      drawBannerText.textContent = routeEditor.draft
        ? "交火区：移动鼠标确定范围，再次左键点击完成圆圈（按住空格或中键拖动平移）"
        : "交火区：左键点击确定圆心位置（按住空格或中键拖动平移）";
    }
  }

  function syncCanvasLayers() {
    const entry = getActiveMapEntry();
    if (!entry) {
      tacticalCanvas.setReferenceBounds(null);
      tacticalCanvas.setLayers([], []);
      routeEditor.setLayers([]);
      return;
    }
    tacticalCanvas.setReferenceBounds(
      Array.isArray(entry.physical_hints) && entry.physical_hints.length ? entry.physical_hints[0] : null
    );
    if (!Array.isArray(entry.vector_layers)) entry.vector_layers = [];
    if (!Array.isArray(entry.png_layers)) entry.png_layers = [];

    let vLayers = entry.vector_layers;
    const elemCount = vLayers.reduce((s, l) => s + (Array.isArray(l?.elements) ? l.elements.length : 0), 0);
    if (elemCount === 0 && state.activeMapId) {
      const baseId = state.activeMapId.replace(/_(snow|winter)$/i, "");
      const maps = state.routesConfig.maps || {};
      const baseEntry =
        maps[baseId] ||
        Object.entries(maps).find(([k]) => k.toLowerCase() === baseId.toLowerCase())?.[1];
      if (baseEntry && Array.isArray(baseEntry.vector_layers)) {
        const baseCount = baseEntry.vector_layers.reduce(
          (s, l) => s + (Array.isArray(l?.elements) ? l.elements.length : 0),
          0
        );
        if (baseCount > 0) {
          vLayers = baseEntry.vector_layers;
        }
      }
    }

    const matchedLayout = state.latestLive?.matched_layout || null;
    const liveObjs = state.latestLive?.objects || null;
    if (matchedLayout && matchedLayout.mode && matchedLayout.mode !== "unknown" && window.WTTacticalEngine?.scoreLayerForLayout) {
      vLayers = vLayers
        .slice()
        .sort(
          (a, b) =>
            window.WTTacticalEngine.scoreLayerForLayout(b, matchedLayout, liveObjs) -
            window.WTTacticalEngine.scoreLayerForLayout(a, matchedLayout, liveObjs)
        );
    }

    // Ensure at least one non-empty reference vector layer is visible when switching maps
    const hasVisibleVec = vLayers.some(
      (l) => l && l.visible && Array.isArray(l.elements) && l.elements.length > 0
    );
    if (!hasVisibleVec) {
      const firstNonEmpty = vLayers.find(
        (l) => l && Array.isArray(l.elements) && l.elements.length > 0
      );
      if (firstNonEmpty) {
        firstNonEmpty.visible = true;
      }
    }

    let pLayers = entry.png_layers;
    if (matchedLayout && matchedLayout.mode && matchedLayout.mode !== "unknown" && window.WTTacticalEngine?.scoreLayerForLayout && pLayers.length > 1) {
      pLayers = pLayers
        .slice()
        .sort(
          (a, b) =>
            window.WTTacticalEngine.scoreLayerForLayout(b, matchedLayout, liveObjs) -
            window.WTTacticalEngine.scoreLayerForLayout(a, matchedLayout, liveObjs)
        );
    }

    tacticalCanvas.setLayers(vLayers, pLayers);
    routeEditor.setLayers(entry.vector_layers);
  }

  function populateMapSelect() {
    const maps = state.routesConfig.maps || {};
    const entries = Object.entries(maps);
    mapSelect.innerHTML = "";

    const emptyOpt = document.createElement("option");
    emptyOpt.value = "";
    emptyOpt.textContent = "-- 未选择 / 未识别地图 --";
    mapSelect.appendChild(emptyOpt);

    entries.sort((a, b) => String(a[1].name || a[0]).localeCompare(String(b[1].name || b[0]), "zh-CN"));
    for (const [mapId, entry] of entries) {
      const opt = document.createElement("option");
      opt.value = mapId;
      opt.textContent = entry.name || mapId;
      mapSelect.appendChild(opt);
    }
    mapSelect.value = state.activeMapId || "";
  }

  function renderLayerLists() {
    const entry = getActiveMapEntry();
    vectorLayersList.innerHTML = "";
    pngLayersList.innerHTML = "";
    editLayerSelect.innerHTML = "";

    if (!entry) {
      vectorLayersList.innerHTML = '<div class="empty-hint">请先识别或选择一个预设地图</div>';
      pngLayersList.innerHTML = '<div class="empty-hint">暂无关联地图</div>';
      renderElementsList();
      return;
    }

    const vLayers = entry.vector_layers || [];
    const totalVecElems = vLayers.reduce((s, l) => s + (Array.isArray(l?.elements) ? l.elements.length : 0), 0);
    if (vLayers.length === 0) {
      vectorLayersList.innerHTML = '<div class="empty-hint">当前地图暂无矢量图层，可点击“+ 新建图层”</div>';
    } else {
      if (totalVecElems === 0 && (!Array.isArray(entry.png_layers) || entry.png_layers.length === 0)) {
        const tip = document.createElement("div");
        tip.className = "empty-hint";
        tip.textContent = "该地图暂无内置攻略走线（可点下方“进入绘制”自画或导入 WTMAP 战术码）";
        vectorLayersList.appendChild(tip);
      }
      for (const layer of vLayers) {
        const opt = document.createElement("option");
        opt.value = layer.id;
        opt.textContent = layer.name || layer.id;
        editLayerSelect.appendChild(opt);

        const row = document.createElement("div");
        row.className = "layer-item" + (routeEditor.targetLayerId === layer.id ? " editing-target" : "");

        const chk = document.createElement("input");
        chk.type = "checkbox";
        chk.checked = !!layer.visible;
        chk.title = "显示/隐藏图层";
        chk.addEventListener("change", () => {
          layer.visible = chk.checked;
          syncCanvasLayers();
          if (state.activeMapId && layer.id) {
            uiStateSync?.patch({
              layer_visibility: { [state.activeMapId]: { [layer.id]: chk.checked } },
            });
          }
        });

        const dot = document.createElement("span");
        dot.className = "layer-color-dot";
        dot.style.background = layer.color || "#00e5ff";

        const nameSpan = document.createElement("span");
        nameSpan.className = "layer-name";
        nameSpan.textContent = layer.name || layer.id;
        nameSpan.title = layer.name || layer.id;

        const countSpan = document.createElement("span");
        countSpan.className = "layer-count";
        countSpan.textContent = String((layer.elements || []).length);

        const editBtn = document.createElement("button");
        editBtn.className = "btn-mini";
        editBtn.textContent = "选中";
        editBtn.title = "设为当前绘制目标图层";
        editBtn.addEventListener("click", () => {
          routeEditor.setTargetLayerId(layer.id);
          editLayerSelect.value = layer.id;
          renderLayerLists();
          renderElementsList();
        });

        const delBtn = document.createElement("button");
        delBtn.className = "btn-mini";
        delBtn.textContent = "×";
        delBtn.title = "删除该图层";
        delBtn.addEventListener("click", () => {
          const idx = entry.vector_layers.indexOf(layer);
          if (idx >= 0) {
            entry.vector_layers.splice(idx, 1);
            state.unsavedChanges = true;
            syncCanvasLayers();
            renderLayerLists();
          }
        });

        row.append(chk, dot, nameSpan, countSpan, editBtn, delBtn);
        vectorLayersList.appendChild(row);
      }
      editLayerSelect.value = routeEditor.targetLayerId || (vLayers[0] ? vLayers[0].id : "");
    }

    // Merge configured png_layers with disk-discovered overlays/*.png
    const configuredPngs = Array.isArray(entry.png_layers) ? entry.png_layers : [];
    const seenFiles = new Set(configuredPngs.map((p) => p.file));
    const displayPngs = [...configuredPngs];
    for (const file of state.availableOverlays) {
      if (!seenFiles.has(file)) {
        displayPngs.push({
          id: file,
          name: file.replace(/^overlays\//, ""),
          file,
          opacity: 0.75,
          visible: false,
          _unregistered: true,
        });
      }
    }

    if (displayPngs.length === 0) {
      pngLayersList.innerHTML = '<div class="empty-hint">将透明 PNG 放入 routes/overlays/ 即可在此加载</div>';
    } else {
      for (const pLayer of displayPngs) {
        const card = document.createElement("div");
        card.className = "png-layer-item";

        const top = document.createElement("div");
        top.className = "png-layer-top";

        const lbl = document.createElement("label");
        lbl.className = "switch-label";
        const chk = document.createElement("input");
        chk.type = "checkbox";
        chk.checked = !!pLayer.visible;

        const ensureRegistered = () => {
          if (pLayer._unregistered) {
            delete pLayer._unregistered;
            entry.png_layers.push(pLayer);
          }
        };

        chk.addEventListener("change", () => {
          ensureRegistered();
          pLayer.visible = chk.checked;
          state.unsavedChanges = true;
          syncCanvasLayers();
          if (state.activeMapId && pLayer.id) {
            uiStateSync?.patch({
              layer_visibility: { [state.activeMapId]: { [pLayer.id]: chk.checked } },
            });
          }
        });

        const text = document.createElement("span");
        text.textContent = pLayer.name || pLayer.file;
        lbl.append(chk, text);
        top.appendChild(lbl);

        const opRow = document.createElement("div");
        opRow.className = "png-opacity-row";
        const opLbl = document.createElement("span");
        const opVal = Math.round((pLayer.opacity ?? 0.75) * 100);
        opLbl.textContent = `透明度 ${opVal}%`;
        const slider = document.createElement("input");
        slider.type = "range";
        slider.min = "10";
        slider.max = "100";
        slider.value = String(opVal);
        slider.addEventListener("input", () => {
          ensureRegistered();
          const v = Number(slider.value) / 100;
          pLayer.opacity = v;
          opLbl.textContent = `透明度 ${slider.value}%`;
          state.unsavedChanges = true;
          syncCanvasLayers();
        });

        opRow.append(opLbl, slider);
        card.append(top, opRow);
        pngLayersList.appendChild(card);
      }
    }

    renderElementsList();
  }

  function renderElementsList() {
    layerElementsList.innerHTML = "";
    const entry = getActiveMapEntry();
    if (!entry) return;
    const layer = (entry.vector_layers || []).find((l) => l.id === routeEditor.targetLayerId);
    if (!layer || !Array.isArray(layer.elements) || layer.elements.length === 0) {
      layerElementsList.innerHTML = '<div class="empty-hint">该图层暂无绘制元素</div>';
      return;
    }

    const kindNames = { polyline: "折线", curve: "曲线", ellipse: "椭圆", marker: "卡点", zone: "交火区" };
    layer.elements.forEach((el, idx) => {
      const row = document.createElement("div");
      row.className = "element-row";

      const dot = document.createElement("span");
      dot.className = "element-color-dot";
      dot.style.background = el.color || layer.color || "#00e5ff";

      const lbl = document.createElement("span");
      lbl.className = "element-row-label";
      const kindTxt = kindNames[el.kind] || el.kind;
      lbl.textContent = `#${idx + 1} [${kindTxt}] ${el.label || "未命名"}`;
      lbl.title = lbl.textContent;

      const delBtn = document.createElement("button");
      delBtn.className = "btn-mini btn-warn";
      delBtn.type = "button";
      delBtn.textContent = "删除";
      delBtn.addEventListener("click", (e) => {
        e.stopPropagation();
        tacticalCanvas.setHoveredElement(null, -1);
        routeEditor.deleteElement(idx);
      });

      row.addEventListener("mouseenter", () => tacticalCanvas.setHoveredElement(layer.id, idx));
      row.addEventListener("mouseleave", () => tacticalCanvas.setHoveredElement(null, -1));

      row.append(dot, lbl, delBtn);
      layerElementsList.appendChild(row);
    });
  }

  async function loadRoutes() {
    const resp = await fetch("/api/routes", { cache: "no-cache" });
    if (!resp.ok) throw new Error("无法加载走线配置");
    const data = await resp.json();
    state.routesConfig = data.config || { maps: {} };
    state.availableOverlays = data.available_overlays || [];
    if (
      state.latestLive &&
      state.latestLive.status === "active" &&
      !state.manualMapOverride &&
      !state.activeMapId &&
      state.latestLive.matched_map_id &&
      state.routesConfig.maps?.[state.latestLive.matched_map_id]
    ) {
      state.activeMapId = state.latestLive.matched_map_id;
    }
    populateMapSelect();
    const sharedSt = uiStateSync?.getState();
    if (sharedSt?.manual_map_override && sharedSt.active_map_id && state.routesConfig.maps?.[sharedSt.active_map_id]) {
      state.activeMapId = sharedSt.active_map_id;
      state.manualMapOverride = true;
      if (mapSelect) mapSelect.value = sharedSt.active_map_id;
    }
    if (sharedSt?.layer_visibility) {
      applyLayerVisibilityMap(sharedSt.layer_visibility);
    }
    syncCanvasLayers();
    renderLayerLists();
    renderElementsList();
    if (state.latestLive && state.latestLive.status === "active") {
      const entry = getActiveMapEntry();
      if (entry && entry.name) {
        hudMapName.textContent = entry.name;
      }
    }
  }

  async function saveCurrentMapRoutes() {
    const entry = getActiveMapEntry();
    if (!state.activeMapId || !entry) {
      showToast("请先选择或绑定一个地图后再保存", true);
      return;
    }
    routeEditor.finishLine();
    try {
      const resp = await fetch("/api/routes/save", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          map_id: state.activeMapId,
          map_name: entry.name,
          vector_layers: entry.vector_layers || [],
          png_layers: entry.png_layers || [],
        }),
      });
      const data = await resp.json();
      if (!resp.ok || !data.ok) {
        showToast(data.error || "保存失败", true);
        return;
      }
      state.unsavedChanges = false;
      showToast(`已保存「${entry.name}」的战术走线到本地`);
    } catch (err) {
      showToast(err?.message || "保存请求失败，请检查本地服务连接", true);
    }
  }

  async function saveCurrentMapAsDefaultPreset() {
    const entry = getActiveMapEntry();
    if (!state.activeMapId || !entry) {
      showToast("请先选择或绑定一个地图后再固化预设", true);
      return;
    }
    routeEditor.finishLine();
    const vLayers = Array.isArray(entry.vector_layers) ? entry.vector_layers : [];
    const pLayers = Array.isArray(entry.png_layers) ? entry.png_layers : [];
    const vecCount = vLayers.reduce(
      (sum, l) => sum + (Array.isArray(l?.elements) ? l.elements.length : 0),
      0
    );
    if (vecCount === 0 && pLayers.length === 0) {
      showToast("当前地图暂无可固化的走线或图形，请先绘制或导入战术码", true);
      return;
    }
    for (const layer of vLayers) {
      if (layer && Array.isArray(layer.elements) && layer.elements.length > 0) {
        layer.visible = true;
      }
    }
    try {
      const resp = await fetch("/api/routes/save", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          map_id: state.activeMapId,
          map_name: entry.name,
          vector_layers: vLayers,
          png_layers: pLayers,
          as_default_preset: true,
        }),
      });
      const data = await resp.json();
      if (!resp.ok || !data.ok) {
        showToast(data.error || "固化默认预设失败", true);
        return;
      }
      if (data.map) {
        state.routesConfig.maps[state.activeMapId] = data.map;
      }
      state.unsavedChanges = false;
      syncCanvasLayers();
      renderLayerLists();
      showToast(`已将「${entry.name}」的走线固化为本地默认预设，下次切图自动加载勾选`);
    } catch (err) {
      showToast(err?.message || "固化预设请求失败，请检查本地服务连接", true);
    }
  }

  async function bindSignatureToMap(mapId) {
    const live = state.latestLive;
    if (!live || live.status !== "active" || !live.map_signature) {
      showToast("当前未处于对局中，无法采集底图指纹", true);
      return;
    }
    try {
      const resp = await fetch("/api/maps/bind", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          map_id: mapId,
          signature: live.map_signature,
          physical_hint: live.physical_hint || {},
        }),
      });
      const data = await resp.json();
      if (!resp.ok || !data.ok) {
        showToast(data.error || "绑定失败", true);
        return;
      }
      state.routesConfig = data.config || state.routesConfig;
      state.availableOverlays = data.available_overlays || state.availableOverlays;
      state.activeMapId = mapId;
      state.manualMapOverride = false;
      populateMapSelect();
      syncCanvasLayers();
      renderLayerLists();
      showToast("已绑定当前地图指纹，下次进图将自动秒切");
    } catch (err) {
      showToast(err?.message || "绑定请求失败，请检查本地服务连接", true);
    }
  }

  /**
   * map_obj 数据陈旧时，在 "8 Hz" 徽章旁显示低调的「延迟」提示；恢复即隐藏。
   */
  function syncFreshnessBadge(live) {
    const mapObj = live && live.freshness ? live.freshness.map_obj : null;
    if (!mapObj || mapObj.stale !== true) {
      freshnessBadge.classList.add("hidden");
      return;
    }
    const ageSec =
      typeof mapObj.age_ms === "number" ? Math.max(1, Math.round(mapObj.age_ms / 1000)) : null;
    freshnessBadge.title = ageSec !== null ? `8111 地图对象数据已 ${ageSec}s 未更新` : "8111 地图对象数据延迟";
    freshnessBadge.classList.remove("hidden");
  }

  /**
   * v2.1: 连续 2 秒（约 16 帧）拿不到有效 8111 数据时，在状态栏与待机卡片
   * 醒目提示"被 Steam++ / 代理拦截"，恢复后自动消失。
   */
  let dismissedProxyReason = "";
  function syncProxyCheck(live) {
    if (!proxyWarnBanner) return;
    const pc = live && live.proxy_check ? live.proxy_check : null;
    if (!pc || !pc.proxy_suspected) {
      dismissedProxyReason = "";
      proxyWarnBanner.classList.add("hidden");
      return;
    }
    const reason = pc.reason || "proxy_suspected";
    if (dismissedProxyReason && dismissedProxyReason === reason) {
      return;
    }
    if (proxyWarnText && pc.message) {
      proxyWarnText.textContent = pc.message;
    }
    proxyWarnBanner.classList.remove("hidden");
  }

  if (btnDismissProxyWarn) {
    btnDismissProxyWarn.addEventListener("click", () => {
      const pc = state.latestLive && state.latestLive.proxy_check;
      dismissedProxyReason = (pc && pc.reason) || "proxy_suspected";
      proxyWarnBanner?.classList.add("hidden");
    });
  }

  if (btnProxyRecheck) {
    btnProxyRecheck.addEventListener("click", async () => {
      try {
        btnProxyRecheck.disabled = true;
        const resp = await fetch("/api/proxy_check?refresh=1", { cache: "no-store" });
        if (resp.ok) {
          const pc = await resp.json();
          dismissedProxyReason = "";
          syncProxyCheck({ proxy_check: pc });
          showToast(pc.proxy_suspected ? "仍检测到 8111 代理拦截，请检查白名单" : "8111 端口直连正常", pc.proxy_suspected);
        }
      } catch (_) {
        showToast("重新检测失败", true);
      } finally {
        btnProxyRecheck.disabled = false;
      }
    });
  }

  function syncSourceAlert(live) {
    const alertText = live && live.source_alert ? String(live.source_alert) : "";
    if (!alertText) {
      if (sourceAlertBadge) sourceAlertBadge.classList.add("hidden");
      if (standbyAlert) standbyAlert.classList.add("hidden");
      return;
    }
    if (sourceAlertBadge) {
      sourceAlertBadge.title = alertText;
      sourceAlertBadge.classList.remove("hidden");
    }
    if (standbyAlert) {
      standbyAlert.textContent = alertText;
      standbyAlert.classList.remove("hidden");
    }
    if (Date.now() - (state.sourceAlertToastAt || 0) > 60000) {
      state.sourceAlertToastAt = Date.now();
      showToast(alertText, true);
    }
  }

  function executeTargetAction(action, isLocal) {
    if (action === "next") {
      tacticalCanvas.cycleTarget(1);
    } else if (action === "prev") {
      tacticalCanvas.cycleTarget(-1);
    } else if (action === "clear") {
      tacticalCanvas.clearTargetLock();
    } else {
      return;
    }
    if (isLocal) {
      state.lastLocalTargetAction = { action, ts: Date.now() };
    }
  }

  function consumeTargetControl(live) {
    const tc = live && live.target_control;
    if (!tc || typeof tc.seq !== "number") return;
    if (state.lastControlSeq === null) {
      state.lastControlSeq = tc.seq;
      return;
    }
    if (tc.seq <= state.lastControlSeq) return;
    const actions = Array.isArray(tc.actions) ? tc.actions : [];
    const now = Date.now();
    for (const item of actions) {
      if (!item || typeof item.seq !== "number" || item.seq <= state.lastControlSeq) continue;
      if (
        typeof document.hasFocus === "function" &&
        document.hasFocus() &&
        state.lastLocalTargetAction.action === item.action &&
        now - state.lastLocalTargetAction.ts < 400
      ) {
        continue;
      }
      executeTargetAction(item.action, false);
    }
    state.lastControlSeq = tc.seq;
  }

  let lanAccessUrls = [];
  let lanAccessEntries = [];
  let lanAccessIdx = 0;
  let lanCopyResetTimer = null;
  let netInfoData = null;

  if (!isLocalClient) {
    if (standbyLanBar) standbyLanBar.classList.add("hidden");
    if (sidebarLanBox) sidebarLanBox.classList.add("hidden");
    if (sidebarLanGroup) sidebarLanGroup.classList.add("hidden");
  }

  function formatLanDisplay(idx) {
    const entry = lanAccessEntries[idx];
    if (entry && entry.url) {
      return entry.label ? `[${entry.label}] ${entry.url}` : entry.url;
    }
    return lanAccessUrls[idx] || "";
  }

  function renderQrInto(targetEl, url) {
    if (!targetEl || !url) return;
    if (targetEl.dataset.qrUrl === url) return;
    if (typeof qrcode !== "function") {
      targetEl.textContent = "二维码组件未加载，请手动输入地址";
      return;
    }
    try {
      const qr = qrcode(0, "M");
      qr.addData(url);
      qr.make();
      targetEl.innerHTML = qr.createSvgTag({ cellSize: 4, margin: 6, scalable: true });
      targetEl.dataset.qrUrl = url;
    } catch (_) {
      targetEl.textContent = "二维码生成失败，请手动输入地址";
    }
  }

  function syncOpenQrPanels() {
    const activeUrl = lanAccessUrls[lanAccessIdx] || (netInfoData && netInfoData.primary) || "";
    if (!activeUrl) {
      if (standbyLanQrPanel) standbyLanQrPanel.classList.add("hidden");
      if (sidebarLanQrPanel) sidebarLanQrPanel.classList.add("hidden");
      return;
    }
    if (standbyLanQrPanel && !standbyLanQrPanel.classList.contains("hidden")) {
      renderQrInto(standbyLanQrTarget, activeUrl);
    }
    if (sidebarLanQrPanel && !sidebarLanQrPanel.classList.contains("hidden")) {
      renderQrInto(sidebarLanQrTarget, activeUrl);
    }
  }

  function renderStandbyLanBar(urls, entries) {
    if (!isLocalClient) {
      if (standbyLanBar) standbyLanBar.classList.add("hidden");
      if (sidebarLanBox) sidebarLanBox.classList.add("hidden");
      if (sidebarLanGroup) sidebarLanGroup.classList.add("hidden");
      return;
    }
    if (Array.isArray(entries)) {
      lanAccessEntries = entries.filter((e) => e && typeof e.url === "string" && e.url.trim());
    }
    if (Array.isArray(urls)) {
      lanAccessUrls = urls.filter((u) => typeof u === "string" && u.trim());
    } else if (lanAccessEntries.length > 0 && lanAccessUrls.length === 0) {
      lanAccessUrls = lanAccessEntries.map((e) => e.url);
    }
    if (lanAccessIdx >= lanAccessUrls.length) lanAccessIdx = 0;
    const activeUrl = lanAccessUrls[lanAccessIdx] || "";
    const displayLabel = formatLanDisplay(lanAccessIdx);

    if (standbyLanBar && btnCopyLanUrl) {
      if (!activeUrl) {
        standbyLanBar.classList.add("hidden");
      } else {
        btnCopyLanUrl.textContent = displayLabel;
        standbyLanBar.classList.remove("hidden");
        if (btnSwitchLanUrl) {
          btnSwitchLanUrl.classList.toggle("hidden", lanAccessUrls.length <= 1);
        }
      }
    }
    if (sidebarLanBox && btnSidebarCopyLan) {
      if (!activeUrl) {
        sidebarLanBox.classList.add("hidden");
        if (sidebarLanEmptyHint) sidebarLanEmptyHint.classList.remove("hidden");
      } else {
        btnSidebarCopyLan.textContent = displayLabel;
        sidebarLanBox.classList.remove("hidden");
        if (sidebarLanEmptyHint) sidebarLanEmptyHint.classList.add("hidden");
        if (btnSidebarSwitchLan) {
          btnSidebarSwitchLan.classList.toggle("hidden", lanAccessUrls.length <= 1);
        }
      }
    }
    syncOpenQrPanels();
  }

  async function copyActiveLanUrl() {
    const url = lanAccessUrls[lanAccessIdx];
    if (!url) return;
    const ok = await copyTextToClipboard(url);
    if (ok) {
      clearTimeout(lanCopyResetTimer);
      if (btnCopyLanUrl) btnCopyLanUrl.textContent = "已复制 ✓";
      if (btnSidebarCopyLan) btnSidebarCopyLan.textContent = "已复制 ✓";
      lanCopyResetTimer = setTimeout(() => {
        const displayLabel = formatLanDisplay(lanAccessIdx);
        if (displayLabel) {
          if (btnCopyLanUrl) btnCopyLanUrl.textContent = displayLabel;
          if (btnSidebarCopyLan) btnSidebarCopyLan.textContent = displayLabel;
        }
      }, 1400);
      showToast(`已复制手机访问链接：${url}`, false);
    } else {
      showToast("复制失败，请手动选中复制", true);
    }
  }

  if (btnCopyLanUrl) {
    btnCopyLanUrl.addEventListener("click", copyActiveLanUrl);
  }
  if (btnSidebarCopyLan) {
    btnSidebarCopyLan.addEventListener("click", copyActiveLanUrl);
  }

  function cycleLanUrl() {
    if (lanAccessUrls.length <= 1) return;
    lanAccessIdx = (lanAccessIdx + 1) % lanAccessUrls.length;
    renderStandbyLanBar();
  }

  if (btnSwitchLanUrl) {
    btnSwitchLanUrl.addEventListener("click", cycleLanUrl);
  }
  if (btnSidebarSwitchLan) {
    btnSidebarSwitchLan.addEventListener("click", cycleLanUrl);
  }

  function toggleQrPanel(panelEl, targetEl) {
    if (!isLocalClient || !panelEl) return;
    const willShow = panelEl.classList.contains("hidden");
    if (!willShow) {
      panelEl.classList.add("hidden");
      return;
    }
    const url = lanAccessUrls[lanAccessIdx] || (netInfoData && netInfoData.primary) || "";
    if (!url) {
      showToast("未检测到手机可用地址", true);
      return;
    }
    renderQrInto(targetEl, url);
    panelEl.classList.remove("hidden");
  }

  if (btnStandbyLanQr) {
    btnStandbyLanQr.addEventListener("click", () => toggleQrPanel(standbyLanQrPanel, standbyLanQrTarget));
  }
  if (btnSidebarLanQr) {
    btnSidebarLanQr.addEventListener("click", () => toggleQrPanel(sidebarLanQrPanel, sidebarLanQrTarget));
  }
  if (btnSidebarLanOthers) {
    btnSidebarLanOthers.addEventListener("click", () => {
      if (sidebarLanOthersList) sidebarLanOthersList.classList.toggle("hidden");
    });
  }

  async function refreshNetworkInfo(forceRefresh) {
    if (!isLocalClient) return;
    try {
      const resp = await fetch(forceRefresh ? "/api/network?refresh=1" : "/api/network", {
        cache: "no-store",
      });
      if (!resp.ok) return;
      const data = await resp.json();
      if (data && (Array.isArray(data.lan_urls) || Array.isArray(data.lan_entries))) {
        renderStandbyLanBar(data.lan_urls, data.lan_entries);
      }
    } catch (_) {
      /* ignore network probe error */
    }
  }

  function renderNetOthers(others) {
    if (!sidebarLanOthersList) return;
    sidebarLanOthersList.textContent = "";
    for (const c of others) {
      const row = document.createElement("div");
      row.className = "netinfo-item" + (c.virtual ? " netinfo-item-virtual" : "");

      const code = document.createElement("code");
      code.textContent = c.url;
      row.appendChild(code);

      const meta = document.createElement("span");
      meta.className = "netinfo-iface";
      meta.textContent = [c.iface, c.label].filter(Boolean).join(" · ");
      row.appendChild(meta);

      if (c.virtual) {
        const warn = document.createElement("span");
        warn.className = "netinfo-virtual";
        warn.textContent = "仅本机/容器内部，请在手机上忽略";
        row.appendChild(warn);
      } else if (c.note) {
        const note = document.createElement("span");
        note.className = "netinfo-note";
        note.textContent = c.note;
        row.appendChild(note);
      }
      sidebarLanOthersList.appendChild(row);
    }
  }

  function renderNetInfo(info) {
    if (!isLocalClient) return;
    netInfoData = info || null;
    const candidates = info && Array.isArray(info.candidates) ? info.candidates : [];
    const primary = (info && info.primary) || "";
    const others = candidates.filter((c) => c && typeof c.url === "string" && c.url && c.url !== primary);

    if (btnSidebarLanOthers) {
      btnSidebarLanOthers.classList.toggle("hidden", others.length === 0);
      btnSidebarLanOthers.textContent = `其他 (${others.length})`;
    }
    if (others.length === 0 && sidebarLanOthersList) {
      sidebarLanOthersList.classList.add("hidden");
    }
    renderNetOthers(others);

    // 侧栏/待机页只展示非虚拟地址，避免把 docker/vEthernet 当成手机可访问
    const usable = candidates.filter((c) => c && !c.virtual && typeof c.url === "string" && c.url);
    if (usable.length > 0) {
      renderStandbyLanBar(
        usable.map((c) => c.url),
        usable
      );
    }
  }

  async function refreshNetInfo(forceRefresh) {
    if (!isLocalClient) return;
    try {
      const resp = await fetch(forceRefresh ? "/api/netinfo?refresh=1" : "/api/netinfo", {
        cache: "no-store",
      });
      if (!resp.ok) return;
      renderNetInfo(await resp.json());
    } catch (_) {
      /* 网络探测失败时保持静默，不影响主界面 */
    }
  }

  async function handleLanRefreshClick() {
    if (!isLocalClient) return;
    await Promise.all([refreshNetworkInfo(true), refreshNetInfo(true)]);
    showToast(
      lanAccessUrls.length > 0 ? `已刷新可用地址 (${lanAccessUrls.length} 个)` : "暂未检测到局域网/热点地址",
      lanAccessUrls.length === 0
    );
  }

  if (btnSidebarRefreshLan) {
    btnSidebarRefreshLan.addEventListener("click", handleLanRefreshClick);
  }
  if (btnStandbyLanRefresh) {
    btnStandbyLanRefresh.addEventListener("click", handleLanRefreshClick);
  }

  if (isLocalClient) {
    refreshNetworkInfo(false);
    refreshNetInfo(false);
  }

  function syncSubModeAndLayoutBadges(live) {
    const lc = live && live.lifecycle ? live.lifecycle : null;
    const tel = live && live.telemetry ? live.telemetry : {};
    if (hudSubModeBadge) {
      if (!live || live.status !== "active" || !lc) {
        hudSubModeBadge.classList.add("hidden");
      } else {
        hudSubModeBadge.classList.remove("hidden");
        const isStrikeUcav = Boolean(lc.is_strike_ucav || tel.is_strike_ucav);
        const isReconUav = Boolean(
          lc.is_recon_uav ||
            tel.is_recon_uav ||
            ((lc.is_uav || tel.is_uav) && !isStrikeUcav)
        );
        if (lc.state === "grace_period") {
          const sec = typeof lc.grace_remaining_sec === "number" ? lc.grace_remaining_sec : 40;
          hudSubModeBadge.className = "badge badge-amber";
          hudSubModeBadge.textContent = `重生缓冲 ${sec}s`;
        } else if (lc.is_nuke) {
          hudSubModeBadge.className = "badge badge-delay";
          hudSubModeBadge.textContent = "核弹";
        } else if (isReconUav) {
          hudSubModeBadge.className = "badge badge-cyan";
          hudSubModeBadge.textContent = "[侦察无人机]";
        } else if (isStrikeUcav) {
          hudSubModeBadge.className = "badge badge-cyan";
          hudSubModeBadge.textContent = "攻击无人机";
        } else if (lc.sub_mode === "heli") {
          hudSubModeBadge.className = "badge badge-cyan";
          hudSubModeBadge.textContent = "直升机";
        } else if (lc.sub_mode === "air") {
          hudSubModeBadge.className = "badge badge-cyan";
          hudSubModeBadge.textContent = "固定翼";
        } else {
          hudSubModeBadge.className = "badge badge-muted";
          hudSubModeBadge.textContent = "陆战";
        }
      }
    }
    if (hudLayoutBadge) {
      const lay = live && live.matched_layout ? live.matched_layout : null;
      if (!live || live.status !== "active" || !lay || !lay.mode || lay.mode === "unknown") {
        hudLayoutBadge.classList.add("hidden");
      } else {
        hudLayoutBadge.classList.remove("hidden");
        const modeText = lay.mode === "domination" ? "支配" : lay.mode === "battle" ? "战区" : "单点";
        const scaleText = lay.scale_variant === "compact" ? "·城区" : lay.scale_variant === "large" ? "·大图" : "";
        hudLayoutBadge.textContent = `${modeText}${scaleText}`;
        hudLayoutBadge.title = lay.layout_name || lay.label || "";
      }
    }
  }

  function syncTelemetryHud(live) {
    const tel = (live && live.telemetry) || {};
    const lc = (live && live.lifecycle) || {};
    const subMode = lc.sub_mode || "ground";
    const isStrikeUcav = Boolean(lc.is_strike_ucav || tel.is_strike_ucav);
    const isReconUav = Boolean(
      lc.is_recon_uav ||
        tel.is_recon_uav ||
        ((lc.is_uav || tel.is_uav) && !isStrikeUcav)
    );
    const isFlight = subMode === "heli" || subMode === "air";

    if (hudSpeedLabel) {
      if (isReconUav) {
        hudSpeedLabel.textContent = "空速";
      } else {
        hudSpeedLabel.textContent = subMode === "air" ? (typeof tel.ias_kmh === "number" ? "IAS" : "空速") : subMode === "heli" ? "空速" : "速度";
      }
    }
    const displaySpd = (subMode === "air" || isReconUav) && typeof tel.ias_kmh === "number" ? tel.ias_kmh : tel.speed_kmh;
    if (typeof displaySpd === "number" && !Number.isNaN(displaySpd)) {
      hudSpeedValue.textContent = String(displaySpd);
    } else {
      hudSpeedValue.textContent = "--";
    }

    if (!isFlight && !isReconUav && tel.gear !== null && tel.gear !== undefined && tel.gear !== "") {
      hudGearBadge.textContent = `G${tel.gear}`;
      hudGearBadge.classList.remove("hidden");
    } else {
      hudGearBadge.classList.add("hidden");
    }

    if (hudAltWrap && hudAltValue) {
      const hasValidRadio =
        typeof tel.radio_alt_m === "number" &&
        Number.isFinite(tel.radio_alt_m) &&
        tel.radio_alt_m >= 0 &&
        tel.radio_alt_m <= 1550 &&
        tel.radio_alt_valid !== false;
      const altVal = hasValidRadio ? tel.radio_alt_m : tel.altitude_m;
      if ((isFlight || isReconUav) && typeof altVal === "number") {
        if (hudAltLabel) hudAltLabel.textContent = hasValidRadio ? "AGL" : "ALT";
        hudAltValue.textContent = `${Math.round(altVal)}m`;
        hudAltWrap.classList.remove("hidden");
      } else {
        hudAltWrap.classList.add("hidden");
      }
    }
    if (hudClimbWrap && hudClimbValue) {
      if (isFlight && !isReconUav && typeof tel.climb_mps === "number") {
        const sign = tel.climb_mps > 0 ? "+" : "";
        hudClimbValue.textContent = `${sign}${tel.climb_mps.toFixed(1)}m/s`;
        hudClimbWrap.classList.remove("hidden");
      } else {
        hudClimbWrap.classList.add("hidden");
      }
    }
    if (hudThrottleWrap && hudThrottleValue) {
      const val = subMode === "heli" && typeof tel.collective_pct === "number" ? tel.collective_pct : tel.throttle_pct;
      if (isFlight && !isReconUav && typeof val === "number") {
        if (hudThrottleLabel) hudThrottleLabel.textContent = subMode === "heli" && typeof tel.collective_pct === "number" ? "总距" : "油门";
        hudThrottleValue.textContent = `${Math.round(val)}%`;
        hudThrottleWrap.classList.remove("hidden");
      } else {
        hudThrottleWrap.classList.add("hidden");
      }
    }

    const objs = Array.isArray(live?.objects) ? live.objects : [];
    const hasCaptureZone = objs.some((o) => o && o.role === "capture_zone");
    const hasGroundSpawn = objs.some(
      (o) =>
        o &&
        (o.role === "spawn_ally" || o.role === "spawn_enemy") &&
        !/(fighter|bomber|assault|heli|airfield)/i.test(`${o.icon || ""} ${o.type || ""}`)
    );
    const isCasMode =
      isFlight &&
      !isReconUav &&
      (hasCaptureZone ||
        hasGroundSpawn ||
        (!tacticalCanvas.airModeActive && tacticalCanvas._lockedBattleMode === "ground"));
    flightHud?.update(live, { isCasMode, hasCaptureZone });
    const ccrpState = flightHud?.getCcrpState?.() || null;
    compassBar?.setCcrpState?.(ccrpState);

    if (live && live.status === "active" && isFlight && !isReconUav && spatialAudio) {
      if (!tel.pullup_risk) {
        spatialAudio.resetPullupRisk();
      }
      if (tel.pullup_risk || tel.high_g_risk || tel.stall_risk || tel.overspeed_risk) {
        spatialAudio.triggerFlightAlert("flight_risk", tel, false);
      } else {
        if ((tel.overheat_level === "critical" || tel.engine_overheat) && tel.physics_mode_effective !== "ab") {
          spatialAudio.triggerFlightAlert("flight_overheat", tel, false);
        }
        if (tel.fuel_low) {
          spatialAudio.triggerFlightAlert("flight_fuel", tel, false);
        }
      }
      if (!tel.pullup_risk && subMode === "air" && !lc.is_uav && !isStrikeUcav && !isReconUav) {
        spatialAudio.updateBombingCue(live.bombing_guidance, tel, ccrpState);
      } else {
        spatialAudio.resetBombingCue();
      }
    } else if (spatialAudio) {
      spatialAudio.resetPullupRisk();
      spatialAudio.resetBombingCue();
    }
  }

  function updateUIWithState(live) {
    state.latestLive = live;
    if (live && live.ui_state) {
      uiStateSync?.handleRemoteState(live.ui_state);
    }
    // [SLICE-3E: INTEL TRACKER]
    if (live && live.intel_tracker) {
      tacticalCanvas.setIntelState?.(live.intel_tracker);
      intelRoster?.update?.(live.intel_tracker);
    }
    if (live && live.match_id) {
      airFollowCtrl?.onMatchIdChange(live.match_id);
    }
    overlayController?.onLiveState(live);
    airLoadoutModal?.onLiveState(live);
    const liveLc = live && live.lifecycle ? live.lifecycle : null;
    const isFixedWing = Boolean(
      live &&
        live.status === "active" &&
        liveLc &&
        liveLc.sub_mode === "air" &&
        !liveLc.is_uav
    );
    const liveVeh = live && live.telemetry && typeof live.telemetry.vehicle_type === "string" ? live.telemetry.vehicle_type.trim() : "";
    const envDisp = live && live.air_envelope && live.air_envelope.display_name ? live.air_envelope.display_name : "";
    if (isFixedWing && liveVeh) {
      sidebarBombState.isFixedWing = true;
      if (envDisp) sidebarBombState.aircraftName = envDisp;
      if (liveVeh !== sidebarBombState.modelRaw) {
        refreshSidebarBombsForModel(liveVeh);
      } else {
        renderSidebarBombSelector();
      }
    } else if (sidebarBombState.isFixedWing || sidebarBombState.modelRaw !== "") {
      sidebarBombState.isFixedWing = false;
      sidebarBombState.modelRaw = "";
      sidebarBombState.modelKey = "";
      sidebarBombState.aircraftName = "";
      sidebarBombState.ironRecommended = [];
      sidebarBombState.defaultBombId = "";
      sidebarBombState.lastSig = "";
      renderSidebarBombSelector();
    }
    if (spatialAudio) {
      spatialAudio.setOverlayRunning(Boolean(live?.overlay?.running));
      refreshAudioOutputStatus();
    }
    if (live && live.status === "active" && live.telemetry && live.telemetry.is_nuke) {
      const mSeq = live.match && typeof live.match.seq === "number" ? live.match.seq : 0;
      if (state.nukeNotifiedMatchSeq !== mSeq) {
        state.nukeNotifiedMatchSeq = mSeq;
        fetch("/api/overlay/achievement", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            tier: "legendary",
            title: "末日审判 · 战术核弹起飞",
            subtitle: "检测到核载机升空 · 祝武运昌隆",
            badge: "NUCLEAR",
            duration_ms: 5000,
          }),
        }).catch(() => {});
      }
    }
    syncProxyCheck(live);
    if (isLocalClient && lanAccessUrls.length === 0 && live && live.network && (Array.isArray(live.network.lan_urls) || Array.isArray(live.network.lan_entries))) {
      renderStandbyLanBar(live.network.lan_urls, live.network.lan_entries);
    }
    consumeTargetControl(live);

    if (!state.defaultsApplied && live.ui_defaults) {
      state.defaultsApplied = true;
      const d = live.ui_defaults;
      state.pollMs = Math.max(80, Math.round(1000 / (Number(d.poll_hz) || 8)));
      syncPollRateBadge();
      if (!uiStateSync?.getState()) {
        chkShowAllies.checked = d.show_allies !== false;
        chkShowEnemies.checked = d.show_enemies !== false;
        chkShowCaps.checked = d.show_caps !== false;
        chkShowSpawns.checked = d.show_spawns !== false;
        tacticalCanvas.showAllies = chkShowAllies.checked;
        tacticalCanvas.showEnemies = chkShowEnemies.checked;
        tacticalCanvas.showCaps = chkShowCaps.checked;
        tacticalCanvas.showSpawns = chkShowSpawns.checked;
      }
      tacticalCanvas.setTrailMaxLength(d.player_trail_length || 45);
      tacticalCanvas.markDirty();
    }

    const lc = live && live.lifecycle ? live.lifecycle : null;
    if (lc && lc.ended_match && lc.ended_match.match_id && lc.ended_match.match_id !== lastSettledMatchId) {
      if (matchStats.active && (!matchStats.matchId || matchStats.matchId === lc.ended_match.match_id)) {
        lastSettledMatchId = lc.ended_match.match_id;
        matchStats.selfDeaths = typeof lc.ended_match.self_deaths === "number" ? lc.ended_match.self_deaths : matchStats.selfDeaths;
        matchStats.hudKills = typeof lc.ended_match.hud_kills === "number" ? lc.ended_match.hud_kills : 0;
        matchStats.hudHitsTaken = typeof lc.ended_match.hud_hits_taken === "number" ? lc.ended_match.hud_hits_taken : 0;
        matchStats.hudHitsDealt = typeof lc.ended_match.hud_hits_dealt === "number" ? lc.ended_match.hud_hits_dealt : 0;
        matchStats.hudResult = lc.ended_match.hud_result || "";
        matchStats.subModesUsed = Array.isArray(lc.ended_match.sub_modes_used) ? lc.ended_match.sub_modes_used : [];
        settleCurrentMatch(false);
      }
    }

    const isActive = live.status === "active" && live.in_match !== false;

    if (!isActive) {
      let shouldClearMap = true;
      if (matchStats.active) {
        if (lc && lc.state === "grace_period") {
          shouldClearMap = false;
        } else {
          // Backend has already settled/exited to standby (1.2s map_info invalid debounce): settle & clear immediately.
          settleCurrentMatch(false);
        }
      }
      freshnessBadge.classList.add("hidden");
      syncSourceAlert(live);
      syncSubModeAndLayoutBadges(live);
      syncTelemetryHud(live);
      hudStatusDot.className = "status-dot standby";
      hudMatchBadge.className = "badge badge-amber";
      hudMatchBadge.textContent = state.previewOffline ? "离线预览" : "待机";
      sidebarMatchState.className = "badge badge-amber";
      sidebarMatchState.textContent = "未在对局";
      btnBindCurrentMap.disabled = true;
      mapMetaInfo.textContent = "底图指纹: -- | 物理尺寸: --";

      if (!state.previewOffline) {
        // [SLICE-3E: INTEL TRACKER] Allow offline mock demo to render directly on canvas
        const intelMockActive = Boolean(live?.intel_tracker?.mock_active);
        if (intelMockActive) {
          standbyOverlay.classList.add("hidden");
          tacticalCanvas.setStandbyPaused(false);
          hudMapName.textContent = "战报态势追踪 · 离线模拟演练";
          hudMatchBadge.className = "badge badge-cyan";
          hudMatchBadge.textContent = "演练中";
        } else {
          if (standbyOverlay.classList.contains("hidden")) {
            standbyOverlay.classList.remove("hidden");
          }
          hudMapName.textContent = "等待对局...";
          if (standbySubtitle.dataset.mode !== "listening") {
            standbySubtitle.dataset.mode = "listening";
            standbySubtitle.innerHTML = "正在监听 <code>http://localhost:8111/</code>，进入战局后将自动识别地图并切换战术走线。";
          }
          const keepOverlayMinimapAlive = Boolean(overlayController && overlayController.isOverlayMode);
          tacticalCanvas.setStandbyPaused(!keepOverlayMinimapAlive);
        }
      } else {
        standbyOverlay.classList.add("hidden");
        tacticalCanvas.setStandbyPaused(false);
        const entry = getActiveMapEntry();
        hudMapName.textContent = entry ? entry.name : "离线走线预览";
      }

      if (shouldClearMap) {
        if (state.lastGeneration !== null || state.lastSignature || state.lastViewSignature) {
          state.lastGeneration = null;
          state.lastSignature = "";
          state.lastViewSignature = "";
          state.lastMapImgVersion = 0;
          tacticalCanvas.clearMapImage();
          tacticalCanvas.resetViewportCaches();
          tacticalCanvas.clearPlayerTrail();
          tacticalCanvas.clearTargetLock();
          tacticalCanvas.resetBattleModeLock();
        }
        tacticalCanvas.updateLiveState({ objects: [], map_info: null, in_match: false });
      }
      syncMobileQuickBar();
      return;
    }

    // Active match (including 40s grace_period)!
    tacticalCanvas.setStandbyPaused(false);
    state.previewOffline = false;
    standbyOverlay.classList.add("hidden");
    hudStatusDot.className = live.mock_mode ? "status-dot mock" : "status-dot active";

    syncFreshnessBadge(live);
    syncSourceAlert(live);
    syncSubModeAndLayoutBadges(live);

    const sameSession = Boolean(
      matchStats.active &&
        window.WTTacticalEngine?.shouldContinueSameMatch?.(matchStats, live, Date.now())
    );
    if (sameSession) {
      matchStats.standbySinceTs = 0;
    }

    const matchSeq = live.match && typeof live.match.seq === "number" ? live.match.seq : null;
    const matchSeqChanged = matchSeq !== null && matchSeq !== state.lastMatchSeq;
    if (matchSeqChanged) {
      if (matchStats.active && !sameSession) {
        settleCurrentMatch(false);
      } else if (sameSession) {
        matchStats.lastPos = null;
        matchStats.lastPosTs = 0;
      }
      state.lastMatchSeq = matchSeq;
      if (!sameSession) {
        tacticalCanvas.clearPlayerTrail();
        tacticalCanvas.clearWaypoint();
        tacticalCanvas.clearTargetLock();
      }
    }

    // Sync normalized crop fallback [u0, v0, u1, v1] for air->ground transitions
    if (!state.manualMapOverride) {
      tacticalCanvas.setMapImageCrop(live.map_img_crop || [0, 0, 1, 1]);
    } else {
      tacticalCanvas.setMapImageCrop([0, 0, 1, 1]);
    }

    const genChanged = live.map_generation !== state.lastGeneration;
    const sigChanged = Boolean(live.map_signature) && live.map_signature !== state.lastSignature;
    const curViewSig = String(live.map_view_signature || "");
    const curImgVer = typeof live.map_img_version === "number" ? live.map_img_version : 0;
    const viewChanged = Boolean(curViewSig && state.lastViewSignature && curViewSig !== state.lastViewSignature);
    const imgVerChanged = curImgVer > 0 && state.lastMapImgVersion > 0 && curImgVer !== state.lastMapImgVersion;

    const sameLifecycleMatch = Boolean(
      matchStats.active &&
        matchStats.matchId &&
        lc &&
        lc.match_id &&
        matchStats.matchId === lc.match_id
    );
    if ((genChanged || sigChanged) && matchStats.active && !sameSession && !sameLifecycleMatch) {
      settleCurrentMatch(false);
    }

    const isNewMapReload = !sameSession && (genChanged || sigChanged || matchSeqChanged);
    const isViewportSwitch = sameSession && (viewChanged || imgVerChanged || sigChanged);

    if (isNewMapReload) {
      state.manualMapOverride = false;
      if (!live.matched_map_id) {
        state.activeMapId = "";
        mapSelect.value = "";
        syncCanvasLayers();
        renderLayerLists();
      }
    }

    // Reload live 8111 map image on new match OR viewport switch (air <-> ground scale), never splitting MatchID
    if (isNewMapReload || isViewportSwitch || (!state.lastSignature && live.map_signature)) {
      state.lastGeneration = live.map_generation;
      state.lastSignature = live.map_signature || "";
      if (isNewMapReload) {
        tacticalCanvas.clearPlayerTrail();
        tacticalCanvas.clearWaypoint();
        tacticalCanvas.clearTargetLock();
        tacticalCanvas.resetBattleModeLock();
      } else if (isViewportSwitch) {
        tacticalCanvas.resetViewportCaches();
        matchStats.lastPos = null;
        matchStats.lastPosTs = 0;
        visualVerifySig = "";
        if (!live.matched_map_id) {
          state.manualMapOverride = false;
        }
      }
      if (!state.manualMapOverride) {
        loadLiveMapImage(live);
      }
    }
    state.lastViewSignature = curViewSig;
    state.lastMapImgVersion = curImgVer;

    if (
      !live.matched_map_id &&
      !state.manualMapOverride &&
      live.map_signature &&
      Array.isArray(live.candidates) &&
      live.candidates.length > 0
    ) {
      scheduleVisualCandidateVerify(live);
    }

    // Auto-select matched map unless user manually picked another map for this match
    if (!state.manualMapOverride) {
      const targetId = live.matched_map_id || "";
      if (targetId && state.routesConfig.maps?.[targetId] && state.activeMapId !== targetId) {
        state.activeMapId = targetId;
        mapSelect.value = targetId;
        syncCanvasLayers();
        renderLayerLists();
      } else if (!targetId && !state.activeMapId) {
        syncCanvasLayers();
      }
    }

    const entry = getActiveMapEntry();
    const tm = live.terrain_map || null;
    const terrainDisplayName = tm ? String(tm.name_zh || tm.name_en || tm.level_id || "").trim() : "";
    const resolvedHudMapName = entry ? entry.name : terrainDisplayName || "未识别地图（可在右侧绑定）";
    hudMapName.textContent = resolvedHudMapName;
    if (entry && entry.name) {
      maybeNotifyPainMap(entry.name, live);
    } else if (terrainDisplayName) {
      maybeNotifyPainMap(terrainDisplayName, live);
    }

    if (live.mock_mode) {
      hudMatchBadge.className = "badge badge-cyan";
      hudMatchBadge.textContent = "演习模拟";
    } else if (state.manualMapOverride) {
      hudMatchBadge.className = "badge badge-cyan";
      hudMatchBadge.textContent = "手动切换";
    } else if (live.match_type === "exact" || live.match_type === "terrain_index") {
      hudMatchBadge.className = "badge badge-green";
      hudMatchBadge.textContent = "自动识别";
    } else if (tm && terrainDisplayName) {
      hudMatchBadge.className = "badge badge-cyan";
      hudMatchBadge.textContent = "精准认图";
    } else if (live.match_type === "physical") {
      hudMatchBadge.className = "badge badge-cyan";
      hudMatchBadge.textContent = "尺寸匹配";
    } else {
      hudMatchBadge.className = "badge badge-amber";
      hudMatchBadge.textContent = "未绑定";
    }

    sidebarMatchState.className = hudMatchBadge.className;
    sidebarMatchState.textContent = hudMatchBadge.textContent;
    btnBindCurrentMap.disabled = !live.map_signature;

    const hint = live.physical_hint || {};
    const sizeText = hint.width_m ? `${Math.round(hint.width_m)}×${Math.round(hint.height_m)}m` : "--";
    const sigText = live.map_signature ? `#${live.map_signature.slice(0, 10)}` : "--";
    mapMetaInfo.textContent = `底图指纹: ${sigText} | 尺寸: ${sizeText}`;

    syncTelemetryHud(live);

    tacticalCanvas.updateLiveState(live);
    updateMatchStatsFromLive(live, entry);
    syncMobileQuickBar();
  }

  let pollTimer = null;
  let pollInFlight = false;
  let lastAppliedStateSeq = 0;
  let lastAppliedServerTs = 0;
  let pendingLiveState = null;
  let liveFlushRafId = 0;
  let sseSource = null;
  let sseConnected = false;
  let sseReconnectTimer = null;

  function getAdaptivePollMs() {
    const mobile = isMobileClient();
    if (document.hidden) {
      return mobile ? 1500 : 400;
    }
    if (mobile) {
      const active = state.latestLive && state.latestLive.status === "active";
      return active ? Math.max(250, state.pollMs) : 800;
    }
    return state.pollMs;
  }

  function syncPollRateBadge() {
    if (!pollRateBadge) return;
    if (sseConnected) {
      pollRateBadge.textContent = "SSE 实时";
      return;
    }
    const ms = getAdaptivePollMs();
    const hz = Math.max(1, Math.round(1000 / ms));
    pollRateBadge.textContent = `${hz} Hz`;
  }

  function flushPendingLiveState() {
    liveFlushRafId = 0;
    const next = pendingLiveState;
    pendingLiveState = null;
    if (next) {
      updateUIWithState(next);
    }
  }

  function enqueueLiveState(live) {
    if (!live || typeof live !== "object") return;
    const seq = typeof live.state_seq === "number" ? live.state_seq : 0;
    const srvTs = typeof live.server_ts_ms === "number" ? live.server_ts_ms : 0;
    if (seq > 0) {
      if (seq <= lastAppliedStateSeq) {
        if (srvTs > lastAppliedServerTs + 1000 && seq < lastAppliedStateSeq) {
          // Backend restarted and state_seq reset from 1; recover without page reload
          lastAppliedStateSeq = seq;
          lastAppliedServerTs = srvTs;
        } else {
          return; // Drop stale / out-of-order frame
        }
      } else {
        lastAppliedStateSeq = seq;
        if (srvTs > 0) {
          lastAppliedServerTs = srvTs;
        }
      }
    } else if (srvTs > 0) {
      if (srvTs < lastAppliedServerTs) {
        return;
      }
      lastAppliedServerTs = srvTs;
    }
    pendingLiveState = live;
    if (!liveFlushRafId) {
      liveFlushRafId = requestAnimationFrame(flushPendingLiveState);
    }
  }

  function scheduleNextSerialPoll() {
    clearTimeout(pollTimer);
    if (sseConnected) return;
    pollTimer = setTimeout(pollLoop, getAdaptivePollMs());
  }

  async function pollLoop() {
    if (pollInFlight || sseConnected) return;
    pollInFlight = true;
    clearTimeout(pollTimer);
    try {
      const resp = await fetch("/api/state", { cache: "no-store" });
      if (resp.ok) {
        const live = await resp.json();
        enqueueLiveState(live);
      } else {
        hudStatusDot.className = "status-dot offline";
        freshnessBadge.classList.add("hidden");
      }
    } catch (_) {
      hudStatusDot.className = "status-dot offline";
      freshnessBadge.classList.add("hidden");
      if (standbySubtitle.dataset.mode !== "offline") {
        standbySubtitle.dataset.mode = "offline";
        standbySubtitle.textContent = "与后端服务断开连接，正在重连...";
      }
    } finally {
      pollInFlight = false;
      syncPollRateBadge();
      scheduleNextSerialPoll();
    }
  }

  function startStateStream() {
    if (typeof window.EventSource !== "function") {
      pollLoop();
      return;
    }
    if (sseSource) {
      try { sseSource.close(); } catch (_) {}
      sseSource = null;
    }
    clearTimeout(sseReconnectTimer);
    try {
      const es = new EventSource("/api/stream");
      sseSource = es;
      es.addEventListener("open", () => {
        sseConnected = true;
        clearTimeout(pollTimer);
        syncPollRateBadge();
        uiStateSync?.fetchInitial();
      });
      es.addEventListener("ui_state", (evt) => {
        if (!evt || !evt.data) return;
        try {
          const st = JSON.parse(evt.data);
          uiStateSync?.handleRemoteState(st, { source: "sse" });
        } catch (_) {
          /* ignore malformed ui_state payload */
        }
      });
      es.addEventListener("state", (evt) => {
        if (!evt || !evt.data) return;
        try {
          const live = JSON.parse(evt.data);
          enqueueLiveState(live);
        } catch (_) {
          /* ignore malformed SSE payload */
        }
      });
      es.addEventListener("error", () => {
        sseConnected = false;
        syncPollRateBadge();
        scheduleNextSerialPoll();
        if (es.readyState === EventSource.CLOSED) {
          try { es.close(); } catch (_) {}
          sseSource = null;
          clearTimeout(sseReconnectTimer);
          sseReconnectTimer = setTimeout(startStateStream, 2000);
        }
      });
    } catch (_) {
      sseConnected = false;
      pollLoop();
    }
  }

  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) {
      tacticalCanvas.markDirty();
      if (!sseConnected) {
        clearTimeout(pollTimer);
        pollLoop();
      }
    } else {
      syncPollRateBadge();
    }
  });

  function syncSidebarBackdrop() {
    if (!sidebarBackdrop) return;
    const openOnMobile = isMobileClient() && !appShell.classList.contains("sidebar-hidden");
    sidebarBackdrop.classList.toggle("hidden", !openOnMobile);
  }

  function toggleSidebarHidden() {
    const hidden = appShell.classList.toggle("sidebar-hidden");
    btnRestoreSidebar.classList.toggle("hidden", !hidden);
    state.sidebarAutoHidden = false;
    syncSidebarBackdrop();
    setTimeout(() => tacticalCanvas.resize(), 200);
  }

  if (sidebarBackdrop) {
    sidebarBackdrop.addEventListener("click", () => {
      if (!appShell.classList.contains("sidebar-hidden")) {
        toggleSidebarHidden();
      }
    });
  }

  function applyResponsiveLayout() {
    syncDeviceClasses();
    const narrow = isMobileClient();
    const wasNarrow = state.wasNarrow;
    state.wasNarrow = narrow;
    const hidden = appShell.classList.contains("sidebar-hidden");

    if (narrow && wasNarrow !== true) {
      if (!hidden) {
        appShell.classList.add("sidebar-hidden");
        btnRestoreSidebar.classList.remove("hidden");
        state.sidebarAutoHidden = true;
        setTimeout(() => tacticalCanvas.resize(), 200);
      }
      syncSidebarBackdrop();
      syncMobileQuickBar();
      return;
    }

    if (!narrow && wasNarrow === true && hidden && state.sidebarAutoHidden) {
      appShell.classList.remove("sidebar-hidden");
      btnRestoreSidebar.classList.add("hidden");
      state.sidebarAutoHidden = false;
      setTimeout(() => tacticalCanvas.resize(), 200);
    }
    syncSidebarBackdrop();
    syncMobileQuickBar();
  }

  let layoutTimer = null;
  window.addEventListener("resize", () => {
    clearTimeout(layoutTimer);
    layoutTimer = setTimeout(applyResponsiveLayout, 120);
  });
  applyResponsiveLayout();

  function toggleFullscreen() {
    if (!document.fullscreenElement) {
      document.documentElement.requestFullscreen?.().catch(() => {});
    } else {
      document.exitFullscreen?.().catch(() => {});
    }
  }

  // ---- Heading-up (车头朝上) helpers ----
  function syncHeadingUpHint() {
    const on = chkHeadingUp.checked && !headingUpSuspended;
    headingUpHint.textContent = on ? "车头 ↑" : "正北 ↑";
    headingUpHint.className = on ? "badge badge-cyan" : "badge badge-muted";
  }

  function applyHeadingUp() {
    tacticalCanvas.setHeadingUp(chkHeadingUp.checked && !headingUpSuspended);
    syncHeadingUpHint();
  }

  function suspendHeadingUpForEditor() {
    if (!chkHeadingUp.checked) return;
    headingUpSuspended = true;
    tacticalCanvas.setHeadingUp(false, true); // snap north: drawing must stay pixel-accurate
    syncHeadingUpHint();
  }

  function resumeHeadingUpAfterEditor() {
    if (!headingUpSuspended) return;
    headingUpSuspended = false;
    applyHeadingUp();
  }

  // Event bindings
  btnHideSidebar.addEventListener("click", toggleSidebarHidden);
  btnRestoreSidebar.addEventListener("click", toggleSidebarHidden);
  btnFullscreen.addEventListener("click", toggleFullscreen);
  btnResetView.addEventListener("click", () => {
    tacticalCanvas.resetView();
    if (isMobileClient() && !appShell.classList.contains("sidebar-hidden")) {
      toggleSidebarHidden();
    }
  });

  chkFollowPlayer.addEventListener("change", () => {
    tacticalCanvas.setFollowPlayer(chkFollowPlayer.checked);
    airFollowCtrl?.onUserManualFollowChange(chkFollowPlayer.checked);
    if (!chkFollowPlayer.checked && chkHeadingUp.checked) {
      chkHeadingUp.checked = false;
      headingUpSuspended = false;
      tacticalCanvas.setHeadingUp(false);
      syncHeadingUpHint();
      showToast("车头朝上需要跟随玩家，已自动关闭");
    }
    if (uiStateSync) {
      uiStateSync.patch({
        follow_player: chkFollowPlayer.checked,
        heading_up: chkHeadingUp.checked,
      });
    } else {
      overlayController?.syncTacticalPrefs({
        minimap_follow_player: chkFollowPlayer.checked,
        minimap_heading_up: chkHeadingUp.checked,
      });
    }
    syncMobileQuickBar();
  });

  chkHeadingUp.addEventListener("change", () => {
    if (chkHeadingUp.checked) {
      if (!chkFollowPlayer.checked) {
        chkFollowPlayer.checked = true;
        tacticalCanvas.setFollowPlayer(true);
      }
      // Entering the editor while heading-up stays suspended until drawing ends.
      if (routeEditor.enabled) headingUpSuspended = true;
    } else {
      headingUpSuspended = false;
    }
    applyHeadingUp();
    if (uiStateSync) {
      uiStateSync.patch({
        follow_player: chkFollowPlayer.checked,
        heading_up: chkHeadingUp.checked,
      });
    } else {
      overlayController?.syncTacticalPrefs({
        minimap_follow_player: chkFollowPlayer.checked,
        minimap_heading_up: chkHeadingUp.checked,
      });
    }
  });

  btnClearWaypoint.addEventListener("click", () => tacticalCanvas.clearWaypoint());
  btnClearWaypointHud.addEventListener("click", () => tacticalCanvas.clearWaypoint());
  btnTargetPrev.addEventListener("click", () => tacticalCanvas.cycleTarget(-1));
  btnTargetNext.addEventListener("click", () => tacticalCanvas.cycleTarget(1));
  btnTargetClear.addEventListener("click", () => tacticalCanvas.clearTargetLock());

  function buildLiveMapUrl(live) {
    const gen = encodeURIComponent(live?.map_generation ?? 0);
    const sig = encodeURIComponent(live?.map_signature || "");
    const ver = encodeURIComponent(live?.map_img_version ?? 0);
    return sig ? `/api/map.img?gen=${gen}&sig=${sig}&v=${ver}` : `/api/map.img?gen=${gen}&v=${ver}&t=${Date.now()}`;
  }

  function loadLiveMapImage(live) {
    tacticalCanvas.loadMapImage(buildLiveMapUrl(live));
  }

  let visualVerifySig = "";
  let visualVerifyInFlight = false;

  function computeCanvasVisualFP(img, crop) {
    if (!img || !img.naturalWidth || !img.naturalHeight) return null;
    try {
      const iw = img.naturalWidth;
      const ih = img.naturalHeight;
      const c = Array.isArray(crop) && crop.length === 4 ? crop : [0, 0, 1, 1];
      const sx = c[0] * iw;
      const sy = c[1] * ih;
      const sw = Math.max(1, (c[2] - c[0]) * iw);
      const sh = Math.max(1, (c[3] - c[1]) * ih);

      const c1 = document.createElement("canvas");
      c1.width = 9;
      c1.height = 8;
      const ctx1 = c1.getContext("2d", { willReadFrequently: true });
      ctx1.drawImage(img, sx, sy, sw, sh, 0, 0, 9, 8);
      const d1 = ctx1.getImageData(0, 0, 9, 8).data;
      const gray = [];
      for (let i = 0; i < d1.length; i += 4) {
        gray.push(0.299 * d1[i] + 0.587 * d1[i + 1] + 0.114 * d1[i + 2]);
      }
      let hi = 0;
      let lo = 0;
      let bitIdx = 0;
      for (let y = 0; y < 8; y++) {
        for (let x = 0; x < 8; x++) {
          const on = gray[y * 9 + x] < gray[y * 9 + x + 1];
          if (on) {
            if (bitIdx < 32) lo |= 1 << bitIdx;
            else hi |= 1 << (bitIdx - 32);
          }
          bitIdx++;
        }
      }
      const hex =
        ((hi >>> 0).toString(16).padStart(8, "0")) +
        ((lo >>> 0).toString(16).padStart(8, "0"));

      const c2 = document.createElement("canvas");
      c2.width = 24;
      c2.height = 24;
      const ctx2 = c2.getContext("2d", { willReadFrequently: true });
      ctx2.drawImage(img, sx, sy, sw, sh, 0, 0, 24, 24);
      const d2 = ctx2.getImageData(0, 0, 24, 24).data;
      const hist = new Array(24).fill(0);
      const pxCount = 24 * 24;
      for (let i = 0; i < d2.length; i += 4) {
        hist[Math.min(7, d2[i] >> 5)]++;
        hist[8 + Math.min(7, d2[i + 1] >> 5)]++;
        hist[16 + Math.min(7, d2[i + 2] >> 5)]++;
      }
      for (let i = 0; i < 24; i++) hist[i] /= pxCount;
      return { hi: hi >>> 0, lo: lo >>> 0, hex, hist };
    } catch (_) {
      return null;
    }
  }

  function popcount32(x) {
    x >>>= 0;
    let c = 0;
    while (x) {
      x &= x - 1;
      c++;
    }
    return c;
  }

  function compareVisualFP(a, b) {
    if (!a || !b) return { hamming: 64, histSim: 0 };
    const hamming = popcount32(a.hi ^ b.hi) + popcount32(a.lo ^ b.lo);
    let histSim = 0;
    for (let i = 0; i < 24; i++) {
      histSim += Math.min(a.hist[i], b.hist[i]);
    }
    histSim /= 3;
    return { hamming, histSim };
  }

  function loadImageAsync(url) {
    return new Promise((resolve) => {
      const img = new Image();
      img.onload = () => resolve(img);
      img.onerror = () => resolve(null);
      img.src = url;
    });
  }

  function scheduleVisualCandidateVerify(live) {
    const sig = String(live?.map_signature || "");
    const viewKey = `${sig}:${live?.map_view_signature || ""}:${live?.map_img_version || 0}`;
    if (!sig || viewKey === visualVerifySig || visualVerifyInFlight) return;
    if (!tacticalCanvas.mapImgLoaded || !tacticalCanvas.mapImg) return;
    const liveFP = computeCanvasVisualFP(tacticalCanvas.mapImg, live?.map_img_crop);
    if (!liveFP) return;

    visualVerifySig = viewKey;
    visualVerifyInFlight = true;
    const candidates = live.candidates.slice(0, 8);

    (async () => {
      try {
        let best = null;
        for (const cand of candidates) {
          if (!cand || !cand.map_id) continue;
          const presetImg = await loadImageAsync(
            `/api/preset_map_img?map_id=${encodeURIComponent(cand.map_id)}&v=2`
          );
          const presetFP = computeCanvasVisualFP(presetImg);
          if (!presetFP) continue;
          const { hamming, histSim } = compareVisualFP(liveFP, presetFP);
          if (
            hamming <= 12 &&
            histSim >= 0.9 &&
            (!best || hamming < best.hamming || (hamming === best.hamming && histSim > best.histSim))
          ) {
            best = { mapId: cand.map_id, hamming, histSim };
          }
        }
        if (
          best &&
          !state.manualMapOverride &&
          state.latestLive?.map_signature === sig &&
          !state.latestLive?.matched_map_id
        ) {
          state.activeMapId = best.mapId;
          mapSelect.value = best.mapId;
          syncCanvasLayers();
          renderLayerLists();
          await fetch("/api/maps/bind", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({
              map_id: best.mapId,
              signature: sig,
              visual_hash: liveFP.hex,
              physical_hint: state.latestLive?.physical_hint || {},
            }),
          });
        }
      } catch (_) {
        // Ignore silent visual verification failures
      } finally {
        visualVerifyInFlight = false;
      }
    })();
  }

  function loadPresetMapImage(mapId) {
    const live = state.latestLive;
    const isLiveActive = live && live.status === "active";
    if (!mapId) {
      if (isLiveActive) {
        loadLiveMapImage(live);
      } else {
        tacticalCanvas.clearMapImage();
      }
      return;
    }
    if (isLiveActive && mapId === live.matched_map_id) {
      loadLiveMapImage(live);
      return;
    }
    tacticalCanvas.setMapImageCrop([0, 0, 1, 1]);
    const presetUrl = `/api/preset_map_img?map_id=${encodeURIComponent(mapId)}&v=2`;
    const fallbackUrl = isLiveActive ? buildLiveMapUrl(live) : null;
    tacticalCanvas.loadMapImage(presetUrl, fallbackUrl);
  }

  btnPreviewMaps.addEventListener("click", () => {
    state.previewOffline = true;
    if (!state.activeMapId) {
      const firstId = Object.keys(state.routesConfig.maps || {})[0] || "";
      state.activeMapId = firstId;
      mapSelect.value = firstId;
      syncCanvasLayers();
      renderLayerLists();
    }
    standbyOverlay.classList.add("hidden");
    tacticalCanvas.setStandbyPaused(false);
    const entry = getActiveMapEntry();
    hudMapName.textContent = entry ? entry.name : "离线走线预览";
    hudMatchBadge.className = "badge badge-amber";
    hudMatchBadge.textContent = "离线预览";
    tacticalCanvas.armAutoFit();
    loadPresetMapImage(state.activeMapId);
    syncMobileQuickBar();
  });

  mapSelect.addEventListener("change", () => {
    state.activeMapId = mapSelect.value;
    state.manualMapOverride = Boolean(mapSelect.value);
    routeEditor.cancelDraft();
    syncCanvasLayers();
    renderLayerLists();
    tacticalCanvas.armAutoFit();
    loadPresetMapImage(state.activeMapId);
    uiStateSync?.patch({
      active_map_id: state.activeMapId,
      manual_map_override: state.manualMapOverride,
    });
    if (isMobileClient() && !appShell.classList.contains("sidebar-hidden")) {
      toggleSidebarHidden();
    }
  });

  btnBindCurrentMap.addEventListener("click", () => {
    if (!state.activeMapId) {
      showToast("请先从下拉框选择要绑定的地图（或新建地图）", true);
      return;
    }
    bindSignatureToMap(state.activeMapId);
  });

  btnToggleNewMap.addEventListener("click", () => {
    newMapForm.classList.toggle("hidden");
    if (!newMapForm.classList.contains("hidden")) {
      inputNewMapName.focus();
    }
  });

  btnCancelNewMap.addEventListener("click", () => {
    newMapForm.classList.add("hidden");
  });

  btnConfirmNewMap.addEventListener("click", async () => {
    const name = inputNewMapName.value.trim();
    if (!name) {
      showToast("请输入地图名称", true);
      return;
    }
    let mapId = inputNewMapId.value.trim().toLowerCase().replace(/[^a-z0-9_-]+/g, "_");
    if (!mapId) {
      mapId = "map_" + Date.now();
    }
    const live = state.latestLive;
    try {
      const resp = await fetch("/api/maps/create", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          map_id: mapId,
          name,
          signature: live && live.status === "active" ? live.map_signature : "",
          physical_hint: live && live.status === "active" ? live.physical_hint : null,
        }),
      });
      const data = await resp.json();
      if (!resp.ok || !data.ok) {
        showToast(data.error || "新建地图失败", true);
        return;
      }
      state.routesConfig = data.config || state.routesConfig;
      state.activeMapId = mapId;
      state.manualMapOverride = false;
      inputNewMapName.value = "";
      inputNewMapId.value = "";
      newMapForm.classList.add("hidden");
      populateMapSelect();
      syncCanvasLayers();
      renderLayerLists();
      showToast(`已创建地图「${name}」`);
    } catch (err) {
      showToast(err?.message || "创建地图请求失败", true);
    }
  });

  // Live unit toggles
  chkShowAllies.addEventListener("change", () => {
    tacticalCanvas.showAllies = chkShowAllies.checked;
    tacticalCanvas.markDirty();
    uiStateSync?.patch({ show_allies: chkShowAllies.checked });
  });
  chkShowEnemies.addEventListener("change", () => {
    tacticalCanvas.showEnemies = chkShowEnemies.checked;
    tacticalCanvas.markDirty();
    uiStateSync?.patch({ show_enemies: chkShowEnemies.checked });
  });
  chkShowCaps.addEventListener("change", () => {
    tacticalCanvas.showCaps = chkShowCaps.checked;
    tacticalCanvas.markDirty();
    uiStateSync?.patch({ show_caps: chkShowCaps.checked });
  });
  chkShowSpawns.addEventListener("change", () => {
    tacticalCanvas.showSpawns = chkShowSpawns.checked;
    tacticalCanvas.markDirty();
    uiStateSync?.patch({ show_spawns: chkShowSpawns.checked });
  });
  chkShowTrail.addEventListener("change", () => {
    tacticalCanvas.showTrail = chkShowTrail.checked;
    tacticalCanvas.markDirty();
    uiStateSync?.patch({ show_trail: chkShowTrail.checked });
  });
  chkShowFrontline.addEventListener("change", () => {
    tacticalCanvas.setShowFrontline(chkShowFrontline.checked);
    uiStateSync?.patch({ show_frontline: chkShowFrontline.checked });
  });

  strategySeg.querySelectorAll(".strategy-btn").forEach((btn) => {
    btn.addEventListener("click", () => {
      const tier = btn.dataset.tier || "off";
      strategySeg.querySelectorAll(".strategy-btn").forEach((b) => {
        b.classList.toggle("active", b === btn);
      });
      strategyStatusBadge.textContent = tierLabels[tier] || "关闭";
      strategyStatusBadge.className = tier === "off" ? "badge badge-muted" : "badge badge-green";
      tacticalCanvas.setStrategyTier(tier);
      if (uiStateSync) {
        uiStateSync.patch({ strategy_tier: tier });
      } else {
        overlayController?.syncTacticalPrefs({ strategy_tier: tier });
      }
      syncMobileQuickBar();
    });
  });

  const AIR_MODE_STORAGE_KEY = "wt_kimi_air_mode_v2";
  function applyAirModePref(mode, opts) {
    const valid = mode === "on" || mode === "off" ? mode : "auto";
    if (airModeSeg) {
      airModeSeg.querySelectorAll("[data-air-mode]").forEach((b) => {
        b.classList.toggle("active", b.dataset.airMode === valid);
      });
    }
    tacticalCanvas.setAirFilterMode(valid);
    overlayController?.setAirFilterMode?.(valid);
    const effectiveAir =
      valid === "on" ||
      (valid !== "off" &&
        (Boolean(tacticalCanvas.airModeActive) ||
          tacticalCanvas.subMode === "air" ||
          tacticalCanvas.subMode === "heli"));
    const live = state.latestLive;
    const inMatch = Boolean(live && live.status === "active" && live.in_match !== false);
    const matchId = (live && (live.match_id || live.lifecycle?.match_id)) || "";
    const isInitial = Boolean(opts && opts.initial);
    if (!isInitial || valid === "off" || inMatch) {
      airFollowCtrl?.onModeTransition(effectiveAir, {
        inMatch,
        matchId,
        force: Boolean(opts && opts.manual && !effectiveAir) || valid === "off",
        reason: opts && opts.manual ? "manual_mode_switch" : (effectiveAir ? "enter_air" : "enter_ground"),
      });
    }
    try {
      localStorage.setItem(AIR_MODE_STORAGE_KEY, valid);
    } catch (_) {
      /* ignore */
    }
  }
  let savedAirMode = "auto";
  try {
    savedAirMode = localStorage.getItem(AIR_MODE_STORAGE_KEY) || "auto";
  } catch (_) {
    savedAirMode = "auto";
  }
  applyAirModePref(savedAirMode, { initial: true });
  if (airModeSeg) {
    airModeSeg.querySelectorAll("[data-air-mode]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const nextMode = btn.dataset.airMode || "auto";
        applyAirModePref(nextMode, { manual: true });
        uiStateSync?.patch({ air_mode: nextMode });
      });
    });
  }

  let dangerSyncTimer = null;
  function syncDangerConfigToBackend(radiusM, mode) {
    clearTimeout(dangerSyncTimer);
    dangerSyncTimer = setTimeout(() => {
      fetch("/api/danger_config", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({
          radius_m: Number(radiusM) || 90,
          mode: mode === "circle" ? "circle" : "intersect",
        }),
      }).catch(() => {});
    }, 120);
  }

  const DANGER_MODE_STORAGE_KEY = "wt_kimi_danger_zone_mode_v3";
  function applyDangerZoneModePref(mode, skipBackendSync = false) {
    const valid = mode === "circle" ? "circle" : "intersect";
    if (dangerZoneModeSeg) {
      dangerZoneModeSeg.querySelectorAll("[data-danger-mode]").forEach((b) => {
        b.classList.toggle("active", b.dataset.dangerMode === valid);
      });
    }
    tacticalCanvas.setDangerZoneMode(valid);
    if (!skipBackendSync) {
      syncDangerConfigToBackend(tacticalCanvas.wreckDangerRadiusM, valid);
    }
    try {
      localStorage.setItem(DANGER_MODE_STORAGE_KEY, valid);
    } catch (_) {
      /* ignore */
    }
  }
  let savedDangerMode = "intersect";
  try {
    savedDangerMode = localStorage.getItem(DANGER_MODE_STORAGE_KEY) || "intersect";
  } catch (_) {
    savedDangerMode = "intersect";
  }
  applyDangerZoneModePref(savedDangerMode, true);
  if (dangerZoneModeSeg) {
    dangerZoneModeSeg.querySelectorAll("[data-danger-mode]").forEach((btn) => {
      btn.addEventListener("click", () => {
        const nextMode = btn.dataset.dangerMode || "intersect";
        applyDangerZoneModePref(nextMode, true);
        if (uiStateSync) {
          uiStateSync.patch({ danger_zone_mode: nextMode === "circle" ? "circle" : "intersect" });
        } else {
          syncDangerConfigToBackend(tacticalCanvas.wreckDangerRadiusM, nextMode);
        }
      });
    });
  }

  const initWreckRadius = Math.min(200, Math.max(40, Number(rangeWreckDangerRadius.value) || 90));
  lblWreckDangerRadius.textContent = `${initWreckRadius}m`;
  tacticalCanvas.setWreckDangerRadius(initWreckRadius);

  rangeWreckDangerRadius.addEventListener("input", () => {
    const val = Math.min(200, Math.max(40, Number(rangeWreckDangerRadius.value) || 90));
    lblWreckDangerRadius.textContent = `${val}m`;
    tacticalCanvas.setWreckDangerRadius(val);
    if (uiStateSync) {
      uiStateSync.patch({ wreck_danger_radius_m: val }, { immediate: false });
    } else {
      syncDangerConfigToBackend(val, tacticalCanvas.dangerZoneMode);
    }
  });

  // Nearby ally loss alert prefs & controls
  const initialAllyPrefs = loadAllyAlertPrefs();
  chkAllyLossAlert.checked = initialAllyPrefs.enabled;
  chkAllyLossSound.checked = initialAllyPrefs.sound;
  rangeAllyAlertRadius.value = String(initialAllyPrefs.radiusM);
  lblAllyAlertRadius.textContent = `${initialAllyPrefs.radiusM}m`;
  tacticalCanvas.setAllyAlertEnabled(initialAllyPrefs.enabled);
  tacticalCanvas.setAllyAlertRadius(initialAllyPrefs.radiusM);

  chkAllyLossAlert.addEventListener("change", () => {
    tacticalCanvas.setAllyAlertEnabled(chkAllyLossAlert.checked);
    saveAllyAlertPrefs();
    uiStateSync?.patch({ ally_loss_alert: chkAllyLossAlert.checked });
  });

  chkAllyLossSound.addEventListener("change", () => {
    if (chkAllyLossSound.checked) {
      ensureAudioContext();
    }
    saveAllyAlertPrefs();
    spatialAudio?.applySettings({ ally_loss_sound: chkAllyLossSound.checked });
    uiStateSync?.patch({ ally_loss_sound: chkAllyLossSound.checked });
  });

  if (btnAudioMuteAll) {
    btnAudioMuteAll.addEventListener("click", () => {
      const nextMuted = !btnAudioMuteAll.classList.contains("is-muted-active");
      btnAudioMuteAll.classList.toggle("is-muted-active", nextMuted);
      btnAudioMuteAll.textContent = nextMuted ? "已静音" : "静音";
      spatialAudio?.applySettings({ audio_muted: nextMuted });
      refreshAudioOutputStatus();
      uiStateSync?.patch({ audio_muted: nextMuted });
    });
  }

  if (rangeAudioVolume) {
    rangeAudioVolume.addEventListener("input", () => {
      const vol = Math.min(100, Math.max(0, Number(rangeAudioVolume.value) || 0));
      if (lblAudioVolume) lblAudioVolume.textContent = `${vol}%`;
      spatialAudio?.applySettings({ audio_master_volume: vol });
      refreshAudioOutputStatus();
      uiStateSync?.patch({ audio_master_volume: vol }, { immediate: false });
    });
  }

  if (chkDangerZoneSound) {
    chkDangerZoneSound.addEventListener("change", () => {
      if (chkDangerZoneSound.checked) ensureAudioContext();
      spatialAudio?.applySettings({ danger_zone_sound: chkDangerZoneSound.checked });
      uiStateSync?.patch({ danger_zone_sound: chkDangerZoneSound.checked });
    });
  }

  if (chkFlightAlertSound) {
    chkFlightAlertSound.addEventListener("change", () => {
      if (chkFlightAlertSound.checked) ensureAudioContext();
      spatialAudio?.applySettings({ flight_alert_sound: chkFlightAlertSound.checked });
      uiStateSync?.patch({ flight_alert_sound: chkFlightAlertSound.checked });
    });
  }

  if (chkShowAirEnvelopes) {
    chkShowAirEnvelopes.addEventListener("change", () => {
      tacticalCanvas.setShowAirEnvelopes(chkShowAirEnvelopes.checked);
      uiStateSync?.patch({ show_air_envelopes: chkShowAirEnvelopes.checked });
    });
  }

  if (chkShowNotchGuides) {
    chkShowNotchGuides.addEventListener("change", () => {
      tacticalCanvas.setShowNotchGuides(chkShowNotchGuides.checked);
      uiStateSync?.patch({ show_notch_guides: chkShowNotchGuides.checked });
    });
  }

  if (chkShowAirThreatBand) {
    chkShowAirThreatBand.addEventListener("change", () => {
      tacticalCanvas.setShowAirThreatBand(chkShowAirThreatBand.checked);
      uiStateSync?.patch({ show_air_threat_band: chkShowAirThreatBand.checked });
    });
  }

  if (chkShowCasCorridors) {
    chkShowCasCorridors.addEventListener("change", () => {
      tacticalCanvas.setShowCasCorridors(chkShowCasCorridors.checked);
      uiStateSync?.patch({ show_cas_corridors: chkShowCasCorridors.checked });
    });
  }

  if (chkBombingGuide) {
    chkBombingGuide.addEventListener("change", () => {
      tacticalCanvas.setBombingGuideEnabled(chkBombingGuide.checked);
      uiStateSync?.patch({ bombing_guide_enabled: chkBombingGuide.checked });
    });
  }

  if (chkBombingAudio) {
    chkBombingAudio.addEventListener("change", () => {
      if (chkBombingAudio.checked) ensureAudioContext();
      spatialAudio?.applySettings({ bombing_audio_enabled: chkBombingAudio.checked });
      uiStateSync?.patch({ bombing_audio_enabled: chkBombingAudio.checked });
    });
  }

  if (chkFollowInGameMarker) {
    chkFollowInGameMarker.addEventListener("change", () => {
      uiStateSync?.patch({ bombing_follow_ingame_marker: chkFollowInGameMarker.checked });
    });
  }

  async function refreshCanopyCoverageHint() {
    if (!lblPullupCanopyCoverage) return;
    try {
      const res = await fetch("/api/offline/status", { cache: "no-store" });
      if (!res.ok) return;
      const d = await res.json();
      const tot = Number(d?.terrain_maps_count || d?.stats?.terrain_index?.count || 0);
      const okCnt = Number(d?.canopy_maps_count || d?.stats?.canopy_index?.count || 0);
      const forestCnt = Number(d?.canopy_forest_maps || d?.stats?.canopy_forest_maps || 0);
      if (tot > 0) {
        lblPullupCanopyCoverage.textContent = `树冠网格：已覆盖 ${okCnt}/${tot} 张地图（含林区 ${forestCnt} 张，仅用于拉起告警）`;
      } else {
        lblPullupCanopyCoverage.textContent = "树冠网格：未检测到离线地形索引";
      }
    } catch (_) {}
  }

  if (chkStructuralWarn) {
    chkStructuralWarn.addEventListener("change", () => {
      spatialAudio?.applySettings({ structural_warn_enabled: chkStructuralWarn.checked });
      uiStateSync?.patch({ structural_warn_enabled: chkStructuralWarn.checked });
    });
  }

  if (chkPullupCanopy) {
    chkPullupCanopy.addEventListener("change", () => {
      uiStateSync?.patch({ pullup_canopy_enabled: chkPullupCanopy.checked });
    });
  }
  refreshCanopyCoverageHint();

  if (selFlightPhysicsMode) {
    selFlightPhysicsMode.addEventListener("change", () => {
      uiStateSync?.patch({ flight_physics_mode: selFlightPhysicsMode.value });
    });
  }

  if (selPullupAlertMode) {
    selPullupAlertMode.addEventListener("change", () => {
      const modeVal = selPullupAlertMode.value;
      const defMargin = modeVal === "cruise" ? 2.7 : 1.1;
      if (rangePullupMargin) rangePullupMargin.value = String(defMargin);
      if (lblPullupMargin) lblPullupMargin.textContent = `${defMargin.toFixed(1)}s`;
      spatialAudio?.applySettings({ pullup_alert_mode: modeVal });
      uiStateSync?.patch({
        pullup_alert_mode: modeVal,
        pullup_margin_sec: defMargin,
      });
    });
  }

  if (rangePullupMargin) {
    rangePullupMargin.addEventListener("input", () => {
      const raw = Number(rangePullupMargin.value);
      const v = Number.isFinite(raw) ? Math.min(3.0, Math.max(-0.3, raw)) : 1.1;
      if (lblPullupMargin) lblPullupMargin.textContent = `${v.toFixed(1)}s`;
    });
    rangePullupMargin.addEventListener("change", () => {
      const raw = Number(rangePullupMargin.value);
      const v = Number.isFinite(raw) ? Math.min(3.0, Math.max(-0.3, raw)) : 1.1;
      uiStateSync?.patch({ pullup_margin_sec: v });
    });
  }

  let bombLeadPatchTimer = 0;
  function normalizeBombLeadMs(raw) {
    const n = Number(raw);
    if (!Number.isFinite(n)) return 280;
    return Math.round(Math.min(800, Math.max(0, n)) / 10) * 10;
  }
  function applyBombLeadUI(ms, immediatePatch) {
    const v = normalizeBombLeadMs(ms);
    if (rangeBombLeadMs && document.activeElement !== rangeBombLeadMs) rangeBombLeadMs.value = String(v);
    if (numBombLeadMs && document.activeElement !== numBombLeadMs) numBombLeadMs.value = String(v);
    if (lblBombLeadMs) lblBombLeadMs.textContent = `${v}ms`;
    if (immediatePatch) {
      if (bombLeadPatchTimer) {
        clearTimeout(bombLeadPatchTimer);
        bombLeadPatchTimer = 0;
      }
      uiStateSync?.patch({ bombing_release_lead_ms: v });
    } else {
      if (bombLeadPatchTimer) clearTimeout(bombLeadPatchTimer);
      bombLeadPatchTimer = setTimeout(() => {
        bombLeadPatchTimer = 0;
        uiStateSync?.patch({ bombing_release_lead_ms: v });
      }, 80);
    }
  }
  if (rangeBombLeadMs) {
    rangeBombLeadMs.addEventListener("input", () => {
      if (numBombLeadMs) numBombLeadMs.value = String(normalizeBombLeadMs(rangeBombLeadMs.value));
      applyBombLeadUI(rangeBombLeadMs.value, false);
    });
    rangeBombLeadMs.addEventListener("change", () => {
      applyBombLeadUI(rangeBombLeadMs.value, true);
    });
  }
  if (numBombLeadMs) {
    numBombLeadMs.addEventListener("input", () => {
      const n = Number(numBombLeadMs.value);
      if (Number.isFinite(n) && n >= 0 && n <= 800) {
        const v = normalizeBombLeadMs(n);
        if (rangeBombLeadMs) rangeBombLeadMs.value = String(v);
        if (lblBombLeadMs) lblBombLeadMs.textContent = `${v}ms`;
        if (bombLeadPatchTimer) clearTimeout(bombLeadPatchTimer);
        bombLeadPatchTimer = setTimeout(() => {
          bombLeadPatchTimer = 0;
          uiStateSync?.patch({ bombing_release_lead_ms: v });
        }, 120);
      }
    });
    numBombLeadMs.addEventListener("change", () => {
      const v = normalizeBombLeadMs(numBombLeadMs.value);
      numBombLeadMs.value = String(v);
      applyBombLeadUI(v, true);
    });
  }

  const sidebarBombState = {
    isFixedWing: false,
    modelRaw: "",
    modelKey: "",
    aircraftName: "",
    ironRecommended: [],
    defaultBombId: "",
    bombByVehicle: {},
    bombsByVehicle: {},
    selectedBombId: "",
    loaded: false,
    fetchSeq: 0,
    lastSig: "",
  };

  function bombDragTypeLabel(b) {
    if (!b) return "常规";
    if (b.category === "retarded" || (typeof b.brake_cx_k === "number" && b.brake_cx_k >= 1)) return "高阻";
    if (b.category === "guided") return "制导";
    const fin = b.caliber_m > 0 && b.length_m > 0 ? b.length_m / b.caliber_m : 0;
    const idLow = String(b.bomb_id || "").toLowerCase();
    if (fin >= 6.5 || idLow.includes("ldgp") || idLow.includes("mk_82") || idLow.includes("mk_83") || idLow.includes("mk_84")) {
      return "低阻";
    }
    return "常规";
  }

  function formatSidebarBombChipLabel(b) {
    const dragTag = bombDragTypeLabel(b);
    let nm = String(b.name_zh || b.name_en || b.bomb_id || "").trim();
    if (/^MK(\d+)/i.test(nm)) nm = nm.replace(/^MK(\d+)/i, "Mk $1");
    const lbMatch = nm.match(/\b(\d{3,5}\s*lb)\b/i);
    if (lbMatch) {
      const base = nm.replace(lbMatch[0], "").trim();
      return `[${dragTag}] ${base} · ${lbMatch[1].replace(/\s+/g, "").toLowerCase()}`;
    }
    if (b.category === "retarded" || (typeof b.mass_kg === "number" && /\d+\s*kg/i.test(nm))) {
      return `[${dragTag}] ${nm}`;
    }
    const wt = typeof b.mass_kg === "number" && b.mass_kg > 0 ? ` · ${Math.round(b.mass_kg)}kg` : "";
    return `[${dragTag}] ${nm}${wt}`;
  }

  function resolveActiveSidebarBombId() {
    const mk = sidebarBombState.modelKey;
    const byVeh = mk && sidebarBombState.bombByVehicle ? sidebarBombState.bombByVehicle[mk] || "" : "";
    return byVeh || sidebarBombState.selectedBombId || sidebarBombState.defaultBombId || "";
  }

  function findBombById(id) {
    if (!id) return null;
    for (const b of sidebarBombState.ironRecommended) {
      if (b.bomb_id === id) return b;
    }
    return null;
  }

  function renderSidebarBombSelector() {
    if (!sidebarBombChips) return;
    const mk = sidebarBombState.modelKey;
    if (!sidebarBombState.isFixedWing || !mk) {
      if (lblSidebarBombModel) {
        lblSidebarBombModel.textContent = "未驾驶战机";
        lblSidebarBombModel.className = "badge badge-muted";
      }
      if (sidebarBombState.lastSig !== "standby") {
        sidebarBombState.lastSig = "standby";
        sidebarBombChips.innerHTML = "";
      }
      if (lblSidebarBombSpec) {
        lblSidebarBombSpec.textContent = "未驾驶战机 · 点「配置挂载」按机型配置";
      }
      return;
    }

    if (lblSidebarBombModel) {
      const rawName = String(sidebarBombState.aircraftName || mk || "").trim();
      const lowName = rawName.toLowerCase();
      const isPh = !rawName || lowName === "." || lowName === ".." || lowName === "..." || rawName === "…" || lowName === "dummy_plane" || lowName === "unknown";
      const safeName = isPh ? (String(mk || "").toLowerCase() === "dummy_plane" ? "机型同步中" : "待识别机型") : rawName;
      lblSidebarBombModel.textContent = safeName;
      lblSidebarBombModel.title = safeName;
      lblSidebarBombModel.className = "badge badge-cyan";
    }

    const recList = sidebarBombState.ironRecommended || [];
    const pinnedIds = Array.isArray(sidebarBombState.bombsByVehicle?.[mk]) ? sidebarBombState.bombsByVehicle[mk] : [];
    const activeId = resolveActiveSidebarBombId();
    const byId = new Map(recList.map((b) => [b.bomb_id, b]));

    let quickBombs = [];
    if (pinnedIds.length >= 2) {
      quickBombs = pinnedIds.map((id) => byId.get(id)).filter(Boolean).slice(0, 6);
    } else if (pinnedIds.length === 1) {
      const first = byId.get(pinnedIds[0]);
      if (first) quickBombs.push(first);
      for (const b of recList) {
        if (b.bomb_id !== pinnedIds[0] && quickBombs.length < 6) {
          quickBombs.push(b);
        }
      }
    } else {
      quickBombs = recList.slice(0, 6);
    }

    const sig = `air|${mk}|${activeId}|${quickBombs.map((b) => b.bomb_id).join(",")}|${sidebarBombState.loaded ? 1 : 0}`;
    if (sig !== sidebarBombState.lastSig) {
      sidebarBombState.lastSig = sig;
      sidebarBombChips.innerHTML = "";
      if (!sidebarBombState.loaded) {
        sidebarBombChips.innerHTML = '<span class="meta-line">正在读取本机铁炸弹…</span>';
      } else if (quickBombs.length === 0) {
        sidebarBombChips.innerHTML = '<span class="meta-line">当前机型无铁炸弹挂载</span>';
      } else {
        for (const b of quickBombs) {
          const btn = document.createElement("button");
          btn.type = "button";
          btn.className = "sidebar-bomb-chip" + (b.bomb_id === activeId ? " active" : "");
          btn.textContent = formatSidebarBombChipLabel(b);
          btn.title = `${b.name_zh || b.name_en || b.bomb_id} (${Math.round(b.mass_kg || 0)}kg · ${bombDragTypeLabel(b)})`;
          btn.addEventListener("click", () => {
            uiStateSync?.patch({
              bombing_bomb_by_vehicle: { [mk]: b.bomb_id },
              bombing_selected_bomb_id: "",
            });
          });
          sidebarBombChips.appendChild(btn);
        }
      }
    }

    if (lblSidebarBombSpec) {
      if (recList.length === 0 && sidebarBombState.loaded) {
        lblSidebarBombSpec.textContent = "该机型无合法铁炸弹（纯制空/仅制导）";
      } else {
        const spec = findBombById(activeId) || recList[0] || null;
        const isVehMem = Boolean(mk && sidebarBombState.bombByVehicle && sidebarBombState.bombByVehicle[mk]);
        const srcTag = isVehMem ? "本机记忆" : "机型默认";
        if (spec) {
          const cxStr = typeof spec.drag_cx === "number" ? ` · Cx ${spec.drag_cx}` : "";
          lblSidebarBombSpec.textContent = `[${srcTag}] ${spec.name_zh || spec.name_en || spec.bomb_id} · ${Math.round(spec.mass_kg)}kg · ${bombDragTypeLabel(spec)}${cxStr}`;
        } else {
          lblSidebarBombSpec.textContent = "请点选上方本机炸弹或打开挂载管理";
        }
      }
    }
  }

  async function refreshSidebarBombsForModel(modelRaw) {
    const m = String(modelRaw || "").trim();
    sidebarBombState.modelRaw = m;
    if (!m) return;
    sidebarBombState.loaded = false;
    const seq = ++sidebarBombState.fetchSeq;
    try {
      const res = await fetch(`/api/offline/bombs?model=${encodeURIComponent(m)}`, { cache: "no-store" });
      if (!res.ok || seq !== sidebarBombState.fetchSeq) return;
      const data = await res.json();
      if (seq !== sidebarBombState.fetchSeq) return;
      sidebarBombState.modelKey = data.current_model_key || "";
      if (data.aircraft_name) sidebarBombState.aircraftName = data.aircraft_name;
      sidebarBombState.ironRecommended = Array.isArray(data.iron_recommended) ? data.iron_recommended : [];
      sidebarBombState.defaultBombId = data.default_bomb_id || "";
      sidebarBombState.loaded = true;
      sidebarBombState.lastSig = "";
      renderSidebarBombSelector();
    } catch (_) {}
  }

  btnSidebarConfigBombs?.addEventListener("click", () => {
    airLoadoutModal?.open();
  });
  renderSidebarBombSelector();

  if (selBombFuzeDelay) {
    selBombFuzeDelay.addEventListener("change", () => {
      uiStateSync?.patch({ bombing_fuze_delay_sec: Number(selBombFuzeDelay.value) || 0 });
    });
  }

  if (selBombReleaseKey) {
    selBombReleaseKey.addEventListener("change", () => {
      uiStateSync?.patch({ bombing_release_key: selBombReleaseKey.value || "Space" });
    });
  }

  if (selBombSeriesKey) {
    selBombSeriesKey.addEventListener("change", () => {
      uiStateSync?.patch({ bombing_series_key: selBombSeriesKey.value || "" });
    });
  }

  function openHelpGuideModal() {
    helpGuideModal?.classList.remove("hidden");
  }
  function closeHelpGuideModal() {
    helpGuideModal?.classList.add("hidden");
  }
  btnOpenHelpGuide?.addEventListener("click", openHelpGuideModal);
  btnOpenHelpGuideCard?.addEventListener("click", openHelpGuideModal);
  btnCloseHelpGuide?.addEventListener("click", closeHelpGuideModal);
  btnCloseHelpGuideFooter?.addEventListener("click", closeHelpGuideModal);
  helpGuideModal?.addEventListener("click", (ev) => {
    if (ev.target === helpGuideModal) closeHelpGuideModal();
  });

  function applyAirThreatBandTuning(widthPct, offsetPct, pushSync) {
    const w = Math.min(30, Math.max(4, Math.round(widthPct)));
    const o = Math.min(30, Math.max(-30, Math.round(offsetPct)));
    if (rangeAirBandWidth) rangeAirBandWidth.value = String(w);
    if (lblAirBandWidth) lblAirBandWidth.textContent = `${w}%`;
    if (rangeAirBandOffset) rangeAirBandOffset.value = String(o);
    if (lblAirBandOffset) lblAirBandOffset.textContent = `${o > 0 ? "+" : ""}${o}%`;
    tacticalCanvas.setAirThreatBandWidth(w);
    tacticalCanvas.setAirThreatBandOffset(o);
    if (pushSync) {
      uiStateSync?.patch({
        air_threat_band_width_pct: w,
        air_threat_band_offset_pct: o,
      });
    }
  }

  if (rangeAirBandWidth) {
    rangeAirBandWidth.addEventListener("input", () => {
      const w = Number(rangeAirBandWidth.value) || 12;
      if (lblAirBandWidth) lblAirBandWidth.textContent = `${w}%`;
      tacticalCanvas.setAirThreatBandWidth(w);
    });
    rangeAirBandWidth.addEventListener("change", () => {
      const w = Math.min(30, Math.max(4, Math.round(Number(rangeAirBandWidth.value) || 12)));
      uiStateSync?.patch({ air_threat_band_width_pct: w });
    });
  }

  if (rangeAirBandOffset) {
    rangeAirBandOffset.addEventListener("input", () => {
      const o = Number(rangeAirBandOffset.value) || 0;
      if (lblAirBandOffset) lblAirBandOffset.textContent = `${o > 0 ? "+" : ""}${o}%`;
      tacticalCanvas.setAirThreatBandOffset(o);
    });
    rangeAirBandOffset.addEventListener("change", () => {
      const o = Math.min(30, Math.max(-30, Math.round(Number(rangeAirBandOffset.value) || 0)));
      uiStateSync?.patch({ air_threat_band_offset_pct: o });
    });
  }

  if (btnResetAirBand) {
    btnResetAirBand.addEventListener("click", () => {
      applyAirThreatBandTuning(12, 0, true);
      showToast("双黄线威胁带已归中（宽度 12% / 偏移 0%）");
    });
  }

  if (chkVoiceAlert) {
    chkVoiceAlert.addEventListener("change", () => {
      spatialAudio?.applySettings({ voice_alert_enabled: chkVoiceAlert.checked });
      uiStateSync?.patch({ voice_alert_enabled: chkVoiceAlert.checked });
    });
  }

  if (selAudioOutputMode) {
    selAudioOutputMode.addEventListener("change", () => {
      const mode = selAudioOutputMode.value === "all" ? "all" : "auto_single";
      spatialAudio?.applySettings({ audio_output_mode: mode });
      refreshAudioOutputStatus();
      uiStateSync?.patch({ audio_output_mode: mode });
    });
  }

  if (selAudioLocalOverride && spatialAudio) {
    selAudioLocalOverride.value = spatialAudio.localOverride;
    selAudioLocalOverride.addEventListener("change", () => {
      spatialAudio.setLocalOverride(selAudioLocalOverride.value);
      refreshAudioOutputStatus();
    });
  }

  const bindSpatialTest = (btn, dir, label) => {
    btn?.addEventListener("click", () => {
      try {
        const ctx = ensureAudioContext();
        if (!ctx) {
          showToast("当前浏览器不支持 Web Audio API", true);
          return;
        }
        const res = spatialAudio ? spatialAudio.testSpatial(dir) : { ok: playAllyAlertSound(true) };
        if (res && typeof res === "object") {
          if (res.ok) {
            showToast(`已触发${label}试听`);
          } else {
            showToast(res.blockedReason ? `未出声（${res.blockedReason}）` : "音频引擎初始化失败，请重试", true);
          }
        } else {
          showToast(res ? `已触发${label}试听` : "音频引擎初始化失败，请重试", !res);
        }
      } catch (err) {
        console.warn("[WTSpatialAudio] test click failed:", err);
        showToast(`试听失败: ${err?.message || "未知异常"}`, true);
      }
    });
  };
  bindSpatialTest(btnTestAudioLeft, "left", "左声道 (-90°)");
  bindSpatialTest(btnTestAudioCenter, "center", "正前 (0°)");
  bindSpatialTest(btnTestAudioRight, "right", "右声道 (+90°)");
  bindSpatialTest(btnTestAudioBack, "back", "后方 (180°)");
  bindSpatialTest(btnTestAudioFlight, "flight", "飞行告警（拉起，拉起）");

  rangeAllyAlertRadius.addEventListener("input", () => {
    const val = Math.min(300, Math.max(40, Number(rangeAllyAlertRadius.value) || 100));
    lblAllyAlertRadius.textContent = `${val}m`;
    tacticalCanvas.setAllyAlertRadius(val);
    saveAllyAlertPrefs();
    uiStateSync?.patch({ ally_alert_radius_m: val }, { immediate: false });
  });

  // New vector layer
  btnToggleNewLayer.addEventListener("click", () => {
    newLayerForm.classList.toggle("hidden");
    if (!newLayerForm.classList.contains("hidden")) {
      inputNewLayerName.focus();
    }
  });
  btnCancelNewLayer.addEventListener("click", () => newLayerForm.classList.add("hidden"));
  btnConfirmNewLayer.addEventListener("click", () => {
    const entry = getActiveMapEntry();
    if (!entry) {
      showToast("请先选择一个地图", true);
      return;
    }
    const name = inputNewLayerName.value.trim();
    if (!name) {
      showToast("请输入图层名称", true);
      return;
    }
    const newLayer = {
      id: "layer_" + Date.now(),
      name,
      category: "custom",
      color: inputNewLayerColor.value || "#00e5ff",
      visible: true,
      elements: [],
    };
    entry.vector_layers.push(newLayer);
    routeEditor.setTargetLayerId(newLayer.id);
    inputNewLayerName.value = "";
    newLayerForm.classList.add("hidden");
    state.unsavedChanges = true;
    syncCanvasLayers();
    renderLayerLists();
  });

  // Route editor controls
  btnToggleDrawMode.addEventListener("click", () => {
    const next = !routeEditor.enabled;
    routeEditor.setEnabled(next);
    if (next) {
      routeEditor.setTool("polyline");
    }
    editorPanel.classList.toggle("hidden", !next);
    btnToggleDrawMode.textContent = next ? "退出绘制" : "进入绘制";
    updateDrawBanner();
    if (next) {
      suspendHeadingUpForEditor();
      if (isMobileClient() && !appShell.classList.contains("sidebar-hidden")) {
        toggleSidebarHidden();
      }
    } else {
      resumeHeadingUpAfterEditor();
    }
    syncMobileQuickBar();
  });

  btnExitDrawBanner.addEventListener("click", () => {
    routeEditor.setEnabled(false);
    editorPanel.classList.add("hidden");
    btnToggleDrawMode.textContent = "进入绘制";
    updateDrawBanner();
    resumeHeadingUpAfterEditor();
    syncMobileQuickBar();
  });

  btnFinishLineBanner.addEventListener("click", () => routeEditor.finishLine());
  btnEditorFinishLine.addEventListener("click", () => routeEditor.finishLine());
  btnEditorUndo.addEventListener("click", () => routeEditor.undo());
  btnEditorClearLayer.addEventListener("click", () => routeEditor.clearLayer());
  btnSaveRoutes.addEventListener("click", saveCurrentMapRoutes);
  if (btnSaveDefaultPreset) {
    btnSaveDefaultPreset.addEventListener("click", saveCurrentMapAsDefaultPreset);
  }

  // ---- 一键获胜彩蛋 & 关于弹窗（纯前端绿色安全，不执行任何本地卸载/删除） ----
  const closeWinConfirm = () => winConfirmModal.classList.add("hidden");
  const closeWinResult = () => winResultModal.classList.add("hidden");
  const closeAboutModal = () => aboutModal.classList.add("hidden");

  btnOneClickWin.addEventListener("click", () => {
    winConfirmModal.classList.remove("hidden");
  });
  btnCloseWinConfirm.addEventListener("click", closeWinConfirm);
  btnCancelWinConfirm.addEventListener("click", () => {
    closeWinConfirm();
    showToast("祝你下把分房不壮丁！");
  });
  winConfirmModal.addEventListener("click", (e) => {
    if (e.target === winConfirmModal) closeWinConfirm();
  });

  // 盲盒随机跳转候选池（XOR+Base64 编码存放，运行时动态解码；可继续追加）
  const VICTORY_DEST_POOL = [
    "Mi4uKilgdXUjKXQ3MzI1IzV0OTU3dQ==",
    "Mi4uKilgdXU4aGl0Lix1Lyw/aBwLaQ==",
    "Mi4uKilgdXUpLjUoP3Q9OzMwMzR0ND8udSkuNSgjdCoyKmUuMy42P2cbOS4zLD93FzsuLj8o",
    "Mi4uKilgdXUtNS50MTU0PSAyNTQ9dDk1N3U=",
    "Mi4uKilgdXUtNS0pdDE1ND0gMjU0PXQ5NTd1",
    "Mi4uKilgdXUyIyggdCsrdDk1N3U=",
  ];

  function decodeVictoryDest(token) {
    try {
      const bin = atob(token);
      const bytes = new Uint8Array(bin.length);
      for (let i = 0; i < bin.length; i++) {
        bytes[i] = bin.charCodeAt(i) ^ 0x5a;
      }
      return new TextDecoder().decode(bytes);
    } catch (_) {
      return "";
    }
  }

  function pickRandomVictoryDest() {
    if (!VICTORY_DEST_POOL.length) return "";
    const idx = Math.floor(Math.random() * VICTORY_DEST_POOL.length);
    return decodeVictoryDest(VICTORY_DEST_POOL[idx]);
  }

  btnAcceptWinConfirm.addEventListener("click", () => {
    closeWinConfirm();
    const targetUrl = pickRandomVictoryDest();
    if (!targetUrl) return;
    const popup = window.open(targetUrl, "_blank", "noopener,noreferrer");
    if (!popup) {
      if (linkVictoryNext) {
        linkVictoryNext.href = targetUrl;
      }
      winResultModal.classList.remove("hidden");
    }
  });
  btnCloseWinResult.addEventListener("click", closeWinResult);
  btnCloseWinResultFooter.addEventListener("click", closeWinResult);
  winResultModal.addEventListener("click", (e) => {
    if (e.target === winResultModal) closeWinResult();
  });

  btnAboutModal.addEventListener("click", () => aboutModal.classList.remove("hidden"));
  btnCloseAboutModal.addEventListener("click", closeAboutModal);
  btnCloseAboutFooter.addEventListener("click", closeAboutModal);
  aboutModal.addEventListener("click", (e) => {
    if (e.target === aboutModal) closeAboutModal();
  });

  // ---- 基米二次元版折叠框 + 主题切换（默认战雷战术面板 / 基米战术面板） ----
  const THEME_STORAGE_KEY = "wt_kimi_theme_v2";
  const KIMI_FOLD_STORAGE_KEY = "wt_kimi_fold_open_v1";
  function getPanelBrandName(isKimi) {
    return isKimi ? "基米战术面板" : "战雷战术面板";
  }
  function applyKimiFoldState(isOpen) {
    const open = Boolean(isOpen);
    if (kimiFoldBody) kimiFoldBody.classList.toggle("hidden", !open);
    if (kimiFoldChevron) kimiFoldChevron.textContent = open ? "▾" : "▸";
    if (btnToggleKimiFold) btnToggleKimiFold.setAttribute("aria-expanded", open ? "true" : "false");
    try {
      localStorage.setItem(KIMI_FOLD_STORAGE_KEY, open ? "1" : "0");
    } catch (_) {
      /* ignore */
    }
  }
  let savedKimiFold = false;
  try {
    savedKimiFold = localStorage.getItem(KIMI_FOLD_STORAGE_KEY) === "1";
  } catch (_) {
    savedKimiFold = false;
  }
  applyKimiFoldState(savedKimiFold);
  if (btnToggleKimiFold) {
    btnToggleKimiFold.addEventListener("click", () => {
      const isOpenNow = kimiFoldBody ? !kimiFoldBody.classList.contains("hidden") : false;
      applyKimiFoldState(!isOpenNow);
    });
  }

  function applyTheme(theme) {
    const isKimi = theme === "kimi";
    currentTheme = isKimi ? "kimi" : "default";
    const brandName = getPanelBrandName(isKimi);
    if (!overlayController || !overlayController.overlayToken) {
      document.title = `${brandName} v3.0`;
    }
    if (brandAccentText) {
      brandAccentText.textContent = isKimi ? "基米" : "战雷";
    }
    if (aboutModalTitle) {
      aboutModalTitle.textContent = `关于 ${brandName} v3.0 (Go 单文件版)`;
    }
    if (kimiFoldStatusBadge) {
      kimiFoldStatusBadge.textContent = isKimi ? "基米模式" : "默认战术";
      kimiFoldStatusBadge.className = isKimi ? "badge badge-cyan" : "badge badge-muted";
    }
    document.body.classList.toggle("theme-kimi", isKimi);
    themeSeg.querySelectorAll(".theme-btn").forEach((b) => {
      b.classList.toggle("active", b.dataset.theme === (isKimi ? "kimi" : "default"));
    });
    if (tacticalCanvas && typeof tacticalCanvas.setTheme === "function") {
      tacticalCanvas.setTheme(currentTheme);
    }
    try {
      localStorage.setItem(THEME_STORAGE_KEY, isKimi ? "kimi" : "default");
    } catch (_) {
      /* ignore */
    }
  }
  let savedTheme = "default";
  try {
    savedTheme = localStorage.getItem(THEME_STORAGE_KEY) || "default";
  } catch (_) {
    savedTheme = "default";
  }
  applyTheme(savedTheme);
  themeSeg.querySelectorAll(".theme-btn").forEach((btn) => {
    btn.addEventListener("click", () => applyTheme(btn.dataset.theme || "default"));
  });

  // [SIDEBAR-GROUPS-BEGIN]
  const SIDEBAR_GROUPS_STORAGE_KEY = "wt_sidebar_groups_v1";

  function initSidebarGroups(doc, storage) {
    let savedMap = {};
    try {
      const raw = storage && typeof storage.getItem === "function" ? storage.getItem(SIDEBAR_GROUPS_STORAGE_KEY) : "";
      if (raw) {
        const parsed = JSON.parse(raw);
        if (parsed && typeof parsed === "object" && !Array.isArray(parsed)) {
          savedMap = parsed;
        }
      }
    } catch (_) {
      savedMap = {};
    }

    const containers = Array.from(
      doc.querySelectorAll("#sidebar .sidebar-group[data-group-id], #sidebar .sidebar-subfold[data-group-id]")
    );
    const byId = new Map();

    function getParts(container) {
      const isSub = Boolean(container.classList && container.classList.contains("sidebar-subfold"));
      const headerSel = isSub ? ".sidebar-subfold-header" : ".sidebar-group-header";
      const bodySel = isSub ? ".sidebar-subfold-body" : ".sidebar-group-body";
      const chevSel = isSub ? ".sidebar-subfold-chevron" : ".sidebar-group-chevron";
      return {
        header: container.querySelector(headerSel),
        body: container.querySelector(bodySel),
        chevron: container.querySelector(chevSel),
      };
    }

    function persistSaved() {
      try {
        if (storage && typeof storage.setItem === "function") {
          storage.setItem(SIDEBAR_GROUPS_STORAGE_KEY, JSON.stringify(savedMap));
        }
      } catch (_) {
        /* ignore */
      }
    }

    function applyGroupState(container, isOpen, persist) {
      const open = Boolean(isOpen);
      const gid = container.getAttribute("data-group-id") || "";
      const { header, body, chevron } = getParts(container);
      if (container.classList) container.classList.toggle("is-collapsed", !open);
      if (body && body.classList) body.classList.toggle("hidden", !open);
      if (header) header.setAttribute("aria-expanded", open ? "true" : "false");
      if (chevron) chevron.textContent = open ? "▾" : "▸";
      if (persist && gid) {
        savedMap[gid] = open;
        persistSaved();
      }
    }

    for (const container of containers) {
      const gid = container.getAttribute("data-group-id") || "";
      if (!gid) continue;
      byId.set(gid, container);
      const hasSaved = Object.prototype.hasOwnProperty.call(savedMap, gid) && typeof savedMap[gid] === "boolean";
      const defaultOpen = container.getAttribute("data-default-open") === "true";
      applyGroupState(container, hasSaved ? savedMap[gid] : defaultOpen, false);

      const { header } = getParts(container);
      if (header) {
        header.addEventListener("click", () => {
          const { body } = getParts(container);
          const isOpenNow = body && body.classList ? !body.classList.contains("hidden") : !container.classList.contains("is-collapsed");
          applyGroupState(container, !isOpenNow, true);
        });
      }
    }

    return {
      isOpen: (gid) => {
        const container = byId.get(gid);
        if (!container) return false;
        const { body } = getParts(container);
        return body && body.classList ? !body.classList.contains("hidden") : !container.classList.contains("is-collapsed");
      },
      setOpen: (gid, open, persist = true) => {
        const container = byId.get(gid);
        if (container) applyGroupState(container, open, persist);
      },
      getSaved: () => ({ ...savedMap }),
    };
  }
  // [SIDEBAR-GROUPS-END]

  const sidebarGroupsCtrl = initSidebarGroups(document, window.localStorage);
  void sidebarGroupsCtrl;

  // 同步分组标题栏镜像状态摘要（如「战局核心控制」右侧空战/陆战状态）
  (function initSidebarMirrorBadges() {
    const mirrors = Array.from(document.querySelectorAll("#sidebar [data-mirror-badge]"));
    for (const mirrorEl of mirrors) {
      const targetId = mirrorEl.getAttribute("data-mirror-badge");
      if (!targetId) continue;
      const srcEl = document.getElementById(targetId);
      if (!srcEl) continue;
      const sync = () => {
        mirrorEl.textContent = srcEl.textContent;
        const colorCls = Array.from(srcEl.classList).find((c) => c.startsWith("badge-") && c !== "badge") || "badge-muted";
        mirrorEl.className = `badge ${colorCls} sidebar-group-summary`;
      };
      sync();
      if (typeof MutationObserver === "function") {
        const mo = new MutationObserver(sync);
        mo.observe(srcEl, { childList: true, characterData: true, subtree: true, attributes: true, attributeFilter: ["class"] });
      }
    }
  })();

  // ---- 多背景图片 & 多警告提示音媒体库（IndexedDB + localStorage 持久化） ----
  const CUSTOM_ASSETS_DB = "wt_tactical_custom_assets_v1";
  const CUSTOM_ASSETS_STORE = "assets";
  const CUSTOM_BG_PREFS_KEY = "wt_tactical_custom_bg_prefs_v1";
  const ACTIVE_BG_ID_KEY = "wt_tactical_active_bg_id_v1";
  const ACTIVE_AUDIO_ID_KEY = "wt_tactical_active_audio_id_v1";

  function openCustomAssetsDB() {
    return new Promise((resolve, reject) => {
      if (!window.indexedDB) {
        reject(new Error("IndexedDB unavailable"));
        return;
      }
      const req = window.indexedDB.open(CUSTOM_ASSETS_DB, 1);
      req.onupgradeneeded = () => {
        const db = req.result;
        if (!db.objectStoreNames.contains(CUSTOM_ASSETS_STORE)) {
          db.createObjectStore(CUSTOM_ASSETS_STORE);
        }
      };
      req.onsuccess = () => resolve(req.result);
      req.onerror = () => reject(req.error || new Error("IndexedDB open failed"));
    });
  }

  async function saveCustomAsset(key, value) {
    const db = await openCustomAssetsDB();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(CUSTOM_ASSETS_STORE, "readwrite");
      tx.objectStore(CUSTOM_ASSETS_STORE).put(value, key);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error || new Error("IndexedDB write failed"));
    });
  }

  async function loadCustomAsset(key) {
    const db = await openCustomAssetsDB();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(CUSTOM_ASSETS_STORE, "readonly");
      const req = tx.objectStore(CUSTOM_ASSETS_STORE).get(key);
      req.onsuccess = () => resolve(req.result || null);
      req.onerror = () => reject(req.error || new Error("IndexedDB read failed"));
    });
  }

  async function deleteCustomAsset(key) {
    const db = await openCustomAssetsDB();
    return new Promise((resolve, reject) => {
      const tx = db.transaction(CUSTOM_ASSETS_STORE, "readwrite");
      tx.objectStore(CUSTOM_ASSETS_STORE).delete(key);
      tx.oncomplete = () => resolve();
      tx.onerror = () => reject(tx.error || new Error("IndexedDB delete failed"));
    });
  }

  function makeMediaId(prefix) {
    return `${prefix}_${Date.now()}_${Math.random().toString(36).slice(2, 7)}`;
  }

  function readFileAsDataUrl(file) {
    return new Promise((resolve, reject) => {
      const reader = new FileReader();
      reader.onload = () => resolve(String(reader.result || ""));
      reader.onerror = () => reject(reader.error || new Error("File read failed"));
      reader.readAsDataURL(file);
    });
  }

  let customBgLibrary = [];
  let activeCustomBgId = "";
  let customAudioLibrary = [];
  let activeCustomAudioId = "";
  try {
    activeCustomBgId = localStorage.getItem(ACTIVE_BG_ID_KEY) || "";
    activeCustomAudioId = localStorage.getItem(ACTIVE_AUDIO_ID_KEY) || "";
  } catch (_) {
    /* ignore */
  }

  let customBgPrefs = { opacity: 32, fit: "cover" };
  try {
    const rawBgPrefs = JSON.parse(localStorage.getItem(CUSTOM_BG_PREFS_KEY) || "null");
    if (rawBgPrefs && typeof rawBgPrefs === "object") {
      customBgPrefs.opacity = Math.min(85, Math.max(10, Number(rawBgPrefs.opacity) || 32));
      customBgPrefs.fit = rawBgPrefs.fit === "contain" ? "contain" : "cover";
    }
  } catch (_) {
    /* ignore */
  }
  let hasCustomBg = false;

  function syncCustomBgStyles() {
    const op = Math.min(85, Math.max(10, Number(customBgPrefs.opacity) || 32));
    if (rangeCustomBgOpacity) rangeCustomBgOpacity.value = String(op);
    if (lblCustomBgOpacity) lblCustomBgOpacity.textContent = `${op}%`;
    if (btnToggleCustomBgFit) {
      btnToggleCustomBgFit.textContent = customBgPrefs.fit === "contain" ? "居中" : "铺满";
    }
    if (customBackdrop) {
      customBackdrop.style.opacity = (op / 100).toFixed(2);
      customBackdrop.classList.toggle("fit-contain", customBgPrefs.fit === "contain");
    }
    if (tacticalCanvas && typeof tacticalCanvas.setCustomBackground === "function") {
      tacticalCanvas.setCustomBackground(hasCustomBg, op / 100);
    }
    try {
      localStorage.setItem(CUSTOM_BG_PREFS_KEY, JSON.stringify(customBgPrefs));
    } catch (_) {
      /* ignore */
    }
  }

  function renderCustomBgList() {
    if (!customBgList) return;
    customBgList.innerHTML = "";
    if (customBgLibrary.length === 0) {
      const hint = document.createElement("div");
      hint.className = "empty-hint";
      hint.textContent = "当前使用默认背景（可上传多张图片点选切换）";
      customBgList.appendChild(hint);
      return;
    }
    for (const item of customBgLibrary) {
      const row = document.createElement("div");
      row.className = "media-item-row" + (item.id === activeCustomBgId ? " active" : "");

      const nameEl = document.createElement("span");
      nameEl.className = "media-item-name";
      nameEl.textContent = item.id === activeCustomBgId ? `✓ ${item.name}` : item.name;
      nameEl.title = item.name;

      const delBtn = document.createElement("button");
      delBtn.className = "btn-mini btn-warn media-item-del";
      delBtn.type = "button";
      delBtn.textContent = "删";
      delBtn.addEventListener("click", async (e) => {
        e.stopPropagation();
        customBgLibrary = customBgLibrary.filter((x) => x.id !== item.id);
        if (activeCustomBgId === item.id) {
          applyActiveCustomBg("");
        } else {
          renderCustomBgList();
        }
        try {
          await saveCustomAsset("custom_bg_library", customBgLibrary);
        } catch (_) {
          /* ignore */
        }
        showToast(`已删除背景图片：${item.name}`, false);
      });

      row.addEventListener("click", () => {
        applyActiveCustomBg(item.id);
        showToast(`已切换背景：${item.name}`, false);
      });

      row.append(nameEl, delBtn);
      customBgList.appendChild(row);
    }
  }

  function applyActiveCustomBg(id) {
    const found = id ? customBgLibrary.find((x) => x.id === id) : null;
    activeCustomBgId = found ? found.id : "";
    try {
      localStorage.setItem(ACTIVE_BG_ID_KEY, activeCustomBgId);
    } catch (_) {
      /* ignore */
    }
    hasCustomBg = Boolean(found && found.dataUrl);
    if (customBackdrop) {
      if (hasCustomBg) {
        customBackdrop.style.backgroundImage = `url("${found.dataUrl}")`;
        customBackdrop.classList.remove("hidden");
      } else {
        customBackdrop.style.backgroundImage = "";
        customBackdrop.classList.add("hidden");
      }
    }
    document.body.classList.toggle("has-custom-bg", hasCustomBg);
    if (customBgControls) customBgControls.classList.toggle("hidden", !hasCustomBg);
    if (btnResetCustomBg) btnResetCustomBg.disabled = !hasCustomBg;
    syncCustomBgStyles();
    renderCustomBgList();
  }

  function renderCustomAudioList() {
    if (!customAudioList) return;
    customAudioList.innerHTML = "";
    if (customAudioLibrary.length === 0) {
      const hint = document.createElement("div");
      hint.className = "empty-hint";
      hint.textContent = "默认使用内置“老吴猫”/RWR警示音（可上传多条切换）";
      customAudioList.appendChild(hint);
      return;
    }
    for (const item of customAudioLibrary) {
      const row = document.createElement("div");
      row.className = "media-item-row" + (item.id === activeCustomAudioId ? " active" : "");

      const nameEl = document.createElement("span");
      nameEl.className = "media-item-name";
      nameEl.textContent = item.id === activeCustomAudioId ? `✓ ${item.name}` : item.name;
      nameEl.title = item.name;

      const delBtn = document.createElement("button");
      delBtn.className = "btn-mini btn-warn media-item-del";
      delBtn.type = "button";
      delBtn.textContent = "删";
      delBtn.addEventListener("click", async (e) => {
        e.stopPropagation();
        customAudioLibrary = customAudioLibrary.filter((x) => x.id !== item.id);
        if (activeCustomAudioId === item.id) {
          applyActiveCustomAudio("");
        } else {
          renderCustomAudioList();
        }
        try {
          await saveCustomAsset("custom_audio_library", customAudioLibrary);
        } catch (_) {
          /* ignore */
        }
        showToast(`已删除提示音：${item.name}`, false);
      });

      row.addEventListener("click", () => {
        applyActiveCustomAudio(item.id);
        playAllyAlertSound(true);
        showToast(`已切换警告提示音：${item.name}`, false);
      });

      row.append(nameEl, delBtn);
      customAudioList.appendChild(row);
    }
  }

  function applyActiveCustomAudio(id) {
    const found = id ? customAudioLibrary.find((x) => x.id === id) : null;
    activeCustomAudioId = found ? found.id : "";
    try {
      localStorage.setItem(ACTIVE_AUDIO_ID_KEY, activeCustomAudioId);
    } catch (_) {
      /* ignore */
    }
    if (found && found.dataUrl) {
      const audio = new Audio(found.dataUrl);
      audio.preload = "auto";
      audio.volume = 0.92;
      customAlertAudio = audio;
      if (btnResetCustomAudio) btnResetCustomAudio.disabled = false;
    } else {
      customAlertAudio = null;
      if (btnResetCustomAudio) btnResetCustomAudio.disabled = true;
    }
    renderCustomAudioList();
  }

  (async function initCustomMediaLibraries() {
    try {
      const [bgLib, legacyBg, audioLib, legacyAudio] = await Promise.all([
        loadCustomAsset("custom_bg_library"),
        loadCustomAsset("custom_bg_image"),
        loadCustomAsset("custom_audio_library"),
        loadCustomAsset("custom_alert_audio"),
      ]);

      customBgLibrary = Array.isArray(bgLib) ? bgLib : [];
      if (legacyBg && legacyBg.dataUrl) {
        const migrated = {
          id: makeMediaId("bg"),
          name: legacyBg.name || "自定义背景",
          dataUrl: legacyBg.dataUrl,
          addedAt: Date.now(),
        };
        customBgLibrary.push(migrated);
        activeCustomBgId = migrated.id;
        await saveCustomAsset("custom_bg_library", customBgLibrary);
        await deleteCustomAsset("custom_bg_image");
      }
      applyActiveCustomBg(activeCustomBgId);

      customAudioLibrary = Array.isArray(audioLib) ? audioLib : [];
      if (legacyAudio && legacyAudio.dataUrl) {
        const migrated = {
          id: makeMediaId("aud"),
          name: legacyAudio.name || "自定义提示音",
          dataUrl: legacyAudio.dataUrl,
          addedAt: Date.now(),
        };
        customAudioLibrary.push(migrated);
        activeCustomAudioId = migrated.id;
        await saveCustomAsset("custom_audio_library", customAudioLibrary);
        await deleteCustomAsset("custom_alert_audio");
      }
      applyActiveCustomAudio(activeCustomAudioId);
    } catch (_) {
      applyActiveCustomBg("");
      applyActiveCustomAudio("");
    }
  })();

  if (btnUploadCustomAudio && inputCustomAudio) {
    btnUploadCustomAudio.addEventListener("click", () => inputCustomAudio.click());
    inputCustomAudio.addEventListener("change", async () => {
      const files = Array.from(inputCustomAudio.files || []);
      inputCustomAudio.value = "";
      if (files.length === 0) return;
      let lastAddedId = "";
      let addedCount = 0;
      for (const file of files) {
        if (file.size > 8 * 1024 * 1024) {
          showToast(`${file.name} 超过 8MB，已跳过`, true);
          continue;
        }
        try {
          const dataUrl = await readFileAsDataUrl(file);
          if (!dataUrl.startsWith("data:audio/") && !dataUrl.startsWith("data:application/")) {
            showToast(`${file.name} 不是有效音频格式`, true);
            continue;
          }
          const item = { id: makeMediaId("aud"), name: file.name, dataUrl, addedAt: Date.now() };
          customAudioLibrary.push(item);
          lastAddedId = item.id;
          addedCount += 1;
        } catch (_) {
          /* ignore */
        }
      }
      if (addedCount > 0) {
        applyActiveCustomAudio(lastAddedId);
        try {
          await saveCustomAsset("custom_audio_library", customAudioLibrary);
        } catch (_) {
          /* ignore */
        }
        showToast(`已导入 ${addedCount} 条警告提示音`, false);
      }
    });
  }

  if (btnResetCustomAudio) {
    btnResetCustomAudio.addEventListener("click", () => {
      applyActiveCustomAudio("");
      showToast("已恢复默认提示音（内置老吴猫/RWR）", false);
    });
  }

  if (btnUploadCustomBg && inputCustomBg) {
    btnUploadCustomBg.addEventListener("click", () => inputCustomBg.click());
    inputCustomBg.addEventListener("change", async () => {
      const files = Array.from(inputCustomBg.files || []);
      inputCustomBg.value = "";
      if (files.length === 0) return;
      let lastAddedId = "";
      let addedCount = 0;
      for (const file of files) {
        if (file.size > 10 * 1024 * 1024) {
          showToast(`${file.name} 超过 10MB，已跳过`, true);
          continue;
        }
        try {
          const dataUrl = await readFileAsDataUrl(file);
          if (!dataUrl.startsWith("data:image/")) {
            showToast(`${file.name} 不是有效图片格式`, true);
            continue;
          }
          const item = { id: makeMediaId("bg"), name: file.name, dataUrl, addedAt: Date.now() };
          customBgLibrary.push(item);
          lastAddedId = item.id;
          addedCount += 1;
        } catch (_) {
          /* ignore */
        }
      }
      if (addedCount > 0) {
        applyActiveCustomBg(lastAddedId);
        try {
          await saveCustomAsset("custom_bg_library", customBgLibrary);
        } catch (_) {
          /* ignore */
        }
        showToast(`已导入 ${addedCount} 张背景图片`, false);
      }
    });
  }

  if (btnResetCustomBg) {
    btnResetCustomBg.addEventListener("click", () => {
      applyActiveCustomBg("");
      showToast("已恢复默认背景", false);
    });
  }

  if (rangeCustomBgOpacity) {
    rangeCustomBgOpacity.addEventListener("input", () => {
      customBgPrefs.opacity = Math.min(85, Math.max(10, Number(rangeCustomBgOpacity.value) || 32));
      syncCustomBgStyles();
    });
  }

  if (btnToggleCustomBgFit) {
    btnToggleCustomBgFit.addEventListener("click", () => {
      customBgPrefs.fit = customBgPrefs.fit === "contain" ? "cover" : "contain";
      syncCustomBgStyles();
    });
  }

  // ---- 双轨对局打分、历史分数波动与可选外部 AI API ----
  const TAG_LABELS = {
    flank_anchor: "高压顶线",
    iron_defender: "卡线牵制",
    marathon_grinder: "满编拉锯",
    clean_carry: "稳健续航",
    recon_eye: "战场之眼",
    cap_contributor: "据点推进",
    mobile_flanker: "穿插游走",
    fast_attrition: "节奏偏快",
    low_presence: "后方休整",
    air_bomber: "精准轰炸",
    low_pullup_save: "贴地救机",
    high_g_survivor: "过载保翼",
    bvr_evader: "空战周旋",
  };

  const matchStats = {
    active: false,
    matchId: "",
    startTs: 0,
    lastActiveTs: 0,
    matchSeq: 0,
    hudKills: 0,
    hudHitsTaken: 0,
    hudHitsDealt: 0,
    peakCapLead: 0,
    hudResult: "",
    subModesUsed: [],
    mapName: "",
    mapSignature: "",
    mapGeneration: null,
    mapId: "",
    standbySinceTs: 0,
    vehicle: "",
    groundClass: "",
    distanceM: 0,
    droneSec: 0,
    droneCombatSec: 0,
    droneDistanceM: 0,
    maxSpeed: 0,
    selfDeaths: 0,
    nearbyAllyLosses: 0,
    aliveSec: 0,
    currentLifeSec: 0,
    maxLifeSec: 0,
    combatZoneSec: 0,
    holdZoneSec: 0,
    pressureSurviveSec: 0,
    capPresenceSec: 0,
    capFlipNearby: 0,
    recentAllyLossUntil: 0,
    prevCapHostile: {},
    lastPos: null,
    lastPosTs: 0,
    mapWidthM: 2048,
    droneControlActive: false,
    droneGraceUntil: 0,
  };
  let historyCache = { records: [], summary: { count: 0 } };
  let isSettlingMatch = false;
  let lastSettledRecord = null;
  let lastSettledMatchId = "";
  let historyScope = "all"; // "all" | "today" | "session"
  let historyView = "detail"; // "detail" | "maps" | "vehicles"
  let trendChartPoints = [];
  let highlightedRecordId = "";
  let selectedReplayEventId = "";
  let replayMapImgCache = new Map();
  let lastPainMapNoticeKey = "";

  function escapeHtml(str) {
    return String(str || "")
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;");
  }

  function isHostileCapColor(obj) {
    if (!obj) return true;
    if (Array.isArray(obj.color) && obj.color.length >= 3) {
      const [r, g, b] = obj.color.map(Number);
      if (b >= 150 && b > r + 35) return false;
      return r >= 140 || (r >= 120 && g >= 120 && b >= 120);
    }
    const raw = String(obj.color || "").trim().toLowerCase();
    if (!raw) return true;
    if (raw.startsWith("#") && raw.length === 7) {
      const r = parseInt(raw.slice(1, 3), 16);
      const b = parseInt(raw.slice(5, 7), 16);
      if (b >= 150 && b > r + 35) return false;
      return true;
    }
    return !/blue|cyan|#00|#1|#2|#3/.test(raw);
  }

  function getRecEndedAt(r) {
    return Number((r && (r.ended_at || r.timestamp)) || 0);
  }

  function getRecStartedAt(r) {
    if (r && r.started_at) return Number(r.started_at);
    const end = getRecEndedAt(r);
    const dur = Number((r && r.duration_sec) || 0);
    return end > 0 && dur > 0 ? Math.max(0, end - dur) : end;
  }

  function pad2(n) {
    return String(n).padStart(2, "0");
  }

  function formatDurShort(sec) {
    const s = Math.max(0, Math.round(Number(sec) || 0));
    const m = Math.floor(s / 60);
    const rem = s % 60;
    return `${m}m${pad2(rem)}s`;
  }

  function formatMatchTimeCell(r) {
    const endSec = getRecEndedAt(r);
    const startSec = getRecStartedAt(r);
    const dtEnd = new Date(endSec * 1000);
    const dtStart = new Date(startSec * 1000);
    const now = new Date();
    const sameYear = dtEnd.getFullYear() === now.getFullYear();
    const sameDay =
      sameYear && dtEnd.getMonth() === now.getMonth() && dtEnd.getDate() === now.getDate();

    const hm = `${pad2(dtEnd.getHours())}:${pad2(dtEnd.getMinutes())}`;
    let main = hm;
    if (!sameDay) {
      const md = `${pad2(dtEnd.getMonth() + 1)}-${pad2(dtEnd.getDate())}`;
      main = sameYear ? `${md} ${hm}` : `${dtEnd.getFullYear()}-${md}`;
    }

    const dur = Number((r && r.duration_sec) || 0);
    const alive = Number((r && r.alive_sec) || 0);
    let sub = dur > 0 ? formatDurShort(dur) : "--";
    if (alive > 0 && dur > 0 && dur - alive > 20) {
      sub = `活${Math.round(alive / 60)}m / ${Math.round(dur / 60)}m`;
    }

    const seqPrefix = r && r.match_seq ? `第${r.match_seq}局 · ` : "";
    const startFull = `${dtStart.getFullYear()}-${pad2(dtStart.getMonth() + 1)}-${pad2(dtStart.getDate())} ${pad2(dtStart.getHours())}:${pad2(dtStart.getMinutes())}:${pad2(dtStart.getSeconds())}`;
    const endTimeOnly = `${pad2(dtEnd.getHours())}:${pad2(dtEnd.getMinutes())}:${pad2(dtEnd.getSeconds())}`;
    const aliveTip = alive > 0 ? `，存活${formatDurShort(alive)}` : "";
    const title = `${seqPrefix}${startFull} ~ ${endTimeOnly}（历时${formatDurShort(dur)}${aliveTip}）`;
    return { main, sub, title };
  }

  function formatDisplayVehicle(r) {
    const raw = String((r && r.vehicle) || "").trim();
    if (window.WTVehicleMeta && window.WTVehicleMeta.isPlaceholderVehicle?.(raw)) {
      const lbl = r && r.ground_class && window.WTVehicleMeta.CLASS_LABELS?.[r.ground_class];
      return { text: lbl ? `${lbl}(未知)` : "陆战(旧)", rawTitle: raw || "未知载具" };
    }
    return { text: raw || "--", rawTitle: raw || "未知载具" };
  }

  function formatBreakdownText(bd) {
    if (!bd) return "";
    const parts = [
      `基准${bd.base ?? 55}`,
      `生存+${bd.survival ?? 0}`,
      `存在+${bd.presence ?? 0}`,
      `承压+${bd.pressure ?? 0}`,
    ];
    if (bd.recon) parts.push(`侦察+${bd.recon}`);
    if (bd.zero_death_bonus) parts.push(`零死+${bd.zero_death_bonus}`);
    if (bd.death_penalty) parts.push(`战损${bd.death_penalty}`);
    if (bd.low_active_adj) parts.push(`活跃${bd.low_active_adj}`);
    if (bd.confidence_adj) parts.push(`平滑${bd.confidence_adj > 0 ? "+" + bd.confidence_adj : bd.confidence_adj}`);
    return parts.join(" · ");
  }

  function filterRecordsByScope(recs, scope) {
    if (!Array.isArray(recs) || recs.length === 0) return [];
    if (scope === "today") {
      const now = new Date();
      return recs.filter((r) => {
        const d = new Date(getRecEndedAt(r) * 1000);
        return d.getFullYear() === now.getFullYear() && d.getMonth() === now.getMonth() && d.getDate() === now.getDate();
      });
    }
    if (scope === "session") {
      let startIdx = recs.length - 1;
      for (let i = recs.length - 1; i > 0; i--) {
        const gap = getRecStartedAt(recs[i]) - getRecEndedAt(recs[i - 1]);
        if (gap > 1800) break;
        startIdx = i - 1;
      }
      return recs.slice(startIdx);
    }
    return recs;
  }

  function maybeNotifyPainMap(mapName, live) {
    if (!mapName || mapName === "未知地图") return;
    const key = `${live.map_signature || ""}|${live.match?.seq ?? ""}|${mapName}`;
    if (key === lastPainMapNoticeKey) return;
    const recs = historyCache.records || [];
    const same = recs.filter((r) => r.map_name === mapName);
    if (same.length >= 3) {
      const avg = same.reduce((s, r) => s + Number(r.score || 0), 0) / same.length;
      if (avg < 58) {
        lastPainMapNoticeKey = key;
        showToast(`历史提示：${mapName} 近 ${same.length} 局均分 ${avg.toFixed(1)}，开局建议先稳健控线`, false);
      }
    }
  }

  function resetMatchStats() {
    matchStats.active = false;
    matchStats.matchId = "";
    matchStats.startTs = 0;
    matchStats.lastActiveTs = 0;
    matchStats.matchSeq = 0;
    matchStats.hudKills = 0;
    matchStats.hudHitsTaken = 0;
    matchStats.hudHitsDealt = 0;
    matchStats.peakCapLead = 0;
    matchStats.hudResult = "";
    matchStats.subModesUsed = [];
    matchStats.mapName = "";
    matchStats.mapSignature = "";
    matchStats.mapGeneration = null;
    matchStats.mapId = "";
    matchStats.standbySinceTs = 0;
    matchStats.vehicle = "";
    matchStats.groundClass = "";
    matchStats.distanceM = 0;
    matchStats.droneSec = 0;
    matchStats.droneCombatSec = 0;
    matchStats.droneDistanceM = 0;
    matchStats.maxSpeed = 0;
    matchStats.selfDeaths = 0;
    matchStats.nearbyAllyLosses = 0;
    matchStats.aliveSec = 0;
    matchStats.currentLifeSec = 0;
    matchStats.maxLifeSec = 0;
    matchStats.combatZoneSec = 0;
    matchStats.holdZoneSec = 0;
    matchStats.pressureSurviveSec = 0;
    matchStats.capPresenceSec = 0;
    matchStats.capFlipNearby = 0;
    matchStats.recentAllyLossUntil = 0;
    matchStats.prevCapHostile = {};
    matchStats.lastPos = null;
    matchStats.lastPosTs = 0;
    matchStats.droneControlActive = false;
    matchStats.droneGraceUntil = 0;
    matchStats.everValidAlive = false;
  }

  function updateMatchStatsFromLive(live, entry) {
    const now = Date.now();
    const tel = live.telemetry || {};
    const objs = Array.isArray(live.objects) ? live.objects : [];
    const player = objs.find((o) => o && o.role === "player");
    const tm = live.terrain_map || null;
    const terrainName = tm ? String(tm.name_zh || tm.name_en || tm.level_id || "").trim() : "";
    const resolvedMapName = String(entry ? entry.name : terrainName || live.matched_map_id || "").trim();
    const hasValidMap = Boolean(
      resolvedMapName && resolvedMapName !== "未知地图" && resolvedMapName.toLowerCase() !== "unknown"
    );
    const meta = window.WTVehicleMeta
      ? window.WTVehicleMeta.resolvePlayerVehicle(tel.vehicle_type, player ? player.icon : "")
      : null;
    const rawVeh = String(tel.vehicle_type || "").trim();
    const candidateVeh =
      meta && !meta.isPlaceholder && meta.shortName
        ? meta.shortName
        : rawVeh && !window.WTVehicleMeta?.isPlaceholderVehicle?.(rawVeh)
          ? rawVeh
          : "";
    const hasValidVehicle = Boolean(candidateVeh && candidateVeh.length >= 2);

    if (!matchStats.active) {
      matchStats.active = true;
      matchStats.startTs = now;
      matchStats.lastActiveTs = now;
      matchStats.matchSeq = 0;
      matchStats.hudKills = 0;
      matchStats.hudHitsTaken = 0;
      matchStats.hudHitsDealt = 0;
      matchStats.peakCapLead = 0;
      matchStats.hudResult = "";
      matchStats.distanceM = 0;
      matchStats.droneSec = 0;
      matchStats.droneCombatSec = 0;
      matchStats.droneDistanceM = 0;
      matchStats.maxSpeed = 0;
      matchStats.selfDeaths = 0;
      matchStats.nearbyAllyLosses = 0;
      matchStats.aliveSec = 0;
      matchStats.currentLifeSec = 0;
      matchStats.maxLifeSec = 0;
      matchStats.combatZoneSec = 0;
      matchStats.holdZoneSec = 0;
      matchStats.pressureSurviveSec = 0;
      matchStats.capPresenceSec = 0;
      matchStats.capFlipNearby = 0;
      matchStats.recentAllyLossUntil = 0;
      matchStats.prevCapHostile = {};
      matchStats.lastPos = null;
      matchStats.lastPosTs = 0;
      matchStats.droneControlActive = false;
      matchStats.droneGraceUntil = 0;
      matchStats.everValidAlive = false;
    }
    const prevActiveTs = matchStats.lastActiveTs || now;
    const frameDtSec = Math.max(0.04, Math.min(1.5, (now - prevActiveTs) / 1000));
    matchStats.lastActiveTs = now;
    if (live.match && typeof live.match.seq === "number") {
      matchStats.matchSeq = live.match.seq;
    }
    if (live.lifecycle) {
      if (live.lifecycle.match_id) {
        matchStats.matchId = live.lifecycle.match_id;
      }
      if (typeof live.lifecycle.self_deaths === "number") {
        matchStats.selfDeaths = live.lifecycle.self_deaths;
      }
      if (typeof live.lifecycle.hud_kills === "number") {
        matchStats.hudKills = live.lifecycle.hud_kills;
      }
      if (typeof live.lifecycle.hud_hits_taken === "number") {
        matchStats.hudHitsTaken = live.lifecycle.hud_hits_taken;
      }
      if (typeof live.lifecycle.hud_hits_dealt === "number") {
        matchStats.hudHitsDealt = live.lifecycle.hud_hits_dealt;
      }
      if (live.lifecycle.hud_result) {
        matchStats.hudResult = live.lifecycle.hud_result;
      }
      if (Array.isArray(live.lifecycle.sub_modes_used)) {
        matchStats.subModesUsed = live.lifecycle.sub_modes_used;
      }
    }

    matchStats.standbySinceTs = 0;
    matchStats.mapSignature = live.map_signature || matchStats.mapSignature;
    if (live.map_generation !== undefined && live.map_generation !== null) {
      matchStats.mapGeneration = live.map_generation;
    }
    matchStats.mapId = live.matched_map_id || matchStats.mapId;
    if (hasValidMap) {
      matchStats.mapName = resolvedMapName;
    } else if (!matchStats.mapName) {
      matchStats.mapName = "未知地图";
    }
    const speedKmh = typeof tel.speed_kmh === "number" ? tel.speed_kmh : 0;
    const droneWindow =
      matchStats.droneControlActive ||
      tacticalCanvas.isDroneWindowActive() ||
      Boolean(window.WTTacticalEngine?.isDroneVehicle?.(tel.vehicle_type, player));

    const hint = live.physical_hint || {};
    if (typeof hint.width_m === "number" && hint.width_m > 0) {
      matchStats.mapWidthM = hint.width_m;
    }

    const playerValidOnMap = Boolean(
      player &&
        typeof player.x === "number" &&
        typeof player.y === "number" &&
        player.x >= 0 &&
        player.x <= 1 &&
        player.y >= 0 &&
        player.y <= 1
    );

    if (playerValidOnMap) {
      if (matchStats.lastPos) {
        const dtSec = matchStats.lastPosTs ? (now - matchStats.lastPosTs) / 1000 : 0.125;
        const step = window.WTTacticalEngine?.classifyGroundStep?.({
          dxNorm: player.x - matchStats.lastPos.x,
          dyNorm: player.y - matchStats.lastPos.y,
          mapWidthM: matchStats.mapWidthM,
          dtSec,
          speedKmh,
          airModeActive: tacticalCanvas.airModeActive,
          droneWindowActive: droneWindow,
        });
        if (step && step.kind === "drone") {
          matchStats.droneDistanceM += step.meters;
        } else if (step && step.kind === "ground") {
          matchStats.distanceM += step.meters;
        }
      }
      matchStats.lastPos = { x: player.x, y: player.y };
      matchStats.lastPosTs = now;
    }

    const telValid = tel.valid === true || tel.indicators_valid === true || tel.state_valid === true;
    const hasRealVehicleNow =
      hasValidVehicle ||
      Boolean(matchStats.vehicle && !window.WTVehicleMeta?.isPlaceholderVehicle?.(matchStats.vehicle));
    if (((playerValidOnMap && tel.valid !== false) || telValid) && hasRealVehicleNow) {
      matchStats.everValidAlive = true;
    }

    if (droneWindow) {
      if (playerValidOnMap && tel.valid !== false) {
        matchStats.droneSec += frameDtSec;
        matchStats.aliveSec += frameDtSec;
        matchStats.currentLifeSec += frameDtSec;
        if (matchStats.currentLifeSec > matchStats.maxLifeSec) {
          matchStats.maxLifeSec = matchStats.currentLifeSec;
        }
        const mapW = matchStats.mapWidthM || 2048;
        let droneFromSpawnM = Infinity;
        let droneToCombatM = Infinity;
        let hasCombatAnchors = false;
        for (const o of objs) {
          if (!o || typeof o.x !== "number" || typeof o.y !== "number") continue;
          if (o.role === "spawn_ally") {
            const dM = Math.hypot(player.x - o.x, player.y - o.y) * mapW;
            if (dM < droneFromSpawnM) droneFromSpawnM = dM;
          } else if (o.role === "capture_zone" || o.role === "spawn_enemy" || o.role === "ally") {
            hasCombatAnchors = true;
            const dM = Math.hypot(player.x - o.x, player.y - o.y) * mapW;
            if (dM < droneToCombatM) droneToCombatM = dM;
          }
        }
        const droneInReconRange =
          (!Number.isFinite(droneFromSpawnM) || droneFromSpawnM > 120) &&
          (!hasCombatAnchors || droneToCombatM <= 3000);

        let parkedInCombat = false;
        const parkedPos = tacticalCanvas.getLastGroundPlayerPos?.();
        if (parkedPos) {
          let minSpawnM = Infinity;
          for (const o of objs) {
            if (o && o.role === "spawn_ally" && typeof o.x === "number" && typeof o.y === "number") {
              const dM = Math.hypot(parkedPos.x - o.x, parkedPos.y - o.y) * mapW;
              if (dM < minSpawnM) minSpawnM = dM;
            }
          }
          if (!Number.isFinite(minSpawnM) || minSpawnM > 120) {
            parkedInCombat = true;
          }
        }
        if (droneInReconRange) {
          matchStats.droneCombatSec += frameDtSec;
        }
        if (droneInReconRange || parkedInCombat) {
          matchStats.combatZoneSec += frameDtSec;
        }
      }
      return;
    }

    if ((playerValidOnMap && tel.valid !== false) || telValid) {
      matchStats.aliveSec += frameDtSec;
      matchStats.currentLifeSec += frameDtSec;
      if (matchStats.currentLifeSec > matchStats.maxLifeSec) {
        matchStats.maxLifeSec = matchStats.currentLifeSec;
      }

      if (playerValidOnMap) {
        const mapW = matchStats.mapWidthM || 2048;
        let minSpawnM = Infinity;
        for (const o of objs) {
          if (o && o.role === "spawn_ally" && typeof o.x === "number" && typeof o.y === "number") {
            const dM = Math.hypot(player.x - o.x, player.y - o.y) * mapW;
            if (dM < minSpawnM) minSpawnM = dM;
          }
        }
        const inCombat = !Number.isFinite(minSpawnM) || tacticalCanvas.airModeActive || minSpawnM > 120;
        if (inCombat) {
          matchStats.combatZoneSec += frameDtSec;
          if (speedKmh < 12) {
            matchStats.holdZoneSec += frameDtSec;
          }
        }

        let inDanger = now <= matchStats.recentAllyLossUntil;
        if (!inDanger && typeof tacticalCanvas.getDangerZones === "function") {
          for (const dz of tacticalCanvas.getDangerZones()) {
            if (dz && Math.hypot(player.x - dz.x, player.y - dz.y) * mapW <= 150) {
              inDanger = true;
              break;
            }
          }
        }
        if (inDanger) {
          matchStats.pressureSurviveSec += frameDtSec;
        }

        let inCapZone = false;
        let allyCaps = 0;
        let enemyCaps = 0;
        for (const o of objs) {
          if (!o || o.role !== "capture_zone" || typeof o.x !== "number" || typeof o.y !== "number") continue;
          let capR = 0;
          let capB = 0;
          if (Array.isArray(o.color) && o.color.length >= 3) {
            capR = Number(o.color[0]) || 0;
            capB = Number(o.color[2]) || 0;
          } else {
            const rawC = String(o.color || "").trim().toLowerCase();
            if (rawC.startsWith("#") && rawC.length === 7) {
              capR = parseInt(rawC.slice(1, 3), 16) || 0;
              capB = parseInt(rawC.slice(5, 7), 16) || 0;
            }
          }
          if (capB >= 150 && capB > capR + 35) {
            allyCaps += 1;
          } else if (capR >= 150 && capR > capB + 35) {
            enemyCaps += 1;
          }
          const dCapM = Math.hypot(player.x - o.x, player.y - o.y) * mapW;
          if (dCapM <= 100) {
            inCapZone = true;
          }
          const capKey = `${Math.round(o.x * 20)}_${Math.round(o.y * 20)}`;
          const hostileNow = isHostileCapColor(o);
          const wasHostile = matchStats.prevCapHostile[capKey];
          if (wasHostile === true && hostileNow === false && dCapM <= 120) {
            matchStats.capFlipNearby += 1;
          }
          matchStats.prevCapHostile[capKey] = hostileNow;
        }
        if (allyCaps >= 1 && allyCaps - enemyCaps > (matchStats.peakCapLead || 0)) {
          matchStats.peakCapLead = allyCaps - enemyCaps;
        }
        if (inCapZone) {
          matchStats.capPresenceSec += frameDtSec;
        }
      }
    }

    if (tel.vehicle_type || player?.icon) {
      const meta = window.WTVehicleMeta
        ? window.WTVehicleMeta.resolvePlayerVehicle(tel.vehicle_type, player ? player.icon : "")
        : null;
      if (meta) {
        if (meta.groundClass) matchStats.groundClass = meta.groundClass;
        if (!meta.isPlaceholder && meta.shortName) {
          matchStats.vehicle = meta.shortName;
        } else if (!matchStats.vehicle || window.WTVehicleMeta?.isPlaceholderVehicle?.(matchStats.vehicle)) {
          matchStats.vehicle = meta.displayName || "陆战载具";
        }
      } else if (tel.vehicle_type && !window.WTVehicleMeta?.isPlaceholderVehicle?.(tel.vehicle_type)) {
        matchStats.vehicle = tel.vehicle_type;
      }
    }
    if (speedKmh > matchStats.maxSpeed && speedKmh < 115) {
      matchStats.maxSpeed = speedKmh;
    }
  }

  async function settleCurrentMatch(forceManual) {
    if (isSettlingMatch) return;
    if (!matchStats.active) {
      if (forceManual) showToast("当前未处于活跃对局中", true);
      return;
    }
    const startedAtSec = Math.round((matchStats.startTs || Date.now()) / 1000);
    const endedAtSec = Math.max(startedAtSec + 1, Math.round((matchStats.lastActiveTs || Date.now()) / 1000));
    const durSec = Math.max(1, endedAtSec - startedAtSec);
    const mapSigOrName = matchStats.mapSignature || matchStats.mapId || matchStats.mapName || "m";
    const matchKey = `${mapSigOrName}_${Math.floor(startedAtSec / 60)}`;
    const payload = {
      map_name: matchStats.mapName || "未知地图",
      map_id: matchStats.mapId || "",
      vehicle: matchStats.vehicle || "陆战载具",
      ground_class: matchStats.groundClass || "",
      match_id: matchStats.matchId || "",
      match_seq: matchStats.matchSeq || 0,
      match_key: matchKey,
      started_at: startedAtSec,
      ended_at: endedAtSec,
      duration_sec: durSec,
      distance_m: Math.round(matchStats.distanceM),
      max_speed_kmh: matchStats.maxSpeed,
      self_deaths: matchStats.selfDeaths,
      hud_kills: matchStats.hudKills || 0,
      hud_hits_taken: matchStats.hudHitsTaken || 0,
      hud_hits_dealt: matchStats.hudHitsDealt || 0,
      peak_cap_lead: matchStats.peakCapLead || 0,
      hud_deaths: matchStats.selfDeaths,
      hud_result: matchStats.hudResult || "",
      sub_modes_used: Array.isArray(matchStats.subModesUsed) ? matchStats.subModesUsed : [],
      nearby_ally_losses: matchStats.nearbyAllyLosses,
      alive_sec: Math.round(matchStats.aliveSec),
      max_life_sec: Math.round(matchStats.maxLifeSec),
      combat_zone_sec: Math.round(matchStats.combatZoneSec),
      hold_zone_sec: Math.round(matchStats.holdZoneSec),
      pressure_survive_sec: Math.round(matchStats.pressureSurviveSec),
      cap_presence_sec: Math.round(matchStats.capPresenceSec),
      cap_flip_nearby: Math.round(matchStats.capFlipNearby),
      drone_sec: Math.round(matchStats.droneSec),
      drone_combat_sec: Math.round(matchStats.droneCombatSec),
      drone_distance_m: Math.round(matchStats.droneDistanceM),
      ever_valid_alive: Boolean(matchStats.everValidAlive),
      strategy_tier: tacticalCanvas.strategyTier || "off",
    };
    const decision = window.WTTacticalEngine?.shouldRecordMatchSettlement
      ? window.WTTacticalEngine.shouldRecordMatchSettlement(payload, lastSettledRecord, {
          forceManual,
          nowMs: Date.now(),
        })
      : { accept: true, reason: "ok" };
    if (!decision.accept) {
      resetMatchStats();
      if (forceManual) {
        const isDup =
          decision.reason === "duplicate_short_window" ||
          decision.reason === "duplicate_near_identical";
        showToast(
          isDup ? "短时间内已结算过同图同载具对局，已自动去重" : "本局尚无有效推进或交战数据，已跳过空记录",
          false
        );
      }
      return;
    }

    resetMatchStats();
    isSettlingMatch = true;
    try {
      const resp = await fetch("/api/history/record", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify(payload),
      });
      const data = await resp.json();
      if (resp.ok && data.ok) {
        if (data.skipped) {
          return;
        }
        lastSettledRecord = {
          ts: Date.now(),
          map_name: payload.map_name,
          vehicle: payload.vehicle,
          distance_m: payload.distance_m,
          self_deaths: payload.self_deaths,
        };
        historyCache = { records: data.records || [], summary: data.summary || {} };
        renderHistoryModal();
        const r = data.record;
        const srcTag = r.source === "ai" ? "AI" : "规则";
        showToast(`本局已结算 [${srcTag}]：${r.score} 分`);
        if (forceManual) {
          historyModal.classList.remove("hidden");
        }
      }
    } catch (err) {
      if (forceManual) showToast(err?.message || "结算战局失败", true);
    } finally {
      isSettlingMatch = false;
    }
  }

  function renderScoreTrendChart(records) {
    const ctx = scoreTrendCanvas.getContext("2d");
    const w = scoreTrendCanvas.width;
    const h = scoreTrendCanvas.height;
    ctx.clearRect(0, 0, w, h);
    trendChartPoints = [];
    if (scoreTrendTooltip) scoreTrendTooltip.classList.add("hidden");

    ctx.fillStyle = "rgba(10, 14, 22, 0.65)";
    ctx.fillRect(0, 0, w, h);

    if (!records || records.length === 0) {
      ctx.fillStyle = "rgba(148, 163, 184, 0.7)";
      ctx.font = "12px 'Microsoft YaHei', sans-serif";
      ctx.textAlign = "center";
      ctx.fillText("当前范围暂无历史对局得分数据", w / 2, h / 2);
      return;
    }

    const recent = records.slice(-24);
    const padL = 32;
    const padR = 16;
    const padT = 16;
    const padB = 20;
    const plotW = w - padL - padR;
    const plotH = h - padT - padB;

    // Grid & Y labels (0, 50, 100)
    ctx.strokeStyle = "rgba(148, 163, 184, 0.16)";
    ctx.lineWidth = 1;
    ctx.font = "10px Consolas, monospace";
    ctx.fillStyle = "rgba(148, 163, 184, 0.75)";
    ctx.textAlign = "right";
    for (const val of [0, 50, 100]) {
      const yy = padT + plotH * (1 - val / 100);
      ctx.beginPath();
      ctx.moveTo(padL, yy);
      ctx.lineTo(w - padR, yy);
      ctx.stroke();
      ctx.fillText(String(val), padL - 5, yy + 3);
    }

    // Average line
    const avg = recent.reduce((s, r) => s + r.score, 0) / recent.length;
    const avgY = padT + plotH * (1 - avg / 100);
    ctx.save();
    ctx.strokeStyle = "rgba(250, 204, 21, 0.55)";
    ctx.setLineDash([4, 4]);
    ctx.beginPath();
    ctx.moveTo(padL, avgY);
    ctx.lineTo(w - padR, avgY);
    ctx.stroke();
    ctx.restore();

    const pts = recent.map((r, idx) => ({
      x: recent.length === 1 ? padL + plotW / 2 : padL + (plotW * idx) / (recent.length - 1),
      y: padT + plotH * (1 - Math.max(0, Math.min(100, r.score)) / 100),
      r,
    }));
    trendChartPoints = pts;

    // Session / cross-day separator lines
    for (let i = 1; i < pts.length; i++) {
      const gap = getRecStartedAt(pts[i].r) - getRecEndedAt(pts[i - 1].r);
      const dPrev = new Date(getRecEndedAt(pts[i - 1].r) * 1000);
      const dCurr = new Date(getRecEndedAt(pts[i].r) * 1000);
      const crossDay =
        dPrev.getFullYear() !== dCurr.getFullYear() ||
        dPrev.getMonth() !== dCurr.getMonth() ||
        dPrev.getDate() !== dCurr.getDate();
      if (gap > 1800 || crossDay) {
        const midX = (pts[i - 1].x + pts[i].x) / 2;
        ctx.save();
        ctx.strokeStyle = crossDay ? "rgba(250, 204, 21, 0.25)" : "rgba(148, 163, 184, 0.22)";
        ctx.setLineDash([2, 3]);
        ctx.beginPath();
        ctx.moveTo(midX, padT);
        ctx.lineTo(midX, h - padB);
        ctx.stroke();
        ctx.restore();
      }
    }

    if (pts.length >= 2) {
      ctx.strokeStyle = "#38bdf8";
      ctx.lineWidth = 2.2;
      ctx.beginPath();
      pts.forEach((p, i) => (i === 0 ? ctx.moveTo(p.x, p.y) : ctx.lineTo(p.x, p.y)));
      ctx.stroke();
    }

    for (const p of pts) {
      const isLow = p.r.confidence === "low";
      ctx.beginPath();
      ctx.arc(p.x, p.y, 4.2, 0, Math.PI * 2);
      if (isLow) {
        ctx.fillStyle = "#0b0f14";
        ctx.fill();
        ctx.strokeStyle = p.r.source === "ai" ? "#c084fc" : "#38bdf8";
        ctx.lineWidth = 1.6;
        ctx.stroke();
      } else {
        ctx.fillStyle = p.r.source === "ai" ? "#c084fc" : "#38bdf8";
        ctx.strokeStyle = "#0b0f14";
        ctx.lineWidth = 1.5;
        ctx.fill();
        ctx.stroke();
      }
    }
  }

  function renderDetailTable(scopedRecs) {
    historyTableHead.innerHTML = `
      <tr>
        <th>时间</th>
        <th>地图</th>
        <th>载具</th>
        <th>得分</th>
        <th>波动</th>
        <th>来源</th>
        <th>评语</th>
      </tr>
    `;
    historyTableBody.innerHTML = "";
    if (scopedRecs.length === 0) {
      historyTableBody.innerHTML = '<tr><td colspan="7" style="text-align:center;color:#94a3b8;">当前范围暂无记录</td></tr>';
      return;
    }
    const reversed = [...scopedRecs].reverse().slice(0, 40);
    for (const r of reversed) {
      const tr = document.createElement("tr");
      tr.dataset.recordId = r.id;
      if (highlightedRecordId && r.id === highlightedRecordId) {
        tr.classList.add("row-highlight");
      }
      const tm = formatMatchTimeCell(r);
      const veh = formatDisplayVehicle(r);
      const deltaStr = r.delta > 0 ? `+${r.delta}` : String(r.delta || 0);
      const srcLabel = r.source === "ai" ? "AI" : "规则";
      const bdTip = formatBreakdownText(r.breakdown);
      const tagsHtml = (Array.isArray(r.tags) ? r.tags : [])
        .map((t) => `<span class="tag-chip">${escapeHtml(TAG_LABELS[t] || t)}</span>`)
        .join("");
      const titlesHtml = (Array.isArray(r.titles) ? r.titles : [])
        .map((tt) => `<span class="title-chip ${tt.category === "air" ? "is-air" : ""}" title="${escapeHtml(tt.allusion || "")} ${escapeHtml(tt.reason || "")}">🏅 ${escapeHtml(tt.name)}</span>`)
        .join("");
      const winCls = r.manual_result === "win" ? "manual-res-btn is-win" : "manual-res-btn";
      const lossCls = r.manual_result === "loss" ? "manual-res-btn is-loss" : "manual-res-btn";
      tr.innerHTML = `
        <td title="${escapeHtml(tm.title)}">
          <div class="time-cell-main">${escapeHtml(tm.main)}</div>
          <div class="time-cell-sub">${escapeHtml(tm.sub)}</div>
        </td>
        <td>${escapeHtml(r.map_name || "--")}</td>
        <td title="${escapeHtml(veh.rawTitle)}">${escapeHtml(veh.text)}</td>
        <td title="${escapeHtml(bdTip)}"><b>${r.score}</b></td>
        <td>${escapeHtml(deltaStr)}</td>
        <td>${srcLabel}</td>
        <td>
          <div>${escapeHtml(r.comment || "")}</div>
          <div class="comment-tags-inline">
            ${titlesHtml}
            ${tagsHtml}
            <button type="button" class="manual-res-btn" data-replay-id="${escapeHtml(r.id)}" title="查看本局轨迹复盘与战报卡">复盘</button>
            <button type="button" class="${winCls}" data-ann-id="${escapeHtml(r.id)}" data-ann-val="win" title="标记胜场">胜</button>
            <button type="button" class="${lossCls}" data-ann-id="${escapeHtml(r.id)}" data-ann-val="loss" title="标记败场">负</button>
          </div>
        </td>
      `;
      historyTableBody.appendChild(tr);
    }
  }

  function renderMapStatsTable(scopedRecs) {
    historyTableHead.innerHTML = `
      <tr>
        <th>地图</th>
        <th>场次</th>
        <th>均分</th>
        <th>单命均存</th>
        <th>前线均时</th>
        <th>最高 / 最低</th>
        <th>体感评级</th>
      </tr>
    `;
    historyTableBody.innerHTML = "";
    if (scopedRecs.length === 0) {
      historyTableBody.innerHTML = '<tr><td colspan="7" style="text-align:center;color:#94a3b8;">暂无统计数据</td></tr>';
      return;
    }
    const groups = new Map();
    for (const r of scopedRecs) {
      const k = r.map_name || "未知地图";
      if (!groups.has(k)) groups.set(k, []);
      groups.get(k).push(r);
    }
    const rows = [...groups.entries()].map(([name, list]) => {
      const n = list.length;
      const avg = list.reduce((s, r) => s + r.score, 0) / n;
      const lifeMin =
        list.reduce((s, r) => {
          const dur = Math.max(1, r.duration_sec || 1);
          const alive = r.alive_sec > 0 ? r.alive_sec : dur * 0.9;
          return s + alive / ((r.self_deaths || 0) + 1) / 60;
        }, 0) / n;
      const combatMin =
        list.reduce((s, r) => {
          const dur = Math.max(1, r.duration_sec || 1);
          const c = r.combat_zone_sec > 0 ? r.combat_zone_sec : dur * 0.7;
          return s + c / 60;
        }, 0) / n;
      const scores = list.map((r) => r.score);
      return { name, n, avg, lifeMin, combatMin, hi: Math.max(...scores), lo: Math.min(...scores) };
    });
    rows.sort((a, b) => b.n - a.n || b.avg - a.avg);
    for (const row of rows) {
      const tr = document.createElement("tr");
      let badge = '<span class="tag-chip tag-chip-muted">平稳</span>';
      if (row.avg >= 78) badge = '<span class="tag-chip">拿手图</span>';
      else if (row.avg <= 58) badge = '<span class="tag-chip" style="border-color:rgba(248,113,113,0.45);color:#fca5a5;background:rgba(239,68,68,0.12);">高压痛点</span>';
      tr.innerHTML = `
        <td>${escapeHtml(row.name)}</td>
        <td>${row.n}</td>
        <td><b>${row.avg.toFixed(1)}</b></td>
        <td>${row.lifeMin.toFixed(1)}m</td>
        <td>${row.combatMin.toFixed(1)}m</td>
        <td>${row.hi} / ${row.lo}</td>
        <td>${badge}</td>
      `;
      historyTableBody.appendChild(tr);
    }
  }

  function renderVehicleStatsTable(scopedRecs) {
    historyTableHead.innerHTML = `
      <tr>
        <th>载具</th>
        <th>场次</th>
        <th>均分</th>
        <th>单命均存</th>
        <th>均机动</th>
        <th>卡线均时</th>
        <th>主打风格</th>
      </tr>
    `;
    historyTableBody.innerHTML = "";
    if (scopedRecs.length === 0) {
      historyTableBody.innerHTML = '<tr><td colspan="7" style="text-align:center;color:#94a3b8;">暂无统计数据</td></tr>';
      return;
    }
    const groups = new Map();
    for (const r of scopedRecs) {
      const k = formatDisplayVehicle(r).text;
      if (!groups.has(k)) groups.set(k, []);
      groups.get(k).push(r);
    }
    const rows = [...groups.entries()].map(([name, list]) => {
      const n = list.length;
      const avg = list.reduce((s, r) => s + r.score, 0) / n;
      const lifeMin =
        list.reduce((s, r) => {
          const dur = Math.max(1, r.duration_sec || 1);
          const alive = r.alive_sec > 0 ? r.alive_sec : dur * 0.9;
          return s + alive / ((r.self_deaths || 0) + 1) / 60;
        }, 0) / n;
      const dist = Math.round(list.reduce((s, r) => s + (r.distance_m || 0), 0) / n);
      const holdMin = list.reduce((s, r) => s + (r.hold_zone_sec || 0) / 60, 0) / n;
      const tagCount = new Map();
      for (const r of list) {
        for (const t of r.tags || []) {
          tagCount.set(t, (tagCount.get(t) || 0) + 1);
        }
      }
      const topTag = [...tagCount.entries()].sort((a, b) => b[1] - a[1])[0]?.[0] || "";
      return { name, n, avg, lifeMin, dist, holdMin, topTag };
    });
    rows.sort((a, b) => b.n - a.n || b.avg - a.avg);
    for (const row of rows) {
      const tr = document.createElement("tr");
      const styleLbl = row.topTag ? TAG_LABELS[row.topTag] || row.topTag : "综合推进";
      tr.innerHTML = `
        <td>${escapeHtml(row.name)}</td>
        <td>${row.n}</td>
        <td><b>${row.avg.toFixed(1)}</b></td>
        <td>${row.lifeMin.toFixed(1)}m</td>
        <td>${row.dist}m</td>
        <td>${row.holdMin.toFixed(1)}m</td>
        <td><span class="tag-chip">${escapeHtml(styleLbl)}</span></td>
      `;
      historyTableBody.appendChild(tr);
    }
  }

  function fmtEventClock(tSec) {
    const s = Math.max(0, Math.round(Number(tSec) || 0));
    return `${pad2(Math.floor(s / 60))}:${pad2(s % 60)}`;
  }

  function loadReplayMapImage(mapId, onReady) {
    if (!mapId) return null;
    const cached = replayMapImgCache.get(mapId);
    if (cached) {
      return cached.loaded ? cached.img : null;
    }
    const entry = { img: new Image(), loaded: false, failed: false };
    entry.img.crossOrigin = "anonymous";
    entry.img.onload = () => {
      entry.loaded = true;
      if (typeof onReady === "function") onReady();
    };
    entry.img.onerror = () => {
      entry.failed = true;
    };
    entry.img.src = `/api/preset_map_img?map_id=${encodeURIComponent(mapId)}`;
    replayMapImgCache.set(mapId, entry);
    return null;
  }

  function drawReplayMapToCanvas(ctx, size, rec, opts) {
    const showTrack = opts?.showTrack !== false;
    const showAir = opts?.showAir !== false;
    const selectedId = opts?.selectedEventId || "";
    const mapImg = opts?.mapImg || null;

    ctx.save();
    ctx.fillStyle = "#090d14";
    ctx.fillRect(0, 0, size, size);

    if (mapImg && mapImg.naturalWidth > 0) {
      ctx.globalAlpha = 0.72;
      ctx.drawImage(mapImg, 0, 0, size, size);
      ctx.globalAlpha = 1;
      ctx.fillStyle = "rgba(8, 12, 20, 0.28)";
      ctx.fillRect(0, 0, size, size);
    } else {
      ctx.strokeStyle = "rgba(148, 163, 184, 0.14)";
      ctx.lineWidth = 1;
      const step = size / 8;
      for (let i = 1; i < 8; i++) {
        const p = i * step;
        ctx.beginPath();
        ctx.moveTo(p, 0);
        ctx.lineTo(p, size);
        ctx.stroke();
        ctx.beginPath();
        ctx.moveTo(0, p);
        ctx.lineTo(size, p);
        ctx.stroke();
      }
    }

    const pts = Array.isArray(rec?.track_points) ? rec.track_points : [];
    const segs = window.WTTacticalEngine?.buildReplayTrackSegments
      ? window.WTTacticalEngine.buildReplayTrackSegments(pts)
      : (() => {
          const valid = pts.filter((p) => p && Number.isFinite(p.x) && Number.isFinite(p.y));
          if (valid.length === 0) return [];
          const out = [{ subMode: valid[0].sub_mode || "ground", points: [valid[0]] }];
          for (let i = 1; i < valid.length; i++) {
            const a = valid[i - 1];
            const b = valid[i];
            const dt = Math.abs((Number(b.t_sec) || 0) - (Number(a.t_sec) || 0));
            const dist = Math.hypot(b.x - a.x, b.y - a.y);
            if (b.segment_break || b.segmentBreak || (a.sub_mode || "ground") !== (b.sub_mode || "ground") || (dist > 0.12 && dt <= 15)) {
              out.push({ subMode: b.sub_mode || "ground", points: [b] });
            } else {
              out[out.length - 1].points.push(b);
            }
          }
          return out;
        })();
    const flatPts = segs.flatMap((s) => s.points);
    if (showTrack && flatPts.length > 0) {
      for (const seg of segs) {
        if (!seg.points || seg.points.length < 2) continue;
        ctx.strokeStyle = seg.subMode === "air" || seg.subMode === "heli" ? "#38bdf8" : "#4ade80";
        ctx.lineWidth = 2.4;
        ctx.lineJoin = "round";
        ctx.lineCap = "round";
        ctx.beginPath();
        ctx.moveTo(seg.points[0].x * size, seg.points[0].y * size);
        for (let i = 1; i < seg.points.length; i++) {
          ctx.lineTo(seg.points[i].x * size, seg.points[i].y * size);
        }
        ctx.stroke();
      }
      const p0 = flatPts[0];
      const pN = flatPts[flatPts.length - 1];
      const drawEndpoint = (pt, col, lbl) => {
        const px = pt.x * size;
        const py = pt.y * size;
        ctx.beginPath();
        ctx.arc(px, py, 6, 0, Math.PI * 2);
        ctx.fillStyle = col;
        ctx.fill();
        ctx.strokeStyle = "#090d14";
        ctx.lineWidth = 1.5;
        ctx.stroke();
        ctx.fillStyle = "#090d14";
        ctx.font = "bold 9px Consolas, monospace";
        ctx.textAlign = "center";
        ctx.textBaseline = "middle";
        ctx.fillText(lbl, px, py + 0.5);
      };
      drawEndpoint(p0, "#4ade80", "S");
      drawEndpoint(pN, "#38bdf8", "E");
    } else if (pts.length === 0) {
      ctx.fillStyle = "rgba(148, 163, 184, 0.72)";
      ctx.font = "12px 'Microsoft YaHei', sans-serif";
      ctx.textAlign = "center";
      ctx.textBaseline = "middle";
      ctx.fillText("暂无该局航迹采样（新打对局将自动录制）", size / 2, size / 2);
    }

    const evs = Array.isArray(rec?.air_events) ? rec.air_events : [];
    if (showAir && evs.length > 0) {
      for (const ev of evs) {
        const ex = Number(ev.x) * size;
        const ey = Number(ev.y) * size;
        if (!Number.isFinite(ex) || !Number.isFinite(ey)) continue;
        const isSel = selectedId && ev.id === selectedId;
        if (isSel) {
          ctx.beginPath();
          ctx.arc(ex, ey, 14, 0, Math.PI * 2);
          ctx.strokeStyle = "#fde047";
          ctx.lineWidth = 2;
          ctx.stroke();
        }
        if (ev.type === "bomb_drop") {
          if (typeof ev.impact_x === "number" && typeof ev.impact_y === "number") {
            const ix = ev.impact_x * size;
            const iy = ev.impact_y * size;
            ctx.save();
            ctx.strokeStyle = "rgba(245, 158, 11, 0.85)";
            ctx.setLineDash([4, 3]);
            ctx.lineWidth = 1.6;
            ctx.beginPath();
            ctx.moveTo(ex, ey);
            ctx.lineTo(ix, iy);
            ctx.stroke();
            ctx.restore();
            // Impact crosshair
            ctx.strokeStyle = "#fbbf24";
            ctx.lineWidth = 1.8;
            ctx.beginPath();
            ctx.moveTo(ix - 5, iy);
            ctx.lineTo(ix + 5, iy);
            ctx.moveTo(ix, iy - 5);
            ctx.lineTo(ix, iy + 5);
            ctx.stroke();
          }
          ctx.beginPath();
          ctx.arc(ex, ey, 5, 0, Math.PI * 2);
          ctx.fillStyle = "#f59e0b";
          ctx.fill();
          ctx.strokeStyle = "#090d14";
          ctx.lineWidth = 1.2;
          ctx.stroke();
          const mTag = ev.bomb_mode === "loft" ? "甩" : ev.bomb_mode === "dive" ? "俯" : "平";
          ctx.fillStyle = "#fde68a";
          ctx.font = "bold 10px 'Microsoft YaHei', sans-serif";
          ctx.textAlign = "left";
          ctx.textBaseline = "bottom";
          ctx.fillText(mTag, ex + 6, ey - 3);
        } else if (ev.type === "low_pullup") {
          ctx.fillStyle = "#ef4444";
          ctx.strokeStyle = "#090d14";
          ctx.lineWidth = 1.2;
          ctx.beginPath();
          ctx.moveTo(ex, ey - 7);
          ctx.lineTo(ex - 6, ey + 5);
          ctx.lineTo(ex + 6, ey + 5);
          ctx.closePath();
          ctx.fill();
          ctx.stroke();
          if (typeof ev.agl_m === "number") {
            ctx.fillStyle = "#fca5a5";
            ctx.font = "bold 10px Consolas, monospace";
            ctx.textAlign = "left";
            ctx.textBaseline = "middle";
            ctx.fillText(`${Math.round(ev.agl_m)}m`, ex + 8, ey);
          }
        } else if (ev.type === "high_g_danger" || ev.type === "overspeed_danger") {
          ctx.fillStyle = "#e879f9";
          ctx.strokeStyle = "#090d14";
          ctx.lineWidth = 1.2;
          ctx.beginPath();
          ctx.moveTo(ex, ey - 6);
          ctx.lineTo(ex + 6, ey);
          ctx.lineTo(ex, ey + 6);
          ctx.lineTo(ex - 6, ey);
          ctx.closePath();
          ctx.fill();
          ctx.stroke();
        } else if (ev.type === "missile_threat") {
          ctx.strokeStyle = "#22d3ee";
          ctx.lineWidth = 1.8;
          ctx.strokeRect(ex - 5, ey - 5, 10, 10);
        }
      }
    }
    ctx.restore();
  }

  function getActiveReplayRecord(recs) {
    if (!Array.isArray(recs) || recs.length === 0) return null;
    if (highlightedRecordId) {
      const found = recs.find((r) => r.id === highlightedRecordId);
      if (found) return found;
    }
    return recs[recs.length - 1];
  }

  function renderReplayPanel(recs) {
    if (!matchReplaySection) return;
    const rec = getActiveReplayRecord(recs);
    if (!rec) {
      matchReplaySection.classList.add("hidden");
      return;
    }
    matchReplaySection.classList.remove("hidden");
    const tm = formatMatchTimeCell(rec);
    const veh = formatDisplayVehicle(rec).text;
    if (replayMatchMeta) {
      replayMatchMeta.textContent = `${rec.map_name || "--"} · ${veh} · ${tm.main} · ${rec.score}分`;
    }
    if (replayTitlesRow) {
      const titles = Array.isArray(rec.titles) ? rec.titles : [];
      if (titles.length > 0) {
        replayTitlesRow.innerHTML = titles
          .map(
            (tt) =>
              `<span class="title-chip ${tt.category === "air" ? "is-air" : ""}" title="${escapeHtml(tt.allusion || "")}｜${escapeHtml(tt.reason || "")}">🏅 ${escapeHtml(tt.name)}</span>`
          )
          .join("");
        replayTitlesRow.classList.remove("hidden");
      } else {
        replayTitlesRow.innerHTML = "";
        replayTitlesRow.classList.add("hidden");
      }
    }
    if (replayAirSummaryBar) {
      const as = rec.air_summary || null;
      const pills = [];
      if (as) {
        if (as.bomb_drops > 0) {
          const bm = as.bomb_modes || {};
          pills.push(`投弹 ${as.bomb_drops}波 (平${bm.level || 0}/甩${bm.loft || 0}/俯${bm.dive || 0})`);
        }
        if (typeof as.min_pullup_agl_m === "number") {
          pills.push(`最低拉起 AGL ${Math.round(as.min_pullup_agl_m)}m`);
        }
        if (as.max_g_load > 0) pills.push(`峰值过载 ${as.max_g_load.toFixed(1)}G`);
        if (as.max_ias_kmh > 0) pills.push(`极速 ${as.max_ias_kmh} km/h`);
        if (as.missile_threat_peaks > 0) pills.push(`高危导弹威胁 ${as.missile_threat_peaks}次`);
      }
      if (pills.length === 0) {
        pills.push(`历时 ${formatDurShort(rec.duration_sec || 0)} · 机动 ${rec.distance_m || 0}m`);
      }
      replayAirSummaryBar.innerHTML = pills.map((p) => `<span class="replay-stat-pill">${escapeHtml(p)}</span>`).join("");
    }
    if (replayCommentBox) {
      replayCommentBox.textContent = rec.comment || "暂无评语";
    }
    if (replayAirEventTimeline) {
      const evs = Array.isArray(rec.air_events) ? rec.air_events : [];
      if (evs.length === 0) {
        replayAirEventTimeline.innerHTML = '<div class="meta-line">本局未触发空战事件（陆战或平稳巡航）</div>';
      } else {
        replayAirEventTimeline.innerHTML = evs
          .map((ev) => {
            const cls =
              ev.type === "bomb_drop"
                ? "is-bomb"
                : ev.type === "low_pullup"
                  ? "is-pullup"
                  : ev.type === "missile_threat"
                    ? "is-threat"
                    : "is-danger";
            const lbl =
              ev.type === "bomb_drop"
                ? "投弹"
                : ev.type === "low_pullup"
                  ? "拉起"
                  : ev.type === "missile_threat"
                    ? "威胁"
                    : "险情";
            const selCls = selectedReplayEventId === ev.id ? " is-selected" : "";
            return `<button type="button" class="replay-ev-item${selCls}" data-ev-id="${escapeHtml(ev.id)}"><span class="replay-ev-time">${fmtEventClock(ev.t_sec)}</span><span class="replay-ev-badge ${cls}">${lbl}</span><span class="replay-ev-text">${escapeHtml(ev.summary || "")}</span></button>`;
          })
          .join("");
      }
    }

    if (matchReplayCanvas) {
      const ctx = matchReplayCanvas.getContext("2d");
      const mapImg = loadReplayMapImage(rec.map_id, () => renderReplayPanel(historyCache.records || []));
      drawReplayMapToCanvas(ctx, matchReplayCanvas.width, rec, {
        showTrack: chkReplayBaseTrack ? chkReplayBaseTrack.checked : true,
        showAir: chkReplayAirEvents ? chkReplayAirEvents.checked : true,
        selectedEventId: selectedReplayEventId,
        mapImg,
      });
    }
  }

  function wrapCanvasText(ctx, text, x, y, maxW, lineH, maxLines) {
    const chars = Array.from(String(text || ""));
    let line = "";
    let row = 0;
    for (const ch of chars) {
      const test = line + ch;
      if (ctx.measureText(test).width > maxW && line) {
        ctx.fillText(line, x, y + row * lineH);
        row++;
        if (maxLines && row >= maxLines) return y + row * lineH;
        line = ch;
      } else {
        line = test;
      }
    }
    if (line) {
      ctx.fillText(line, x, y + row * lineH);
      row++;
    }
    return y + row * lineH;
  }

  function exportMatchReplayPng(rec) {
    if (!rec) {
      showToast("暂无可导出的战报记录", true);
      return;
    }
    const c = document.createElement("canvas");
    c.width = 1120;
    c.height = 680;
    const ctx = c.getContext("2d");

    ctx.fillStyle = "#0b111c";
    ctx.fillRect(0, 0, c.width, c.height);
    ctx.strokeStyle = "rgba(56, 189, 248, 0.35)";
    ctx.lineWidth = 2;
    ctx.strokeRect(16, 16, c.width - 32, c.height - 32);

    // Left: 560x560 map replay
    const mapSize = 560;
    const mapX = 36;
    const mapY = 44;
    const mapImg = loadReplayMapImage(rec.map_id);
    ctx.save();
    ctx.translate(mapX, mapY);
    drawReplayMapToCanvas(ctx, mapSize, rec, {
      showTrack: chkReplayBaseTrack ? chkReplayBaseTrack.checked : true,
      showAir: chkReplayAirEvents ? chkReplayAirEvents.checked : true,
      mapImg,
    });
    ctx.strokeStyle = "rgba(148, 163, 184, 0.35)";
    ctx.lineWidth = 1.5;
    ctx.strokeRect(0, 0, mapSize, mapSize);
    ctx.restore();

    // Bottom legend under map
    ctx.fillStyle = "#94a3b8";
    ctx.font = "12px 'Microsoft YaHei', sans-serif";
    ctx.fillText("图例：绿S→蓝E 航迹  |  橙点→十字 投弹落点  |  红▲ 擦地拉起  |  紫◆ 过载/极速  |  青□ 导弹威胁", mapX, mapY + mapSize + 28);

    // Right column: Header, Titles, Air Summary, Comment, Event Timeline
    const rx = 626;
    const rw = 456;
    let ry = 54;
    ctx.fillStyle = "#38bdf8";
    ctx.font = "bold 18px 'Microsoft YaHei', sans-serif";
    ctx.fillText(`WT_Tactical_Map 单局复盘战报`, rx, ry);
    ry += 30;

    const tm = formatMatchTimeCell(rec);
    const veh = formatDisplayVehicle(rec).text;
    ctx.fillStyle = "#f1f5f9";
    ctx.font = "bold 22px 'Microsoft YaHei', sans-serif";
    ctx.fillText(`${rec.map_name || "未知地图"} · ${rec.score} 分`, rx, ry);
    ry += 26;
    ctx.fillStyle = "#94a3b8";
    ctx.font = "14px 'Microsoft YaHei', sans-serif";
    ctx.fillText(`${veh} · ${tm.main} · 历时 ${formatDurShort(rec.duration_sec || 0)}`, rx, ry);
    ry += 28;

    const titles = Array.isArray(rec.titles) ? rec.titles : [];
    if (titles.length > 0) {
      ctx.fillStyle = "#fbbf24";
      ctx.font = "bold 14px 'Microsoft YaHei', sans-serif";
      const tLine = titles.map((t) => `🏅 ${t.name}`).join("   ");
      ry = wrapCanvasText(ctx, tLine, rx, ry, rw, 22, 2) + 8;
    }

    if (rec.air_summary) {
      const as = rec.air_summary;
      const bm = as.bomb_modes || {};
      const sumParts = [];
      if (as.bomb_drops > 0) sumParts.push(`投弹${as.bomb_drops}波(平${bm.level || 0}/甩${bm.loft || 0}/俯${bm.dive || 0})`);
      if (typeof as.min_pullup_agl_m === "number") sumParts.push(`最低AGL ${Math.round(as.min_pullup_agl_m)}m`);
      if (as.max_g_load > 0) sumParts.push(`峰值${as.max_g_load.toFixed(1)}G`);
      if (as.missile_threat_peaks > 0) sumParts.push(`导弹威胁${as.missile_threat_peaks}次`);
      if (sumParts.length > 0) {
        ctx.fillStyle = "#7dd3fc";
        ctx.font = "13px 'Microsoft YaHei', sans-serif";
        ry = wrapCanvasText(ctx, `空战摘要：${sumParts.join(" · ")}`, rx, ry, rw, 20, 2) + 10;
      }
    }

    ctx.fillStyle = "#e2e8f0";
    ctx.font = "14px 'Microsoft YaHei', sans-serif";
    ry = wrapCanvasText(ctx, `战报点评：${rec.comment || "暂无评语"}`, rx, ry, rw, 22, 5) + 14;

    const evs = Array.isArray(rec.air_events) ? rec.air_events : [];
    ctx.fillStyle = "#94a3b8";
    ctx.font = "bold 13px 'Microsoft YaHei', sans-serif";
    ctx.fillText("空战事件时间轴：", rx, ry);
    ry += 22;
    ctx.font = "12px 'Microsoft YaHei', sans-serif";
    if (evs.length === 0) {
      ctx.fillStyle = "#64748b";
      ctx.fillText("本局未触发空战事件（陆战或平稳巡航）", rx, ry);
    } else {
      for (const ev of evs.slice(0, 9)) {
        ctx.fillStyle = "#cbd5e1";
        ctx.fillText(`${fmtEventClock(ev.t_sec)}  ${ev.summary || ""}`, rx, ry, rw);
        ry += 21;
      }
    }

    const url = c.toDataURL("image/png");
    const a = document.createElement("a");
    const now = new Date();
    const safeMap = String(rec.map_id || rec.map_name || "match").replace(/[^\w\u4e00-\u9fa5-]+/g, "_");
    a.href = url;
    a.download = `wt_replay_${safeMap}_${now.getFullYear()}${pad2(now.getMonth() + 1)}${pad2(now.getDate())}_${pad2(now.getHours())}${pad2(now.getMinutes())}.png`;
    document.body.appendChild(a);
    a.click();
    document.body.removeChild(a);
    showToast("已导出单局轨迹复盘战报 PNG");
  }

  function renderHistoryModal() {
    if (historyModal && historyModal.classList.contains("hidden")) {
      return;
    }
    const recs = historyCache.records || [];
    const sum = historyCache.summary || {};

    if (recs.length === 0) {
      kpiLatestScore.textContent = "--";
      kpiLatestSource.textContent = "--";
      kpiLatestSource.className = "badge badge-muted";
      kpiDeltaScore.textContent = "--";
      kpiTrendText.textContent = "暂无记录";
      kpiAvgScore.textContent = "--";
      if (kpiSessionSub) kpiSessionSub.textContent = "--";
      if (historyAlertBar) historyAlertBar.classList.add("hidden");
      if (latestMetaRow) latestMetaRow.classList.add("hidden");
      latestCommentBox.textContent = "暂无已结算战局，进图后打完一局（或点击「结算本局」）将自动生成评分与评语。";
      renderScoreTrendChart([]);
      renderDetailTable([]);
      renderReplayPanel([]);
      return;
    }

    const latest = recs[recs.length - 1];
    kpiLatestScore.textContent = String(latest.score);
    kpiLatestSource.textContent = latest.source === "ai" ? "AI" : "规则";
    kpiLatestSource.className = latest.source === "ai" ? "badge badge-cyan" : "badge badge-green";

    const d = Number(sum.delta || 0);
    kpiDeltaScore.textContent = d > 0 ? `+${d}` : String(d);
    kpiDeltaScore.style.color = d > 0 ? "#4ade80" : d < 0 ? "#f87171" : "#e2e8f0";
    kpiTrendText.textContent = sum.trend_text || "波动平稳";
    kpiAvgScore.textContent = sum.avg_score !== undefined ? String(sum.avg_score) : "--";
    if (kpiSessionSub) {
      kpiSessionSub.textContent =
        sum.session_count > 0 ? `本轮 ${sum.session_avg} · ${sum.session_count}局` : "--";
    }

    if (historyAlertBar && historyAlertText && btnAlertSwitchConservative) {
      if (sum.alert_level && sum.alert_text) {
        historyAlertBar.className = `history-alert-bar ${sum.alert_level === "hot" ? "is-hot" : "is-warn"}`;
        historyAlertText.textContent = sum.alert_text;
        btnAlertSwitchConservative.classList.toggle("hidden", sum.suggest_tier !== "conservative");
      } else {
        historyAlertBar.classList.add("hidden");
      }
    }

    latestCommentBox.textContent = latest.comment || "暂无评语";

    if (latestMetaRow) {
      const tags = Array.isArray(latest.tags) ? latest.tags : [];
      const bdStr = formatBreakdownText(latest.breakdown);
      if (tags.length > 0 || bdStr) {
        const chips = tags
          .map((t) => `<span class="tag-chip">${escapeHtml(TAG_LABELS[t] || t)}</span>`)
          .join("");
        const bdHtml = bdStr ? `<span class="tag-chip tag-chip-muted">${escapeHtml(bdStr)}</span>` : "";
        latestMetaRow.innerHTML = `${chips}${bdHtml}`;
        latestMetaRow.classList.remove("hidden");
      } else {
        latestMetaRow.classList.add("hidden");
      }
    }

    const scopedRecs = filterRecordsByScope(recs, historyScope);
    renderScoreTrendChart(scopedRecs);

    if (historyView === "maps") {
      renderMapStatsTable(scopedRecs);
    } else if (historyView === "vehicles") {
      renderVehicleStatsTable(scopedRecs);
    } else {
      renderDetailTable(scopedRecs);
    }
    renderReplayPanel(recs);
  }

  async function loadHistoryAndAiConfig(opts) {
    const notifyOnError = Boolean(opts && opts.notifyOnError);
    try {
      const [hResp] = await Promise.all([
        fetch("/api/history", { cache: "no-store" }),
        aiHubModal ? aiHubModal.load({ notifyOnError: false }) : Promise.resolve(null),
      ]);
      if (hResp.ok) {
        historyCache = await hResp.json();
        renderHistoryModal();
      } else if (notifyOnError) {
        showToast(`加载对局评分记录失败 (HTTP ${hResp.status})`, true);
      }
    } catch (err) {
      if (notifyOnError) {
        showToast(`加载对局评分记录失败: ${err?.message || "网络异常"}`, true);
      }
    }
  }

  btnOpenHistory?.addEventListener("click", () => {
    if (!historyModal) {
      showToast("未找到评分与走势弹窗节点", true);
      return;
    }
    historyModal.classList.remove("hidden");
    try {
      renderHistoryModal();
    } catch (err) {
      console.warn("[HistoryModal] render failed:", err);
      showToast(`渲染评分与走势面板失败: ${err?.message || "未知异常"}`, true);
    }
    loadHistoryAndAiConfig({ notifyOnError: true });
  });
  btnCloseHistoryModal.addEventListener("click", () => historyModal.classList.add("hidden"));
  historyModal.addEventListener("click", (e) => {
    if (e.target === historyModal) historyModal.classList.add("hidden");
  });
  btnSettleMatch.addEventListener("click", () => settleCurrentMatch(true));

  if (btnAlertSwitchConservative) {
    btnAlertSwitchConservative.addEventListener("click", () => {
      const btn = strategySeg.querySelector('[data-tier="conservative"]');
      if (btn) btn.click();
      showToast("已将战术推荐路线切换为「保守」档位");
    });
  }

  if (historyScopeGroup) {
    historyScopeGroup.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-scope]");
      if (!btn) return;
      historyScope = btn.dataset.scope || "all";
      historyScopeGroup.querySelectorAll("[data-scope]").forEach((b) => b.classList.toggle("active", b === btn));
      renderHistoryModal();
    });
  }

  if (historyViewTabs) {
    historyViewTabs.addEventListener("click", (e) => {
      const btn = e.target.closest("[data-view]");
      if (!btn) return;
      historyView = btn.dataset.view || "detail";
      historyViewTabs.querySelectorAll("[data-view]").forEach((b) => b.classList.toggle("active", b === btn));
      renderHistoryModal();
    });
  }

  historyTableBody.addEventListener("click", async (e) => {
    const replayBtn = e.target.closest("[data-replay-id]");
    if (replayBtn) {
      highlightedRecordId = replayBtn.dataset.replayId || "";
      selectedReplayEventId = "";
      renderHistoryModal();
      matchReplaySection?.scrollIntoView({ block: "nearest", behavior: "smooth" });
      return;
    }
    const btn = e.target.closest("[data-ann-id]");
    if (!btn) return;
    const id = btn.dataset.annId;
    const val = btn.dataset.annVal;
    const rec = (historyCache.records || []).find((r) => r.id === id);
    const nextVal = rec && rec.manual_result === val ? "" : val;
    try {
      const resp = await fetch("/api/history/annotate", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ id, manual_result: nextVal, manual_note: rec?.manual_note || "" }),
      });
      if (resp.ok) {
        const data = await resp.json();
        historyCache = { records: data.records || [], summary: data.summary || {} };
        renderHistoryModal();
      }
    } catch (_) {
      showToast("更新胜负标记失败", true);
    }
  });

  chkReplayBaseTrack?.addEventListener("change", () => renderReplayPanel(historyCache.records || []));
  chkReplayAirEvents?.addEventListener("change", () => renderReplayPanel(historyCache.records || []));
  btnExportReplayPng?.addEventListener("click", () => {
    exportMatchReplayPng(getActiveReplayRecord(historyCache.records || []));
  });
  replayAirEventTimeline?.addEventListener("click", (e) => {
    const item = e.target.closest("[data-ev-id]");
    if (!item) return;
    selectedReplayEventId = item.dataset.evId || "";
    renderReplayPanel(historyCache.records || []);
  });

  if (scoreTrendCanvas && scoreTrendTooltip) {
    const findNearestChartPoint = (evt) => {
      if (!trendChartPoints.length) return null;
      const rect = scoreTrendCanvas.getBoundingClientRect();
      const sx = ((evt.clientX - rect.left) / Math.max(1, rect.width)) * scoreTrendCanvas.width;
      const sy = ((evt.clientY - rect.top) / Math.max(1, rect.height)) * scoreTrendCanvas.height;
      let best = null;
      let bestD = 22;
      for (const p of trendChartPoints) {
        const d = Math.hypot(p.x - sx, p.y - sy);
        if (d < bestD) {
          bestD = d;
          best = p;
        }
      }
      return best;
    };

    scoreTrendCanvas.addEventListener("mousemove", (evt) => {
      const hit = findNearestChartPoint(evt);
      if (!hit) {
        scoreTrendTooltip.classList.add("hidden");
        return;
      }
      const r = hit.r;
      const tm = formatMatchTimeCell(r);
      const veh = formatDisplayVehicle(r).text;
      const bd = formatBreakdownText(r.breakdown);
      const tags = (r.tags || []).map((t) => TAG_LABELS[t] || t).join(" · ");
      scoreTrendTooltip.innerHTML = `
        <div><b>${escapeHtml(r.map_name)}</b> · ${escapeHtml(veh)}</div>
        <div>得分 <b>${r.score}</b>（${r.delta >= 0 ? "+" + r.delta : r.delta}） · ${escapeHtml(tm.main)} (${escapeHtml(tm.sub)})</div>
        ${bd ? `<div style="color:#94a3b8;">${escapeHtml(bd)}</div>` : ""}
        ${tags ? `<div style="color:#7dd3fc;">标签：${escapeHtml(tags)}</div>` : ""}
      `;
      const wrapRect = scoreTrendCanvas.parentElement.getBoundingClientRect();
      const leftPx = Math.min(wrapRect.width - 235, Math.max(8, evt.clientX - wrapRect.left + 10));
      const topPx = Math.max(8, evt.clientY - wrapRect.top - 58);
      scoreTrendTooltip.style.left = `${leftPx}px`;
      scoreTrendTooltip.style.top = `${topPx}px`;
      scoreTrendTooltip.classList.remove("hidden");
    });

    scoreTrendCanvas.addEventListener("mouseleave", () => {
      scoreTrendTooltip.classList.add("hidden");
    });

    scoreTrendCanvas.addEventListener("click", (evt) => {
      const hit = findNearestChartPoint(evt);
      if (!hit) return;
      highlightedRecordId = hit.r.id;
      historyView = "detail";
      if (historyViewTabs) {
        historyViewTabs.querySelectorAll("[data-view]").forEach((b) => {
          b.classList.toggle("active", b.dataset.view === "detail");
        });
      }
      renderHistoryModal();
      const row = historyTableBody.querySelector(`tr[data-record-id="${CSS.escape(hit.r.id)}"]`);
      if (row) row.scrollIntoView({ block: "nearest", behavior: "smooth" });
    });
  }

  btnClearHistory.addEventListener("click", async () => {
    try {
      const resp = await fetch("/api/history/clear", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: "{}",
      });
      if (resp.ok) {
        historyCache = await resp.json();
        renderHistoryModal();
        showToast("已清空本地对局评分记录");
      }
    } catch (err) {
      showToast(err?.message || "清空记录失败", true);
    }
  });

  btnCopyMatchSummary.addEventListener("click", async () => {
    const recs = historyCache.records || [];
    const sum = historyCache.summary || {};
    if (recs.length === 0) {
      showToast("暂无可复制的战绩记录", true);
      return;
    }
    const latest = recs[recs.length - 1];
    const tm = formatMatchTimeCell(latest);
    const veh = formatDisplayVehicle(latest).text;
    const d = Number(sum.delta || 0);
    const deltaStr = d > 0 ? `+${d}` : String(d);
    const tagsStr = (latest.tags || []).map((t) => TAG_LABELS[t] || t).join(" · ") || "常规对局";
    const bdStr = formatBreakdownText(latest.breakdown);
    const maxLifeStr = latest.max_life_sec > 0 ? ` | 最长单命：${formatDurShort(latest.max_life_sec)}` : "";
    const droneStr = latest.drone_sec >= 20 ? ` | 无人机侦察：${formatDurShort(latest.drone_sec)}` : "";
    const text = [
      `【${getPanelBrandName(currentTheme === "kimi")} · 对局复盘】${tm.title}`,
      `地图：${latest.map_name} | 载具：${veh} | 标签：${tagsStr}${maxLifeStr}${droneStr}`,
      `综合评分：${latest.score} 分（${latest.source === "ai" ? "AI 评分" : "规则评分"}，较上局 ${deltaStr}，走势：${sum.trend_text || "平稳"}）`,
      bdStr ? `拆解：${bdStr}` : "",
      `评语：${latest.comment}`,
    ]
      .filter(Boolean)
      .join("\n");
    const ok = await copyTextToClipboard(text);
    showToast(ok ? "已复制本局复盘摘要到剪贴板" : "复制失败，请手动复制", !ok);
  });

  if (btnCopySessionSummary) {
    btnCopySessionSummary.addEventListener("click", async () => {
      const recs = filterRecordsByScope(historyCache.records || [], historyScope);
      if (recs.length === 0) {
        showToast("当前范围暂无可汇总记录", true);
        return;
      }
      const avg = (recs.reduce((s, r) => s + r.score, 0) / recs.length).toFixed(1);
      const hi = Math.max(...recs.map((r) => r.score));
      const lo = Math.min(...recs.map((r) => r.score));
      const scopeName = historyScope === "session" ? "本轮" : historyScope === "today" ? "今日" : "全部";
      const mapCounts = new Map();
      const tagCounts = new Map();
      for (const r of recs) {
        mapCounts.set(r.map_name, (mapCounts.get(r.map_name) || 0) + 1);
        for (const t of r.tags || []) tagCounts.set(t, (tagCounts.get(t) || 0) + 1);
      }
      const topMaps = [...mapCounts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 3).map(([k, v]) => `${k}(${v})`).join("、");
      const topTags = [...tagCounts.entries()].sort((a, b) => b[1] - a[1]).slice(0, 3).map(([k, v]) => `${TAG_LABELS[k] || k}×${v}`).join(" · ");
      const text = [
        `【${getPanelBrandName(currentTheme === "kimi")} · ${scopeName}战绩汇总】共 ${recs.length} 局`,
        `均分：${avg} 分（最高 ${hi} / 最低 ${lo}） | 近期走势：${historyCache.summary?.trend_text || "平稳"}`,
        topMaps ? `常驻地图：${topMaps}` : "",
        topTags ? `风格亮点：${topTags}` : "",
      ]
        .filter(Boolean)
        .join("\n");
      const ok = await copyTextToClipboard(text);
      showToast(ok ? `已复制${scopeName}汇总到剪贴板` : "复制失败，请手动复制", !ok);
    });
  }

  if (btnExportHistoryCsv) {
    btnExportHistoryCsv.addEventListener("click", () => {
      const recs = historyCache.records || [];
      if (recs.length === 0) {
        showToast("暂无可导出的历史记录", true);
        return;
      }
      const csvCell = (v) => `"${String(v ?? "").replace(/"/g, '""')}"`;
      const fmtIso = (sec) => {
        if (!sec) return "";
        const d = new Date(sec * 1000);
        return `${d.getFullYear()}-${pad2(d.getMonth() + 1)}-${pad2(d.getDate())} ${pad2(d.getHours())}:${pad2(d.getMinutes())}:${pad2(d.getSeconds())}`;
      };
      const header = ["局次", "开始时间", "结束时间", "历时(秒)", "存活(秒)", "地图", "载具", "得分", "波动", "来源", "标签", "手动胜负", "评语"];
      const lines = [header.map(csvCell).join(",")];
      for (const r of recs) {
        const tagsStr = (r.tags || []).map((t) => TAG_LABELS[t] || t).join("|");
        const resLbl = r.manual_result === "win" ? "胜" : r.manual_result === "loss" ? "负" : "";
        lines.push(
          [
            r.match_seq || "",
            fmtIso(getRecStartedAt(r)),
            fmtIso(getRecEndedAt(r)),
            r.duration_sec || 0,
            r.alive_sec || "",
            r.map_name || "",
            formatDisplayVehicle(r).text,
            r.score,
            r.delta || 0,
            r.source === "ai" ? "AI" : "规则",
            tagsStr,
            resLbl,
            r.comment || "",
          ]
            .map(csvCell)
            .join(",")
        );
      }
      const blob = new Blob(["\uFEFF" + lines.join("\r\n")], { type: "text/csv;charset=utf-8;" });
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      const now = new Date();
      a.href = url;
      a.download = `wt_match_history_${now.getFullYear()}${pad2(now.getMonth() + 1)}${pad2(now.getDate())}.csv`;
      document.body.appendChild(a);
      a.click();
      document.body.removeChild(a);
      URL.revokeObjectURL(url);
      showToast(`已导出 ${recs.length} 条记录 CSV`);
    });
  }

  // ---- 战术分享码 (WTMAP://) 导入 / 导出（零后端存储） ----
  let shareModalMode = "import"; // "import" | "export"

  function openShareModal(mode, initialText) {
    shareModalMode = mode;
    shareModalError.classList.add("hidden");
    shareModalError.textContent = "";
    if (mode === "export") {
      shareModalTitle.textContent = "复制战术分享码";
      shareModalDesc.innerHTML = "当前浏览器限制自动写入剪贴板，请手动全选复制下方 <code>WTMAP://</code> 战术码：";
      shareCodeInput.readOnly = true;
      shareCodeInput.value = initialText || "";
      btnConfirmShareImport.classList.add("hidden");
      btnCancelShareModal.textContent = "关闭";
    } else {
      shareModalTitle.textContent = "导入战术分享码";
      shareModalDesc.innerHTML = "粘贴以 <code>WTMAP://</code> 开头的战术分享码，校验通过后将自动加载走线与标记图层。";
      shareCodeInput.readOnly = false;
      shareCodeInput.value = initialText || "";
      btnConfirmShareImport.classList.remove("hidden");
      btnCancelShareModal.textContent = "取消";
    }
    shareModal.classList.remove("hidden");
    setTimeout(() => {
      shareCodeInput.focus();
      if (mode === "export") shareCodeInput.select();
    }, 30);
  }

  function closeShareModal() {
    shareModal.classList.add("hidden");
    shareModalError.classList.add("hidden");
  }

  async function copyTextToClipboard(text) {
    if (navigator.clipboard && window.isSecureContext) {
      try {
        await navigator.clipboard.writeText(text);
        return true;
      } catch (_) {
        /* fallback below */
      }
    }
    const ta = document.createElement("textarea");
    ta.value = text;
    ta.setAttribute("readonly", "");
    ta.style.position = "fixed";
    ta.style.left = "-9999px";
    document.body.appendChild(ta);
    ta.select();
    let ok = false;
    try {
      ok = document.execCommand("copy");
    } catch (_) {
      ok = false;
    }
    ta.remove();
    return ok;
  }

  btnCopyShareCode.addEventListener("click", async () => {
    const entry = getActiveMapEntry();
    if (!state.activeMapId || !entry) {
      showToast("请先选择或识别一张地图后再复制战术码", true);
      return;
    }
    if (!window.WTShareCode) {
      showToast("战术码模块未加载", true);
      return;
    }
    routeEditor.finishLine();

    const sigSet = new Set(Array.isArray(entry.signatures) ? entry.signatures : []);
    const live = state.latestLive;
    if (
      live &&
      live.status === "active" &&
      live.map_signature &&
      (!live.matched_map_id || live.matched_map_id === state.activeMapId)
    ) {
      sigSet.add(live.map_signature);
    }

    try {
      const code = await window.WTShareCode.encode({
        map: {
          id: state.activeMapId,
          name: entry.name || state.activeMapId,
          sig: Array.from(sigSet),
        },
        layers: entry.vector_layers || [],
      });
      const copied = await copyTextToClipboard(code);
      const nonEmptyLayers = (entry.vector_layers || []).filter(
        (l) => Array.isArray(l?.elements) && l.elements.length > 0
      );
      const elemCount = nonEmptyLayers.reduce((acc, l) => acc + l.elements.length, 0);
      if (copied) {
        showToast(`已复制战术码（${nonEmptyLayers.length} 个图层，${elemCount} 项，${code.length} 字符）`);
      } else {
        openShareModal("export", code);
      }
    } catch (err) {
      showToast(err?.message || "生成战术码失败", true);
    }
  });

  btnImportShareCode.addEventListener("click", () => openShareModal("import", ""));
  btnCloseShareModal.addEventListener("click", closeShareModal);
  btnCancelShareModal.addEventListener("click", closeShareModal);
  shareModal.addEventListener("click", (e) => {
    if (e.target === shareModal) closeShareModal();
  });

  btnConfirmShareImport.addEventListener("click", async () => {
    if (!window.WTShareCode) return;
    shareModalError.classList.add("hidden");
    try {
      const decoded = await window.WTShareCode.decode(shareCodeInput.value);
      const maps = state.routesConfig.maps || (state.routesConfig.maps = {});

      // Resolve target map: 1) exact map.id  2) matching signature  3) current active map  4) new map entry
      let targetMapId = "";
      if (decoded.map.id && maps[decoded.map.id]) {
        targetMapId = decoded.map.id;
      } else if (decoded.map.sig.length > 0) {
        for (const [mid, mEntry] of Object.entries(maps)) {
          const sigs = Array.isArray(mEntry?.signatures) ? mEntry.signatures : [];
          if (decoded.map.sig.some((s) => sigs.includes(s))) {
            targetMapId = mid;
            break;
          }
        }
      }
      if (!targetMapId && state.activeMapId && maps[state.activeMapId]) {
        targetMapId = state.activeMapId;
      }
      if (!targetMapId) {
        targetMapId = decoded.map.id || `shared_${Date.now()}`;
        maps[targetMapId] = {
          name: decoded.map.name || "分享战术地图",
          signatures: [...decoded.map.sig],
          physical_hints: [],
          png_layers: [],
          vector_layers: [],
        };
      }

      const targetEntry = maps[targetMapId];
      if (!Array.isArray(targetEntry.vector_layers)) targetEntry.vector_layers = [];
      if (!Array.isArray(targetEntry.signatures)) targetEntry.signatures = [];

      // Merge any unbound signatures from share code into targetEntry
      const allBoundElsewhere = new Set();
      for (const [mid, mEntry] of Object.entries(maps)) {
        if (mid === targetMapId) continue;
        for (const s of mEntry?.signatures || []) allBoundElsewhere.add(s);
      }
      for (const s of decoded.map.sig) {
        if (!allBoundElsewhere.has(s) && !targetEntry.signatures.includes(s)) {
          targetEntry.signatures.push(s);
        }
      }

      // Merge imported layers (replace matching layer id, otherwise append)
      for (const impLayer of decoded.layers) {
        const layerObj = {
          id: impLayer.id,
          name: impLayer.name,
          category: impLayer.category || "shared",
          color: impLayer.color || "#38bdf8",
          visible: true,
          elements: impLayer.elements,
        };
        const idx = targetEntry.vector_layers.findIndex((l) => l && l.id === layerObj.id);
        if (idx >= 0) {
          targetEntry.vector_layers[idx] = layerObj;
        } else {
          targetEntry.vector_layers.push(layerObj);
        }
      }

      state.activeMapId = targetMapId;
      state.manualMapOverride = true;
      state.unsavedChanges = true;
      routeEditor.cancelDraft();

      // If currently in standby, enter preview so imported routes show immediately on screen
      if (!state.latestLive || state.latestLive.status !== "active") {
        state.previewOffline = true;
        standbyOverlay.classList.add("hidden");
        hudMapName.textContent = targetEntry.name || targetMapId;
        hudMatchBadge.className = "badge badge-amber";
        hudMatchBadge.textContent = "离线预览";
      }

      populateMapSelect();
      syncCanvasLayers();
      renderLayerLists();
      closeShareModal();
      showToast(`已导入 ${decoded.layers.length} 个图层、${decoded.elementCount} 条走线/标记（点击“保存到本地”可永久保存）`);
    } catch (err) {
      shareModalError.textContent = err?.message || "战术码解析失败";
      shareModalError.classList.remove("hidden");
    }
  });

  document.querySelectorAll(".tool-btn").forEach((btn) => {
    btn.addEventListener("click", () => {
      routeEditor.setTool(btn.dataset.tool);
    });
  });

  editLayerSelect.addEventListener("change", () => {
    routeEditor.setTargetLayerId(editLayerSelect.value);
    renderLayerLists();
    renderElementsList();
  });

  editLabelInput.addEventListener("input", () => {
    routeEditor.setLabel(editLabelInput.value);
  });

  chkEditDashed.addEventListener("change", () => {
    routeEditor.setDashed(chkEditDashed.checked);
  });

  document.querySelectorAll(".swatch").forEach((sw) => {
    sw.addEventListener("click", () => {
      document.querySelectorAll(".swatch").forEach((el) => el.classList.remove("active"));
      sw.classList.add("active");
      routeEditor.setColor(sw.dataset.color);
    });
  });

  // Global keyboard shortcuts (ignore when typing in inputs)
  window.addEventListener("keydown", (e) => {
    const tag = e.target && e.target.tagName ? e.target.tagName.toUpperCase() : "";
    if (tag === "INPUT" || tag === "TEXTAREA" || tag === "SELECT") {
      return;
    }

    const key = e.key.toLowerCase();
    if (key === "h") {
      e.preventDefault();
      toggleSidebarHidden();
    } else if (key === "r") {
      e.preventDefault();
      tacticalCanvas.resetView();
    } else if (key === "c") {
      e.preventDefault();
      tacticalCanvas.clearWaypoint();
    } else if (key === "f") {
      e.preventDefault();
      toggleFullscreen();
    } else if (key === "n") {
      e.preventDefault();
      chkHeadingUp.checked = !chkHeadingUp.checked;
      chkHeadingUp.dispatchEvent(new Event("change"));
    } else if (e.shiftKey && !e.ctrlKey && !e.altKey && (e.code === "BracketLeft" || e.code === "BracketRight")) {
      e.preventDefault();
      const delta = e.code === "BracketRight" ? 2 : -2;
      const nextOff = Math.min(30, Math.max(-30, (tacticalCanvas.airThreatBandOffsetPct || 0) + delta));
      applyAirThreatBandTuning(tacticalCanvas.airThreatBandWidthPct || 12, nextOff, true);
      showToast(`威胁带偏移：${nextOff > 0 ? "+" : ""}${nextOff}%`);
    } else if (e.shiftKey && !e.ctrlKey && !e.altKey && (e.code === "Minus" || e.code === "Equal")) {
      e.preventDefault();
      const delta = e.code === "Equal" ? 2 : -2;
      const nextW = Math.min(30, Math.max(4, (tacticalCanvas.airThreatBandWidthPct || 12) + delta));
      applyAirThreatBandTuning(nextW, tacticalCanvas.airThreatBandOffsetPct || 0, true);
      showToast(`威胁带宽度：${nextW}%`);
    } else if (e.shiftKey && !e.ctrlKey && !e.altKey && e.code === "Backslash") {
      e.preventDefault();
      applyAirThreatBandTuning(12, 0, true);
      showToast("双黄线威胁带已归中");
    } else if (e.key === "Tab") {
      e.preventDefault();
      executeTargetAction(e.shiftKey ? "prev" : "next", true);
    } else if (
      e.code === "NumpadAdd" ||
      e.code === "Numpad4" ||
      (e.location === 3 && (e.key === "+" || e.key === "4"))
    ) {
      e.preventDefault();
      executeTargetAction("next", true);
    } else if (
      e.code === "NumpadSubtract" ||
      e.code === "Numpad1" ||
      (e.location === 3 && (e.key === "-" || e.key === "1"))
    ) {
      e.preventDefault();
      executeTargetAction("prev", true);
    } else if (
      e.code === "NumpadDivide" ||
      e.code === "Numpad0" ||
      (e.location === 3 && (e.key === "/" || e.key === "0"))
    ) {
      e.preventDefault();
      executeTargetAction("clear", true);
    } else if (e.key === "Enter") {
      if (
        routeEditor.enabled &&
        routeEditor.draft &&
        (routeEditor.draft.kind === "polyline" || routeEditor.draft.kind === "curve")
      ) {
        e.preventDefault();
        routeEditor.finishLine();
      }
    } else if (e.key === "Escape") {
      if (tacticalCanvas._bombTargetPickMode) {
        tacticalCanvas.setBombTargetPickMode(false);
        return;
      }
      if (modCenterModal && modCenterModal.isOpen()) {
        modCenterModal.close();
        return;
      }
      if (aiHubModal && aiHubModal.els?.modal && !aiHubModal.els.modal.classList.contains("hidden")) {
        aiHubModal.close();
        return;
      }
      if (airLoadoutModal && airLoadoutModal.isOpen()) {
        airLoadoutModal.close();
        return;
      }
      if (!historyModal.classList.contains("hidden")) {
        historyModal.classList.add("hidden");
        return;
      }
      if (!winConfirmModal.classList.contains("hidden")) {
        closeWinConfirm();
        return;
      }
      if (!winResultModal.classList.contains("hidden")) {
        closeWinResult();
        return;
      }
      if (!aboutModal.classList.contains("hidden")) {
        closeAboutModal();
        return;
      }
      if (!shareModal.classList.contains("hidden")) {
        closeShareModal();
        return;
      }
      if (routeEditor.draft) {
        routeEditor.cancelDraft();
        updateDrawBanner();
      } else if (routeEditor.enabled) {
        routeEditor.setEnabled(false);
        editorPanel.classList.add("hidden");
        btnToggleDrawMode.textContent = "进入绘制";
        updateDrawBanner();
        resumeHeadingUpAfterEditor();
      } else if (tacticalCanvas.lockedTarget) {
        tacticalCanvas.clearTargetLock();
      }
    }
  });

  // ---- 移动端底部紧凑战术政策与快捷操作条 ----
  let mobileClearArmTimer = null;
  let mobileClearArmed = false;

  function syncMobileQuickBar() {
    if (!mobileQuickBar) return;
    const mobile = isMobileClient();
    const standbyVisible =
      standbyOverlay && !standbyOverlay.classList.contains("hidden") && !state.previewOffline;
    const showBar = mobile && !standbyVisible;
    mobileQuickBar.classList.toggle("hidden", !showBar);
    if (!showBar) return;

    const canvasReady = typeof tacticalCanvas !== "undefined" && tacticalCanvas;
    const isDrawing = Boolean(typeof routeEditor !== "undefined" && routeEditor && routeEditor.enabled);
    const tier = (canvasReady && tacticalCanvas.strategyTier) || lastRecTier || "off";
    if (btnMobileStrategy) {
      btnMobileStrategy.textContent = STRATEGY_SHORT[tier] || "策略:关";
      btnMobileStrategy.classList.toggle("active", tier !== "off");
    }
    if (btnMobileFollow) {
      const following = Boolean(chkFollowPlayer && chkFollowPlayer.checked);
      btnMobileFollow.classList.toggle("active", following);
      btnMobileFollow.textContent = following ? "跟随:开" : "跟随";
    }
    if (btnMobileDraw) {
      btnMobileDraw.classList.toggle("active", isDrawing);
      btnMobileDraw.textContent = isDrawing ? "退出标绘" : "标绘";
    }
    if (mobilePolicyStrip) {
      if (tier !== "off" && lastRecTipText) {
        mobilePolicyStrip.textContent = lastRecTipText;
        mobilePolicyStrip.classList.remove("hidden");
        mobilePolicyStrip.classList.toggle("is-retreat", lastRecPolicy === "tactical_retreat");
      } else {
        mobilePolicyStrip.classList.add("hidden");
      }
    }
    if (mobileDrawToolsStrip) {
      mobileDrawToolsStrip.classList.toggle("hidden", !isDrawing);
      if (isDrawing) {
        mobileDrawToolsStrip.querySelectorAll(".mobile-tool-chip[data-tool]").forEach((btn) => {
          btn.classList.toggle("active", btn.dataset.tool === routeEditor.tool);
        });
        const hasDraftLine =
          routeEditor.draft &&
          (routeEditor.draft.kind === "polyline" || routeEditor.draft.kind === "curve") &&
          routeEditor.draft.points.length >= 2;
        if (btnMobileFinishLine) {
          btnMobileFinishLine.classList.toggle("hidden", !hasDraftLine);
        }
      }
    }
    const barH = Math.ceil(mobileQuickBar.getBoundingClientRect().height || 0);
    if (barH > 0) {
      document.documentElement.style.setProperty("--mobile-bar-offset", `${barH + 10}px`);
    }
  }

  function cycleMobileStrategyTier() {
    const curr = tacticalCanvas.strategyTier || "off";
    const idx = STRATEGY_ORDER.indexOf(curr);
    const next = STRATEGY_ORDER[(idx + 1) % STRATEGY_ORDER.length];
    const btn = strategySeg ? strategySeg.querySelector(`.strategy-btn[data-tier="${next}"]`) : null;
    if (btn) {
      btn.click();
    } else {
      tacticalCanvas.setStrategyTier(next);
      syncMobileQuickBar();
    }
  }

  if (btnMobileStrategy) {
    btnMobileStrategy.addEventListener("click", cycleMobileStrategyTier);
  }
  if (mobilePolicyStrip) {
    mobilePolicyStrip.addEventListener("click", cycleMobileStrategyTier);
  }
  if (btnMobileFollow) {
    btnMobileFollow.addEventListener("click", () => {
      chkFollowPlayer.checked = !chkFollowPlayer.checked;
      chkFollowPlayer.dispatchEvent(new Event("change"));
    });
  }
  if (btnMobileDraw) {
    btnMobileDraw.addEventListener("click", () => {
      btnToggleDrawMode.click();
    });
  }
  if (btnMobileUndo) {
    btnMobileUndo.addEventListener("click", () => {
      const hadDraft = Boolean(routeEditor.draft);
      const entry = getActiveMapEntry();
      const layer = entry && (entry.vector_layers || []).find((l) => l.id === routeEditor.targetLayerId);
      const countBefore = layer && Array.isArray(layer.elements) ? layer.elements.length : 0;
      routeEditor.undo();
      if (!hadDraft && countBefore === 0) {
        showToast("当前图层暂无可撤回的标绘", false);
      }
      syncMobileQuickBar();
    });
  }
  if (btnMobileClearDraw) {
    btnMobileClearDraw.addEventListener("click", () => {
      if (routeEditor.enabled) {
        routeEditor.clearLayer();
        syncMobileQuickBar();
        return;
      }
      if (tacticalCanvas.waypoint) {
        tacticalCanvas.clearWaypoint();
        showToast("已清除临时路标", false);
        return;
      }
      const entry = getActiveMapEntry();
      const layer = entry && (entry.vector_layers || []).find((l) => l.id === routeEditor.targetLayerId);
      const hasElems = Boolean(layer && Array.isArray(layer.elements) && layer.elements.length > 0);
      if (!hasElems) {
        showToast("当前无标绘或临时路标可清空", false);
        return;
      }
      if (!mobileClearArmed) {
        mobileClearArmed = true;
        btnMobileClearDraw.textContent = "再点确认";
        clearTimeout(mobileClearArmTimer);
        mobileClearArmTimer = setTimeout(() => {
          mobileClearArmed = false;
          btnMobileClearDraw.textContent = "清空";
        }, 3000);
        return;
      }
      clearTimeout(mobileClearArmTimer);
      mobileClearArmed = false;
      btnMobileClearDraw.textContent = "清空";
      routeEditor.clearLayer();
      syncMobileQuickBar();
    });
  }
  if (mobileDrawToolsStrip) {
    mobileDrawToolsStrip.querySelectorAll(".mobile-tool-chip[data-tool]").forEach((btn) => {
      btn.addEventListener("click", () => {
        routeEditor.setTool(btn.dataset.tool);
      });
    });
  }
  if (btnMobileFinishLine) {
    btnMobileFinishLine.addEventListener("click", () => {
      routeEditor.finishLine();
      syncMobileQuickBar();
    });
  }
  if (btnMobileSaveRoutes) {
    btnMobileSaveRoutes.addEventListener("click", saveCurrentMapRoutes);
  }

  // Boot: parallelize routes, shared ui_state & SSE real-time push stream; defer non-critical history on mobile
  syncMobileQuickBar();
  uiStateSync?.fetchInitial();
  loadRoutes().catch((err) => showToast(err.message || "初始化路由配置失败", true));
  startStateStream();
  if (isMobileClient()) {
    setTimeout(() => loadHistoryAndAiConfig(), 1800);
  } else {
    loadHistoryAndAiConfig();
  }
})();
