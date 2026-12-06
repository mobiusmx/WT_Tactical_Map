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
	"strconv"
	"strings"
	"time"
)

// WTLiveProvider fetches camouflages, sights, and sound mods from live.warthunder.com.
type WTLiveProvider struct {
	BaseURL string
	Client  *http.Client
	Timeout time.Duration
}

// NewWTLiveProvider creates a WT Live provider with default endpoint and system-proxy HTTP client.
func NewWTLiveProvider(client *http.Client) *WTLiveProvider {
	if client == nil {
		client = NewExternalHTTPClient(15 * time.Second)
	}
	return &WTLiveProvider{
		BaseURL: "https://live.warthunder.com",
		Client:  client,
		Timeout: 14 * time.Second,
	}
}

func (p *WTLiveProvider) Name() string  { return "wtlive" }
func (p *WTLiveProvider) Label() string { return "WT Live" }

func wtliveContentType(cat string) (apiContent, feedPath string) {
	switch NormalizeCategory(cat) {
	case CategorySight:
		return "sight", "sights"
	case CategorySound:
		return "sound", "sounds"
	default:
		return "camouflage", "camouflages"
	}
}

var reAlphaNumBoundary = regexp.MustCompile(`([a-z]+)(\d+)`)

// BuildWTLiveSearchCandidates expands a vehicle query into ordered WT Live #hashtag candidates.
func BuildWTLiveSearchCandidates(q SearchQuery) []string {
	var out []string
	seen := make(map[string]bool)
	add := func(tag string) {
		t := strings.ToLower(strings.TrimSpace(tag))
		if t == "" {
			return
		}
		if !strings.HasPrefix(t, "#") {
			t = "#" + t
		}
		if t == "#" || seen[t] {
			return
		}
		seen[t] = true
		out = append(out, t)
	}

	raw := strings.TrimSpace(q.RawQuery)
	en := strings.TrimSpace(q.EnKeyword)
	baseText := firstNonEmpty(en, raw)

	if strings.HasPrefix(raw, "#") {
		add(raw)
	}
	if strings.HasPrefix(en, "#") {
		add(en)
	}
	if strippedTag := stripAlphaNum(q.WTLiveTag); strippedTag != "" {
		add("#" + strippedTag)
	}
	if strippedBase := stripAlphaNum(baseText); strippedBase != "" {
		add("#" + strippedBase)
	}

	if baseText != "" {
		norm := strings.ToLower(strings.TrimPrefix(baseText, "#"))
		var sepB strings.Builder
		prevUnder := false
		for _, r := range norm {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				sepB.WriteRune(r)
				prevUnder = false
			} else if !prevUnder && sepB.Len() > 0 {
				sepB.WriteByte('_')
				prevUnder = true
			}
		}
		under := strings.Trim(sepB.String(), "_")
		if under != "" {
			add("#" + under)
		}
	}

	if strippedBase := stripAlphaNum(firstNonEmpty(q.WTLiveTag, baseText)); strippedBase != "" {
		if split := reAlphaNumBoundary.ReplaceAllString(strippedBase, "${1}_${2}"); split != "" && split != strippedBase {
			add("#" + split)
		}
		if strings.HasPrefix(strippedBase, "fa") && len(strippedBase) > 2 && strippedBase[2] >= '0' && strippedBase[2] <= '9' {
			add("#f" + strippedBase[2:])
		}
	}

	if parts := strings.Fields(strings.TrimPrefix(baseText, "#")); len(parts) > 1 {
		if first := stripAlphaNum(parts[0]); len(first) >= 2 {
			add("#" + first)
		}
	}

	if len(out) > 4 {
		out = out[:4]
	}
	if len(out) == 0 {
		return []string{""}
	}
	return out
}

