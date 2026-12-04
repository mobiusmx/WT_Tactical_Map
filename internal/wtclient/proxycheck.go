package wtclient

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"time"
)

type ProxyCheckStatus struct {
	Status           string  `json:"status"` // "ok" | "game_offline" | "proxy_suspected" | "empty_response"
	ProxySuspected   bool    `json:"proxy_suspected"`
	Reason           string  `json:"reason,omitempty"`
	Message          string  `json:"message,omitempty"`
	Target           string  `json:"target"`
	EnvProxyDetected bool    `json:"env_proxy_detected"`
	CheckedAt        float64 `json:"checked_at"`
}

const proxyWarnMessage = "检测到 127.0.0.1:8111 疑似被代理接管或返回异常空包，请将 127.0.0.1 与 localhost 加入加速器/代理工具（如 Steam++、Clash 等）的绕过白名单。"

func hasUnbypassedEnvProxy() bool {
	hasProxy := false
	for _, k := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			hasProxy = true
			break
		}
	}
	if !hasProxy {
		return false
	}
	noProxy := strings.ToLower(os.Getenv("NO_PROXY") + "," + os.Getenv("no_proxy"))
	has127 := strings.Contains(noProxy, "127.0.0.1")
	hasLocal := strings.Contains(noProxy, "localhost")
	return !(has127 && hasLocal)
}

func isProxyHeaderPresent(h http.Header) bool {
	for _, k := range []string{"Via", "X-Proxy", "Proxy-Connection", "X-Cache"} {
		if strings.TrimSpace(h.Get(k)) != "" {
			return true
		}
	}
	srv := strings.ToLower(h.Get("Server"))
	for _, hint := range []string{"clash", "watt", "steam", "privoxy", "squid", "mitmproxy", "nginx", "caddy"} {
		if strings.Contains(srv, hint) {
			return true
		}
	}
	return false
}

func isConnRefusedErr(err error) bool {
	if err == nil {
		return false
	}
	var opErr *net.OpError
	if errors.As(err, &opErr) {
		msg := strings.ToLower(opErr.Err.Error())
		if strings.Contains(msg, "refused") || strings.Contains(msg, "connectex") {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "connection refused") || strings.Contains(msg, "actively refused")
}

// Probe8111ProxyHealth probes targetBase/map_info.json to distinguish between
// game-not-running (connection refused) and proxy interception (empty 200 / HTML / 407 / 502).
func Probe8111ProxyHealth(targetBase string) ProxyCheckStatus {
	base := strings.TrimRight(strings.TrimSpace(targetBase), "/")
	if base == "" {
		base = "http://127.0.0.1:8111"
	}
	nowTs := float64(time.Now().UnixNano()) / 1e9
	envProxy := hasUnbypassedEnvProxy()

	client := &http.Client{
		Timeout:   1500 * time.Millisecond,
		Transport: newNoProxyTransport(),
	}
	req, err := http.NewRequest("GET", base+"/map_info.json", nil)
	if err != nil {
		return ProxyCheckStatus{
			Status:           "game_offline",
			Target:           base,
			EnvProxyDetected: envProxy,
			CheckedAt:        nowTs,
		}
	}
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		if isConnRefusedErr(err) {
			return ProxyCheckStatus{
				Status:           "game_offline",
				ProxySuspected:   false,
				Reason:           "connection_refused",
				Target:           base,
				EnvProxyDetected: envProxy,
				CheckedAt:        nowTs,
			}
		}
		if envProxy {
			return ProxyCheckStatus{
				Status:           "proxy_suspected",
				ProxySuspected:   true,
				Reason:           "dial_or_timeout_with_env_proxy",
				Message:          proxyWarnMessage,
				Target:           base,
				EnvProxyDetected: true,
				CheckedAt:        nowTs,
			}
		}
		return ProxyCheckStatus{
			Status:           "game_offline",
			ProxySuspected:   false,
			Reason:           "unreachable",
			Target:           base,
			EnvProxyDetected: envProxy,
			CheckedAt:        nowTs,
		}
	}
	defer resp.Body.Close()

	body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16384))
	if resp.StatusCode == http.StatusProxyAuthRequired || resp.StatusCode == http.StatusBadGateway || resp.StatusCode == http.StatusServiceUnavailable {
		return ProxyCheckStatus{
			Status:           "proxy_suspected",
			ProxySuspected:   true,
			Reason:           "proxy_http_status",
			Message:          proxyWarnMessage,
			Target:           base,
			EnvProxyDetected: envProxy,
			CheckedAt:        nowTs,
		}
	}
	if isProxyHeaderPresent(resp.Header) {
		return ProxyCheckStatus{
			Status:           "proxy_suspected",
			ProxySuspected:   true,
			Reason:           "proxy_header",
			Message:          proxyWarnMessage,
			Target:           base,
			EnvProxyDetected: envProxy,
			CheckedAt:        nowTs,
		}
	}
	if readErr != nil {
		return ProxyCheckStatus{
			Status:           "proxy_suspected",
			ProxySuspected:   true,
			Reason:           "truncated_body",
			Message:          proxyWarnMessage,
			Target:           base,
			EnvProxyDetected: envProxy,
			CheckedAt:        nowTs,
		}
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		return ProxyCheckStatus{
			Status:           "empty_response",
			ProxySuspected:   true,
			Reason:           "empty_body",
			Message:          proxyWarnMessage,
			Target:           base,
			EnvProxyDetected: envProxy,
			CheckedAt:        nowTs,
		}
	}
	if !json.Valid(trimmed) {
		return ProxyCheckStatus{
			Status:           "proxy_suspected",
			ProxySuspected:   true,
			Reason:           "non_json",
			Message:          proxyWarnMessage,
			Target:           base,
			EnvProxyDetected: envProxy,
			CheckedAt:        nowTs,
		}
	}

	return ProxyCheckStatus{
		Status:           "ok",
		ProxySuspected:   false,
		Target:           base,
		EnvProxyDetected: envProxy,
		CheckedAt:        nowTs,
	}
}
