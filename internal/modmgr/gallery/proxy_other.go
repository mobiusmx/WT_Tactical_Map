//go:build !windows

package gallery

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func isLoopbackRequest(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(req.URL.Hostname()))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

// SystemAwareProxy uses environment proxy variables while always bypassing loopback hosts.
func SystemAwareProxy(req *http.Request) (*url.URL, error) {
	if isLoopbackRequest(req) {
		return nil, nil
	}
	return http.ProxyFromEnvironment(req)
}

// NewExternalHTTPClient creates an HTTP client that inherits environment proxies.
func NewExternalHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tr := &http.Transport{
		Proxy:                 SystemAwareProxy,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
}
