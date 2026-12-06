package gallery

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

const (
	defaultGalleryUA  = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36"
	searchCacheTTL    = 3 * time.Minute
	maxSearchCache    = 200
	thumbCacheTTL     = 15 * time.Minute
	maxThumbEntries   = 128
	maxThumbBytes     = 5 << 20   // 5 MiB per image
	maxDownloadBytes  = 512 << 20 // 512 MiB per archive
)

var (
	// ErrBlockedURL is returned when an external URL fails SSRF / host whitelist checks.
	ErrBlockedURL = errors.New("安全策略拒绝访问非白名单或内网地址")
)

var allowedMediaHosts = []string{
	"live.warthunder.com",
	"warthunder.com",
	"gaijin.net",
	"gcdn.co",
	"cloudfront.net",
	"wtliker.com",
	"wtliker.org",
	"nexusmods.com",
	"staticdelivery.nexusmods.com",
}

var allowedOpenExternalHosts = []string{
	"live.warthunder.com",
	"warthunder.com",
	"wtliker.com",
	"wtliker.org",
	"nexusmods.com",
	"search.bilibili.com",
	"bilibili.com",
	"tieba.baidu.com",
	"xiaoheihe.cn",
	"api.xiaoheihe.cn",
}

type cachedSearchEntry struct {
	result    SearchResult
	expiresAt time.Time
}

type cachedThumbEntry struct {
	data        []byte
	contentType string
	expiresAt   time.Time
}

// ArchiveInstaller abstracts modmgr.Manager.ImportArchiveAuto for decoupled testing and progress tracking.
type ArchiveInstaller func(archivePath, origFilename string, meta InstallMeta) (InstallResultSummary, error)

// InstallRequest describes a gallery item to download and install in background.
type InstallRequest struct {
	Source      string `json:"source"`
	ItemID      string `json:"item_id"`
	Title       string `json:"title"`
	Vehicle     string `json:"vehicle"`
	Category    string `json:"category"`
	PageURL     string `json:"page_url"`
	DownloadURL string `json:"download_url"`
	ThumbURL    string `json:"thumb_url"`
}

// Service coordinates gallery providers, short caching, SSRF-safe thumbnail proxying, and background installs.
type Service struct {
	baseDir  string
	offStore *offlinedata.Store
	client   *http.Client

	mu             sync.RWMutex
	providers      map[string]GalleryProvider
	allowTestHosts map[string]bool

	searchCacheMu sync.Mutex
	searchCache   map[string]cachedSearchEntry

	thumbCacheMu sync.Mutex
	thumbCache   map[string]cachedThumbEntry

	jobsMu sync.RWMutex
	jobs   map[string]*InstallJob
	jobSeq atomic.Uint64
}

// NewService constructs a Gallery Service with WT Live, WTLiker, and Nexus Mods providers.
func NewService(baseDir string, offStore *offlinedata.Store) *Service {
	if strings.TrimSpace(baseDir) == "" {
		baseDir = "."
	}
	client := NewExternalHTTPClient(15 * time.Second)
	svc := &Service{
		baseDir:        filepath.Clean(baseDir),
		offStore:       offStore,
		client:         client,
		providers:      make(map[string]GalleryProvider),
		allowTestHosts: make(map[string]bool),
		searchCache:    make(map[string]cachedSearchEntry),
		thumbCache:     make(map[string]cachedThumbEntry),
		jobs:           make(map[string]*InstallJob),
	}
	svc.RegisterProvider(NewWTLiveProvider(client))
	svc.RegisterProvider(NewWTLikerProvider(client))
	svc.RegisterProvider(NewNexusProvider(client))
	return svc
}

// RegisterProvider registers or replaces a GalleryProvider by its Name().
func (s *Service) RegisterProvider(p GalleryProvider) {
	if p == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.providers[strings.ToLower(strings.TrimSpace(p.Name()))] = p
}

// AllowTestHost registers an explicit host:port (for httptest.Server unit tests only).
func (s *Service) AllowTestHost(hostPort string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.allowTestHosts[strings.ToLower(strings.TrimSpace(hostPort))] = true
}

