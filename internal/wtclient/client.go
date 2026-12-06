package wtclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"wt-tactical-map/internal/crashlog"
	"wt-tactical-map/internal/mock"
	"wt-tactical-map/internal/offlinedata"
	"wt-tactical-map/internal/store"
)

var endpoints = []string{"map_info", "map_obj", "map_img", "indicators"}
var imgPaths = []string{"/map.img", "/map_img.jpg"}

type AppConfig struct {
	WTHost                    string  `json:"wt_host"`
	ServerHost                string  `json:"server_host"`
	ServerPort                int     `json:"server_port"`
	PollHz                    float64 `json:"poll_hz"`
	MapInfoHz                 float64 `json:"map_info_hz"`
	IndicatorsHz              float64 `json:"indicators_hz"`
	RequestTimeoutSec         float64 `json:"request_timeout_sec"`
	HostProbeTimeoutSec       float64 `json:"host_probe_timeout_sec"`
	StaleAfterSec             float64 `json:"stale_after_sec"`
	StandbyGraceSec           float64 `json:"standby_grace_sec"`
	IndicatorsSpeedMultiplier float64 `json:"indicators_speed_multiplier"`
	GroundSpeedMultiplier     float64 `json:"ground_speed_multiplier"`
	DefaultShowAllies         bool    `json:"default_show_allies"`
	DefaultShowEnemies        bool    `json:"default_show_enemies"`
	DefaultShowCaps           bool    `json:"default_show_caps"`
	DefaultShowSpawns         bool    `json:"default_show_spawns"`
	PlayerTrailLength         int     `json:"player_trail_length"`
	// DisableGlobalHotkeys turns off the Win32 numpad listener (config switch);
	// the -no-hotkeys command line flag does the same per run.
	DisableGlobalHotkeys bool   `json:"disable_global_hotkeys"`
	PlayerName           string `json:"player_name,omitempty"`
}

func DefaultAppConfig() AppConfig {
	return AppConfig{
		WTHost:                    "http://localhost:8111",
		ServerHost:                "0.0.0.0",
		ServerPort:                8123,
		PollHz:                    15,
		MapInfoHz:                 2,
		IndicatorsHz:              5,
		RequestTimeoutSec:         0.7,
		HostProbeTimeoutSec:       1.5,
		StaleAfterSec:             1.5,
		StandbyGraceSec:           25.0,
		IndicatorsSpeedMultiplier: 3.6,
		GroundSpeedMultiplier:     1.0,
		DefaultShowAllies:         true,
		DefaultShowEnemies:        true,
		DefaultShowCaps:           true,
		DefaultShowSpawns:         true,
		PlayerTrailLength:         45,
	}
}

func parseRGB(obj map[string]any) (int, int, int, bool) {
	for _, key := range []string{"color[]", "color"} {
		if arr, ok := obj[key].([]any); ok && len(arr) >= 3 {
			r, ok0 := toInt(arr[0])
			g, ok1 := toInt(arr[1])
			b, ok2 := toInt(arr[2])
			if ok0 && ok1 && ok2 {
				return r, g, b, true
			}
		}
	}
	raw, _ := obj["color"].(string)
	raw = strings.TrimSpace(raw)
	if strings.HasPrefix(raw, "#") {
		h := raw[1:]
		if len(h) == 6 {
			r, e1 := strconv.ParseInt(h[0:2], 16, 32)
			g, e2 := strconv.ParseInt(h[2:4], 16, 32)
			b, e3 := strconv.ParseInt(h[4:6], 16, 32)
			if e1 == nil && e2 == nil && e3 == nil {
				return int(r), int(g), int(b), true
			}
		} else if len(h) == 3 {
			r, e1 := strconv.ParseInt(strings.Repeat(string(h[0]), 2), 16, 32)
			g, e2 := strconv.ParseInt(strings.Repeat(string(h[1]), 2), 16, 32)
			b, e3 := strconv.ParseInt(strings.Repeat(string(h[2]), 2), 16, 32)
			if e1 == nil && e2 == nil && e3 == nil {
				return int(r), int(g), int(b), true
			}
		}
	} else if strings.HasPrefix(strings.ToLower(raw), "rgb(") && strings.HasSuffix(raw, ")") {
		parts := strings.Split(raw[4:len(raw)-1], ",")
		if len(parts) >= 3 {
			r, e1 := strconv.ParseFloat(strings.TrimSpace(parts[0]), 64)
			g, e2 := strconv.ParseFloat(strings.TrimSpace(parts[1]), 64)
			b, e3 := strconv.ParseFloat(strings.TrimSpace(parts[2]), 64)
			if e1 == nil && e2 == nil && e3 == nil {
				return int(r), int(g), int(b), true
			}
		}
	}
	return 0, 0, 0, false
}

func toInt(v any) (int, bool) {
	switch t := v.(type) {
	case float64:
		return int(t), true
	case int:
		return t, true
	case json.Number:
		n, err := t.Int64()
		return int(n), err == nil
	default:
		return 0, false
	}
}

func toFloat(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, true
	case float32:
		return float64(t), true
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil
	default:
		return 0, false
	}
}

func isYellowPlayerColor(obj map[string]any) bool {
	r, g, b, ok := parseRGB(obj)
	if !ok {
		return false
	}
	return r >= 175 && g >= 135 && b <= 135 && float64(g) >= float64(r)*0.55
}

func isHostileColor(obj map[string]any) bool {
	if isYellowPlayerColor(obj) {
		return false
	}
	r, g, b, ok := parseRGB(obj)
	if !ok {
		return false
	}
	return (r >= 150 && r > b+50 && r > g+65 && g <= 135) || (r >= 180 && g <= 120 && b <= 110)
}

func isYellowPingColor(obj map[string]any) bool {
	r, g, b, ok := parseRGB(obj)
	if !ok {
		return false
	}
	return r >= 180 && g >= 160 && b <= 130
}

func isGreenSquadColor(obj map[string]any) bool {
	r, g, b, ok := parseRGB(obj)
	if !ok {
		return false
	}
	return g >= 140 && g > r+25 && g > b+25
}

func inferGroundClass(iconLow, typeLow string) string {
	switch {
	case strings.Contains(iconLow, "spaa") || strings.Contains(iconLow, "aaa") || strings.Contains(typeLow, "spaa"):
		return "spaa"
	case strings.Contains(iconLow, "heavy"):
		return "heavy_tank"
	case strings.Contains(iconLow, "medium"):
		return "medium_tank"
	case strings.Contains(iconLow, "light") || strings.Contains(iconLow, "wheeled") || strings.Contains(iconLow, "recon"):
		return "light_tank"
	case strings.Contains(iconLow, "destroyer") || strings.Contains(iconLow, "spg") || strings.Contains(iconLow, "atgm"):
		return "tank_destroyer"
	default:
		return ""
	}
}

var vehicleTypes = map[string]bool{
	"ground_model": true, "aircraft": true, "tank": true, "ship": true,
	"helicopter": true, "wheeled": true, "tracked": true, "ground_unit": true, "vehicle": true,
}

