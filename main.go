package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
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
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"wt-tactical-map/internal/history"
	"wt-tactical-map/internal/hotkeys"
	"wt-tactical-map/internal/mock"
	"wt-tactical-map/internal/store"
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

type lanEntry struct {
	URL   string `json:"url"`
	IP    string `json:"ip"`
	Iface string `json:"iface"`
	Kind  string `json:"kind"`
	Label string `json:"label"`
}

type serverCtx struct {
	appCfg         wtclient.AppConfig
	routeStore     *store.RouteStore
	historyStore   *history.Store
	wtClient       *wtclient.Client
	targetCtrl     *hotkeys.TargetControlQueue
	devMode        bool
	baseDir        string
	httpClient     *http.Client
	presetMu       sync.Mutex
	presetCache    map[string]cachedPresetImg
	inflight       map[string]chan struct{}
	assetMu        sync.RWMutex
	assetCache     map[string]cachedAsset
	routesMu       sync.Mutex
	routesCache    cachedRoutesResp
	lanMu          sync.Mutex
	lanEntries     []lanEntry
	lanRefreshedAt time.Time
	listenHost     string
	listenPort     int
	lanURLs        []string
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
		cand := filepath.Join(s.routeStore.MapsDir, mapID+pair.ext)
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
		cacheFile := filepath.Join(cacheDir, mapID+pair.ext)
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
				tmpCache := filepath.Join(cacheDir, mapID+ext+".tmp")
				if os.WriteFile(tmpCache, data, 0o644) == nil {
					_ = os.Rename(tmpCache, filepath.Join(cacheDir, mapID+ext))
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
			lanURLs, lanEntries := s.getNetworkInfo(false)
			st["network"] = map[string]any{
				"listen_host": s.listenHost,
				"listen_port": s.listenPort,
				"lan_urls":    lanURLs,
				"lan_entries": lanEntries,
			}
			writeJSON(w, r, http.StatusOK, st)
			return

		case path == "/api/network":
			forceRefresh := r.URL.Query().Get("refresh") == "1"
			lanURLs, lanEntries := s.getNetworkInfo(forceRefresh)
			writeJSON(w, r, http.StatusOK, map[string]any{
				"listen_host": s.listenHost,
				"listen_port": s.listenPort,
				"lan_urls":    lanURLs,
				"lan_entries": lanEntries,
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
			writeJSON(w, r, http.StatusOK, s.historyStore.GetAIConfigMasked())
			return

		case strings.HasPrefix(path, "/overlays/"):
			rel := strings.TrimPrefix(path, "/overlays/")
			clean := filepath.Clean(rel)
			full := filepath.Join(s.routeStore.OverlaysDir, clean)
			absRoot, _ := filepath.Abs(s.routeStore.OverlaysDir)
			absTarget, _ := filepath.Abs(full)
			if !strings.HasPrefix(absTarget, absRoot) {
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

		default:
			writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
	}

	if r.Method == http.MethodPost {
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

		case "/api/history/record":
			var in history.MatchInput
			_ = json.Unmarshal(rawBody, &in)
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

		default:
			writeJSON(w, r, http.StatusNotFound, map[string]string{"error": "Not found"})
			return
		}
	}

	writeJSON(w, r, http.StatusMethodNotAllowed, map[string]string{"error": "Method not allowed"})
}

func classifyLANKind(ifaceName, ip string) (string, string) {
	low := strings.ToLower(ifaceName)
	if strings.HasPrefix(ip, "192.168.137.") ||
		strings.Contains(low, "wi-fi direct") ||
		strings.Contains(low, "local area connection*") ||
		strings.Contains(low, "hotspot") ||
		strings.Contains(low, "无线网络连接*") {
		return "hotspot", "热点"
	}
	if strings.HasPrefix(ip, "192.168.42.") ||
		strings.Contains(low, "rndis") ||
		strings.Contains(low, "usb") ||
		strings.Contains(low, "mobile") ||
		strings.Contains(low, "android") ||
		strings.Contains(low, "vivo") ||
		strings.Contains(low, "iphone") {
		return "usb", "USB共享"
	}
	return "lan", "局域网"
}

func detectLANEntries(port int) []lanEntry {
	defaultIP := ""
	if conn, err := net.DialTimeout("udp", "8.8.8.8:80", 250*time.Millisecond); err == nil {
		if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil {
			if ip4 := addr.IP.To4(); ip4 != nil && ip4.IsPrivate() {
				defaultIP = ip4.String()
			}
		}
		_ = conn.Close()
	}

	isVirtualIface := func(name string) bool {
		low := strings.ToLower(name)
		for _, kw := range []string{
			"vethernet", "wsl", "vmware", "virtualbox", "vbox", "docker",
			"hyper-v", "tailscale", "zerotier", "clash", "mihomo", "sing-box",
			"wintun", "utun", "hamachi", "radmin", "tunnel", "loopback",
		} {
			if strings.Contains(low, kw) {
				return true
			}
		}
		return false
	}

	isRFC1918 := func(ip string) bool {
		if strings.HasPrefix(ip, "192.168.") || strings.HasPrefix(ip, "10.") {
			return true
		}
		if strings.HasPrefix(ip, "172.") {
			parts := strings.Split(ip, ".")
			if len(parts) >= 2 {
				n, err := strconv.Atoi(parts[1])
				return err == nil && n >= 16 && n <= 31
			}
		}
		return false
	}

	type rawCand struct {
		ip        string
		ifaceName string
	}
	var cands []rawCand
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if (iface.Flags&net.FlagUp) == 0 || (iface.Flags&net.FlagLoopback) != 0 {
				continue
			}
			if isVirtualIface(iface.Name) {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				var ip net.IP
				switch v := a.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				if ip != nil && ip.To4() != nil {
					cands = append(cands, rawCand{ip: ip.To4().String(), ifaceName: iface.Name})
				}
			}
		}
	}

	if defaultIP != "" {
		found := false
		for _, c := range cands {
			if c.ip == defaultIP {
				found = true
				break
			}
		}
		if !found {
			cands = append([]rawCand{{ip: defaultIP, ifaceName: ""}}, cands...)
		}
	}

	var unique []lanEntry
	seen := map[string]bool{}
	for _, c := range cands {
		ip := c.ip
		if ip == "" || strings.HasPrefix(ip, "127.") || strings.HasPrefix(ip, "169.254.") || strings.HasPrefix(ip, "0.") {
			continue
		}
		if seen[ip] {
			continue
		}
		seen[ip] = true
		kind, label := classifyLANKind(c.ifaceName, ip)
		urlStr := ip
		if port > 0 {
			urlStr = fmt.Sprintf("http://%s:%d", ip, port)
		}
		unique = append(unique, lanEntry{
			URL:   urlStr,
			IP:    ip,
			Iface: c.ifaceName,
			Kind:  kind,
			Label: label,
		})
	}

	var rfc1918 []lanEntry
	for _, e := range unique {
		if isRFC1918(e.IP) {
			rfc1918 = append(rfc1918, e)
		}
	}
	if len(rfc1918) > 0 {
		unique = rfc1918
	}

	rank := func(e lanEntry) int {
		if defaultIP != "" && e.IP == defaultIP {
			return -1
		}
		switch {
		case e.Kind == "hotspot":
			return 0
		case e.Kind == "usb":
			return 1
		case strings.HasPrefix(e.IP, "192.168."):
			return 2
		case strings.HasPrefix(e.IP, "10."):
			return 3
		case strings.HasPrefix(e.IP, "172."):
			return 4
		default:
			return 5
		}
	}
	sort.SliceStable(unique, func(i, j int) bool {
		return rank(unique[i]) < rank(unique[j])
	})
	return unique
}

