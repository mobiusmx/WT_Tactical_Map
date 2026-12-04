/* Unified Multi-Model OpenAI-Compatible API Hub Modal Controller */
(function (global) {
  "use strict";

  class WTAiHubModal {
    constructor(opts) {
      this.showToast = typeof opts?.showToast === "function" ? opts.showToast : () => {};
      this.onConfigSaved = typeof opts?.onConfigSaved === "function" ? opts.onConfigSaved : () => {};
      this.presets = [];
      this.latestDto = null;
      this._cacheEls();
      this._bindEvents();
    }

    _cacheEls() {
      this.els = {
        modal: document.getElementById("aiHubModal"),
        btnClose: document.getElementById("btnCloseAiHubModal"),
        btnCloseFooter: document.getElementById("btnCloseAiHubFooter"),
        btnOpenSidebar: document.getElementById("btnOpenAiHubSidebar"),
        btnOpenHistory: document.getElementById("btnOpenAiHubFromHistory"),
        sidebarDot: document.getElementById("aiHubStatusDot"),
        historyStatusText: document.getElementById("historyAiHubStatus"),
        btnSave: document.getElementById("btnSaveAiHub"),

        // Text slot
        chkTextEnabled: document.getElementById("chkHubTextEnabled"),
        selTextPreset: document.getElementById("selHubTextPreset"),
        inputTextUrl: document.getElementById("inputHubTextBaseUrl"),
        inputTextKey: document.getElementById("inputHubTextApiKey"),
        inputTextModel: document.getElementById("inputHubTextModel"),
        lblTextStatus: document.getElementById("lblHubTextStatus"),
        btnTestText: document.getElementById("btnTestHubText"),
        lblTextTestRes: document.getElementById("lblHubTextTestResult"),

        // Vision slot
        chkVisionEnabled: document.getElementById("chkHubVisionEnabled"),
        chkVisionReuse: document.getElementById("chkHubVisionReuse"),
        selVisionPreset: document.getElementById("selHubVisionPreset"),
        inputVisionUrl: document.getElementById("inputHubVisionBaseUrl"),
        inputVisionKey: document.getElementById("inputHubVisionApiKey"),
        inputVisionModel: document.getElementById("inputHubVisionModel"),
        lblVisionStatus: document.getElementById("lblHubVisionStatus"),
        btnTestVision: document.getElementById("btnTestHubVision"),
        lblVisionTestRes: document.getElementById("lblHubVisionTestResult"),
      };
    }

    _bindEvents() {
      const e = this.els;
      e.btnOpenSidebar?.addEventListener("click", () => this.open());
      e.btnOpenHistory?.addEventListener("click", () => this.open());
      e.btnClose?.addEventListener("click", () => this.close());
      e.btnCloseFooter?.addEventListener("click", () => this.close());
      e.modal?.addEventListener("click", (ev) => {
        if (ev.target === e.modal) this.close();
      });

      e.selTextPreset?.addEventListener("change", () => this._applyPreset("text", e.selTextPreset.value));
      e.selVisionPreset?.addEventListener("change", () => this._applyPreset("vision", e.selVisionPreset.value));
      e.chkVisionReuse?.addEventListener("change", () => this._syncReuseState());

      e.btnTestText?.addEventListener("click", () => this.testSlot("text"));
      e.btnTestVision?.addEventListener("click", () => this.testSlot("vision"));
      e.btnSave?.addEventListener("click", () => this.save());
    }

    _applyPreset(slot, presetId) {
      const p = this.presets.find((x) => x.id === presetId);
      if (!p) return;
      const e = this.els;
      if (slot === "text") {
        if (p.base_url) e.inputTextUrl.value = p.base_url;
        if (p.text_model) e.inputTextModel.value = p.text_model;
      } else {
        if (p.base_url) e.inputVisionUrl.value = p.base_url;
        if (p.vision_model) e.inputVisionModel.value = p.vision_model;
      }
    }

    _syncReuseState() {
      const e = this.els;
      const reuse = Boolean(e.chkVisionReuse?.checked);
      if (e.selVisionPreset) e.selVisionPreset.disabled = reuse;
      if (e.inputVisionUrl) e.inputVisionUrl.disabled = reuse;
      if (e.inputVisionKey) e.inputVisionKey.disabled = reuse;
      if (reuse && e.inputVisionUrl && e.inputTextUrl) {
        e.inputVisionUrl.placeholder = `复用文本接口 (${e.inputTextUrl.value || "未填"})`;
        if (e.inputVisionKey) e.inputVisionKey.placeholder = "复用文本槽位 API Key";
      } else {
        if (e.inputVisionUrl) e.inputVisionUrl.placeholder = "Base URL（如 https://generativelanguage.googleapis.com/v1beta/openai）";
        if (e.inputVisionKey) e.inputVisionKey.placeholder = "API Key（留空保留已存密钥）";
      }
    }

    async load(opts) {
      const notifyOnError = Boolean(opts && opts.notifyOnError);
      try {
        const res = await fetch("/api/ai/hub", { cache: "no-store" });
        if (!res.ok) {
          const msg = `读取 AI 模型中心配置失败 (HTTP ${res.status})`;
          if (notifyOnError) this.showToast(msg, true);
          return null;
        }
        const dto = await res.json();
        this.applyDTO(dto);
        return dto;
      } catch (err) {
        if (notifyOnError) {
          this.showToast(`读取 AI 模型中心配置失败: ${err?.message || "网络异常"}`, true);
        }
        return null;
      }
    }

    applyDTO(dto) {
      if (!dto || typeof dto !== "object") return;
      this.latestDto = dto;
      if (Array.isArray(dto.presets)) {
        this.presets = dto.presets;
      }

      const e = this.els;
      const t = dto.text || {};
      const v = dto.vision || {};

      if (e.chkTextEnabled) e.chkTextEnabled.checked = Boolean(t.enabled);
      if (e.selTextPreset) e.selTextPreset.value = t.provider || "custom";
      if (e.inputTextUrl) e.inputTextUrl.value = t.base_url || "";
      if (e.inputTextModel) e.inputTextModel.value = t.model || "";
      if (e.inputTextKey) e.inputTextKey.value = "";
      if (e.lblTextStatus) {
        e.lblTextStatus.textContent = t.has_api_key
          ? `已加密存储 (${t.api_key_masked})`
          : "未保存密钥（本地 Ollama 可免密钥）";
      }

      if (e.chkVisionEnabled) e.chkVisionEnabled.checked = Boolean(v.enabled);
      if (e.chkVisionReuse) e.chkVisionReuse.checked = Boolean(dto.vision_reuse_text);
      if (e.selVisionPreset) e.selVisionPreset.value = v.provider || "custom";
      if (e.inputVisionUrl) e.inputVisionUrl.value = v.base_url || "";
      if (e.inputVisionModel) e.inputVisionModel.value = v.model || "";
      if (e.inputVisionKey) e.inputVisionKey.value = "";
      if (e.lblVisionStatus) {
        e.lblVisionStatus.textContent = dto.vision_reuse_text
          ? `当前复用文本接口 · 生效模型: ${v.effective_model || "未设置"}`
          : v.has_api_key
            ? `已加密存储 (${v.api_key_masked})`
            : "未保存密钥（本地多模态模型可免密钥）";
      }

      this._syncReuseState();
      this._updateSummaryIndicators(dto);
    }

    _updateSummaryIndicators(dto) {
      const e = this.els;
      const tReady = Boolean(dto?.text?.effective_ready);
      const vReady = Boolean(dto?.vision?.effective_ready);
      if (e.sidebarDot) {
        e.sidebarDot.className = "ai-hub-dot " + (tReady && vReady ? "both" : tReady || vReady ? "partial" : "off");
        e.sidebarDot.title = `文本:${tReady ? "就绪" : "未启用"} | 识图:${vReady ? "就绪" : "未启用"}`;
      }
      if (e.historyStatusText) {
        const tLabel = tReady ? `文本已启用 (${dto.text.effective_model})` : "文本未启用（使用规则打分）";
        const vLabel = vReady ? `识图已就绪 (${dto.vision.effective_model})` : "识图未启用";
        e.historyStatusText.textContent = `${tLabel} · ${vLabel}`;
      }
    }

    open() {
      if (!this.els.modal) {
        this.showToast("未找到 AI 模型中心弹窗节点", true);
        return;
      }
      this.els.modal.classList.remove("hidden");
      this.load({ notifyOnError: true });
    }

    close() {
      this.els.modal?.classList.add("hidden");
    }

    async testSlot(slot) {
      const e = this.els;
      const isVision = slot === "vision";
      const reuse = Boolean(e.chkVisionReuse?.checked);
      const resEl = isVision ? e.lblVisionTestRes : e.lblTextTestRes;
      const btnEl = isVision ? e.btnTestVision : e.btnTestText;

      if (btnEl) btnEl.disabled = true;
      if (resEl) {
        resEl.className = "ai-test-result testing";
        resEl.textContent = isVision ? "正在发送 1×1 测试图验证多模态连通性…" : "正在测试文本模型连通性…";
      }

      const payload = {
        slot,
        vision_reuse_text: reuse,
        provider: isVision
          ? reuse
            ? e.selTextPreset?.value
            : e.selVisionPreset?.value
          : e.selTextPreset?.value,
        base_url: isVision
          ? reuse
            ? e.inputTextUrl?.value.trim()
            : e.inputVisionUrl?.value.trim()
          : e.inputTextUrl?.value.trim(),
        api_key: isVision
          ? reuse
            ? e.inputTextKey?.value.trim()
            : e.inputVisionKey?.value.trim()
          : e.inputTextKey?.value.trim(),
        model: isVision ? e.inputVisionModel?.value.trim() : e.inputTextModel?.value.trim(),
      };

      try {
        const resp = await fetch("/api/ai/hub/test", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        const data = await resp.json().catch(() => ({}));
        if (resEl) {
          if (data.ok) {
            resEl.className = "ai-test-result ok";
            const preview = data.reply_preview ? ` · 回复: "${data.reply_preview}"` : "";
            resEl.textContent = `✓ ${data.message}${preview}`;
          } else {
            resEl.className = "ai-test-result err";
            resEl.textContent = `✕ ${data.message || "测试失败"}`;
          }
        }
      } catch (err) {
        if (resEl) {
          resEl.className = "ai-test-result err";
          resEl.textContent = `✕ 请求失败: ${err?.message || "网络异常"}`;
        }
      } finally {
        if (btnEl) btnEl.disabled = false;
      }
    }

    async save() {
      const e = this.els;
      const payload = {
        vision_reuse_text: Boolean(e.chkVisionReuse?.checked),
        text: {
          enabled: Boolean(e.chkTextEnabled?.checked),
          provider: e.selTextPreset?.value || "custom",
          base_url: e.inputTextUrl?.value.trim() || "",
          api_key: e.inputTextKey?.value.trim() || "",
          model: e.inputTextModel?.value.trim() || "",
        },
        vision: {
          enabled: Boolean(e.chkVisionEnabled?.checked),
          provider: e.selVisionPreset?.value || "custom",
          base_url: e.inputVisionUrl?.value.trim() || "",
          api_key: e.inputVisionKey?.value.trim() || "",
          model: e.inputVisionModel?.value.trim() || "",
        },
      };

      try {
        const resp = await fetch("/api/ai/hub", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(payload),
        });
        const data = await resp.json().catch(() => ({}));
        if (resp.ok && data.ok) {
          this.applyDTO(data.config);
          this.onConfigSaved(data.config);
          this.showToast("AI 模型中心配置已加密保存");
        } else {
          this.showToast(data.error || "保存 AI 模型中心配置失败", true);
        }
      } catch (err) {
        this.showToast(err?.message || "保存 AI 模型中心配置请求失败", true);
      }
    }
  }

  global.WTAiHubModal = WTAiHubModal;
})(window);