var vehicleIconHints = []string{
	"tank", "spaa", "fighter", "bomber", "assault", "heli",
	"destroyer", "boat", "ship", "artillery", "aaa", "tracked", "wheeled",
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

func isAirMapObject(typeLow, iconLow string) bool {
	return typeLow == "aircraft" ||
		typeLow == "helicopter" ||
		containsAny(iconLow, []string{"fighter", "bomber", "assault", "heli", "air", "uav", "drone"})
}

func classifyObject(obj map[string]any) map[string]any {
	enriched := make(map[string]any, len(obj)+6)
	for k, v := range obj {
		enriched[k] = v
	}
	objType, _ := obj["type"].(string)
	typeLow := strings.ToLower(strings.TrimSpace(objType))
	icon, _ := obj["icon"].(string)
	iconLow := strings.ToLower(strings.TrimSpace(icon))
	blink, _ := toInt(obj["blink"])
	_, okX := toFloat(obj["x"])
	_, okY := toFloat(obj["y"])
	hasXY := okX && okY
	uavKind := ClassifyUAV("", enriched, nil)

	role := "other"
	switch {
	case iconLow == "player":
		role = "player"
	case strings.Contains(typeLow, "capture_zone") || iconLow == "capture_zone":
		role = "capture_zone"
	case strings.HasPrefix(typeLow, "respawn_base"):
		if isHostileColor(obj) {
			role = "spawn_enemy"
		} else {
			role = "spawn_ally"
		}
	case typeLow == "airfield":
		role = "airfield"
		if !hasXY {
			sx, okSX := toFloat(obj["sx"])
			sy, okSY := toFloat(obj["sy"])
			ex, okEX := toFloat(obj["ex"])
			ey, okEY := toFloat(obj["ey"])
			if okSX && okSY && okEX && okEY {
				enriched["x"] = (sx + ex) / 2.0
				enriched["y"] = (sy + ey) / 2.0
			}
		}
	case typeLow == "bombing_point" || typeLow == "defending_point":
		role = "other"
	case uavKind != UAVKindNone:
		if isHostileColor(obj) {
			role = "enemy"
			enriched["scouted"] = blink > 0
		} else {
			role = "ally"
			if isYellowPlayerColor(obj) {
				enriched["is_own_uav"] = true
			}
		}
	case containsAny(typeLow, []string{"scout", "spotted", "tracked_enemy"}) || containsAny(iconLow, []string{"scout", "spotted", "tracked_enemy"}):
		role = "enemy"
		enriched["scouted"] = true
	case vehicleTypes[typeLow] || containsAny(iconLow, vehicleIconHints):
		if isHostileColor(obj) {
			role = "enemy"
			enriched["scouted"] = blink > 0 || strings.Contains(iconLow, "scout") || strings.Contains(typeLow, "scout")
		} else {
			role = "ally"
			if isAirMapObject(typeLow, iconLow) && isYellowPlayerColor(obj) {
				uavKind = UAVKindRecon
				enriched["is_own_uav"] = true
			}
		}
	case hasXY && !containsAny(typeLow+" "+iconLow, []string{"ground", "naval", "ship", "base", "zone", "spawn", "mission", "convoy", "artillery", "bunker", "pillbox", "bridge", "aaa", "aa_"}) &&
		(containsAny(typeLow, []string{"attention", "ping", "marker", "point", "squad", "waypoint", "target", "designator", "poi", "ccrp"}) ||
			containsAny(iconLow, []string{"attention", "ping", "marker", "squad", "exclamation", "target", "designator", "poi", "ccrp", "crosshair"})):
		if isHostileColor(obj) && strings.Contains(iconLow, "exclamation") {
			role = "enemy"
			enriched["scouted"] = true
		} else {
			role = "ping"
			isBombTarget := containsAny(typeLow, []string{"target_point", "point_of_interest", "poi", "designator", "bomb_target", "sight_point", "ccrp"}) ||
				containsAny(iconLow, []string{"target_point", "point_of_interest", "poi", "designator", "bomb_target", "sight_point", "ccrp", "crosshair"})
			if isBombTarget {
				enriched["ping_kind"] = "bomb_target"
			} else if strings.Contains(typeLow, "squad") || strings.Contains(iconLow, "squad") || isGreenSquadColor(obj) || isYellowPingColor(obj) {
				enriched["ping_kind"] = "squad"
			} else {
				enriched["ping_kind"] = "team"
			}
		}
	case hasXY && isHostileColor(obj):
		role = "enemy"
		enriched["scouted"] = blink > 0
	case hasXY && (blink > 0 || isYellowPingColor(obj)):
		role = "ping"
		if isYellowPingColor(obj) {
			enriched["ping_kind"] = "squad"
		} else {
			enriched["ping_kind"] = "team"
		}
	}

	if gc := inferGroundClass(iconLow, typeLow); gc != "" {
		enriched["ground_class"] = gc
	}
	if uavKind != UAVKindNone {
		enriched["is_uav"] = true
		enriched["uav_kind"] = string(uavKind)
		if uavKind == UAVKindRecon {
			enriched["is_recon_uav"] = true
		} else if uavKind == UAVKindStrike {
			enriched["is_strike_ucav"] = true
		}
	}
	enriched["role"] = role
	return enriched
}

func colorsNearRGB(a, b map[string]any, tol int) bool {
	ar, ag, ab, okA := parseRGB(a)
	br, bg, bb, okB := parseRGB(b)
	if !okA || !okB {
		return false
	}
	dr := ar - br
	if dr < 0 {
		dr = -dr
	}
	dg := ag - bg
	if dg < 0 {
		dg = -dg
	}
	db := ab - bb
	if db < 0 {
		db = -db
	}
	return dr <= tol && dg <= tol && db <= tol
}

func classifyObjects(rawObjs []map[string]any) []map[string]any {
	objs := make([]map[string]any, 0, len(rawObjs))
	var playerObj map[string]any
	for _, raw := range rawObjs {
		if raw == nil {
			continue
		}
		o := classifyObject(raw)
		objs = append(objs, o)
		if r, _ := o["role"].(string); r == "player" && playerObj == nil {
			playerObj = o
		}
	}
	if playerObj != nil && isGroundMapObject(playerObj) {
		for _, o := range objs {
			if o == nil {
				continue
			}
			role, _ := o["role"].(string)
			if role != "ally" && role != "enemy" && role != "other" && role != "ping" {
				continue
			}
			tLow := strings.ToLower(strings.TrimSpace(stringVal(o["type"])))
			iLow := strings.ToLower(strings.TrimSpace(stringVal(o["icon"])))
			isUAVObj, _ := o["is_uav"].(bool)
			if !isAirMapObject(tLow, iLow) && !isUAVObj {
				continue
			}
			if isHostileColor(o) {
				continue
			}
			if colorsNearRGB(o, playerObj, 16) || isYellowPlayerColor(o) {
				o["role"] = "ally"
				delete(o, "scouted")
				delete(o, "ping_kind")
				o["is_uav"] = true
				o["is_recon_uav"] = true
				o["is_own_uav"] = true
				o["uav_kind"] = string(UAVKindRecon)
			}
		}
	}
	return objs
}

func emptyTelemetry() map[string]any {
	return map[string]any{
		"valid":            false,
		"indicators_valid": false,
		"state_valid":      false,
		"speed_kmh":        nil,
		"speed_raw":        nil,
		"speed_raw_unit":   nil,
		"speed_factor":     nil,
		"gear":             nil,
		"army":             nil,
		"vehicle_type":     nil,
		"altitude_m":       nil,
		"climb_mps":        nil,
		"ias_kmh":          nil,
		"tas_kmh":          nil,
		"mach":             nil,
		"throttle_pct":     nil,
		"collective_pct":   nil,
		"rpm":              nil,
		"heading_deg":      nil,
		"fuel_kg":          nil,
		"fuel_max_kg":      nil,
		"fuel_pct":         nil,
		"fuel_low":         false,
		"water_temp_c":     nil,
		"oil_temp_c":       nil,
		"engine_temp_c":    nil,
		"engine_overheat":  false,
		"radio_alt_m":      nil,
		"radio_alt_valid":  false,
		"alt_source":       "alt",
		"aoa_deg":                 nil,
		"aos_deg":                 nil,
		"g_load":                  nil,
		"roll_deg":                nil,
		"pitch_deg":               nil,
		"wep_active":              false,
		"afterburner":             false,
		"fuel_rem_sec":            nil,
		"fuel_burn_kgps":          nil,
		"fuel_low_tier":           0,
		"fuel_alert_seq":          0,
		"overheat_sec":            0,
		"overheat_level":          "none",
		"overheat_latched":        false,
		"overheat_alert_seq":      0,
		"airborne_armed":          false,
		"approach_protected":      false,
		"stall_risk":              false,
		"overspeed_risk":          false,
		"pullup_risk":             false,
		"pullup_caution":          false,
		"pullup_level":            "none",
		"pullup_audio_suppressed": false,
		"pullup_voice_muted":      false,
		"pullup_reason":           "",
		"climb_advice":            nil,
		"flight_warnings":         []string{},
		"nearest_airfield":    nil,
		"enemy_airfield_fixed": nil,
		"enemy_airfield_heli":  nil,
		"aircraft_spec":       nil,
		"ground_elev_m":       nil,
		"terrain_agl_m":       nil,
		"terrain_clearance_m": nil,
		"terrain_impact_sec":  nil,
		"is_nuke":             false,
		"is_uav":              false,
		"is_recon_uav":        false,
		"is_strike_ucav":      false,
		"uav_kind":            "",
		"raw_indicator_type":  "",
		"mfuel_kg":            nil,
		"mfuel0_kg":           nil,
		"map_player_icon":     "",
	}
}

// errEmptyBody marks a 2xx response whose body is empty after trimming
// whitespace. Steam++ (Watt Toolkit) and accelerator "system proxy" modes
// answer loopback requests with an empty 200 instead of failing, so this case
// must stay silent and reuse the previous frame.
var errEmptyBody = errors.New("empty body")

// errBrokenJSON marks a truncated / unparsable JSON frame (e.g. a proxy that
// closes the connection mid-body). Also a silent, cache-reusing case.
var errBrokenJSON = errors.New("broken json")

// lanIPv4Addrs lists this host's real non-loopback IPv4 addresses, private
// ranges first. Used as last-resort 8111 candidates: some Steam++ builds only
// let non-loopback traffic through to the game's local server.
func lanIPv4Addrs() []string {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, 4)
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if !ok {
				continue
			}
			ip4 := ipnet.IP.To4()
			if ip4 == nil || ip4.IsLoopback() || ip4.IsLinkLocalUnicast() ||
				ip4.IsMulticast() || ip4.IsUnspecified() {
				continue
			}
			s := ip4.String()
			if seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	// Stable order: RFC1918 (10/8, 172.16/12, 192.168/16) first, then others.
	sort.SliceStable(out, func(i, j int) bool {
		return lanIPRank(out[i]) < lanIPRank(out[j])
	})
	return out
}

func lanIPRank(ip string) int {
	parsed := net.ParseIP(ip)
	if parsed == nil {
		return 9
	}
	switch {
	case parsed.IsPrivate() && ip != "" && strings.HasPrefix(ip, "192.168."):
		return 0
	case parsed.IsPrivate() && strings.HasPrefix(ip, "10."):
		return 1
	case parsed.IsPrivate():
		return 2
	default:
		return 5
	}
}

// isLoopbackBase reports whether the candidate URL points at this host.
func isLoopbackBase(base string) bool {
	u, err := url.Parse(base)
	if err != nil {
		return false
	}
	switch strings.ToLower(u.Hostname()) {
	case "127.0.0.1", "localhost", "::1", "[::1]":
		return true
	}
	return false
}

func hostCandidates(rawHost string) []string {
	raw := strings.TrimRight(rawHost, "/")
	if raw == "" {
		raw = "http://localhost:8111"
	}
	u, err := url.Parse(raw)
	if err != nil {
		return []string{"http://127.0.0.1:8111", "http://localhost:8111"}
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "" {
		port = "8111"
	}
	path := u.Path
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		out := []string{
			fmt.Sprintf("http://127.0.0.1:%s%s", port, path),
			fmt.Sprintf("http://localhost:%s%s", port, path),
		}
		for _, ip := range lanIPv4Addrs() {
			out = append(out, fmt.Sprintf("http://%s:%s%s", ip, port, path))
		}
		return out
	}
	return []string{raw}
}