func (s *Service) getProvider(name string) (GalleryProvider, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.providers[strings.ToLower(strings.TrimSpace(name))]
	return p, ok
}

// SearchVehicles delegates to the unified air + ground vehicle catalog.
func (s *Service) SearchVehicles(q string, limit int) []VehicleEntry {
	return SearchVehicles(q, limit, s.offStore)
}

// NormalizeKeywords exposes vehicle keyword normalization.
func (s *Service) NormalizeKeywords(raw string) VehicleKeywords {
	return NormalizeVehicleKeywords(raw, s.offStore)
}

// SearchSource queries a single provider with independent timeout and short in-memory caching.
func (s *Service) SearchSource(ctx context.Context, source, rawQuery, vehicleKey, category string, page int) SearchResult {
	src := strings.ToLower(strings.TrimSpace(source))
	cat := NormalizeCategory(category)
	if page <= 0 {
		page = 1
	}

	prov, ok := s.getProvider(src)
	if !ok {
		return SearchResult{
			Source:      src,
			SourceLabel: src,
			Page:        page,
			Items:       []GalleryItem{},
			Error:       fmt.Sprintf("未知数据源: %s", source),
		}
	}

	kwInput := strings.TrimSpace(vehicleKey)
	if kwInput == "" {
		kwInput = strings.TrimSpace(rawQuery)
	}
	kw := NormalizeVehicleKeywords(kwInput, s.offStore)
	enQ := strings.TrimSpace(rawQuery)
	zhQ := strings.TrimSpace(rawQuery)
	if strings.TrimSpace(vehicleKey) != "" && (enQ == "" || strings.EqualFold(enQ, vehicleKey)) {
		enQ = kw.EnQuery
		zhQ = kw.ZhQuery
	} else if enQ != "" {
		if kw.EnQuery != "" && strings.EqualFold(enQ, vehicleKey) {
			enQ = kw.EnQuery
		}
		if hasCJK(enQ) {
			zhQ = enQ
		} else if kw.ZhQuery != "" && strings.EqualFold(enQ, kw.EnQuery) {
			zhQ = kw.ZhQuery
		}
	}

	q := SearchQuery{
		RawQuery:   strings.TrimSpace(rawQuery),
		VehicleKey: strings.TrimSpace(vehicleKey),
		Category:   cat,
		Page:       page,
		EnKeyword:  enQ,
		ZhKeyword:  zhQ,
		WTLiveTag:  kw.WTLiveTag,
	}

	cacheKey := fmt.Sprintf("%s|%s|%s|%s|%d", src, cat, strings.ToLower(q.EnKeyword), strings.ToLower(q.ZhKeyword), page)
	s.searchCacheMu.Lock()
	if ent, ok := s.searchCache[cacheKey]; ok && time.Now().Before(ent.expiresAt) {
		s.searchCacheMu.Unlock()
		cached := ent.result
		cached.Cached = true
		return cached
	}
	s.searchCacheMu.Unlock()

	res, err := prov.Search(ctx, q)
	if res.Source == "" {
		res.Source = prov.Name()
	}
	if res.SourceLabel == "" {
		res.SourceLabel = prov.Label()
	}
	if res.Items == nil {
		res.Items = []GalleryItem{}
	}
	if err != nil && res.Error == "" {
		res.Error = err.Error()
	}
	if res.FallbackURL == "" {
		fbQ := firstNonEmpty(res.QueryUsed, q.EnKeyword, q.RawQuery)
		if src == "wtliker" {
			fbQ = firstNonEmpty(q.ZhKeyword, q.EnKeyword, q.RawQuery)
		}
		res.FallbackURL = BuildSourceFallbackURL(src, cat, fbQ)
	}

	for i := range res.Items {
		if res.Items[i].Category == "" {
			res.Items[i].Category = cat
		}
		if res.Items[i].Source == "" {
			res.Items[i].Source = src
		}
		if res.Items[i].ThumbURL != "" {
			res.Items[i].ThumbProxyURL = fmt.Sprintf("/api/mods/gallery/thumb?url=%s&source=%s", url.QueryEscape(res.Items[i].ThumbURL), url.QueryEscape(src))
		}
	}

	if res.Error == "" {
		s.searchCacheMu.Lock()
		if len(s.searchCache) >= maxSearchCache {
			now := time.Now()
			for k, v := range s.searchCache {
				if now.After(v.expiresAt) {
					delete(s.searchCache, k)
				}
			}
			if len(s.searchCache) >= maxSearchCache {
				s.searchCache = make(map[string]cachedSearchEntry)
			}
		}
		s.searchCache[cacheKey] = cachedSearchEntry{
			result:    res,
			expiresAt: time.Now().Add(searchCacheTTL),
		}
		s.searchCacheMu.Unlock()
	}
	return res
}

