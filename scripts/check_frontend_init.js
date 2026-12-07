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
  for (const tabId of ["modTabSkins", "modTabSights", "modTabSounds", "modTabGallery", "modTabOffline"]) {
    assert(indexHtml.includes(`id="${tabId}"`), `index.html must include #${tabId}`);
  }
  for (const extraId of ["modGlobalDropZone", "modGalleryFeed", "modGallerySourceBadges", "modGalleryExternalShortcuts"]) {
    assert(indexHtml.includes(`id="${extraId}"`), `index.html must include #${extraId}`);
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
      "modGlobalDropZone",
      "btnModAutoImportPick",
      "inputModAutoImportFile",
      "lblModAutoImportStatus",
      "modTabGallery",
      "btnModGalleryUseCurrent",
      "inputModGalleryVehicle",
      "modGalleryVehicleDropdown",
      "inputModGalleryQuery",
      "btnModGallerySearch",
      "modGalleryCategoryGroup",
      "chkModGallerySrcWtlive",
      "chkModGallerySrcWtliker",
      "chkModGallerySrcNexus",
      "modGalleryExternalShortcuts",
      "modGallerySourceBadges",
      "modGalleryFeed",
      "btnModGalleryLoadMore",
    ];
    for (const id of modIds) {
      const el = createDomElementStub(id.startsWith("input") || id.startsWith("chk") ? "input" : id.startsWith("btn") ? "button" : "div", id);
      if (id === "modCenterModal") el.classList.add("hidden");
      if (id.startsWith("chkModGallerySrc")) el.checked = true;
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
      FormData: class MockFormData {
        constructor() { this.fields = []; }
        append(k, v) { this.fields.push([k, v]); }
      },
      encodeURIComponent,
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
        if (url.startsWith("/api/mods/gallery/keywords")) {
          return { ok: true, status: 200, json: async () => ({ ok: true, keywords: { display_name: "F/A-18C", en_query: "F/A-18C", zh_query: "F/A-18C" } }) };
        }
        if (url.startsWith("/api/mods/gallery/search")) {
          if (url.includes("source=wtliker")) {
            await new Promise((r) => setTimeout(r, 8));
            return {
              ok: true,
              status: 200,
              json: async () => ({
                ok: true,
                result: { source: "wtliker", items: [{ id: "wtliker_1", source: "wtliker", title: "Fast WTLiker Skin", can_direct_install: false, page_url: "https://wtliker.com/resources/1/" }] },
              }),
            };
          }
          if (url.includes("source=wtlive")) {
            await new Promise((r) => setTimeout(r, 45));
            return {
              ok: true,
              status: 200,
              json: async () => ({
                ok: true,
                result: { source: "wtlive", items: [{ id: "wtlive_2", source: "wtlive", title: "Slow WTLive Skin", can_direct_install: true, page_url: "https://live.warthunder.com/post/2/" }] },
              }),
            };
          }
          if (url.includes("source=nexus")) {
            return { ok: true, status: 200, json: async () => ({ ok: false, result: { source: "nexus", items: [], error: "timeout" } }) };
          }
        }
        if (url === "/api/mods/gallery/installed") {
          return { ok: true, status: 200, json: async () => ({ ok: true, installed: {} }) };
        }
        if (url === "/api/mods/gallery/install") {
          return { ok: true, status: 202, json: async () => ({ ok: true, job: { job_id: "gal_test_1", stage: "queued" } }) };
        }
        if (url.startsWith("/api/mods/gallery/install/status")) {
          return {
            ok: true,
            status: 200,
            json: async () => ({
              ok: true,
              job: {
                job_id: "gal_test_1",
                stage: "done",
                progress_pct: 100,
                downloaded_bytes: 2048,
                total_bytes: 2048,
                done: true,
                message: "已安装至 UserSkins/demo",
                result: { category: "skin", name: "demo", stashed_only: false },
              },
            }),
          };
        }
        if (url === "/api/mods/import-auto") {
          return { ok: true, status: 200, json: async () => ({ ok: true, result: { category: "skin", name: "drop_demo", stashed_only: true, message: "已暂存至仓库" } }) };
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
        createElement: (tag) => createDomElementStub(tag, ""),
        addEventListener: () => {},
      },
    };
    modEnv.window = modEnv;
    modEnv.window.addEventListener = () => {};
    modEnv.globalThis = modEnv;
    const modCtx = vm.createContext(modEnv);
    const mcPath = path.join(jsDir, "mod_center.js");
    vm.runInContext(fs.readFileSync(mcPath, "utf8"), modCtx, { filename: mcPath });

    const mc = new modEnv.WTModCenterModal({ showToast: () => {}, getCurrentVehicle: () => "fa_18c_late" });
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

      mc.switchTab("gallery");
      assert.strictEqual(modById.get("modTabGallery").classList.contains("hidden"), false);
      // Fast WTLiker (8ms) must render before Slow WTLive (45ms), and Slow WTLive must append at end without shifting fast card
      await new Promise((r) => setTimeout(r, 25));
      const feedKidsMid = modById.get("modGalleryFeed").children;
      assert.strictEqual(feedKidsMid.length, 1, "Fast WTLiker card must appear immediately before slow WTLive finishes");
      assert.strictEqual(feedKidsMid[0].getAttribute("data-id"), "wtliker_1");
      assert(modById.get("modGallerySourceBadges").innerHTML.includes("失败 [重试]"), "Failed source must show retry badge");

      await new Promise((r) => setTimeout(r, 45));
      const feedKidsEnd = modById.get("modGalleryFeed").children;
      assert.strictEqual(feedKidsEnd.length, 2, "Slow WTLive card must append after fast card");
      assert.strictEqual(feedKidsEnd[0].getAttribute("data-id"), "wtliker_1", "Slow source must NOT displace fast source card");
      assert.strictEqual(feedKidsEnd[1].getAttribute("data-id"), "wtlive_2");

      // Gallery one-click install: button locks to 已安装 ✓, _syncWriteLockUI does not reset it, and skins auto-refresh
      {
        const wtliveCard = feedKidsEnd[1];
        const progEl = createDomElementStub("div", "");
        progEl.classList.add("mod-gallery-progress", "hidden");
        const progFill = createDomElementStub("div", "");
        progFill.classList.add("mod-gallery-progress-fill");
        const progText = createDomElementStub("div", "");
        progText.classList.add("mod-gallery-progress-text", "hidden");
        const installBtn = createDomElementStub("button", "");
        installBtn.classList.add("mod-gallery-install-btn");
        installBtn.textContent = "一键安装";
        wtliveCard.querySelector = (sel) => {
          if (sel === ".mod-gallery-progress") return progEl;
          if (sel === ".mod-gallery-progress-fill") return progFill;
          if (sel === ".mod-gallery-progress-text") return progText;
          if (sel === ".mod-gallery-install-btn") return installBtn;
          return null;
        };
        const origFeedQSA = modById.get("modGalleryFeed").querySelectorAll;
        modById.get("modGalleryFeed").querySelectorAll = (sel) =>
          sel === ".mod-gallery-install-btn" ? [installBtn] : origFeedQSA ? origFeedQSA(sel) : [];

        const skinsCallsBefore = modCalls.filter((c) => c.url === "/api/mods/skins").length;
        await mc._installGalleryItem(mc._galleryItemMap.get("wtlive_2"), wtliveCard, installBtn);
        const pollTimer = intervals.find((it) => it.ms === 350);
        assert(pollTimer, "Gallery install must start 350ms progress polling timer");
        await pollTimer.fn();
        await new Promise((r) => setTimeout(r, 10));

        assert.strictEqual(installBtn.textContent, "已安装 ✓", "Completed gallery install must show 已安装 ✓");
        assert.strictEqual(installBtn.disabled, true, "Completed gallery install button must stay disabled");
        assert.strictEqual(installBtn.dataset.installedState, "installed");
        assert.strictEqual(progEl.classList.contains("hidden"), true, "Progress bar must hide after completion");
        mc._syncWriteLockUI();
        assert.strictEqual(installBtn.textContent, "已安装 ✓", "_syncWriteLockUI must not overwrite 已安装 ✓");
        assert.strictEqual(installBtn.disabled, true, "_syncWriteLockUI must keep installed button disabled");
        const skinsCallsAfter = modCalls.filter((c) => c.url === "/api/mods/skins").length;
        assert(skinsCallsAfter > skinsCallsBefore, "Completed skin gallery install must auto-refresh /api/mods/skins");
      }

      // External site search keyword suffix & anti-duplication assertions
      const buildExtKw = modCtx.WTModCenterModal.buildExternalSearchKeyword;
      const buildExtUrl = modCtx.WTModCenterModal.buildExternalSearchURL;
      assert.strictEqual(buildExtKw("ZTZ99A", "skin"), "战争雷霆 ZTZ99A 涂装");
      assert.strictEqual(buildExtKw("ZTZ99A", "sight"), "战争雷霆 ZTZ99A 瞄具");
      assert.strictEqual(buildExtKw("ZTZ99A", "sound"), "战争雷霆 ZTZ99A 音效包");
      assert.strictEqual(buildExtKw("ZTZ99A 涂装", "skin"), "战争雷霆 ZTZ99A 涂装", "Must not duplicate 涂装 suffix");
      assert.strictEqual(buildExtKw("ZTZ99A 瞄具", "sight"), "战争雷霆 ZTZ99A 瞄具", "Must not duplicate 瞄具 suffix");
      assert.strictEqual(buildExtKw("ZTZ99A 音效包", "sound"), "战争雷霆 ZTZ99A 音效包", "Must not duplicate 音效包 suffix");
      assert.strictEqual(buildExtKw("ZTZ99A 音效", "sound"), "战争雷霆 ZTZ99A 音效", "Must not duplicate 音效 suffix");
      assert.strictEqual(buildExtKw("战争雷霆 ZTZ99A", "skin"), "战争雷霆 ZTZ99A 涂装", "Must not duplicate 战争雷霆 prefix");
      assert.strictEqual(buildExtKw("", "sound"), "战争雷霆 音效包");
      assert(buildExtUrl("bilibili", "ZTZ99A", "skin").includes(encodeURIComponent("战争雷霆 ZTZ99A 涂装")));
      assert(buildExtUrl("tieba", "ZTZ99A", "sight").includes(encodeURIComponent("战争雷霆 ZTZ99A 瞄具")));
      assert(buildExtUrl("xiaoheihe", "ZTZ99A", "sound").includes(encodeURIComponent("战争雷霆 ZTZ99A 音效包")));

      modById.get("inputModGalleryQuery").value = "ZTZ99A";
      mc.setGalleryCategory("sight");
      await mc.openExternalSiteSearch("bilibili");
      const extOpenCall = modCalls[modCalls.length - 1];
      assert(extOpenCall && extOpenCall.url === "/api/mods/open-external", "openExternalSiteSearch must POST /api/mods/open-external");

      // Readable error diagnostics + one-click fallback jump button
      mc._gallerySourceState.wtliker = {
        status: "error",
        count: 0,
        error: "WTLiker 站点要求登录后浏览/搜索，请点击直达官网在浏览器登录后查看",
        errorCode: "login_required",
        errorShort: "需登录查看",
        fallbackUrl: "https://wtliker.com/search/search?q=ZTZ99A&t=resource",
        hasMore: false,
      };
      mc._renderGalleryBadges();
      const diagHtml = modById.get("modGallerySourceBadges").innerHTML;
      assert(diagHtml.includes("需登录查看"), "Source badge must render readable short error label");
      assert(diagHtml.includes("data-open-fallback="), "Source diagnostics must render one-click fallback jump button");

      // Global dropzone drop triggers /api/mods/import-auto even when game is running
      modById.get("modGlobalDropZone").dispatchEvent({
        type: "drop",
        dataTransfer: { files: [{ name: "dropped_skin.7z" }] },
      });
      await new Promise((r) => setTimeout(r, 15));
      assert(modCalls.some((c) => c.url === "/api/mods/import-auto"), "Global dropzone must POST /api/mods/import-auto");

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

    // Enter 0.04s -> triggers drop cue once
    let r1 = stab.update({ ...baseBg, time_to_release_sec: 0.04 }, { pitch_deg: 0, climb_mps: 0 }, 1000);
    assert.strictEqual(r1.state, "GREEN");
    assert.strictEqual(r1.cueStage, "drop");

    // Bounce slightly to 0.25s then 0.15s -> must stay GREEN (upper hysteresis holds <= 0.38s), no duplicate drop cue
    let r2 = stab.update({ ...baseBg, time_to_release_sec: 0.25 }, { pitch_deg: 0.1, climb_mps: 0.2 }, 1125);
    assert.strictEqual(r2.state, "GREEN", "0.04s -> 0.25s must hold GREEN without flickering back to APPROACHING");
    assert.strictEqual(r2.cueStage, "", "Must not duplicate drop cue in same GREEN window");

    let r3 = stab.update({ ...baseBg, time_to_release_sec: 0.15 }, { pitch_deg: 0, climb_mps: 0 }, 1250);
    assert.strictEqual(r3.state, "GREEN");
    assert.strictEqual(r3.cueStage, "");

    // Overshoot past -0.28s -> OVERSHOOT
    let r4 = stab.update({ ...baseBg, time_to_release_sec: -0.32, active_pitch_maneuver: true }, { pitch_deg: -1, climb_mps: -2 }, 1375);
    assert.strictEqual(r4.state, "OVERSHOOT");

    // Dive maneuver pulls release back into +0.02s -> re-captures visual GREEN, but single-shot latch prevents duplicate drop sound
    let r5 = stab.update({ ...baseBg, time_to_release_sec: 0.02, active_pitch_maneuver: true }, { pitch_deg: -12, climb_mps: -35 }, 1500);
    assert.strictEqual(r5.state, "GREEN", "Diving after overshoot must re-capture GREEN immediately");
    assert.strictEqual(r5.cueStage, "", "Single-shot latch must not re-fire drop sound on small bounce");

    // Exit window > 4.2s resets latch, allowing fresh 4-beat countdown
    stab.update({ ...baseBg, time_to_release_sec: 4.60, active_pitch_maneuver: true }, { pitch_deg: 0, climb_mps: 0 }, 1625);
    let r6 = stab.update({ ...baseBg, time_to_release_sec: 2.80 }, { pitch_deg: 0, climb_mps: 0 }, 1750);
    assert.strictEqual(r6.cueStage, "c3", "Exiting >4.2s must reset latch and fire c3 at 2.8s");
    let r7 = stab.update({ ...baseBg, time_to_release_sec: 0.90 }, { pitch_deg: 0, climb_mps: 0 }, 1875);
    assert.strictEqual(r7.cueStage, "c1", "Countdown must fire c1 at 0.9s");
  }
}