// newNoProxyTransport builds the 8111 HTTP transport. Proxy is set explicitly
// to nil so a system-wide proxy (Steam++ / Watt Toolkit / accelerator) can never
// hijack the local game endpoint through HTTP_PROXY / HTTPS_PROXY env vars.
func newNoProxyTransport() *http.Transport {
	return &http.Transport{
		Proxy:                 nil,
		DialContext:           (&net.Dialer{Timeout: 600 * time.Millisecond, KeepAlive: 30 * time.Second}).DialContext,
		MaxIdleConns:          32,
		MaxIdleConnsPerHost:   16,
		IdleConnTimeout:       60 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

type liveFlightSnapshot struct {
	active     bool
	inMatch    bool
	matchState MatchState
	subMode    VehicleSubMode
	isUAV      bool
	telValid   bool
	matchID    string
}

func cloneMapShallow(src map[string]any) map[string]any {
	if src == nil {
		return nil
	}
	cp := make(map[string]any, len(src))
	for k, v := range src {
		cp[k] = v
	}
	return cp
}

type Client struct {
	cfg         AppConfig
	routeStore  *store.RouteStore
	mockMode    bool
	mock        *mock.Provider
	candidates  []string
	baseURL     string
	httpClient  *http.Client
	probeClient *http.Client

	pollInterval       time.Duration
	mapInfoInterval    time.Duration
	indicatorsInterval time.Duration
	staleAfterMs       int64
	standbyGrace       time.Duration

	mu               sync.Mutex
	stopCh           chan struct{}
	wg               sync.WaitGroup
	nextMapInfoAt    time.Time
	nextIndicatorsAt time.Time
	nextHudMsgAt     time.Time
	nextProbeAt      time.Time
	nextImgRetryAt   time.Time
	hostOkAt         time.Time
	lastAnyOkAt      time.Time

	// 8111 link health: consecutive frame failures and when the streak began.
	// After ~2 s (≈16 frames at 8 Hz) the frontend is told the port is blocked.
	frameFailSince time.Time
	frameFailCount int
	proxyErrStreak int
	proxyMu        sync.RWMutex
	proxyCheck     ProxyCheckStatus

	cachedMapInfo    map[string]any
	cachedRawObjects []map[string]any
	cachedTelemetry  map[string]any
	cachedIndicators map[string]any
	cachedStateData  map[string]any
	telLastHttpOK    bool
	indLastHttpOK    bool
	stLastHttpOK     bool
	mapObjLastHttpOK bool

	mapObjFrozenSig     string
	mapObjFrozenSince   time.Time
	nextMissionAt       time.Time
	cachedMissionHttpOK bool
	cachedMissionEmpty  bool
	cachedMissionStatus string

	lastOkWall       map[string]*float64
	lastError        map[string]*string
	hostError        string
	hostOffline      bool
	hostOfflineSince time.Time
	lastLogAt        map[string]time.Time

	cachedGeneration any
	cachedImgBytes   []byte
	cachedImgType    string
	cachedSignature  string
	cachedInfoKey    string
	cachedMatchKey   string
	cachedMatchRes   store.MatchResult
	imgFetchedAt     time.Time
	imgPath          string

	lastViewSig   string
	mapImgVersion int
	airBounds     *MapBounds
	airImgSig     string
	mapImgCrop    [4]float64

	fsm                *MatchLifecycleFSM
	danger             *DangerTracker
	flight             *FlightTracker
	bombing            *BombingTracker
	offlineStore       *offlinedata.Store
	cachedTerrainMatch *offlinedata.TerrainMatch
	hub                *StateHub
	liveSnap           atomic.Pointer[liveFlightSnapshot]
	stateSeq           uint64
	stateJSON          []byte
	extraStateFn       func() map[string]any
	airEnvelopeFn      func(model string, ias, tas, mach, altM float64) any
	bombingCfgFn       func() BombingConfig
	flightCfgFn        func() FlightConfig
	// [SLICE-3E: INTEL TRACKER]
	frameObserver      func(FrameObservation)
	resetObserver      func()
	matchSeq           int
	matchStartedTs *float64
	matchGen       any

	state map[string]any
}

func NewClient(cfg AppConfig, rs *store.RouteStore, mockMode bool) *Client {
	cands := hostCandidates(cfg.WTHost)
	timeout := time.Duration(math.Max(0.15, cfg.RequestTimeoutSec) * float64(time.Second))
	probeTimeout := time.Duration(math.Max(0.5, cfg.HostProbeTimeoutSec) * float64(time.Second))
	noProxyTransport := newNoProxyTransport()

	c := &Client{
		cfg:                cfg,
		routeStore:         rs,
		mockMode:           mockMode,
		candidates:         cands,
		baseURL:            cands[0],
		httpClient:         &http.Client{Timeout: timeout, Transport: noProxyTransport},
		probeClient:        &http.Client{Timeout: probeTimeout, Transport: noProxyTransport},
		pollInterval:       time.Duration(float64(time.Second) / math.Max(1.0, cfg.PollHz)),
		mapInfoInterval:    time.Duration(float64(time.Second) / math.Max(0.2, cfg.MapInfoHz)),
		indicatorsInterval: time.Duration(float64(time.Second) / math.Max(0.5, cfg.IndicatorsHz)),
		staleAfterMs:       int64(math.Max(0.5, cfg.StaleAfterSec) * 1000),
		standbyGrace:       time.Duration(math.Max(math.Max(0.5, cfg.StaleAfterSec), cfg.StandbyGraceSec) * float64(time.Second)),
		stopCh:             make(chan struct{}),
		cachedTelemetry:    emptyTelemetry(),
		telLastHttpOK:      true,
		lastOkWall:         map[string]*float64{},
		lastError:          map[string]*string{},
		lastLogAt:          map[string]time.Time{},
		cachedImgType:      "image/jpeg",
		imgPath:            imgPaths[0],
		mapImgCrop:         FullMapCrop,
		fsm:                NewMatchLifecycleFSM(),
		danger:             NewDangerTracker(),
		flight:             NewFlightTracker(),
		bombing:            NewBombingTracker(),
		hub:                NewStateHub(),
		proxyCheck: ProxyCheckStatus{
			Status:    "ok",
			Target:    cands[0],
			CheckedAt: float64(time.Now().UnixNano()) / 1e9,
		},
	}
	if mockMode {
		c.mock = mock.NewProvider()
	}
	c.mu.Lock()
	c.state = c.standbyState()
	c.updateLiveSnapLocked(false, false, MatchStandby, SubModeGround, false, false, "")
	c.publishStateLocked()
	c.mu.Unlock()
	return c
}

func (c *Client) currentBaseURL() string {
	c.proxyMu.RLock()
	defer c.proxyMu.RUnlock()
	return c.baseURL
}

func (c *Client) setBaseURL(base string) {
	c.proxyMu.Lock()
	c.baseURL = base
	c.proxyMu.Unlock()
}

func (c *Client) updateLiveSnapLocked(active, inMatch bool, matchState MatchState, subMode VehicleSubMode, isUAV, telValid bool, matchID string) {
	c.liveSnap.Store(&liveFlightSnapshot{
		active:     active,
		inMatch:    inMatch,
		matchState: matchState,
		subMode:    subMode,
		isUAV:      isUAV,
		telValid:   telValid,
		matchID:    matchID,
	})
}

func (c *Client) Hub() *StateHub {
	return c.hub
}

func (c *Client) SetExtraStateProvider(fn func() map[string]any) {
	c.mu.Lock()
	c.extraStateFn = fn
	c.publishStateLocked()
	c.mu.Unlock()
}

func (c *Client) SetOfflineStore(s *offlinedata.Store) {
	c.mu.Lock()
	c.offlineStore = s
	c.mu.Unlock()
}

func (c *Client) getOfflineStore() *offlinedata.Store {
	c.mu.Lock()
	s := c.offlineStore
	c.mu.Unlock()
	return s
}

func (c *Client) SetAirEnvelopeResolver(fn func(model string, ias, tas, mach, altM float64) any) {
	c.mu.Lock()
	c.airEnvelopeFn = fn
	c.mu.Unlock()
}

func (c *Client) SetBombingConfigProvider(fn func() BombingConfig) {
	c.mu.Lock()
	c.bombingCfgFn = fn
	c.mu.Unlock()
}

func (c *Client) SetBombDropLogPath(path string) {
	if c != nil && c.bombing != nil {
		c.bombing.SetDropLogPath(path)
	}
}

func (c *Client) CloseBombDropLog() {
	if c != nil && c.bombing != nil {
		c.bombing.CloseDropLog()
	}
}

func (c *Client) SetFlightConfigProvider(fn func() FlightConfig) {
	c.mu.Lock()
	c.flightCfgFn = fn
	c.mu.Unlock()
}

// [SLICE-3E: INTEL TRACKER] Read-only observation hooks for isolated intel module.
type FrameObservation struct {
	Now                  time.Time
	MatchID              string
	InMatch              bool
	MatchEnding          bool
	MapInfo              map[string]any
	Objects              []map[string]any
	HudDamage            []HudMsgItem
	ConfiguredOwner      string
	SelfDeathCount       int
	LatestSelfDeathModel string
	HudKills             int
}

func (c *Client) SetFrameObserver(fn func(FrameObservation)) {
	c.mu.Lock()
	c.frameObserver = fn
	c.mu.Unlock()
}

func (c *Client) SetResetObserver(fn func()) {
	c.mu.Lock()
	c.resetObserver = fn
	c.mu.Unlock()
}

func hasGroundBattleMarkers(objs []map[string]any) bool {
	for _, o := range objs {
		if o == nil {
			continue
		}
		role, _ := o["role"].(string)
		if role == "capture_zone" {
			return true
		}
		if role == "spawn_ally" || role == "spawn_enemy" {
			tLow := strings.ToLower(stringVal(o["type"]))
			iLow := strings.ToLower(stringVal(o["icon"]))
			if !containsAny(tLow+" "+iLow, []string{"fighter", "bomber", "assault", "heli", "airfield"}) {
				return true
			}
		}
	}
	return false
}

func computeBombingGuidanceWithDeps(
	tel, mi map[string]any,
	objs []map[string]any,
	subMode VehicleSubMode,
	isUAV bool,
	matchID string,
	bombingCfgFn func() BombingConfig,
	offlineStore *offlinedata.Store,
	bombing *BombingTracker,
) *BombingGuidance {
	if bombingCfgFn == nil || subMode != SubModeAir || isUAV || tel == nil {
		return nil
	}
	if valid, _ := tel["valid"].(bool); !valid {
		return nil
	}
	cfg := bombingCfgFn()
	if !cfg.Enabled {
		return nil
	}
	in := BombingEvalInput{
		OfflineStore: offlineStore,
		Config:       cfg,
		Telemetry:    tel,
		MapInfo:      mi,
		Objects:      objs,
		MatchID:      matchID,
	}
	if bombing != nil {
		return bombing.Evaluate(in, time.Now())
	}
	return ComputeBombingGuidance(in)
}

func (c *Client) IsFixedWingFlightActive() bool {
	if c == nil {
		return false
	}
	snap := c.liveSnap.Load()
	return snap != nil &&
		snap.active &&
		snap.matchState == MatchActive &&
		snap.subMode == SubModeAir &&
		!snap.isUAV &&
		snap.telValid
}

func (c *Client) RecordBombRelease(key string, at time.Time) {
	if c == nil || c.bombing == nil {
		return
	}
	if at.IsZero() {
		at = time.Now()
	}
	c.mu.Lock()
	snap := c.liveSnap.Load()
	if c.state == nil || c.state["status"] != "active" || snap == nil || snap.subMode != SubModeAir || snap.isUAV {
		c.mu.Unlock()
		return
	}
	tel, _ := c.state["telemetry"].(map[string]any)
	mi, _ := c.state["map_info"].(map[string]any)
	objs, _ := c.state["objects"].([]map[string]any)
	var cfg BombingConfig
	if c.bombingCfgFn != nil {
		cfg = c.bombingCfgFn()
	}
	offlineStore := c.offlineStore
	matchID := snap.matchID
	c.bombing.RecordDrop(BombingEvalInput{
		OfflineStore: offlineStore,
		Config:       cfg,
		Telemetry:    tel,
		MapInfo:      mi,
		Objects:      objs,
		MatchID:      matchID,
	}, key, at)
	c.state["active_bombs"] = c.bombing.ActiveDropsSnapshot(at)
	c.publishStateLocked()
	c.mu.Unlock()
}

func (c *Client) NotifyExtraStateChanged() {
	c.mu.Lock()
	snap := c.liveSnap.Load()
	if c.state != nil && c.state["status"] == "active" && snap != nil && snap.subMode == SubModeAir && !snap.isUAV {
		if tel, ok := c.state["telemetry"].(map[string]any); ok {
			if c.airEnvelopeFn != nil {
				veh, _ := tel["vehicle_type"].(string)
				ias, _ := toFloat(tel["ias_kmh"])
				tas, _ := toFloat(tel["tas_kmh"])
				mach, _ := toFloat(tel["mach"])
				altM, _ := toFloat(tel["altitude_m"])
				c.state["air_envelope"] = c.airEnvelopeFn(veh, ias, tas, mach, altM)
			}
			mi, _ := c.state["map_info"].(map[string]any)
			objs, _ := c.state["objects"].([]map[string]any)
			c.state["bombing_guidance"] = computeBombingGuidanceWithDeps(
				tel, mi, objs,
				snap.subMode, snap.isUAV, snap.matchID,
				c.bombingCfgFn, c.offlineStore, c.bombing,
			)
			if c.bombing != nil {
				c.state["active_bombs"] = c.bombing.ActiveDropsSnapshot(time.Now())
			}
		}
	}
	c.publishStateLocked()
	c.mu.Unlock()
}

func (c *Client) SetDangerConfig(radiusM int, mode string) {
	c.danger.SetConfig(radiusM, mode)
	c.mu.Lock()
	if c.state != nil {
		c.state["tactical_danger"] = c.danger.Snapshot(time.Now())
		c.publishStateLocked()
	}
	c.mu.Unlock()
}

func (c *Client) publishStateLocked() {
	if c.state == nil {
		return
	}
	c.stateSeq++
	c.state["state_seq"] = c.stateSeq
	c.state["server_ts_ms"] = time.Now().UnixMilli()
	if c.extraStateFn != nil {
		for k, v := range c.extraStateFn() {
			c.state[k] = v
		}
	}
	raw, err := json.Marshal(c.state)
	if err == nil {
		c.stateJSON = raw
		if c.hub != nil {
			c.hub.Publish(StateFrame{Seq: c.stateSeq, JSON: raw})
		}
	}
}

func (c *Client) RunProxySelfCheck() ProxyCheckStatus {
	target := c.currentBaseURL()
	if c.mockMode {
		st := ProxyCheckStatus{
			Status:         "ok",
			ProxySuspected: false,
			Target:         target,
			CheckedAt:      float64(time.Now().UnixNano()) / 1e9,
		}
		c.proxyMu.Lock()
		c.proxyCheck = st
		c.proxyMu.Unlock()
		return st
	}
	if target == "" && len(c.candidates) > 0 {
		target = c.candidates[0]
	}
	st := Probe8111ProxyHealth(target)
	c.proxyMu.Lock()
	c.proxyCheck = st
	c.proxyMu.Unlock()
	return st
}

func (c *Client) GetProxyCheck() ProxyCheckStatus {
	c.proxyMu.RLock()
	defer c.proxyMu.RUnlock()
	return c.proxyCheck
}

func (c *Client) Start() {
	if !c.mockMode {
		c.RunProxySelfCheck()
	}
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		defer crashlog.Recover("wtclient.pollLoop")
		c.pollLoop()
	}()
}

func (c *Client) Stop() {
	close(c.stopCh)
	c.wg.Wait()
}

func (c *Client) GetStateJSON() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.stateJSON) == 0 {
		raw, _ := json.Marshal(c.state)
		return raw
	}
	cp := make([]byte, len(c.stateJSON))
	copy(cp, c.stateJSON)
	return cp
}

func (c *Client) GetState() map[string]any {
	c.mu.Lock()
	defer c.mu.Unlock()
	raw := c.stateJSON
	if len(raw) == 0 {
		raw, _ = json.Marshal(c.state)
	}
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (c *Client) GetMapImage() ([]byte, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.cachedImgBytes) == 0 {
		return nil, ""
	}
	cp := make([]byte, len(c.cachedImgBytes))
	copy(cp, c.cachedImgBytes)
	return cp, c.cachedImgType
}

