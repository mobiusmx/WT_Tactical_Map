package gallery

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

func TestNormalizeVehicleKeywordsAndSearch(t *testing.T) {
	baseDir := t.TempDir()
	dataDir := filepath.Join(baseDir, "data")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatal(err)
	}
	specJSON := `{
  "aircraft": {
    "f_16c": {
      "model_key": "f_16c",
      "raw_id": "f_16c",
      "category": "fixed_wing",
      "country": "usa",
      "name_en": "F-16C",
      "name_zh": "F-16C 战隼",
      "br_rb": 13.7
    }
  }
}`
	if err := os.WriteFile(filepath.Join(dataDir, "aircraft_specs.json"), []byte(specJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	offStore := offlinedata.NewStore(baseDir)

	kwAir := NormalizeVehicleKeywords("fa_18c_late", offStore)
	if kwAir.EnQuery != "F/A-18C" || kwAir.WTLiveTag != "fa18c" {
		t.Fatalf("unexpected fa_18c_late keywords: %+v", kwAir)
	}

	kwTank := NormalizeVehicleKeywords("us_m1a1_hc", offStore)
	if kwTank.EnQuery != "M1A1 HC" || kwTank.Army != "ground" {
		t.Fatalf("unexpected us_m1a1_hc keywords: %+v", kwTank)
	}

	kwF16 := NormalizeVehicleKeywords("f_16c", offStore)
	if kwF16.EnQuery != "F-16C" || !strings.Contains(kwF16.ZhQuery, "F-16C") {
		t.Fatalf("unexpected f_16c keywords: %+v", kwF16)
	}

	list := SearchVehicles("m1a1", 20, offStore)
	if len(list) == 0 {
		t.Fatal("expected ground vehicle search results for m1a1")
	}
	airList := SearchVehicles("F-16C", 20, offStore)
	if len(airList) == 0 {
		t.Fatal("expected aircraft search results for F-16C")
	}
}

func TestWTLiveWTLikerNexusProvidersAndTimeoutIsolation(t *testing.T) {
	// 1. Mock WT Live (JSON feed)
	wtLiveSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/feed/get_regular/" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"list": [
					{
						"id": 99123,
						"title": "F/A-18C Jolly Rogers",
						"nickname": "AcePainter",
						"thumb": "/uploads/thumb99123.jpg",
						"url": "/post/99123/en/",
						"download_url": "/dl/abc123hash/",
						"likes": 42,
						"downloads": 310
					}
				]
			}`))
			return
		}
		http.NotFound(w, r)
	}))
	defer wtLiveSrv.Close()

	// 2. Mock WTLiker (HTML XenForo with one direct zip and one Baidu netdisk)
	wtLikerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`
			<div class="structItem">
				<a href="/resources/fa18c-anime.101/">F/A-18C 碧蓝涂装</a>
				<a class="username">中文作者</a>
				<img src="/data/thumb_101.png" />
				<a href="/attachments/fa18c_anime.zip">直下</a>
			</div>
			<div class="structItem">
				<a href="/resources/fa18c-netdisk.102/">F/A-18C 历史涂装</a>
				<a class="username">搬运工</a>
				<img src="/data/thumb_102.jpg" />
				<a href="https://pan.baidu.com/s/123456.zip">百度网盘</a>
			</div>
		`))
	}))
	defer wtLikerSrv.Close()

	// 3. Mock Nexus (slow server to verify independent timeout does NOT block fast providers)
	nexusSlowSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(250 * time.Millisecond)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"results": []any{}})
	}))
	defer nexusSlowSrv.Close()

	svc := NewService(t.TempDir(), nil)
	svc.RegisterProvider(&WTLiveProvider{BaseURL: wtLiveSrv.URL, Client: wtLiveSrv.Client(), Timeout: 2 * time.Second})
	svc.RegisterProvider(&WTLikerProvider{BaseURL: wtLikerSrv.URL, Client: wtLikerSrv.Client(), Timeout: 2 * time.Second})
	svc.RegisterProvider(&NexusProvider{SearchBaseURL: nexusSlowSrv.URL, WebBaseURL: nexusSlowSrv.URL, Client: nexusSlowSrv.Client(), Timeout: 60 * time.Millisecond})

	t0 := time.Now()
	results := svc.SearchConcurrent(context.Background(), []string{"wtlive", "wtliker", "nexus"}, "F/A-18C", "fa_18c_late", "skin", 1)
	elapsed := time.Since(t0)
	if elapsed > 200*time.Millisecond {
		t.Fatalf("expected concurrent search to finish quickly on 60ms nexus timeout, took %v", elapsed)
	}
	if len(results) != 3 {
		t.Fatalf("expected 3 provider results, got %d", len(results))
	}

	// Verify WT Live
	if results[0].Error != "" || len(results[0].Items) != 1 {
		t.Fatalf("unexpected WT Live result: %+v", results[0])
	}
	if !results[0].Items[0].CanDirectInstall || !strings.HasSuffix(results[0].Items[0].DownloadURL, "/dl/abc123hash/") {
		t.Fatalf("expected WT Live direct download item, got %+v", results[0].Items[0])
	}

	// Verify WTLiker (101 direct zip = true, 102 baidu netdisk = false)
	if results[1].Error != "" || len(results[1].Items) != 2 {
		t.Fatalf("unexpected WTLiker result: %+v", results[1])
	}
	if !results[1].Items[0].CanDirectInstall {
		t.Fatalf("expected local WTLiker .zip item to be direct installable: %+v", results[1].Items[0])
	}
	if results[1].Items[1].CanDirectInstall || results[1].Items[1].DownloadURL != "" {
		t.Fatalf("expected Baidu netdisk item to disallow direct install: %+v", results[1].Items[1])
	}

	// Verify Nexus timed out cleanly without failing others
	if results[2].Error == "" {
		t.Fatalf("expected Nexus timeout error, got %+v", results[2])
	}
}

func TestThumbnailProxySSRFAndCaching(t *testing.T) {
	var hits atomic.Int32
	var gotReferer string
	imgSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		gotReferer = r.Header.Get("Referer")
		if r.URL.Path == "/redirect-evil" {
			http.Redirect(w, r, "http://169.254.169.254/latest/meta-data/", http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		_, _ = w.Write([]byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"))
	}))
	defer imgSrv.Close()

	svc := NewService(t.TempDir(), nil)

	// SSRF blocked cases (before AllowTestHost)
	for _, bad := range []string{
		"http://127.0.0.1:8080/secret.png",
		"http://169.254.169.254/latest/meta-data/",
		"http://localhost:3080/api/status",
		"https://evil.example.com/pic.jpg",
		"file:///C:/Windows/win.ini",
		"https://user:pass@live.warthunder.com/pic.jpg",
	} {
		if _, _, err := svc.FetchThumbnail(context.Background(), bad, "wtlive"); !errors.Is(err, ErrBlockedURL) {
			t.Fatalf("expected ErrBlockedURL for %q, got %v", bad, err)
		}
	}

	// Allow only the mock server host:port for positive & redirect tests
	u, _ := url.Parse(imgSrv.URL)
	svc.AllowTestHost(u.Host)

	// Redirect to metadata IP must be blocked
	if _, _, err := svc.FetchThumbnail(context.Background(), imgSrv.URL+"/redirect-evil", "wtlive"); err == nil {
		t.Fatal("expected redirect to 169.254.169.254 to be blocked")
	}

	// Valid image fetch + Referer + memory cache hit
	data1, ct1, err := svc.FetchThumbnail(context.Background(), imgSrv.URL+"/ok.png", "wtliker")
	if err != nil {
		t.Fatalf("expected valid thumbnail fetch, got %v", err)
	}
	if ct1 != "image/png" || len(data1) == 0 || gotReferer != "https://wtliker.com/" {
		t.Fatalf("unexpected thumb response: ct=%q len=%d referer=%q", ct1, len(data1), gotReferer)
	}
	_, _, err = svc.FetchThumbnail(context.Background(), imgSrv.URL+"/ok.png", "wtliker")
	if err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 { // 1 hit for redirect-evil + 1 hit for ok.png (second ok.png served from cache)
		t.Fatalf("expected second ok.png request to hit memory cache, got hits=%d", hits.Load())
	}
}

func TestSystemAwareProxyBypassesLoopback(t *testing.T) {
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:7890")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:7890")

	reqLocal, _ := http.NewRequest(http.MethodGet, "http://127.0.0.1:8111/map_info.json", nil)
	pu, err := SystemAwareProxy(reqLocal)
	if err != nil || pu != nil {
		t.Fatalf("expected loopback request to bypass proxy, got pu=%v err=%v", pu, err)
	}

	reqExt, _ := http.NewRequest(http.MethodGet, "https://live.warthunder.com/", nil)
	puExt, err := SystemAwareProxy(reqExt)
	if err != nil || puExt == nil || puExt.Host != "127.0.0.1:7890" {
		t.Fatalf("expected external request to inherit HTTP/HTTPS_PROXY, got pu=%v err=%v", puExt, err)
	}
}

func TestWTLiveCandidatesRealJSONAndTagFallback(t *testing.T) {
	candsZTZ := BuildWTLiveSearchCandidates(SearchQuery{EnKeyword: "ZTZ99A", WTLiveTag: "ztz99a"})
	if len(candsZTZ) < 2 || candsZTZ[0] != "#ztz99a" || candsZTZ[1] != "#ztz_99a" {
		t.Fatalf("unexpected ZTZ99A candidates: %v", candsZTZ)
	}
	candsF18 := BuildWTLiveSearchCandidates(SearchQuery{EnKeyword: "F/A-18C", WTLiveTag: "fa18c"})
	hasF18 := false
	for _, c := range candsF18 {
		if c == "#f18c" {
			hasF18 = true
		}
	}
	if candsF18[0] != "#fa18c" || !hasF18 {
		t.Fatalf("unexpected F/A-18C candidates: %v", candsF18)
	}

	var seenSearch []string
	var seenPages []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/feed/get_regular/" {
			http.NotFound(w, r)
			return
		}
		_ = r.ParseForm()
		ss := r.FormValue("searchString")
		pg := r.FormValue("page")
		seenSearch = append(seenSearch, ss)
		seenPages = append(seenPages, pg)
		w.Header().Set("Content-Type", "application/json")
		if ss == "#ztz99a" {
			_, _ = w.Write([]byte(`{"status":"OK","data":{"list":[]}}`))
			return
		}
		if ss == "#ztz_99a" {
			_, _ = w.Write([]byte(`{
				"status":"OK",
				"data":{
					"list":[
						{
							"id": 1250472,
							"language": "en",
							"type": "camouflage",
							"author": {"id": 128, "nickname": "Manstein 1945"},
							"likes": 8,
							"downloads": 54,
							"description": "<p><a href=\"//live.warthunder.com/?q=%23ZTZ99A\" class=\"WTL-Embed-Hashtag\">#ZTZ99A</a></p><p><b>适用于ZTZ-99A的九三阅兵涂装</b><br />Details here</p>",
							"images": [{"src": "https://cdn-live.warthunder.com/uploads/thumb_99a.png"}],
							"file": {"name": "parade_99a.zip", "link": "https://live.warthunder.com/dl/4db97747/", "size": 32538608}
						}
					]
				}
			}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"OK","data":{"list":[]}}`))
	}))
	defer srv.Close()

	svc := NewService(t.TempDir(), nil)
	svc.RegisterProvider(&WTLiveProvider{BaseURL: srv.URL, Client: srv.Client(), Timeout: 2 * time.Second})
	res := svc.SearchSource(context.Background(), "wtlive", "ZTZ99A", "", "skin", 1)
	if res.Error != "" || len(res.Items) != 1 {
		t.Fatalf("expected 1 fallback item, got %+v", res)
	}
	if len(seenPages) == 0 || seenPages[0] != "0" {
		t.Fatalf("expected 0-based page=0 for WT Live API, got %v", seenPages)
	}
	if res.QueryUsed != "#ztz_99a" {
		t.Fatalf("expected QueryUsed=#ztz_99a, got %q (seen=%v)", res.QueryUsed, seenSearch)
	}
	it := res.Items[0]
	if it.Title != "适用于ZTZ-99A的九三阅兵涂装" || it.Author != "Manstein 1945" {
		t.Fatalf("unexpected parsed title/author: %+v", it)
	}
	if it.ThumbURL != "https://cdn-live.warthunder.com/uploads/thumb_99a.png" || it.DownloadURL != "https://live.warthunder.com/dl/4db97747/" {
		t.Fatalf("unexpected thumb/download URL: %+v", it)
	}
	if !it.CanDirectInstall || it.SizeText != "31.0 MB" || len(it.Tags) != 1 || it.Tags[0] != "#ZTZ99A" {
		t.Fatalf("unexpected direct install / size / tags: %+v", it)
	}
}

func TestNexusGraphQLSearchFallbackAndErrorClassification(t *testing.T) {
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Variables map[string]any `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		qVal, _ := body.Variables["q"].(string)
		queries = append(queries, qVal)
		w.Header().Set("Content-Type", "application/json")
		if qVal == "M1A1 HC" {
			_, _ = w.Write([]byte(`{"data":{"mods":{"totalCount":0,"nodes":[]}}}`))
			return
		}
		_, _ = w.Write([]byte(`{
			"data":{
				"mods":{
					"totalCount": 25,
					"nodes":[
						{
							"modId": 2659,
							"name": "M1A1 Azur1",
							"author": "wit2006",
							"pictureUrl": "https://staticdelivery.nexusmods.com/mods/449/images/2659/thumb.jpg",
							"endorsements": 4,
							"downloads": 452
						}
					]
				}
			}
		}`))
	}))
	defer srv.Close()

	svc := NewService(t.TempDir(), nil)
	svc.RegisterProvider(&NexusProvider{SearchBaseURL: srv.URL + "/v2/graphql", WebBaseURL: "https://www.nexusmods.com", Client: srv.Client(), Timeout: 2 * time.Second})
	res := svc.SearchSource(context.Background(), "nexus", "M1A1 HC", "", "skin", 1)
	if res.Error != "" || len(res.Items) != 1 || !res.HasMore {
		t.Fatalf("expected M1A1 fallback result with HasMore=true, got %+v", res)
	}
	if res.QueryUsed != "M1A1" || len(queries) != 2 {
		t.Fatalf("expected fallback from M1A1 HC to M1A1, got QueryUsed=%q queries=%v", res.QueryUsed, queries)
	}
	if res.Items[0].PageURL != "https://www.nexusmods.com/warthunder/mods/2659" {
		t.Fatalf("unexpected page URL: %+v", res.Items[0])
	}

	// API Key error classification
	srvAuth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"message":"Missing API key"}`))
	}))
	defer srvAuth.Close()
	svc.RegisterProvider(&NexusProvider{SearchBaseURL: srvAuth.URL + "/v2/graphql", WebBaseURL: "https://www.nexusmods.com", Client: srvAuth.Client(), Timeout: 2 * time.Second})
	resAuth := svc.SearchSource(context.Background(), "nexus", "ZTZ99A", "", "skin", 1)
	if resAuth.ErrorCode != ErrCodeAPIKeyRequired || resAuth.ErrorShort != "需配置 Key" || !strings.Contains(resAuth.FallbackURL, "nexusmods.com") {
		t.Fatalf("expected api_key_required classification, got %+v", resAuth)
	}
}

func TestWTLikerLoginWallAndErrorClassification(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`<!DOCTYPE html><html id="XF" data-template="login"><div class="blockMessage">您必须登录后才可执行此操作。</div></html>`))
	}))
	defer srv.Close()

	svc := NewService(t.TempDir(), nil)
	svc.RegisterProvider(&WTLikerProvider{BaseURL: srv.URL, Client: srv.Client(), Timeout: 2 * time.Second})
	res := svc.SearchSource(context.Background(), "wtliker", "ZTZ99A", "", "skin", 1)
	if res.ErrorCode != ErrCodeLoginRequired || res.ErrorShort != "需登录查看" {
		t.Fatalf("expected login_required classification, got %+v", res)
	}
	if !strings.Contains(res.FallbackURL, "wtliker.com") {
		t.Fatalf("expected wtliker fallback url, got %q", res.FallbackURL)
	}
	if hits.Load() != 1 {
		t.Fatalf("expected early stop on login_required without hitting second endpoint, hits=%d", hits.Load())
	}

	// Additional error classifier matrix
	hdrCF := http.Header{"Cf-Mitigated": []string{"challenge"}}
	if c, s, _ := ClassifyProviderError("wtliker", http.StatusForbidden, hdrCF, "Just a moment", nil); c != ErrCodeAntibotBlocked || s != "反爬拦截" {
		t.Fatalf("expected antibot_blocked, got %q %q", c, s)
	}
	if c, s, _ := ClassifyProviderError("nexus", http.StatusTooManyRequests, nil, "", nil); c != ErrCodeRateLimited || s != "限流稍后" {
		t.Fatalf("expected rate_limited, got %q %q", c, s)
	}
	if c, s, _ := ClassifyProviderError("wtlive", 0, nil, "", context.DeadlineExceeded); c != ErrCodeTimeout || s != "请求超时" {
		t.Fatalf("expected timeout, got %q %q", c, s)
	}
}

func TestSearchConcurrentDefaultExcludesDeprecatedWTLiker(t *testing.T) {
	var wtLikerHits atomic.Int32
	wtLikerSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wtLikerHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer wtLikerSrv.Close()

	wtLiveSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<html></html>`))
	}))
	defer wtLiveSrv.Close()

	nexusSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer nexusSrv.Close()

	svc := NewService(t.TempDir(), nil)
	svc.RegisterProvider(&WTLiveProvider{BaseURL: wtLiveSrv.URL, Client: wtLiveSrv.Client(), Timeout: 2 * time.Second})
	svc.RegisterProvider(&WTLikerProvider{BaseURL: wtLikerSrv.URL, Client: wtLikerSrv.Client(), Timeout: 2 * time.Second})
	svc.RegisterProvider(&NexusProvider{SearchBaseURL: nexusSrv.URL, WebBaseURL: nexusSrv.URL, Client: nexusSrv.Client(), Timeout: 2 * time.Second})

	results := svc.SearchConcurrent(context.Background(), nil, "F/A-18C", "fa_18c_late", "skin", 1)
	if len(results) != 2 {
		t.Fatalf("expected 2 default concurrent sources (wtlive, nexus), got %d: %+v", len(results), results)
	}
	for _, r := range results {
		if r.Source == "wtliker" {
			t.Fatalf("expected default SearchConcurrent to exclude deprecated wtliker")
		}
	}
	if wtLikerHits.Load() != 0 {
		t.Fatalf("expected 0 requests to wtliker when sources omitted, got %d", wtLikerHits.Load())
	}
}

