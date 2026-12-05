package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wt-tactical-map/internal/aihub"
	"wt-tactical-map/internal/airloadout"
	"wt-tactical-map/internal/history"
	"wt-tactical-map/internal/hotkeys"
	"wt-tactical-map/internal/netprobe"
	"wt-tactical-map/internal/overlay"
	"wt-tactical-map/internal/store"
	"wt-tactical-map/internal/uistate"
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
	hub := aihub.NewHub(rs.RoutesDir)
	airLoadouts := airloadout.NewStore(tmpDir)
	uiSt := uistate.NewStore(rs.RoutesDir, uistate.DefaultUIState())
	attachAirEnvelopeResolver(client, airLoadouts, nil, uiSt)
	hist := history.NewStore(rs.RoutesDir)
	hist.SetAIHub(hub)
	return &serverCtx{
		appCfg:       cfg,
		routeStore:   rs,
		historyStore: hist,
		aiHub:        hub,
		airLoadouts:  airLoadouts,
		wtClient:     client,
		targetCtrl:   hotkeys.NewTargetControlQueue(),
		overlayMgr:   overlay.NewManager(tmpDir, rs.RoutesDir),
		uiStore:      uiSt,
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

func TestSSEStreamEndpoint_ServesLatestFrame(t *testing.T) {
	srv := newTestServerCtx(t)
	ctx, cancel := context.WithCancel(context.Background())
	req := httptest.NewRequest(http.MethodGet, "/api/stream", nil).WithContext(ctx)
	rec := httptest.NewRecorder()

	done := make(chan struct{})
	go func() {
		srv.handleHTTP(rec, req)
		close(done)
	}()

	// Cancel shortly after initial latest frame is flushed
	cancel()
	<-done

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for /api/stream, got %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream Content-Type, got %q", ct)
	}
	body := rec.Body.String()
	if !strings.Contains(body, "event: state") || !strings.Contains(body, `"state_seq"`) || !strings.Contains(body, `"tactical_danger"`) {
		t.Fatalf("expected SSE state frame with state_seq and tactical_danger, got %q", body)
	}
}

func TestOverlayEndpoints(t *testing.T) {
	srv := newTestServerCtx(t)

	// 1. GET /api/overlay/status
	req := httptest.NewRequest(http.MethodGet, "/api/overlay/status", nil)
	rec := httptest.NewRecorder()
	srv.handleHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/overlay/status expected 200, got %d", rec.Code)
	}
	var snap overlay.OverlaySnapshot
	if err := json.Unmarshal(rec.Body.Bytes(), &snap); err != nil {
		t.Fatalf("unmarshal status failed: %v", err)
	}
	if snap.Config.CompassFovDeg != 120 {
		t.Fatalf("expected default compass_fov_deg 120, got %d", snap.Config.CompassFovDeg)
	}

	// 2. POST /api/overlay/config
	cfgReq := httptest.NewRequest(http.MethodPost, "/api/overlay/config", strings.NewReader(`{"compass_fov_deg":135,"compass_offset_y":52}`))
	cfgRec := httptest.NewRecorder()
	srv.handleHTTP(cfgRec, cfgReq)
	if cfgRec.Code != http.StatusOK {
		t.Fatalf("POST /api/overlay/config expected 200, got %d", cfgRec.Code)
	}

	// 3. POST /api/overlay/achievement
	achReq := httptest.NewRequest(http.MethodPost, "/api/overlay/achievement", strings.NewReader(`{"tier":"legendary","title":"核弹就绪","subtitle":"2500 分达成"}`))
	achRec := httptest.NewRecorder()
	srv.handleHTTP(achRec, achReq)
	if achRec.Code != http.StatusOK {
		t.Fatalf("POST /api/overlay/achievement expected 200, got %d", achRec.Code)
	}
	if !strings.Contains(achRec.Body.String(), `"legendary"`) {
		t.Fatalf("expected legendary event in response: %s", achRec.Body.String())
	}

	// 4. GET /api/state includes overlay snapshot
	stReq := httptest.NewRequest(http.MethodGet, "/api/state", nil)
	stRec := httptest.NewRecorder()
	srv.handleHTTP(stRec, stReq)
	if stRec.Code != http.StatusOK {
		t.Fatalf("GET /api/state expected 200, got %d", stRec.Code)
	}
	if !strings.Contains(stRec.Body.String(), `"overlay"`) {
		t.Fatalf("expected /api/state to include overlay field")
	}
}