func (p *WTLiveProvider) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	start := time.Now()
	base := strings.TrimRight(strings.TrimSpace(p.BaseURL), "/")
	if base == "" {
		base = "https://live.warthunder.com"
	}
	page := q.Page
	if page <= 0 {
		page = 1
	}
	cat := NormalizeCategory(q.Category)
	apiContent, feedPath := wtliveContentType(cat)
	queryStr := strings.TrimSpace(q.EnKeyword)
	if queryStr == "" {
		queryStr = strings.TrimSpace(q.RawQuery)
	}

	candidates := BuildWTLiveSearchCandidates(q)
	res := SearchResult{
		Source:      p.Name(),
		SourceLabel: p.Label(),
		QueryUsed:   firstNonEmpty(candidates[0], queryStr),
		Page:        page,
		Items:       []GalleryItem{},
		FallbackURL: BuildSourceFallbackURL(p.Name(), cat, firstNonEmpty(candidates[0], queryStr)),
	}

	timeout := p.Timeout
	if timeout <= 0 {
		timeout = 14 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Strategy 1: JSON AJAX feed endpoint with #hashtag candidate fallback
	var errAPI error
	for _, cand := range candidates {
		items, err := p.tryFeedAPI(cctx, base, apiContent, feedPath, cand, page, cat)
		if err != nil {
			errAPI = err
			break
		}
		if len(items) > 0 {
			res.QueryUsed = firstNonEmpty(cand, queryStr)
			res.FallbackURL = BuildSourceFallbackURL(p.Name(), cat, res.QueryUsed)
			res.Items = items
			res.HasMore = len(items) >= 12
			res.ElapsedMs = time.Since(start).Milliseconds()
			return res, nil
		}
	}
	if errAPI == nil {
		res.ElapsedMs = time.Since(start).Milliseconds()
		return res, nil
	}

	// Strategy 2: HTML feed fallback when JSON endpoint failed
	htmlQuery := firstNonEmpty(candidates[0], queryStr)
	htmlItems, errHTML := p.tryFeedHTML(cctx, base, feedPath, htmlQuery, page, cat)
	res.ElapsedMs = time.Since(start).Milliseconds()
	if errHTML == nil && len(htmlItems) > 0 {
		res.Items = htmlItems
		res.HasMore = len(htmlItems) >= 12
		return res, nil
	}
	finalErr := errHTML
	if finalErr == nil {
		finalErr = errAPI
	}
	code, shortLbl, detail := ClassifyProviderError(p.Name(), 0, nil, "", finalErr)
	res.ErrorCode = code
	res.ErrorShort = shortLbl
	res.Error = detail
	return res, finalErr
}

func (p *WTLiveProvider) tryFeedAPI(ctx context.Context, base, content, feedPath, query string, page int, cat string) ([]GalleryItem, error) {
	apiPage := page - 1
	if apiPage < 0 {
		apiPage = 0
	}
	form := url.Values{}
	form.Set("content", content)
	form.Set("subtype", "all")
	if query != "" {
		form.Set("searchString", query)
	}
	form.Set("page", strconv.Itoa(apiPage))

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/feed/get_regular/", strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded; charset=UTF-8")
	req.Header.Set("X-Requested-With", "XMLHttpRequest")
	req.Header.Set("Referer", fmt.Sprintf("%s/feed/%s/", base, feedPath))
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("User-Agent", defaultGalleryUA)

	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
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
	return parseWTLiveJSON(raw, base, cat)
}

func (p *WTLiveProvider) tryFeedHTML(ctx context.Context, base, feedPath, query string, page int, cat string) ([]GalleryItem, error) {
	u := fmt.Sprintf("%s/feed/%s/?q=%s&page=%d", base, feedPath, url.QueryEscape(query), page)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Referer", base+"/")
	req.Header.Set("Accept", "text/html,application/xhtml+xml,application/xml;q=0.9,*/*;q=0.8")
	req.Header.Set("User-Agent", defaultGalleryUA)

	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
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
	return parseWTLiveHTML(string(raw), base, cat), nil
}

