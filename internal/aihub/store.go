package aihub

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type legacyAIConfig struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
}

type Hub struct {
	mu         sync.Mutex
	routesDir  string
	cfgPath    string
	legacyPath string
	cfg        HubConfig
	httpClient *http.Client
}

func DefaultHubConfig() HubConfig {
	return HubConfig{
		Version: 1,
		Text: ModelSlotConfig{
			Enabled:    false,
			Provider:   "openai",
			BaseURL:    "https://api.openai.com/v1",
			Model:      "gpt-4o-mini",
			TimeoutSec: 20,
		},
		Vision: ModelSlotConfig{
			Enabled:    false,
			Provider:   "gemini",
			BaseURL:    "https://generativelanguage.googleapis.com/v1beta/openai",
			Model:      "gemini-2.5-flash",
			TimeoutSec: 30,
		},
		VisionReuseText: false,
	}
}

func NewHub(routesDir string) *Hub {
	h := &Hub{
		routesDir:  routesDir,
		cfgPath:    filepath.Join(routesDir, "ai_hub_config.json"),
		legacyPath: filepath.Join(routesDir, "ai_config.json"),
		cfg:        DefaultHubConfig(),
		httpClient: &http.Client{Timeout: 45 * time.Second},
	}
	h.loadOrMigrate()
	return h
}

func normalizeSlot(s *ModelSlotConfig, defaultTimeout int) {
	s.Provider = strings.TrimSpace(strings.ToLower(s.Provider))
	if s.Provider == "" {
		s.Provider = "custom"
	}
	s.BaseURL = strings.TrimRight(strings.TrimSpace(s.BaseURL), "/")
	s.Model = strings.TrimSpace(s.Model)
	if s.TimeoutSec <= 0 {
		s.TimeoutSec = defaultTimeout
	} else if s.TimeoutSec < 5 {
		s.TimeoutSec = 5
	} else if s.TimeoutSec > 120 {
		s.TimeoutSec = 120
	}
}

func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func (h *Hub) loadOrMigrate() {
	if raw, err := os.ReadFile(h.cfgPath); err == nil && len(raw) > 0 {
		var loaded HubConfig
		if json.Unmarshal(raw, &loaded) == nil {
			if loaded.Version < 1 {
				loaded.Version = 1
			}
			normalizeSlot(&loaded.Text, 20)
			normalizeSlot(&loaded.Vision, 30)
			h.cfg = loaded
			return
		}
	}

	// Migrate legacy ai_config.json if present
	if raw, err := os.ReadFile(h.legacyPath); err == nil && len(raw) > 0 {
		var leg legacyAIConfig
		if json.Unmarshal(raw, &leg) == nil {
			h.cfg.Text.Enabled = leg.Enabled
			if strings.TrimSpace(leg.BaseURL) != "" {
				h.cfg.Text.BaseURL = strings.TrimRight(strings.TrimSpace(leg.BaseURL), "/")
			}
			if strings.TrimSpace(leg.Model) != "" {
				h.cfg.Text.Model = strings.TrimSpace(leg.Model)
			}
			if strings.TrimSpace(leg.APIKey) != "" {
				if enc, errEnc := encryptSecret(leg.APIKey, h.routesDir); errEnc == nil {
					h.cfg.Text.APIKeyEnc = enc
				}
			}
			h.cfg.Text.Provider = inferProvider(h.cfg.Text.BaseURL)
			normalizeSlot(&h.cfg.Text, 20)
			normalizeSlot(&h.cfg.Vision, 30)
			_ = writeJSONAtomic(h.cfgPath, h.cfg)
		}
	}
}

func inferProvider(baseURL string) string {
	low := strings.ToLower(baseURL)
	switch {
	case strings.Contains(low, "deepseek"):
		return "deepseek"
	case strings.Contains(low, "generativelanguage.googleapis.com"):
		return "gemini"
	case strings.Contains(low, "openrouter.ai"):
		return "openrouter"
	case strings.Contains(low, "127.0.0.1:11434") || strings.Contains(low, "localhost:11434"):
		return "ollama"
	case strings.Contains(low, "api.openai.com"):
		return "openai"
	default:
		return "custom"
	}
}

func (h *Hub) resolveSlotLocked(slot string) ResolvedSlot {
	isVision := slot == "vision"
	src := h.cfg.Text
	if isVision {
		src = h.cfg.Vision
	}
	baseURL := src.BaseURL
	provider := src.Provider
	model := src.Model
	encKey := src.APIKeyEnc

	if isVision && h.cfg.VisionReuseText {
		baseURL = h.cfg.Text.BaseURL
		provider = h.cfg.Text.Provider
		encKey = h.cfg.Text.APIKeyEnc
		if strings.TrimSpace(model) == "" {
			model = h.cfg.Text.Model
		}
	}

	plainKey, _ := decryptSecret(encKey, h.routesDir)
	return ResolvedSlot{
		Enabled:    src.Enabled,
		Provider:   provider,
		BaseURL:    baseURL,
		APIKey:     strings.TrimSpace(plainKey),
		Model:      strings.TrimSpace(model),
		TimeoutSec: src.TimeoutSec,
	}
}

func slotReady(r ResolvedSlot) bool {
	if !r.Enabled || strings.TrimSpace(r.BaseURL) == "" || strings.TrimSpace(r.Model) == "" {
		return false
	}
	if r.APIKey != "" || IsLocalEndpoint(r.BaseURL) {
		return true
	}
	return false
}

