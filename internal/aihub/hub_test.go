package aihub

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHubEncryptionAndNoPlaintextOnDisk(t *testing.T) {
	dir := t.TempDir()
	hub := NewHub(dir)

	secret := "sk-super-secret-token-1234567890"
	masked, err := hub.SaveConfig(SaveHubInput{
		Text: SlotUpdateInput{
			Enabled:  true,
			Provider: "deepseek",
			BaseURL:  "https://api.deepseek.com/v1",
			APIKey:   secret,
			Model:    "deepseek-chat",
		},
		Vision: SlotUpdateInput{
			Enabled: true,
			Model:   "gemini-2.5-flash",
		},
		VisionReuseText: true,
	})
	if err != nil {
		t.Fatalf("SaveConfig failed: %v", err)
	}
	if !masked.Text.HasAPIKey || masked.Text.APIKeyMasked == secret {
		t.Fatalf("expected masked key in DTO, got %+v", masked.Text)
	}
	if !masked.Vision.EffectiveReady || masked.Vision.EffectiveBaseURL != "https://api.deepseek.com/v1" {
		t.Fatalf("expected vision slot to reuse text base URL, got %+v", masked.Vision)
	}

	rawDisk, err := os.ReadFile(filepath.Join(dir, "ai_hub_config.json"))
	if err != nil {
		t.Fatalf("read ai_hub_config.json: %v", err)
	}
	if strings.Contains(string(rawDisk), secret) {
		t.Fatalf("plaintext secret leaked to ai_hub_config.json!")
	}

	// Reload from disk and verify decryption works
	hub2 := NewHub(dir)
	resolved := hub2.ResolveTextSlot()
	if resolved.APIKey != secret {
		t.Fatalf("expected decrypted key %q, got %q", secret, resolved.APIKey)
	}

	sanitized := SanitizeError("failed with "+secret, secret)
	if strings.Contains(sanitized, secret) {
		t.Fatalf("SanitizeError leaked secret: %s", sanitized)
	}
}

func TestHubMigratesLegacyAIConfig(t *testing.T) {
	dir := t.TempDir()
	legacy := `{
  "enabled": true,
  "base_url": "https://api.deepseek.com/v1",
  "api_key": "sk-legacy-key-99887766",
  "model": "deepseek-chat"
}`
	if err := os.WriteFile(filepath.Join(dir, "ai_config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("write legacy: %v", err)
	}

	hub := NewHub(dir)
	resolved := hub.ResolveTextSlot()
	if !resolved.Enabled || resolved.APIKey != "sk-legacy-key-99887766" || resolved.Model != "deepseek-chat" {
		t.Fatalf("legacy migration failed: %+v", resolved)
	}
	rawHub, err := os.ReadFile(filepath.Join(dir, "ai_hub_config.json"))
	if err != nil {
		t.Fatalf("expected migrated ai_hub_config.json: %v", err)
	}
	if strings.Contains(string(rawHub), "sk-legacy-key-99887766") {
		t.Fatalf("migrated file contained plaintext key")
	}
}

func TestHubChatTextVisionAndTestConnection(t *testing.T) {
	var sawVisionImage bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if msgs, ok := body["messages"].([]any); ok {
			for _, m := range msgs {
				if mm, ok2 := m.(map[string]any); ok2 {
					if arr, ok3 := mm["content"].([]any); ok3 {
						for _, part := range arr {
							if pm, ok4 := part.(map[string]any); ok4 && pm["type"] == "image_url" {
								sawVisionImage = true
							}
						}
					}
				}
			}
		}
		if r.Header.Get("Authorization") == "Bearer bad-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":"invalid key"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	hub := NewHub(dir)
	_, err := hub.SaveConfig(SaveHubInput{
		Text: SlotUpdateInput{
			Enabled:  true,
			Provider: "custom",
			BaseURL:  srv.URL + "/v1",
			APIKey:   "sk-good-123456",
			Model:    "test-text",
		},
		Vision: SlotUpdateInput{
			Enabled:  true,
			Provider: "custom",
			BaseURL:  srv.URL + "/v1",
			APIKey:   "sk-good-123456",
			Model:    "test-vision",
		},
	})
	if err != nil {
		t.Fatalf("SaveConfig: %v", err)
	}

	resText, err := hub.ChatText(context.Background(), TextChatRequest{UserPrompt: "hi"})
	if err != nil || resText.Content != "OK" {
		t.Fatalf("ChatText failed: res=%+v err=%v", resText, err)
	}

	resVis, err := hub.ChatVision(context.Background(), VisionChatRequest{
		UserPrompt: "describe map",
		ImageBytes: []byte("fakepng"),
		ImageMIME:  "image/png",
	})
	if err != nil || resVis.Content != "OK" || !sawVisionImage {
		t.Fatalf("ChatVision failed: res=%+v err=%v sawImg=%v", resVis, err, sawVisionImage)
	}

	trOK := hub.TestConnection(context.Background(), SlotTestInput{
		Slot:    "vision",
		BaseURL: srv.URL + "/v1",
		APIKey:  "sk-good-123456",
		Model:   "test-vision",
	})
	if !trOK.OK {
		t.Fatalf("expected TestConnection OK, got %+v", trOK)
	}

	trBad := hub.TestConnection(context.Background(), SlotTestInput{
		Slot:    "text",
		BaseURL: srv.URL + "/v1",
		APIKey:  "bad-key",
		Model:   "test-text",
	})
	if trBad.OK || trBad.ErrorKind != "auth_failed" {
		t.Fatalf("expected auth_failed, got %+v", trBad)
	}

	// Local Ollama-style endpoint without key should succeed
	trLocal := hub.TestConnection(context.Background(), SlotTestInput{
		Slot:    "text",
		BaseURL: srv.URL + "/v1", // 127.0.0.1
		Model:   "qwen2.5:7b",
		ClearAPIKey: true,
	})
	if !trLocal.OK {
		t.Fatalf("expected local loopback endpoint without API key to succeed, got %+v", trLocal)
	}
}