func (c *Client) RefreshMatch() {
	c.mu.Lock()
	sig := c.cachedSignature
	mapInfoRaw, _ := c.state["map_info"].(map[string]any)
	mapInfo := cloneMapShallow(mapInfoRaw)
	status, _ := c.state["status"].(string)
	var imgCopy []byte
	if len(c.cachedImgBytes) > 0 {
		imgCopy = make([]byte, len(c.cachedImgBytes))
		copy(imgCopy, c.cachedImgBytes)
	}
	c.mu.Unlock()

	if status != "active" || sig == "" {
		return
	}
	cfg := c.routeStore.Load()
	mr := store.MatchMapWithImage(sig, imgCopy, mapInfo, cfg)
	c.mu.Lock()
	c.state["matched_map_id"] = mr.MatchedID
	c.state["match_type"] = mr.MatchType
	c.state["candidates"] = mr.Candidates
	c.publishStateLocked()
	c.mu.Unlock()
}

func (c *Client) logThrottled(key, msg string, minInterval time.Duration) {
	now := time.Now()
	if last, ok := c.lastLogAt[key]; ok && now.Sub(last) < minInterval {
		return
	}
	c.lastLogAt[key] = now
	fmt.Fprintln(os.Stderr, msg)
}

func (c *Client) markOK(name string) {
	hadErr := c.lastError[name] != nil
	ts := float64(time.Now().UnixNano()) / 1e9
	c.lastOkWall[name] = &ts
	c.lastError[name] = nil
	if name == "map_info" || name == "map_obj" {
		c.proxyErrStreak = 0
		c.proxyMu.Lock()
		target := c.baseURL
		if c.proxyCheck.ProxySuspected {
			c.proxyCheck = ProxyCheckStatus{
				Status:    "ok",
				Target:    target,
				CheckedAt: ts,
			}
		}
		c.proxyMu.Unlock()
	}
	if hadErr {
		c.logThrottled(name+":ok", fmt.Sprintf("[WT-8111] %s 已恢复正常", name), 5*time.Second)
	}
}

func (c *Client) markError(name string, err error, page string) {
	if errors.Is(err, errEmptyBody) || errors.Is(err, errBrokenJSON) {
		// Steam++ / proxy noise: never reach stderr, never spam the console.
		msg := "空响应，已静默跳过该帧（复用上一帧缓存）"
		reason := "empty_body"
		status := "empty_response"
		if errors.Is(err, errBrokenJSON) {
			msg = "残缺 JSON，已静默跳过该帧（复用上一帧缓存）"
			reason = "broken_json"
			status = "proxy_suspected"
		}
		c.lastError[name] = &msg
		if name == "map_info" || name == "map_obj" {
			c.proxyErrStreak++
			if c.proxyErrStreak >= 3 {
				c.proxyMu.Lock()
				c.proxyCheck = ProxyCheckStatus{
					Status:         status,
					ProxySuspected: true,
					Reason:         reason,
					Message:        proxyWarnMessage,
					Target:         c.baseURL,
					CheckedAt:      float64(time.Now().UnixNano()) / 1e9,
				}
				c.proxyMu.Unlock()
			}
		}
		return
	}
	msg := err.Error()
	if len(msg) > 300 {
		msg = msg[:300]
	}
	if page != "" {
		msg = fmt.Sprintf("GET %s -> %s", page, msg)
	}
	c.lastError[name] = &msg
	if c.hostOffline || isHostOfflineErr(err) {
		return
	}
	c.logThrottled(name+":err", fmt.Sprintf("[WT-8111] %s 请求失败: %s", name, msg), 5*time.Second)
}

func isHostOfflineErr(err error) bool {
	if err == nil || errors.Is(err, errEmptyBody) || errors.Is(err, errBrokenJSON) {
		return false
	}
	var se httpStatusError
	if errors.As(err, &se) {
		return false
	}
	low := strings.ToLower(err.Error())
	return strings.Contains(low, "connection refused") ||
		strings.Contains(low, "connectex") ||
		strings.Contains(low, "no connection could be made") ||
		strings.Contains(low, "actively refused")
}

func (c *Client) markHostOffline(now time.Time) {
	if !c.hostOffline {
		c.hostOffline = true
		c.hostOfflineSince = now
		fmt.Fprintf(os.Stderr, "[WT-8111] 8111 端口离线（游戏未运行或已退出），静默等待重新连接...\n")
	}
}

func (c *Client) markHostOnline(base string, elapsedMs int64) {
	if c.hostOffline {
		c.hostOffline = false
		c.hostOfflineSince = time.Time{}
		fmt.Printf("[WT-8111] 8111 端口已恢复连接: %s (%d ms)\n", base, elapsedMs)
	}
}

// sourceFailHint is the exact wording the frontend status bar shows once the
// 8111 link has been dead long enough to look like a proxy/Steam++ block.
const sourceFailHint = "8111 端口无数据或被拦截（若开 Steam++ / 代理请关闭系统代理模式或绕过 127.0.0.1）"

// noteFrameFailure counts one dead 8111 polling frame.
func (c *Client) noteFrameFailure() {
	if c.frameFailSince.IsZero() {
		c.frameFailSince = time.Now()
	}
	c.frameFailCount++
}

// noteFrameOK resets the dead-link streak as soon as one frame arrives.
func (c *Client) noteFrameOK() {
	c.frameFailSince = time.Time{}
	c.frameFailCount = 0
}

// sourceAlert returns the operator-facing warning, or nil while data flows.
// Threshold: more than 2 s of continuous failure (≈16 dead frames at the
// default 8 Hz poll rate; standby polls slower, so also accept >=2 frames).
func (c *Client) sourceAlert() any {
	if c.frameFailSince.IsZero() || c.frameFailCount < 2 {
		return nil
	}
	if time.Since(c.frameFailSince) <= 2*time.Second {
		return nil
	}
	return sourceFailHint
}

func (c *Client) ageSec(name string) (float64, bool) {
	ts := c.lastOkWall[name]
	if ts == nil {
		return 0, false
	}
	now := float64(time.Now().UnixNano()) / 1e9
	return now - *ts, true
}

func (c *Client) freshness() map[string]any {
	now := float64(time.Now().UnixNano()) / 1e9
	out := make(map[string]any, len(endpoints))
	for _, name := range endpoints {
		ts := c.lastOkWall[name]
		var ageMs any
		stale := true
		if ts != nil {
			ms := int64((now - *ts) * 1000)
			if ms < 0 {
				ms = 0
			}
			ageMs = ms
			if name == "map_img" {
				stale = c.lastError[name] != nil
			} else {
				stale = ms > c.staleAfterMs
			}
		}
		out[name] = map[string]any{
			"last_ok_ts": ts,
			"age_ms":     ageMs,
			"stale":      stale,
			"error":      c.lastError[name],
		}
	}
	return out
}

func (c *Client) matchInfo() map[string]any {
	return map[string]any{
		"seq":        c.matchSeq,
		"started_ts": c.matchStartedTs,
		"generation": c.matchGen,
	}
}

func (c *Client) noteGeneration(gen any) {
	if c.matchSeq == 0 {
		c.matchSeq = 1
		ts := float64(time.Now().UnixNano()) / 1e9
		c.matchStartedTs = &ts
		c.matchGen = gen
		return
	}
	if gen == nil || c.matchGen == nil {
		return
	}
	if fmt.Sprintf("%v", gen) != fmt.Sprintf("%v", c.matchGen) {
		c.matchSeq++
		ts := float64(time.Now().UnixNano()) / 1e9
		c.matchStartedTs = &ts
		c.matchGen = gen
	}
}

func (c *Client) standbyState() map[string]any {
	now := time.Now()
	return map[string]any{
		"status":          "standby",
		"in_match":        false,
		"overlay_standby": true,
		"mock_mode":       c.mockMode,
		"game_offline":   c.hostOffline,
		"map_generation": nil,
		"map_signature":  "",
		"map_info":       nil,
		"physical_hint":  map[string]any{},
		"matched_map_id": nil,
		"match_type":     "none",
		"candidates":     []any{},
		"objects":        []any{},
		"telemetry":      emptyTelemetry(),
		"timestamp":      float64(now.UnixNano()) / 1e9,
		"freshness":      c.freshness(),
		"match":          c.matchInfo(),
		"source_host":    c.currentBaseURL(),
		"source_alert":   c.sourceAlert(),
		"lifecycle":      c.fsm.Snapshot(now),
		"hud_events": map[string]any{
			"recent_ally_deaths": c.fsm.RecentAllyDeaths,
			"hud_kills":          c.fsm.HudKills,
			"hud_result":         c.fsm.HudResult,
		},
		"matched_layout":     store.MatchedLayout{Mode: "unknown", Label: "未知布局"},
		"proxy_check":        c.GetProxyCheck(),
		"map_view_signature": "",
		"map_img_version":    c.mapImgVersion,
		"map_img_crop":       []float64{0, 0, 1, 1},
		"is_ground_scale":    false,
		"tactical_danger":    c.danger.Snapshot(now),
		"air_envelope":       nil,
		"terrain_map":        nil,
	}
}

func (c *Client) evaluateViewportCrop(curBounds MapBounds, hasBounds bool, sig string) {
	if !hasBounds || sig == "" {
		c.mapImgCrop = FullMapCrop
		return
	}
	if c.airBounds == nil || curBounds.Width() > c.airBounds.Width()*1.25 {
		b := curBounds
		c.airBounds = &b
		c.airImgSig = sig
		c.mapImgCrop = FullMapCrop
		return
	}
	if c.airBounds != nil && c.airImgSig != "" && sig == c.airImgSig && curBounds.Width() < c.airBounds.Width()*0.85 {
		if crop, ok := ComputeNormalizedCrop(*c.airBounds, curBounds); ok {
			c.mapImgCrop = crop
			return
		}
	}
	c.mapImgCrop = FullMapCrop
}

func (c *Client) setStandby() {
	c.cachedMapInfo = nil
	c.cachedRawObjects = nil
	c.cachedTelemetry = emptyTelemetry()
	c.telLastHttpOK = true
	c.indLastHttpOK = false
	c.stLastHttpOK = false
	c.mapObjLastHttpOK = false
	c.nextIndicatorsAt = time.Time{}

	c.danger.Reset()
	if c.flight != nil {
		c.flight.Reset()
	}
	if c.bombing != nil {
		c.bombing.Reset()
	}

	c.mu.Lock()
	resetObserver := c.resetObserver
	offlineStore := c.offlineStore
	c.cachedGeneration = nil
	c.cachedImgBytes = nil
	c.cachedSignature = ""
	c.cachedInfoKey = ""
	c.cachedMatchKey = ""
	c.cachedMatchRes = store.MatchResult{}
	c.cachedTerrainMatch = nil
	c.imgFetchedAt = time.Time{}
	c.nextImgRetryAt = time.Time{}
	c.lastViewSig = ""
	c.airBounds = nil
	c.airImgSig = ""
	c.mapImgCrop = FullMapCrop
	c.state = c.standbyState()
	c.updateLiveSnapLocked(false, false, MatchStandby, SubModeGround, false, false, "")
	c.publishStateLocked()
	c.mu.Unlock()

	// [SLICE-3E: INTEL TRACKER]
	if resetObserver != nil {
		resetObserver()
	}
	if offlineStore != nil {
		offlineStore.UnloadTerrain()
	}
}

