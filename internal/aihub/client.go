package aihub

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 1x1 transparent PNG for multimodal vision connectivity probes.
const probePNG1x1Base64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mNkYAAAAAYAAjCB0C8AAAAASUVORK5CYII="

// NormalizeChatEndpoint appends /chat/completions if not already present.
func NormalizeChatEndpoint(baseURL string) string {
	ep := strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if ep == "" {
		return ""
	}
	if !strings.HasSuffix(ep, "/chat/completions") {
		ep += "/chat/completions"
	}
	return ep
}

// IsLocalEndpoint reports whether baseURL points to loopback (e.g. local Ollama/vLLM).
func IsLocalEndpoint(baseURL string) bool {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "127.0.0.1" || host == "localhost" || host == "::1"
}

func (h *Hub) doChatCompletion(ctx context.Context, slot ResolvedSlot, payload map[string]any) (string, int64, error) {
	endpoint := NormalizeChatEndpoint(slot.BaseURL)
	if endpoint == "" {
		return "", 0, errors.New("Base URL 未配置")
	}
	if slot.Model == "" {
		return "", 0, errors.New("模型名称未配置")
	}
	if slot.APIKey == "" && !IsLocalEndpoint(slot.BaseURL) {
		return "", 0, errors.New("API Key 未配置")
	}

	timeout := time.Duration(slot.TimeoutSec) * time.Second
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	rawReq, err := json.Marshal(payload)
	if err != nil {
		return "", 0, err
	}

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return "", 0, fmt.Errorf("构造请求失败: %s", SanitizeError(err.Error(), slot.APIKey))
	}
	req.Header.Set("Content-Type", "application/json")
	if slot.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+slot.APIKey)
	}

	started := time.Now()
	resp, err := h.httpClient.Do(req)
	latencyMs := time.Since(started).Milliseconds()
	if err != nil {
		return "", latencyMs, fmt.Errorf("网络请求失败: %s", SanitizeError(err.Error(), slot.APIKey))
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 1024*1024))
	if err != nil {
		return "", latencyMs, fmt.Errorf("读取响应失败: %s", SanitizeError(err.Error(), slot.APIKey))
	}
	if resp.StatusCode >= 400 {
		bodySnippet := SanitizeError(string(rawResp), slot.APIKey)
		if len(bodySnippet) > 280 {
			bodySnippet = bodySnippet[:280]
		}
		return "", latencyMs, &HTTPStatusError{StatusCode: resp.StatusCode, Body: bodySnippet}
	}

	content, err := extractMessageContent(rawResp)
	if err != nil {
		return "", latencyMs, err
	}
	return content, latencyMs, nil
}

type HTTPStatusError struct {
	StatusCode int
	Body       string
}

func (e *HTTPStatusError) Error() string {
	return fmt.Sprintf("AI HTTP %d: %s", e.StatusCode, e.Body)
}