// ResolveDownloadURL fetches a WT Live post page to locate the direct /dl/<hash>/ archive link.
func (p *WTLiveProvider) ResolveDownloadURL(ctx context.Context, pageURL string) (string, error) {
	if strings.TrimSpace(pageURL) == "" {
		return "", fmt.Errorf("缺少帖子页面地址")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, pageURL, nil)
	if err != nil {
		return "", err
	}
	base := strings.TrimRight(p.BaseURL, "/")
	if base == "" {
		base = "https://live.warthunder.com"
	}
	req.Header.Set("Referer", base+"/")
	req.Header.Set("User-Agent", defaultGalleryUA)

	resp, err := p.Client.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("帖子页响应 HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
	if err != nil {
		return "", err
	}
	m := reWTLiveDL.FindStringSubmatch(string(raw))
	if len(m) >= 2 {
		return resolveRelativeURL(base, m[1]), nil
	}
	return "", fmt.Errorf("未在 WT Live 帖子页中发现直链下载地址")
}

type wtLivePostDTO struct {
	ID          any    `json:"id"`
	PostID      any    `json:"post_id"`
	Language    string `json:"language"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Author      any    `json:"author"`
	Nickname    string `json:"nickname"`
	Vehicle     string `json:"vehicle"`
	Image       string `json:"image"`
	Preview     string `json:"preview"`
	Thumb       string `json:"thumb"`
	Images      []struct {
		Src string `json:"src"`
	} `json:"images"`
	File *struct {
		Name string `json:"name"`
		Link string `json:"link"`
		Size int64  `json:"size"`
	} `json:"file"`
	URL         string `json:"url"`
	Link        string `json:"link"`
	DownloadURL string `json:"download_url"`
	FileURL     string `json:"file_url"`
	Likes       int    `json:"likes"`
	Downloads   int    `json:"downloads"`
	HTML        string `json:"html"`
}

func anyToString(v any) string {
	switch t := v.(type) {
	case string:
		return strings.TrimSpace(t)
	case float64:
		return strconv.FormatInt(int64(t), 10)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case map[string]any:
		for _, k := range []string{"nickname", "name", "username", "title"} {
			if s, ok := t[k].(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func parseWTLiveJSON(raw []byte, base, cat string) ([]GalleryItem, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || (!strings.HasPrefix(trimmed, "{") && !strings.HasPrefix(trimmed, "[")) {
		return nil, fmt.Errorf("非 JSON 响应")
	}
	var obj map[string]any
	var listRaw []json.RawMessage

	if strings.HasPrefix(trimmed, "[") {
		if err := json.Unmarshal(raw, &listRaw); err != nil {
			return nil, err
		}
	} else {
		if err := json.Unmarshal(raw, &obj); err != nil {
			return nil, err
		}
		// Check embedded HTML payload inside JSON envelope
		for _, k := range []string{"html", "content", "markup"} {
			if hs, ok := obj[k].(string); ok && strings.Contains(hs, "/post/") {
				if parsed := parseWTLiveHTML(hs, base, cat); len(parsed) > 0 {
					return parsed, nil
				}
			}
		}
		extractList := func(m map[string]any) bool {
			for _, k := range []string{"list", "posts", "items", "results", "data"} {
				if rawArr, ok := m[k]; ok {
					b, err := json.Marshal(rawArr)
					if err == nil && strings.HasPrefix(strings.TrimSpace(string(b)), "[") {
						_ = json.Unmarshal(b, &listRaw)
						return true
					}
					if sub, okSub := rawArr.(map[string]any); okSub {
						for _, sk := range []string{"list", "posts", "items", "results"} {
							if subArr, ok2 := sub[sk]; ok2 {
								b2, err2 := json.Marshal(subArr)
								if err2 == nil && strings.HasPrefix(strings.TrimSpace(string(b2)), "[") {
									_ = json.Unmarshal(b2, &listRaw)
									return true
								}
							}
						}
					}
				}
			}
			return false
		}
		extractList(obj)
	}

	var out []GalleryItem
	seen := make(map[string]bool)
	for _, entry := range listRaw {
		var dto wtLivePostDTO
		if err := json.Unmarshal(entry, &dto); err != nil {
			continue
		}
		if dto.HTML != "" && dto.Title == "" {
			for _, it := range parseWTLiveHTML(dto.HTML, base, cat) {
				if !seen[it.ID] {
					seen[it.ID] = true
					out = append(out, it)
				}
			}
			continue
		}
		id := anyToString(dto.ID)
		if id == "" {
			id = anyToString(dto.PostID)
		}
		lang := strings.TrimSpace(dto.Language)
		if lang == "" {
			lang = "en"
		}
		pageURL := resolveRelativeURL(base, firstNonEmpty(dto.URL, dto.Link))
		if pageURL == "" && id != "" {
			pageURL = fmt.Sprintf("%s/post/%s/%s/", base, id, lang)
		}
		if id == "" {
			id = pageURL
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true

		firstImageSrc := ""
		if len(dto.Images) > 0 {
			firstImageSrc = dto.Images[0].Src
		}
		fileLink := ""
		sizeText := ""
		if dto.File != nil {
			fileLink = dto.File.Link
			if dto.File.Size > 0 {
				sizeText = formatByteSize(dto.File.Size)
			}
		}

		title, tags := extractWTLiveTitle(dto, id)
		thumb := resolveRelativeURL(base, firstNonEmpty(dto.Thumb, dto.Preview, dto.Image, firstImageSrc))
		dl := resolveRelativeURL(base, firstNonEmpty(dto.DownloadURL, dto.FileURL, fileLink))
		author := html.UnescapeString(firstNonEmpty(dto.Nickname, anyToString(dto.Author)))
		out = append(out, GalleryItem{
			ID:               "wtlive_" + id,
			Source:           "wtlive",
			Title:            title,
			Author:           author,
			Vehicle:          dto.Vehicle,
			Category:         cat,
			ThumbURL:         thumb,
			PageURL:          pageURL,
			DownloadURL:      dl,
			CanDirectInstall: dl != "" || strings.Contains(pageURL, "/post/"),
			Likes:            dto.Likes,
			Downloads:        dto.Downloads,
			SizeText:         sizeText,
			Tags:             tags,
		})
	}
	return out, nil
}

var (
	reWTLivePostBlock = regexp.MustCompile(`(?is)<(?:div|article|li)[^>]*class="[^"]*(?:post_item|feed_item|post-card|feed-post|item_post)[^"]*"[^>]*>.*?</(?:div|article|li)>`)
	reWTLivePostLink  = regexp.MustCompile(`(?i)href=["']((?:https?://[^"']+)?/post/(\d+)[^"']*)["']`)
	reWTLiveDL        = regexp.MustCompile(`(?i)href=["']((?:https?://[^"']+)?/dl/[a-zA-Z0-9]+/?)["']`)
	reHTMLImgSrc      = regexp.MustCompile(`(?i)<img[^>]+(?:data-src|src)=["']([^"']+)["']`)
	reHTMLTitleAttr   = regexp.MustCompile(`(?i)(?:title|alt)=["']([^"']{3,160})["']`)
	reHTMLHeading     = regexp.MustCompile(`(?is)<(?:h[1-5]|a)[^>]*class="[^"]*(?:title|name|post_title)[^"]*"[^>]*>(.*?)</(?:h[1-5]|a)>`)
	reHTMLAuthor      = regexp.MustCompile(`(?is)(?:class="[^"]*(?:author|nickname|user)[^"]*"[^>]*>|/user/[^"']+["'][^>]*>)(.*?)<`)
	reHTMLTagsStrip     = regexp.MustCompile(`(?s)<[^>]*>`)
	reWTLiveHashtagLink = regexp.MustCompile(`(?is)<a[^>]*class=["'][^"']*WTL-Embed-Hashtag[^"']*["'][^>]*>([^<]*)</a>`)
	reHTMLBreakTags     = regexp.MustCompile(`(?is)<(?:br\s*/?|/p|/div|/li)>`)
)

func formatByteSize(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(b)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(b)/(1024.0*1024.0))
}