func (c *Client) pickHost() (string, error) {
	now := time.Now()
	curBase := c.currentBaseURL()
	if !c.hostOkAt.IsZero() && now.Sub(c.hostOkAt) < 30*time.Second && curBase != "" {
		return curBase, nil
	}
	if now.Before(c.nextProbeAt) {
		msg := c.hostError
		if msg == "" {
			msg = "8111 暂不可达，稍后重试"
		}
		return "", fmt.Errorf("%s", msg)
	}

	errs := []string{}
	for _, base := range c.candidates {
		started := time.Now()
		// LAN fallbacks get a tighter deadline: a firewalled peer that silently
		// drops 8111 must never stall the polling loop for seconds.
		ctx := context.Background()
		cancel := func() {}
		if !isLoopbackBase(base) {
			ctx, cancel = context.WithTimeout(ctx, 600*time.Millisecond)
		}
		req, _ := http.NewRequestWithContext(ctx, "GET", base+"/map_info.json", nil)
		req.Header.Set("Accept", "application/json")
		resp, err := c.probeClient.Do(req)
		if err != nil {
			cancel()
			errs = append(errs, fmt.Sprintf("%s -> %v", base, err))
			continue
		}
		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 16384))
		_ = resp.Body.Close()
		cancel() // only after the body is fully read
		if readErr != nil {
			errs = append(errs, fmt.Sprintf("%s -> %v", base, readErr))
			continue
		}
		if resp.StatusCode >= 400 {
			errs = append(errs, fmt.Sprintf("%s -> HTTP %d", base, resp.StatusCode))
			continue
		}
		// A 200 with an empty or non-JSON body is what Steam++ / accelerator
		// local reverse proxies return: treat it as "not this address".
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) == 0 {
			errs = append(errs, fmt.Sprintf("%s -> 空响应（疑似被代理拦截）", base))
			continue
		}
		if !json.Valid(trimmed) {
			errs = append(errs, fmt.Sprintf("%s -> 非 JSON 响应（疑似被代理拦截）", base))
			continue
		}

		elapsedMs := time.Since(started).Milliseconds()
		if base != c.currentBaseURL() {
			c.logThrottled("host:sw", fmt.Sprintf("[WT-8111] 已切换 8111 地址: %s", base), 5*time.Second)
		}
		c.setBaseURL(base)
		c.hostOkAt = time.Now()
		c.hostError = ""
		c.markHostOnline(base, elapsedMs)
		return base, nil
	}

	msg := fmt.Sprintf("8111 连接失败: %s", strings.Join(errs, " | "))
	if len(msg) > 400 {
		msg = msg[:400]
	}
	c.hostError = msg
	c.nextProbeAt = time.Now().Add(2 * time.Second)
	c.markHostOffline(time.Now())
	return "", fmt.Errorf("%s", msg)
}

type httpStatusError struct {
	code int
	path string
}

func (e httpStatusError) Error() string {
	return fmt.Sprintf("HTTP %d on %s", e.code, e.path)
}

func (c *Client) fetchBytesFrom(base, path string) ([]byte, error) {
	req, _ := http.NewRequest("GET", base+path, nil)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Pragma", "no-cache")
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return nil, httpStatusError{code: resp.StatusCode, path: path}
	}
	return io.ReadAll(resp.Body)
}

func (c *Client) fetchJSONFrom(base, path string, target any) error {
	raw, err := c.fetchBytesFrom(base, path)
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errEmptyBody
	}
	if err := json.Unmarshal(trimmed, target); err != nil {
		return fmt.Errorf("%w: %v", errBrokenJSON, err)
	}
	return nil
}

func (c *Client) fetchBytes(path string) ([]byte, error) {
	base, err := c.pickHost()
	if err != nil {
		return nil, err
	}
	data, err := c.fetchBytesFrom(base, path)
	if err != nil {
		var se httpStatusError
		if !errors.As(err, &se) {
			c.hostOkAt = time.Time{}
			if isHostOfflineErr(err) {
				c.markHostOffline(time.Now())
			}
		} else {
			c.hostOkAt = time.Now()
			c.markHostOnline(base, 0)
		}
		return nil, err
	}
	c.hostOkAt = time.Now()
	c.markHostOnline(base, 0)
	return data, nil
}

func (c *Client) fetchJSON(path string, target any) error {
	raw, err := c.fetchBytes(path)
	if err != nil {
		return err
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return errEmptyBody
	}
	if err := json.Unmarshal(trimmed, target); err != nil {
		return fmt.Errorf("%w: %v", errBrokenJSON, err)
	}
	return nil
}

func (c *Client) speedFactor(army string) float64 {
	if c.mockMode {
		return c.cfg.IndicatorsSpeedMultiplier
	}
	low := strings.ToLower(strings.TrimSpace(army))
	if low == "" || strings.Contains(low, "air") || strings.Contains(low, "heli") {
		return c.cfg.IndicatorsSpeedMultiplier
	}
	return c.cfg.GroundSpeedMultiplier
}

func (c *Client) fetchHudMsg() (*HudMsgResponse, bool) {
	if c.mock != nil {
		return &HudMsgResponse{}, true
	}
	path := fmt.Sprintf("/hudmsg?lastEvt=%d&lastDmg=%d", c.fsm.LastEvtID, c.fsm.LastDmgID)
	var resp HudMsgResponse
	if err := c.fetchJSON(path, &resp); err != nil {
		return nil, false
	}
	return &resp, true
}

func (c *Client) extractTelemetry() map[string]any {
	var indicators map[string]any
	var st map[string]any
	if c.mock != nil {
		indicators = c.mock.GetIndicators()
		c.indLastHttpOK = true
		c.stLastHttpOK = false
		c.telLastHttpOK = true
	} else {
		indErr := c.fetchJSON("/indicators", &indicators)
		if indErr != nil {
			c.markError("indicators", indErr, "/indicators")
		}
		stErr := c.fetchJSON("/state", &st)
		c.indLastHttpOK = indErr == nil
		c.stLastHttpOK = stErr == nil
		c.telLastHttpOK = c.indLastHttpOK || c.stLastHttpOK
	}
	c.cachedIndicators = indicators
	c.cachedStateData = st
	return c.buildTelemetry(indicators, st)
}

func computeMapObjFreezeSignature(objs []map[string]any) string {
	parts := make([]string, 0, len(objs))
	for _, o := range objs {
		if o == nil {
			continue
		}
		typ, _ := o["type"].(string)
		icon, _ := o["icon"].(string)
		r, g, b, _ := parseRGB(o)
		x, _ := toFloat(o["x"])
		y, _ := toFloat(o["y"])
		dx, _ := toFloat(o["dx"])
		dy, _ := toFloat(o["dy"])
		sx, _ := toFloat(o["sx"])
		sy, _ := toFloat(o["sy"])
		ex, _ := toFloat(o["ex"])
		ey, _ := toFloat(o["ey"])
		parts = append(parts, fmt.Sprintf("%s|%s|%d,%d,%d|%.4f,%.4f|%.4f,%.4f|%.4f,%.4f|%.4f,%.4f",
			typ, icon, r, g, b, x, y, dx, dy, sx, sy, ex, ey))
	}
	sort.Strings(parts)
	return fmt.Sprintf("n=%d|%s", len(parts), strings.Join(parts, ";"))
}

func (c *Client) pollMissionStatus(base string, now time.Time) {
	if base == "" || now.Before(c.nextMissionAt) {
		return
	}
	c.nextMissionAt = now.Add(1 * time.Second)
	raw, err := c.fetchBytesFrom(base, "/mission.json")
	if err != nil {
		c.cachedMissionHttpOK = false
		return
	}
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("{}")) || bytes.Equal(trimmed, []byte("null")) {
		c.cachedMissionHttpOK = true
		c.cachedMissionEmpty = true
		c.cachedMissionStatus = ""
		return
	}
	var m map[string]any
	if err := json.Unmarshal(trimmed, &m); err != nil {
		c.cachedMissionHttpOK = false
		return
	}
	if len(m) == 0 {
		c.cachedMissionHttpOK = true
		c.cachedMissionEmpty = true
		c.cachedMissionStatus = ""
		return
	}
	topStatus, _ := m["status"].(string)
	c.cachedMissionHttpOK = true
	c.cachedMissionEmpty = false
	c.cachedMissionStatus = strings.ToLower(strings.TrimSpace(topStatus))
}

func (c *Client) buildTelemetry(indicators, st map[string]any) map[string]any {
	var speedKmh any
	var gear any
	var army any
	var vehicleType any
	var rawUsed any
	var factorUsed any
	var altitudeM any
	var climbMps any
	var iasKmh any
	var tasKmh any
	var mach any
	var throttlePct any
	var collectivePct any
	var rpm any
	var headingDeg any
	indicatorsValid := false
	stateValid := false
	valid := false

	if v, ok := indicators["valid"].(bool); ok && v {
		indicatorsValid = true
		valid = true
		army = indicators["army"]
		gear = indicators["gear"]
		vehicleType = indicators["type"]
		if rawSpd, ok := toFloat(indicators["speed"]); ok {
			armyStr, _ := army.(string)
			factor := c.speedFactor(armyStr)
			speedKmh = int(math.Round(math.Abs(rawSpd) * factor))
			rawUsed = math.Abs(rawSpd)
			factorUsed = factor
		}
		if alt, ok := toFloat(indicators["altitude_hour"]); ok {
			altitudeM = math.Round(alt)
		} else if alt2, ok := toFloat(indicators["radio_altitude"]); ok && alt2 >= 0 && alt2 <= maxValidRadioAltM {
			altitudeM = math.Round(alt2)
		}
		if cl, ok := toFloat(indicators["vario"]); ok {
			climbMps = math.Round(cl*10) / 10
		}
		if cp, ok := toFloat(indicators["compass"]); ok {
			headingDeg = math.Round(cp*100) / 100
		}
		if r, ok := toFloat(indicators["rpm"]); ok {
			rpm = math.Round(r)
		}
		if col, ok := toFloat(indicators["collective"]); ok {
			collectivePct = math.Round(col)
		} else if col2, ok := toFloat(indicators["prop_pitch"]); ok {
			collectivePct = math.Round(col2)
		}
		if thr, ok := toFloat(indicators["throttle"]); ok {
			if thr <= 1.5 {
				throttlePct = math.Round(thr * 100)
			} else {
				throttlePct = math.Round(thr)
			}
		}
	}

	if v, ok := st["valid"].(bool); ok && v {
		stateValid = true
		valid = true
	}

	if stateValid && st != nil {
		if alt, ok := toFloat(st["H, m"]); ok {
			altitudeM = math.Round(alt)
		}
		if cl, ok := toFloat(st["Vy, m/s"]); ok {
			climbMps = math.Round(cl*10) / 10
		}
		if v, ok := toFloat(st["IAS, km/h"]); ok {
			iasKmh = int(math.Round(math.Abs(v)))
		}
		if v, ok := toFloat(st["TAS, km/h"]); ok {
			tasKmh = int(math.Round(math.Abs(v)))
		}
		if m, ok := toFloat(st["M"]); ok {
			mach = math.Round(m*100) / 100
		}
		if thr, ok := toFloat(st["throttle 1, %"]); ok {
			throttlePct = math.Round(thr)
		} else if thr2, ok := toFloat(st["throttle, %"]); ok {
			throttlePct = math.Round(thr2)
		}
		if r, ok := toFloat(st["RPM 1"]); ok && rpm == nil {
			rpm = math.Round(r)
		}
		if speedKmh == nil {
			armyStr, _ := army.(string)
			for _, k := range []string{"IAS, km/h", "TAS, km/h", "speed"} {
				if val, ok := toFloat(st[k]); ok {
					factor := 1.0
					if k == "speed" {
						factor = c.speedFactor(armyStr)
					}
					speedKmh = int(math.Round(math.Abs(val) * factor))
					rawUsed = math.Abs(val)
					factorUsed = factor
					break
				}
			}
		}
	}

	if valid {
		c.markOK("indicators")
	} else if c.lastError["indicators"] == nil {
		c.markError("indicators", fmt.Errorf("indicators 与 state 均无有效数据"), "/indicators")
	}

	var rawUnit any
	if f, ok := factorUsed.(float64); ok {
		if f == 1.0 {
			rawUnit = "km/h"
		} else {
			rawUnit = "m/s"
		}
	}

	rawIndType := ""
	if indicators != nil {
		rawIndType, _ = indicators["type"].(string)
	}
	var rawMFuel, rawMFuel0 any
	if st != nil {
		if v, ok := toFloat(st["Mfuel, kg"]); ok {
			rawMFuel = math.Round(v*10) / 10
		}
		if v, ok := toFloat(st["Mfuel0, kg"]); ok {
			rawMFuel0 = math.Round(v*10) / 10
		}
	}

	tel := map[string]any{
		"valid":              valid,
		"indicators_valid":   indicatorsValid,
		"state_valid":        stateValid,
		"speed_kmh":          speedKmh,
		"speed_raw":          rawUsed,
		"speed_raw_unit":     rawUnit,
		"speed_factor":       factorUsed,
		"gear":               gear,
		"army":               army,
		"vehicle_type":       vehicleType,
		"raw_indicator_type": rawIndType,
		"mfuel_kg":           rawMFuel,
		"mfuel0_kg":          rawMFuel0,
		"map_player_icon":    "",
		"altitude_m":         altitudeM,
		"climb_mps":          climbMps,
		"ias_kmh":            iasKmh,
		"tas_kmh":            tasKmh,
		"mach":               mach,
		"throttle_pct":       throttlePct,
		"collective_pct":     collectivePct,
		"rpm":                rpm,
		"heading_deg":        headingDeg,
	}
	if rVal, ok := firstFloatFromKeys(indicators, []string{"aviahorizon_roll", "roll", "bank"}); ok {
		tel["roll_deg"] = math.Round(rVal*10) / 10
	}
	if pVal, ok := firstFloatFromKeys(indicators, []string{"aviahorizon_pitch", "pitch"}); ok {
		tel["pitch_deg"] = math.Round(pVal*10) / 10
	}
	if aosVal, ok := firstFloatFromKeys(st, []string{"AoS, deg"}); ok {
		tel["aos_deg"] = math.Round(aosVal*10) / 10
	} else if aosInd, ok := firstFloatFromKeys(indicators, []string{"sideslip", "aos"}); ok {
		tel["aos_deg"] = math.Round(aosInd*10) / 10
	}
	applyFuelAndTempTelemetry(tel, indicators, st)
	if offlineStore := c.getOfflineStore(); offlineStore != nil {
		if vehStr, ok := vehicleType.(string); ok && strings.TrimSpace(vehStr) != "" && !isPlaceholderVehicleType(vehStr) {
			if spec, found := offlineStore.LookupAircraft(vehStr); found {
				tel["aircraft_spec"] = spec
			}
		}
	}
	_, isNuke, isUAV, uavKind := DetectVehicleClassification(indicators, st, nil, tel)
	tel["is_nuke"] = isNuke
	tel["is_uav"] = isUAV
	tel["is_recon_uav"] = uavKind == UAVKindRecon
	tel["is_strike_ucav"] = uavKind == UAVKindStrike
	tel["uav_kind"] = string(uavKind)
	return tel
}