// SearchConcurrent queries multiple sources concurrently; slow/failing sources never block fast ones.
func (s *Service) SearchConcurrent(ctx context.Context, sources []string, rawQuery, vehicleKey, category string, page int) []SearchResult {
	if len(sources) == 0 {
		sources = []string{"wtlive", "nexus"}
	}
	results := make([]SearchResult, len(sources))
	var wg sync.WaitGroup
	for i, src := range sources {
		wg.Add(1)
		go func(idx int, name string) {
			defer wg.Done()
			results[idx] = s.SearchSource(ctx, name, rawQuery, vehicleKey, category, page)
		}(i, src)
	}
	wg.Wait()
	return results
}

func hostMatchesWhitelist(host string, list []string) bool {
	low := strings.ToLower(strings.TrimSpace(host))
	if low == "" {
		return false
	}
	for _, allowed := range list {
		if low == allowed || strings.HasSuffix(low, "."+allowed) {
			return true
		}
	}
	return false
}

// ValidateMediaURL checks that an external image/download URL is HTTP(S), non-loopback/non-private, and whitelisted.
func (s *Service) ValidateMediaURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil || u.Host == "" {
		return nil, fmt.Errorf("%w: 无效 URL", ErrBlockedURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: 仅支持 http/https", ErrBlockedURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: 禁止携带认证信息", ErrBlockedURL)
	}

	s.mu.RLock()
	testAllowed := s.allowTestHosts[strings.ToLower(u.Host)]
	s.mu.RUnlock()
	if testAllowed {
		return u, nil
	}

	hostname := strings.ToLower(u.Hostname())
	if hostname == "localhost" || strings.HasSuffix(hostname, ".local") {
		return nil, fmt.Errorf("%w: 禁止访问本地主机", ErrBlockedURL)
	}
	if ip := net.ParseIP(hostname); ip != nil {
		return nil, fmt.Errorf("%w: 禁止直接访问 IP 地址", ErrBlockedURL)
	}
	if !hostMatchesWhitelist(hostname, allowedMediaHosts) {
		return nil, fmt.Errorf("%w: 域名 %q 不在白名单中", ErrBlockedURL, hostname)
	}
	return u, nil
}

// ValidateExternalOpenURL validates URLs before invoking system default browser.
func ValidateExternalOpenURL(rawURL string) (*url.URL, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u == nil || u.Host == "" {
		return nil, fmt.Errorf("%w: 无效外链", ErrBlockedURL)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return nil, fmt.Errorf("%w: 仅支持 http/https 外链", ErrBlockedURL)
	}
	if u.User != nil {
		return nil, fmt.Errorf("%w: 外链禁止携带认证信息", ErrBlockedURL)
	}
	hostname := strings.ToLower(u.Hostname())
	if net.ParseIP(hostname) != nil || hostname == "localhost" {
		return nil, fmt.Errorf("%w: 禁止打开内网或 IP 地址", ErrBlockedURL)
	}
	if !hostMatchesWhitelist(hostname, allowedOpenExternalHosts) {
		return nil, fmt.Errorf("%w: 外链域名 %q 不在白名单中", ErrBlockedURL, hostname)
	}
	return u, nil
}

func refererForSource(source string) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case "wtliker":
		return "https://wtliker.com/"
	case "nexus":
		return "https://www.nexusmods.com/"
	default:
		return "https://live.warthunder.com/"
	}
}