func extractWTLiveTitle(dto wtLivePostDTO, id string) (string, []string) {
	var tags []string
	if dto.Description != "" {
		seenTag := make(map[string]bool)
		for _, m := range reWTLiveHashtagLink.FindAllStringSubmatch(dto.Description, -1) {
			if len(m) < 2 {
				continue
			}
			t := strings.TrimSpace(html.UnescapeString(m[1]))
			if t != "" && !seenTag[strings.ToLower(t)] {
				seenTag[strings.ToLower(t)] = true
				tags = append(tags, t)
			}
		}
	}

	if strings.TrimSpace(dto.Title) != "" {
		return cleanHTMLText(dto.Title), tags
	}

	if dto.Description != "" {
		s := reWTLiveHashtagLink.ReplaceAllString(dto.Description, " ")
		s = reHTMLBreakTags.ReplaceAllString(s, "\n")
		s = reHTMLTagsStrip.ReplaceAllString(s, " ")
		s = html.UnescapeString(s)
		for _, line := range strings.Split(s, "\n") {
			clean := strings.Join(strings.Fields(line), " ")
			if clean == "" {
				continue
			}
			// Skip pure #hashtag lines
			isTagOnly := true
			for _, tok := range strings.Fields(clean) {
				if !strings.HasPrefix(tok, "#") {
					isTagOnly = false
					break
				}
			}
			if isTagOnly {
				continue
			}
			runes := []rune(clean)
			if len(runes) > 90 {
				clean = string(runes[:89]) + "…"
			}
			return clean, tags
		}
	}

	if dto.File != nil && strings.TrimSpace(dto.File.Name) != "" {
		fn := strings.TrimSpace(dto.File.Name)
		for _, ext := range []string{".zip", ".7z", ".rar", ".blk"} {
			if strings.HasSuffix(strings.ToLower(fn), ext) {
				fn = strings.TrimSpace(fn[:len(fn)-len(ext)])
				break
			}
		}
		if fn != "" {
			return fn, tags
		}
	}
	return "WT Live #" + id, tags
}

