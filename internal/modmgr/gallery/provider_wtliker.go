package gallery

import (
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

// WTLikerProvider fetches Chinese community skins, sights, and sound mods from wtliker.com.
type WTLikerProvider struct {
	BaseURL string
	Client  *http.Client
	Timeout time.Duration
}

// NewWTLikerProvider creates a WTLiker provider with system-proxy HTTP client.
func NewWTLikerProvider(client *http.Client) *WTLikerProvider {
	if client == nil {
		client = NewExternalHTTPClient(11 * time.Second)
	}
	return &WTLikerProvider{
		BaseURL: "https://wtliker.com",
		Client:  client,
		Timeout: 11 * time.Second,
	}
}

func (p *WTLikerProvider) Name() string  { return "wtliker" }
func (p *WTLikerProvider) Label() string { return "WTLiker" }

func (p *WTLikerProvider) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	start := time.Now()
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://wtliker.com"
	}
	page := q.Page
	if page <= 0 {
		page = 1
	}
	cat := NormalizeCategory(q.Category)
	queryStr := firstNonEmpty(q.ZhKeyword, q.EnKeyword, q.RawQuery)

	res := SearchResult{
		Source:      p.Name(),
		SourceLabel: p.Label(),
		QueryUsed:   queryStr,
		Page:        page,
		Items:       []GalleryItem{},
		FallbackURL: BuildSourceFallbackURL(p.Name(), cat, queryStr),
	}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 11 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Try XenForo resource search URL, then fallback to /resources/?q=
	endpoints := []string{
		fmt.Sprintf("%s/search/search?q=%s&t=resource&o=relevance&page=%d", base, url.QueryEscape(queryStr), page),
		fmt.Sprintf("%s/resources/?q=%s&page=%d", base, url.QueryEscape(queryStr), page),
	}

	var lastErr error
	for _, ep := range endpoints {
		items, err := p.fetchAndParse(cctx, ep, base, cat)
		if err != nil {
			lastErr = err
			code, _, _ := ClassifyProviderError(p.Name(), 0, nil, "", err)
			if code == ErrCodeLoginRequired || code == ErrCodeAntibotBlocked {
				break
			}
			continue
		}
		if len(items) > 0 {
			res.Items = items
			res.HasMore = len(items) >= 12
			res.ElapsedMs = time.Since(start).Milliseconds()
			return res, nil
		}
	}

	res.ElapsedMs = time.Since(start).Milliseconds()
	if lastErr != nil {
		code, shortLbl, detail := ClassifyProviderError(p.Name(), 0, nil, "", lastErr)
		res.ErrorCode = code
		res.ErrorShort = shortLbl
		res.Error = detail
		return res, lastErr
	}
	return res, nil
}

func (p *WTLikerProvider) fetchAndParse(ctx context.Context, targetURL, base, cat string) ([]GalleryItem, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", base+"/")
	req.Header.Set("Accept", "text/html,application/json;q=0.9,*/*;q=0.8")
	req.Header.Set("User-Agent", defaultGalleryUA)

	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 8192))
		return nil, &providerHTTPError{
			StatusCode:  resp.StatusCode,
			Headers:     resp.Header.Clone(),
			BodySnippet: string(snippet),
		}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if items, errJSON := parseWTLikerJSON(raw, base, cat); errJSON == nil {
			return items, nil
		}
	}
	return parseWTLikerHTML(string(raw), base, cat), nil
}

func parseWTLikerJSON(raw []byte, base, cat string) ([]GalleryItem, error) {
	var wrapper struct {
		Items []struct {
			ID          any    `json:"id"`
			Title       string `json:"title"`
			Author      string `json:"author"`
			ThumbURL    string `json:"thumb_url"`
			PageURL     string `json:"page_url"`
			DownloadURL string `json:"download_url"`
		} `json:"items"`
	}
	if err := json.Unmarshal(raw, &wrapper); err != nil {
		return nil, err
	}
	var out []GalleryItem
	for _, it := range wrapper.Items {
		id := anyToString(it.ID)
		pageURL := resolveRelativeURL(base, it.PageURL)
		dlURL := resolveRelativeURL(base, it.DownloadURL)
		direct := isSafeDirectDownload(dlURL, base)
		if !direct {
			dlURL = ""
		}
		out = append(out, GalleryItem{
			ID:               "wtliker_" + firstNonEmpty(id, pageURL),
			Source:           "wtliker",
			Title:            html.UnescapeString(strings.TrimSpace(it.Title)),
			Author:           html.UnescapeString(strings.TrimSpace(it.Author)),
			Category:         cat,
			ThumbURL:         resolveRelativeURL(base, it.ThumbURL),
			PageURL:          pageURL,
			DownloadURL:      dlURL,
			CanDirectInstall: direct,
		})
	}
	return out, nil
}

