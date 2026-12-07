package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"wt-tactical-map/internal/aihub"
	"wt-tactical-map/internal/airloadout"
	"wt-tactical-map/internal/crashlog"
	"wt-tactical-map/internal/history"
	"wt-tactical-map/internal/hotkeys"
	// [SLICE-3E: INTEL TRACKER]
	"wt-tactical-map/internal/intel"
	"wt-tactical-map/internal/mock"
	"wt-tactical-map/internal/modmgr"
	"wt-tactical-map/internal/modmgr/gallery"
	"wt-tactical-map/internal/netprobe"
	"wt-tactical-map/internal/offlinedata"
	"wt-tactical-map/internal/overlay"
	"wt-tactical-map/internal/store"
	"wt-tactical-map/internal/uistate"
	"wt-tactical-map/internal/wtclient"
)

type cachedPresetImg struct {
	data        []byte
	contentType string
	etag        string
}

type cachedAsset struct {
	data         []byte
	gz           []byte
	contentType  string
	etag         string
	compressible bool
}

type cachedRoutesResp struct {
	configModNano int64
	configSize    int64
	overlaysKey   string
	raw           []byte
	gz            []byte
	etag          string
}

// lanEntry mirrors netprobe.Entry; the alias keeps /api/network compatible
// while adding virtual/physical/private/source/note fields.
type lanEntry = netprobe.Entry

// classifyLANKind is kept as a thin wrapper for existing tests.
func classifyLANKind(ifaceName, ip string) (string, string) {
	return netprobe.Classify(ifaceName, ip)
}

type serverCtx struct {
	appCfg       wtclient.AppConfig
	routeStore   *store.RouteStore
	historyStore *history.Store
	airCollector *history.AirEventCollector
	aiHub        *aihub.Hub
	airLoadouts  *airloadout.Store
	offlineData  *offlinedata.Store
	wtClient     *wtclient.Client
	targetCtrl   *hotkeys.TargetControlQueue
	overlayMgr   *overlay.Manager
	uiStore      *uistate.Store
	// [SLICE-3E: INTEL TRACKER]
	intelTracker *intel.Tracker
	intelMock    *intel.MockRunner
	modMgr       *modmgr.Manager
	gallerySvc   *gallery.Service
	devMode      bool
	baseDir      string
	httpClient   *http.Client
	presetMu     sync.Mutex
	presetCache  map[string]cachedPresetImg
	inflight     map[string]chan struct{}
	assetMu      sync.RWMutex
	assetCache   map[string]cachedAsset
	routesMu     sync.Mutex
	routesCache  cachedRoutesResp
	lanMu        sync.Mutex
	netInfo      netprobe.Info
	netInfoAt    time.Time
	listenHost   string
	listenPort   int
}

func loadAppConfig(baseDir string) wtclient.AppConfig {
	cfg := wtclient.DefaultAppConfig()
	if len(EmbeddedDefaultConfig) > 0 {
		_ = json.Unmarshal(EmbeddedDefaultConfig, &cfg)
	}
	diskCfg := filepath.Join(baseDir, "config.json")
	if raw, err := os.ReadFile(diskCfg); err == nil {
		_ = json.Unmarshal(raw, &cfg)
	}
	return cfg
}

func gzipBytes(data []byte) []byte {
	if len(data) == 0 {
		return nil
	}
	var buf bytes.Buffer
	gw, err := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if err != nil {
		return nil
	}
	if _, err := gw.Write(data); err != nil {
		_ = gw.Close()
		return nil
	}
	if err := gw.Close(); err != nil {
		return nil
	}
	return buf.Bytes()
}

func clientAcceptsGzip(r *http.Request) bool {
	if r == nil {
		return false
	}
	ae := strings.ToLower(r.Header.Get("Accept-Encoding"))
	if ae == "" {
		return false
	}
	for _, part := range strings.Split(ae, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		segs := strings.Split(part, ";")
		enc := strings.TrimSpace(segs[0])
		if enc != "gzip" {
			continue
		}
		qZero := false
		for _, p := range segs[1:] {
			p = strings.TrimSpace(p)
			if strings.HasPrefix(p, "q=") {
				qVal := strings.TrimSpace(strings.TrimPrefix(p, "q="))
				if qVal == "0" || qVal == "0.0" || qVal == "0.00" || qVal == "0.000" {
					qZero = true
				}
			}
		}
		if !qZero {
			return true
		}
	}
	return false
}

func etagMatches(ifNoneMatch, etag string) bool {
	if strings.TrimSpace(ifNoneMatch) == "" || strings.TrimSpace(etag) == "" {
		return false
	}
	norm := func(s string) string {
		s = strings.TrimSpace(s)
		s = strings.TrimPrefix(s, "W/")
		s = strings.TrimPrefix(s, "w/")
		return strings.TrimSpace(s)
	}
	target := norm(etag)
	for _, item := range strings.Split(ifNoneMatch, ",") {
		cand := strings.TrimSpace(item)
		if cand == "*" {
			return true
		}
		if norm(cand) == target {
			return true
		}
	}
	return false
}

func isCompressibleContentType(ct string) bool {
	low := strings.ToLower(strings.TrimSpace(strings.Split(ct, ";")[0]))
	if strings.HasPrefix(low, "text/") {
		return true
	}
	switch low {
	case "application/javascript", "application/x-javascript", "application/json", "image/svg+xml":
		return true
	default:
		return false
	}
}

func makeStrongETag(data []byte) string {
	sig := store.ComputeImageSignature(data)
	if sig == "" {
		return ""
	}
	return `"` + sig + `"`
}

func writeCachedBytes(w http.ResponseWriter, r *http.Request, status int, contentType string, data, gzData []byte, etag, cacheControl string, compressible bool) {
	if compressible {
		w.Header().Add("Vary", "Accept-Encoding")
	}
	if cacheControl != "" {
		w.Header().Set("Cache-Control", cacheControl)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
		if r != nil && etagMatches(r.Header.Get("If-None-Match"), etag) {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	w.Header().Set("Content-Type", contentType)
	if compressible && len(data) >= 1024 && clientAcceptsGzip(r) {
		gz := gzData
		if len(gz) == 0 {
			gz = gzipBytes(data)
		}
		if len(gz) > 0 && len(gz) < len(data) {
			w.Header().Set("Content-Encoding", "gzip")
			w.Header().Set("Content-Length", strconv.Itoa(len(gz)))
			w.WriteHeader(status)
			_, _ = w.Write(gz)
			return
		}
	}
	w.Header().Set("Content-Length", strconv.Itoa(len(data)))
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func writeJSON(w http.ResponseWriter, r *http.Request, status int, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		http.Error(w, `{"error":"json marshal failed"}`, http.StatusInternalServerError)
		return
	}
	writeCachedBytes(w, r, status, "application/json; charset=utf-8", raw, nil, "", "no-store", true)
}

func assetCacheControl(clean string, devMode bool) string {
	if devMode {
		return "no-cache"
	}
	if clean == "index.html" || strings.HasPrefix(clean, "js/") || strings.HasPrefix(clean, "css/") {
		return "no-cache"
	}
	if strings.HasPrefix(clean, "icons/") || strings.HasPrefix(clean, "assets/") || strings.HasPrefix(clean, "route_maps/") {
		return "public, max-age=86400"
	}
	return "no-cache"
}

func (s *serverCtx) serveWebAsset(w http.ResponseWriter, r *http.Request, relPath string) {
	clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+relPath)), "/")
	if clean == "" || clean == "." {
		clean = "index.html"
	}

	if !s.devMode {
		s.assetMu.RLock()
		cached, ok := s.assetCache[clean]
		s.assetMu.RUnlock()
		if ok {
			writeCachedBytes(w, r, http.StatusOK, cached.contentType, cached.data, cached.gz, cached.etag, assetCacheControl(clean, false), cached.compressible)
			return
		}
	}

	var data []byte
	var err error
	if s.devMode {
		diskPath := filepath.Join(s.baseDir, "web", filepath.FromSlash(clean))
		data, err = os.ReadFile(diskPath)
	} else {
		data, err = fs.ReadFile(EmbeddedWebFS, "web/"+clean)
	}
	if err != nil {
		writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "File not found"})
		return
	}

	ext := strings.ToLower(filepath.Ext(clean))
	ctype := mime.TypeByExtension(ext)
	switch ext {
	case ".js":
		ctype = "application/javascript; charset=utf-8"
	case ".css":
		ctype = "text/css; charset=utf-8"
	case ".html":
		ctype = "text/html; charset=utf-8"
	case ".svg":
		ctype = "image/svg+xml; charset=utf-8"
	case ".png":
		ctype = "image/png"
	case ".webp":
		ctype = "image/webp"
	case ".jpg", ".jpeg":
		ctype = "image/jpeg"
	default:
		if ctype == "" {
			ctype = "application/octet-stream"
		}
	}

	compressible := isCompressibleContentType(ctype)
	etag := makeStrongETag(data)
	var gz []byte
	if !s.devMode {
		if compressible && len(data) >= 1024 {
			gz = gzipBytes(data)
		}
		s.assetMu.Lock()
		if s.assetCache == nil {
			s.assetCache = make(map[string]cachedAsset)
		}
		s.assetCache[clean] = cachedAsset{
			data:         data,
			gz:           gz,
			contentType:  ctype,
			etag:         etag,
			compressible: compressible,
		}
		s.assetMu.Unlock()
	}

	writeCachedBytes(w, r, http.StatusOK, ctype, data, gz, etag, assetCacheControl(clean, s.devMode), compressible)
}