func maxFloatFromKeys(src map[string]any, keys []string) (float64, bool) {
	if src == nil {
		return 0, false
	}
	found := false
	maxVal := 0.0
	for _, k := range keys {
		if v, ok := toFloat(src[k]); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
			if !found || v > maxVal {
				maxVal = v
				found = true
			}
		}
	}
	return maxVal, found
}

func applyFuelAndTempTelemetry(tel, indicators, st map[string]any) {
	var fuelKg, fuelMaxKg, fuelPct any

	var curFuel, maxFuel float64
	hasCurFuel := false
	hasMaxFuel := false

	if st != nil {
		if v, ok := toFloat(st["Mfuel, kg"]); ok {
			curFuel = v
			hasCurFuel = true
		}
		if v, ok := toFloat(st["Mfuel0, kg"]); ok {
			maxFuel = v
			hasMaxFuel = true
		}
	}
	if !hasCurFuel && indicators != nil {
		if v, ok := toFloat(indicators["fuel"]); ok {
			curFuel = v
			hasCurFuel = true
		}
	}
	if !hasMaxFuel && indicators != nil {
		if v, ok := toFloat(indicators["fuel1"]); ok {
			maxFuel = v
			hasMaxFuel = true
		}
	}

	if hasCurFuel {
		fuelKg = math.Round(curFuel*10) / 10
	}
	if hasMaxFuel {
		fuelMaxKg = math.Round(maxFuel*10) / 10
	}
	if hasCurFuel && hasMaxFuel && maxFuel > 0 {
		pct := (curFuel / maxFuel) * 100.0
		if pct < 0 {
			pct = 0
		} else if pct > 100 {
			pct = 100
		}
		fuelPct = math.Round(pct*10) / 10
	}

	waterKeys := []string{"water temp, C", "water temp 1, C", "water temp 2, C", "water temp 3, C", "water temp 4, C"}
	oilKeys := []string{"oil temp, C", "oil temp 1, C", "oil temp 2, C", "oil temp 3, C", "oil temp 4, C"}
	engKeys := []string{"engine temp, C", "engine temp 1, C", "engine temp 2, C", "engine temp 3, C", "engine temp 4, C"}

	waterVal, hasWater := maxFloatFromKeys(st, waterKeys)
	if !hasWater {
		waterVal, hasWater = maxFloatFromKeys(indicators, []string{"water_temperature"})
	}
	oilVal, hasOil := maxFloatFromKeys(st, oilKeys)
	if !hasOil {
		oilVal, hasOil = maxFloatFromKeys(indicators, []string{"oil_temperature"})
	}
	engVal, hasEng := maxFloatFromKeys(st, engKeys)
	if !hasEng {
		engVal, hasEng = maxFloatFromKeys(indicators, []string{"head_temperature"})
	}

	var waterTempC, oilTempC, engineTempC any
	if hasWater {
		waterTempC = math.Round(waterVal*10) / 10
	}
	if hasOil {
		oilTempC = math.Round(oilVal*10) / 10
	}
	if hasEng {
		engineTempC = math.Round(engVal*10) / 10
	}

	tel["fuel_kg"] = fuelKg
	tel["fuel_max_kg"] = fuelMaxKg
	tel["fuel_pct"] = fuelPct
	tel["fuel_low"] = false
	tel["water_temp_c"] = waterTempC
	tel["oil_temp_c"] = oilTempC
	tel["engine_temp_c"] = engineTempC
	tel["engine_overheat"] = false
}

func mapInfoFingerprint(mi map[string]any) string {
	b, _ := json.Marshal([]any{
		mi["map_min"], mi["map_max"], mi["grid_size"],
		mi["grid_steps"], mi["grid_zero"], mi["hud_type"],
	})
	return string(b)
}

func (c *Client) fetchMapImage(gen any) ([]byte, error) {
	genQ := fmt.Sprintf("%d", time.Now().Unix())
	if gen != nil {
		genQ = fmt.Sprintf("%v", gen)
	}
	cands := append([]string{c.imgPath}, imgPaths...)
	seen := map[string]bool{}
	var lastErr error
	for _, p := range cands {
		if seen[p] {
			continue
		}
		seen[p] = true
		data, err := c.fetchBytes(fmt.Sprintf("%s?gen=%s", p, genQ))
		if err != nil {
			lastErr = err
			if se, ok := err.(httpStatusError); ok && (se.code == 400 || se.code == 403 || se.code == 404) {
				continue
			}
			return nil, err
		}
		if len(data) == 0 {
			lastErr = fmt.Errorf("%s 返回空图片", p)
			continue
		}
		if p != c.imgPath {
			c.imgPath = p
			c.logThrottled("img:path", "[WT-8111] 地图图片端点已切换为 "+p, 5*time.Second)
		}
		return data, nil
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("地图图片获取失败")
	}
	return nil, lastErr
}

func (c *Client) loadImage(gen any, infoKey string) string {
	if time.Now().Before(c.nextImgRetryAt) {
		return c.cachedSignature
	}
	var imgBytes []byte
	var imgType string
	if c.mock != nil {
		imgBytes, imgType = c.mock.GetMapImage()
		c.markOK("map_img")
	} else {
		var err error
		imgBytes, err = c.fetchMapImage(gen)
		if err != nil {
			c.markError("map_img", err, c.imgPath)
			c.nextImgRetryAt = time.Now().Add(2 * time.Second)
			return c.cachedSignature
		}
		imgType = "image/jpeg"
		c.markOK("map_img")
	}

	sig := store.ComputeImageSignature(imgBytes)
	c.mu.Lock()
	c.cachedGeneration = gen
	c.cachedImgBytes = imgBytes
	c.cachedImgType = imgType
	c.cachedSignature = sig
	if infoKey != "" {
		c.cachedInfoKey = infoKey
	}
	c.mu.Unlock()
	c.imgFetchedAt = time.Now()
	return sig
}

func (c *Client) resolveMapAndTerrain(sig string, imgBytes []byte, mi map[string]any, cfg map[string]any) (store.MatchResult, *offlinedata.TerrainMatch) {
	mr := store.MatchMapWithImage(sig, imgBytes, mi, cfg)
	if c.mockMode && mr.MatchedID == nil {
		if mapsRaw, ok := cfg["maps"].(map[string]any); ok {
			if _, hasMock := mapsRaw["mock_tactical_arena"]; hasMock {
				id := "mock_tactical_arena"
				mr.MatchedID = &id
				mr.MatchType = "exact"
			}
		}
	}
	var tm *offlinedata.TerrainMatch
	if offlineStore := c.getOfflineStore(); offlineStore != nil {
		tm = offlineStore.MatchTerrainMap(mi, imgBytes)
		if tm != nil {
			tm.HmapLoaded = offlineStore.EnsureTerrainLoaded(tm.LevelID)
			tm.CanopyLoaded = offlineStore.EnsureCanopyLoaded(tm.LevelID)
			if mr.MatchedID == nil {
				if mapsRaw, ok := cfg["maps"].(map[string]any); ok {
					if _, exists := mapsRaw[tm.LevelID]; exists {
						id := tm.LevelID
						mr.MatchedID = &id
						mr.MatchType = "terrain_index"
					}
				}
			}
		} else {
			offlineStore.UnloadTerrain()
		}
	}
	return mr, tm
}