var (
	reXFBlock      = regexp.MustCompile(`(?is)<(?:div|li|article)[^>]*class="[^"]*(?:structItem|block-row|resource-card|xf-resource)[^"]*"[^>]*>.*?</(?:div|li|article)>`)
	reXFResLink    = regexp.MustCompile(`(?i)href=["']((?:https?://[^"']+)?/resources/[^"']+\.(\d+)/?)["']`)
	reXFTitle      = regexp.MustCompile(`(?is)<a[^>]*href=["'][^"']*/resources/[^"']+["'][^>]*>(.*?)</a>`)
	reXFAuthor     = regexp.MustCompile(`(?is)class="[^"]*(?:username|author)[^"]*"[^>]*>(.*?)</a>`)
	reXFDirectFile = regexp.MustCompile(`(?i)href=["']([^"']+\.(?:zip|7z|rar|blk)(?:\?[^"']*)?)["']`)
)

func parseWTLikerHTML(body, base, cat string) []GalleryItem {
	blocks := reXFBlock.FindAllString(body, 60)
	if len(blocks) == 0 {
		locs := reXFResLink.FindAllStringSubmatchIndex(body, 40)
		for _, loc := range locs {
			start := loc[0] - 350
			if start < 0 {
				start = 0
			}
			end := loc[1] + 500
			if end > len(body) {
				end = len(body)
			}
			blocks = append(blocks, body[start:end])
		}
	}

	var out []GalleryItem
	seen := make(map[string]bool)
	for _, blk := range blocks {
		lm := reXFResLink.FindStringSubmatch(blk)
		if len(lm) < 3 {
			continue
		}
		resID := lm[2]
		if seen[resID] {
			continue
		}
		seen[resID] = true

		pageURL := resolveRelativeURL(base, lm[1])
		title := ""
		if tm := reXFTitle.FindAllStringSubmatch(blk, -1); len(tm) > 0 {
			for _, m := range tm {
				cand := cleanHTMLText(m[1])
				if cand != "" && len(cand) > len(title) {
					title = cand
				}
			}
		}
		if title == "" {
			title = "WTLiker #" + resID
		}
		author := ""
		if am := reXFAuthor.FindStringSubmatch(blk); len(am) >= 2 {
			author = cleanHTMLText(am[1])
		}
		thumb := ""
		if im := reHTMLImgSrc.FindStringSubmatch(blk); len(im) >= 2 {
			thumb = resolveRelativeURL(base, im[1])
		}

		dlURL := ""
		if fm := reXFDirectFile.FindStringSubmatch(blk); len(fm) >= 2 {
			cand := resolveRelativeURL(base, fm[1])
			if isSafeDirectDownload(cand, base) {
				dlURL = cand
			}
		}

		out = append(out, GalleryItem{
			ID:               "wtliker_" + resID,
			Source:           "wtliker",
			Title:            title,
			Author:           author,
			Category:         cat,
			ThumbURL:         thumb,
			PageURL:          pageURL,
			DownloadURL:      dlURL,
			CanDirectInstall: dlURL != "",
		})
	}
	return out
}

var netdiskHostPatterns = []string{
	"pan.baidu.com",
	"pan.quark.cn",
	"quark.cn",
	"123pan.com",
	"lanzou",
	"aliyundrive.com",
	"alipan.com",
	"mega.nz",
	"drive.google.com",
	"mediafire.com",
}

func isSafeDirectDownload(rawURL, base string) bool {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Host == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, nd := range netdiskHostPatterns {
		if strings.Contains(host, nd) {
			return false
		}
	}
	baseU, errB := url.Parse(base)
	if errB != nil || baseU.Host == "" {
		return false
	}
	baseHost := strings.ToLower(baseU.Hostname())
	if host != baseHost && !strings.HasSuffix(host, "."+baseHost) {
		return false
	}
	lowPath := strings.ToLower(u.Path)
	if strings.Contains(lowPath, "/login") || strings.Contains(lowPath, "/register") {
		return false
	}
	return strings.HasSuffix(lowPath, ".zip") || strings.HasSuffix(lowPath, ".7z") || strings.HasSuffix(lowPath, ".rar") || strings.HasSuffix(lowPath, ".blk")
}
