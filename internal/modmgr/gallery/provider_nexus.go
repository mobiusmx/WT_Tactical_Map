package gallery

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const nexusGraphQLEndpoint = "https://api.nexusmods.com/v2/graphql"

// NexusProvider fetches War Thunder mods from Nexus Mods GraphQL v2 API (view + open page).
type NexusProvider struct {
	SearchBaseURL string
	WebBaseURL    string
	Client        *http.Client
	Timeout       time.Duration
}

// NewNexusProvider creates a Nexus Mods provider for War Thunder (game_id=449).
func NewNexusProvider(client *http.Client) *NexusProvider {
	if client == nil {
		client = NewExternalHTTPClient(15 * time.Second)
	}
	return &NexusProvider{
		SearchBaseURL: nexusGraphQLEndpoint,
		WebBaseURL:    "https://www.nexusmods.com",
		Client:        client,
		Timeout:       12 * time.Second,
	}
}

func (p *NexusProvider) Name() string  { return "nexus" }
func (p *NexusProvider) Label() string { return "Nexus Mods" }

func buildNexusSearchCandidates(queryStr string) []string {
	q := strings.TrimSpace(queryStr)
	if q == "" {
		return []string{""}
	}
	var out []string
	seen := make(map[string]bool)
	add := func(s string) {
		s = strings.TrimSpace(s)
		if len(s) < 3 {
			return
		}
		low := strings.ToLower(s)
		if seen[low] {
			return
		}
		seen[low] = true
		out = append(out, s)
	}
	add(q)

	if strings.Contains(q, "/") {
		// e.g., F/A-18C -> F-18C, F-18
		noSlash := strings.ReplaceAll(q, "F/A-", "F-")
		add(noSlash)
		if len(noSlash) > 4 && strings.HasPrefix(noSlash, "F-") {
			// trim trailing letter like F-18C -> F-18
			last := noSlash[len(noSlash)-1]
			if (last >= 'A' && last <= 'Z') || (last >= 'a' && last <= 'z') {
				add(noSlash[:len(noSlash)-1])
			}
		}
	}

	if parts := strings.Fields(q); len(parts) > 1 {
		if len(parts) >= 2 && len(parts[0]+" "+parts[1]) >= 5 {
			add(parts[0] + " " + parts[1])
		}
		add(parts[0])
	}

	if len(out) > 3 {
		out = out[:3]
	}
	if len(out) == 0 {
		return []string{q}
	}
	return out
}

func (p *NexusProvider) Search(ctx context.Context, q SearchQuery) (SearchResult, error) {
	start := time.Now()
	searchBase := strings.TrimRight(strings.TrimSpace(p.SearchBaseURL), "/")
	if searchBase == "" {
		searchBase = nexusGraphQLEndpoint
	}
	webBase := strings.TrimRight(strings.TrimSpace(p.WebBaseURL), "/")
	if webBase == "" {
		webBase = "https://www.nexusmods.com"
	}
	page := q.Page
	if page <= 0 {
		page = 1
	}
	cat := NormalizeCategory(q.Category)
	queryStr := firstNonEmpty(q.EnKeyword, q.RawQuery)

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
		timeout = 12 * time.Second
	}
	cctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	useGraphQL := strings.Contains(strings.ToLower(searchBase), "graphql") ||
		strings.Contains(strings.ToLower(searchBase), "api.nexusmods.com")

	if useGraphQL {
		endpoint := searchBase
		if !strings.HasSuffix(strings.ToLower(endpoint), "/graphql") {
			endpoint += "/v2/graphql"
		}
		candidates := buildNexusSearchCandidates(queryStr)
		for _, cand := range candidates {
			items, totalCount, err := p.searchGraphQL(cctx, endpoint, webBase, cat, cand, page)
			if err != nil {
				code, shortLbl, detail := ClassifyProviderError(p.Name(), 0, nil, "", err)
				res.ErrorCode = code
				res.ErrorShort = shortLbl
				res.Error = detail
				res.ElapsedMs = time.Since(start).Milliseconds()
				return res, err
			}
			if len(items) > 0 {
				res.QueryUsed = cand
				res.FallbackURL = BuildSourceFallbackURL(p.Name(), cat, cand)
				res.Items = items
				res.HasMore = (page-1)*20+len(items) < totalCount
				res.ElapsedMs = time.Since(start).Milliseconds()
				return res, nil
			}
		}
		res.ElapsedMs = time.Since(start).Milliseconds()
		return res, nil
	}

	// Legacy / mock server compatibility path
	u := fmt.Sprintf("%s/mods?terms=%s&game_id=449&include_adult=0&page=%d", searchBase, url.QueryEscape(queryStr), page)
	req, err := http.NewRequestWithContext(cctx, http.MethodGet, u, nil)
	if err != nil {
		code, shortLbl, detail := ClassifyProviderError(p.Name(), 0, nil, "", err)
		res.ErrorCode = code
		res.ErrorShort = shortLbl
		res.Error = detail
		res.ElapsedMs = time.Since(start).Milliseconds()
		return res, err
	}
	req.Header.Set("Referer", webBase+"/warthunder")
	req.Header.Set("Accept", "application/json, text/html;q=0.9,*/*;q=0.8")
	req.Header.Set("User-Agent", defaultGalleryUA)

	resp, err := p.Client.Do(req)
	if err != nil {
		code, shortLbl, detail := ClassifyProviderError(p.Name(), 0, nil, "", err)
		res.ErrorCode = code
		res.ErrorShort = shortLbl
		res.Error = detail
		res.ElapsedMs = time.Since(start).Milliseconds()
		return res, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		errHTTP := &providerHTTPError{
			StatusCode:  resp.StatusCode,
			Headers:     resp.Header.Clone(),
			BodySnippet: string(snippet),
		}
		code, shortLbl, detail := ClassifyProviderError(p.Name(), 0, nil, "", errHTTP)
		res.ErrorCode = code
		res.ErrorShort = shortLbl
		res.Error = detail
		res.ElapsedMs = time.Since(start).Milliseconds()
		return res, errHTTP
	}

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		code, shortLbl, detail := ClassifyProviderError(p.Name(), 0, nil, "", err)
		res.ErrorCode = code
		res.ErrorShort = shortLbl
		res.Error = detail
		res.ElapsedMs = time.Since(start).Milliseconds()
		return res, err
	}

	items := parseNexusResponse(raw, webBase, cat)
	res.Items = items
	res.HasMore = len(items) >= 12
	res.ElapsedMs = time.Since(start).Milliseconds()
	return res, nil
}