func (h *Hub) buildMaskedDTOLocked() HubConfigMaskedDTO {
	textRes := h.resolveSlotLocked("text")
	visRes := h.resolveSlotLocked("vision")

	return HubConfigMaskedDTO{
		Version:         h.cfg.Version,
		VisionReuseText: h.cfg.VisionReuseText,
		Text: SlotMaskedDTO{
			Enabled:          h.cfg.Text.Enabled,
			Provider:         h.cfg.Text.Provider,
			BaseURL:          h.cfg.Text.BaseURL,
			Model:            h.cfg.Text.Model,
			TimeoutSec:       h.cfg.Text.TimeoutSec,
			HasAPIKey:        textRes.APIKey != "",
			APIKeyMasked:     MaskKey(textRes.APIKey),
			EffectiveBaseURL: textRes.BaseURL,
			EffectiveModel:   textRes.Model,
			EffectiveReady:   slotReady(textRes),
		},
		Vision: SlotMaskedDTO{
			Enabled:          h.cfg.Vision.Enabled,
			Provider:         h.cfg.Vision.Provider,
			BaseURL:          h.cfg.Vision.BaseURL,
			Model:            h.cfg.Vision.Model,
			TimeoutSec:       h.cfg.Vision.TimeoutSec,
			HasAPIKey:        visRes.APIKey != "",
			APIKeyMasked:     MaskKey(visRes.APIKey),
			EffectiveBaseURL: visRes.BaseURL,
			EffectiveModel:   visRes.Model,
			EffectiveReady:   slotReady(visRes),
		},
		Presets: DefaultPresets(),
	}
}

func (h *Hub) GetConfigMasked() HubConfigMaskedDTO {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.buildMaskedDTOLocked()
}

func (h *Hub) applySlotUpdateLocked(dst *ModelSlotConfig, in SlotUpdateInput, defaultTimeout int) error {
	dst.Enabled = in.Enabled
	if p := strings.TrimSpace(strings.ToLower(in.Provider)); p != "" {
		dst.Provider = p
	}
	if b := strings.TrimSpace(in.BaseURL); b != "" {
		dst.BaseURL = strings.TrimRight(b, "/")
	} else if !h.cfg.VisionReuseText || dst == &h.cfg.Text {
		dst.BaseURL = ""
	}
	if m := strings.TrimSpace(in.Model); m != "" {
		dst.Model = m
	} else if !h.cfg.VisionReuseText || dst == &h.cfg.Text {
		dst.Model = ""
	}
	if in.TimeoutSec > 0 {
		dst.TimeoutSec = in.TimeoutSec
	}
	if in.ClearAPIKey {
		dst.APIKeyEnc = ""
	} else if k := strings.TrimSpace(in.APIKey); k != "" {
		enc, err := encryptSecret(k, h.routesDir)
		if err != nil {
			return err
		}
		dst.APIKeyEnc = enc
	}
	normalizeSlot(dst, defaultTimeout)
	return nil
}

func (h *Hub) SaveConfig(in SaveHubInput) (HubConfigMaskedDTO, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.cfg.VisionReuseText = in.VisionReuseText
	if err := h.applySlotUpdateLocked(&h.cfg.Text, in.Text, 20); err != nil {
		return HubConfigMaskedDTO{}, err
	}
	if err := h.applySlotUpdateLocked(&h.cfg.Vision, in.Vision, 30); err != nil {
		return HubConfigMaskedDTO{}, err
	}
	if err := writeJSONAtomic(h.cfgPath, h.cfg); err != nil {
		return HubConfigMaskedDTO{}, err
	}
	return h.buildMaskedDTOLocked(), nil
}

// GetLegacyTextConfigMasked keeps GET /api/ai/config compatible.
func (h *Hub) GetLegacyTextConfigMasked() map[string]any {
	h.mu.Lock()
	defer h.mu.Unlock()
	res := h.resolveSlotLocked("text")
	return map[string]any{
		"enabled":        res.Enabled,
		"base_url":       res.BaseURL,
		"model":          res.Model,
		"has_api_key":    res.APIKey != "",
		"api_key_masked": MaskKey(res.APIKey),
	}
}

// SaveLegacyTextConfig keeps POST /api/ai/config compatible while encrypting the key in ai_hub_config.json.
func (h *Hub) SaveLegacyTextConfig(enabled bool, baseURL, apiKey, model string) (map[string]any, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	h.cfg.Text.Enabled = enabled
	if b := strings.TrimSpace(baseURL); b != "" {
		h.cfg.Text.BaseURL = strings.TrimRight(b, "/")
		h.cfg.Text.Provider = inferProvider(h.cfg.Text.BaseURL)
	}
	if m := strings.TrimSpace(model); m != "" {
		h.cfg.Text.Model = m
	}
	if k := strings.TrimSpace(apiKey); k != "" {
		enc, err := encryptSecret(k, h.routesDir)
		if err != nil {
			return nil, err
		}
		h.cfg.Text.APIKeyEnc = enc
	}
	normalizeSlot(&h.cfg.Text, 20)
	if err := writeJSONAtomic(h.cfgPath, h.cfg); err != nil {
		return nil, err
	}
	res := h.resolveSlotLocked("text")
	return map[string]any{
		"enabled":        res.Enabled,
		"base_url":       res.BaseURL,
		"model":          res.Model,
		"has_api_key":    res.APIKey != "",
		"api_key_masked": MaskKey(res.APIKey),
	}, nil
}

func (h *Hub) ResolveTextSlot() ResolvedSlot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resolveSlotLocked("text")
}

func (h *Hub) ResolveVisionSlot() ResolvedSlot {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.resolveSlotLocked("vision")
}

func (h *Hub) IsTextReady() bool {
	return slotReady(h.ResolveTextSlot())
}

func (h *Hub) IsVisionReady() bool {
	return slotReady(h.ResolveVisionSlot())
}