func (s *serverCtx) resolvePresetMapImage(mapID string) ([]byte, string, string, bool) {
	// map_id arrives from the HTTP query string; it must stay a plain segment
	// before it is ever concatenated into a filesystem path.
	if !store.SafeMapID(mapID) {
		return nil, "", "", false
	}
	cfg := s.routeStore.Load()
	mapsRaw, _ := cfg["maps"].(map[string]any)
	entry, _ := mapsRaw[mapID].(map[string]any)
	if entry == nil {
		return nil, "", "", false
	}

	for _, pair := range []struct{ ext, mime string }{
		{".png", "image/png"},
		{".jpg", "image/jpeg"},
		{".jpeg", "image/jpeg"},
		{".webp", "image/webp"},
	} {
		cand, ok := store.SafeJoinWithin(s.routeStore.MapsDir, mapID+pair.ext)
		if !ok {
			continue
		}
		if data, err := os.ReadFile(cand); err == nil && len(data) > 0 {
			return data, pair.mime, makeStrongETag(data), true
		}
	}

	if mapID == "mock_tactical_arena" {
		d, ct := mock.NewProvider().GetMapImage()
		return d, ct, makeStrongETag(d), true
	}

	s.presetMu.Lock()
	if cached, ok := s.presetCache[mapID]; ok {
		s.presetMu.Unlock()
		return cached.data, cached.contentType, cached.etag, true
	}
	if ch, busy := s.inflight[mapID]; busy {
		s.presetMu.Unlock()
		<-ch
		s.presetMu.Lock()
		cached, ok := s.presetCache[mapID]
		s.presetMu.Unlock()
		if ok {
			return cached.data, cached.contentType, cached.etag, true
		}
		return nil, "", "", false
	}
	ch := make(chan struct{})
	s.inflight[mapID] = ch
	s.presetMu.Unlock()

	defer func() {
		s.presetMu.Lock()
		delete(s.inflight, mapID)
		close(ch)
		s.presetMu.Unlock()
	}()

	meta, _ := entry["workbench_meta"].(map[string]any)
	assets, _ := meta["assets"].(map[string]any)
	baseURL, _ := assets["base_url"].(string)
	hasBaseURL := strings.HasPrefix(baseURL, "http://") || strings.HasPrefix(baseURL, "https://")

	cacheDir := filepath.Join(s.routeStore.RoutesDir, "map_cache")
	for _, pair := range []struct{ ext, mime string }{
		{".webp", "image/webp"},
		{".jpg", "image/jpeg"},
		{".jpeg", "image/jpeg"},
		{".png", "image/png"},
	} {
		cacheFile, ok := store.SafeJoinWithin(cacheDir, mapID+pair.ext)
		if !ok {
			continue
		}
		if data, err := os.ReadFile(cacheFile); err == nil && len(data) > 0 {
			if hasBaseURL && len(data) < 150*1024 {
				_ = os.Remove(cacheFile)
				continue
			}
			etag := makeStrongETag(data)
			s.presetMu.Lock()
			s.presetCache[mapID] = cachedPresetImg{data: data, contentType: pair.mime, etag: etag}
			s.presetMu.Unlock()
			return data, pair.mime, etag, true
		}
	}

	type fetchCandidate struct {
		url     string
		timeout time.Duration
	}
	var candidates []fetchCandidate
	// Strictly prefer full 0~1 world-bounds base_url; never fall back to cropped battle-zone thumbnails when base_url exists.
	if hasBaseURL {
		candidates = append(candidates, fetchCandidate{url: baseURL, timeout: 12 * time.Second})
	} else if thumbs, ok := assets["thumbnail_urls"].([]any); ok {
		for _, u := range thumbs {
			if str, ok := u.(string); ok && (strings.HasPrefix(str, "http://") || strings.HasPrefix(str, "https://")) {
				candidates = append(candidates, fetchCandidate{url: str, timeout: 6 * time.Second})
			}
		}
	}

	for _, item := range candidates {
		ctx, cancel := context.WithTimeout(context.Background(), item.timeout)
		req, err := http.NewRequestWithContext(ctx, "GET", item.url, nil)
		if err != nil {
			cancel()
			continue
		}
		req.Header.Set("User-Agent", "wt-tactical-map/2.0")
		resp, err := s.httpClient.Do(req)
		if err != nil {
			cancel()
			continue
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 400 {
			_ = resp.Body.Close()
			cancel()
			continue
		}
		data, err := io.ReadAll(resp.Body)
		ct := strings.TrimSpace(strings.Split(resp.Header.Get("Content-Type"), ";")[0])
		_ = resp.Body.Close()
		cancel()
		if err == nil && len(data) > 0 {
			if ct == "" {
				ct = "image/webp"
			}
			ext := ".webp"
			switch ct {
			case "image/jpeg":
				ext = ".jpg"
			case "image/png":
				ext = ".png"
			}
			if hasBaseURL || len(data) >= 150*1024 {
				_ = os.MkdirAll(cacheDir, 0o755)
				cacheTarget, okTarget := store.SafeJoinWithin(cacheDir, mapID+ext)
				tmpCache, okTmp := store.SafeJoinWithin(cacheDir, mapID+ext+".tmp")
				if okTarget && okTmp && os.WriteFile(tmpCache, data, 0o644) == nil {
					_ = os.Rename(tmpCache, cacheTarget)
				}
			}
			etag := makeStrongETag(data)
			s.presetMu.Lock()
			s.presetCache[mapID] = cachedPresetImg{data: data, contentType: ct, etag: etag}
			s.presetMu.Unlock()
			return data, ct, etag, true
		}
	}
	return nil, "", "", false
}

func (s *serverCtx) prewarmCommonMaps() {
	commonIDs := []string{
		"avg_netherlands",
		"avg_eastern_europe",
		"avg_poland",
		"avg_american_valley",
		"avg_vietnam_hills",
		"avg_finland",
		"avg_egypt_sinai",
		"avg_tunisia_desert",
		"avg_breslau",
		"avg_container_port",
		"avg_rheinland",
		"avg_normandy",
		"avg_abandoned_factory",
		"avg_sweden",
		"avg_stalingrad_factory",
		"avg_guadalcanal",
	}
	jobs := make(chan string, len(commonIDs))
	cacheDir := filepath.Join(s.routeStore.RoutesDir, "map_cache")
	for _, id := range commonIDs {
		cachedOnDisk := false
		for _, ext := range []string{".webp", ".jpg", ".jpeg", ".png"} {
			if info, err := os.Stat(filepath.Join(cacheDir, id+ext)); err == nil && info.Size() > 0 {
				cachedOnDisk = true
				break
			}
		}
		if !cachedOnDisk {
			jobs <- id
		}
	}
	close(jobs)

	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for id := range jobs {
				s.resolvePresetMapImage(id)
			}
		}()
	}
	wg.Wait()
}

func (s *serverCtx) invalidateRoutesCache() {
	s.routesMu.Lock()
	s.routesCache = cachedRoutesResp{}
	s.routesMu.Unlock()
}

func (s *serverCtx) serveRoutesJSON(w http.ResponseWriter, r *http.Request) {
	var modNano int64
	var fileSize int64
	if info, err := os.Stat(s.routeStore.ConfigPath); err == nil {
		modNano = info.ModTime().UnixNano()
		fileSize = info.Size()
	}
	overlays := s.routeStore.ListOverlayPNGs()
	overlaysKey := strings.Join(overlays, "|")

	s.routesMu.Lock()
	c := s.routesCache
	if len(c.raw) > 0 && c.configModNano == modNano && c.configSize == fileSize && c.overlaysKey == overlaysKey {
		s.routesMu.Unlock()
		writeCachedBytes(w, r, http.StatusOK, "application/json; charset=utf-8", c.raw, c.gz, c.etag, "no-cache", true)
		return
	}
	s.routesMu.Unlock()

	raw, err := json.Marshal(map[string]any{
		"config":             s.routeStore.Load(),
		"available_overlays": overlays,
	})
	if err != nil {
		writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": "json marshal failed"})
		return
	}
	etag := makeStrongETag(raw)
	gz := gzipBytes(raw)

	s.routesMu.Lock()
	s.routesCache = cachedRoutesResp{
		configModNano: modNano,
		configSize:    fileSize,
		overlaysKey:   overlaysKey,
		raw:           raw,
		gz:            gz,
		etag:          etag,
	}
	s.routesMu.Unlock()

	writeCachedBytes(w, r, http.StatusOK, "application/json; charset=utf-8", raw, gz, etag, "no-cache", true)
}