func TestUIStateAPIPatchAndSSEBroadcast(t *testing.T) {
	srv := newTestServerCtx(t)

	// 1. GET /api/ui-state returns default shared state
	getReq := httptest.NewRequest(http.MethodGet, "/api/ui-state", nil)
	getRec := httptest.NewRecorder()
	srv.handleHTTP(getRec, getReq)
	if getRec.Code != http.StatusOK {
		t.Fatalf("GET /api/ui-state expected 200, got %d", getRec.Code)
	}
	var initSt uistate.UIState
	if err := json.Unmarshal(getRec.Body.Bytes(), &initSt); err != nil {
		t.Fatalf("unmarshal /api/ui-state failed: %v", err)
	}
	if initSt.Version < 1 || initSt.StrategyTier != "off" {
		t.Fatalf("unexpected initial ui_state: %+v", initSt)
	}

	// 2. Start live httptest server for SSE /api/stream
	ts := httptest.NewServer(http.HandlerFunc(srv.handleHTTP))
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	sseReq, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/stream", nil)
	if err != nil {
		t.Fatal(err)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer sseResp.Body.Close()

	// 3. PATCH /api/ui-state updates shared state and ignores device-local opacity
	patchBody := `{
		"client_id": "mobile-test",
		"strategy_tier": "aggressive",
		"show_frontline": false,
		"wreck_danger_radius_m": 140,
		"danger_zone_mode": "circle",
		"layer_visibility": {"avg_poland": {"l1": false}},
		"opacity": 0.2
	}`
	patchReq := httptest.NewRequest(http.MethodPatch, "/api/ui-state", strings.NewReader(patchBody))
	patchRec := httptest.NewRecorder()
	srv.handleHTTP(patchRec, patchReq)
	if patchRec.Code != http.StatusOK {
		t.Fatalf("PATCH /api/ui-state expected 200, got %d (%s)", patchRec.Code, patchRec.Body.String())
	}
	var patchOut struct {
		OK      bool            `json:"ok"`
		Changed bool            `json:"changed"`
		UIState uistate.UIState `json:"ui_state"`
	}
	if err := json.Unmarshal(patchRec.Body.Bytes(), &patchOut); err != nil {
		t.Fatalf("unmarshal PATCH response failed: %v", err)
	}
	if !patchOut.OK || !patchOut.Changed || patchOut.UIState.Version <= initSt.Version {
		t.Fatalf("unexpected PATCH response: %+v", patchOut)
	}
	if patchOut.UIState.StrategyTier != "aggressive" || patchOut.UIState.ShowFrontline || patchOut.UIState.WreckDangerRadiusM != 140 || patchOut.UIState.DangerZoneMode != "circle" {
		t.Fatalf("unexpected patched ui_state fields: %+v", patchOut.UIState)
	}

	// 4. Verify persistence in routes/ui_state.json
	if _, err := os.Stat(filepath.Join(srv.routeStore.RoutesDir, "ui_state.json")); err != nil {
		t.Fatalf("expected routes/ui_state.json to exist: %v", err)
	}

	// 5. Read SSE stream and confirm event: ui_state broadcast contains aggressive
	buf := make([]byte, 8192)
	var collected strings.Builder
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		n, readErr := sseResp.Body.Read(buf)
		if n > 0 {
			collected.Write(buf[:n])
			s := collected.String()
			if strings.Contains(s, "event: ui_state") && strings.Contains(s, `"strategy_tier":"aggressive"`) {
				break
			}
		}
		if readErr != nil {
			break
		}
	}
	if !strings.Contains(collected.String(), "event: ui_state") || !strings.Contains(collected.String(), `"strategy_tier":"aggressive"`) {
		t.Fatalf("expected SSE stream to receive updated event: ui_state, got:\n%s", collected.String())
	}
}

