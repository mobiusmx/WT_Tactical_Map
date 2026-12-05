"use strict";

const assert = require("assert");
const fs = require("fs");
const path = require("path");
const vm = require("vm");

const rootDir = path.resolve(__dirname, "..");
const jsDir = path.join(rootDir, "web", "js");

const jsFiles = fs
  .readdirSync(jsDir)
  .filter((name) => name.endsWith(".js"))
  .sort();

// 1. Syntax-check all frontend JS modules
for (const file of jsFiles) {
  const fullPath = path.join(jsDir, file);
  const src = fs.readFileSync(fullPath, "utf8");
  new vm.Script(src, { filename: fullPath });
}

// 2. Minimal DOM/Canvas2D stub environment for TacticalCanvas initialization & render smoke test
function makeCtxStub() {
  const noop = () => {};
  return {
    save: noop,
    restore: noop,
    clearRect: noop,
    fillRect: noop,
    strokeRect: noop,
    beginPath: noop,
    closePath: noop,
    moveTo: noop,
    lineTo: noop,
    arc: noop,
    rect: noop,
    roundRect: noop,
    ellipse: noop,
    clip: noop,
    quadraticCurveTo: noop,
    bezierCurveTo: noop,
    fill: noop,
    stroke: noop,
    translate: noop,
    rotate: noop,
    scale: noop,
    setTransform: noop,
    setLineDash: noop,
    drawImage: noop,
    fillText: noop,
    strokeText: noop,
    measureText: (t) => ({ width: String(t || "").length * 7 }),
    createRadialGradient: () => ({ addColorStop: noop }),
    createLinearGradient: () => ({ addColorStop: noop }),
    font: "",
    fillStyle: "",
    strokeStyle: "",
    lineWidth: 1,
    globalAlpha: 1,
    globalCompositeOperation: "source-over",
    textAlign: "left",
    textBaseline: "alphabetic",
  };
}

function makeCanvasStub(width = 800, height = 600) {
  const ctx = makeCtxStub();
  return {
    width,
    height,
    style: {},
    classList: {
      add: () => {},
      remove: () => {},
      toggle: () => {},
      contains: () => false,
    },
    parentElement: {
      getBoundingClientRect: () => ({ width, height, left: 0, top: 0 }),
    },
    getBoundingClientRect: () => ({ width, height, left: 0, top: 0 }),
    getContext: () => ctx,
    addEventListener: () => {},
    removeEventListener: () => {},
  };
}

const sandbox = {
  console,
  Math,
  Date,
  Number,
  String,
  Boolean,
  Array,
  Object,
  Set,
  Map,
  WeakMap,
  RegExp,
  JSON,
  Error,
  TypeError,
  setTimeout,
  clearTimeout,
  setInterval,
  clearInterval,
  requestAnimationFrame: () => 1,
  cancelAnimationFrame: () => {},
  devicePixelRatio: 2,
  Image: class MockImage {
    constructor() {
      this.naturalWidth = 0;
      this.naturalHeight = 0;
      this.width = 0;
      this.height = 0;
      this.src = "";
    }
  },
  ResizeObserver: class MockResizeObserver {
    observe() {}
    disconnect() {}
  },
  document: {
    hidden: false,
    documentElement: {
      classList: {
        add: () => {},
        remove: () => {},
        toggle: () => {},
        contains: () => false,
      },
    },
    createElement: (tag) => {
      if (tag === "canvas") return makeCanvasStub(256, 256);
      return { style: {}, addEventListener: () => {} };
    },
    addEventListener: () => {},
  },
  navigator: {},
};

sandbox.window = sandbox;
sandbox.globalThis = sandbox;
sandbox.window.matchMedia = () => ({ matches: false });
sandbox.window.innerWidth = 1440;
sandbox.window.innerHeight = 900;
sandbox.window.addEventListener = () => {};

const context = vm.createContext(sandbox);

for (const file of ["vehicle_meta.js", "tactical_engine.js", "map_canvas.js"]) {
  const fullPath = path.join(jsDir, file);
  const src = fs.readFileSync(fullPath, "utf8");
  vm.runInContext(src, context, { filename: fullPath });
}

assert.strictEqual(typeof sandbox.TacticalCanvas, "function", "TacticalCanvas must be exported on global");

const mockCanvas = makeCanvasStub(1024, 768);
const tc = new sandbox.TacticalCanvas(mockCanvas, {});

assert(tc._notifiedWreckKeys instanceof Set, "_notifiedWreckKeys must be a Set");
assert(tc._consumedDeathKeys instanceof Set, "_consumedDeathKeys must be a Set");
assert(tc._recommendedIds instanceof Set, "_recommendedIds must be a Set");
assert(tc._imgCache instanceof Map, "_imgCache must be a Map");
assert(tc.pngCache instanceof Map, "pngCache must be a Map");
assert(tc._classIconImgs instanceof Map, "_classIconImgs must be a Map");
assert(tc._tintedIconCache instanceof Map, "_tintedIconCache must be a Map");
assert(tc._curveCache instanceof WeakMap, "_curveCache must be a WeakMap");

// Exercise reset, danger config setters, backend danger sync, and render
tc.resetAllyTracking();
tc.setWreckDangerRadius(110);
tc.setDangerZoneMode("circle");
tc.setDangerZoneMode("intersect");

tc.updateLiveState({
  in_match: true,
  match_id: "m_smoke_1",
  sub_mode: "ground",
  map_info: {
    valid: true,
    map_min: [-2000, -2000],
    map_max: [2000, 2000],
    grid_steps: [400, 400],
  },
  objects: [
    { role: "player", type: "ground_model", icon: "Player", x: 0.4, y: 0.5, dx: 0, dy: -1 },
  ],
  tactical_danger: {
    version: 3,
    radius_m: 110,
    ally_wrecks: [
      { x: 0.5, y: 0.5, ts: Date.now(), confidence: "high", count: 1 },
      { x: 0.51, y: 0.51, ts: Date.now(), confidence: "high", count: 1 },
    ],
    self_wrecks: [],
    danger_zones: [
      {
        mode: "intersect",
        x: 0.505,
        y: 0.505,
        radiusNorm: 0.0275,
        count: 3,
        latestTs: Date.now(),
        ttlMs: 120000,
        pairs: [{ x1: 0.5, y1: 0.5, x2: 0.51, y2: 0.51, rNorm: 0.0275 }],
      },
    ],
    danger_zones_circle: [],
  },
});

assert.strictEqual(tc._dangerZones.length, 1, "dangerZones must sync from backend tactical_danger");
assert.strictEqual(tc._dangerZones[0].count, 3, "dangerZones count must match backend");

tc._render(1000);