func parseWTLiveHTML(body, base, cat string) []GalleryItem {
	blocks := reWTLivePostBlock.FindAllString(body, 60)
	if len(blocks) == 0 {
		// Fallback: split around /post/<id>/ anchors
		locs := reWTLivePostLink.FindAllStringSubmatchIndex(body, 40)
		for _, loc := range locs {
			start := loc[0] - 400
			if start < 0 {
				start = 0
			}
			end := loc[1] + 900
			if end > len(body) {
				end = len(body)
			}
			blocks = append(blocks, body[start:end])
		}
	}

	var out []GalleryItem
	seen := make(map[string]bool)
	for _, blk := range blocks {
		lm := reWTLivePostLink.FindStringSubmatch(blk)
		if len(lm) < 3 {
			continue
		}
		postID := lm[2]
		if seen[postID] {
			continue
		}
		seen[postID] = true

		pageURL := resolveRelativeURL(base, lm[1])
		thumb := ""
		if im := reHTMLImgSrc.FindStringSubmatch(blk); len(im) >= 2 {
			thumb = resolveRelativeURL(base, im[1])
		}
		dl := ""
		if dm := reWTLiveDL.FindStringSubmatch(blk); len(dm) >= 2 {
			dl = resolveRelativeURL(base, dm[1])
		}
		title := ""
		if hm := reHTMLHeading.FindStringSubmatch(blk); len(hm) >= 2 {
			title = cleanHTMLText(hm[1])
		}
		if title == "" {
			if tm := reHTMLTitleAttr.FindStringSubmatch(blk); len(tm) >= 2 {
				title = cleanHTMLText(tm[1])
			}
		}
		if title == "" {
			title = "WT Live #" + postID
		}
		author := ""
		if am := reHTMLAuthor.FindStringSubmatch(blk); len(am) >= 2 {
			author = cleanHTMLText(am[1])
		}
		out = append(out, GalleryItem{
			ID:               "wtlive_" + postID,
			Source:           "wtlive",
			Title:            title,
			Author:           author,
			Category:         cat,
			ThumbURL:         thumb,
			PageURL:          pageURL,
			DownloadURL:      dl,
			CanDirectInstall: dl != "" || strings.Contains(pageURL, "/post/"),
		})
	}
	return out
}

func cleanHTMLText(s string) string {
	stripped := reHTMLTagsStrip.ReplaceAllString(s, " ")
	unesc := html.UnescapeString(stripped)
	fields := strings.Fields(unesc)
	return strings.Join(fields, " ")
}

func resolveRelativeURL(base, raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(raw, "//") {
		return "https:" + raw
	}
	if strings.HasPrefix(raw, "http://") || strings.HasPrefix(raw, "https://") {
		return raw
	}
	bu, errB := url.Parse(base)
	ru, errR := url.Parse(raw)
	if errB != nil || errR != nil {
		return raw
	}
	return bu.ResolveReference(ru).String()
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}