func (c *Client) pollOnce() bool {
	now := time.Now()

	c.mu.Lock()
	offlineStore := c.offlineStore
	airEnvelopeFn := c.airEnvelopeFn
	bombingCfgFn := c.bombingCfgFn
	flightCfgFn := c.flightCfgFn
	frameObserver := c.frameObserver
	resetObserver := c.resetObserver
	c.mu.Unlock()

	airHighRateTel := c.fsm.SubMode == SubModeAir && !c.fsm.IsUAV
	telInterval := c.indicatorsInterval
	if airHighRateTel && c.pollInterval > 0 && c.pollInterval < telInterval {
		telInterval = c.pollInterval
	}

	needMapInfo := !now.Before(c.nextMapInfoAt)
	needTel := !now.Before(c.nextIndicatorsAt)
	needHud := !now.Before(c.nextHudMsgAt)

	var (
		base    string
		hostErr error
	)
	if c.mock == nil {
		base, hostErr = c.pickHost()
	}

	wasActiveHint := false
	if c.cachedMapInfo != nil {
		if v, _ := c.cachedMapInfo["valid"].(bool); v {
			wasActiveHint = true
		}
	} else if c.fsm.State == MatchActive || c.fsm.State == MatchGracePeriod {
		wasActiveHint = true
	}

	var (
		miRes     map[string]any
		miErr     error
		miRan     bool
		objsRes   []map[string]any
		objsErr   error
		objsRan   bool
		indRes    map[string]any
		indErr    error
		stRes     map[string]any
		stErr     error
		telRan    bool
		hudRes    *HudMsgResponse
		hudPolled bool
		hudErr    error
		hudRan    bool
	)

	if c.mock != nil {
		c.cachedMapInfo = c.mock.GetMapInfo()
		c.lastAnyOkAt = now
		c.markOK("map_info")
		c.noteFrameOK()
	} else if hostErr != nil {
		if needMapInfo {
			c.nextMapInfoAt = now.Add(c.mapInfoInterval)
			c.markError("map_info", hostErr, "/map_info.json")
			c.noteFrameFailure()
		}
	} else {
		var wg sync.WaitGroup
		if needMapInfo {
			c.nextMapInfoAt = now.Add(c.mapInfoInterval)
			miRan = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				miErr = c.fetchJSONFrom(base, "/map_info.json", &miRes)
			}()
		}
		if wasActiveHint {
			objsRan = true
			wg.Add(1)
			go func() {
				defer wg.Done()
				objsErr = c.fetchJSONFrom(base, "/map_obj.json", &objsRes)
			}()
			if needTel {
				c.nextIndicatorsAt = now.Add(telInterval)
				telRan = true
				wg.Add(2)
				go func() {
					defer wg.Done()
					indErr = c.fetchJSONFrom(base, "/indicators", &indRes)
				}()
				go func() {
					defer wg.Done()
					stErr = c.fetchJSONFrom(base, "/state", &stRes)
				}()
			}
		}
		if needHud && (wasActiveHint || c.fsm.State == MatchActive || c.fsm.State == MatchGracePeriod) {
			c.nextHudMsgAt = now.Add(500 * time.Millisecond)
			hudRan = true
			hudPath := fmt.Sprintf("/hudmsg?lastEvt=%d&lastDmg=%d", c.fsm.LastEvtID, c.fsm.LastDmgID)
			wg.Add(1)
			go func() {
				defer wg.Done()
				var resp HudMsgResponse
				if err := c.fetchJSONFrom(base, hudPath, &resp); err != nil {
					hudErr = err
				} else {
					hudRes = &resp
					hudPolled = true
				}
			}()
		}
		wg.Wait()

		// Update host online/offline state once after concurrent batch
		anyOK := (miRan && miErr == nil) || (objsRan && objsErr == nil) || (telRan && (indErr == nil || stErr == nil)) || (hudRan && hudErr == nil)
		if anyOK {
			c.hostOkAt = time.Now()
			c.lastAnyOkAt = now
			c.markHostOnline(base, 0)
		} else {
			for _, err := range []error{miErr, objsErr, indErr, stErr} {
				if err != nil && isHostOfflineErr(err) {
					c.hostOkAt = time.Time{}
					c.markHostOffline(now)
					break
				}
			}
		}

		if miRan {
			if miErr != nil {
				c.markError("map_info", miErr, "/map_info.json")
				c.noteFrameFailure()
			} else {
				c.cachedMapInfo = miRes
				c.markOK("map_info")
				c.noteFrameOK()
			}
		}
	}

	mi := c.cachedMapInfo
	valid, _ := mi["valid"].(bool)
	linkLost := !c.mockMode && !c.lastAnyOkAt.IsZero() && now.Sub(c.lastAnyOkAt) >= LostLinkExitDuration

	// Path A (Standard hangar/lobby exit): /map_info.json returned HTTP 200 with valid=false.
	// Note: War Thunder often leaves /indicators returning valid=true stale data in the lobby,
	// so map_info.valid=false over HTTP 200 is sufficient on its own.
	explicitExitConfirmed := false
	explicitExitReason := ""
	if mi != nil && !valid && (c.mock != nil || (miRan && miErr == nil)) {
		explicitExitConfirmed = true
		explicitExitReason = "hangar_exit"
	}

	// Freeze active match during transient HTTP timeouts/glitches (never clear cachedMapInfo or trigger exit).
	if (miRan && miErr != nil) && (c.fsm.State == MatchActive || c.fsm.State == MatchGracePeriod) && !c.hostOffline && !linkLost {
		c.mu.Lock()
		if c.state != nil {
			c.state["timestamp"] = float64(now.UnixNano()) / 1e9
			c.state["freshness"] = c.freshness()
			c.state["source_alert"] = c.sourceAlert()
			c.publishStateLocked()
		}
		c.mu.Unlock()
		return true
	}

	if mi == nil || !valid || linkLost {
		c.nextMapInfoAt = time.Time{}
		if c.fsm.State == MatchActive || c.fsm.State == MatchGracePeriod {
			if !hudRan && !c.hostOffline && !linkLost && !now.Before(c.nextHudMsgAt) {
				c.nextHudMsgAt = now.Add(500 * time.Millisecond)
				hudRes, hudPolled = c.fetchHudMsg()
			}
			c.fsm.Step(LifecycleInput{
				Now:                   now,
				MapInfoValid:          false,
				HudResp:               hudRes,
				HudPolled:             hudPolled,
				ConfiguredOwner:       c.cfg.PlayerName,
				HostOffline:           c.hostOffline,
				HostOfflineSince:      c.hostOfflineSince,
				ExplicitExitConfirmed: explicitExitConfirmed,
				ExplicitExitReason:    explicitExitReason,
				LinkLost:              linkLost,
			})
			if c.fsm.State == MatchActive || c.fsm.State == MatchGracePeriod {
				c.danger.SyncSelfDeaths(now, c.fsm.MatchID, c.fsm.DeathEvents)
				// [SLICE-3E: INTEL TRACKER]
				if frameObserver != nil && hudPolled && hudRes != nil && len(hudRes.Damage) > 0 {
					latestSelfModel := ""
					if n := len(c.fsm.DeathEvents); n > 0 {
						latestSelfModel = c.fsm.DeathEvents[n-1].Model
					}
					frameObserver(FrameObservation{
						Now:                  now,
						MatchID:              c.fsm.MatchID,
						InMatch:              true,
						MatchEnding:          c.fsm.State != MatchActive,
						HudDamage:            hudRes.Damage,
						ConfiguredOwner:      c.cfg.PlayerName,
						SelfDeathCount:       c.fsm.SelfDeaths,
						LatestSelfDeathModel: latestSelfModel,
						HudKills:             c.fsm.HudKills,
					})
				}
				c.mu.Lock()
				if c.state != nil {
					c.state["status"] = "active"
					c.state["in_match"] = true
					c.state["overlay_standby"] = c.fsm.OverlayHidden
					c.state["game_offline"] = c.hostOffline
					c.state["timestamp"] = float64(now.UnixNano()) / 1e9
					c.state["freshness"] = c.freshness()
					c.state["source_alert"] = c.sourceAlert()
					c.state["lifecycle"] = c.fsm.Snapshot(now)
					c.state["hud_events"] = map[string]any{
						"recent_ally_deaths": c.fsm.RecentAllyDeaths,
						"hud_kills":          c.fsm.HudKills,
						"hud_result":         c.fsm.HudResult,
					}
					c.state["proxy_check"] = c.GetProxyCheck()
					c.state["tactical_danger"] = c.danger.Snapshot(now)
					telValidSnap := false
					if telMap, okTel := c.state["telemetry"].(map[string]any); okTel && telMap != nil {
						telValidSnap, _ = telMap["valid"].(bool)
					}
					c.updateLiveSnapLocked(true, true, c.fsm.State, c.fsm.SubMode, c.fsm.IsUAV, telValidSnap, c.fsm.MatchID)
					c.publishStateLocked()
				}
				c.mu.Unlock()
				return true
			}
		}
		c.setStandby()
		return false
	}

	gen := mi["map_generation"]
	infoKey := mapInfoFingerprint(mi)
	viewSig := ComputeMapViewSignature(mi)
	curBounds, hasBounds := ExtractMapBounds(mi)
	viewChanged := c.lastViewSig != "" && viewSig != c.lastViewSig
	prevMatchID := c.fsm.MatchID

	if viewChanged {
		c.mu.Lock()
		c.cachedImgBytes = nil
		c.cachedSignature = ""
		c.cachedMatchKey = ""
		c.mu.Unlock()
		c.nextImgRetryAt = time.Time{}
	}

	needImage := len(c.cachedImgBytes) == 0 || viewChanged || (gen == nil && time.Since(c.imgFetchedAt) > 5*time.Second)
	var sig string
	if needImage {
		c.nextImgRetryAt = time.Time{}
		sig = c.loadImage(gen, infoKey)
		c.mapImgVersion++
		c.lastViewSig = viewSig
		c.evaluateViewportCrop(curBounds, hasBounds, sig)
	} else {
		if c.cachedInfoKey == "" {
			c.cachedInfoKey = infoKey
		}
		if c.lastViewSig == "" {
			c.lastViewSig = viewSig
		}
		sig = c.cachedSignature
	}

	rawObjsOK := false
	if c.mock != nil {
		c.cachedRawObjects = c.mock.GetMapObjects()
		c.markOK("map_obj")
		c.noteFrameOK()
		rawObjsOK = true
	} else if objsRan {
		if objsErr != nil {
			c.markError("map_obj", objsErr, "/map_obj.json")
			c.noteFrameFailure()
		} else {
			c.cachedRawObjects = objsRes
			c.markOK("map_obj")
			c.noteFrameOK()
			rawObjsOK = true
		}
	} else {
		var rawObjs []map[string]any
		if err := c.fetchJSON("/map_obj.json", &rawObjs); err != nil {
			c.markError("map_obj", err, "/map_obj.json")
			c.noteFrameFailure()
		} else {
			c.cachedRawObjects = rawObjs
			c.markOK("map_obj")
			c.noteFrameOK()
			rawObjsOK = true
		}
	}
	c.mapObjLastHttpOK = rawObjsOK

	objs := classifyObjects(c.cachedRawObjects)

	var baseTel map[string]any
	if c.mock != nil {
		c.nextIndicatorsAt = time.Now().Add(c.indicatorsInterval)
		baseTel = c.extractTelemetry()
		c.cachedTelemetry = baseTel
	} else if telRan {
		if indErr != nil {
			c.markError("indicators", indErr, "/indicators")
		} else {
			c.cachedIndicators = indRes
		}
		if stErr == nil {
			c.cachedStateData = stRes
		}
		c.indLastHttpOK = indErr == nil
		c.stLastHttpOK = stErr == nil
		if indErr == nil || stErr == nil {
			c.telLastHttpOK = true
		} else {
			c.telLastHttpOK = false
		}
		baseTel = c.buildTelemetry(c.cachedIndicators, c.cachedStateData)
		c.cachedTelemetry = baseTel
	} else if !now.Before(c.nextIndicatorsAt) {
		c.nextIndicatorsAt = time.Now().Add(c.indicatorsInterval)
		baseTel = c.extractTelemetry()
		c.cachedTelemetry = baseTel
	} else {
		baseTel = c.cachedTelemetry
	}
	// Always work on a per-frame shallow copy so c.cachedTelemetry and any previously
	// published c.state["telemetry"] map are never mutated in-place across frames.
	telemetry := cloneMapShallow(baseTel)

	cfg := c.routeStore.Load()
	matchKey := fmt.Sprintf("%s|%s|%.4f,%.4f,%.4f,%.4f", sig, infoKey, c.mapImgCrop[0], c.mapImgCrop[1], c.mapImgCrop[2], c.mapImgCrop[3])
	var mr store.MatchResult
	var tm *offlinedata.TerrainMatch
	if c.cachedMatchKey == matchKey && sig != "" {
		mr = c.cachedMatchRes
		tm = c.cachedTerrainMatch
	} else {
		matchImgBytes := CropImageBytes(c.cachedImgBytes, c.mapImgCrop)
		mr, tm = c.resolveMapAndTerrain(sig, matchImgBytes, mi, cfg)
		c.cachedMatchKey = matchKey
		c.cachedMatchRes = mr
		c.cachedTerrainMatch = tm
	}

	if !hudRan && !now.Before(c.nextHudMsgAt) {
		c.nextHudMsgAt = now.Add(500 * time.Millisecond)
		hudRes, hudPolled = c.fetchHudMsg()
	}

	matchedIDStr := ""
	if mr.MatchedID != nil {
		matchedIDStr = *mr.MatchedID
	}

	// Path B (Explicit mission end) & Path C (Custom lobby 8111 stale-cache freeze fallback)
	// when /map_info.json still returns stale valid=true in custom battle lobbies.
	indValid, _ := c.cachedIndicators["valid"].(bool)
	stValid, _ := c.cachedStateData["valid"].(bool)
	if c.mock == nil && c.indLastHttpOK && !indValid && c.stLastHttpOK && !stValid {
		c.pollMissionStatus(base, now)
		if c.cachedMissionHttpOK && (c.cachedMissionEmpty || c.cachedMissionStatus != "running") {
			explicitExitConfirmed = true
			explicitExitReason = "mission_ended"
		} else if c.mapObjLastHttpOK {
			if len(c.cachedRawObjects) == 0 {
				explicitExitConfirmed = true
				explicitExitReason = "lobby_map_obj_empty"
			} else {
				freezeSig := computeMapObjFreezeSignature(c.cachedRawObjects)
				if freezeSig != c.mapObjFrozenSig || c.mapObjFrozenSince.IsZero() {
					c.mapObjFrozenSig = freezeSig
					c.mapObjFrozenSince = now
				} else if now.Sub(c.mapObjFrozenSince) >= MapObjFrozenExitDuration {
					explicitExitConfirmed = true
					explicitExitReason = "lobby_cache_frozen"
				}
			}
		}
	} else {
		c.mapObjFrozenSig = ""
		c.mapObjFrozenSince = time.Time{}
		c.cachedMissionHttpOK = false
		c.cachedMissionEmpty = false
		c.cachedMissionStatus = ""
	}

	c.fsm.Step(LifecycleInput{
		Now:                   now,
		MapInfo:               mi,
		MapInfoValid:          true,
		MatchedMapID:          matchedIDStr,
		MapSignature:          sig,
		Objects:               objs,
		Indicators:            c.cachedIndicators,
		StateData:             c.cachedStateData,
		Telemetry:             telemetry,
		HudResp:               hudRes,
		HudPolled:             hudPolled,
		ConfiguredOwner:       c.cfg.PlayerName,
		ExplicitExitConfirmed: explicitExitConfirmed,
		ExplicitExitReason:    explicitExitReason,
		TelemetryError:        !c.telLastHttpOK,
	})

	if c.fsm.State == MatchStandby {
		c.setStandby()
		return false
	}

	// If FSM switched to a genuinely new MatchID mid-stream, refresh map image once
	if prevMatchID != "" && c.fsm.MatchID != "" && c.fsm.MatchID != prevMatchID {
		if c.flight != nil {
			c.flight.Reset()
		}
		if c.bombing != nil {
			c.bombing.Reset()
		}
		// [SLICE-3E: INTEL TRACKER]
		if resetObserver != nil {
			resetObserver()
		}
		c.mu.Lock()
		c.cachedImgBytes = nil
		c.cachedSignature = ""
		c.cachedMatchKey = ""
		c.mu.Unlock()
		c.nextImgRetryAt = time.Time{}
		c.airBounds = nil
		c.airImgSig = ""
		c.mapImgCrop = FullMapCrop
		sig = c.loadImage(gen, infoKey)
		c.mapImgVersion++
		c.lastViewSig = viewSig
		c.evaluateViewportCrop(curBounds, hasBounds, sig)
		mr, tm = c.resolveMapAndTerrain(sig, CropImageBytes(c.cachedImgBytes, c.mapImgCrop), mi, cfg)
		c.cachedMatchKey = fmt.Sprintf("%s|%s|%.4f,%.4f,%.4f,%.4f", sig, infoKey, c.mapImgCrop[0], c.mapImgCrop[1], c.mapImgCrop[2], c.mapImgCrop[3])
		c.cachedMatchRes = mr
		c.cachedTerrainMatch = tm
	}

	c.matchSeq = c.fsm.MatchSeq
	c.matchGen = gen
	if !c.fsm.StartedAt.IsZero() {
		ts := float64(c.fsm.StartedAt.UnixNano()) / 1e9
		c.matchStartedTs = &ts
	}

	if telemetry != nil {
		if pObj, _, _, _ := findPlayerObj(objs); pObj != nil {
			if pIcon, ok := pObj["icon"].(string); ok {
				telemetry["map_player_icon"] = pIcon
			}
		}
		if c.fsm.IsUAV {
			telemetry["is_uav"] = true
			telemetry["is_recon_uav"] = c.fsm.IsReconUAV
			telemetry["is_strike_ucav"] = c.fsm.IsStrikeUCAV
			telemetry["uav_kind"] = string(c.fsm.UAVKind)
		}
		var headingPtr, speedPtr *float64
		if h, ok := toFloat(telemetry["heading_deg"]); ok {
			headingPtr = &h
		}
		if s, ok := toFloat(telemetry["speed_kmh"]); ok {
			speedPtr = &s
		} else if tas, ok := toFloat(telemetry["tas_kmh"]); ok {
			speedPtr = &tas
		}
		nearestFriendlyAF := ComputeNearestFriendlyAirfield(objs, mi, headingPtr, speedPtr)
		enemyFixedAF, enemyHeliAF := ComputeEnemyAirfields(objs, mi, headingPtr, speedPtr)
		telemetry["nearest_airfield"] = nearestFriendlyAF
		telemetry["enemy_airfield_fixed"] = enemyFixedAF
		telemetry["enemy_airfield_heli"] = enemyHeliAF

		if c.flight != nil {
			var tCtx *FlightTerrainContext
			var acSpec *offlinedata.AircraftSpec
			if sp, ok := telemetry["aircraft_spec"].(*offlinedata.AircraftSpec); ok {
				acSpec = sp
			}
			var qFn func(worldX, worldZ float64) (float64, bool)
			if offlineStore != nil && offlineStore.HasActiveTerrain() {
				qFn = offlineStore.QueryElevation
			}
			var fCfg FlightConfig
			if flightCfgFn != nil {
				fCfg = flightCfgFn()
			}
			var qCanopyFn func(worldX, worldZ float64) (float64, bool)
			if !fCfg.PullupCanopyDisabled && offlineStore != nil && offlineStore.HasActiveCanopy() {
				qCanopyFn = offlineStore.QueryCanopyHeight
			}
			tCtx = &FlightTerrainContext{
				QueryElevation:          qFn,
				QueryCanopyHeight:       qCanopyFn,
				MapInfo:                 mi,
				Objects:                 objs,
				NearestFriendlyAirfield: nearestFriendlyAF,
				AircraftSpec:            acSpec,
				Config:                  fCfg,
			}
			c.flight.EnrichTelemetryWithContext(telemetry, c.cachedIndicators, c.cachedStateData, c.fsm.SubMode, c.fsm.MatchID, now, tCtx)
		}
	}

	c.danger.Step(now, c.fsm.MatchID, mi, objs, c.fsm.RecentAllyDeaths, c.fsm.DeathEvents, c.fsm.State != MatchActive)
	dangerSnap := c.danger.Snapshot(now)

	// [SLICE-3E: INTEL TRACKER]
	if frameObserver != nil {
		var dmgItems []HudMsgItem
		if hudPolled && hudRes != nil {
			dmgItems = hudRes.Damage
		}
		latestSelfModel := ""
		if n := len(c.fsm.DeathEvents); n > 0 {
			latestSelfModel = c.fsm.DeathEvents[n-1].Model
		}
		frameObserver(FrameObservation{
			Now:                  now,
			MatchID:              c.fsm.MatchID,
			InMatch:              true,
			MatchEnding:          c.fsm.State != MatchActive,
			MapInfo:              mi,
			Objects:              objs,
			HudDamage:            dmgItems,
			ConfiguredOwner:      c.cfg.PlayerName,
			SelfDeathCount:       c.fsm.SelfDeaths,
			LatestSelfDeathModel: latestSelfModel,
			HudKills:             c.fsm.HudKills,
		})
	}

	var matchedEntry map[string]any
	if mr.MatchedID != nil {
		if mapsRaw, ok := cfg["maps"].(map[string]any); ok {
			matchedEntry, _ = mapsRaw[*mr.MatchedID].(map[string]any)
		}
	}
	layout := store.DetectBattleLayout(mi, objs, matchedEntry)
	physHint := store.ExtractPhysicalHint(mi)

	telIsUAV := false
	if telemetry != nil {
		telIsUAV, _ = telemetry["is_uav"].(bool)
	}
	isUAVEffective := c.fsm.IsUAV || telIsUAV

	var airEnvelope any
	if airEnvelopeFn != nil && c.fsm.SubMode == SubModeAir && !isUAVEffective && telemetry != nil {
		veh, _ := telemetry["vehicle_type"].(string)
		ias, _ := toFloat(telemetry["ias_kmh"])
		tas, _ := toFloat(telemetry["tas_kmh"])
		mach, _ := toFloat(telemetry["mach"])
		altM, _ := toFloat(telemetry["altitude_m"])
		airEnvelope = airEnvelopeFn(veh, ias, tas, mach, altM)
	}
	var bombingGuidance *BombingGuidance
	if !isUAVEffective {
		bombingGuidance = computeBombingGuidanceWithDeps(
			telemetry, mi, objs,
			c.fsm.SubMode, c.fsm.IsUAV, c.fsm.MatchID,
			bombingCfgFn, offlineStore, c.bombing,
		)
	}
	var activeBombs []ActiveBombDrop
	if c.bombing != nil && c.fsm.SubMode == SubModeAir && !isUAVEffective {
		activeBombs = c.bombing.ActiveDropsSnapshot(now)
	}

	telValid := false
	if telemetry != nil {
		telValid, _ = telemetry["valid"].(bool)
	}

	c.mu.Lock()
	c.state = map[string]any{
		"status":          "active",
		"in_match":        true,
		"overlay_standby": c.fsm.OverlayHidden,
		"mock_mode":       c.mockMode,
		"game_offline":   c.hostOffline,
		"map_generation": gen,
		"map_signature":  sig,
		"map_info":       mi,
		"physical_hint":  physHint,
		"matched_map_id": mr.MatchedID,
		"match_type":     mr.MatchType,
		"candidates":     mr.Candidates,
		"objects":        objs,
		"telemetry":      telemetry,
		"timestamp":      float64(now.UnixNano()) / 1e9,
		"freshness":      c.freshness(),
		"match":          c.matchInfo(),
		"source_host":    c.currentBaseURL(),
		"source_alert":   c.sourceAlert(),
		"lifecycle":      c.fsm.Snapshot(now),
		"hud_events": map[string]any{
			"recent_ally_deaths": c.fsm.RecentAllyDeaths,
			"hud_kills":          c.fsm.HudKills,
			"hud_result":         c.fsm.HudResult,
		},
		"matched_layout":     layout,
		"proxy_check":        c.GetProxyCheck(),
		"map_view_signature": viewSig,
		"map_img_version":    c.mapImgVersion,
		"map_img_crop":       []float64{c.mapImgCrop[0], c.mapImgCrop[1], c.mapImgCrop[2], c.mapImgCrop[3]},
		"is_ground_scale":    IsGroundScale(mi),
		"tactical_danger":    dangerSnap,
		"air_envelope":       airEnvelope,
		"bombing_guidance":   bombingGuidance,
		"active_bombs":       activeBombs,
		"terrain_map":        tm,
	}
	c.updateLiveSnapLocked(true, true, c.fsm.State, c.fsm.SubMode, c.fsm.IsUAV, telValid, c.fsm.MatchID)
	c.publishStateLocked()
	c.mu.Unlock()
	return true
}

func (c *Client) pollLoop() {
	for {
		start := time.Now()
		active := c.pollOnce()
		wait := 500 * time.Millisecond
		if active {
			wait = c.pollInterval
		}
		elapsed := time.Since(start)
		if remaining := wait - elapsed; remaining > 0 {
			select {
			case <-c.stopCh:
				return
			case <-time.After(remaining):
			}
		} else {
			select {
			case <-c.stopCh:
				return
			default:
			}
		}
	}
}
