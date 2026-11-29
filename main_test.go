package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"wt-tactical-map/internal/history"
	"wt-tactical-map/internal/hotkeys"
	"wt-tactical-map/internal/netprobe"
	"wt-tactical-map/internal/store"
	"wt-tactical-map/internal/wtclient"
)

func newTestServerCtx(t *testing.T) *serverCtx {
	t.Helper()
	tmpDir := t.TempDir()
	rs, err := store.NewRouteStore(tmpDir, EmbeddedRoutesConfig)
	if err != nil {
		t.Fatalf("NewRouteStore failed: %v", err)
	}
	cfg := wtclient.DefaultAppConfig()
	client := wtclient.NewClient(cfg, rs, true)
	return &serverCtx{
		appCfg:       cfg,
		routeStore:   rs,
		historyStore: history.NewStore(rs.RoutesDir),
		wtClient:     client,
		targetCtrl:   hotkeys.NewTargetControlQueue(),
		devMode:      false,
		baseDir:      tmpDir,
		httpClient:   &http.Client{},
		presetCache:  make(map[string]cachedPresetImg),
		inflight:     make(map[string]chan struct{}),
		assetCache:   make(map[string]cachedAsset),
		listenHost:   "0.0.0.0",
		listenPort:   8123,
	}
}

func gunzipBody(t *testing.T, body []byte) []byte {
	t.Helper()
	gr, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		t.Fatalf("gzip.NewReader failed: %v", err)
	}
	defer gr.Close()
	out, err := io.ReadAll(gr)
	if err != nil {
		t.Fatalf("gzip read failed: %v", err)
	}
	return out
}

func TestStaticAssetsGzipAndETag(t *testing.T) {
	srv := newTestServerCtx(t)

	// 1. JS asset should return gzip + ETag + max-age=600
	req := httptest.NewRequest(http.MethodGet, "/js/app.js", nil)
	req.Header.Set("Accept-Encoding", "gzip, deflate, br")
	rec := httptest.NewRecorder()
	srv.handleHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /js/app.js, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected gzip Content-Encoding, got %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("expected Cache-Control no-cache, got %q", got)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected non-empty ETag for /js/app.js")
	}
	plain := gunzipBody(t, rec.Body.Bytes())
	if !strings.Contains(string(plain), "TacticalCanvas") {
		t.Fatalf("decompressed /js/app.js does not contain expected symbol")
	}

	// 2. Conditional GET with If-None-Match should return 304
	req304 := httptest.NewRequest(http.MethodGet, "/js/app.js", nil)
	req304.Header.Set("Accept-Encoding", "gzip")
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	srv.handleHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 Not Modified, got %d", rec304.Code)
	}
	if rec304.Body.Len() != 0 {
		t.Fatalf("expected empty body for 304, got %d bytes", rec304.Body.Len())
	}

	// 3. index.html should use no-cache + ETag + gzip + 304
	reqHTML := httptest.NewRequest(http.MethodGet, "/", nil)
	reqHTML.Header.Set("Accept-Encoding", "gzip")
	recHTML := httptest.NewRecorder()
	srv.handleHTTP(recHTML, reqHTML)
	if recHTML.Code != http.StatusOK {
		t.Fatalf("expected 200 for /, got %d", recHTML.Code)
	}
	if got := recHTML.Header().Get("Cache-Control"); got != "no-cache" {
		t.Fatalf("expected no-cache for index.html, got %q", got)
	}
	if got := recHTML.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected gzip for index.html, got %q", got)
	}
	htmlETag := recHTML.Header().Get("ETag")
	reqHTML304 := httptest.NewRequest(http.MethodGet, "/index.html", nil)
	reqHTML304.Header.Set("If-None-Match", "W/"+htmlETag)
	recHTML304 := httptest.NewRecorder()
	srv.handleHTTP(recHTML304, reqHTML304)
	if recHTML304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for index.html with weak ETag match, got %d", recHTML304.Code)
	}
}