func (s *serverCtx) handleHTTP(w http.ResponseWriter, r *http.Request) {
	path := r.URL.Path

	if r.Method == http.MethodGet {
		switch {
		case path == "/api/state":
			if raw := s.wtClient.GetStateJSON(); len(raw) > 0 && bytes.Contains(raw, []byte(`"ui_defaults"`)) {
				writeCachedBytes(w, r, http.StatusOK, "application/json; charset=utf-8", raw, nil, "", "no-store", true)
				return
			}
			st := s.wtClient.GetState()
			st["ui_defaults"] = map[string]any{
				"poll_hz":             s.appCfg.PollHz,
				"show_allies":         s.appCfg.DefaultShowAllies,
				"show_enemies":        s.appCfg.DefaultShowEnemies,
				"show_caps":           s.appCfg.DefaultShowCaps,
				"show_spawns":         s.appCfg.DefaultShowSpawns,
				"player_trail_length": s.appCfg.PlayerTrailLength,
			}
			st["target_control"] = s.targetCtrl.Snapshot()
			if s.overlayMgr != nil {
				st["overlay"] = s.overlayMgr.Snapshot()
			}
			if s.uiStore != nil {
				st["ui_state"] = s.uiStore.Snapshot()
			}
			// [SLICE-3E: INTEL TRACKER]
			if s.intelTracker != nil {
				st["intel_tracker"] = s.intelTracker.Snapshot(time.Now())
			}
			lanURLs, lanEntries := s.getNetworkInfo(false)
			st["network"] = map[string]any{
				"listen_host": s.listenHost,
				"listen_port": s.listenPort,
				"lan_urls":    lanURLs,
				"lan_entries": lanEntries,
			}
			writeJSON(w, r, http.StatusOK, st)
			return

		case path == "/api/status":
			st := s.wtClient.GetState()
			tel, _ := st["telemetry"].(map[string]any)
			lc, _ := st["lifecycle"].(map[string]any)
			out := map[string]any{
				"status":             st["status"],
				"in_match":           st["in_match"],
				"source_host":        st["source_host"],
				"sub_mode":           nil,
				"is_uav":             false,
				"is_recon_uav":       false,
				"is_strike_ucav":     false,
				"uav_kind":           "",
				"stall_risk":         false,
				"raw_indicator_type": "",
				"mfuel_kg":           nil,
				"mfuel0_kg":          nil,
				"map_player_icon":    "",
			}
			if lc != nil {
				out["sub_mode"] = lc["sub_mode"]
				out["is_uav"] = lc["is_uav"]
				out["is_recon_uav"] = lc["is_recon_uav"]
				out["is_strike_ucav"] = lc["is_strike_ucav"]
				out["uav_kind"] = lc["uav_kind"]
			}
			if tel != nil {
				out["stall_risk"] = tel["stall_risk"]
				out["raw_indicator_type"] = tel["raw_indicator_type"]
				out["mfuel_kg"] = tel["mfuel_kg"]
				out["mfuel0_kg"] = tel["mfuel0_kg"]
				out["map_player_icon"] = tel["map_player_icon"]
			}
			writeJSON(w, r, http.StatusOK, out)
			return

		case path == "/api/stream":
			flusher, ok := w.(http.Flusher)
			if !ok {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
				return
			}
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			w.Header().Set("Cache-Control", "no-cache")
			w.Header().Set("Connection", "keep-alive")
			w.Header().Set("X-Accel-Buffering", "no")

			_, ch, latest, cancel := s.wtClient.Hub().Subscribe()
			defer cancel()

			var uiCh <-chan []byte
			var latestUI []byte
			var uiCancel func()
			if s.uiStore != nil {
				_, uiCh, latestUI, uiCancel = s.uiStore.Subscribe()
				defer uiCancel()
			}

			writeFrame := func(frame wtclient.StateFrame) bool {
				if len(frame.JSON) == 0 {
					return true
				}
				if _, err := w.Write([]byte("event: state\ndata: ")); err != nil {
					return false
				}
				if _, err := w.Write(frame.JSON); err != nil {
					return false
				}
				if _, err := w.Write([]byte("\n\n")); err != nil {
					return false
				}
				flusher.Flush()
				return true
			}

			writeUIStateFrame := func(raw []byte) bool {
				if len(raw) == 0 {
					return true
				}
				if _, err := w.Write([]byte("event: ui_state\ndata: ")); err != nil {
					return false
				}
				if _, err := w.Write(raw); err != nil {
					return false
				}
				if _, err := w.Write([]byte("\n\n")); err != nil {
					return false
				}
				flusher.Flush()
				return true
			}

			if len(latest.JSON) > 0 {
				if !writeFrame(latest) {
					return
				}
			}
			if len(latestUI) > 0 {
				if !writeUIStateFrame(latestUI) {
					return
				}
			}

			ticker := time.NewTicker(15 * time.Second)
			defer ticker.Stop()
			ctx := r.Context()
			for {
				select {
				case <-ctx.Done():
					return
				case frame, open := <-ch:
					if !open {
						return
					}
					if !writeFrame(frame) {
						return
					}
				case uiRaw, open := <-uiCh:
					if !open {
						uiCh = nil
						continue
					}
					if !writeUIStateFrame(uiRaw) {
						return
					}
				case <-ticker.C:
					if _, err := w.Write([]byte(": ping\n\n")); err != nil {
						return
					}
					flusher.Flush()
				}
			}

		case path == "/api/netinfo":
			info := s.getNetInfo(r.URL.Query().Get("refresh") == "1")
			writeJSON(w, r, http.StatusOK, info)
			return

		case path == "/api/proxy_check":
			if r.URL.Query().Get("refresh") == "1" {
				writeJSON(w, r, http.StatusOK, s.wtClient.RunProxySelfCheck())
				return
			}
			writeJSON(w, r, http.StatusOK, s.wtClient.GetProxyCheck())
			return

		case path == "/api/network":
			forceRefresh := r.URL.Query().Get("refresh") == "1"
			lanURLs, lanEntries := s.getNetworkInfo(forceRefresh)
			info := s.getNetInfo(forceRefresh)
			writeJSON(w, r, http.StatusOK, map[string]any{
				"listen_host": s.listenHost,
				"listen_port": s.listenPort,
				"lan_urls":    lanURLs,
				"lan_entries": lanEntries,
				"primary":     info.Primary,
				"note":        info.Note,
				"container":   info.Container,
			})
			return

		case path == "/api/map.img" || path == "/api/map_img" || path == "/api/map_img.jpg":
			data, ct := s.wtClient.GetMapImage()
			if len(data) == 0 {
				writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Map image unavailable"})
				return
			}
			etag := makeStrongETag(data)
			cacheCtrl := "no-cache"
			if strings.TrimSpace(r.URL.Query().Get("sig")) != "" {
				cacheCtrl = "private, max-age=1800"
			}
			writeCachedBytes(w, r, http.StatusOK, ct, data, nil, etag, cacheCtrl, false)
			return

		case path == "/api/preset_map_img":
			mapID := strings.TrimSpace(r.URL.Query().Get("map_id"))
			if mapID == "" {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Missing map_id"})
				return
			}
			data, ct, etag, ok := s.resolvePresetMapImage(mapID)
			if !ok {
				writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Preset map image unavailable"})
				return
			}
			writeCachedBytes(w, r, http.StatusOK, ct, data, nil, etag, "public, max-age=86400", false)
			return

		case path == "/api/routes":
			s.serveRoutesJSON(w, r)
			return

		case path == "/api/history":
			recs, sum := s.historyStore.GetHistory()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"records": recs,
				"summary": sum,
			})
			return

		case path == "/api/ai/config":
			if s.aiHub != nil {
				writeJSON(w, r, http.StatusOK, s.aiHub.GetLegacyTextConfigMasked())
				return
			}
			writeJSON(w, r, http.StatusOK, s.historyStore.GetAIConfigMasked())
			return

		case path == "/api/ai/hub":
			if s.aiHub == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "AI Hub unavailable"})
				return
			}
			writeJSON(w, r, http.StatusOK, s.aiHub.GetConfigMasked())
			return

		case path == "/api/air/loadouts":
			if s.airLoadouts == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Air loadout store unavailable"})
				return
			}
			userList, builtinList := s.airLoadouts.ListLibrary()
			var currentModel string
			var ias, tas, mach float64
			st := s.wtClient.GetState()
			if tel, ok := st["telemetry"].(map[string]any); ok && tel != nil {
				currentModel, _ = tel["vehicle_type"].(string)
				toNum := func(v any) float64 {
					switch x := v.(type) {
					case float64:
						return x
					case int:
						return float64(x)
					case int64:
						return float64(x)
					default:
						return 0
					}
				}
				ias = toNum(tel["ias_kmh"])
				tas = toNum(tel["tas_kmh"])
				mach = toNum(tel["mach"])
			}
			normKey := airloadout.NormalizeModelKey(currentModel)
			var currentEnv *airloadout.ResolvedAirEnvelope
			if strings.TrimSpace(currentModel) != "" {
				var altM float64
				if tel, ok := st["telemetry"].(map[string]any); ok && tel != nil {
					if v, okV := tel["altitude_m"].(float64); okV {
						altM = v
					}
				}
				env := resolveAirEnvelopeWithOffline(s.airLoadouts, s.offlineData, s.uiStore, currentModel, ias, tas, mach, altM)
				currentEnv = &env
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"file_path":        s.airLoadouts.FilePath(),
				"user_library":     userList,
				"builtin_library":  builtinList,
				"current_model":    currentModel,
				"current_key":      normKey,
				"current_envelope": currentEnv,
			})
			return

		case path == "/api/air/loadouts/export":
			if s.airLoadouts == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Air loadout store unavailable"})
				return
			}
			raw, err := s.airLoadouts.ExportUserJSON()
			if err != nil {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Content-Disposition", `attachment; filename="air_loadouts_backup.json"`)
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(raw)
			return

		case path == "/api/overlay/status":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusOK, overlay.OverlaySnapshot{})
				return
			}
			writeJSON(w, r, http.StatusOK, s.overlayMgr.Snapshot())
			return

		case path == "/api/overlay/monitors":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusOK, map[string]any{"monitors": []overlay.MonitorDescriptor{}})
				return
			}
			snap := s.overlayMgr.RefreshMonitors()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"monitors":           snap.Monitors,
				"active_monitor_key": snap.ActiveMonitorKey,
				"game_monitor_key":   snap.GameMonitorKey,
				"config":             snap.Config,
				"overlay":            snap,
			})
			return

		case path == "/api/ui-state":
			if s.uiStore == nil {
				writeJSON(w, r, http.StatusOK, uistate.DefaultUIState())
				return
			}
			writeJSON(w, r, http.StatusOK, s.uiStore.Snapshot())
			return

		case path == "/api/offline/status":
			if s.offlineData == nil {
				writeJSON(w, r, http.StatusOK, map[string]any{"loaded": false})
				return
			}
			st := s.wtClient.GetState()
			stats := s.offlineData.Stats()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"loaded":             true,
				"stats":              stats,
				"active_terrain_id":  s.offlineData.ActiveTerrainLevelID(),
				"hmap_loaded":        s.offlineData.HasActiveTerrain(),
				"canopy_loaded":      s.offlineData.HasActiveCanopy(),
				"canopy_maps_count":  stats.CanopyIndex.Count,
				"canopy_forest_maps": stats.CanopyForestMaps,
				"terrain_maps_count": stats.TerrainIndex.Count,
				"terrain_map":        st["terrain_map"],
			})
			return

		case path == "/api/offline/missiles":
			if s.offlineData == nil {
				writeJSON(w, r, http.StatusOK, map[string]any{"missiles": []any{}})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"missiles": s.offlineData.ListMissiles(),
			})
			return

		case path == "/api/offline/aircraft":
			if s.offlineData == nil {
				writeJSON(w, r, http.StatusOK, map[string]any{
					"aircraft": []any{},
					"spec":     nil,
					"missiles": []any{},
				})
				return
			}
			model := strings.TrimSpace(r.URL.Query().Get("model"))
			if model != "" {
				spec, missiles := s.offlineData.GetAircraftMissileDetails(model)
				if missiles == nil {
					missiles = []offlinedata.AircraftMissileDetail{}
				}
				bombKey := model
				if spec != nil && spec.ModelKey != "" {
					bombKey = spec.ModelKey
				}
				ironBombs, defBombID := s.offlineData.ResolveIronBombOptionsForAircraft(bombKey)
				if ironBombs == nil {
					ironBombs = []offlinedata.BombSpec{}
				}
				writeJSON(w, r, http.StatusOK, map[string]any{
					"model":           model,
					"spec":            spec,
					"missiles":        missiles,
					"iron_bombs":      ironBombs,
					"default_bomb_id": defBombID,
				})
				return
			}
			q := strings.TrimSpace(r.URL.Query().Get("q"))
			limit := 40
			if lStr := strings.TrimSpace(r.URL.Query().Get("limit")); lStr != "" {
				if lVal, err := strconv.Atoi(lStr); err == nil && lVal > 0 {
					limit = lVal
				}
			}
			list := s.offlineData.SearchAircraft(q, true, limit)
			if list == nil {
				list = []offlinedata.AircraftSearchItem{}
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"aircraft": list,
			})
			return

		case path == "/api/offline/bombs":
			if s.offlineData == nil {
				writeJSON(w, r, http.StatusOK, map[string]any{
					"current_model":     "",
					"current_model_key": "",
					"aircraft_name":     "",
					"recommended":       []any{},
					"iron_recommended":  []any{},
					"default_bomb_id":   "",
					"total_bombs":       0,
					"bombs":             []any{},
				})
				return
			}
			q := strings.TrimSpace(r.URL.Query().Get("q"))
			cat := strings.TrimSpace(r.URL.Query().Get("category"))
			hasModelParam := r.URL.Query().Has("model")
			model := strings.TrimSpace(r.URL.Query().Get("model"))
			if !hasModelParam && model == "" && s.wtClient != nil {
				st := s.wtClient.GetState()
				if tel, ok := st["telemetry"].(map[string]any); ok && tel != nil {
					model, _ = tel["vehicle_type"].(string)
				}
			}
			limit := 0
			if lStr := strings.TrimSpace(r.URL.Query().Get("limit")); lStr != "" {
				if lVal, err := strconv.Atoi(lStr); err == nil && lVal > 0 {
					limit = lVal
				}
			}
			modelKey := offlinedata.NormalizeKey(model)
			aircraftName := ""
			if model != "" {
				if spec, ok := s.offlineData.LookupAircraft(model); ok && spec != nil {
					if spec.ModelKey != "" {
						modelKey = spec.ModelKey
					}
					if spec.NameZh != "" {
						aircraftName = spec.NameZh
					} else if spec.NameEn != "" {
						aircraftName = spec.NameEn
					}
				}
			}
			recommended, defBombID := s.offlineData.ResolveBombOptionsForAircraft(model)
			if recommended == nil {
				recommended = []offlinedata.BombSpec{}
			}
			ironRecommended, ironDefID := s.offlineData.ResolveIronBombOptionsForAircraft(model)
			if ironRecommended == nil {
				ironRecommended = []offlinedata.BombSpec{}
			}
			if model != "" {
				defBombID = ironDefID
			}
			bombs := []offlinedata.BombSpec{}
			includeAll := r.URL.Query().Get("include_all") == "1"
			if q != "" || includeAll || model == "" {
				if found := s.offlineData.SearchBombs(q, cat, limit); found != nil {
					bombs = found
				}
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"current_model":     model,
				"current_model_key": modelKey,
				"aircraft_name":     aircraftName,
				"recommended":       recommended,
				"iron_recommended":  ironRecommended,
				"default_bomb_id":   defBombID,
				"total_bombs":       len(s.offlineData.ListBombs()),
				"bombs":             bombs,
			})
			return

		case strings.HasPrefix(path, "/overlays/"):
			rel := strings.TrimPrefix(path, "/overlays/")
			clean := strings.TrimPrefix(filepath.ToSlash(filepath.Clean("/"+rel)), "/")
			if clean == "" || clean == "." {
				writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "File not found"})
				return
			}
			absTarget, ok := store.SafeJoinWithin(s.routeStore.OverlaysDir, clean)
			if !ok {
				writeJSON(w, r, http.StatusForbidden, map[string]string{"error": "Forbidden path"})
				return
			}
			data, err := os.ReadFile(absTarget)
			if err != nil {
				writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "File not found"})
				return
			}
			writeCachedBytes(w, r, http.StatusOK, "image/png", data, nil, makeStrongETag(data), "public, max-age=3600", false)
			return

		case path == "/" || path == "/index.html":
			s.serveWebAsset(w, r, "index.html")
			return

		case path == "/favicon.ico":
			w.WriteHeader(http.StatusNoContent)
			return

		case strings.HasPrefix(path, "/css/") || strings.HasPrefix(path, "/js/") || strings.HasPrefix(path, "/icons/") || strings.HasPrefix(path, "/assets/") || strings.HasPrefix(path, "/route_maps/"):
			s.serveWebAsset(w, r, strings.TrimPrefix(path, "/"))
			return

		// [SLICE-3E: INTEL TRACKER]
		case path == "/api/debug/intel_mock":
			s.handleIntelMock(w, r, r.URL.Query().Get("action"))
			return

		case path == "/api/debug/intel_diag":
			if s.intelTracker == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "intel tracker unavailable"})
				return
			}
			writeJSON(w, r, http.StatusOK, s.intelTracker.Diagnostics())
			return

		case strings.HasPrefix(path, "/api/mods/") || path == "/api/offline/overview" || path == "/api/offline/refresh/status":
			if s.handleModAndOfflineGET(w, r) {
				return
			}
			writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Not found"})
			return

		default:
			writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
	}

	if r.Method == http.MethodPatch {
		if path != "/api/ui-state" {
			writeJSON(w, r, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
			return
		}
		s.handlePatchUIState(w, r)
		return
	}

	if r.Method == http.MethodPost {
		if strings.HasPrefix(path, "/api/mods/") || path == "/api/offline/refresh" {
			if s.handleModAndOfflinePOST(w, r) {
				return
			}
			writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
		// [SLICE-3E: INTEL TRACKER] Allow empty POST body for /api/debug/intel_mock
		if path == "/api/debug/intel_mock" {
			rawBody, _ := io.ReadAll(io.LimitReader(r.Body, 64*1024))
			action := ""
			if len(bytes.TrimSpace(rawBody)) > 0 {
				var body map[string]any
				if err := json.Unmarshal(rawBody, &body); err == nil && body != nil {
					action, _ = body["action"].(string)
				}
			}
			s.handleIntelMock(w, r, action)
			return
		}
		rawBody, err := io.ReadAll(io.LimitReader(r.Body, 5*1024*1024))
		if err != nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
			return
		}
		var body map[string]any
		if err := json.Unmarshal(rawBody, &body); err != nil || body == nil {
			writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
			return
		}

		switch path {
		case "/api/routes/save":
			mapID, _ := body["map_id"].(string)
			mapID = strings.TrimSpace(mapID)
			if mapID == "" {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Missing map_id"})
				return
			}
			if !store.SafeMapID(mapID) {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid map_id"})
				return
			}
			vLayers, ok := body["vector_layers"].([]any)
			if !ok {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "vector_layers must be a list"})
				return
			}
			if asDefault, _ := body["as_default_preset"].(bool); asDefault {
				for _, raw := range vLayers {
					if lMap, ok := raw.(map[string]any); ok {
						if elems, ok := lMap["elements"].([]any); ok && len(elems) > 0 {
							lMap["visible"] = true
						}
					}
				}
			}
			var pLayers []any
			if rawP, ok := body["png_layers"].([]any); ok {
				pLayers = rawP
			}
			mapName, _ := body["map_name"].(string)
			updated, err := s.routeStore.SaveMapLayers(mapID, vLayers, pLayers, strings.TrimSpace(mapName))
			if err != nil {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			s.invalidateRoutesCache()
			s.wtClient.RefreshMatch()
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "map_id": mapID, "map": updated})
			return

		case "/api/maps/bind":
			mapID, _ := body["map_id"].(string)
			sig, _ := body["signature"].(string)
			mapID = strings.TrimSpace(mapID)
			sig = strings.TrimSpace(sig)
			if mapID == "" || sig == "" {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Both map_id and signature are required"})
				return
			}
			if !store.SafeMapID(mapID) {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid map_id"})
				return
			}
			physHint, _ := body["physical_hint"].(map[string]any)
			mapName, _ := body["map_name"].(string)
			visualHash, _ := body["visual_hash"].(string)
			visualHash = strings.TrimSpace(visualHash)
			if visualHash == "" {
				if imgBytes, _ := s.wtClient.GetMapImage(); len(imgBytes) > 0 {
					if dh, _, ok := store.ComputeVisualFingerprint(imgBytes); ok {
						visualHash = store.FormatVisualHash(dh)
					}
				}
			}
			updatedCfg, err := s.routeStore.BindSignatureWithVisual(mapID, sig, visualHash, physHint, strings.TrimSpace(mapName))
			if err != nil {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			s.invalidateRoutesCache()
			s.wtClient.RefreshMatch()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":                 true,
				"config":             updatedCfg,
				"available_overlays": s.routeStore.ListOverlayPNGs(),
			})
			return

		case "/api/maps/create":
			mapID, _ := body["map_id"].(string)
			name, _ := body["name"].(string)
			mapID = strings.TrimSpace(mapID)
			name = strings.TrimSpace(name)
			if mapID == "" || name == "" {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Both map_id and name are required"})
				return
			}
			if !store.SafeMapID(mapID) {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid map_id"})
				return
			}
			sig, _ := body["signature"].(string)
			physHint, _ := body["physical_hint"].(map[string]any)
			updatedCfg, err := s.routeStore.CreateMap(mapID, name, strings.TrimSpace(sig), physHint)
			if err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			s.invalidateRoutesCache()
			s.wtClient.RefreshMatch()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":                 true,
				"map_id":             mapID,
				"config":             updatedCfg,
				"available_overlays": s.routeStore.ListOverlayPNGs(),
			})
			return

		case "/api/control/target":
			action, _ := body["action"].(string)
			action = strings.TrimSpace(strings.ToLower(action))
			seq, err := s.targetCtrl.Push(action)
			if err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "seq": seq, "action": action})
			return

		case "/api/danger_config":
			var radiusM int
			if rVal, ok := body["radius_m"].(float64); ok {
				radiusM = int(rVal)
			}
			mode, _ := body["mode"].(string)
			s.wtClient.SetDangerConfig(radiusM, strings.TrimSpace(strings.ToLower(mode)))
			if s.uiStore != nil {
				patch := make(map[string]any)
				if radiusM > 0 {
					patch["wreck_danger_radius_m"] = float64(radiusM)
				}
				if mode != "" {
					patch["danger_zone_mode"] = strings.TrimSpace(strings.ToLower(mode))
				}
				if len(patch) > 0 {
					if snap, changed, err := s.uiStore.Patch(patch, "danger_config"); err == nil && changed {
						s.syncSharedUIStateToSubsystems(snap)
					}
				}
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
			return

		case "/api/ui-state":
			s.handlePatchUIStateBody(w, r, body)
			return

		case "/api/history/record":
			var in history.MatchInput
			_ = json.Unmarshal(rawBody, &in)
			if s.airCollector != nil {
				bundle := s.airCollector.SnapshotOrConsume(in.MatchID)
				if strings.TrimSpace(in.MapID) == "" && bundle.MapID != "" {
					in.MapID = bundle.MapID
				}
				if len(in.TrackPoints) == 0 && len(bundle.TrackPoints) > 0 {
					in.TrackPoints = bundle.TrackPoints
				}
				if len(in.AirEvents) == 0 && len(bundle.AirEvents) > 0 {
					in.AirEvents = bundle.AirEvents
				}
				if in.AirSummary == nil && bundle.AirSummary != nil {
					in.AirSummary = bundle.AirSummary
				}
			}
			if isGhost, reason := history.IsGhostMatchInput(in); isGhost {
				recs, sum := s.historyStore.GetHistory()
				writeJSON(w, r, http.StatusOK, map[string]any{
					"ok":      true,
					"skipped": true,
					"reason":  reason,
					"records": recs,
					"summary": sum,
				})
				return
			}
			rec, recs, sum, err := s.historyStore.RecordMatch(in)
			if err != nil {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":      true,
				"record":  rec,
				"records": recs,
				"summary": sum,
			})
			return

		case "/api/history/clear":
			recs, sum, err := s.historyStore.ClearHistory()
			if err != nil {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":      true,
				"records": recs,
				"summary": sum,
			})
			return

		case "/api/history/annotate":
			var body struct {
				ID           string `json:"id"`
				ManualResult string `json:"manual_result"`
				ManualNote   string `json:"manual_note"`
			}
			if err := json.Unmarshal(rawBody, &body); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
				return
			}
			rec, recs, sum, err := s.historyStore.AnnotateMatch(body.ID, body.ManualResult, body.ManualNote)
			if err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":      true,
				"record":  rec,
				"records": recs,
				"summary": sum,
			})
			return

		case "/api/ai/config":
			enabled, _ := body["enabled"].(bool)
			baseURL, _ := body["base_url"].(string)
			apiKey, _ := body["api_key"].(string)
			model, _ := body["model"].(string)
			if s.aiHub != nil {
				masked, err := s.aiHub.SaveLegacyTextConfig(enabled, baseURL, apiKey, model)
				if err != nil {
					writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
					return
				}
				writeJSON(w, r, http.StatusOK, map[string]any{
					"ok":     true,
					"config": masked,
				})
				return
			}
			masked, err := s.historyStore.SaveAIConfig(enabled, baseURL, apiKey, model)
			if err != nil {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":     true,
				"config": masked,
			})
			return

		case "/api/ai/hub":
			if s.aiHub == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "AI Hub unavailable"})
				return
			}
			var in aihub.SaveHubInput
			if err := json.Unmarshal(rawBody, &in); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
				return
			}
			masked, err := s.aiHub.SaveConfig(in)
			if err != nil {
				writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":     true,
				"config": masked,
			})
			return

		case "/api/ai/hub/test":
			if s.aiHub == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "AI Hub unavailable"})
				return
			}
			var in aihub.SlotTestInput
			if err := json.Unmarshal(rawBody, &in); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
				return
			}
			res := s.aiHub.TestConnection(r.Context(), in)
			writeJSON(w, r, http.StatusOK, res)
			return

		case "/api/air/loadouts/save":
			if s.airLoadouts == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Air loadout store unavailable"})
				return
			}
			var in airloadout.UpsertPresetInput
			if err := json.Unmarshal(rawBody, &in); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
				return
			}
			entry, err := s.airLoadouts.UpsertUserPreset(in)
			if err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if s.wtClient != nil {
				s.wtClient.NotifyExtraStateChanged()
			}
			userList, _ := s.airLoadouts.ListLibrary()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":           true,
				"entry":        entry,
				"user_library": userList,
			})
			return

		case "/api/air/loadouts/delete":
			if s.airLoadouts == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Air loadout store unavailable"})
				return
			}
			var in airloadout.DeletePresetInput
			if err := json.Unmarshal(rawBody, &in); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "invalid JSON"})
				return
			}
			if err := s.airLoadouts.DeleteUserPreset(in.ModelKey, in.PresetID); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if s.wtClient != nil {
				s.wtClient.NotifyExtraStateChanged()
			}
			userList, _ := s.airLoadouts.ListLibrary()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":           true,
				"user_library": userList,
			})
			return

		case "/api/air/loadouts/import":
			if s.airLoadouts == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Air loadout store unavailable"})
				return
			}
			merge := true
			if m, ok := body["merge"].(bool); ok {
				merge = m
			}
			var importBytes []byte
			if rawStr, ok := body["raw_json"].(string); ok && strings.TrimSpace(rawStr) != "" {
				importBytes = []byte(rawStr)
			} else {
				importBytes = rawBody
			}
			cnt, err := s.airLoadouts.ImportUserJSON(importBytes, merge)
			if err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if s.wtClient != nil {
				s.wtClient.NotifyExtraStateChanged()
			}
			userList, _ := s.airLoadouts.ListLibrary()
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":           true,
				"imported":     cnt,
				"user_library": userList,
			})
			return

		case "/api/air/loadouts/extract":
			if s.airLoadouts == nil || s.aiHub == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "AI Hub or loadout store unavailable"})
				return
			}
			imgDataURL, _ := body["image_data_url"].(string)
			fallbackKey, _ := body["model_key"].(string)
			res, err := airloadout.ExtractFromScreenshot(r.Context(), s.aiHub, imgDataURL, fallbackKey)
			if err != nil {
				code := "extract_failed"
				status := http.StatusBadRequest
				if errors.Is(err, airloadout.ErrVisionNotConfigured) {
					code = "vision_not_configured"
					status = http.StatusPreconditionFailed
				}
				writeJSON(w, r, status, map[string]any{
					"ok":         false,
					"error_code": code,
					"error":      err.Error(),
				})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":     true,
				"result": res,
			})
			return

		case "/api/overlay/start":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			baseHost := "127.0.0.1"
			if s.listenHost != "" && !isWildcardHost(s.listenHost) {
				baseHost = s.listenHost
			}
			port := s.listenPort
			if port <= 0 {
				port = s.appCfg.ServerPort
			}
			targetURL := fmt.Sprintf("http://%s", net.JoinHostPort(baseHost, strconv.Itoa(port)))
			if err := s.overlayMgr.Start(targetURL); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]any{
					"ok":      false,
					"error":   err.Error(),
					"overlay": s.overlayMgr.Snapshot(),
				})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "overlay": s.overlayMgr.Snapshot()})
			return

		case "/api/overlay/stop":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
				return
			}
			_ = s.overlayMgr.Stop()
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "overlay": s.overlayMgr.Snapshot()})
			return

		case "/api/overlay/config":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			cfg, err := s.overlayMgr.UpdateConfig(body)
			if err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
				return
			}
			if s.uiStore != nil {
				sharedPatch := extractSharedOverlayPatch(body)
				if len(sharedPatch) > 0 {
					if snap, changed, err := s.uiStore.Patch(sharedPatch, "overlay_config"); err == nil && changed {
						s.syncSharedUIStateToSubsystems(snap)
					}
				}
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "config": cfg, "overlay": s.overlayMgr.Snapshot()})
			return

		case "/api/overlay/bounds":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			var b overlay.OverlayBounds
			if x, ok := body["x"].(float64); ok {
				b.X = int(x)
			}
			if y, ok := body["y"].(float64); ok {
				b.Y = int(y)
			}
			if wVal, ok := body["width"].(float64); ok {
				b.Width = int(wVal)
			}
			if hVal, ok := body["height"].(float64); ok {
				b.Height = int(hVal)
			}
			saveNow, _ := body["save"].(bool)
			out := s.overlayMgr.SetBounds(b, saveNow)
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "bounds": out})
			return

		case "/api/overlay/action":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			action, _ := body["action"].(string)
			action = strings.TrimSpace(strings.ToLower(action))
			switch action {
			case "toggle_visible":
				s.overlayMgr.ToggleVisible()
			case "toggle_interactive":
				s.overlayMgr.ToggleInteractive()
			case "set_visible":
				v, _ := body["value"].(bool)
				s.overlayMgr.SetVisible(v)
			case "set_interactive":
				v, _ := body["value"].(bool)
				s.overlayMgr.SetInteractive(v)
			case "fit_monitor":
				s.overlayMgr.FitTargetMonitor()
			case "refresh_monitors":
				s.overlayMgr.RefreshMonitors()
			case "start_two_point_align":
				if err := s.overlayMgr.StartTwoPointAlign(); err != nil {
					writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": err.Error()})
					return
				}
			case "finish_two_point_align":
				s.overlayMgr.FinishTwoPointAlign(true)
			case "cancel_two_point_align":
				s.overlayMgr.FinishTwoPointAlign(false)
			case "dismiss_fullscreen_warn":
				s.overlayMgr.DismissFullscreenWarning()
			case "check_fullscreen":
				s.overlayMgr.CheckFullscreenNow()
			case "set_dock_mode":
				mode, _ := body["mode"].(string)
				s.overlayMgr.SetActiveDockMode(mode)
			case "set_cas_minimap_temp_reveal":
				v, _ := body["value"].(bool)
				s.overlayMgr.SetCasMinimapTempReveal(v)
			case "set_air_manual_bg_opacity":
				if raw, hasVal := body["value"]; hasVal && raw != nil {
					if fv, okF := raw.(float64); okF && fv == fv && fv > -1e9 && fv < 1e9 {
						s.overlayMgr.SetAirManualBgOpacity(&fv)
					} else {
						writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid air_manual_bg_opacity value"})
						return
					}
				} else {
					s.overlayMgr.SetAirManualBgOpacity(nil)
				}
			default:
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid overlay action"})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "overlay": s.overlayMgr.Snapshot()})
			return

		case "/api/overlay/hotkey_capture":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			capturing, _ := body["capturing"].(bool)
			s.overlayMgr.SetHotkeyCapture(capturing)
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "overlay": s.overlayMgr.Snapshot()})
			return

		case "/api/overlay/achievement":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			tier, _ := body["tier"].(string)
			title, _ := body["title"].(string)
			subtitle, _ := body["subtitle"].(string)
			badge, _ := body["badge"].(string)
			var durMs int
			if d, ok := body["duration_ms"].(float64); ok {
				durMs = int(d)
			}
			evt := s.overlayMgr.TriggerAchievement(tier, title, subtitle, badge, durMs)
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true, "event": evt, "overlay": s.overlayMgr.Snapshot()})
			return

		case "/api/overlay/minimap_rect":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			var mr overlay.MinimapClientRect
			if err := json.Unmarshal(rawBody, &mr); err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid minimap_rect JSON"})
				return
			}
			s.overlayMgr.SetMinimapRect(mr)
			writeJSON(w, r, http.StatusOK, map[string]any{"ok": true})
			return

		case "/api/overlay/auto_align":
			if s.overlayMgr == nil {
				writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "Overlay manager unavailable"})
				return
			}
			dockMode, _ := body["dock_mode"].(string)
			match, err := s.overlayMgr.AutoAlignForMode(true, dockMode)
			if err != nil {
				writeJSON(w, r, http.StatusBadRequest, map[string]any{
					"ok":      false,
					"error":   err.Error(),
					"match":   match,
					"overlay": s.overlayMgr.Snapshot(),
				})
				return
			}
			writeJSON(w, r, http.StatusOK, map[string]any{
				"ok":      true,
				"match":   match,
				"overlay": s.overlayMgr.Snapshot(),
			})
			return

		default:
			writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
	}

	writeJSON(w, r, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
}

