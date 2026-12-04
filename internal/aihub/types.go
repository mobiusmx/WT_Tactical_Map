package aihub

// ModelSlotConfig represents one OpenAI-compatible model endpoint slot.
type ModelSlotConfig struct {
	Enabled    bool   `json:"enabled"`
	Provider   string `json:"provider"`
	BaseURL    string `json:"base_url"`
	APIKeyEnc  string `json:"api_key_enc,omitempty"`
	Model      string `json:"model"`
	TimeoutSec int    `json:"timeout_sec"`
}

// HubConfig is persisted to routes/ai_hub_config.json with encrypted keys.
type HubConfig struct {
	Version         int             `json:"version"`
	Text            ModelSlotConfig `json:"text"`
	Vision          ModelSlotConfig `json:"vision"`
	VisionReuseText bool            `json:"vision_reuse_text"`
}

// ProviderPreset provides quick-fill defaults in the UI.
type ProviderPreset struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	BaseURL     string `json:"base_url"`
	TextModel   string `json:"text_model"`
	VisionModel string `json:"vision_model"`
	NeedsKey    bool   `json:"needs_key"`
	Hint        string `json:"hint"`
}

// SlotMaskedDTO is returned to the frontend; raw API keys are never exposed.
type SlotMaskedDTO struct {
	Enabled          bool   `json:"enabled"`
	Provider         string `json:"provider"`
	BaseURL          string `json:"base_url"`
	Model            string `json:"model"`
	TimeoutSec       int    `json:"timeout_sec"`
	HasAPIKey        bool   `json:"has_api_key"`
	APIKeyMasked     string `json:"api_key_masked"`
	EffectiveBaseURL string `json:"effective_base_url"`
	EffectiveModel   string `json:"effective_model"`
	EffectiveReady   bool   `json:"effective_ready"`
}

// HubConfigMaskedDTO is returned by GET /api/ai/hub and POST /api/ai/hub.
type HubConfigMaskedDTO struct {
	Version         int              `json:"version"`
	Text            SlotMaskedDTO    `json:"text"`
	Vision          SlotMaskedDTO    `json:"vision"`
	VisionReuseText bool             `json:"vision_reuse_text"`
	Presets         []ProviderPreset `json:"presets"`
}

// SlotUpdateInput carries partial or full updates for a model slot.
type SlotUpdateInput struct {
	Enabled     bool   `json:"enabled"`
	Provider    string `json:"provider"`
	BaseURL     string `json:"base_url"`
	APIKey      string `json:"api_key"`
	ClearAPIKey bool   `json:"clear_api_key"`
	Model       string `json:"model"`
	TimeoutSec  int    `json:"timeout_sec"`
}

// SaveHubInput is the request payload for POST /api/ai/hub.
type SaveHubInput struct {
	Text            SlotUpdateInput `json:"text"`
	Vision          SlotUpdateInput `json:"vision"`
	VisionReuseText bool            `json:"vision_reuse_text"`
}

// ResolvedSlot holds decrypted credentials ready for outbound HTTP calls.
type ResolvedSlot struct {
	Enabled    bool
	Provider   string
	BaseURL    string
	APIKey     string
	Model      string
	TimeoutSec int
}

// TextChatRequest is used by history AI evaluation and text callers.
type TextChatRequest struct {
	SystemPrompt string
	UserPrompt   string
	Temperature  float64
	MaxTokens    int
}

type TextChatResult struct {
	Content   string
	Model     string
	LatencyMs int64
}

// VisionChatRequest is the BYOK multimodal interface for Phase 4 minimap route extraction.
type VisionChatRequest struct {
	SystemPrompt string
	UserPrompt   string
	ImageBytes   []byte
	ImageMIME    string // e.g. "image/png" or "image/jpeg"
	ImageDataURL string // optional pre-formatted data URL
	Detail       string // "low" | "high" | "auto"
	Temperature  float64
	MaxTokens    int
}

type VisionChatResult struct {
	Content   string
	Model     string
	LatencyMs int64
}

// SlotTestInput is the request payload for POST /api/ai/hub/test.
type SlotTestInput struct {
	Slot            string `json:"slot"` // "text" | "vision"
	Provider        string `json:"provider"`
	BaseURL         string `json:"base_url"`
	APIKey          string `json:"api_key"`
	Model           string `json:"model"`
	TimeoutSec      int    `json:"timeout_sec"`
	VisionReuseText bool   `json:"vision_reuse_text"`
	ClearAPIKey     bool   `json:"clear_api_key"`
}

// TestResult is the structured connectivity test response.
type TestResult struct {
	OK           bool   `json:"ok"`
	Slot         string `json:"slot"`
	LatencyMs    int64  `json:"latency_ms"`
	Model        string `json:"model"`
	Endpoint     string `json:"endpoint"`
	ReplyPreview string `json:"reply_preview,omitempty"`
	Message      string `json:"message"`
	ErrorKind    string `json:"error_kind,omitempty"`
}

func DefaultPresets() []ProviderPreset {
	return []ProviderPreset{
		{
			ID:          "deepseek",
			Label:       "DeepSeek",
			BaseURL:     "https://api.deepseek.com/v1",
			TextModel:   "deepseek-chat",
			VisionModel: "",
			NeedsKey:    true,
			Hint:        "性价比极高的中文文本复盘模型（暂不含通用视觉，识图建议配 Gemini / OpenRouter）",
		},
		{
			ID:          "gemini",
			Label:       "Gemini (OpenAI 兼容)",
			BaseURL:     "https://generativelanguage.googleapis.com/v1beta/openai",
			TextModel:   "gemini-2.5-flash",
			VisionModel: "gemini-2.5-flash",
			NeedsKey:    true,
			Hint:        "Google 官方 OpenAI 兼容层，文本与多模态识图兼备",
		},
		{
			ID:          "openrouter",
			Label:       "OpenRouter",
			BaseURL:     "https://openrouter.ai/api/v1",
			TextModel:   "google/gemini-2.5-flash",
			VisionModel: "google/gemini-2.5-flash",
			NeedsKey:    true,
			Hint:        "聚合多家文本与多模态模型，一个密钥通用",
		},
		{
			ID:          "openai",
			Label:       "OpenAI / 中转",
			BaseURL:     "https://api.openai.com/v1",
			TextModel:   "gpt-4o-mini",
			VisionModel: "gpt-4o-mini",
			NeedsKey:    true,
			Hint:        "OpenAI 官方或标准 OneAPI / NewAPI 中转服务",
		},
		{
			ID:          "ollama",
			Label:       "本地 Ollama",
			BaseURL:     "http://127.0.0.1:11434/v1",
			TextModel:   "qwen2.5:7b",
			VisionModel: "qwen2.5vl:7b",
			NeedsKey:    false,
			Hint:        "本机本地推理，无需 API Key",
		},
		{
			ID:          "custom",
			Label:       "自定义兼容",
			BaseURL:     "",
			TextModel:   "",
			VisionModel: "",
			NeedsKey:    true,
			Hint:        "任意支持 /chat/completions 的 OpenAI 兼容端点",
		},
	}
}
