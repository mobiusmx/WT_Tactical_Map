package gallery

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const (
	ErrCodeLoginRequired  = "login_required"
	ErrCodeAPIKeyRequired = "api_key_required"
	ErrCodeAntibotBlocked = "antibot_blocked"
	ErrCodeRateLimited    = "rate_limited"
	ErrCodeTimeout        = "timeout"
	ErrCodeNetworkError   = "network_error"
	ErrCodeParseError     = "parse_error"
	ErrCodeHTTPError      = "http_error"
)

type providerHTTPError struct {
	StatusCode  int
	Headers     http.Header
	BodySnippet string
}

func (e *providerHTTPError) Error() string {
	return fmt.Sprintf("HTTP %d", e.StatusCode)
}

func providerDisplayLabel(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "wtlive":
		return "WT Live"
	case "wtliker":
		return "WTLiker"
	case "nexus":
		return "Nexus"
	default:
		return source
	}
}

// ClassifyProviderError maps HTTP status, response headers/body, or transport errors into
// a structured error code, a short badge label, and a human-readable diagnostic message.
func ClassifyProviderError(source string, statusCode int, headers http.Header, bodySnippet string, err error) (code, shortLabel, detail string) {
	var httpErr *providerHTTPError
	if errors.As(err, &httpErr) && httpErr != nil {
		if statusCode == 0 {
			statusCode = httpErr.StatusCode
		}
		if headers == nil {
			headers = httpErr.Headers
		}
		if bodySnippet == "" {
			bodySnippet = httpErr.BodySnippet
		}
	}

	label := providerDisplayLabel(source)
	lowSrc := strings.ToLower(strings.TrimSpace(source))
	lowBody := strings.ToLower(bodySnippet)

	hasCloudflare := false
	if headers != nil && strings.TrimSpace(headers.Get("cf-mitigated")) != "" {
		hasCloudflare = true
	}
	if !hasCloudflare {
		for _, sig := range []string{
			"just a moment",
			"cloudflare",
			"cf-browser-verification",
			"challenge-platform",
			"captcha",
			"access denied",
		} {
			if strings.Contains(lowBody, sig) {
				hasCloudflare = true
				break
			}
		}
	}

	hasLoginWall := false
	for _, sig := range []string{
		`data-template="login"`,
		"template-login",
		"您必须登录后才可执行此操作",
		"you must be logged-in",
		"please log in",
	} {
		if strings.Contains(lowBody, sig) {
			hasLoginWall = true
			break
		}
	}

	hasAPIKeyHint := false
	for _, sig := range []string{
		"api key",
		"apikey",
		"unauthorized",
		"authentication required",
	} {
		if strings.Contains(lowBody, sig) {
			hasAPIKeyHint = true
			break
		}
	}

	if statusCode == http.StatusUnauthorized || statusCode == http.StatusForbidden {
		if hasLoginWall {
			return ErrCodeLoginRequired, "需登录查看", fmt.Sprintf("%s 站点要求登录后浏览/搜索，请点击直达官网在浏览器登录后查看", label)
		}
		if lowSrc == "nexus" && (hasAPIKeyHint || statusCode == http.StatusUnauthorized) {
			return ErrCodeAPIKeyRequired, "需配置 Key", "Nexus Mods 接口需要配置 API Key，可点击直达官网搜索"
		}
		if hasCloudflare || statusCode == http.StatusForbidden {
			return ErrCodeAntibotBlocked, "反爬拦截", fmt.Sprintf("%s 触发站点反爬/风控拦截 (HTTP %d)，请点击直达官网或使用外站直搜", label, statusCode)
		}
	}

	if statusCode == http.StatusTooManyRequests {
		return ErrCodeRateLimited, "限流稍后", fmt.Sprintf("%s 请求频率受限 (HTTP 429)，请稍后重试或点击直达官网", label)
	}

	if statusCode == http.StatusServiceUnavailable && hasCloudflare {
		return ErrCodeAntibotBlocked, "反爬拦截", fmt.Sprintf("%s 触发站点反爬/风控拦截 (HTTP %d)，请点击直达官网或使用外站直搜", label, statusCode)
	}

	if statusCode >= 400 {
		return ErrCodeHTTPError, fmt.Sprintf("HTTP %d", statusCode), fmt.Sprintf("%s 服务异常 (HTTP %d)，可稍后重试或点击直达官网", label, statusCode)
	}

	if err != nil {
		var netErr net.Error
		lowErr := strings.ToLower(err.Error())
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) ||
			strings.Contains(lowErr, "deadline exceeded") || strings.Contains(lowErr, "timeout") {
			return ErrCodeTimeout, "请求超时", fmt.Sprintf("连接 %s 超时，请检查代理或网络后重试，也可点击直达官网", label)
		}
		if strings.Contains(lowErr, "json") || strings.Contains(lowErr, "parse") ||
			strings.Contains(lowErr, "非 json") || strings.Contains(lowErr, "decode") {
			return ErrCodeParseError, "解析异常", fmt.Sprintf("%s 响应格式解析异常，可点击直达官网", label)
		}
		return ErrCodeNetworkError, "网络异常", fmt.Sprintf("连接 %s 失败（请检查代理/网络），可点击直达官网", label)
	}

	return ErrCodeNetworkError, "网络异常", fmt.Sprintf("连接 %s 失败（请检查代理/网络），可点击直达官网", label)
}

// BuildSourceFallbackURL returns the browser-openable search page URL for a gallery provider.
func BuildSourceFallbackURL(source, category, query string) string {
	q := strings.TrimSpace(query)
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "wtlive":
		_, feedPath := wtliveContentType(category)
		if q == "" {
			return fmt.Sprintf("https://live.warthunder.com/feed/%s/", feedPath)
		}
		tagQ := q
		if !strings.HasPrefix(tagQ, "#") {
			if stripped := stripAlphaNum(tagQ); stripped != "" {
				tagQ = "#" + stripped
			}
		}
		return fmt.Sprintf("https://live.warthunder.com/feed/%s/?q=%s", feedPath, url.QueryEscape(tagQ))
	case "wtliker":
		if q == "" {
			return "https://wtliker.com/resources/"
		}
		return fmt.Sprintf("https://wtliker.com/search/search?q=%s&t=resource", url.QueryEscape(q))
	case "nexus":
		if q == "" {
			return "https://www.nexusmods.com/games/warthunder/mods"
		}
		return fmt.Sprintf("https://www.nexusmods.com/games/warthunder/mods?keyword=%s", url.QueryEscape(q))
	default:
		return ""
	}
}