func (s *serverCtx) handlePatchUIState(w http.ResponseWriter, r *http.Request) {
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
	if err != nil {
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid request body"})
		return
	}
	var body map[string]any
	if err := json.Unmarshal(rawBody, &body); err != nil || body == nil {
		writeJSON(w, r, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	s.handlePatchUIStateBody(w, r, body)
}

func (s *serverCtx) handlePatchUIStateBody(w http.ResponseWriter, r *http.Request, body map[string]any) {
	if s.uiStore == nil {
		writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "UI state store unavailable"})
		return
	}
	clientID, _ := body["client_id"].(string)
	patch := body
	if nested, ok := body["patch"].(map[string]any); ok && nested != nil {
		patch = nested
	}
	if s.airLoadouts != nil {
		if rawPresets, ok := patch["air_selected_presets"].(map[string]any); ok {
			for rawMK, rawPid := range rawPresets {
				mk := strings.TrimSpace(rawMK)
				pid, okS := rawPid.(string)
				pid = strings.TrimSpace(pid)
				if mk == "" || !okS || pid == "" || strings.HasPrefix(pid, "phys:") {
					continue
				}
				preset, found := s.airLoadouts.FindPreset(mk, pid)
				if !found || (preset.DefaultBombID == "" && len(preset.BombIDs) == 0) {
					continue
				}
				defBomb := preset.DefaultBombID
				if defBomb == "" {
					defBomb = preset.BombIDs[0]
				}
				byVeh, _ := patch["bombing_bomb_by_vehicle"].(map[string]any)
				if byVeh == nil {
					byVeh = make(map[string]any)
					patch["bombing_bomb_by_vehicle"] = byVeh
				}
				if _, hasExplicit := byVeh[mk]; !hasExplicit {
					byVeh[mk] = defBomb
				}
				if _, hasSel := patch["bombing_selected_bomb_id"]; !hasSel {
					patch["bombing_selected_bomb_id"] = ""
				}
				if len(preset.BombIDs) > 0 {
					listByVeh, _ := patch["bombing_bombs_by_vehicle"].(map[string]any)
					if listByVeh == nil {
						listByVeh = make(map[string]any)
						patch["bombing_bombs_by_vehicle"] = listByVeh
					}
					if _, hasExplicitList := listByVeh[mk]; !hasExplicitList {
						listByVeh[mk] = preset.BombIDs
					}
				}
			}
		}
	}
	snap, changed, err := s.uiStore.Patch(patch, clientID)
	if err != nil {
		writeJSON(w, r, http.StatusInternalServerError, map[string]string{"error": err.Error()})
		return
	}
	if changed {
		s.syncSharedUIStateToSubsystems(snap)
	}
	writeJSON(w, r, http.StatusOK, map[string]any{
		"ok":       true,
		"changed":  changed,
		"ui_state": snap,
	})
}