func TestAIHubEndpointsNoKeyLeak(t *testing.T) {
	srv := newTestServerCtx(t)
	mockAI := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"OK"}}]}`))
	}))
	defer mockAI.Close()

	secret := "sk-hub-http-secret-abcdef1234"
	saveBody, _ := json.Marshal(map[string]any{
		"vision_reuse_text": true,
		"text": map[string]any{
			"enabled":  true,
			"provider": "custom",
			"base_url": mockAI.URL + "/v1",
			"api_key":  secret,
			"model":    "m-text",
		},
		"vision": map[string]any{
			"enabled": true,
			"model":   "m-vision",
		},
	})
	recSave := httptest.NewRecorder()
	srv.handleHTTP(recSave, httptest.NewRequest(http.MethodPost, "/api/ai/hub", bytes.NewReader(saveBody)))
	if recSave.Code != http.StatusOK {
		t.Fatalf("POST /api/ai/hub = %d: %s", recSave.Code, recSave.Body.String())
	}
	if strings.Contains(recSave.Body.String(), secret) {
		t.Fatalf("POST /api/ai/hub leaked raw api key")
	}

	recGet := httptest.NewRecorder()
	srv.handleHTTP(recGet, httptest.NewRequest(http.MethodGet, "/api/ai/hub", nil))
	if recGet.Code != http.StatusOK || strings.Contains(recGet.Body.String(), secret) {
		t.Fatalf("GET /api/ai/hub failed or leaked key: code=%d", recGet.Code)
	}

	testBody, _ := json.Marshal(map[string]any{
		"slot":              "vision",
		"vision_reuse_text": true,
	})
	recTest := httptest.NewRecorder()
	srv.handleHTTP(recTest, httptest.NewRequest(http.MethodPost, "/api/ai/hub/test", bytes.NewReader(testBody)))
	if recTest.Code != http.StatusOK {
		t.Fatalf("POST /api/ai/hub/test = %d", recTest.Code)
	}
	var tr aihub.TestResult
	if err := json.Unmarshal(recTest.Body.Bytes(), &tr); err != nil || !tr.OK {
		t.Fatalf("expected OK test result, got %+v (err=%v)", tr, err)
	}
}

func TestAirLoadoutsEndpoints(t *testing.T) {
	srv := newTestServerCtx(t)

	// 1. GET /api/air/loadouts
	recGet := httptest.NewRecorder()
	srv.handleHTTP(recGet, httptest.NewRequest(http.MethodGet, "/api/air/loadouts", nil))
	if recGet.Code != http.StatusOK {
		t.Fatalf("GET /api/air/loadouts = %d", recGet.Code)
	}
	if !strings.Contains(recGet.Body.String(), `"builtin_library"`) {
		t.Fatalf("expected builtin_library in response")
	}

	// 2. POST /api/air/loadouts/save
	saveBody := `{"model_key":"f-16c","preset_name":"测试挂载","inner_radius_m":3600,"outer_radius_m":29000}`
	recSave := httptest.NewRecorder()
	srv.handleHTTP(recSave, httptest.NewRequest(http.MethodPost, "/api/air/loadouts/save", strings.NewReader(saveBody)))
	if recSave.Code != http.StatusOK || !strings.Contains(recSave.Body.String(), `"测试挂载"`) {
		t.Fatalf("POST /api/air/loadouts/save failed: code=%d body=%s", recSave.Code, recSave.Body.String())
	}

	// 3. GET /api/air/loadouts/export
	recExp := httptest.NewRecorder()
	srv.handleHTTP(recExp, httptest.NewRequest(http.MethodGet, "/api/air/loadouts/export", nil))
	if recExp.Code != http.StatusOK || !strings.Contains(recExp.Body.String(), `"f_16c"`) {
		t.Fatalf("GET /api/air/loadouts/export failed: code=%d", recExp.Code)
	}

	// 4. POST /api/air/loadouts/extract without vision configured returns vision_not_configured
	recExt := httptest.NewRecorder()
	srv.handleHTTP(recExt, httptest.NewRequest(http.MethodPost, "/api/air/loadouts/extract", strings.NewReader(`{"image_data_url":"data:image/png;base64,AAA"}`)))
	if recExt.Code != http.StatusPreconditionFailed || !strings.Contains(recExt.Body.String(), `"vision_not_configured"`) {
		t.Fatalf("expected 412 vision_not_configured, got code=%d body=%s", recExt.Code, recExt.Body.String())
	}

	// 5. POST /api/air/loadouts/delete
	recDel := httptest.NewRecorder()
	srv.handleHTTP(recDel, httptest.NewRequest(http.MethodPost, "/api/air/loadouts/delete", strings.NewReader(`{"model_key":"f_16c"}`)))
	if recDel.Code != http.StatusOK {
		t.Fatalf("POST /api/air/loadouts/delete = %d", recDel.Code)
	}
}

func TestStatusEndpoint(t *testing.T) {
	srv := newTestServerCtx(t)
	rec := httptest.NewRecorder()
	srv.handleHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/status expected 200, got %d", rec.Code)
	}
	var payload map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("unmarshal /api/status failed: %v", err)
	}
	for _, key := range []string{"raw_indicator_type", "mfuel_kg", "mfuel0_kg", "map_player_icon"} {
		if _, exists := payload[key]; !exists {
			t.Fatalf("expected /api/status to contain %q, got %+v", key, payload)
		}
	}
}