func extractMessageContent(rawResp []byte) (string, error) {
	var parsed struct {
		Choices []struct {
			Message struct {
				Content any `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawResp, &parsed); err != nil || len(parsed.Choices) == 0 {
		return "", errors.New("AI 返回结构不符合 OpenAI /chat/completions 格式")
	}
	c := parsed.Choices[0].Message.Content
	switch v := c.(type) {
	case string:
		return strings.TrimSpace(v), nil
	case []any:
		var parts []string
		for _, item := range v {
			if m, ok := item.(map[string]any); ok {
				if txt, okT := m["text"].(string); okT && strings.TrimSpace(txt) != "" {
					parts = append(parts, strings.TrimSpace(txt))
				}
			}
		}
		return strings.Join(parts, "\n"), nil
	default:
		return "", nil
	}
}

func (h *Hub) ChatText(ctx context.Context, req TextChatRequest) (TextChatResult, error) {
	slot := h.ResolveTextSlot()
	if !slot.Enabled {
		return TextChatResult{}, errors.New("文本模型槽位未启用")
	}
	msgs := make([]map[string]string, 0, 2)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": req.SystemPrompt})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": req.UserPrompt})

	payload := map[string]any{
		"model":       slot.Model,
		"messages":    msgs,
		"temperature": req.Temperature,
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	content, latency, err := h.doChatCompletion(ctx, slot, payload)
	if err != nil {
		return TextChatResult{}, err
	}
	return TextChatResult{Content: content, Model: slot.Model, LatencyMs: latency}, nil
}

// ChatVision executes an OpenAI-compatible multimodal image+text completion using the Vision slot.
func (h *Hub) ChatVision(ctx context.Context, req VisionChatRequest) (VisionChatResult, error) {
	slot := h.ResolveVisionSlot()
	if !slot.Enabled {
		return VisionChatResult{}, errors.New("多模态识图模型槽位未启用")
	}
	dataURL := strings.TrimSpace(req.ImageDataURL)
	if dataURL == "" {
		if len(req.ImageBytes) == 0 {
			return VisionChatResult{}, errors.New("缺少识图输入图像")
		}
		mimeType := strings.TrimSpace(req.ImageMIME)
		if mimeType == "" {
			mimeType = "image/png"
		}
		dataURL = "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(req.ImageBytes)
	}

	detail := strings.TrimSpace(req.Detail)
	if detail == "" {
		detail = "auto"
	}

	msgs := make([]map[string]any, 0, 2)
	if strings.TrimSpace(req.SystemPrompt) != "" {
		msgs = append(msgs, map[string]any{"role": "system", "content": req.SystemPrompt})
	}
	msgs = append(msgs, map[string]any{
		"role": "user",
		"content": []map[string]any{
			{"type": "text", "text": req.UserPrompt},
			{"type": "image_url", "image_url": map[string]any{"url": dataURL, "detail": detail}},
		},
	})

	payload := map[string]any{
		"model":       slot.Model,
		"messages":    msgs,
		"temperature": req.Temperature,
	}
	if req.MaxTokens > 0 {
		payload["max_tokens"] = req.MaxTokens
	}
	content, latency, err := h.doChatCompletion(ctx, slot, payload)
	if err != nil {
		return VisionChatResult{}, err
	}
	return VisionChatResult{Content: content, Model: slot.Model, LatencyMs: latency}, nil
}

func (h *Hub) TestConnection(ctx context.Context, in SlotTestInput) TestResult {
	slotName := "text"
	if strings.TrimSpace(strings.ToLower(in.Slot)) == "vision" {
		slotName = "vision"
	}

	saved := h.ResolveTextSlot()
	if slotName == "vision" {
		saved = h.ResolveVisionSlot()
	}

	baseURL := strings.TrimRight(strings.TrimSpace(in.BaseURL), "/")
	model := strings.TrimSpace(in.Model)
	apiKey := strings.TrimSpace(in.APIKey)

	if slotName == "vision" && in.VisionReuseText {
		savedText := h.ResolveTextSlot()
		if baseURL == "" {
			baseURL = savedText.BaseURL
		}
		if model == "" {
			model = savedText.Model
		}
		if apiKey == "" && !in.ClearAPIKey {
			apiKey = savedText.APIKey
		}
	} else {
		if baseURL == "" {
			baseURL = saved.BaseURL
		}
		if model == "" {
			model = saved.Model
		}
		if apiKey == "" && !in.ClearAPIKey {
			apiKey = saved.APIKey
		}
	}

	timeoutSec := in.TimeoutSec
	if timeoutSec <= 0 {
		timeoutSec = saved.TimeoutSec
	}
	if timeoutSec <= 0 {
		timeoutSec = 20
	}

	testSlot := ResolvedSlot{
		Enabled:    true,
		Provider:   strings.TrimSpace(in.Provider),
		BaseURL:    baseURL,
		APIKey:     apiKey,
		Model:      model,
		TimeoutSec: timeoutSec,
	}
	endpoint := NormalizeChatEndpoint(baseURL)

	var payload map[string]any
	if slotName == "vision" {
		payload = map[string]any{
			"model": model,
			"messages": []map[string]any{
				{
					"role": "user",
					"content": []map[string]any{
						{"type": "text", "text": "Reply OK"},
						{"type": "image_url", "image_url": map[string]any{
							"url":    "data:image/png;base64," + probePNG1x1Base64,
							"detail": "low",
						}},
					},
				},
			},
			"max_tokens":  16,
			"temperature": 0,
		}
	} else {
		payload = map[string]any{
			"model": model,
			"messages": []map[string]string{
				{"role": "user", "content": "Reply OK"},
			},
			"max_tokens":  16,
			"temperature": 0,
		}
	}

	content, latencyMs, err := h.doChatCompletion(ctx, testSlot, payload)
	if err != nil {
		kind, msg := diagnoseTestError(err, slotName, baseURL)
		return TestResult{
			OK:        false,
			Slot:      slotName,
			LatencyMs: latencyMs,
			Model:     model,
			Endpoint:  endpoint,
			Message:   SanitizeError(msg, apiKey),
			ErrorKind: kind,
		}
	}

	preview := strings.TrimSpace(content)
	if len([]rune(preview)) > 48 {
		rs := []rune(preview)
		preview = string(rs[:48]) + "…"
	}
	return TestResult{
		OK:           true,
		Slot:         slotName,
		LatencyMs:    latencyMs,
		Model:        model,
		Endpoint:     endpoint,
		ReplyPreview: preview,
		Message:      fmt.Sprintf("连接成功 (%d ms)", latencyMs),
	}
}

func diagnoseTestError(err error, slotName, baseURL string) (string, string) {
	var se *HTTPStatusError
	if errors.As(err, &se) {
		switch se.StatusCode {
		case 401, 403:
			return "auth_failed", fmt.Sprintf("认证失败 (HTTP %d)：请检查 API Key 是否有效或额度不足", se.StatusCode)
		case 404:
			return "not_found", fmt.Sprintf("接口或模型不存在 (HTTP 404)：请检查 Base URL (%s) 与模型名称是否正确", baseURL)
		case 429:
			return "rate_limited", "请求过于频繁或触发限流 (HTTP 429)，请稍后再试"
		case 400:
			if slotName == "vision" {
				return "vision_unsupported", "模型拒绝多模态请求 (HTTP 400)：所选模型可能不支持图像输入，请切换为视觉模型"
			}
			return "bad_request", fmt.Sprintf("请求参数被拒绝 (HTTP 400)：%s", se.Body)
		default:
			return "http_error", fmt.Sprintf("服务端返回 HTTP %d：%s", se.StatusCode, se.Body)
		}
	}
	low := strings.ToLower(err.Error())
	switch {
	case strings.Contains(low, "deadline exceeded") || strings.Contains(low, "timeout"):
		return "timeout", "连接超时：请检查网络或代理设置"
	case strings.Contains(low, "connection refused") || strings.Contains(low, "connectex"):
		return "unreachable", "无法连接到服务地址：请确认目标地址或本地 Ollama 服务已启动"
	default:
		return "network_error", err.Error()
	}
}