// [SLICE-3E: INTEL TRACKER] Local debug mock trigger (/api/debug/intel_mock).
func (s *serverCtx) handleIntelMock(w http.ResponseWriter, r *http.Request, action string) {
	if s.intelMock == nil || s.intelTracker == nil {
		writeJSON(w, r, http.StatusServiceUnavailable, map[string]string{"error": "intel tracker unavailable"})
		return
	}
	act := strings.TrimSpace(strings.ToLower(action))
	if act == "" {
		if r.Method == http.MethodGet {
			act = "status"
		} else {
			act = "start"
		}
	}
	notify := func() {
		if s.wtClient != nil {
			s.wtClient.NotifyExtraStateChanged()
		}
	}
	switch act {
	case "start":
		if s.uiStore != nil && !s.uiStore.Snapshot().IntelTrackerEnabled {
			if snap, changed, err := s.uiStore.Patch(map[string]any{"intel_tracker_enabled": true}, "intel_mock"); err == nil && changed {
				s.syncSharedUIStateToSubsystems(snap)
			}
		}
		ok, msg := s.intelMock.Start(notify)
		writeJSON(w, r, http.StatusOK, map[string]any{
			"ok":            ok,
			"message":       msg,
			"intel_tracker": s.intelTracker.Snapshot(time.Now()),
		})
	case "stop":
		s.intelMock.Stop(notify)
		writeJSON(w, r, http.StatusOK, map[string]any{
			"ok":            true,
			"message":       "mock scenario stopped",
			"intel_tracker": s.intelTracker.Snapshot(time.Now()),
		})
	default:
		writeJSON(w, r, http.StatusOK, map[string]any{
			"ok":            true,
			"running":       s.intelMock.IsRunning(),
			"intel_tracker": s.intelTracker.Snapshot(time.Now()),
		})
	}
}