// Verify mapToScreen <-> screenToMap round-trip consistency under overlay inner calibration
tc.setOverlayMode(true, 0.0);
tc.setOverlayAlignmentConfig({
  mapBgOpacity: 0.0,
  tacticalOpacity: 0.98,
  dedupeNativeIcons: true,
  mapInnerScale: 1.085,
  mapInnerOffsetX: -14.5,
  mapInnerOffsetY: 9.25,
});
tc._render(1016);
for (const [nx, ny] of [[0.15, 0.25], [0.5, 0.5], [0.82, 0.71]]) {
  const sp = tc.mapToScreen(nx, ny);
  const back = tc.screenToMap(sp.x, sp.y);
  assert(Math.abs(back.x - nx) < 1e-6 && Math.abs(back.y - ny) < 1e-6, "mapToScreen/screenToMap round-trip mismatch");
}

// 3. Overlay Air Auto-Restore & Edge Quick-Toggle Button Verification
function createDomElementStub(tag, id) {
  const classSet = new Set();
  const listeners = new Map();
  const attrs = new Map();
  const children = [];
  const el = {
    tagName: String(tag || "div").toUpperCase(),
    id: id || "",
    type: "",
    draggable: true,
    checked: false,
    value: "",
    textContent: "",
    innerHTML: "",
    title: "",
    disabled: false,
    style: {
      setProperty() {},
      getPropertyValue() { return ""; },
    },
    dataset: {},
    parentElement: null,
    children,
    classList: {
      add: (...cls) => cls.forEach((c) => classSet.add(c)),
      remove: (...cls) => cls.forEach((c) => classSet.delete(c)),
      toggle: (c, force) => {
        if (force === undefined) {
          if (classSet.has(c)) { classSet.delete(c); return false; }
          classSet.add(c); return true;
        }
        if (force) classSet.add(c); else classSet.delete(c);
        return Boolean(force);
      },
      contains: (c) => classSet.has(c),
    },
    setAttribute: (k, v) => attrs.set(String(k), String(v)),
    getAttribute: (k) => (attrs.has(String(k)) ? attrs.get(String(k)) : null),
    appendChild: (child) => {
      if (child) {
        child.parentElement = el;
        children.push(child);
      }
      return child;
    },
    closest: (selector) => {
      const parts = String(selector || "").split(",").map((s) => s.trim()).filter(Boolean);
      let cur = el;
      while (cur) {
        for (const p of parts) {
          if (p.startsWith(".") && cur.classList.contains(p.slice(1))) return cur;
          if (p.toUpperCase() === cur.tagName) return cur;
        }
        cur = cur.parentElement;
      }
      return null;
    },
    contains: (other) => {
      let cur = other;
      while (cur) {
        if (cur === el) return true;
        cur = cur.parentElement;
      }
      return false;
    },
    addEventListener: (type, fn) => {
      if (!listeners.has(type)) listeners.set(type, []);
      listeners.get(type).push(fn);
    },
    removeEventListener: (type, fn) => {
      const list = listeners.get(type);
      if (!list) return;
      const idx = list.indexOf(fn);
      if (idx >= 0) list.splice(idx, 1);
    },
    dispatchEvent: (ev) => {
      ev.target = ev.target || el;
      let propStopped = false;
      ev.preventDefault = ev.preventDefault || (() => {});
      ev.stopPropagation = () => { propStopped = true; };
      let cur = el;
      while (cur && !propStopped) {
        const list = cur._getListeners(ev.type);
        for (const fn of list) {
          fn(ev);
        }
        cur = cur.parentElement;
      }
      return true;
    },
    _getListeners: (type) => listeners.get(type) || [],
    getBoundingClientRect: () => ({ left: 100, top: 100, width: 320, height: 320 }),
  };
  return el;
}

function createOverlayControllerEnv(searchStr) {
  const byId = new Map();
  const rootEl = createDomElementStub("html", "");
  const bodyEl = createDomElementStub("body", "");
  const stageEl = createDomElementStub("div", "mapCanvasStage");
  const canvasEl = createDomElementStub("canvas", "mapCanvas");
  stageEl.appendChild(canvasEl);
  byId.set("mapCanvasStage", stageEl);
  byId.set("mapCanvas", canvasEl);
  for (const id of [
    "chkSidebarHideMapBg",
    "chkModalHideMapBg",
    "chkSidebarAutoRestoreAirBg",
    "chkModalAutoRestoreAirBg",
    "sidebarOverlayAirRestoreHint",
    "rangeSidebarMapBgOpacity",
    "lblSidebarMapBgOpacity",
    "rangeOverlayMapOpacityInline",
    "lblOverlayMapOpacityInline",
    "btnOverlayClearBombTarget",
    "chkSidebarDedupeNativeIcons",
    "chkOverlayDedupeNativeIcons",
    "overlayTwoPointLayer",
    "overlayTwoPointBanner",
    "overlayTwoPointBox",
    "overlayCalibrateBar",
  ]) {
    const el = createDomElementStub(id.startsWith("chk") || id.startsWith("range") ? "input" : "div", id);
    if (id === "chkSidebarAutoRestoreAirBg" || id === "chkModalAutoRestoreAirBg") el.checked = true;
    byId.set(id, el);
  }

  const fetchCalls = [];
  const env = {
    console,
    Math,
    Date,
    Number,
    String,
    Boolean,
    Array,
    Object,
    Set,
    Map,
    WeakMap,
    RegExp,
    JSON,
    Error,
    TypeError,
    Promise,
    URLSearchParams,
    setTimeout,
    clearTimeout,
    setInterval,
    clearInterval,
    requestAnimationFrame: () => 1,
    cancelAnimationFrame: () => {},
    devicePixelRatio: 1,
    innerWidth: 1920,
    innerHeight: 1080,
    location: { search: searchStr, hash: "" },
    getComputedStyle: () => ({ getPropertyValue: () => "320" }),
    fetch: async (url, opts) => {
      const body = opts && opts.body ? JSON.parse(opts.body) : null;
      fetchCalls.push({ url, body });
      return { ok: true, status: 200, json: async () => ({ ok: true }) };
    },
    document: {
      documentElement: rootEl,
      body: bodyEl,
      activeElement: null,
      getElementById: (id) => byId.get(id) || null,
      querySelectorAll: () => [],
      createElement: (tag) => {
        const created = createDomElementStub(tag, "");
        const origSetId = Object.getOwnPropertyDescriptor(created, "id");
        let curId = "";
        Object.defineProperty(created, "id", {
          get: () => curId,
          set: (v) => {
            curId = v;
            if (v) byId.set(v, created);
          },
          configurable: true,
        });
        void origSetId;
        return created;
      },
      addEventListener: () => {},
    },
    Image: sandbox.Image,
    ResizeObserver: sandbox.ResizeObserver,
    navigator: {},
  };
  env.window = env;
  env.globalThis = env;
  env.window.addEventListener = () => {};
  env.window.matchMedia = () => ({ matches: false });

  const ctx = vm.createContext(env);
  for (const file of ["vehicle_meta.js", "tactical_engine.js", "map_canvas.js", "overlay_controller.js"]) {
    const fullPath = path.join(jsDir, file);
    vm.runInContext(fs.readFileSync(fullPath, "utf8"), ctx, { filename: fullPath });
  }
  return { env, byId, stageEl, canvasEl, rootEl, fetchCalls };
}

