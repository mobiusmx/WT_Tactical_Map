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