func TestGalleryInstallJobProgressPreviewAndThumbnailFallback(t *testing.T) {
	pngBytes := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/mod.zip":
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Length", "1024")
			_, _ = w.Write(make([]byte, 1024))
		case "/ok.png":
			w.Header().Set("Content-Type", "image/png")
			_, _ = w.Write(pngBytes)
		case "/fail.png":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	svc := NewService(t.TempDir(), nil)
	u, _ := url.Parse(srv.URL)
	svc.AllowTestHost(u.Host)

	// 1. Success case: archive + cover thumbnail downloaded and passed into InstallMeta
	var gotMeta atomic.Pointer[InstallMeta]
	job1, err := svc.StartInstallJob(InstallRequest{
		Source:      "wtlive",
		ItemID:      "55501",
		Title:       "Test Skin 55501",
		Category:    "skin",
		DownloadURL: srv.URL + "/mod.zip",
		ThumbURL:    srv.URL + "/ok.png",
	}, func(archivePath, origFilename string, meta InstallMeta) (InstallResultSummary, error) {
		m := meta
		gotMeta.Store(&m)
		return InstallResultSummary{Category: "skin", Name: "test_55501", Message: "安装完成"}, nil
	})
	if err != nil {
		t.Fatalf("StartInstallJob 1 failed: %v", err)
	}

	// Dedup active in-flight job for same source+item_id returns same job ID
	jobDup, errDup := svc.StartInstallJob(InstallRequest{
		Source:      "wtlive",
		ItemID:      "55501",
		Title:       "Test Skin 55501",
		Category:    "skin",
		DownloadURL: srv.URL + "/mod.zip",
		ThumbURL:    srv.URL + "/ok.png",
	}, func(archivePath, origFilename string, meta InstallMeta) (InstallResultSummary, error) {
		return InstallResultSummary{}, nil
	})
	if errDup == nil && jobDup.JobID != job1.JobID {
		// Note: if job1 already finished within microseconds before jobDup ran, jobDup may start a new job;
		// only assert equality when job1 wasn't already Done.
		if cur, ok := svc.GetInstallJob(job1.JobID); ok && !cur.Done {
			t.Fatalf("expected active duplicate StartInstallJob to return %q, got %q", job1.JobID, jobDup.JobID)
		}
	}

	deadline := time.Now().Add(3 * time.Second)
	var final1 InstallJob
	for time.Now().Before(deadline) {
		j, ok := svc.GetInstallJob(job1.JobID)
		if ok && j.Done {
			final1 = j
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !final1.Done || final1.Stage != "done" || final1.DownloadedBytes != 1024 || final1.TotalBytes != 1024 {
		t.Fatalf("unexpected final job1: %+v", final1)
	}
	meta1 := gotMeta.Load()
	if meta1 == nil || meta1.ItemID != "55501" || meta1.PreviewCT != "image/png" || len(meta1.PreviewData) != len(pngBytes) {
		t.Fatalf("expected preview bytes passed to installer, got %+v", meta1)
	}

	// 2. Thumbnail HTTP 500 failure must degrade gracefully without blocking main install
	var gotMeta2 atomic.Pointer[InstallMeta]
	job2, err := svc.StartInstallJob(InstallRequest{
		Source:      "wtlive",
		ItemID:      "55502",
		Title:       "Test Skin NoThumb",
		Category:    "skin",
		DownloadURL: srv.URL + "/mod.zip",
		ThumbURL:    srv.URL + "/fail.png",
	}, func(archivePath, origFilename string, meta InstallMeta) (InstallResultSummary, error) {
		m := meta
		gotMeta2.Store(&m)
		return InstallResultSummary{Category: "skin", Name: "test_55502", Message: "安装完成"}, nil
	})
	if err != nil {
		t.Fatalf("StartInstallJob 2 failed: %v", err)
	}
	deadline2 := time.Now().Add(3 * time.Second)
	var final2 InstallJob
	for time.Now().Before(deadline2) {
		j, ok := svc.GetInstallJob(job2.JobID)
		if ok && j.Done {
			final2 = j
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !final2.Done || final2.Stage != "done" {
		t.Fatalf("expected thumbnail failure not to block main install, got %+v", final2)
	}
	if m2 := gotMeta2.Load(); m2 == nil || len(m2.PreviewData) != 0 {
		t.Fatalf("expected empty PreviewData when thumbnail fails, got %+v", m2)
	}
}