func TestRoutesJSONCompressionETagAndInvalidation(t *testing.T) {
	srv := newTestServerCtx(t)

	req := httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	srv.handleHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/routes, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "gzip" {
		t.Fatalf("expected gzip for /api/routes, got %q", got)
	}
	etag1 := rec.Header().Get("ETag")
	if etag1 == "" {
		t.Fatalf("expected ETag for /api/routes")
	}

	raw := gunzipBody(t, rec.Body.Bytes())
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		t.Fatalf("unmarshal /api/routes failed: %v", err)
	}
	if _, ok := payload["config"]; !ok {
		t.Fatalf("expected config field in /api/routes")
	}

	// Second request with If-None-Match should return 304
	req304 := httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	req304.Header.Set("Accept-Encoding", "gzip")
	req304.Header.Set("If-None-Match", etag1)
	rec304 := httptest.NewRecorder()
	srv.handleHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for /api/routes, got %d", rec304.Code)
	}

	// Saving a map should invalidate routes cache and change ETag
	saveBody := `{"map_id":"test_mobile_map","name":"测试地图"}`
	reqCreate := httptest.NewRequest(http.MethodPost, "/api/maps/create", strings.NewReader(saveBody))
	recCreate := httptest.NewRecorder()
	srv.handleHTTP(recCreate, reqCreate)
	if recCreate.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/maps/create, got %d (%s)", recCreate.Code, recCreate.Body.String())
	}

	reqAfter := httptest.NewRequest(http.MethodGet, "/api/routes", nil)
	reqAfter.Header.Set("Accept-Encoding", "gzip")
	reqAfter.Header.Set("If-None-Match", etag1)
	recAfter := httptest.NewRecorder()
	srv.handleHTTP(recAfter, reqAfter)
	if recAfter.Code != http.StatusOK {
		t.Fatalf("expected 200 after cache invalidation, got %d", recAfter.Code)
	}
	if recAfter.Header().Get("ETag") == etag1 {
		t.Fatalf("expected ETag to change after /api/maps/create")
	}
}

func TestMapImageCachingAndNoDoubleCompress(t *testing.T) {
	srv := newTestServerCtx(t)

	// Ensure preset mock_tactical_arena exists in routes_config and test /api/preset_map_img
	_, _ = srv.routeStore.CreateMap("mock_tactical_arena", "模拟战术演习场", "", nil)

	req := httptest.NewRequest(http.MethodGet, "/api/preset_map_img?map_id=mock_tactical_arena", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	rec := httptest.NewRecorder()
	srv.handleHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for preset_map_img, got %d", rec.Code)
	}
	if got := rec.Header().Get("Content-Encoding"); got != "" {
		t.Fatalf("expected no gzip Content-Encoding for raster image, got %q", got)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=86400" {
		t.Fatalf("expected Cache-Control public, max-age=86400, got %q", got)
	}
	etag := rec.Header().Get("ETag")
	if etag == "" {
		t.Fatalf("expected ETag for preset_map_img")
	}

	req304 := httptest.NewRequest(http.MethodGet, "/api/preset_map_img?map_id=mock_tactical_arena", nil)
	req304.Header.Set("If-None-Match", etag)
	rec304 := httptest.NewRecorder()
	srv.handleHTTP(rec304, req304)
	if rec304.Code != http.StatusNotModified {
		t.Fatalf("expected 304 for preset_map_img, got %d", rec304.Code)
	}
}

func TestHTTPHelpersAndLANClassification(t *testing.T) {
	if clientAcceptsGzip(httptest.NewRequest(http.MethodGet, "/", nil)) {
		t.Fatalf("empty Accept-Encoding should not accept gzip")
	}
	reqNoGzip := httptest.NewRequest(http.MethodGet, "/", nil)
	reqNoGzip.Header.Set("Accept-Encoding", "br, gzip;q=0")
	if clientAcceptsGzip(reqNoGzip) {
		t.Fatalf("gzip;q=0 should not accept gzip")
	}
	reqGzip := httptest.NewRequest(http.MethodGet, "/", nil)
	reqGzip.Header.Set("Accept-Encoding", "deflate, gzip;q=0.8")
	if !clientAcceptsGzip(reqGzip) {
		t.Fatalf("gzip;q=0.8 should accept gzip")
	}

	if !etagMatches(`"a", W/"b"`, `"b"`) {
		t.Fatalf("expected etagMatches to match weak etag in list")
	}
	if etagMatches(`"a"`, `"b"`) {
		t.Fatalf("expected etagMatches not to match different etags")
	}

	k, lbl := netprobe.ClassifyWithContext("Local Area Connection* 10", "192.168.1.100", true, true)
	if k != "hotspot" || lbl != "热点" {
		t.Fatalf("expected hotspot classification, got %s/%s", k, lbl)
	}
	kIdle, _ := netprobe.ClassifyWithContext("Local Area Connection* 10", "192.168.1.100", false, false)
	if kIdle != "virtual" {
		t.Fatalf("idle Wi-Fi Direct should be virtual, got %s", kIdle)
	}
	k2, lbl2 := classifyLANKind("Remote NDIS based Internet Sharing Device", "192.168.1.130")
	if k2 != "usb" || lbl2 != "USB共享" {
		t.Fatalf("expected usb classification, got %s/%s", k2, lbl2)
	}
}