const nexusQueryByName = `query($q: String!, $offset: Int!, $count: Int!) {
  mods(
    filter: {
      gameDomainName: [{ value: "warthunder" }],
      adultContent: [{ value: false }],
      name: [{ value: $q, op: WILDCARD }]
    },
    count: $count,
    offset: $offset,
    sort: [{ downloads: { direction: DESC } }]
  ) {
    totalCount
    nodes {
      modId
      name
      author
      summary
      pictureUrl
      endorsements
      downloads
    }
  }
}`

const nexusQueryPopular = `query($offset: Int!, $count: Int!) {
  mods(
    filter: {
      gameDomainName: [{ value: "warthunder" }],
      adultContent: [{ value: false }]
    },
    count: $count,
    offset: $offset,
    sort: [{ downloads: { direction: DESC } }]
  ) {
    totalCount
    nodes {
      modId
      name
      author
      summary
      pictureUrl
      endorsements
      downloads
    }
  }
}`

func (p *NexusProvider) searchGraphQL(ctx context.Context, endpoint, webBase, cat, queryStr string, page int) ([]GalleryItem, int, error) {
	const pageSize = 20
	offset := (page - 1) * pageSize
	if offset < 0 {
		offset = 0
	}

	payload := map[string]any{}
	if strings.TrimSpace(queryStr) == "" {
		payload["query"] = nexusQueryPopular
		payload["variables"] = map[string]any{
			"offset": offset,
			"count":  pageSize,
		}
	} else {
		payload["query"] = nexusQueryByName
		payload["variables"] = map[string]any{
			"q":      queryStr,
			"offset": offset,
			"count":  pageSize,
		}
	}
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return nil, 0, err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(bodyBytes))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Referer", webBase+"/warthunder")
	req.Header.Set("User-Agent", defaultGalleryUA)
	if apiKey := strings.TrimSpace(os.Getenv("NEXUS_API_KEY")); apiKey != "" {
		req.Header.Set("apikey", apiKey)
	}

	resp, err := p.Client.Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return nil, 0, &providerHTTPError{
			StatusCode:  resp.StatusCode,
			Headers:     resp.Header.Clone(),
			BodySnippet: string(snippet),
		}
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, 0, err
	}
	return parseNexusGraphQL(raw, webBase, cat)
}

