/* Cross-Device Shared UI State Sync (PC Web / Desktop Overlay / Mobile Secondary Screen) */
(function (global) {
  "use strict";

  class WTUIStateSync {
    constructor(opts) {
      this.onApply = typeof opts?.onApply === "function" ? opts.onApply : () => {};
      this.clientId =
        "cli_" +
        Math.random().toString(36).slice(2, 8) +
        "_" +
        Date.now().toString(36).slice(-4);
      this.version = 0;
      this.state = null;
      this.isApplyingRemote = false;
      this._debounceTimer = null;
      this._pendingPatch = null;
      this._inFlight = false;
    }

    getState() {
      return this.state;
    }

    async fetchInitial() {
      try {
        const res = await fetch("/api/ui-state", { cache: "no-store" });
        if (!res.ok) return null;
        const data = await res.json();
        this.handleRemoteState(data, { force: true, source: "fetch" });
        return data;
      } catch (_) {
        return null;
      }
    }

    handleRemoteState(st, opts) {
      if (!st || typeof st !== "object") return false;
      const force = Boolean(opts?.force);
      const ver = typeof st.version === "number" ? st.version : 0;
      if (!force && ver > 0 && ver < this.version) {
        return false;
      }
      if (!force && ver > 0 && ver === this.version && this.state) {
        return false;
      }
      if (ver > 0) {
        this.version = ver;
      }
      this.state = st;
      this.isApplyingRemote = true;
      try {
        this.onApply(st, opts || {});
      } finally {
        this.isApplyingRemote = false;
      }
      return true;
    }

    _mergeLayerVisibility(dst, src) {
      const out = dst && typeof dst === "object" ? { ...dst } : {};
      for (const [mapId, layers] of Object.entries(src || {})) {
        if (!layers || typeof layers !== "object") continue;
        out[mapId] = { ...(out[mapId] || {}), ...layers };
      }
      return out;
    }

    patch(partial, opts) {
      if (this.isApplyingRemote || !partial || typeof partial !== "object") {
        return Promise.resolve(null);
      }
      const immediate = opts?.immediate !== false;

      if (!this._pendingPatch) {
        this._pendingPatch = {};
      }
      for (const [k, v] of Object.entries(partial)) {
        if (k === "layer_visibility" && v && typeof v === "object") {
          this._pendingPatch.layer_visibility = this._mergeLayerVisibility(
            this._pendingPatch.layer_visibility,
            v
          );
        } else {
          this._pendingPatch[k] = v;
        }
      }

      clearTimeout(this._debounceTimer);
      if (immediate) {
        return this._flush();
      }
      return new Promise((resolve) => {
        this._debounceTimer = setTimeout(async () => {
          resolve(await this._flush());
        }, 120);
      });
    }

    async _flush() {
      const payload = this._pendingPatch;
      this._pendingPatch = null;
      if (!payload || Object.keys(payload).length === 0) return null;

      try {
        const res = await fetch("/api/ui-state", {
          method: "PATCH",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ ...payload, client_id: this.clientId }),
        });
        if (!res.ok) return null;
        const data = await res.json().catch(() => null);
        if (data?.ui_state && typeof data.ui_state === "object") {
          const ver = typeof data.ui_state.version === "number" ? data.ui_state.version : 0;
          if (ver >= this.version) {
            this.version = ver;
            this.state = data.ui_state;
          }
        }
        return data;
      } catch (_) {
        return null;
      }
    }
  }

  global.WTUIStateSync = WTUIStateSync;
})(window);