// 7. Desktop Sidebar Slimming: 9-group hierarchy, DOM ID preservation, localStorage persistence & HUD/mobile isolation
{
  const fullHtml = fs.readFileSync(path.join(rootDir, "web", "index.html"), "utf8");
  const appJsSrc = fs.readFileSync(path.join(jsDir, "app.js"), "utf8");
  const styleCssSrc = fs.readFileSync(path.join(rootDir, "web", "css", "style.css"), "utf8");

  // 7a. Zero duplicate IDs across entire index.html
  const allIds = [...fullHtml.matchAll(/\bid="([^"]+)"/g)].map((m) => m[1]);
  const idCounts = new Map();
  for (const id of allIds) {
    idCounts.set(id, (idCounts.get(id) || 0) + 1);
  }
  const dupIds = [...idCounts.entries()].filter(([, cnt]) => cnt > 1).map(([id]) => id);
  assert.strictEqual(dupIds.length, 0, `Duplicate DOM IDs found in index.html: ${dupIds.join(", ")}`);

  // 7b. Extract <aside id="sidebar">...</aside> and verify all 168 legacy DOM IDs are preserved
  const sidebarMatch = fullHtml.match(/<aside id="sidebar"[\s\S]*?<\/aside>/);
  assert(sidebarMatch, "index.html must contain <aside id=\"sidebar\">");
  const sidebarHtml = sidebarMatch[0];
  const sidebarIds = new Set([...sidebarHtml.matchAll(/\bid="([^"]+)"/g)].map((m) => m[1]));
  const requiredLegacySidebarIds = [
    "sidebar", "sidebarBrandTitle", "brandAccentText", "pollRateBadge", "freshnessBadge",
    "btnOpenHelpGuide", "btnHideSidebar", "btnFullscreen", "btnResetView", "chkFollowPlayer",
    "btnClearWaypoint", "chkHeadingUp", "headingUpHint", "kimiFoldBox", "btnToggleKimiFold",
    "kimiFoldChevron", "kimiFoldStatusBadge", "kimiFoldBody", "themeSeg", "btnUploadCustomBg",
    "btnResetCustomBg", "inputCustomBg", "customBgList", "customBgControls", "rangeCustomBgOpacity",
    "lblCustomBgOpacity", "btnToggleCustomBgFit", "btnUploadCustomAudio", "btnResetCustomAudio",
    "inputCustomAudio", "customAudioList", "btnOpenHistory", "btnSettleMatch", "btnOpenAiHubSidebar",
    "aiHubStatusDot", "btnOpenModCenterSidebar", "modCenterStatusDot", "sidebarLanBox",
    "btnSidebarSwitchLan", "btnSidebarLanQr", "btnSidebarLanOthers", "btnSidebarRefreshLan",
    "btnSidebarCopyLan", "sidebarLanQrPanel", "sidebarLanQrTarget", "sidebarLanOthersList",
    "overlayControlCard", "overlayStatusBadge", "sidebarOverlayFullscreenHint",
    "btnToggleDesktopOverlay", "btnOpenOverlaySettings", "lblSidebarOverlayMonitorHint",
    "selSidebarOverlayMonitor", "btnSidebarAutoAlign", "btnSidebarTwoPointAlign",
    "chkSidebarHideMapBg", "chkSidebarSeeThroughAlign", "chkSidebarAutoRestoreAirBg",
    "sidebarOverlayAirRestoreHint", "rangeSidebarMapBgOpacity", "lblSidebarMapBgOpacity",
    "rangeSidebarTacticalOpacity", "lblSidebarTacticalOpacity", "chkSidebarDedupeNativeIcons",
    "btnOpenWebOverlay", "sidebarMatchState", "mapMetaInfo", "mapSelect", "btnBindCurrentMap",
    "btnToggleNewMap", "newMapForm", "inputNewMapName", "inputNewMapId", "btnConfirmNewMap",
    "btnCancelNewMap", "chkShowAllies", "chkShowEnemies", "chkShowCaps", "chkShowSpawns",
    "chkShowTrail", "chkShowFrontline", "strategyStatusBadge", "strategySeg", "airModeStatusBadge",
    "airModeSeg", "chkShowAirEnvelopes", "chkShowNotchGuides", "chkShowAirThreatBand",
    "chkShowCasCorridors", "chkBombingGuide", "chkFollowInGameMarker", "chkStructuralWarn",
    "selFlightPhysicsMode", "selPullupAlertMode", "rangePullupMargin", "lblPullupMargin",
    "sidebarBombBox", "lblSidebarBombModel", "btnSidebarConfigBombs", "sidebarBombChips",
    "lblSidebarBombSpec", "rangeBombLeadMs", "numBombLeadMs", "lblBombLeadMs", "selBombFuzeDelay",
    "selBombReleaseKey", "selBombSeriesKey", "rangeAirBandWidth", "lblAirBandWidth",
    "rangeAirBandOffset", "lblAirBandOffset", "btnResetAirBand", "btnOpenAirLoadoutModal",
    "airLoadoutCurrentBadge", "intelRosterCard", "intelAirAlertBadge", "intelCountBadge",
    "chkIntelTrackerEnabled", "btnIntelMockDemo", "intelMockBanner", "intelRosterList",
    "chkAllyLossAlert", "chkAllyLossSound", "btnAudioMuteAll", "rangeAllyAlertRadius",
    "lblAllyAlertRadius", "rangeWreckDangerRadius", "lblWreckDangerRadius", "dangerZoneModeSeg",
    "rangeAudioVolume", "lblAudioVolume", "chkDangerZoneSound", "chkFlightAlertSound",
    "chkBombingAudio", "chkVoiceAlert", "selAudioOutputMode", "selAudioLocalOverride",
    "lblAudioOutputStatus", "btnTestAudioLeft", "btnTestAudioCenter", "btnTestAudioRight",
    "btnTestAudioBack", "btnTestAudioFlight", "btnToggleNewLayer", "newLayerForm",
    "inputNewLayerName", "inputNewLayerColor", "btnConfirmNewLayer", "btnCancelNewLayer",
    "vectorLayersList", "pngLayersList", "btnToggleDrawMode", "btnCopyShareCode",
    "btnImportShareCode", "btnSaveDefaultPreset", "editorPanel", "editLayerSelect",
    "editLabelInput", "chkEditDashed", "btnEditorUndo", "btnEditorFinishLine",
    "btnEditorClearLayer", "layerElementsWrap", "layerElementsList", "btnSaveRoutes",
    "btnOpenHelpGuideCard", "btnOneClickWin", "btnAboutModal",
  ];
  for (const id of requiredLegacySidebarIds) {
    assert(sidebarIds.has(id), `Sidebar must preserve legacy DOM id #${id}`);
  }

  // 7c. Top fixed header remains outside .sidebar-scroll
  const headerIdx = sidebarHtml.indexOf('<div class="sidebar-header">');
  const scrollIdx = sidebarHtml.indexOf('<div class="sidebar-scroll">');
  assert(headerIdx > 0 && scrollIdx > headerIdx, ".sidebar-header must precede .sidebar-scroll");
  const headerBlock = sidebarHtml.slice(headerIdx, scrollIdx);
  for (const hid of ["sidebarBrandTitle", "pollRateBadge", "btnOpenHelpGuide", "btnHideSidebar"]) {
    assert(headerBlock.includes(`id="${hid}"`), `Fixed sidebar-header must contain #${hid}`);
  }

  // 7d. Verify exact 9-group order and default open/collapsed markup
  const expectedOrder = [
    "overlay",
    "view_replay",
    "battle_core",
    "air_assist",
    "alerts_audio",
    "layers_map_routes",
    "lan_connect",
    "extensions",
    "help_about",
  ];
  const groupOpenRegex = /<section[^>]*class="[^"]*\bsidebar-group\b([^"]*)"[^>]*data-group-id="([^"]+)"[^>]*data-default-open="(true|false)"/g;
  const foundGroups = [];
  let gm;
  while ((gm = groupOpenRegex.exec(sidebarHtml)) !== null) {
    foundGroups.push({ cls: gm[1], id: gm[2], defaultOpen: gm[3] === "true", index: gm.index });
  }
  assert.deepStrictEqual(
    foundGroups.map((g) => g.id),
    expectedOrder,
    "Sidebar groups must follow exact 9-group top-to-bottom order"
  );
  for (let i = 0; i < foundGroups.length; i++) {
    const g = foundGroups[i];
    const nextIdx = i + 1 < foundGroups.length ? foundGroups[i + 1].index : sidebarHtml.length;
    const chunk = sidebarHtml.slice(g.index, nextIdx);
    const shouldBeOpen = i < 3;
    assert.strictEqual(g.defaultOpen, shouldBeOpen, `Group ${g.id} data-default-open mismatch`);
    assert.strictEqual(g.cls.includes("is-collapsed"), !shouldBeOpen, `Group ${g.id} is-collapsed class mismatch`);
    assert(chunk.includes(`aria-expanded="${shouldBeOpen ? "true" : "false"}"`), `Group ${g.id} aria-expanded mismatch`);
    const hasHiddenBody = /<div class="sidebar-group-body hidden">/.test(chunk);
    assert.strictEqual(hasHiddenBody, !shouldBeOpen, `Group ${g.id} body hidden class mismatch`);
  }

  // 7e. Overlay card core buttons outside #overlayFineTuneFold, fine-tune controls inside it
  const fineTuneStart = sidebarHtml.indexOf('id="overlayFineTuneFold"');
  const viewReplayStart = sidebarHtml.indexOf('data-group-id="view_replay"');
  assert(fineTuneStart > 0 && viewReplayStart > fineTuneStart, "overlayFineTuneFold must be inside overlay group");
  const overlayCoreHtml = sidebarHtml.slice(foundGroups[0].index, fineTuneStart);
  const overlayFineHtml = sidebarHtml.slice(fineTuneStart, viewReplayStart);
  assert(overlayFineHtml.includes('data-default-open="false"'), "overlayFineTuneFold must default to closed");
  assert(overlayFineHtml.includes('<div class="sidebar-subfold-body hidden">'), "overlayFineTuneFold body must be hidden by default");
  for (const cid of ["btnToggleDesktopOverlay", "btnOpenOverlaySettings", "btnSidebarAutoAlign", "btnSidebarTwoPointAlign"]) {
    assert(overlayCoreHtml.includes(`id="${cid}"`), `Overlay core area must contain #${cid}`);
  }
  for (const fid of [
    "selSidebarOverlayMonitor", "chkSidebarHideMapBg", "chkSidebarSeeThroughAlign",
    "chkSidebarAutoRestoreAirBg", "rangeSidebarMapBgOpacity", "rangeSidebarTacticalOpacity",
    "chkSidebarDedupeNativeIcons", "btnOpenWebOverlay",
  ]) {
    assert(overlayFineHtml.includes(`id="${fid}"`), `Overlay fine-tune subfold must contain #${fid}`);
  }

  // 7f. Real initSidebarGroups click toggle + localStorage persistence test
  const beginTag = "// [SIDEBAR-GROUPS-BEGIN]";
  const endTag = "// [SIDEBAR-GROUPS-END]";
  const bIdx = appJsSrc.indexOf(beginTag);
  const eIdx = appJsSrc.indexOf(endTag);
  assert(bIdx > 0 && eIdx > bIdx, "app.js must contain [SIDEBAR-GROUPS-BEGIN]..[SIDEBAR-GROUPS-END]");
  const groupsSnippet = appJsSrc.slice(bIdx, eIdx + endTag.length);

  function buildGroupMockDom() {
    const store = new Map();
    const allContainers = [];
    function makeGroupNode(gid, defaultOpen, isSub) {
      const root = createDomElementStub(isSub ? "div" : "section", "");
      root.classList.add(isSub ? "sidebar-subfold" : "sidebar-group");
      if (!defaultOpen) root.classList.add("is-collapsed");
      root.setAttribute("data-group-id", gid);
      root.setAttribute("data-default-open", defaultOpen ? "true" : "false");

      const header = createDomElementStub("button", "");
      header.classList.add(isSub ? "sidebar-subfold-header" : "sidebar-group-header");
      header.setAttribute("aria-expanded", defaultOpen ? "true" : "false");

      const chev = createDomElementStub("span", "");
      chev.classList.add(isSub ? "sidebar-subfold-chevron" : "sidebar-group-chevron");
      chev.textContent = defaultOpen ? "▾" : "▸";
      header.appendChild(chev);

      const body = createDomElementStub("div", "");
      body.classList.add(isSub ? "sidebar-subfold-body" : "sidebar-group-body");
      if (!defaultOpen) body.classList.add("hidden");

      root.appendChild(header);
      root.appendChild(body);
      root.querySelector = (sel) => {
        if (sel === (isSub ? ".sidebar-subfold-header" : ".sidebar-group-header")) return header;
        if (sel === (isSub ? ".sidebar-subfold-body" : ".sidebar-group-body")) return body;
        if (sel === (isSub ? ".sidebar-subfold-chevron" : ".sidebar-group-chevron")) return chev;
        return null;
      };
      allContainers.push(root);
      return { root, header, body, chev };
    }

    const nodes = new Map();
    for (let i = 0; i < expectedOrder.length; i++) {
      nodes.set(expectedOrder[i], makeGroupNode(expectedOrder[i], i < 3, false));
    }
    const subNode = makeGroupNode("overlay_finetune", false, true);
    nodes.get("overlay").body.appendChild(subNode.root);
    nodes.set("overlay_finetune", subNode);

    const doc = {
      querySelectorAll: (sel) => {
        assert(sel.includes(".sidebar-group[data-group-id]") && sel.includes(".sidebar-subfold[data-group-id]"));
        return allContainers;
      },
    };
    const storage = {
      getItem: (k) => (store.has(k) ? store.get(k) : null),
      setItem: (k, v) => { store.set(k, String(v)); },
    };
    return { doc, storage, store, nodes };
  }

  const mock1 = buildGroupMockDom();
  const gCtx1 = vm.createContext({ console, JSON, Object, Array, Map, Boolean });
  vm.runInContext(`${groupsSnippet}\nthis.__initSidebarGroups = initSidebarGroups;`, gCtx1);
  const ctrl1 = gCtx1.__initSidebarGroups(mock1.doc, mock1.storage);

  assert.strictEqual(ctrl1.isOpen("overlay"), true);
  assert.strictEqual(ctrl1.isOpen("view_replay"), true);
  assert.strictEqual(ctrl1.isOpen("battle_core"), true);
  assert.strictEqual(ctrl1.isOpen("overlay_finetune"), false);
  assert.strictEqual(ctrl1.isOpen("air_assist"), false);
  assert.strictEqual(ctrl1.isOpen("help_about"), false);

  // Click to open subfold, collapse overlay, and open air_assist
  mock1.nodes.get("overlay_finetune").header.dispatchEvent({ type: "click" });
  mock1.nodes.get("overlay").header.dispatchEvent({ type: "click" });
  mock1.nodes.get("air_assist").header.dispatchEvent({ type: "click" });
  assert.strictEqual(ctrl1.isOpen("overlay_finetune"), true, "Subfold click must open overlay_finetune");
  assert.strictEqual(ctrl1.isOpen("overlay"), false, "Overlay click must collapse overlay without clobbering subfold");
  assert.strictEqual(ctrl1.isOpen("air_assist"), true, "air_assist click must open air_assist");

  const savedJson = JSON.parse(mock1.store.get("wt_sidebar_groups_v1"));
  assert.deepStrictEqual(savedJson, { overlay_finetune: true, overlay: false, air_assist: true });

  // Re-init on fresh DOM with persisted storage (simulates reload)
  const mock2 = buildGroupMockDom();
  mock2.store.set("wt_sidebar_groups_v1", JSON.stringify(savedJson));
  const ctrl2 = gCtx1.__initSidebarGroups(mock2.doc, mock2.storage);
  assert.strictEqual(ctrl2.isOpen("overlay"), false, "Persisted collapsed overlay must restore on reload");
  assert.strictEqual(ctrl2.isOpen("overlay_finetune"), true, "Persisted expanded subfold must restore on reload");
  assert.strictEqual(ctrl2.isOpen("air_assist"), true, "Persisted expanded air_assist must restore on reload");
  assert.strictEqual(ctrl2.isOpen("view_replay"), true, "Unmodified view_replay must keep default open");
  assert.strictEqual(ctrl2.isOpen("alerts_audio"), false, "Unmodified alerts_audio must keep default closed");

  // 7g. HUD / mobile isolation & v3.0 version verification
  assert(!fullHtml.includes("v2.1"), "index.html must replace all legacy v2.1 labels with v3.0");
  assert(fullHtml.includes("战雷战术面板 v3.0"), "index.html title must be updated to v3.0");
  assert(fullHtml.includes('id="flightHudBar"') && fullHtml.includes('id="compassBarWrap"') && fullHtml.includes('id="mobileQuickBar"'), "HUD and mobile containers must remain intact");
  assert(!appJsSrc.includes("v2.0 (Go 单文件版)") && appJsSrc.includes("v3.0 (Go 单文件版)"), "app.js must update aboutModalTitle to v3.0");
  assert(styleCssSrc.includes("html.mode-overlay #sidebar") && styleCssSrc.includes(".is-mobile #overlayControlCard") && styleCssSrc.includes(".is-mobile #btnOpenModCenterSidebar"), "style.css must preserve overlay HUD and mobile isolation rules");

  // 7h. Desktop sidebar scroll chain & anti-compression CSS rules + cache busting
  assert(fullHtml.includes('css/style.css?v=20261206s2'), "index.html must bump style.css cache version to 20261206s2");
  assert(/\.sidebar-scroll\s*\{[^}]*flex:\s*1\s+1\s+0;[^}]*min-height:\s*0;[^}]*overflow-y:\s*auto;/s.test(styleCssSrc), ".sidebar-scroll must enforce flex: 1 1 0; min-height: 0; overflow-y: auto");
  assert(/\.sidebar-scroll\s*>\s*\*\s*\{[^}]*flex:\s*0\s+0\s+auto;[^}]*flex-shrink:\s*0;/s.test(styleCssSrc), ".sidebar-scroll direct children must forbid flex shrinking");
  assert(/\.panel-card\.sidebar-group\s*\{[^}]*flex:\s*0\s+0\s+auto;[^}]*flex-shrink:\s*0;[^}]*height:\s*auto;[^}]*overflow:\s*visible;/s.test(styleCssSrc), ".panel-card.sidebar-group must keep height: auto and overflow: visible");
  assert(styleCssSrc.includes("html.mode-overlay #intelLogModal") && styleCssSrc.includes(".is-mobile #intelLogModal"), "style.css must hide #intelLogModal in overlay and mobile modes");

  // 7i. Clickable intel count badge + intelLogModal + WTIntelRoster interaction test
  assert(fullHtml.includes('id="intelLogModal"') && fullHtml.includes('id="intelLogList"'), "index.html must contain #intelLogModal and #intelLogList");
  assert(/id="intelCountBadge"[^>]*intel-count-trigger/.test(fullHtml), "#intelCountBadge must carry intel-count-trigger class");

  const runAsyncChecks = async () => {
    const rosterEnv = {
    console,
    Math,
    Date,
    Number,
    String,
    Boolean,
    Array,
    Object,
    JSON,
    setTimeout,
    clearTimeout,
    setInterval: () => 1,
    clearInterval: () => {},
    document: {
      documentElement: { classList: { contains: () => false } },
      body: { classList: { contains: () => false } },
      addEventListener: () => {},
    },
    fetch: async (url) => {
      assert.strictEqual(url, "/api/debug/intel_diag");
      return {
        ok: true,
        json: async () => ({
          rawDmgReceived: 158,
          parsedEvents: 42,
          anchoredKillsCount: 19,
          pendingEventsCount: 1,
          knownEnemiesCount: 8,
          knownFriendliesCount: 9,
          trackedAlliesCount: 10,
          disappearBufCount: 2,
          recentLogs: [
            {
              hud_id: 88,
              time_ms: Date.now(),
              raw_msg: "倔乡胡 (M7) -> M61 -> wczhendezhishila (四号坦克 H 型)",
              action: "kill",
              killer_name: "倔乡胡",
              killer_vehicle: "M7",
              weapon: "M61",
              victim_name: "wczhendezhishila",
              victim_vehicle: "四号坦克 H 型",
              faction_status: "enemy_kill_ally",
              coord_status: "anchored_high",
              coord_x: 0.42,
              coord_y: 0.63,
            },
          ],
        }),
      };
    },
  };
  rosterEnv.window = rosterEnv;
  const rosterCtx = vm.createContext(rosterEnv);
  vm.runInContext(fs.readFileSync(path.join(jsDir, "intel_roster.js"), "utf8"), rosterCtx, { filename: "intel_roster.js" });

  const countBadgeEl = createDomElementStub("span", "intelCountBadge");
  const logModalEl = createDomElementStub("div", "intelLogModal");
  logModalEl.classList.add("hidden");
  const logSummaryEl = createDomElementStub("div", "intelLogSummary");
  const logListEl = createDomElementStub("div", "intelLogList");
    const roster = new rosterCtx.WTIntelRoster({
      countBadgeEl,
      logModalEl,
      logSummaryEl,
      logListEl,
    });
    roster.update({ in_match: true, raw_dmg_received: 158, enemies: [] });
    assert(countBadgeEl.textContent.includes("158"), "intelCountBadge must show raw count");
    assert(countBadgeEl.className.includes("intel-count-trigger"), "_syncBadges must preserve intel-count-trigger class");

    countBadgeEl.dispatchEvent({ type: "click" });
    await new Promise((r) => setTimeout(r, 20));
    assert(!logModalEl.classList.contains("hidden"), "Clicking #intelCountBadge must open #intelLogModal");
    assert(logSummaryEl.innerHTML.includes("158") && logListEl.innerHTML.includes("倔乡胡") && logListEl.innerHTML.includes("四号坦克 H 型"), "Log modal must render fetched Chinese kill details");
  };

  // 7j. WTIntelLayer overlay edge-clamping render smoke check
  const layerEnv = { console, Math, Date, Number, String, Boolean, Array, Object };
  layerEnv.window = layerEnv;
  const layerCtx = vm.createContext(layerEnv);
  vm.runInContext(fs.readFileSync(path.join(jsDir, "intel_layer.js"), "utf8"), layerCtx, { filename: "intel_layer.js" });
  const stubCtx = makeCtxStub();
  layerCtx.WTIntelLayer.render(
    stubCtx,
    { x: 0, y: 0, w: 320, h: 320 },
    {
      enabled: true,
      overlayMode: true,
      viewportW: 320,
      viewportH: 320,
      wallNowMs: Date.now(),
      mapToScreen: (nx, ny, r) => ({ x: r.x + nx * r.w, y: r.y + ny * r.h }),
      withUpright: (c, x, y, fn) => fn(c, x, y),
      intelState: {
        enabled: true,
        enemies: [
          {
            id: "倔乡胡",
            isAlive: true,
            isAirUnit: false,
            currentVehicle: "M7",
            currentLifeKills: 1,
            killChain: [{ x: 0.02, y: 0.03, time_ms: Date.now(), confidence: "high", victimVehicle: "四号坦克 H 型" }],
          },
        ],
      },
    }
  );

  // 7k. 4K 150% DPI flush overlay sizing & diagnostic auto-align toast check
  {
    const hiDpiEnv = createOverlayControllerEnv("?mode=overlay&overlay_host=1");
    hiDpiEnv.env.innerWidth = 2560;
    hiDpiEnv.env.innerHeight = 1440;
    hiDpiEnv.env.devicePixelRatio = 1.5;
    const hiCanvasStub = makeCanvasStub(546, 546);
    hiCanvasStub.parentElement.clientWidth = 546;
    hiCanvasStub.parentElement.clientHeight = 546;
    const hiMap = new hiDpiEnv.env.TacticalCanvas(hiCanvasStub, {});
    hiMap.setOverlayMode(true, 0.88);
    hiMap.resize();
    assert.strictEqual(hiCanvasStub.width, 819, "4K 150% DPI canvas buffer width must round 546*1.5=819");
    assert.strictEqual(hiCanvasStub.height, 819, "4K 150% DPI canvas buffer height must round 546*1.5=819");
    const rect4K = hiMap._getMapRect();
    assert(Math.abs(rect4K.x) < 1e-6 && Math.abs(rect4K.y) < 1e-6, "Overlay map rect must sit flush at (0,0) with zero top-left padding");
    assert(Math.abs(rect4K.w - 546) < 1e-6 && Math.abs(rect4K.h - 546) < 1e-6, "Overlay map rect must fill 546x546 CSS stage");

    const toasts = [];
    hiDpiEnv.env.fetch = async (url) => {
      if (url === "/api/overlay/auto_align") {
        return {
          ok: false,
          status: 400,
          json: async () => ({
            ok: false,
            error: "未识别到清晰的游戏原生小地图",
            match: { monitor_width: 3840, monitor_height: 2160, monitor_scale: 1.5, score: 0.21, threshold: 0.30 },
          }),
        };
      }
      return { ok: true, status: 200, json: async () => ({ ok: true }) };
    };
    const hiCtrl = new hiDpiEnv.env.WTOverlayController({
      mapCanvas: hiMap,
      compassBar: null,
      achievementToast: null,
      showToast: (msg, isErr) => toasts.push({ msg, isErr }),
    });
    const clampedZero = hiCtrl._clampMinimapOffsets(0, 0, 546);
    assert.strictEqual(clampedZero.x, 0, "_clampMinimapOffsets must allow flush right=0px");
    assert.strictEqual(clampedZero.y, 0, "_clampMinimapOffsets must allow flush bottom=0px");

    runAsyncChecks()
      .then(() => hiCtrl.triggerAutoAlign())
      .then(async () => {
        const lastToast = toasts[toasts.length - 1];
        assert(lastToast && lastToast.isErr, "Failed auto-align must emit error toast");
        assert(lastToast.msg.includes("3840×2160@150%"), "Diagnostic toast must include target monitor resolution & DPI");
        assert(lastToast.msg.includes("两点框选贴合"), "Diagnostic toast must suggest two-point align fallback");

        // 7l. WTSpatialAudioEngine AB overheat silence & seq-based single-shot dedup
        const spoken = [];
        const audioEnv = {
          console,
          Math,
          Date,
          Number,
          String,
          Boolean,
          Array,
          Object,
          JSON,
          setTimeout,
          clearTimeout,
          setInterval: () => 1,
          clearInterval: () => {},
          localStorage: { getItem: () => null, setItem: () => {}, removeItem: () => {} },
          document: { visibilityState: "visible", addEventListener: () => {} },
          SpeechSynthesisUtterance: function (t) { this.text = t; },
          speechSynthesis: { cancel: () => {}, speak: (u) => spoken.push(u.text), getVoices: () => [] },
        };
        audioEnv.window = audioEnv;
        audioEnv.window.addEventListener = () => {};
        const audioCtx = vm.createContext(audioEnv);
        vm.runInContext(fs.readFileSync(path.join(jsDir, "spatial_audio.js"), "utf8"), audioCtx, { filename: "spatial_audio.js" });
        const fakeCtx = {
          state: "running",
          currentTime: 0,
          destination: {},
          createGain: () => ({ gain: { setValueAtTime: () => {}, exponentialRampToValueAtTime: () => {} }, connect: () => {} }),
          createOscillator: () => ({ type: "sine", frequency: { setValueAtTime: () => {}, exponentialRampToValueAtTime: () => {} }, connect: () => {}, start: () => {}, stop: () => {} }),
          createStereoPanner: () => ({ pan: { setValueAtTime: () => {} }, connect: () => {} }),
          createBiquadFilter: () => ({ type: "", frequency: { setValueAtTime: () => {} }, connect: () => {} }),
        };
        const audio = new audioCtx.WTSpatialAudioEngine({ clientRole: "overlay_host", getAudioCtx: () => fakeCtx });
        audio.applySettings({ flight_alert_sound: true, voice_alert_enabled: true });

        assert.strictEqual(audio.triggerFlightAlert("flight_overheat", { physics_mode_effective: "ab", engine_overheat: true, overheat_alert_seq: 1 }, false), false, "[AB] overheat must be silent");
        assert.strictEqual(audio.triggerFlightAlert("flight_overheat", { physics_mode_effective: "rb", engine_overheat: true, overheat_alert_seq: 1 }, false), true, "[RB] overheat seq=1 must fire once");
        assert.strictEqual(audio.triggerFlightAlert("flight_overheat", { physics_mode_effective: "rb", engine_overheat: true, overheat_alert_seq: 1 }, false), false, "[RB] overheat seq=1 must not repeat");
        assert.strictEqual(audio.triggerFlightAlert("flight_fuel", { fuel_low: true, fuel_low_tier: 1, fuel_alert_seq: 1 }, false), true, "fuel tier=1 seq=1 must fire once");
        assert.strictEqual(audio.triggerFlightAlert("flight_fuel", { fuel_low: true, fuel_low_tier: 1, fuel_alert_seq: 1 }, false), false, "fuel tier=1 seq=1 must not repeat");
        assert.strictEqual(audio.triggerFlightAlert("flight_fuel", { fuel_low: true, fuel_low_tier: 2, fuel_alert_seq: 2 }, false), true, "fuel tier=2 seq=2 must fire once");
        assert.deepStrictEqual(spoken, ["发动机过热", "油量偏低请返航", "油量紧急请立即返航"]);

        // 3b. Bombing 4-beat single-shot latch (3s -> 2s -> 1s -> 0s) with jitter immunity
        const playedTones = [];
        const origPlay = audio._playToneBurst.bind(audio);
        audio._playToneBurst = (tones, relDeg, force) => {
          playedTones.push(tones.map((t) => ({ freq: t.freq, duration: t.duration })));
          return origPlay(tones, relDeg, force);
        };
        const bombBgBase = {
          enabled: true,
          valid: true,
          target_source: "auto_base",
          target_x: 0.5,
          target_y: 0.3,
          heading_error_deg: 0.5,
          lateral_zone: "green",
        };
        for (const t of [3.2, 2.8, 1.9, 0.9, 0.5, 0.8, 0.4, 0.0, -0.1]) {
          audio.updateBombingCue({ ...bombBgBase, time_to_release_sec: t }, {}, null);
        }
        assert.strictEqual(playedTones.length, 4, `Expected exactly 4 latched beats (3->2->1->0), got ${playedTones.length}`);
        assert.strictEqual(playedTones[0][0].freq, 780, "Beat 3s must be 780Hz");
        assert.strictEqual(playedTones[1][0].freq, 980, "Beat 2s must be 980Hz");
        assert.strictEqual(playedTones[2][0].freq, 1220, "Beat 1s must be 1220Hz");
        assert.strictEqual(playedTones[3][0].freq, 1680, "Beat 0s must be 1680Hz long tone");
        assert(playedTones[3][0].duration >= 0.25, "Drop tone must be distinct long tone");

        // Exiting > 4.2s resets latch for next bombing run
        playedTones.length = 0;
        audio.updateBombingCue({ ...bombBgBase, time_to_release_sec: 4.5 }, {}, null);
        audio.updateBombingCue({ ...bombBgBase, time_to_release_sec: 2.7 }, {}, null);
        assert.strictEqual(playedTones.length, 1, "Exiting > 4.2s must reset latch for next run");
        assert.strictEqual(playedTones[0][0].freq, 780);

        // 3c. Replay track segmentation: UAV jump spike & segment_break never draw cross-map lines
        const segs = sandbox.WTTacticalEngine.buildReplayTrackSegments([
          { t_sec: 0, x: 0.20, y: 0.70, sub_mode: "ground" },
          { t_sec: 2, x: 0.22, y: 0.69, sub_mode: "ground" },
          { t_sec: 4, x: 0.86, y: 0.14, sub_mode: "ground" }, // isolated UAV spike bouncing back
          { t_sec: 6, x: 0.23, y: 0.68, sub_mode: "ground" },
          { t_sec: 12, x: 0.12, y: 0.88, sub_mode: "ground", segment_break: true },
          { t_sec: 14, x: 0.14, y: 0.86, sub_mode: "ground" },
        ]);
        assert.strictEqual(segs.length, 2, `Expected 2 disconnected segments, got ${segs.length}`);
        assert.strictEqual(segs[0].points.length, 3, "Isolated UAV spike must be stripped from segment 1");
        assert.strictEqual(segs[1].points.length, 2, "Respawn segment_break must start segment 2");

        // 4. Cropped minimap (>1.35x innerScale) coordinate mapping & zero top-left gap verification
        const cropCanvas = makeCanvasStub(547, 547);
        const tcCrop = new sandbox.TacticalCanvas(cropCanvas, {});
        tcCrop.setOverlayMode(true, 0.0);
        // Simulate 68% cropped sub-region: u0=0.02, v0=0.14, cropFrac=0.68 => innerScale=1.4706
        const cropScale = 1.0 / 0.68;
        const drawSz = 547 * cropScale;
        const wantOffX = -(547 / 2 - drawSz / 2 + 0.02 * drawSz);
        const wantOffY = -(547 / 2 - drawSz / 2 + 0.14 * drawSz);
        tcCrop.setOverlayAlignmentConfig({
          mapBgOpacity: 0.0,
          tacticalOpacity: 0.98,
          dedupeNativeIcons: true,
          isAirOverlayContext: false,
          mapInnerScale: cropScale,
          mapInnerOffsetX: wantOffX,
          mapInnerOffsetY: wantOffY,
        });
        const effGroundCrop = tcCrop.getEffectiveOverlayParams();
        assert(Math.abs(effGroundCrop.effectiveInnerScale - cropScale) < 1e-3, "Cropped ground innerScale (~1.4706) must not be clamped at 1.35");
        const topLeftPt = tcCrop.mapToScreen(0.02, 0.14);
        const botRightPt = tcCrop.mapToScreen(0.70, 0.82);
        assert(Math.abs(topLeftPt.x) < 0.5 && Math.abs(topLeftPt.y) < 0.5, `Cropped top-left (u0,v0) must map to (0,0), got (${topLeftPt.x}, ${topLeftPt.y})`);
        assert(Math.abs(botRightPt.x - 547) < 0.5 && Math.abs(botRightPt.y - 547) < 0.5, `Cropped bottom-right (u1,v1) must map to (547,547), got (${botRightPt.x}, ${botRightPt.y})`);
        for (const [nx, ny] of [[0.15, 0.28], [0.36, 0.48], [0.58, 0.66]]) {
          const sp = tcCrop.mapToScreen(nx, ny);
          const back = tcCrop.screenToMap(sp.x, sp.y);
          assert(Math.abs(back.x - nx) < 1e-6 && Math.abs(back.y - ny) < 1e-6, "Cropped mapToScreen/screenToMap round-trip mismatch");
        }
        tcCrop.setOverlayAlignmentConfig({ isAirOverlayContext: true });
        assert.strictEqual(tcCrop.getEffectiveOverlayParams().effectiveInnerScale, 1.0, "Air context must reset cropped innerScale to 1.0");
        tcCrop.setOverlayAlignmentConfig({ isAirOverlayContext: false });
        assert(Math.abs(tcCrop.getEffectiveOverlayParams().effectiveInnerScale - cropScale) < 1e-3, "Returning to ground must restore cropped innerScale");

        // 5. Milestone-4.2 checks: 35% small-scale crop (2.857x, -2000px), Air/Ground dock & auto-align, AirFollowController, WTLiker default unchecked
        tcCrop.setOverlayAlignmentConfig({
          mapBgOpacity: 0.0,
          tacticalOpacity: 0.98,
          dedupeNativeIcons: true,
          isAirOverlayContext: false,
          mapInnerScale: 2.8571,
          mapInnerOffsetX: -2000,
          mapInnerOffsetY: -1950,
        });
        const eff35 = tcCrop.getEffectiveOverlayParams();
        assert(Math.abs(eff35.effectiveInnerScale - 2.8571) < 1e-3, "35% crop innerScale 2.8571 must not be clamped at 2.5");
        assert.strictEqual(eff35.effectiveInnerOffsetX, -2000, "innerOffsetX -2000 must not be clamped at -1600");
        const sp35 = tcCrop.mapToScreen(0.35, 0.45);
        const back35 = tcCrop.screenToMap(sp35.x, sp35.y);
        assert(Math.abs(back35.x - 0.35) < 1e-6 && Math.abs(back35.y - 0.45) < 1e-6, "2.8571x mapToScreen/screenToMap round-trip mismatch");

        // 5b. Ground <-> Air auto-dock (top-right in air, bottom-right in ground) + air auto-align not blocked
        const dockCalls = [];
        const dockEnv = createOverlayControllerEnv("?mode=overlay&overlay_host=1");
        dockEnv.env.fetch = async (url, opts) => {
          const body = opts && opts.body ? JSON.parse(opts.body) : null;
          dockCalls.push({ url, body });
          if (url === "/api/overlay/action" && body && body.action === "set_dock_mode") {
            const isAir = body.mode === "air";
            return {
              ok: true,
              status: 200,
              json: async () => ({
                ok: true,
                overlay: {
                  running: true,
                  visible: true,
                  interactive: false,
                  config: {
                    active_dock_mode: body.mode,
                    minimap_anchor: isAir ? "top-right" : "bottom-right",
                    auto_dock_by_mode: true,
                    minimap_size: isAir ? 360 : 480,
                    minimap_offset_x: 18,
                    minimap_offset_y: isAir ? 24 : 18,
                  },
                },
              }),
            };
          }
          if (url === "/api/overlay/auto_align") {
            return {
              ok: true,
              status: 200,
              json: async () => ({
                ok: true,
                match: { score: 0.52, elapsed_ms: 88, monitor_scale: 1.5, minimap_size: 400, anchor: "top-right" },
                overlay: {
                  running: true,
                  visible: true,
                  config: { active_dock_mode: "air", minimap_anchor: "top-right", minimap_size: 400, minimap_offset_x: 16, minimap_offset_y: 20 },
                },
              }),
            };
          }
          return { ok: true, status: 200, json: async () => ({ ok: true }) };
        };
        const dockMap = new dockEnv.env.TacticalCanvas(makeCanvasStub(320, 320), {});
        const dockCtrl = new dockEnv.env.WTOverlayController({
          mapCanvas: dockMap,
          compassBar: null,
          achievementToast: null,
          showToast: () => {},
        });
        dockCtrl.onOverlaySnapshot({
          running: true,
          visible: true,
          config: { active_dock_mode: "ground", minimap_anchor: "bottom-right", auto_dock_by_mode: true, minimap_size: 480, minimap_offset_x: 18, minimap_offset_y: 18 },
        });
        assert.strictEqual(dockEnv.rootEl.classList.contains("overlay-dock-top-right"), false);
        dockCtrl.setAirFilterMode("on");
        await new Promise((r) => setTimeout(r, 15));
        assert(dockCalls.some((c) => c.url === "/api/overlay/action" && c.body.action === "set_dock_mode" && c.body.mode === "air"), "Switching to air must post set_dock_mode=air");
        assert.strictEqual(dockEnv.rootEl.classList.contains("overlay-dock-top-right"), true, "Air mode must apply overlay-dock-top-right");
        await dockCtrl.triggerAutoAlign();
        assert(dockCalls.some((c) => c.url === "/api/overlay/auto_align" && c.body.dock_mode === "air"), "Air mode triggerAutoAlign must send dock_mode=air");
        dockCtrl.setAirFilterMode("off");
        await new Promise((r) => setTimeout(r, 15));
        assert.strictEqual(dockEnv.rootEl.classList.contains("overlay-dock-top-right"), false, "Returning to ground must remove overlay-dock-top-right");

        // 5c. AirFollowController state machine (always disable follow when entering/returning to ground)
        {
          let curFollow = false;
          const syncHistory = [];
          let groundRestoredCount = 0;
          const storeMap = new Map([["wt_ground_saved_follow_v1", "true"]]);
          const afCtrl = new dockEnv.env.WTOverlayController.AirFollowController({
            storage: {
              getItem: (k) => (storeMap.has(k) ? storeMap.get(k) : null),
              setItem: (k, v) => storeMap.set(k, String(v)),
              removeItem: (k) => storeMap.delete(k),
            },
            getFollow: () => curFollow,
            setFollowAndSync: (v) => {
              curFollow = Boolean(v);
              syncHistory.push(curFollow);
            },
            restoreGroundView: () => {
              groundRestoredCount++;
            },
          });
          assert.strictEqual(storeMap.has("wt_ground_saved_follow_v1"), false, "Legacy saved ground follow key must be cleared");
          afCtrl.onModeTransition(true);
          assert.strictEqual(curFollow, true, "Entering air mode must auto-enable follow player");
          // User manually unchecks follow inside air mode -> must NOT bounce back on subsequent air ticks
          curFollow = false;
          afCtrl.onUserManualFollowChange(false);
          afCtrl.onModeTransition(true);
          assert.strictEqual(curFollow, false, "Manual uncheck inside air mode must not bounce back");
          // Returning to ground -> unconditionally disables follow and calls restoreGroundView
          afCtrl.onModeTransition(false);
          assert.strictEqual(curFollow, false, "Returning to ground must disable follow player");
          assert.strictEqual(groundRestoredCount, 1, "Returning to ground must trigger restoreGroundView");
          // Even if follow was true before air -> ground, returning to ground MUST force it off
          curFollow = true;
          afCtrl.onModeTransition(true);
          assert.strictEqual(curFollow, true);
          afCtrl.onModeTransition(false);
          assert.strictEqual(curFollow, false, "Returning to ground must force follow=false even if previously true");
          // Entering ground match with follow=true -> forces off once per match, then allows manual toggle
          curFollow = true;
          afCtrl.onModeTransition(false, { inMatch: true, matchId: "m_ground_1" });
          assert.strictEqual(curFollow, false, "Entering ground match must force follow=false");
          curFollow = true; // user manually enables on main panel during steady ground match
          afCtrl.onModeTransition(false, { inMatch: true, matchId: "m_ground_1" });
          assert.strictEqual(curFollow, true, "Steady ground match ticks must not override manual follow");
          // Manual switch to ground mode -> forces off
          afCtrl.enforceGroundOff("manual_mode_switch");
          assert.strictEqual(curFollow, false, "Manual switch to ground mode must force follow=false");
        }

        // 5d. WTLiker default unchecked & deprecated badge in index.html
        assert(/<input[^>]*id="chkModGallerySrcWtliker"[^>]*>/.test(fullHtml), "index.html must contain chkModGallerySrcWtliker");
        assert(!/<input[^>]*id="chkModGallerySrcWtliker"[^>]*checked/.test(fullHtml), "WTLiker checkbox must NOT be checked by default");
        assert(fullHtml.includes("WTLiker（已停运）"), "WTLiker label must indicate 已停运");

        // 6. Ground Mode Self-Vehicle Range Rings ("陆战自车测距环")
        {
          // Verify sidebar controls exist in index.html
          assert(fullHtml.includes('id="chkShowGroundRangeRings"'), "index.html must include chkShowGroundRangeRings");
          assert(fullHtml.includes('id="numGroundRangeRing1"'), "index.html must include numGroundRangeRing1");
          assert(fullHtml.includes('id="numGroundRangeRing2"'), "index.html must include numGroundRangeRing2");
          assert(fullHtml.includes('id="numGroundRangeRing3"'), "index.html must include numGroundRangeRing3");
          assert(fullHtml.includes('id="btnResetGroundRangeRings"'), "index.html must include btnResetGroundRangeRings");

          const ringCanvas = makeCanvasStub(800, 800);
          const ringCalls = { ellipse: 0, strokeText: 0 };
          const ringCtx = ringCanvas.getContext("2d");
          const origEllipse = ringCtx.ellipse;
          const origStrokeText = ringCtx.strokeText;
          ringCtx.ellipse = (...args) => {
            ringCalls.ellipse++;
            return origEllipse(...args);
          };
          ringCtx.strokeText = (...args) => {
            ringCalls.strokeText++;
            return origStrokeText(...args);
          };

          const tcRing = new sandbox.TacticalCanvas(ringCanvas, {});
          const baseGroundLive = {
            status: "active",
            in_match: true,
            match_id: "m_ring_1",
            lifecycle: { sub_mode: "ground", match_id: "m_ring_1", player_life_state: "alive" },
            map_info: { valid: true, map_min: [-2000, -2000], map_max: [2000, 2000], grid_steps: [400, 400] },
            telemetry: { valid: true, army: "tank", vehicle_type: "us_m1a2_abrams" },
            objects: [
              { role: "player", type: "ground_model", icon: "Player", x: 0.5, y: 0.5, dx: 0, dy: -1 },
              { role: "capture_zone", x: 0.5, y: 0.3 },
            ],
          };
          tcRing.updateLiveState(baseGroundLive);
          tcRing.zoom = 1.0;

          // 6a. Main panel world-scale conversion (worldSpanM = 4000)
          let rings = tcRing.computeGroundRangeRings();
          assert.strictEqual(rings.length, 3, "Default ground range rings must produce 3 rings");
          assert.deepStrictEqual(Array.from(rings.map((r) => r.meters)), [300, 600, 1000]);
          assert.deepStrictEqual(Array.from(rings.map((r) => r.label)), ["300m", "600m", "1km"]);
          for (const ring of rings) {
            const expectedNorm = ring.meters / 4000;
            assert(Math.abs(ring.rNormX - expectedNorm) < 1e-9, "rNormX must equal meters / worldSpanM");
            const p0 = tcRing.mapToScreen(0.5, 0.5);
            const p1 = tcRing.mapToScreen(0.5 + ring.rNormX, 0.5);
            assert(Math.abs(ring.rx - (p1.x - p0.x)) < 1e-6, "rx must match mapToScreen world-scale projection");
          }

          // Zoom scales rx proportionally
          const rx1 = rings[0].rx;
          tcRing.zoom = 2.0;
          const ringsZoomed = tcRing.computeGroundRangeRings();
          assert(Math.abs(ringsZoomed[0].rx - rx1 * 2.0) < 1e-6, "Zoom 2.0x must double pixel radius rx");

          // 6b. Overlay cropped minimap (innerScale != 1.0)
          tcRing.zoom = 1.0;
          tcRing.setOverlayMode(true, 0.0);
          tcRing.setOverlayAlignmentConfig({
            mapBgOpacity: 0.0,
            tacticalOpacity: 0.98,
            dedupeNativeIcons: true,
            isAirOverlayContext: false,
            mapInnerScale: 1.0,
            mapInnerOffsetX: 0,
            mapInnerOffsetY: 0,
          });
          const baseOvRings = tcRing.computeGroundRangeRings();
          const cropInnerScale = 1.4706;
          tcRing.setOverlayAlignmentConfig({
            mapBgOpacity: 0.0,
            tacticalOpacity: 0.98,
            dedupeNativeIcons: true,
            isAirOverlayContext: false,
            mapInnerScale: cropInnerScale,
            mapInnerOffsetX: -120,
            mapInnerOffsetY: -90,
          });
          const cropRings = tcRing.computeGroundRangeRings();
          assert.strictEqual(cropRings.length, 3, "Overlay cropped ground mode must render 3 rings");
          for (let i = 0; i < cropRings.length; i++) {
            const p0 = tcRing.mapToScreen(0.5, 0.5);
            const p1 = tcRing.mapToScreen(0.5 + cropRings[i].rNormX, 0.5);
            assert(Math.abs(cropRings[i].rx - (p1.x - p0.x)) < 1e-6, "Overlay cropped rx must match mapToScreen projection");
            assert(Math.abs(cropRings[i].rx - baseOvRings[i].rx * cropInnerScale) < 1e-2, "Overlay cropped rx must scale by innerScale");
          }
          tcRing.setOverlayMode(false, 1.0);

          // 6c. 0 hides single ring & [0,0,0] hides all
          tcRing.setGroundRangeRings([300, 0, 1000]);
          const twoRings = tcRing.computeGroundRangeRings();
          assert.deepStrictEqual(Array.from(twoRings.map((r) => r.meters)), [300, 1000], "0 must hide single ring");
          tcRing.setGroundRangeRings([0, 0, 0]);
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 0, "[0,0,0] must hide all rings");
          tcRing.setGroundRangeRings([300, 600, 1000]);

          // 6d. Small ring (< 6px) suppresses label automatically
          const smallCanvas = makeCanvasStub(300, 300);
          const tcSmall = new sandbox.TacticalCanvas(smallCanvas, {});
          tcSmall.setGroundRangeRings([50, 600, 1000]);
          tcSmall.updateLiveState({
            ...baseGroundLive,
            map_info: { valid: true, map_min: [-8000, -8000], map_max: [8000, 8000], grid_steps: [1600, 1600] },
          });
          tcSmall.zoom = 1.0;
          const smallRings = tcSmall.computeGroundRangeRings();
          const r50 = smallRings.find((r) => r.meters === 50);
          if (r50) {
            assert.strictEqual(r50.showLabel, false, "Ring < 6px must suppress label");
          }

          // 6e. Auto-hide in air, heli, recon UAV, dead/spectating, and manual toggle off
          tcRing.updateLiveState({
            ...baseGroundLive,
            lifecycle: { sub_mode: "air", match_id: "m_ring_1", player_life_state: "alive" },
            telemetry: { valid: true, army: "air", vehicle_type: "f_16c" },
            objects: [{ role: "player", type: "aircraft", icon: "Fighter", x: 0.5, y: 0.5 }],
          });
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 0, "Air mode must hide ground range rings");

          tcRing.updateLiveState({
            ...baseGroundLive,
            lifecycle: { sub_mode: "heli", match_id: "m_ring_1", player_life_state: "alive" },
            telemetry: { valid: true, army: "helicopter", vehicle_type: "ah_64d" },
            objects: [{ role: "player", type: "helicopter", icon: "Helicopter", x: 0.5, y: 0.5 }],
          });
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 0, "Heli mode must hide ground range rings");

          tcRing.updateLiveState({
            ...baseGroundLive,
            lifecycle: { sub_mode: "ground", match_id: "m_ring_1", player_life_state: "alive", is_uav: true, is_recon_uav: true },
            telemetry: { valid: true, army: "tank", is_uav: true, is_recon_uav: true, vehicle_type: "uav_recon" },
          });
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 0, "Recon UAV must hide ground range rings");

          tcRing.updateLiveState({
            ...baseGroundLive,
            lifecycle: { sub_mode: "ground", match_id: "m_ring_1", player_life_state: "dead" },
            telemetry: { valid: false, army: "tank", vehicle_type: "us_m1a2_abrams" },
          });
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 0, "Dead/spectating state must hide ground range rings");

          tcRing.updateLiveState({
            ...baseGroundLive,
            lifecycle: { sub_mode: "ground", match_id: "m_ring_1", player_life_state: "waiting_spawn" },
          });
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 0, "Waiting spawn must hide ground range rings");

          // Restore alive ground tank and verify _render draws ellipses & labels
          tcRing.updateLiveState(baseGroundLive);
          tcRing.setShowGroundRangeRings(false);
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 0, "Manual toggle off must hide ground range rings");
          tcRing.setShowGroundRangeRings(true);
          assert.strictEqual(tcRing.computeGroundRangeRings().length, 3, "Restored alive ground tank must compute 3 rings");
          ringCalls.ellipse = 0;
          ringCalls.strokeText = 0;
          tcRing._render(1200);
          assert(ringCalls.ellipse >= 3, `Expected _render to draw >=3 ellipses for ground range rings, got ${ringCalls.ellipse}`);
          assert(ringCalls.strokeText >= 3, `Expected _render to draw >=3 labels for ground range rings, got ${ringCalls.strokeText}`);

          // 6f. Ground range rings custom colors & alpha sync + reset
          assert(fullHtml.includes('id="colorGroundRangeRing1"'), "index.html must include colorGroundRangeRing1");
          assert(fullHtml.includes('id="colorGroundRangeRing2"'), "index.html must include colorGroundRangeRing2");
          assert(fullHtml.includes('id="colorGroundRangeRing3"'), "index.html must include colorGroundRangeRing3");
          assert(fullHtml.includes('id="rangeGroundRangeRingAlpha"'), "index.html must include rangeGroundRangeRingAlpha");
          assert(fullHtml.includes('id="lblGroundRangeRingAlpha"'), "index.html must include lblGroundRangeRingAlpha");

          tcRing.setGroundRangeRingColors(["#00ff00", "#ff5500", "#123456"]);
          tcRing.setGroundRangeRingAlpha(0.9);
          const customCfg = tcRing.getGroundRangeRingsConfig();
          assert.deepStrictEqual(Array.from(customCfg.colors), ["#00ff00", "#ff5500", "#123456"]);
          assert.strictEqual(customCfg.alpha, 0.9);
          const customRings = tcRing.computeGroundRangeRings();
          assert.strictEqual(customRings[0].style.stroke, "rgba(0, 255, 0, 0.9)");
          assert.strictEqual(customRings[1].style.stroke, "rgba(255, 85, 0, 0.9)");
          assert.strictEqual(customRings[2].style.stroke, "rgba(18, 52, 86, 0.9)");
          tcRing.setGroundRangeRingAlpha(0.01);
          assert.strictEqual(tcRing.getGroundRangeRingsConfig().alpha, 0.15, "Alpha must clamp to >= 0.15");
        }

        // 7. Far-range off-axis Ground CAS Bombing HUD immediate persistent display
        {
          vm.runInContext(fs.readFileSync(path.join(jsDir, "flight_hud.js"), "utf8"), vm.createContext(hiDpiEnv.env), { filename: "flight_hud.js" });
          const hudCasEl = hiDpiEnv.env.document.createElement("div");
          const hudCas = new hiDpiEnv.env.WTFlightHud(hudCasEl);
          hudCas.update(
            {
              status: "active",
              in_match: true,
              lifecycle: { sub_mode: "air" },
              telemetry: { valid: true, vehicle_type: "fa_18c_late", ias_kmh: 920, altitude_m: 3000 },
              bombing_guidance: {
                enabled: true,
                valid: true,
                bomb_id: "us_500lb_mk_82_ldgp",
                bomb_short_tag: "Mk82",
                target_source: "manual",
                target_name: "轰炸目标·手动标点",
                target_x: 0.5,
                target_y: 0.5,
                dist_to_target_m: 9000,
                drop_range_m: 4800,
                release_range_m: 4800,
                dist_to_release_m: 4200,
                heading_error_deg: -110.0,
                lateral_err_m: 8457,
                lateral_zone: "red",
                elev_source: "terrain_3c",
                target_elev_m: 45,
              },
            },
            { isCasMode: true }
          );
          assert(hudCasEl.innerHTML.includes("fhud-bomb-cdi"), "Far-range off-axis CAS target must immediately render CDI");
          assert(hudCasEl.innerHTML.includes("转向对准"), "Large off-axis CAS target must show 转向对准 prompt");
          assert(!hudCasEl.innerHTML.includes("已超投弹圈"), "Far-range off-axis CAS target must not show 已超投弹圈");
        }

        // 8. app.js ReferenceError regression guard (no latestLiveState, uses state.latestLive)
        {
          assert(!appJsSrc.includes("latestLiveState"), "app.js must not reference undefined latestLiveState");
          assert(appJsSrc.includes("const liveTel = state.latestLive && state.latestLive.telemetry;"), "app.js getCurrentVehicle must read state.latestLive.telemetry");
        }

        // 9. Hotfix assertions: ground align disables follow, transparent ground overlay blocks follow drift, and ground CAS auto-hides minimap
        {
          // 9a. Ground auto_align & two_point_align disable follow_player
          const alignCalls = [];
          const alignEnv = createOverlayControllerEnv("?mode=overlay&overlay_host=1");
          alignEnv.env.fetch = async (url, opts) => {
            const body = opts && opts.body ? JSON.parse(opts.body) : null;
            alignCalls.push({ url, body });
            if (url === "/api/overlay/auto_align") {
              return {
                ok: true,
                status: 200,
                json: async () => ({
                  ok: true,
                  match: { score: 0.81, elapsed_ms: 42, monitor_scale: 1.0, minimap_size: 320, anchor: "bottom-right" },
                  overlay: {
                    running: true,
                    visible: true,
                    config: { active_dock_mode: "ground", minimap_anchor: "bottom-right", minimap_size: 320 },
                  },
                }),
              };
            }
            return { ok: true, status: 200, json: async () => ({ ok: true }) };
          };
          const alignMap = new alignEnv.env.TacticalCanvas(makeCanvasStub(320, 320), {});
          alignMap.setFollowPlayer(true);
          let alignDisabledCount = 0;
          const alignCtrl = new alignEnv.env.WTOverlayController({
            mapCanvas: alignMap,
            compassBar: null,
            achievementToast: null,
            showToast: () => {},
            onGroundAlignComplete: () => {
              alignDisabledCount++;
              alignMap.setFollowPlayer(false);
            },
          });
          alignCtrl.onOverlaySnapshot({
            running: true,
            visible: true,
            config: { active_dock_mode: "ground", minimap_anchor: "bottom-right", minimap_size: 320 },
          });
          await alignCtrl.triggerAutoAlign();
          assert.strictEqual(alignDisabledCount, 1, "Ground auto_align must trigger onGroundAlignComplete");
          assert.strictEqual(alignMap.followPlayer, false, "Ground auto_align must disable followPlayer");

          // Two-point align in ground mode also disables follow
          alignMap.setFollowPlayer(true);
          alignCtrl._enterTwoPointAlignMode();
          const twoPtLayer = alignEnv.byId.get("overlayTwoPointLayer");
          twoPtLayer.dispatchEvent({ type: "mousedown", button: 0, clientX: 100, clientY: 100 });
          twoPtLayer.dispatchEvent({ type: "mousedown", button: 0, clientX: 300, clientY: 300 });
          await new Promise((r) => setTimeout(r, 15));
          assert.strictEqual(alignDisabledCount, 2, "Ground two-point align must trigger onGroundAlignComplete");
          assert.strictEqual(alignMap.followPlayer, false, "Ground two-point align must disable followPlayer");
          const tpCfg = alignCalls.find((c) => c.url === "/api/overlay/config" && c.body && c.body.minimap_follow_player === false);
          assert(tpCfg, "Ground two-point align must persist minimap_follow_player=false");

          // 9b. Ground transparent overlay render guard blocks followPlayer pan override
          const guardCanvas = new sandbox.TacticalCanvas(makeCanvasStub(400, 400), {});
          guardCanvas.setOverlayMode(true, 0.0);
          guardCanvas.setOverlayAlignmentConfig({
            mapBgOpacity: 0.0,
            isAirOverlayContext: false,
            mapInnerScale: 1.5,
            mapInnerOffsetX: -100,
            mapInnerOffsetY: -80,
          });
          guardCanvas.updateLiveState({
            status: "active",
            in_match: true,
            match_id: "m_guard_1",
            lifecycle: { sub_mode: "ground", match_id: "m_guard_1" },
            objects: [{ role: "player", type: "ground_model", icon: "Player", x: 0.85, y: 0.15 }],
          });
          const expectedPt = guardCanvas.mapToScreen(0.5, 0.5);
          guardCanvas.setFollowPlayer(true); // Force follow on while in transparent ground overlay
          const guardedPt = guardCanvas.mapToScreen(0.5, 0.5);
          assert(
            Math.abs(guardedPt.x - expectedPt.x) < 1e-6 && Math.abs(guardedPt.y - expectedPt.y) < 1e-6,
            "Transparent ground overlay must ignore followPlayer pan override"
          );
          // Main panel (overlayMode=false) still allows followPlayer
          guardCanvas.setOverlayMode(false, 1.0);
          guardCanvas.zoom = 2.0;
          guardCanvas.updateLiveState({
            status: "active",
            in_match: true,
            match_id: "m_guard_1",
            lifecycle: { sub_mode: "ground", match_id: "m_guard_1" },
            objects: [{ role: "player", type: "ground_model", icon: "Player", x: 0.65, y: 0.35 }],
          });
          const mainPanelPt = guardCanvas.mapToScreen(0.65, 0.35);
          assert(Math.abs(mainPanelPt.x - 200) < 1e-3 && Math.abs(mainPanelPt.y - 200) < 1e-3, "Main panel must still follow player");
          // Pure air overlay with restored bg allows followPlayer
          guardCanvas.setOverlayMode(true, 0.85);
          guardCanvas.setOverlayAlignmentConfig({ mapBgOpacity: 0.0, autoRestoreBgInAir: true, isAirOverlayContext: true });
          guardCanvas.zoom = 2.0;
          const airOverlayPt = guardCanvas.mapToScreen(0.65, 0.35);
          assert(Math.abs(airOverlayPt.x - 200) < 1e-3 && Math.abs(airOverlayPt.y - 200) < 1e-3, "Air overlay with visible bg must still follow player");

          // 9c. Ground CAS auto-hide minimap (keep top HUD, UAV/pure-air excluded, temp reveal & tank recovery)
          assert(fullHtml.includes('id="chkSidebarCasAutoHideMinimap"'), "index.html must include chkSidebarCasAutoHideMinimap");
          assert(fullHtml.includes('id="chkModalCasAutoHideMinimap"'), "index.html must include chkModalCasAutoHideMinimap");
          assert(/<input[^>]*id="chkSidebarCasAutoHideMinimap"[^>]*checked/.test(fullHtml), "chkSidebarCasAutoHideMinimap must be checked by default");

          const detectCas = alignEnv.env.WTOverlayController.detectGroundCasMinimapHideContext;
          const groundCasFixed = {
            status: "active",
            in_match: true,
            match_id: "m_cas_1",
            lifecycle: { sub_mode: "air", player_life_state: "alive", match_id: "m_cas_1" },
            telemetry: { valid: true, army: "air", vehicle_type: "a_10a_early" },
            objects: [
              { role: "player", type: "aircraft", icon: "Assault", x: 0.3, y: 0.7 },
              { role: "capture_zone", x: 0.5, y: 0.5 },
            ],
          };
          const groundCasHeli = {
            status: "active",
            in_match: true,
            match_id: "m_cas_1",
            lifecycle: { sub_mode: "heli", player_life_state: "alive", match_id: "m_cas_1" },
            telemetry: { valid: true, army: "helicopter", vehicle_type: "ah_64d" },
            objects: [
              { role: "player", type: "helicopter", icon: "Helicopter", x: 0.35, y: 0.65 },
              { role: "capture_zone", x: 0.5, y: 0.5 },
            ],
          };
          const pureAirMatch = {
            status: "active",
            in_match: true,
            match_id: "m_air_1",
            lifecycle: { sub_mode: "air", player_life_state: "alive", match_id: "m_air_1" },
            telemetry: { valid: true, army: "air", vehicle_type: "f_16c" },
            objects: [
              { role: "player", type: "aircraft", icon: "Fighter", x: 0.5, y: 0.5 },
              { role: "airfield", x: 0.2, y: 0.8 },
            ],
          };
          const reconUavInGround = {
            status: "active",
            in_match: true,
            match_id: "m_cas_1",
            lifecycle: { sub_mode: "ground", is_uav: true, is_recon_uav: true, player_life_state: "alive" },
            telemetry: { valid: true, army: "tank", is_uav: true, is_recon_uav: true },
            objects: [{ role: "capture_zone", x: 0.5, y: 0.5 }],
          };
          const strikeUcavInGround = {
            status: "active",
            in_match: true,
            match_id: "m_cas_1",
            lifecycle: { sub_mode: "air", is_uav: true, is_strike_ucav: true, player_life_state: "alive" },
            telemetry: { valid: true, army: "air", is_uav: true, is_strike_ucav: true, vehicle_type: "mq_1_predator" },
            objects: [{ role: "capture_zone", x: 0.5, y: 0.5 }],
          };
          const groundTank = {
            status: "active",
            in_match: true,
            match_id: "m_cas_1",
            lifecycle: { sub_mode: "ground", player_life_state: "alive", match_id: "m_cas_1" },
            telemetry: { valid: true, army: "tank", vehicle_type: "us_m1a2_abrams" },
            objects: [
              { role: "player", type: "ground_model", icon: "Player", x: 0.5, y: 0.5 },
              { role: "capture_zone", x: 0.5, y: 0.4 },
            ],
          };

          assert.strictEqual(detectCas(groundCasFixed), true, "Ground fixed-wing CAS must trigger auto-hide");
          assert.strictEqual(detectCas(groundCasHeli), true, "Ground heli CAS must trigger auto-hide");
          assert.strictEqual(detectCas(pureAirMatch), false, "Pure air match must NOT hide minimap");
          assert.strictEqual(detectCas(reconUavInGround), false, "Ground recon UAV must NOT hide minimap");
          assert.strictEqual(detectCas(strikeUcavInGround), false, "Ground strike UCAV must NOT hide minimap");
          assert.strictEqual(detectCas(groundTank), false, "Ground tank must NOT hide minimap");
          assert.strictEqual(detectCas({ ...groundCasFixed, lifecycle: { ...groundCasFixed.lifecycle, player_life_state: "dead" } }), false, "Dead CAS must NOT hide minimap");

          const casEnv = createOverlayControllerEnv("?mode=overlay&overlay_host=1");
          const casRectReports = [];
          casEnv.env.fetch = async (url, opts) => {
            const body = opts && opts.body ? JSON.parse(opts.body) : null;
            if (url === "/api/overlay/minimap_rect" && body) casRectReports.push(body);
            return { ok: true, status: 200, json: async () => ({ ok: true }) };
          };
          const casMap = new casEnv.env.TacticalCanvas(makeCanvasStub(320, 320), {});
          const casCompassWrap = casEnv.env.document.createElement("div");
          casCompassWrap.id = "compassBarWrap";
          const casCtrl = new casEnv.env.WTOverlayController({
            mapCanvas: casMap,
            compassBar: { setConfig: () => {} },
            achievementToast: null,
            showToast: () => {},
          });
          casCtrl.onOverlaySnapshot({ running: true, visible: true, interactive: false, config: { minimap_enabled: true, compass_enabled: true } });
          casCtrl.onLiveState(groundTank, 1000);
          assert.strictEqual(casEnv.rootEl.classList.contains("overlay-cas-minimap-hidden"), false, "Ground tank must show minimap");

          casCtrl.onLiveState(groundCasFixed, 1100);
          assert.strictEqual(casEnv.rootEl.classList.contains("overlay-cas-minimap-hidden"), false, "Transient CAS frame must debounce 350ms");
          casCtrl.onLiveState(groundCasFixed, 1500);
          assert.strictEqual(casEnv.rootEl.classList.contains("overlay-cas-minimap-hidden"), true, "Sustained ground CAS must hide minimap");
          assert.strictEqual(casCompassWrap.classList.contains("hidden"), false, "Top compass/HUD wrap must stay visible during CAS hide");
          assert.strictEqual(casMap._standbyPaused, true, "Hidden CAS minimap canvas should pause rendering");
          casMap.updateLiveState(groundCasFixed);
          const casNavSnap = casMap.getNavigationSnapshot();
          assert(casNavSnap.renderPlayer && Math.abs(casNavSnap.renderPlayer.x - 0.3) < 1e-6, "Paused CAS minimap must keep getNavigationSnapshot().renderPlayer fresh for top compass");
          const lastHideReport = casRectReports[casRectReports.length - 1];
          assert(lastHideReport && lastHideReport.visible === false && lastHideReport.cas_auto_hidden === true, "Hidden CAS minimap must report visible=false & cas_auto_hidden=true for click-through");

          // Temp reveal via hotkey snapshot -> shows minimap during this sortie
          casCtrl.onOverlaySnapshot({ running: true, visible: true, interactive: false, cas_minimap_auto_hidden: true, cas_minimap_temp_reveal: true, cas_temp_reveal_seq: 1, config: { minimap_enabled: true } });
          assert.strictEqual(casEnv.rootEl.classList.contains("overlay-cas-minimap-hidden"), false, "Temp reveal must restore minimap during CAS sortie");
          const lastRevealReport = casRectReports[casRectReports.length - 1];
          assert(lastRevealReport && lastRevealReport.visible === true && lastRevealReport.cas_auto_hidden === true, "Temp revealed CAS minimap must report visible=true");

          // Returning to tank restores minimap & resets temp reveal for next sortie
          casCtrl.onLiveState(groundTank, 1700);
          assert.strictEqual(casEnv.rootEl.classList.contains("overlay-cas-minimap-hidden"), false, "Returning to tank must restore minimap");
          assert.strictEqual(casCtrl._casTempReveal, false, "Returning to tank must reset temp reveal");
          const lastTankReport = casRectReports[casRectReports.length - 1];
          assert(lastTankReport && lastTankReport.visible === true && lastTankReport.cas_auto_hidden === false, "Tank mode must report cas_auto_hidden=false");

          // Next heli CAS sortie auto-hides again
          casCtrl.onLiveState(groundCasHeli, 1800);
          casCtrl.onLiveState(groundCasHeli, 2200);
          assert.strictEqual(casEnv.rootEl.classList.contains("overlay-cas-minimap-hidden"), true, "Next ground heli CAS sortie must auto-hide minimap again");

          // Disabling cas_auto_hide_minimap via shared UIState immediately restores minimap
          casCtrl.applySharedUIState({ cas_auto_hide_minimap: false });
          assert.strictEqual(casEnv.rootEl.classList.contains("overlay-cas-minimap-hidden"), false, "Disabling cas_auto_hide_minimap must immediately show minimap");
        }

        console.log("check_frontend_init: ALL CHECKS PASSED");
      })
      .catch((err) => {
        console.error(err);
        process.exit(1);
      });
  }
}