func parseNexusGraphQL(raw []byte, webBase, cat string) ([]GalleryItem, int, error) {
	var envelope struct {
		Errors []struct {
			Message string `json:"message"`
		} `json:"errors"`
		Data struct {
			Mods struct {
				TotalCount int `json:"totalCount"`
				Nodes      []struct {
					ModID        int    `json:"modId"`
					Name         string `json:"name"`
					Author       string `json:"author"`
					Summary      string `json:"summary"`
					PictureURL   string `json:"pictureUrl"`
					Endorsements int    `json:"endorsements"`
					Downloads    int    `json:"downloads"`
				} `json:"nodes"`
			} `json:"mods"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, 0, fmt.Errorf("JSON decode error: %w", err)
	}
	if len(envelope.Errors) > 0 {
		msg := strings.TrimSpace(envelope.Errors[0].Message)
		low := strings.ToLower(msg)
		if strings.Contains(low, "api key") || strings.Contains(low, "apikey") || strings.Contains(low, "unauthorized") || strings.Contains(low, "auth") {
			return nil, 0, &providerHTTPError{StatusCode: http.StatusUnauthorized, BodySnippet: msg}
		}
		return nil, 0, fmt.Errorf("GraphQL error: %s", msg)
	}

	nodes := envelope.Data.Mods.Nodes
	out := make([]GalleryItem, 0, len(nodes))
	for _, n := range nodes {
		if n.ModID <= 0 && strings.TrimSpace(n.Name) == "" {
			continue
		}
		id := strconv.Itoa(n.ModID)
		pageURL := fmt.Sprintf("%s/warthunder/mods/%s", webBase, id)
		out = append(out, GalleryItem{
			ID:               "nexus_" + id,
			Source:           "nexus",
			Title:            html.UnescapeString(strings.TrimSpace(n.Name)),
			Author:           html.UnescapeString(strings.TrimSpace(n.Author)),
			Category:         cat,
			ThumbURL:         resolveRelativeURL(webBase, n.PictureURL),
			PageURL:          pageURL,
			CanDirectInstall: false,
			Likes:            n.Endorsements,
			Downloads:        n.Downloads,
		})
	}
	return out, envelope.Data.Mods.TotalCount, nil
}

type nexusSearchResp struct {
	Results []struct {
		ModID        int    `json:"mod_id"`
		Name         string `json:"name"`
		Username     string `json:"username"`
		Author       string `json:"author"`
		Image        string `json:"image"`
		URL          string `json:"url"`
		Endorsements int    `json:"endorsements"`
		Downloads    int    `json:"downloads"`
	} `json:"results"`
}

var reNexusModLink = regexp.MustCompile(`(?i)href=["']((?:https?://[^"']+)?/warthunder/mods/(\d+)[^"']*)["']`)

func parseNexusResponse(raw []byte, webBase, cat string) []GalleryItem {
	trimmed := strings.TrimSpace(string(raw))
	if strings.HasPrefix(trimmed, "{") {
		var dto nexusSearchResp
		if err := json.Unmarshal(raw, &dto); err == nil && len(dto.Results) > 0 {
			out := make([]GalleryItem, 0, len(dto.Results))
			for _, r := range dto.Results {
				if r.ModID <= 0 && r.Name == "" {
					continue
				}
				pageURL := resolveRelativeURL(webBase, r.URL)
				if pageURL == "" && r.ModID > 0 {
					pageURL = fmt.Sprintf("%s/warthunder/mods/%d", webBase, r.ModID)
				}
				id := strconv.Itoa(r.ModID)
				if id == "0" {
					id = pageURL
				}
				out = append(out, GalleryItem{
					ID:               "nexus_" + id,
					Source:           "nexus",
					Title:            html.UnescapeString(strings.TrimSpace(r.Name)),
					Author:           html.UnescapeString(firstNonEmpty(r.Username, r.Author)),
					Category:         cat,
					ThumbURL:         resolveRelativeURL(webBase, r.Image),
					PageURL:          pageURL,
					CanDirectInstall: false,
					Likes:            r.Endorsements,
					Downloads:        r.Downloads,
				})
			}
			return out
		}
	}

	// Minimal HTML fallback
	body := string(raw)
	locs := reNexusModLink.FindAllStringSubmatchIndex(body, 30)
	var out []GalleryItem
	seen := make(map[string]bool)
	for _, loc := range locs {
		start := loc[0] - 250
		if start < 0 {
			start = 0
		}
		end := loc[1] + 350
		if end > len(body) {
			end = len(body)
		}
		blk := body[start:end]
		lm := reNexusModLink.FindStringSubmatch(blk)
		if len(lm) < 3 {
			continue
		}
		id := lm[2]
		if seen[id] {
			continue
		}
		seen[id] = true
		thumb := ""
		if im := reHTMLImgSrc.FindStringSubmatch(blk); len(im) >= 2 {
			thumb = resolveRelativeURL(webBase, im[1])
		}
		title := ""
		if tm := reHTMLTitleAttr.FindStringSubmatch(blk); len(tm) >= 2 {
			title = cleanHTMLText(tm[1])
		}
		if title == "" {
			title = "Nexus Mod #" + id
		}
		out = append(out, GalleryItem{
			ID:               "nexus_" + id,
			Source:           "nexus",
			Title:            title,
			Category:         cat,
			ThumbURL:         thumb,
			PageURL:          resolveRelativeURL(webBase, lm[1]),
			CanDirectInstall: false,
		})
	}
	return out
}