func extractSharedOverlayPatch(body map[string]any) map[string]any {
	out := make(map[string]any)
	copyIf := func(srcKey, dstKey string) {
		if v, ok := body[srcKey]; ok {
			out[dstKey] = v
		}
	}
	copyIf("strategy_tier", "strategy_tier")
	copyIf("minimap_follow_player", "follow_player")
	copyIf("minimap_heading_up", "heading_up")
	copyIf("achievement_enabled", "achievement_enabled")
	copyIf("achievement_sound", "achievement_sound")
	copyIf("achievement_position", "achievement_position")
	copyIf("compass_enabled", "compass_enabled")
	copyIf("compass_hide_on_standby", "compass_hide_on_standby")
	copyIf("minimap_enabled", "minimap_enabled")
	copyIf("minimap_hide_on_standby", "minimap_hide_on_standby")
	return out
}

func (s *serverCtx) syncSharedUIStateToSubsystems(snap uistate.UIState) {
	if s.wtClient != nil {
		s.wtClient.SetDangerConfig(snap.WreckDangerRadiusM, snap.DangerZoneMode)
	}
	// [SLICE-3E: INTEL TRACKER]
	if s.intelTracker != nil {
		s.intelTracker.SetEnabled(snap.IntelTrackerEnabled)
	}
	if s.overlayMgr != nil {
		cur := s.overlayMgr.Snapshot().Config
		ovPatch := make(map[string]any)
		if cur.StrategyTier != snap.StrategyTier {
			ovPatch["strategy_tier"] = snap.StrategyTier
		}
		if cur.MinimapFollowPlayer != snap.FollowPlayer {
			ovPatch["minimap_follow_player"] = snap.FollowPlayer
		}
		if cur.MinimapHeadingUp != snap.HeadingUp {
			ovPatch["minimap_heading_up"] = snap.HeadingUp
		}
		if cur.AchievementEnabled != snap.AchievementEnabled {
			ovPatch["achievement_enabled"] = snap.AchievementEnabled
		}
		if cur.AchievementSound != snap.AchievementSound {
			ovPatch["achievement_sound"] = snap.AchievementSound
		}
		if cur.AchievementPosition != snap.AchievementPosition {
			ovPatch["achievement_position"] = snap.AchievementPosition
		}
		if cur.CompassEnabled != snap.CompassEnabled {
			ovPatch["compass_enabled"] = snap.CompassEnabled
		}
		if cur.CompassHideOnStandby != snap.CompassHideOnStandby {
			ovPatch["compass_hide_on_standby"] = snap.CompassHideOnStandby
		}
		if cur.MinimapEnabled != snap.MinimapEnabled {
			ovPatch["minimap_enabled"] = snap.MinimapEnabled
		}
		if cur.MinimapHideOnStandby != snap.MinimapHideOnStandby {
			ovPatch["minimap_hide_on_standby"] = snap.MinimapHideOnStandby
		}
		if len(ovPatch) > 0 {
			_, _ = s.overlayMgr.UpdateConfig(ovPatch)
		}
	}
	if s.wtClient != nil {
		s.wtClient.NotifyExtraStateChanged()
	}
}

func (s *serverCtx) getNetInfo(forceRefresh bool) netprobe.Info {
	if !isWildcardHost(s.listenHost) {
		return netprobe.Detect(s.listenHost, s.listenPort)
	}
	s.lanMu.Lock()
	defer s.lanMu.Unlock()
	if !forceRefresh && !s.netInfoAt.IsZero() && time.Since(s.netInfoAt) < 4*time.Second {
		return cloneNetInfo(s.netInfo)
	}
	info := netprobe.Detect(s.listenHost, s.listenPort)
	s.netInfo = info
	s.netInfoAt = time.Now()
	return cloneNetInfo(info)
}

func cloneNetInfo(info netprobe.Info) netprobe.Info {
	info.Candidates = append([]netprobe.Entry(nil), info.Candidates...)
	return info
}

func (s *serverCtx) getNetworkInfo(forceRefresh bool) ([]string, []lanEntry) {
	info := s.getNetInfo(forceRefresh)
	if len(info.Candidates) == 0 {
		return nil, nil
	}
	urls := make([]string, 0, len(info.Candidates))
	entries := make([]lanEntry, 0, len(info.Candidates))
	for _, e := range info.Candidates {
		urls = append(urls, e.URL)
		entries = append(entries, e)
	}
	return urls, entries
}

func isWildcardHost(host string) bool {
	host = strings.TrimSpace(host)
	return host == "" || host == "0.0.0.0" || host == "::" || host == "[::]"
}

func detectLANIPv4() []string {
	info := netprobe.Detect("0.0.0.0", 0)
	out := make([]string, 0, len(info.Candidates))
	for _, e := range info.Candidates {
		if !e.Virtual {
			out = append(out, e.IP)
		}
	}
	return out
}

func openBrowser(urlStr string) {
	switch runtime.GOOS {
	case "windows":
		_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", urlStr).Start()
	case "darwin":
		_ = exec.Command("open", urlStr).Start()
	default:
		_ = exec.Command("xdg-open", urlStr).Start()
	}
}

func resolveAirEnvelopeWithOffline(
	airLoadouts *airloadout.Store,
	offlineData *offlinedata.Store,
	uiStore *uistate.Store,
	model string,
	ias, tas, mach, altM float64,
) airloadout.ResolvedAirEnvelope {
	normKey := airloadout.NormalizeModelKey(model)
	prefID := ""
	envMode := "own"
	threatID := ""
	if uiStore != nil {
		snap := uiStore.Snapshot()
		if normKey != "" {
			prefID = snap.AirSelectedPresets[normKey]
		}
		if snap.AirEnvelopeMode == "threat" {
			envMode = "threat"
		}
		threatID = snap.AirThreatMissileID
	}

	effMach := mach
	if effMach <= 0 && tas > 10 {
		effMach = (tas / 3.6) / offlinedata.SpeedOfSound(altM)
	}

	baseEnv := airLoadouts.Resolve(model, ias, tas, effMach, prefID)
	baseEnv.EnvelopeMode = envMode
	baseEnv.ThreatMissileID = threatID

	var availMissiles []offlinedata.AircraftMissileRef
	if offlineData != nil {
		if acM, ok := offlineData.LookupAircraftMissiles(model); ok && len(acM.Missiles) > 0 {
			availMissiles = acM.Missiles
			baseEnv.AvailableMissiles = availMissiles
		}
		if spec, ok := offlineData.LookupAircraft(model); ok && spec != nil {
			if !airloadout.IsPlaceholderDisplayName(spec.NameZh) {
				baseEnv.DisplayName = spec.NameZh
			} else if !airloadout.IsPlaceholderDisplayName(spec.NameEn) {
				baseEnv.DisplayName = spec.NameEn
			}
		}
	}

	// Threat-missile override mode (24-sector enemy threat envelope)
	if envMode == "threat" && offlineData != nil && threatID != "" {
		if physEnv, ok := offlineData.InterpolateEnvelope(threatID, altM, effMach, "threat"); ok {
			baseEnv.PhysicsEnvelope = physEnv
			baseEnv.Source = "offline_physics"
			baseEnv.TierLabel = "假想敌威胁包线"
			baseEnv.ActivePresetID = "threat:" + physEnv.MissileID
			baseEnv.ActivePreset = airloadout.LoadoutPreset{
				ID:           "threat:" + physEnv.MissileID,
				Name:         "敌威胁 · " + physEnv.DisplayName,
				InnerRadiusM: physEnv.HeadOnRNezM,
				OuterRadiusM: physEnv.HeadOnRMaxM,
				InnerLabel:   "NEZ",
				OuterLabel:   physEnv.GuidanceType,
			}
			return baseEnv
		}
	}

	// Respect explicit non-physics user custom preset selection (and bind 3B 24-sector envelope if missile_ids attached)
	if prefID != "" && !strings.HasPrefix(prefID, "phys:") && baseEnv.Source == "user" {
		if offlineData != nil && len(baseEnv.ActivePreset.MissileIDs) > 0 {
			primaryID := pickPrimaryMissileFromIDs(offlineData, baseEnv.ActivePreset.MissileIDs)
			if physEnv, ok := offlineData.InterpolateEnvelope(primaryID, altM, effMach, "own"); ok {
				baseEnv.PhysicsEnvelope = physEnv
				baseEnv.ActivePreset.InnerRadiusM = physEnv.HeadOnRNezM
				baseEnv.ActivePreset.OuterRadiusM = physEnv.HeadOnRMaxM
				baseEnv.ActivePreset.OuterLabel = physEnv.GuidanceType
				baseEnv.TierLabel = "自定义挂载 · 3B真物理"
			}
		}
		return baseEnv
	}

	// Own-aircraft offline 24-sector physics missiles
	if offlineData != nil && len(availMissiles) > 0 {
		physPresets := make([]airloadout.LoadoutPreset, 0, len(availMissiles)+len(baseEnv.Presets))
		for _, m := range availMissiles {
			disp := m.NameEn
			if disp == "" {
				disp = m.NameZh
			}
			if disp == "" {
				disp = m.ID
			}
			rMax, rNez := 12000, 4000
			if pe, ok := offlineData.InterpolateEnvelope(m.ID, altM, effMach, "own"); ok {
				rMax = pe.HeadOnRMaxM
				rNez = pe.HeadOnRNezM
			}
			physPresets = append(physPresets, airloadout.LoadoutPreset{
				ID:           "phys:" + m.ID,
				Name:         disp,
				InnerRadiusM: rNez,
				OuterRadiusM: rMax,
				InnerLabel:   "NEZ",
				OuterLabel:   m.GuidanceType,
			})
		}
		if baseEnv.Source == "user" {
			physPresets = append(physPresets, baseEnv.Presets...)
		}

		activeMissileID := ""
		if strings.HasPrefix(prefID, "phys:") {
			candID := strings.TrimPrefix(prefID, "phys:")
			for _, m := range availMissiles {
				if m.ID == candID {
					activeMissileID = candID
					break
				}
			}
		}
		if activeMissileID == "" {
			if acM, ok := offlineData.LookupAircraftMissiles(model); ok {
				activeMissileID = offlineData.PickDefaultMissileID(acM)
			}
		}

		if physEnv, ok := offlineData.InterpolateEnvelope(activeMissileID, altM, effMach, "own"); ok {
			baseEnv.Source = "offline_physics"
			baseEnv.TierLabel = "离线真物理库"
			baseEnv.PhysicsEnvelope = physEnv
			baseEnv.Presets = physPresets
			baseEnv.ActivePresetID = "phys:" + physEnv.MissileID
			for _, p := range physPresets {
				if p.ID == baseEnv.ActivePresetID {
					baseEnv.ActivePreset = p
					break
				}
			}
			return baseEnv
		}
	}

	return baseEnv
}