func (s *Service) newRedirectSafeClient(timeout time.Duration) *http.Client {
	baseTransport := s.client.Transport
	return &http.Client{
		Timeout:   timeout,
		Transport: baseTransport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 4 {
				return errors.New("重定向次数过多")
			}
			if _, err := s.ValidateMediaURL(req.URL.String()); err != nil {
				return err
			}
			return nil
		},
	}
}

// FetchThumbnail safely proxies an external mod thumbnail image with Referer injection and memory caching.
func (s *Service) FetchThumbnail(ctx context.Context, rawURL, source string) ([]byte, string, error) {
	u, err := s.ValidateMediaURL(rawURL)
	if err != nil {
		return nil, "", err
	}
	key := u.String()

	s.thumbCacheMu.Lock()
	if ent, ok := s.thumbCache[key]; ok && time.Now().Before(ent.expiresAt) {
		s.thumbCacheMu.Unlock()
		return ent.data, ent.contentType, nil
	}
	s.thumbCacheMu.Unlock()

	cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	req, err := http.NewRequestWithContext(cctx, http.MethodGet, key, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Referer", refererForSource(source))
	req.Header.Set("Accept", "image/avif,image/webp,image/apng,image/*,*/*;q=0.8")
	req.Header.Set("User-Agent", defaultGalleryUA)

	cl := s.newRedirectSafeClient(10 * time.Second)
	resp, err := cl.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", fmt.Errorf("缩略图加载失败 (HTTP %d)", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThumbBytes+1))
	if err != nil {
		return nil, "", err
	}
	if int64(len(data)) > maxThumbBytes {
		return nil, "", errors.New("缩略图超过 5MB 限制")
	}

	ct := strings.ToLower(strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0]))
	if !strings.HasPrefix(ct, "image/") {
		detected := http.DetectContentType(data)
		if !strings.HasPrefix(detected, "image/") {
			return nil, "", fmt.Errorf("响应内容不是有效图片 (%s)", ct)
		}
		ct = detected
	}

	s.thumbCacheMu.Lock()
	if len(s.thumbCache) >= maxThumbEntries {
		now := time.Now()
		for k, v := range s.thumbCache {
			if now.After(v.expiresAt) {
				delete(s.thumbCache, k)
			}
		}
		if len(s.thumbCache) >= maxThumbEntries {
			s.thumbCache = make(map[string]cachedThumbEntry)
		}
	}
	s.thumbCache[key] = cachedThumbEntry{
		data:        data,
		contentType: ct,
		expiresAt:   time.Now().Add(thumbCacheTTL),
	}
	s.thumbCacheMu.Unlock()
	return data, ct, nil
}