// 3a. Non-overlay mode (desktop / mobile) must NOT render #btnOverlayQuickBgToggle
{
  const desktopEnv = createOverlayControllerEnv("");
  const desktopCtrl = new desktopEnv.env.WTOverlayController({
    mapCanvas: null,
    compassBar: null,
    achievementToast: null,
    showToast: () => {},
  });
  assert.strictEqual(desktopEnv.byId.get("btnOverlayQuickBgToggle"), undefined, "Desktop/mobile mode must not render edge toggle button");
  void desktopCtrl;
}

// 3b. Overlay mode assertions
{
  const ovEnv = createOverlayControllerEnv("?mode=overlay&overlay_host=1");
  const ovCanvasStub = makeCanvasStub(320, 320);
  const ovMap = new ovEnv.env.TacticalCanvas(ovCanvasStub, {});
  const ovCtrl = new ovEnv.env.WTOverlayController({
    mapCanvas: ovMap,
    compassBar: null,
    achievementToast: null,
    showToast: () => {},
  });

  const edgeBtn = ovEnv.byId.get("btnOverlayQuickBgToggle");
  assert(edgeBtn, "Overlay mode must render #btnOverlayQuickBgToggle inside #mapCanvasStage");
  assert.strictEqual(edgeBtn.parentElement, ovEnv.stageEl, "Edge button must be mounted inside #mapCanvasStage");

  // detectAirOverlayContext assertions
  const detect = ovEnv.env.WTOverlayController.detectAirOverlayContext;
  assert.strictEqual(detect({ status: "active", in_match: true, lifecycle: { sub_mode: "air" }, telemetry: { army: "air", vehicle_type: "f_16c" }, objects: [{ role: "player", type: "aircraft", icon: "Fighter" }] }), true);
  assert.strictEqual(detect({ status: "active", in_match: true, lifecycle: { sub_mode: "ground" }, telemetry: { army: "tank", vehicle_type: "us_m1a2_abrams" }, objects: [{ role: "player", type: "ground_model", icon: "Player" }, { role: "capture_zone" }] }), false);
  assert.strictEqual(detect({ status: "active", in_match: true, lifecycle: { sub_mode: "heli" }, telemetry: { army: "helicopter", vehicle_type: "ah_64d" }, objects: [{ role: "player", type: "helicopter", icon: "Helicopter" }, { role: "capture_zone" }] }), true);
  assert.strictEqual(detect({ status: "active", in_match: true, lifecycle: { sub_mode: "ground", is_uav: true, is_recon_uav: true }, telemetry: { is_uav: true, is_recon_uav: true }, objects: [{ role: "capture_zone" }] }), true);
  assert.strictEqual(detect({ status: "active", in_match: true, lifecycle: { sub_mode: "ground" }, map_info: { map_min: [-10000, -10000], map_max: [10000, 10000] }, telemetry: { army: "ship", vehicle_type: "us_destroyer_fletcher" }, objects: [{ role: "player", type: "ship", icon: "Destroyer" }, { role: "capture_zone" }] }), false);

  // Initialize ground 0% see-through + dedupe + inner calibration
  ovCtrl.onOverlaySnapshot({
    running: true,
    visible: true,
    interactive: false,
    config: {
      overlay_map_bg_opacity: 0.0,
      minimap_opacity: 0.85,
      overlay_tactical_opacity: 0.98,
      overlay_dedupe_native_icons: true,
      overlay_auto_restore_bg_in_air: true,
      map_inner_scale: 1.085,
      map_inner_offset_x: -14.5,
      map_inner_offset_y: 9.25,
    },
  });

  // First live frame in ground tank -> 0% transparent bg, dedupe true, inner calibration preserved
  const groundState = {
    status: "active",
    in_match: true,
    match_id: "m_mixed_1",
    lifecycle: { sub_mode: "ground", match_id: "m_mixed_1" },
    telemetry: { army: "tank", vehicle_type: "us_m1a2_abrams", valid: true },
    objects: [{ role: "player", type: "ground_model", icon: "Player", x: 0.5, y: 0.5 }, { role: "capture_zone", x: 0.5, y: 0.4 }],
  };
  ovCtrl.onLiveState(groundState, 1000);
  let eff = ovMap.getEffectiveOverlayParams();
  assert.strictEqual(eff.airContextActive, false);
  assert.strictEqual(eff.effectiveMapBgOpacity, 0.0);
  assert.strictEqual(eff.effectiveDedupeNativeIcons, true);
  assert.strictEqual(eff.effectiveInnerScale, 1.085);

  // Single transient jitter frame to air must NOT flip due to 350ms debounce
  const casAirState = {
    status: "active",
    in_match: true,
    match_id: "m_mixed_1",
    lifecycle: { sub_mode: "air", match_id: "m_mixed_1" },
    telemetry: { army: "air", vehicle_type: "a_10a_early", valid: true },
    objects: [{ role: "player", type: "aircraft", icon: "Assault", x: 0.2, y: 0.8 }, { role: "capture_zone", x: 0.5, y: 0.4 }],
  };
  ovCtrl.onLiveState(casAirState, 1100);
  assert.strictEqual(ovMap.getEffectiveOverlayParams().airContextActive, false, "Transient 100ms air flicker must be debounced");

  // Sustained air CAS past 350ms -> auto-restores bg (0.85), resets innerScale=1.0 & offset=(0,0), disables dedupe
  ovCtrl.onLiveState(casAirState, 1500);
  eff = ovMap.getEffectiveOverlayParams();
  assert.strictEqual(eff.airContextActive, true);
  assert.strictEqual(eff.airAutoRestored, true);
  assert(Math.abs(eff.effectiveMapBgOpacity - 0.85) < 1e-6, "Air mode must auto-restore bg opacity");
  assert.strictEqual(eff.effectiveInnerScale, 1.0, "Air mode must reset innerScale to 1.0");
  assert.strictEqual(eff.effectiveInnerOffsetX, 0, "Air mode must reset innerOffsetX to 0");
  assert.strictEqual(eff.effectiveInnerOffsetY, 0, "Air mode must reset innerOffsetY to 0");
  assert.strictEqual(eff.effectiveDedupeNativeIcons, false, "Air mode with visible bg must disable native icon dedupe");
  assert.strictEqual(ovCtrl.overlayState.config.overlay_map_bg_opacity, 0.0, "Persistent ground bg opacity must remain untouched");
  assert.strictEqual(ovCtrl.overlayState.config.map_inner_scale, 1.085, "Persistent ground innerScale must remain untouched");
  assert.strictEqual(
    ovEnv.byId.get("lblSidebarMapBgOpacity").textContent,
    "0% → 空中自动 85%",
    "Sidebar bg opacity label must explicitly indicate air auto-override"
  );
  assert.strictEqual(
    ovEnv.byId.get("lblOverlayMapOpacityInline").textContent,
    "0% → 空中自动 85%",
    "Overlay inline bg opacity label must explicitly indicate air auto-override"
  );
  assert.strictEqual(ovEnv.byId.get("lblSidebarMapBgOpacity").classList.contains("is-air-override"), true);

  // Dragging sidebar or overlay inline bg slider in air mode -> immediately applies session override without mutating ground config
  const cfgBeforeSlider = ovEnv.fetchCalls.filter((c) => c.url === "/api/overlay/config").length;
  ovEnv.byId.get("rangeSidebarMapBgOpacity").value = "0";
  ovEnv.byId.get("rangeSidebarMapBgOpacity").dispatchEvent({ type: "input" });
  assert.strictEqual(ovMap.getEffectiveOverlayParams().effectiveMapBgOpacity, 0.0, "Dragging sidebar slider to 0% in air must immediately hide bg");
  assert.strictEqual(ovEnv.byId.get("lblSidebarMapBgOpacity").textContent, "空中手动 0%");
  assert.strictEqual(ovEnv.fetchCalls.filter((c) => c.url === "/api/overlay/config").length, cfgBeforeSlider, "Air slider drag must NOT persist to /api/overlay/config");

  ovEnv.byId.get("rangeOverlayMapOpacityInline").value = "40";
  ovEnv.byId.get("rangeOverlayMapOpacityInline").dispatchEvent({ type: "change" });
  assert(Math.abs(ovMap.getEffectiveOverlayParams().effectiveMapBgOpacity - 0.4) < 1e-6, "Dragging inline slider to 40% in air must immediately render 40%");
  assert.strictEqual(ovEnv.byId.get("lblOverlayMapOpacityInline").textContent, "0% → 空中手动 40%");
  const lastManualAction = ovEnv.fetchCalls[ovEnv.fetchCalls.length - 1];
  assert(lastManualAction && lastManualAction.url === "/api/overlay/action" && lastManualAction.body.action === "set_air_manual_bg_opacity" && Math.abs(lastManualAction.body.value - 0.4) < 1e-6);

  // Toggling chkSidebarHideMapBg in air mode -> immediately hides to 0%, then restores
  ovEnv.byId.get("chkSidebarHideMapBg").checked = true;
  ovEnv.byId.get("chkSidebarHideMapBg").dispatchEvent({ type: "change" });
  assert.strictEqual(ovMap.getEffectiveOverlayParams().effectiveMapBgOpacity, 0.0, "Checking HideMapBg in air mode must immediately hide bg");
  ovEnv.byId.get("chkSidebarHideMapBg").checked = false;
  ovEnv.byId.get("chkSidebarHideMapBg").dispatchEvent({ type: "change" });
  assert(ovMap.getEffectiveOverlayParams().effectiveMapBgOpacity >= 0.25, "Unchecking HideMapBg in air mode must restore bg");
  assert.strictEqual(ovCtrl.overlayState.config.overlay_map_bg_opacity, 0.0, "Persistent ground 0% must remain unpolluted");

  // Unchecking auto-restore in air mode -> strictly follows persisted 0% slider value
  ovEnv.byId.get("chkSidebarAutoRestoreAirBg").checked = false;
  ovEnv.byId.get("chkSidebarAutoRestoreAirBg").dispatchEvent({ type: "change" });
  assert.strictEqual(ovMap.getEffectiveOverlayParams().effectiveMapBgOpacity, 0.0, "Disabling air auto-restore must follow persisted 0% immediately");
  ovEnv.byId.get("chkSidebarAutoRestoreAirBg").checked = true;
  ovEnv.byId.get("chkSidebarAutoRestoreAirBg").dispatchEvent({ type: "change" });
  assert(Math.abs(ovMap.getEffectiveOverlayParams().effectiveMapBgOpacity - 0.85) < 1e-6, "Re-enabling air auto-restore must restore 85%");

  // mapToScreen <-> screenToMap consistency under air effective params
  for (const [nx, ny] of [[0.1, 0.2], [0.5, 0.5], [0.9, 0.85]]) {
    const sp = ovMap.mapToScreen(nx, ny);
    const back = ovMap.screenToMap(sp.x, sp.y);
    assert(Math.abs(back.x - nx) < 1e-6 && Math.abs(back.y - ny) < 1e-6, "Air effective mapToScreen/screenToMap round-trip mismatch");
  }

  // Event-bubble isolation on #btnOverlayQuickBgToggle: parent stage/canvas must receive 0 events
  let stageEventCount = 0;
  let canvasEventCount = 0;
  for (const evtName of ["pointerdown", "mousedown", "mouseup", "click", "dblclick", "contextmenu"]) {
    ovEnv.stageEl.addEventListener(evtName, () => { stageEventCount++; });
    ovEnv.canvasEl.addEventListener(evtName, () => { canvasEventCount++; });
  }
  for (const evtName of ["pointerdown", "mousedown", "mouseup", "dblclick", "contextmenu"]) {
    edgeBtn.dispatchEvent({ type: evtName, button: 0 });
  }
  assert.strictEqual(stageEventCount, 0, "Edge toggle button must stopPropagation for pointer/mouse/dblclick/contextmenu");
  assert.strictEqual(canvasEventCount, 0, "Canvas must receive 0 bubbled events from edge toggle button");

  // Click edge button in air mode -> temporary session hide without /api/overlay/config call (syncs via /api/overlay/action)
  const cfgCallsBeforeAirClick = ovEnv.fetchCalls.filter((c) => c.url === "/api/overlay/config").length;
  edgeBtn.dispatchEvent({ type: "click", button: 0 });
  const cfgCallsAfterAirClick = ovEnv.fetchCalls.filter((c) => c.url === "/api/overlay/config").length;
  assert.strictEqual(cfgCallsAfterAirClick, cfgCallsBeforeAirClick, "Air-mode quick toggle must NOT persist to /api/overlay/config");
  const lastAirAction = ovEnv.fetchCalls[ovEnv.fetchCalls.length - 1];
  assert(lastAirAction && lastAirAction.url === "/api/overlay/action" && lastAirAction.body.action === "set_air_manual_bg_opacity", "Air-mode quick toggle must sync session override via /api/overlay/action");
  assert.strictEqual(ovMap.getEffectiveOverlayParams().effectiveMapBgOpacity, 0.0, "Air-mode quick toggle should temporarily hide bg");
  assert.strictEqual(ovMap.getEffectiveOverlayParams().effectiveDedupeNativeIcons, true, "Hiding bg should re-enable dedupe");
  assert.strictEqual(stageEventCount, 0, "Click on edge toggle button must not bubble to stage");

  // Switch back to ground tank (past 650ms debounce) -> clears temporary air override & restores ground 0% + innerScale=1.085
  ovCtrl.onLiveState(groundState, 1600);
  ovCtrl.onLiveState(groundState, 2300);
  eff = ovMap.getEffectiveOverlayParams();
  assert.strictEqual(eff.airContextActive, false);
  assert.strictEqual(ovCtrl._airManualBgOverride, null, "Returning to ground must clear air manual bg override");
  assert.strictEqual(eff.effectiveMapBgOpacity, 0.0);
  assert.strictEqual(eff.effectiveDedupeNativeIcons, true);
  assert.strictEqual(eff.effectiveInnerScale, 1.085);

  // Ground click on edge button -> bidirectional persistent toggle to 0.85 & disables dedupe
  edgeBtn.dispatchEvent({ type: "click", button: 0 });
  const lastCfgCall = ovEnv.fetchCalls[ovEnv.fetchCalls.length - 1];
  assert(lastCfgCall && lastCfgCall.url === "/api/overlay/config", "Ground quick toggle must persist via /api/overlay/config");
  assert(Math.abs(lastCfgCall.body.overlay_map_bg_opacity - 0.85) < 1e-6, "Ground quick toggle must restore remembered bg opacity");
  assert.strictEqual(ovEnv.byId.get("chkSidebarHideMapBg").checked, false, "Sidebar hide-bg checkbox must sync to false");
  assert.strictEqual(ovEnv.byId.get("rangeSidebarMapBgOpacity").value, "85", "Sidebar bg opacity slider must sync to 85");
  assert.strictEqual(ovMap.getEffectiveOverlayParams().effectiveDedupeNativeIcons, false, "Restoring bg >= 0.25 must disable dedupe");

  // Ground click again -> hides back to 0% & syncs sidebar
  edgeBtn.dispatchEvent({ type: "click", button: 0 });
  const lastCfgCall2 = ovEnv.fetchCalls[ovEnv.fetchCalls.length - 1];
  assert.strictEqual(lastCfgCall2.body.overlay_map_bg_opacity, 0.0);
  assert.strictEqual(ovEnv.byId.get("chkSidebarHideMapBg").checked, true);
  assert.strictEqual(ovEnv.byId.get("rangeSidebarMapBgOpacity").value, "0");
  assert.strictEqual(ovMap.getEffectiveOverlayParams().effectiveDedupeNativeIcons, true);

  // Calibration / two-point align hides edge toggle button
  ovCtrl.toggleManualCalibrate(true);
  assert.strictEqual(edgeBtn.classList.contains("hidden"), true, "Manual calibration must hide edge toggle button");
  ovCtrl.toggleManualCalibrate(false);
  assert.strictEqual(edgeBtn.classList.contains("hidden"), false);
  ovCtrl._enterTwoPointAlignMode();
  assert.strictEqual(edgeBtn.classList.contains("hidden"), true, "Two-point align must hide edge toggle button");
  ovCtrl._exitTwoPointAlignLayer();
  assert.strictEqual(edgeBtn.classList.contains("hidden"), false);

  // 4. Task 2: Oahu mixed-scale CAS / Bombing consistency, HUD negative release dist, and match reset
  const engineRes = ovEnv.env.WTTacticalEngine.computeCasCorridors(
    [
      { role: "player", type: "aircraft", icon: "Fighter", x: 0.48, y: 0.55 },
      { role: "capture_zone", x: 0.5, y: 0.5 },
      { role: "spawn_ally", type: "tank", x: 0.49, y: 0.51 },
      { role: "spawn_enemy", type: "tank", x: 0.51, y: 0.49 },
    ],
    [{ x: 0.505, y: 0.495, count: 3, alpha: 1 }],
    { role: "player", x: 0.48, y: 0.55 },
    {
      isGroundScale: false,
      mapInfo: { map_min: [-65536, -65536], map_max: [65536, 65536] },
      subMode: "air",
      bombingGuidance: { enabled: true, valid: true, drop_range_m: 6887 },
    }
  );
  if (engineRes && Array.isArray(engineRes.corridors)) {
    for (const cor of engineRes.corridors) {
      assert.strictEqual(cor.releasePoint, null, "computeCasCorridors must not synthesize conflicting virtual releasePoint");
    }
  }

  // FlightHud + CompassBar distance consistency & negative dist_to_release_m handling
  for (const extraFile of ["flight_hud.js", "compass_bar.js"]) {
    const fp = path.join(jsDir, extraFile);
    vm.runInContext(fs.readFileSync(fp, "utf8"), ovEnv.env, { filename: fp });
  }
  const hudEl = ovEnv.env.document.createElement("div");
  const hud = new ovEnv.env.WTFlightHud(hudEl);
  const sharedGuidance = {
    enabled: true,
    valid: true,
    bomb_id: "us_500lb_mk_82_ldgp",
    bomb_name: "Mk 82",
    target_source: "manual",
    target_source_tag: "手动标点",
    target_name: "轰炸目标·手动标点",
    target_x: 0.5,
    target_y: 0.42,
    dist_to_target_m: 5272,
    bearing_deg: 0,
    drop_range_m: 6887,
    release_range_m: 6887,
    dist_to_release_m: -1615,
    elev_source: "terrain_3c",
    target_elev_m: 12,
  };
  hud.update(
    {
      status: "active",
      in_match: true,
      lifecycle: { sub_mode: "air" },
      telemetry: { valid: true, vehicle_type: "fa_18c_late", ias_kmh: 900, altitude_m: 1500 },
      bombing_guidance: sharedGuidance,
    },
    { isCasMode: true }
  );
  assert(hudEl.innerHTML.includes("轰炸目标·手动标点"), "FlightHud must show explicit target source");
  assert(hudEl.innerHTML.includes("5.27km"), "FlightHud must display unified dist_to_target_m");
  assert(hudEl.innerHTML.includes("已超投弹圈"), "FlightHud must not show bare Math.abs for negative dist_to_release_m");

  const compass = new ovEnv.env.WTCompassBar(null, () => null);
  const airBeacons = compass._computeAirBeacons(
    {
      isCASMode: true,
      mapInfo: { map_min: [-65536, -65536], map_max: [65536, 65536] },
      bombingGuidance: sharedGuidance,
      telemetry: {},
      objects: [],
    },
    { x: 0.5, y: 0.5 },
    { w: 131072, h: 131072 },
    0.016
  );
  const bombBeacon = airBeacons.find((b) => b.tag === "手动标点");
  assert(bombBeacon && Math.abs(bombBeacon.distM - 5272) < 1e-6, "CompassBar bombing beacon must use unified dist_to_target_m");

  // Match exit clears _recentPings and waypoint
  ovMap._recentPings.push({ id: "p1", x: 0.5, y: 0.5, expiresAt: Date.now() + 5000 });
  ovMap.setWaypoint({ x: 0.4, y: 0.4 });
  ovMap.updateLiveState({ status: "standby", in_match: false, objects: [] });
  assert.strictEqual(ovMap._recentPings.length, 0, "Exiting match must clear _recentPings");
  assert.strictEqual(ovMap.waypoint, null, "Exiting match must clear waypoint");

  // Verify slimmed desktop sidebar (no global bomb search/dropdown or duplicate release-delay slider),
  // unified airLoadoutModal bomb capsules, and FlightHud short bomb badge.
  const indexHtml = fs.readFileSync(path.join(rootDir, "web", "index.html"), "utf8");
  assert(!indexHtml.includes('id="selSidebarBomb"'), "index.html must remove legacy global selSidebarBomb");
  assert(!indexHtml.includes('id="inputSidebarBombSearch"'), "index.html must remove legacy inputSidebarBombSearch");
  assert(!indexHtml.includes('id="rangeBombDelay"'), "index.html must remove duplicate rangeBombDelay slider");
  assert(!indexHtml.includes("对地铁炸弹型号请在桌面端"), "airLoadoutModal must remove obsolete iron-bomb hint");
  assert(indexHtml.includes('id="sidebarBombChips"'), "index.html must include slim sidebarBombChips");
  assert(indexHtml.includes('id="rangeBombLeadMs"'), "index.html must include unified rangeBombLeadMs");
  assert(indexHtml.includes("空战机型与挂载数据管理"), "airLoadoutModal must update title to 空战机型与挂载数据管理");
  assert(indexHtml.includes('id="airAircraftBombsBox"'), "airLoadoutModal must include airAircraftBombsBox");
  assert(indexHtml.includes('id="btnAirApplyBombsNow"'), "airLoadoutModal must include btnAirApplyBombsNow");

  // Instantiate WTAirLoadoutModal and verify per-aircraft iron bomb capsules, multi-select + star sync, and empty-state prompt
  {
    const mById = new Map();
    const mIds = [
      "airLoadoutModal",
      "btnOpenAirLoadoutModal",
      "btnCloseAirLoadoutModal",
      "btnCloseAirLoadoutFooter",
      "airLoadoutCurrentBadge",
      "airPresetQuickBar",
      "inputAirAircraftSearch",
      "airAircraftSearchResults",
      "airAircraftMissilesBox",
      "lblAirSelectedSpec",
      "airAircraftBombsBox",
      "lblAirSelectedBombs",
      "btnAirApplyBombsNow",
      "airManualOverrideFold",
      "inputAirModelKey",
      "inputAirDisplayName",
      "inputAirPresetId",
      "inputAirPresetName",
      "inputAirInnerRadius",
      "inputAirOuterRadius",
      "btnAirUseCurrentModel",
      "btnSaveAirPreset",
      "airVisionDropZone",
      "inputAirVisionFile",
      "btnPickAirVisionFile",
      "lblAirVisionStatus",
      "btnAirJumpToAiHub",
      "airUserLibraryList",
      "inputAirBuiltinSearch",
      "btnAirBuiltinSearch",
      "btnAirBuiltinClear",
      "airBuiltinNationChips",
      "airBuiltinLibraryList",
      "btnExportAirLoadouts",
      "btnImportAirLoadouts",
      "inputAirImportFile",
    ];
    for (const id of mIds) {
      mById.set(id, createDomElementStub(id.startsWith("input") ? "input" : id.startsWith("btn") ? "button" : "div", id));
    }
    const patches = [];
    const modalEnv = {
      console,
      Math,
      Date,
      Number,
      String,
      Boolean,
      Array,
      Object,
      Set,
      Map,
      JSON,
      encodeURIComponent,
      setTimeout,
      clearTimeout,
      fetch: async (url) => {
        if (url === "/api/air/loadouts") {
          return { ok: true, json: async () => ({ user_library: [], builtin_library: [] }) };
        }
        if (url.includes("/api/offline/aircraft?model=fa_18c_late")) {
          return {
            ok: true,
            json: async () => ({
              model: "fa_18c_late",
              spec: { model_key: "fa_18c_late", name_zh: "F/A-18C 后期型", br_rb: 14.0 },
              missiles: [{ id: "us_aim_120c_5", name_en: "AIM-120C-5", guidance_type: "ARH", sl_m09_head_r_max_m: 38000 }],
              iron_bombs: [
                { bomb_id: "us_2000lb_mk_84_ldgp", name_zh: "MK84 2000 lb", name_en: "MK84 2000 lb", category: "conventional", mass_kg: 893.6, caliber_m: 0.457, length_m: 3.848 },
                { bomb_id: "us_500lb_mk_82_ldgp", name_zh: "MK82 500 lb", name_en: "MK82 500 lb", category: "conventional", mass_kg: 240.9, caliber_m: 0.273, length_m: 2.207 },
                { bomb_id: "us_500lb_mk_82_ldgp_snakeye", name_zh: "Mk 82 Snakeye", name_en: "Mk 82 Snakeye", category: "retarded", mass_kg: 254.0, brake_cx_k: 120 },
              ],
              default_bomb_id: "us_2000lb_mk_84_ldgp",
            }),
          };
        }
        if (url.includes("/api/offline/aircraft?model=fa_18c_finland")) {
          return {
            ok: true,
            json: async () => ({
              model: "fa_18c_finland",
              spec: { model_key: "fa_18c_finland", name_zh: "F-18C (芬兰)", br_rb: 14.0 },
              missiles: [],
              iron_bombs: [],
              default_bomb_id: "",
            }),
          };
        }
        return { ok: true, json: async () => ({}) };
      },
      document: {
        getElementById: (id) => mById.get(id) || null,
        createElement: (tag) => createDomElementStub(tag, ""),
        addEventListener: () => {},
      },
    };
    modalEnv.window = modalEnv;
    modalEnv.window.addEventListener = () => {};
    modalEnv.globalThis = modalEnv;
    const mCtx = vm.createContext(modalEnv);
    const alPath = path.join(jsDir, "air_loadout.js");
    vm.runInContext(fs.readFileSync(alPath, "utf8"), mCtx, { filename: alPath });

    const modal = new modalEnv.WTAirLoadoutModal({
      uiStateSync: { patch: (p) => patches.push(p) },
      showToast: () => {},
    });
    modal._loadAircraftMissiles("fa_18c_late", "F/A-18C 后期型").then(() => {
      const chips = mById.get("airAircraftBombsBox").children;
      assert.strictEqual(chips.length, 3, "F/A-18C Late must render exactly 3 iron bomb capsules");
      // Click Mk 82 capsule (multi-select) then click its star to promote as primary RK4 bomb
      chips[1].dispatchEvent({ type: "click" });
      assert(modal.selectedBombIDs.includes("us_500lb_mk_82_ldgp"), "Clicking bomb capsule must toggle multi-select");
      chips[1].children[1].dispatchEvent({ type: "click" });
      assert.strictEqual(modal.activeBombID, "us_500lb_mk_82_ldgp", "Clicking star must set active primary RK4 bomb");
      const lastPatch = patches[patches.length - 1];
      assert.strictEqual(lastPatch.bombing_bomb_by_vehicle.fa_18c_late, "us_500lb_mk_82_ldgp");
      assert.strictEqual(
        JSON.stringify(lastPatch.bombing_bombs_by_vehicle.fa_18c_late),
        JSON.stringify(["us_2000lb_mk_84_ldgp", "us_500lb_mk_82_ldgp"])
      );

      return modal._loadAircraftMissiles("fa_18c_finland", "F-18C (芬兰)");
    }).then(() => {
      assert(mById.get("airAircraftBombsBox").innerHTML.includes("该机型无铁炸弹挂载"), "Pure fighter must show empty iron-bomb hint");
      assert.strictEqual(mById.get("btnAirApplyBombsNow").disabled, true, "Apply button must be disabled when aircraft has no iron bombs");
    }).catch((err) => {
      console.error(err);
      process.exit(1);
    });
  }

  hud.update(
    {
      status: "active",
      in_match: true,
      lifecycle: { sub_mode: "air" },
      telemetry: { valid: true, vehicle_type: "fa_18c_late", ias_kmh: 950, altitude_m: 5000 },
      bombing_guidance: {
        ...sharedGuidance,
        bomb_id: "us_2000lb_mk_84_ldgp",
        bomb_name: "MK84 2000 lb",
        bomb_short_tag: "Mk84",
      },
    },
    { isCasMode: true }
  );
  assert(hudEl.innerHTML.includes("[Mk84]"), "FlightHud must display [Mk84] short tag");
  assert(!/<(?:select|input)\b/i.test(hudEl.innerHTML), "FlightHud must stay free of heavy form controls");

  // 5. Phase 4: Mod Center DOM, 4 Tabs, Desktop-only isolation & WTModCenterModal smoke test
  assert(indexHtml.includes('id="btnOpenModCenterSidebar"'), "index.html must include btnOpenModCenterSidebar");
  assert(indexHtml.includes('id="modCenterModal"'), "index.html must include modCenterModal");
  for (const tabId of ["modTabSkins", "modTabSights", "modTabSounds", "modTabOffline"]) {
    assert(indexHtml.includes(`id="${tabId}"`), `index.html must include #${tabId}`);
  }
  assert(indexHtml.includes('src="/js/mod_center.js"'), "index.html must load /js/mod_center.js");

  {
    const modById = new Map();
    const modIds = [
      "modCenterModal",
      "btnOpenModCenterSidebar",
      "modCenterStatusDot",
      "btnCloseModCenterModal",
      "btnCloseModCenterFooter",
      "lblModGameDirBadge",
      "modGameRunningBadge",
      "modGameRunningBanner",
      "inputModGameDir",
      "btnModSaveGameDir",
      "btnModAutoDetectDir",
      "btnModOpenGameDir",
      "btnModRefreshStatus",
      "modCenterTabs",
      "modTabSkins",
      "inputModSkinSearch",
      "lblModSkinsSummary",
      "btnModImportSkin",
      "inputModSkinFile",
      "btnModOpenSkinsDir",
      "modSkinsList",
      "modTabSights",
      "inputModSightSearch",
      "inputModSightVehicle",
      "btnModImportSight",
      "inputModSightFile",
      "btnModOpenSightsDir",
      "modSightsList",
      "modTabSounds",
      "lblModSoundCfgStatus",
      "btnModSoundCfgEnable",
      "btnModSoundCfgDisable",
      "modSoundUnmanagedBar",
      "inputModSoundArchiveName",
      "btnModSoundArchive",
      "inputModSoundPackName",
      "btnModImportSound",
      "inputModSoundFile",
      "btnModDeactivateSound",
      "btnModOpenSoundsDir",
      "modSoundsList",
      "modTabOffline",
      "lblModOfflineDataVer",
      "lblModOfflineClientVer",
      "lblModOfflineMismatch",
      "lblModOfflinePython",
      "btnModStartOfflineRefresh",
      "btnModOpenDataDir",
      "modOfflineAssetsGrid",
      "lblModRefreshStage",
      "lblModRefreshPct",
      "modRefreshProgressBar",
      "lblModRefreshMessage",
      "modRefreshLogBox",
    ];
    for (const id of modIds) {
      const el = createDomElementStub(id.startsWith("input") ? "input" : id.startsWith("btn") ? "button" : "div", id);
      if (id === "modCenterModal") el.classList.add("hidden");
      if (id === "btnModImportSkin" || id === "btnModSoundCfgEnable") el.classList.add("mod-write-btn");
      modById.set(id, el);
    }
    const writeBtns = [modById.get("btnModImportSkin"), modById.get("btnModSoundCfgEnable")];
    modById.get("modCenterModal").querySelectorAll = (sel) => (sel === ".mod-write-btn" ? writeBtns : []);

    const rootEl = createDomElementStub("html", "");
    const bodyEl = createDomElementStub("body", "");
    const modCalls = [];
    let mockGameRunning = true;
    const intervals = [];
    const clearedIntervals = [];
    const modEnv = {
      console,
      Math,
      Date,
      Number,
      String,
      Boolean,
      Array,
      Object,
      Set,
      Map,
      JSON,
      setInterval: (fn, ms) => {
        const id = intervals.length + 1;
        intervals.push({ id, fn, ms });
        return id;
      },
      clearInterval: (id) => {
        clearedIntervals.push(id);
      },
      setTimeout,
      clearTimeout,
      confirm: () => true,
      fetch: async (url, opts) => {
        modCalls.push({ url, method: opts?.method || "GET", body: opts?.body || null });
        if (url === "/api/mods/status") {
          return {
            ok: true,
            status: 200,
            json: async () => ({ path: "D:\\WT", valid: true, client_version: "2.61.0.60", game_running: mockGameRunning }),
          };
        }
        if (url === "/api/mods/skins") {
          return { ok: true, status: 200, json: async () => ({ ok: true, game_running: mockGameRunning, skins: [] }) };
        }
        if (url === "/api/offline/overview") {
          return { ok: true, status: 200, json: async () => ({ data_wt_version: "2.61.0.60", client_version: "2.61.0.60", python_found: true, assets: [], refresh: { running: false, stage: "idle", progress_pct: 0, logs: [] } }) };
        }
        if (url === "/api/offline/refresh") {
          return { ok: true, status: 202, json: async () => ({ ok: true, status: { running: false, stage: "done", progress_pct: 100, logs: ["ok"] } }) };
        }
        return { ok: true, status: 200, json: async () => ({ ok: true }) };
      },
      document: {
        hidden: false,
        documentElement: rootEl,
        body: bodyEl,
        activeElement: null,
        getElementById: (id) => modById.get(id) || null,
        querySelector: () => null,
        querySelectorAll: () => [],
        addEventListener: () => {},
      },
    };
    modEnv.window = modEnv;
    modEnv.window.addEventListener = () => {};
    modEnv.globalThis = modEnv;
    const modCtx = vm.createContext(modEnv);
    const mcPath = path.join(jsDir, "mod_center.js");
    vm.runInContext(fs.readFileSync(mcPath, "utf8"), modCtx, { filename: mcPath });

    const mc = new modEnv.WTModCenterModal({ showToast: () => {} });
    // Overlay / Mobile isolation: open() must be blocked
    rootEl.classList.add("mode-overlay");
    mc.open();
    assert.strictEqual(mc.isOpen(), false, "ModCenterModal must not open in overlay mode");
    rootEl.classList.remove("mode-overlay");
    rootEl.classList.add("is-mobile");
    mc.open();
    assert.strictEqual(mc.isOpen(), false, "ModCenterModal must not open in mobile mode");
    rootEl.classList.remove("is-mobile");

    mc.open();
    assert.strictEqual(mc.isOpen(), true, "ModCenterModal must open on desktop");
    const statusTimer = intervals.find((it) => it.ms === 2000);
    assert(statusTimer, "ModCenterModal.open() must start 2000ms status polling timer");

    new Promise((r) => setTimeout(r, 20)).then(async () => {
      assert.strictEqual(mc.gameRunning, true);
      assert.strictEqual(modById.get("btnModImportSkin").disabled, true, "Write buttons must disable when game is running");

      // Simulate hidden tab -> polling tick must pause without issuing fetch
      const callsBeforeHidden = modCalls.length;
      modEnv.document.hidden = true;
      statusTimer.fn();
      assert.strictEqual(modCalls.length, callsBeforeHidden, "Status polling must pause when document.hidden is true");

      // Simulate visible tab & game closed -> polling tick unlocks write buttons automatically
      modEnv.document.hidden = false;
      mockGameRunning = false;
      statusTimer.fn();
      await new Promise((r) => setTimeout(r, 25));
      assert.strictEqual(mc.gameRunning, false, "Status polling must detect game exit automatically");
      assert.strictEqual(modById.get("btnModImportSkin").disabled, false, "Write buttons must unlock when game exits");

      mc.switchTab("offline");
      assert.strictEqual(modById.get("modTabOffline").classList.contains("hidden"), false);
      assert.strictEqual(modById.get("modTabSkins").classList.contains("hidden"), true);
      return mc.startOfflineRefresh();
    }).then(() => {
      assert(modCalls.some((c) => c.url === "/api/offline/refresh"), "startOfflineRefresh must POST /api/offline/refresh");
      mc.close();
      assert(clearedIntervals.includes(statusTimer.id), "ModCenterModal.close() must clear status polling timer");
    }).catch((err) => {
      console.error(err);
      process.exit(1);
    });
  }

  // 6. WTCcrpStabilizer: 3-state hysteresis (anti-flicker) & overshoot re-capture
  {
    const stab = new ovEnv.env.WTCcrpStabilizer();
    const baseBg = {
      enabled: true,
      valid: true,
      target_source: "manual",
      target_x: 0.5,
      target_y: 0.4,
      heading_error_deg: 0.2,
      lateral_zone: "green",
    };

    // Enter GREEN at 0.20s -> triggers drop cue once
    let r1 = stab.update({ ...baseBg, time_to_release_sec: 0.20 }, { pitch_deg: 0, climb_mps: 0 }, 1000);
    assert.strictEqual(r1.state, "GREEN");
    assert.strictEqual(r1.cueStage, "drop");

    // Bounce slightly to 0.25s then 0.15s -> must stay GREEN (upper hysteresis holds <= 0.38s), no duplicate drop cue
    let r2 = stab.update({ ...baseBg, time_to_release_sec: 0.25 }, { pitch_deg: 0.1, climb_mps: 0.2 }, 1125);
    assert.strictEqual(r2.state, "GREEN", "0.20s -> 0.25s must hold GREEN without flickering back to APPROACHING");
    assert.strictEqual(r2.cueStage, "", "Must not duplicate drop cue in same GREEN window");

    let r3 = stab.update({ ...baseBg, time_to_release_sec: 0.15 }, { pitch_deg: 0, climb_mps: 0 }, 1250);
    assert.strictEqual(r3.state, "GREEN");
    assert.strictEqual(r3.cueStage, "");

    // Overshoot past -0.28s -> OVERSHOOT
    let r4 = stab.update({ ...baseBg, time_to_release_sec: -0.32, active_pitch_maneuver: true }, { pitch_deg: -1, climb_mps: -2 }, 1375);
    assert.strictEqual(r4.state, "OVERSHOOT");

    // Dive maneuver pulls release back into +0.10s -> immediately re-captures GREEN and re-fires drop cue
    let r5 = stab.update({ ...baseBg, time_to_release_sec: 0.10, active_pitch_maneuver: true }, { pitch_deg: -12, climb_mps: -35 }, 1500);
    assert.strictEqual(r5.state, "GREEN", "Diving after overshoot must re-capture GREEN immediately");
    assert.strictEqual(r5.cueStage, "drop", "Re-captured GREEN must re-fire drop cue");

    // Pull back far (+0.90s) -> breaks lock back to APPROACHING and rearms m05/drop cues
    let r6 = stab.update({ ...baseBg, time_to_release_sec: 0.90, active_pitch_maneuver: true }, { pitch_deg: -20, climb_mps: -60 }, 1625);
    assert.strictEqual(r6.state, "APPROACHING", "Pulling back to +0.90s must exit GREEN to APPROACHING");
    stab.update({ ...baseBg, time_to_release_sec: 0.45 }, { pitch_deg: -20, climb_mps: -60 }, 1750);
    let r7 = stab.update({ ...baseBg, time_to_release_sec: 0.32 }, { pitch_deg: -20, climb_mps: -60 }, 1875);
    assert.strictEqual(r7.cueStage, "m05", "Rearmed countdown must play m05 when crossing 0.5s again");
  }
}

console.log("check_frontend_init: ALL CHECKS PASSED");
