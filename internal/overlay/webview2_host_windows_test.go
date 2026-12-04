//go:build windows

package overlay

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"
)

func TestWebView2HostStartBorderlessAndClickThrough(t *testing.T) {
	dll := findWebView2RuntimeDLL()
	if dll == "" {
		t.Skip("WebView2 Runtime not installed")
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<!doctype html><html><body style="background:transparent;margin:0"></body></html>`))
	}))
	defer srv.Close()

	dir := t.TempDir()
	mgr := NewManager(dir, filepath.Join(dir, "routes"))
	defer mgr.Close()

	host := newWebView2Host(mgr)
	defer func() {
		host.Close()
		time.Sleep(400 * time.Millisecond)
	}()

	profileDir := filepath.Join(dir, ".wv2_test_profile")
	bounds := OverlayBounds{X: 40, Y: 40, Width: 640, Height: 480}
	if err := host.Start(srv.URL, profileDir, bounds); err != nil {
		t.Fatalf("webview2Host.Start failed: %v", err)
	}

	hwnd := host.HWND()
	if hwnd == 0 {
		t.Fatalf("expected non-zero host HWND")
	}

	style := getWindowLongPtr(hwnd, gwlStyle)
	if (style & wsPopup) == 0 {
		t.Fatalf("expected WS_POPUP set, got style=0x%X", style)
	}
	if (style & (wsCaption | wsThickFrame | wsBorder | wsSysMenu)) != 0 {
		t.Fatalf("expected borderless window without caption/thickframe/border, got style=0x%X", style)
	}

	// Verify click-through mode sets WS_EX_LAYERED | WS_EX_TRANSPARENT | WS_EX_NOACTIVATE
	exLocked := getWindowLongPtr(hwnd, gwlExStyle)
	if (exLocked & (wsExTopMost | wsExLayered | wsExTransparent | wsExNoActivate)) != (wsExTopMost | wsExLayered | wsExTransparent | wsExNoActivate) {
		t.Fatalf("expected click-through exStyle flags, got 0x%X", exLocked)
	}

	// Switch to Frame-Locked + Minimap Hover active (still clickThrough=true, minimapHoverActive=true):
	// WS_EX_TRANSPARENT must be cleared while WS_EX_NOACTIVATE remains strictly set!
	host.Sync(true, true, true, bounds)
	time.Sleep(150 * time.Millisecond)
	exHoverMap := getWindowLongPtr(hwnd, gwlExStyle)
	if (exHoverMap & wsExTransparent) != 0 {
		t.Fatalf("expected WS_EX_TRANSPARENT cleared in Minimap Hover mode, got 0x%X", exHoverMap)
	}
	if (exHoverMap & wsExNoActivate) == 0 {
		t.Fatalf("expected WS_EX_NOACTIVATE preserved in Minimap Hover mode, got 0x%X", exHoverMap)
	}

	// Switch to interactive mode and verify WS_EX_TRANSPARENT is cleared
	host.Sync(true, false, false, bounds)
	time.Sleep(150 * time.Millisecond)
	exInteractive := getWindowLongPtr(hwnd, gwlExStyle)
	if (exInteractive & wsExTransparent) != 0 {
		t.Fatalf("expected WS_EX_TRANSPARENT cleared in interactive mode, got 0x%X", exInteractive)
	}

	// Dirty check: repeating identical Sync calls must NOT rewrite Win32 exStyle or SetWindowPos
	host.mu.Lock()
	baseStyles := host.styleWriteCount
	basePos := host.posWriteCount
	host.mu.Unlock()

	for i := 0; i < 5; i++ {
		host.Sync(true, false, false, bounds)
	}
	time.Sleep(100 * time.Millisecond)

	host.mu.Lock()
	afterStyles := host.styleWriteCount
	afterPos := host.posWriteCount
	host.mu.Unlock()
	if afterStyles != baseStyles || afterPos != basePos {
		t.Fatalf("expected dirty check to skip redundant Win32 writes, got styles %d->%d pos %d->%d", baseStyles, afterStyles, basePos, afterPos)
	}
}
