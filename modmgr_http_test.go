package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"wt-tactical-map/internal/modmgr"
	"wt-tactical-map/internal/modmgr/gallery"
	"wt-tactical-map/internal/offlinedata"
)

func setupModHTTPTestCtx(t *testing.T) (*serverCtx, string) {
	t.Helper()
	ctx := newTestServerCtx(t)
	baseDir := ctx.routeStore.BaseDir
	ctx.baseDir = baseDir
	offStore := offlinedata.NewStore(baseDir)
	ctx.offlineData = offStore
	ctx.modMgr = modmgr.NewManager(baseDir, ctx.routeStore.RoutesDir, offStore, func() {
		offStore.Reload()
	})
	ctx.gallerySvc = gallery.NewService(baseDir, offStore)
	ctx.modMgr.SetIsGameRunningFn(func() bool { return false })

	wtDir := filepath.Join(t.TempDir(), "War Thunder")
	for _, sub := range []string{"UserSkins", "UserSights", filepath.Join("sound", "mod"), "win64"} {
		if err := os.MkdirAll(filepath.Join(wtDir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(wtDir, "config.blk"), []byte("sound{\r\n  speakerMode:t=\"stereo\"\r\n}\r\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wtDir, "aces.vromfs.bin"), []byte("VRFx0000"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.modMgr.SetGameDir(wtDir); err != nil {
		t.Fatalf("SetGameDir: %v", err)
	}
	return ctx, wtDir
}

func TestModHTTPGameRunningLockAndPreviewTraversal(t *testing.T) {
	ctx, wtDir := setupModHTTPTestCtx(t)

	// Path traversal on preview must return 400
	recTrav := httptest.NewRecorder()
	ctx.handleHTTP(recTrav, httptest.NewRequest(http.MethodGet, "/api/mods/skins/preview?name=../secret&state=enabled", nil))
	if recTrav.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for preview traversal, got %d", recTrav.Code)
	}

	// Simulate running game -> write endpoint returns 423 Locked
	ctx.modMgr.SetIsGameRunningFn(func() bool { return true })
	recLock := httptest.NewRecorder()
	reqLock := httptest.NewRequest(http.MethodPost, "/api/mods/sounds/config-toggle", strings.NewReader(`{"enable":true}`))
	ctx.handleHTTP(recLock, reqLock)
	if recLock.Code != http.StatusLocked {
		t.Fatalf("expected 423 Locked when game running, got %d (%s)", recLock.Code, recLock.Body.String())
	}
	var lockPayload map[string]any
	_ = json.Unmarshal(recLock.Body.Bytes(), &lockPayload)
	if lockPayload["error_code"] != "game_running" {
		t.Fatalf("expected error_code=game_running, got %+v", lockPayload)
	}

	// Simulate stopped game -> multipart skin ZIP upload succeeds
	ctx.modMgr.SetIsGameRunningFn(func() bool { return false })
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w, _ := zw.Create("j10c_demo/j10.blk")
	_, _ = w.Write([]byte("skin:b=yes"))
	_ = zw.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "j10c_demo.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	reqUp := httptest.NewRequest(http.MethodPost, "/api/mods/skins/import", &body)
	reqUp.Header.Set("Content-Type", mw.FormDataContentType())
	recUp := httptest.NewRecorder()
	ctx.handleHTTP(recUp, reqUp)
	if recUp.Code != http.StatusOK {
		t.Fatalf("expected 200 on skin zip upload, got %d (%s)", recUp.Code, recUp.Body.String())
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", "j10c_demo", "j10.blk")); err != nil {
		t.Fatalf("expected extracted skin file in UserSkins: %v", err)
	}
}

func TestOfflineRefreshHTTPConflictGuard(t *testing.T) {
	ctx, _ := setupModHTTPTestCtx(t)
	gate := make(chan struct{})
	ctx.modMgr.SetRefreshRunner(func(wtDir, stagingDir, scope string, logf func(stage string, pct int, msg string)) error {
		<-gate
		return nil
	})

	rec1 := httptest.NewRecorder()
	ctx.handleHTTP(rec1, httptest.NewRequest(http.MethodPost, "/api/offline/refresh", strings.NewReader(`{"scope":"fast"}`)))
	if rec1.Code != http.StatusAccepted {
		t.Fatalf("expected 202 Accepted, got %d (%s)", rec1.Code, rec1.Body.String())
	}

	rec2 := httptest.NewRecorder()
	ctx.handleHTTP(rec2, httptest.NewRequest(http.MethodPost, "/api/offline/refresh", strings.NewReader(`{"scope":"fast"}`)))
	if rec2.Code != http.StatusConflict {
		t.Fatalf("expected 409 Conflict on concurrent refresh, got %d (%s)", rec2.Code, rec2.Body.String())
	}
	close(gate)

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		recSt := httptest.NewRecorder()
		ctx.handleHTTP(recSt, httptest.NewRequest(http.MethodGet, "/api/offline/refresh/status", nil))
		var st modmgr.RefreshStatus
		_ = json.Unmarshal(recSt.Body.Bytes(), &st)
		if !st.Running {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
}

func TestModGalleryHTTPAndAutoImportWhileGameRunning(t *testing.T) {
	ctx, wtDir := setupModHTTPTestCtx(t)

	// 1. /api/mods/gallery/vehicles returns ground + air vehicles
	recVeh := httptest.NewRecorder()
	ctx.handleHTTP(recVeh, httptest.NewRequest(http.MethodGet, "/api/mods/gallery/vehicles?q=m1a1", nil))
	if recVeh.Code != http.StatusOK || !strings.Contains(recVeh.Body.String(), "M1A1") {
		t.Fatalf("expected M1A1 in vehicles response, got %d (%s)", recVeh.Code, recVeh.Body.String())
	}

	// 2. /api/mods/gallery/thumb blocks SSRF
	recSSRF := httptest.NewRecorder()
	ctx.handleHTTP(recSSRF, httptest.NewRequest(http.MethodGet, "/api/mods/gallery/thumb?url=http://169.254.169.254/latest&source=wtlive", nil))
	if recSSRF.Code != http.StatusForbidden {
		t.Fatalf("expected 403 Forbidden on SSRF thumb request, got %d", recSSRF.Code)
	}

	// 3. /api/mods/gallery/search with mock provider
	mockProv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"list":[{"id":777,"title":"Mock F18 Skin","url":"/post/777/en/","download_url":"/dl/hash777/"}]}`))
	}))
	defer mockProv.Close()
	ctx.gallerySvc.RegisterProvider(&gallery.WTLiveProvider{BaseURL: mockProv.URL, Client: mockProv.Client(), Timeout: 2 * time.Second})

	recSearch := httptest.NewRecorder()
	ctx.handleHTTP(recSearch, httptest.NewRequest(http.MethodGet, "/api/mods/gallery/search?source=wtlive&q=F/A-18C&category=skin", nil))
	if recSearch.Code != http.StatusOK || !strings.Contains(recSearch.Body.String(), "Mock F18 Skin") {
		t.Fatalf("expected mock gallery search result, got %d (%s)", recSearch.Code, recSearch.Body.String())
	}

	// 4. /api/mods/open-external rejects non-whitelisted hosts
	recExtBad := httptest.NewRecorder()
	ctx.handleHTTP(recExtBad, httptest.NewRequest(http.MethodPost, "/api/mods/open-external", strings.NewReader(`{"url":"https://evil.example.com/phish"}`)))
	if recExtBad.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for non-whitelisted open-external, got %d", recExtBad.Code)
	}

	// 5. /api/mods/import-auto while game is running -> 200 OK with stashed_only=true, UserSkins untouched
	ctx.modMgr.SetIsGameRunningFn(func() bool { return true })
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w1, _ := zw.Create("demo_running_skin/skin.blk")
	_, _ = w1.Write([]byte("replace_tex{}"))
	w2, _ := zw.Create("demo_running_skin/body.dds")
	_, _ = w2.Write([]byte("DDS"))
	_ = zw.Close()

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "demo_running_skin.zip")
	_, _ = fw.Write(zipBuf.Bytes())
	_ = mw.Close()

	reqAuto := httptest.NewRequest(http.MethodPost, "/api/mods/import-auto", &body)
	reqAuto.Header.Set("Content-Type", mw.FormDataContentType())
	recAuto := httptest.NewRecorder()
	ctx.handleHTTP(recAuto, reqAuto)
	if recAuto.Code != http.StatusOK {
		t.Fatalf("expected 200 on import-auto while game running, got %d (%s)", recAuto.Code, recAuto.Body.String())
	}
	var autoResp struct {
		OK     bool                    `json:"ok"`
		Result modmgr.AutoImportResult `json:"result"`
	}
	_ = json.Unmarshal(recAuto.Body.Bytes(), &autoResp)
	if !autoResp.OK || !autoResp.Result.StashedOnly || autoResp.Result.Category != "skin" {
		t.Fatalf("expected stashed_only skin result, got %+v", autoResp)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", "demo_running_skin")); err == nil {
		t.Fatalf("UserSkins must not be modified while game is running")
	}
}

func TestModGalleryHTTPInstallDuplicateGuardAndInstalledAnnotation(t *testing.T) {
	ctx, wtDir := setupModHTTPTestCtx(t)

	// Seed an installed skin from wtlive:777
	var zipBuf bytes.Buffer
	zw := zip.NewWriter(&zipBuf)
	w1, _ := zw.Create("f18_777/skin.blk")
	_, _ = w1.Write([]byte("replace_tex{}"))
	w2, _ := zw.Create("f18_777/body.dds")
	_, _ = w2.Write([]byte("DDS"))
	_ = zw.Close()

	tmpZip := filepath.Join(t.TempDir(), "f18_777.zip")
	if err := os.WriteFile(tmpZip, zipBuf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := ctx.modMgr.ImportArchiveAuto(tmpZip, modmgr.AutoImportOptions{
		OrigFilename: "f18_777.zip",
		Source:       "wtlive",
		SourceItemID: "777",
		SourceTitle:  "Mock F18 Skin",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(wtDir, "UserSkins", "f18_777", ".wt_gallery_meta.json")); err != nil {
		t.Fatalf("expected gallery meta in UserSkins: %v", err)
	}

	// 1. /api/mods/gallery/installed returns wtlive:777
	recInst := httptest.NewRecorder()
	ctx.handleHTTP(recInst, httptest.NewRequest(http.MethodGet, "/api/mods/gallery/installed", nil))
	if recInst.Code != http.StatusOK || !strings.Contains(recInst.Body.String(), `"wtlive:777"`) {
		t.Fatalf("expected wtlive:777 in /api/mods/gallery/installed, got %d (%s)", recInst.Code, recInst.Body.String())
	}

	// 2. /api/mods/gallery/search stamps installed_state="installed"
	mockProv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"list":[{"id":777,"title":"Mock F18 Skin","url":"/post/777/en/","download_url":"/dl/hash777/"}]}`))
	}))
	defer mockProv.Close()
	ctx.gallerySvc.RegisterProvider(&gallery.WTLiveProvider{BaseURL: mockProv.URL, Client: mockProv.Client(), Timeout: 2 * time.Second})

	recSearch := httptest.NewRecorder()
	ctx.handleHTTP(recSearch, httptest.NewRequest(http.MethodGet, "/api/mods/gallery/search?source=wtlive&q=F/A-18C&category=skin", nil))
	if recSearch.Code != http.StatusOK || !strings.Contains(recSearch.Body.String(), `"installed_state":"installed"`) {
		t.Fatalf("expected installed_state=installed in search response, got %d (%s)", recSearch.Code, recSearch.Body.String())
	}

	// 3. Duplicate POST /api/mods/gallery/install returns 409 Conflict (already_installed)
	recDup := httptest.NewRecorder()
	reqDup := httptest.NewRequest(http.MethodPost, "/api/mods/gallery/install", strings.NewReader(`{"source":"wtlive","item_id":"777","title":"Mock F18 Skin","download_url":"https://live.warthunder.com/dl/hash777/"}`))
	ctx.handleHTTP(recDup, reqDup)
	if recDup.Code != http.StatusConflict || !strings.Contains(recDup.Body.String(), `"already_installed"`) {
		t.Fatalf("expected 409 already_installed on duplicate install, got %d (%s)", recDup.Code, recDup.Body.String())
	}
}