func pickPrimaryMissileFromIDs(offlineData *offlinedata.Store, ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	rankG := func(g string) int {
		switch strings.ToUpper(strings.TrimSpace(g)) {
		case "ARH":
			return 3
		case "SARH":
			return 2
		case "IR":
			return 1
		default:
			return 0
		}
	}
	bestID := ids[0]
	bestRank := -1
	bestRange := -1.0
	for _, id := range ids {
		rk := 0
		rng := 0.0
		if meta, ok := offlineData.GetMissileMeta(id); ok {
			rk = rankG(meta.GuidanceType)
			rng = meta.SlM09HeadRMaxM
		}
		if rk > bestRank || (rk == bestRank && rng > bestRange) {
			bestRank = rk
			bestRange = rng
			bestID = id
		}
	}
	return bestID
}

func attachAirEnvelopeResolver(client *wtclient.Client, airLoadouts *airloadout.Store, offlineData *offlinedata.Store, uiStore *uistate.Store) {
	if client == nil || airLoadouts == nil {
		return
	}
	client.SetAirEnvelopeResolver(func(model string, ias, tas, mach, altM float64) any {
		return resolveAirEnvelopeWithOffline(airLoadouts, offlineData, uiStore, model, ias, tas, mach, altM)
	})
}

func resolveBaseDir() string {
	exe, err := os.Executable()
	if err == nil {
		dir := filepath.Dir(exe)
		if _, err := os.Stat(filepath.Join(dir, "routes", "routes_config.json")); err == nil {
			return dir
		}
	}
	wd, err := os.Getwd()
	if err == nil {
		if _, err := os.Stat(filepath.Join(wd, "routes", "routes_config.json")); err == nil {
			return wd
		}
		return wd
	}
	return "."
}