// StartInstallJob downloads a gallery archive in background and hands it to ArchiveInstaller.
func (s *Service) StartInstallJob(req InstallRequest, installer ArchiveInstaller) (InstallJob, error) {
	if installer == nil {
		return InstallJob{}, errors.New("未配置本地安装处理器")
	}
	src := strings.ToLower(strings.TrimSpace(req.Source))
	if src == "" {
		src = "wtlive"
	}
	cat := NormalizeCategory(req.Category)
	dlURL := strings.TrimSpace(req.DownloadURL)
	pageURL := strings.TrimSpace(req.PageURL)

	if dlURL == "" && !(src == "wtlive" && pageURL != "") {
		return InstallJob{}, errors.New("该资源缺少直链下载地址，请点击「打开原页下载」")
	}
	if dlURL != "" {
		if _, err := s.ValidateMediaURL(dlURL); err != nil {
			return InstallJob{}, err
		}
	} else if pageURL != "" {
		if _, err := s.ValidateMediaURL(pageURL); err != nil {
			return InstallJob{}, err
		}
	}

	itemID := strings.TrimSpace(req.ItemID)
	if itemID != "" {
		s.jobsMu.RLock()
		for _, existing := range s.jobs {
			if existing != nil && !existing.Done && strings.EqualFold(existing.Source, src) && existing.ItemID == itemID {
				cp := *existing
				if existing.Result != nil {
					rCopy := *existing.Result
					cp.Result = &rCopy
				}
				s.jobsMu.RUnlock()
				return cp, nil
			}
		}
		s.jobsMu.RUnlock()
	}

	seq := s.jobSeq.Add(1)
	jobID := fmt.Sprintf("gal_%d_%d", time.Now().Unix(), seq)
	now := time.Now().Format(time.RFC3339)
	job := &InstallJob{
		JobID:     jobID,
		Source:    src,
		ItemID:    itemID,
		Title:     strings.TrimSpace(req.Title),
		Category:  cat,
		Stage:     "queued",
		Message:   "准备下载模组压缩包…",
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.jobsMu.Lock()
	s.jobs[jobID] = job
	s.jobsMu.Unlock()

	go s.runInstallJob(jobID, req, src, cat, installer)
	return *job, nil
}

// GetInstallJob returns a snapshot of a background gallery install job.
func (s *Service) GetInstallJob(jobID string) (InstallJob, bool) {
	s.jobsMu.RLock()
	defer s.jobsMu.RUnlock()
	j, ok := s.jobs[strings.TrimSpace(jobID)]
	if !ok || j == nil {
		return InstallJob{}, false
	}
	cp := *j
	if j.Result != nil {
		rCopy := *j.Result
		cp.Result = &rCopy
	}
	return cp, true
}

func (s *Service) updateJob(jobID string, fn func(j *InstallJob)) {
	s.jobsMu.Lock()
	defer s.jobsMu.Unlock()
	if j, ok := s.jobs[jobID]; ok && j != nil {
		fn(j)
		j.UpdatedAt = time.Now().Format(time.RFC3339)
	}
}

func (s *Service) runInstallJob(jobID string, req InstallRequest, src, cat string, installer ArchiveInstaller) {
	fail := func(err error) {
		s.updateJob(jobID, func(j *InstallJob) {
			j.Stage = "failed"
			j.Error = err.Error()
			j.Message = err.Error()
			j.Done = true
		})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
	defer cancel()

	dlURL := strings.TrimSpace(req.DownloadURL)
	if dlURL == "" && src == "wtlive" && strings.TrimSpace(req.PageURL) != "" {
		s.updateJob(jobID, func(j *InstallJob) {
			j.Stage = "resolving"
			j.ProgressPct = 5
			j.Message = "正在解析 WT Live 下载直链…"
		})
		if prov, ok := s.getProvider("wtlive"); ok {
			if wp, okWP := prov.(*WTLiveProvider); okWP {
				resolved, err := wp.ResolveDownloadURL(ctx, req.PageURL)
				if err != nil {
					fail(err)
					return
				}
				dlURL = resolved
			}
		}
	}

	if _, err := s.ValidateMediaURL(dlURL); err != nil {
		fail(err)
		return
	}

	s.updateJob(jobID, func(j *InstallJob) {
		j.Stage = "downloading"
		j.ProgressPct = 10
		j.Message = "正在下载压缩包…"
	})

	httpReq, err := http.NewRequestWithContext(ctx, http.MethodGet, dlURL, nil)
	if err != nil {
		fail(err)
		return
	}
	httpReq.Header.Set("Referer", refererForSource(src))
	httpReq.Header.Set("User-Agent", defaultGalleryUA)

	cl := s.newRedirectSafeClient(4 * time.Minute)
	resp, err := cl.Do(httpReq)
	if err != nil {
		fail(fmt.Errorf("下载失败: %w", err))
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		fail(fmt.Errorf("下载失败 (HTTP %d)", resp.StatusCode))
		return
	}

	tmpDir := filepath.Join(s.baseDir, "_backup")
	_ = os.MkdirAll(tmpDir, 0o755)
	f, err := os.CreateTemp(tmpDir, "gallery_dl_*.tmp")
	if err != nil {
		fail(err)
		return
	}
	tmpPath := f.Name()
	defer os.Remove(tmpPath)

	total := resp.ContentLength
	s.updateJob(jobID, func(j *InstallJob) {
		j.TotalBytes = total
	})

	buf := make([]byte, 64*1024)
	var written int64
	lastPct := 10
	lastReportedBytes := int64(0)
	lastUpdateAt := time.Now()
	formatProgressMsg := func(w, t int64) string {
		if t > 0 {
			return fmt.Sprintf("下载中 %.1f / %.1f MB", float64(w)/(1024*1024), float64(t)/(1024*1024))
		}
		if w > 0 {
			return fmt.Sprintf("下载中 %.1f MB", float64(w)/(1024*1024))
		}
		return "正在下载压缩包…"
	}
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			written += int64(n)
			if written > maxDownloadBytes {
				_ = f.Close()
				fail(fmt.Errorf("下载文件超过大小限制 (%d MB)", maxDownloadBytes>>20))
				return
			}
			if _, wErr := f.Write(buf[:n]); wErr != nil {
				_ = f.Close()
				fail(wErr)
				return
			}
			pct := 15
			if total > 0 {
				pct = 10 + int(float64(written)/float64(total)*72.0)
				if pct > 82 {
					pct = 82
				}
			} else {
				pct = 15 + int(written/(1024*1024))
				if pct > 78 {
					pct = 78
				}
			}
			nowTick := time.Now()
			if pct != lastPct || written-lastReportedBytes >= 256*1024 || nowTick.Sub(lastUpdateAt) >= 200*time.Millisecond {
				lastPct = pct
				lastReportedBytes = written
				lastUpdateAt = nowTick
				s.updateJob(jobID, func(j *InstallJob) {
					j.DownloadedBytes = written
					j.TotalBytes = total
					j.ProgressPct = pct
					j.Message = formatProgressMsg(written, total)
				})
			}
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			fail(fmt.Errorf("读取下载流失败: %w", readErr))
			return
		}
	}
	if err := f.Close(); err != nil {
		fail(err)
		return
	}

	origName := guessDownloadFilename(resp, dlURL, req.Title)
	s.updateJob(jobID, func(j *InstallJob) {
		j.Stage = "installing"
		j.ProgressPct = 88
		j.DownloadedBytes = written
		j.TotalBytes = total
		j.Message = "解压安装中…"
	})

	var previewData []byte
	var previewCT string
	if thumbURL := strings.TrimSpace(req.ThumbURL); thumbURL != "" && (cat == CategorySkin || cat == "") {
		tCtx, tCancel := context.WithTimeout(ctx, 8*time.Second)
		if data, ct, errThumb := s.FetchThumbnail(tCtx, thumbURL, src); errThumb == nil && len(data) > 0 {
			previewData = data
			previewCT = ct
		}
		tCancel()
	}

	summary, err := installer(tmpPath, origName, InstallMeta{
		Source:      src,
		ItemID:      strings.TrimSpace(req.ItemID),
		Title:       strings.TrimSpace(req.Title),
		Vehicle:     strings.TrimSpace(req.Vehicle),
		Category:    cat,
		PageURL:     strings.TrimSpace(req.PageURL),
		ThumbURL:    strings.TrimSpace(req.ThumbURL),
		PreviewData: previewData,
		PreviewCT:   previewCT,
	})
	if err != nil {
		fail(err)
		return
	}

	s.updateJob(jobID, func(j *InstallJob) {
		j.Stage = "done"
		j.ProgressPct = 100
		j.Message = summary.Message
		j.Result = &summary
		j.Done = true
	})
}

func guessDownloadFilename(resp *http.Response, dlURL, title string) string {
	if resp != nil {
		cd := resp.Header.Get("Content-Disposition")
		if idx := strings.Index(strings.ToLower(cd), "filename="); idx >= 0 {
			fn := strings.Trim(cd[idx+len("filename="):], ` "'`)
			if semi := strings.Index(fn, ";"); semi >= 0 {
				fn = strings.Trim(fn[:semi], ` "'`)
			}
			if fn != "" {
				return filepath.Base(fn)
			}
		}
	}
	if u, err := url.Parse(dlURL); err == nil {
		base := filepath.Base(u.Path)
		low := strings.ToLower(base)
		if strings.HasSuffix(low, ".zip") || strings.HasSuffix(low, ".7z") || strings.HasSuffix(low, ".rar") || strings.HasSuffix(low, ".blk") {
			return base
		}
	}
	name := strings.TrimSpace(title)
	if name == "" {
		name = "wt_mod"
	}
	return name + ".zip"
}
