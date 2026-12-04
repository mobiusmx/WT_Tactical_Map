package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestPresetMapImageRejectsTraversal proves /api/preset_map_img can no longer
// be steered outside routes/maps / routes/map_cache by a crafted map_id.
func TestPresetMapImageRejectsTraversal(t *testing.T) {
	ctx := newTestServerCtx(t)

	// Make a canary one level above the routes dir so a successful traversal
	// would be obvious.
	canary := filepath.Join(ctx.routeStore.BaseDir, "..", "wt_traversal_canary.png")
	if err := os.WriteFile(canary, []byte("CANARY"), 0o644); err != nil {
		t.Fatalf("write canary: %v", err)
	}
	t.Cleanup(func() { _ = os.Remove(canary) })

	ids := []string{
		"../wt_traversal_canary",
		"../../wt_traversal_canary",
		`..\wt_traversal_canary`,
		"/etc/passwd",
		`C:\Windows\win.ini`,
	}
	for _, id := range ids {
		if data, _, _, ok := ctx.resolvePresetMapImage(id); ok {
			t.Fatalf("resolvePresetMapImage(%q) returned data %q, want rejected", id, string(data))
		}
		req := httptest.NewRequest(http.MethodGet, "/api/preset_map_img?map_id="+id, nil)
		rec := httptest.NewRecorder()
		ctx.handleHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Errorf("GET preset_map_img map_id=%q = %d, want 404", id, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "CANARY") {
			t.Fatalf("traversal leaked the canary file for map_id=%q", id)
		}
	}
}

// TestCreateMapRejectsTraversalID keeps unsafe ids out of routes_config.json,
// which is what made the traversal reachable in the first place.
func TestCreateMapRejectsTraversalID(t *testing.T) {
	ctx := newTestServerCtx(t)

	for _, id := range []string{"../evil", `..\evil`, "/abs/evil", "a/b", ".."} {
		body, _ := json.Marshal(map[string]any{"map_id": id, "name": "evil"})
		req := httptest.NewRequest(http.MethodPost, "/api/maps/create", strings.NewReader(string(body)))
		rec := httptest.NewRecorder()
		ctx.handleHTTP(rec, req)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("POST /api/maps/create map_id=%q = %d, want 400", id, rec.Code)
		}
	}

	cfg := ctx.routeStore.Load()
	maps, _ := cfg["maps"].(map[string]any)
	for key := range maps {
		if strings.Contains(key, "..") || strings.ContainsAny(key, `/\`) {
			t.Fatalf("unsafe map id persisted in config: %q", key)
		}
	}
}

// TestPresetMapImageStillServesLocalPNG guards against over-blocking: a normal
// id backed by routes/maps/<id>.png must still be served.
func TestPresetMapImageStillServesLocalPNG(t *testing.T) {
	ctx := newTestServerCtx(t)
	id := "wt_security_probe_map"
	if err := os.MkdirAll(ctx.routeStore.MapsDir, 0o755); err != nil {
		t.Fatalf("mkdir maps: %v", err)
	}
	want := []byte("\x89PNG\r\n\x1a\nfake")
	if err := os.WriteFile(filepath.Join(ctx.routeStore.MapsDir, id+".png"), want, 0o644); err != nil {
		t.Fatalf("write map png: %v", err)
	}
	// The map must be known to the config for the resolver to look at disk.
	if _, err := ctx.routeStore.CreateMap(id, "probe", "", nil); err != nil {
		t.Fatalf("CreateMap: %v", err)
	}

	req := httptest.NewRequest(http.MethodGet, "/api/preset_map_img?map_id="+id, nil)
	rec := httptest.NewRecorder()
	ctx.handleHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET preset_map_img = %d, want 200", rec.Code)
	}
	if !strings.HasPrefix(rec.Body.String(), "\x89PNG") {
		t.Fatalf("unexpected body: %q", rec.Body.String()[:min(16, rec.Body.Len())])
	}
}

// TestOverlayEndpointConfinedToOverlaysDir covers /overlays/{path}.
func TestOverlayEndpointConfinedToOverlaysDir(t *testing.T) {
	ctx := newTestServerCtx(t)

	if err := os.MkdirAll(ctx.routeStore.OverlaysDir, 0o755); err != nil {
		t.Fatalf("mkdir overlays: %v", err)
	}
	if err := os.WriteFile(filepath.Join(ctx.routeStore.OverlaysDir, "ok.png"), []byte("OVERLAY"), 0o644); err != nil {
		t.Fatalf("write overlay: %v", err)
	}
	// A file that sits next to the overlays dir must never be reachable.
	if err := os.WriteFile(filepath.Join(ctx.routeStore.RoutesDir, "routes_config.json"), []byte("SECRET"), 0o644); err != nil {
		t.Fatalf("write sibling: %v", err)
	}

	ok := httptest.NewRecorder()
	ctx.handleHTTP(ok, httptest.NewRequest(http.MethodGet, "/overlays/ok.png", nil))
	if ok.Code != http.StatusOK {
		t.Fatalf("GET /overlays/ok.png = %d, want 200", ok.Code)
	}

	for _, p := range []string{
		"/overlays/%2e%2e/routes_config.json",
		"/overlays/..%2Froutes_config.json",
		"/overlays/sub/../../routes_config.json",
	} {
		rec := httptest.NewRecorder()
		ctx.handleHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		if rec.Code == http.StatusOK {
			t.Errorf("GET %s = 200, want blocked", p)
		}
		if strings.Contains(rec.Body.String(), "SECRET") {
			t.Errorf("GET %s leaked sibling file", p)
		}
	}
}
