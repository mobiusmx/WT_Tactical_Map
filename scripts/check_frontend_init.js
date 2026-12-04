"use strict";

const assert = require("assert");
const fs = require("fs");
const path = require("path");
const vm = require("vm");

const rootDir = path.resolve(__dirname, "..");
const jsDir = path.join(rootDir, "web", "js");

const jsFiles = [
  "vehicle_meta.js",
  "tactical_engine.js",
  "map_canvas.js",
  "route_editor.js",
  "share_code.js",
  "app.js",
];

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

console.log("check_frontend_init: ALL CHECKS PASSED");