func detectLANIPv4() []string {
	entries := detectLANEntries(0)
	out := make([]string, 0, len(entries))
	for _, e := range entries {
		out = append(out, e.IP)
	}
	return out
}

func (s *serverCtx) getNetworkInfo(forceRefresh bool) ([]string, []lanEntry) {
	if s.listenHost != "0.0.0.0" && s.listenHost != "" && s.listenHost != "::" {
		return nil, nil
	}
	s.lanMu.Lock()
	if !forceRefresh && !s.lanRefreshedAt.IsZero() && time.Since(s.lanRefreshedAt) < 5*time.Second {
		urls := append([]string(nil), s.lanURLs...)
		entries := append([]lanEntry(nil), s.lanEntries...)
		s.lanMu.Unlock()
		return urls, entries
	}
	s.lanMu.Unlock()

	entries := detectLANEntries(s.listenPort)
	urls := make([]string, 0, len(entries))
	for _, e := range entries {
		urls = append(urls, e.URL)
	}

	s.lanMu.Lock()
	s.lanEntries = entries
	s.lanURLs = urls
	s.lanRefreshedAt = time.Now()
	s.lanMu.Unlock()

	return append([]string(nil), urls...), append([]lanEntry(nil), entries...)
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
	baseDir := resolveBaseDir()
	appCfg := loadAppConfig(baseDir)

	hostFlag := flag.String("host", appCfg.ServerHost, "Bind host address")
	portFlag := flag.Int("port", appCfg.ServerPort, "Bind HTTP port")
	mockFlag := flag.Bool("mock", false, "Enable offline mock 8111 data mode")
	noBrowser := flag.Bool("no-browser", false, "Do not open browser automatically")
	devFlag := flag.Bool("dev", false, "Serve web/ assets from disk instead of embedded FS")
	flag.Parse()

	rs, err := store.NewRouteStore(baseDir, EmbeddedRoutesConfig)
	if err != nil {
		fmt.Fprintf(os.Stderr, "[WT Tactical Map] 初始化 RouteStore 失败: %v\n", err)
		os.Exit(1)
	}

	client := wtclient.NewClient(appCfg, rs, *mockFlag)
	client.Start()
	defer client.Stop()

	targetCtrl := hotkeys.NewTargetControlQueue()
	stopHotkeys := hotkeys.StartGlobalNumpadListener(targetCtrl)
	defer stopHotkeys()

	srvCtx := &serverCtx{
		appCfg:       appCfg,
		routeStore:   rs,
		historyStore: history.NewStore(rs.RoutesDir),
		wtClient:     client,
		targetCtrl:   targetCtrl,
		devMode:      *devFlag,
		baseDir: baseDir,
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
		fmt.Fprintf(os.Stderr, "[战雷战术面板] 监听 %s 失败: %v\n", addr, err)
		os.Exit(1)
	}

	actualPort := *portFlag
	if tcpAddr, ok := ln.Addr().(*net.TCPAddr); ok && tcpAddr.Port > 0 {
		actualPort = tcpAddr.Port
	}
	srvCtx.listenHost = *hostFlag
	srvCtx.listenPort = actualPort
	lanURLs, lanEntries := srvCtx.getNetworkInfo(true)

	modeLabel := fmt.Sprintf("实时模式 (8111 @ %.0fHz)", appCfg.PollHz)
	if *mockFlag {
		modeLabel = "MOCK 演示模式"
	}
	fmt.Printf("[战雷战术面板 v2.0] 服务已启动: 监听 %s | %s\n", net.JoinHostPort(*hostFlag, strconv.Itoa(actualPort)), modeLabel)
	fmt.Println("")
	fmt.Println("==================================================================")
	fmt.Printf("[战雷战术面板] 本机访问:        http://127.0.0.1:%d\n", actualPort)
	if len(lanEntries) > 0 {
		for _, e := range lanEntries {
			fmt.Printf("[战雷战术面板] 手机访问[%s]: %s\n", e.Label, e.URL)
		}
		fmt.Println("[战雷战术面板] 支持同一 Wi-Fi、手机热点或 USB 网络共享；首次启动如弹防火墙，请允许「专用网络」。")
	} else if len(lanURLs) > 0 {
		for _, u := range lanURLs {
			fmt.Printf("[战雷战术面板] 手机局域网访问:  %s\n", u)
		}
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
			openBrowser(browserURL)
		})
	}

	go srvCtx.prewarmCommonMaps()

	httpSrv := &http.Server{Handler: mux}
	errCh := make(chan error, 1)
	go func() {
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
		fmt.Fprintf(os.Stderr, "[WT Tactical Map] HTTP 服务异常退出: %v\n", err)
	}
	_ = httpSrv.Close()
}