func main() {
	overlay.EnsureProcessDPIAwareness()
	baseDir := resolveBaseDir()
	if _, crashErr := crashlog.Init(baseDir); crashErr != nil {
		fmt.Fprintf(os.Stderr, "[WT Tactical Map] 初始化崩溃日志失败: %v\n", crashErr)
	}
	defer crashlog.Recover("main")

	appCfg := loadAppConfig(baseDir)

	hostFlag := flag.String("host", appCfg.ServerHost, "Bind host address")
	portFlag := flag.Int("port", appCfg.ServerPort, "Bind HTTP port")
	mockFlag := flag.Bool("mock", false, "Enable offline mock 8111 data mode")
	noBrowser := flag.Bool("no-browser", false, "Do not open browser automatically")
	noHotkeys := flag.Bool("no-hotkeys", false, "Disable the global numpad hotkey listener (avoids antivirus heuristic flags)")
	overlayFlag := flag.Bool("overlay", false, "Launch desktop transparent overlay automatically on startup")
	devFlag := flag.Bool("dev", false, "Serve web/ assets from disk instead of embedded FS")
	flag.Parse()

	rs, err := store.NewRouteStore(baseDir, EmbeddedRoutesConfig)
	if err != nil {
		crashlog.LogError("main.NewRouteStore", "%v", err)
		fmt.Fprintf(os.Stderr, "[WT Tactical Map] 初始化 RouteStore 失败: %v\n", err)
		os.Exit(1)
	}

	client := wtclient.NewClient(appCfg, rs, *mockFlag)
	client.SetBombDropLogPath(filepath.Join(baseDir, "logs", "bomb_drops.log"))
	defer client.CloseBombDropLog()
	client.Start()
	defer client.Stop()
	if pc := client.GetProxyCheck(); pc.ProxySuspected {
		fmt.Fprintf(os.Stderr, "[WT-8111 代理警告] %s (%s)\n", pc.Message, pc.Reason)
	}

	targetCtrl := hotkeys.NewTargetControlQueue()
	stopHotkeys := func() {}
	enableGlobalHotkeys := !(*noHotkeys || appCfg.DisableGlobalHotkeys)
	if !enableGlobalHotkeys {
		fmt.Println("[战雷战术面板] 全局小键盘热键已关闭（-no-hotkeys 或配置 disable_global_hotkeys=true）")
	} else {
		stopHotkeys = hotkeys.StartGlobalNumpadListener(targetCtrl)
	}
	defer stopHotkeys()

	overlayMgr := overlay.NewManager(baseDir, rs.RoutesDir)
	overlayMgr.SetAutoAlignSource(func() overlay.MatchAlignContext {
		st := client.GetState()
		inMatch, _ := st["in_match"].(bool)
		isGround, _ := st["is_ground_scale"].(bool)
		var mapGen int
		switch g := st["map_generation"].(type) {
		case int:
			mapGen = g
		case float64:
			mapGen = int(g)
		}
		playerAlive := false
		if objsTyped, ok := st["objects"].([]map[string]any); ok {
			for _, m := range objsTyped {
				if role, _ := m["role"].(string); role == "player" {
					playerAlive = true
					break
				}
			}
		} else if objs, ok := st["objects"].([]any); ok {
			for _, raw := range objs {
				if m, ok := raw.(map[string]any); ok {
					if role, _ := m["role"].(string); role == "player" {
						playerAlive = true
						break
					}
				}
			}
		}
		imgBytes, _ := client.GetMapImage()
		var gridStepX, gridStepY, worldSpanX, worldSpanY float64
		if mi, ok := st["map_info"].(map[string]any); ok && mi != nil {
			parsePair := func(raw any) (float64, float64, bool) {
				switch arr := raw.(type) {
				case []any:
					if len(arr) >= 2 {
						x, ok1 := arr[0].(float64)
						y, ok2 := arr[1].(float64)
						if ok1 && ok2 {
							return x, y, true
						}
					}
				case []float64:
					if len(arr) >= 2 {
						return arr[0], arr[1], true
					}
				}
				return 0, 0, false
			}
			if gx, gy, okG := parsePair(mi["grid_steps"]); okG {
				gridStepX = gx
				gridStepY = gy
			}
			if minX, minY, okMin := parsePair(mi["map_min"]); okMin {
				if maxX, maxY, okMax := parsePair(mi["map_max"]); okMax {
					if spanX := maxX - minX; spanX < 0 {
						worldSpanX = -spanX
					} else {
						worldSpanX = spanX
					}
					if spanY := maxY - minY; spanY < 0 {
						worldSpanY = -spanY
					} else {
						worldSpanY = spanY
					}
				}
			}
		}
		return overlay.MatchAlignContext{
			InMatch:       inMatch,
			IsGroundScale: isGround,
			IsAirContext:  wtclient.IsAirOverlayContext(st),
			MapGeneration: mapGen,
			PlayerAlive:   playerAlive,
			MapImageBytes: imgBytes,
			GridStepX:     gridStepX,
			GridStepY:     gridStepY,
			WorldSpanX:    worldSpanX,
			WorldSpanY:    worldSpanY,
		}
	})
	overlayMgr.SetOnChange(func() {
		client.NotifyExtraStateChanged()
	})
	overlayMgr.StartListeners(enableGlobalHotkeys)
	defer overlayMgr.Close()

	ovSnapCfg := overlayMgr.Snapshot().Config
	uiDefaults := uistate.DefaultUIState()
	uiDefaults.ShowAllies = appCfg.DefaultShowAllies
	uiDefaults.ShowEnemies = appCfg.DefaultShowEnemies
	uiDefaults.ShowCaps = appCfg.DefaultShowCaps
	uiDefaults.ShowSpawns = appCfg.DefaultShowSpawns
	uiDefaults.StrategyTier = ovSnapCfg.StrategyTier
	uiDefaults.FollowPlayer = ovSnapCfg.MinimapFollowPlayer
	uiDefaults.HeadingUp = ovSnapCfg.MinimapHeadingUp
	uiDefaults.AchievementEnabled = ovSnapCfg.AchievementEnabled
	uiDefaults.AchievementSound = ovSnapCfg.AchievementSound
	uiDefaults.AchievementPosition = ovSnapCfg.AchievementPosition
	uiDefaults.CompassEnabled = ovSnapCfg.CompassEnabled
	uiDefaults.CompassHideOnStandby = ovSnapCfg.CompassHideOnStandby
	uiDefaults.MinimapEnabled = ovSnapCfg.MinimapEnabled
	uiDefaults.MinimapHideOnStandby = ovSnapCfg.MinimapHideOnStandby
	uiStore := uistate.NewStore(rs.RoutesDir, uiDefaults)

	aiHub := aihub.NewHub(rs.RoutesDir)
	airLoadouts := airloadout.NewStore(baseDir)
	offlineData := offlinedata.NewStore(baseDir)
	client.SetOfflineStore(offlineData)
	modMgr := modmgr.NewManager(baseDir, rs.RoutesDir, offlineData, func() {
		if offlineData != nil {
			offlineData.Reload()
		}
		client.NotifyExtraStateChanged()
	})
	gallerySvc := gallery.NewService(baseDir, offlineData)
	// [SLICE-3E: INTEL TRACKER]
	intelTracker := intel.NewTracker(func(veh string) (bool, bool) {
		if offlineData == nil {
			return false, false
		}
		if spec, ok := offlineData.LookupAircraft(veh); ok && spec != nil {
			return spec.Category == "helicopter" || spec.Category == "fixed_wing", true
		}
		return false, false
	})
	intelMock := intel.NewMockRunner(intelTracker)
	client.SetFrameObserver(func(obs wtclient.FrameObservation) {
		if obs.InMatch && intelMock.IsRunning() {
			intelMock.Stop(nil)
		}
		dmg := make([]intel.HudItem, 0, len(obs.HudDamage))
		for _, it := range obs.HudDamage {
			dmg = append(dmg, intel.HudItem{
				ID:     it.ID,
				Msg:    it.Msg,
				Sender: it.Sender,
				Enemy:  it.Enemy,
				Mode:   it.Mode,
				Time:   it.Time,
			})
		}
		intelTracker.Step(intel.FrameInput{
			Now:                  obs.Now,
			MatchID:              obs.MatchID,
			InMatch:              obs.InMatch,
			MatchEnding:          obs.MatchEnding,
			MapInfo:              obs.MapInfo,
			Objects:              obs.Objects,
			HudDamage:            dmg,
			ConfiguredOwner:      obs.ConfiguredOwner,
			SelfDeathCount:       obs.SelfDeathCount,
			LatestSelfDeathModel: obs.LatestSelfDeathModel,
			HudKills:             obs.HudKills,
		})
	})
	client.SetResetObserver(func() {
		if !intelMock.IsRunning() {
			intelTracker.Reset()
		}
		if snap := uiStore.Snapshot(); snap.BombingManualTargetX != nil || snap.BombingManualTargetY != nil {
			_, _, _ = uiStore.Patch(map[string]any{
				"bombing_manual_target_x": nil,
				"bombing_manual_target_y": nil,
			}, "match_reset")
		}
	})
	histStore := history.NewStore(rs.RoutesDir)
	histStore.SetAIHub(aiHub)
	airCollector := history.NewAirEventCollector()
	_, hubCh, _, hubCancel := client.Hub().Subscribe()
	defer hubCancel()
	go func() {
		defer crashlog.Recover("main.airCollector")
		for frame := range hubCh {
			airCollector.ConsumeStateJSON(frame.JSON)
		}
	}()

	attachAirEnvelopeResolver(client, airLoadouts, offlineData, uiStore)
	client.SetBombingConfigProvider(func() wtclient.BombingConfig {
		snap := uiStore.Snapshot()
		leadMs := snap.BombingReleaseLeadMs
		return wtclient.BombingConfig{
			Enabled:            snap.BombingGuideEnabled,
			SelectedBombID:     snap.BombingSelectedBombID,
			BombByVehicle:      snap.BombingBombByVehicle,
			ManualTargetX:      snap.BombingManualTargetX,
			ManualTargetY:      snap.BombingManualTargetY,
			ShowCasCorridors:   snap.ShowCasCorridors,
			ReleaseDelaySec:    0.0,
			ReleaseLeadMs:      &leadMs,
			FuzeDelaySec:       snap.BombingFuzeDelaySec,
			FollowInGameMarker: snap.BombingFollowInGameMarker,
		}
	})
	client.SetFlightConfigProvider(func() wtclient.FlightConfig {
		snap := uiStore.Snapshot()
		return wtclient.FlightConfig{
			PullupAlertMode:       snap.PullupAlertMode,
			PullupMarginSec:       snap.PullupMarginSec,
			PhysicsMode:           snap.FlightPhysicsMode,
			StructuralWarnEnabled: snap.StructuralWarnEnabled,
			PullupCanopyDisabled:  !snap.PullupCanopyEnabled,
		}
	})

	stopBombRelease := func() {}
	if enableGlobalHotkeys {
		stopBombRelease = hotkeys.StartBombReleaseListener(hotkeys.BombReleaseListenerConfig{
			IsFlightActive: client.IsFixedWingFlightActive,
			IsSuppressed: func() bool {
				return overlayMgr.Snapshot().HotkeyCaptureActive
			},
			GetReleaseKey: func() (uint16, string) {
				k := uiStore.Snapshot().BombingReleaseKey
				vk := hotkeys.ParseKeyToVK(k)
				if vk == 0 {
					return 0x20, "Space"
				}
				return vk, k
			},
			GetSeriesKey: func() (uint16, string) {
				k := uiStore.Snapshot().BombingSeriesKey
				return hotkeys.ParseKeyToVK(k), k
			},
			OnRelease: func(ev hotkeys.BombReleaseEvent) {
				client.RecordBombRelease(ev.Key, ev.At)
			},
		})
	}
	defer stopBombRelease()

	srvCtx := &serverCtx{
		appCfg:       appCfg,
		routeStore:   rs,
		historyStore: histStore,
		airCollector: airCollector,
		aiHub:        aiHub,
		airLoadouts:  airLoadouts,
		offlineData:  offlineData,
		wtClient:     client,
		targetCtrl:   targetCtrl,
		overlayMgr:   overlayMgr,
		uiStore:      uiStore,
		// [SLICE-3E: INTEL TRACKER]
		intelTracker: intelTracker,
		intelMock:    intelMock,
		modMgr:       modMgr,
		gallerySvc:   gallerySvc,
		devMode:      *devFlag,
		baseDir:      baseDir,
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
			Transport: &http.Transport{
				DialContext:         (&net.Dialer{Timeout: 2 * time.Second}).DialContext,
				MaxIdleConnsPerHost: 8,
				IdleConnTimeout:     30 * time.Second,
			},
		},
		presetCache: make(map[string]cachedPresetImg),
		inflight:    make(map[string]chan struct{}),
		assetCache:  make(map[string]cachedAsset),
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/", srvCtx.handleHTTP)

	addr := net.JoinHostPort(*hostFlag, strconv.Itoa(*portFlag))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		crashlog.LogError("main.listen", "监听 %s 失败: %v", addr, err)
		fmt.Fprintf(os.Stderr, "[战雷战术面板] 监听 %s 失败: %v\n", addr, err)
		os.Exit(1)
	}

	actualPort := *portFlag
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		actualPort = tcpAddr.Port
	}
	srvCtx.listenHost = *hostFlag
	srvCtx.listenPort = actualPort
	srvCtx.syncSharedUIStateToSubsystems(uiStore.Snapshot())
	netInfo := srvCtx.getNetInfo(true)

	client.SetExtraStateProvider(func() map[string]any {
		lanURLs, lanEntries := srvCtx.getNetworkInfo(false)
		return map[string]any{
			"ui_defaults": map[string]any{
				"poll_hz":             srvCtx.appCfg.PollHz,
				"show_allies":         srvCtx.appCfg.DefaultShowAllies,
				"show_enemies":        srvCtx.appCfg.DefaultShowEnemies,
				"show_caps":           srvCtx.appCfg.DefaultShowCaps,
				"show_spawns":         srvCtx.appCfg.DefaultShowSpawns,
				"player_trail_length": srvCtx.appCfg.PlayerTrailLength,
			},
			"ui_state":       srvCtx.uiStore.Snapshot(),
			"target_control": srvCtx.targetCtrl.Snapshot(),
			"overlay":        srvCtx.overlayMgr.Snapshot(),
			// [SLICE-3E: INTEL TRACKER]
			"intel_tracker":  srvCtx.intelTracker.Snapshot(time.Now()),
			"network": map[string]any{
				"listen_host": srvCtx.listenHost,
				"listen_port": srvCtx.listenPort,
				"lan_urls":    lanURLs,
				"lan_entries": lanEntries,
			},
		}
	})

	modeLabel := fmt.Sprintf("实时模式 (8111 @ %.0fHz)", appCfg.PollHz)
	if *mockFlag {
		modeLabel = "MOCK 演示模式"
	}
	fmt.Printf("[战雷战术面板 v3.0] 服务已启动: 监听 %s | %s\n", net.JoinHostPort(*hostFlag, strconv.Itoa(actualPort)), modeLabel)
	fmt.Println("")
	fmt.Println("==================================================================")
	fmt.Printf("[战雷战术面板] 本机访问:        http://127.0.0.1:%d\n", actualPort)
	if netInfo.Primary != "" {
		fmt.Printf("[战雷战术面板] 手机访问主地址:  %s\n", netInfo.Primary)
		for _, e := range netInfo.Candidates {
			if e.URL == netInfo.Primary {
				continue
			}
			tag := e.Label
			if e.Virtual {
				tag = "虚拟/手机不可用"
			}
			fmt.Printf("[战雷战术面板] 其他地址[%s]: %s\n", tag, e.URL)
		}
		fmt.Println("[战雷战术面板] 支持同一 Wi-Fi、手机热点或 USB 网络共享；首次启动如弹防火墙，请允许「专用网络」。")
	} else {
		fmt.Printf("[战雷战术面板] 手机访问: 暂无可用地址（%s）\n", netInfo.Note)
	}
	fmt.Println("==================================================================")
	fmt.Println("[战雷战术面板] 按 Ctrl+C 退出服务")

	browserHost := *hostFlag
	if browserHost == "0.0.0.0" || browserHost == "" || browserHost == "::" {
		browserHost = "127.0.0.1"
	}
	browserURL := fmt.Sprintf("http://%s:%d", browserHost, actualPort)
	if !*noBrowser {
		time.AfterFunc(600*time.Millisecond, func() {
			defer crashlog.Recover("main.openBrowser")
			openBrowser(browserURL)
		})
	}
	if *overlayFlag {
		time.AfterFunc(900*time.Millisecond, func() {
			defer crashlog.Recover("main.autoStartOverlay")
			if err := overlayMgr.Start(browserURL); err != nil {
				crashlog.LogError("main.autoStartOverlay", "%v", err)
				fmt.Fprintf(os.Stderr, "[WT Tactical Map] 自动启动桌面悬浮窗失败: %v\n", err)
			}
		})
	}

	go func() {
		defer crashlog.Recover("main.prewarmCommonMaps")
		srvCtx.prewarmCommonMaps()
	}()

	httpSrv := &http.Server{Handler: mux}
	errCh := make(chan error, 1)
	go func() {
		defer crashlog.Recover("main.httpSrv")
		if err := httpSrv.Serve(ln); err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	select {
	case <-sigCh:
		fmt.Println("\n[WT Tactical Map] 正在关闭服务...")
	case err := <-errCh:
		crashlog.LogError("main.httpSrv", "HTTP 服务异常退出: %v", err)
		fmt.Fprintf(os.Stderr, "[WT Tactical Map] HTTP 服务异常退出: %v\n", err)
	}
	_ = httpSrv.Close()
}
