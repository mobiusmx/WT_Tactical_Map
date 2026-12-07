package uistate

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// UIState holds the cross-device shared tactical panel state (PC web, desktop overlay, mobile).
// Device-local view parameters (window bounds, opacity, minimap size/offset, compass FOV/Y,
// floating button position, hotkeys, sidebar collapse, zoom/pan, theme) are strictly excluded.
type UIState struct {
	Version              int64                      `json:"version"`
	UpdatedAtMs          int64                      `json:"updated_at_ms"`
	UpdatedBy            string                     `json:"updated_by,omitempty"`
	StrategyTier         string                     `json:"strategy_tier"`
	ActiveMapID          string                     `json:"active_map_id"`
	ManualMapOverride    bool                       `json:"manual_map_override"`
	LayerVisibility      map[string]map[string]bool `json:"layer_visibility"`
	AirMode              string                     `json:"air_mode"`
	ShowAllies           bool                       `json:"show_allies"`
	ShowEnemies          bool                       `json:"show_enemies"`
	ShowCaps             bool                       `json:"show_caps"`
	ShowSpawns           bool                       `json:"show_spawns"`
	ShowTrail            bool                       `json:"show_trail"`
	ShowFrontline        bool                       `json:"show_frontline"`
	AllyLossAlert        bool                       `json:"ally_loss_alert"`
	AllyLossSound        bool                       `json:"ally_loss_sound"`
	AllyAlertRadiusM     int                        `json:"ally_alert_radius_m"`
	WreckDangerRadiusM   int                        `json:"wreck_danger_radius_m"`
	DangerZoneMode       string                     `json:"danger_zone_mode"`
	FollowPlayer         bool                       `json:"follow_player"`
	HeadingUp            bool                       `json:"heading_up"`
	AchievementEnabled   bool                       `json:"achievement_enabled"`
	AchievementSound     bool                       `json:"achievement_sound"`
	AchievementPosition  string                     `json:"achievement_position"`
	CompassEnabled       bool                       `json:"compass_enabled"`
	CompassHideOnStandby bool                       `json:"compass_hide_on_standby"`
	MinimapEnabled       bool                       `json:"minimap_enabled"`
	MinimapHideOnStandby bool                       `json:"minimap_hide_on_standby"`
	AudioMasterVolume    int                        `json:"audio_master_volume"`
	AudioMuted           bool                       `json:"audio_muted"`
	DangerZoneSound      bool                       `json:"danger_zone_sound"`
	FlightAlertSound     bool                       `json:"flight_alert_sound"`
	VoiceAlertEnabled    bool                       `json:"voice_alert_enabled"`
	AudioOutputMode      string                     `json:"audio_output_mode"`
	ShowAirEnvelopes       bool              `json:"show_air_envelopes"`
	ShowNotchGuides        bool              `json:"show_notch_guides"`
	AirSelectedPresets     map[string]string `json:"air_selected_presets"`
	AirEnvelopeMode        string            `json:"air_envelope_mode"`
	AirThreatMissileID     string            `json:"air_threat_missile_id"`
	ShowAirThreatBand      bool              `json:"show_air_threat_band"`
	AirThreatBandWidthPct  int               `json:"air_threat_band_width_pct"`
	AirThreatBandOffsetPct int               `json:"air_threat_band_offset_pct"`
	ShowCasCorridors       bool              `json:"show_cas_corridors"`
	BombingGuideEnabled        bool                `json:"bombing_guide_enabled"`
	BombingSelectedBombID      string              `json:"bombing_selected_bomb_id"`
	BombingBombByVehicle       map[string]string   `json:"bombing_bomb_by_vehicle"`
	BombingBombsByVehicle      map[string][]string `json:"bombing_bombs_by_vehicle"`
	BombingManualTargetX       *float64            `json:"bombing_manual_target_x"`
	BombingManualTargetY       *float64          `json:"bombing_manual_target_y"`
	BombingAudioEnabled        bool              `json:"bombing_audio_enabled"`
	BombingReleaseDelaySec     float64           `json:"bombing_release_delay_sec"`
	BombingReleaseLeadMs       int               `json:"bombing_release_lead_ms"`
	BombingFollowInGameMarker  bool              `json:"bombing_follow_ingame_marker"`
	PullupAlertMode            string            `json:"pullup_alert_mode"`
	PullupMarginSec            float64           `json:"pullup_margin_sec"`
	FlightPhysicsMode          string            `json:"flight_physics_mode"`
	StructuralWarnEnabled      bool              `json:"structural_warn_enabled"`
	PullupCanopyEnabled        bool              `json:"pullup_canopy_enabled"`
	BombingFuzeDelaySec        float64           `json:"bombing_fuze_delay_sec"`
	BombingReleaseKey          string            `json:"bombing_release_key"`
	BombingSeriesKey           string            `json:"bombing_series_key"`
	GroundCompassMode          string            `json:"ground_compass_mode"`
	ShowGroundRangeRings       bool              `json:"show_ground_range_rings"`
	GroundRangeRing1M     int     `json:"ground_range_ring_1_m"`
	GroundRangeRing2M     int     `json:"ground_range_ring_2_m"`
	GroundRangeRing3M     int     `json:"ground_range_ring_3_m"`
	GroundRangeRing1Color string  `json:"ground_range_ring_1_color"`
	GroundRangeRing2Color string  `json:"ground_range_ring_2_color"`
	GroundRangeRing3Color string  `json:"ground_range_ring_3_color"`
	GroundRangeRingAlpha  float64 `json:"ground_range_ring_alpha"`
	// [SLICE-3E: INTEL TRACKER]
	IntelTrackerEnabled bool `json:"intel_tracker_enabled"`
	CasAutoHideMinimap  bool `json:"cas_auto_hide_minimap"`
}

func DefaultUIState() UIState {
	return UIState{
		Version:              1,
		UpdatedAtMs:          0,
		StrategyTier:         "off",
		ActiveMapID:          "",
		ManualMapOverride:    false,
		LayerVisibility:      make(map[string]map[string]bool),
		AirMode:              "auto",
		ShowAllies:           true,
		ShowEnemies:          true,
		ShowCaps:             true,
		ShowSpawns:           true,
		ShowTrail:            true,
		ShowFrontline:        true,
		AllyLossAlert:        true,
		AllyLossSound:        true,
		AllyAlertRadiusM:     100,
		WreckDangerRadiusM:   90,
		DangerZoneMode:       "intersect",
		FollowPlayer:         false,
		HeadingUp:            false,
		AchievementEnabled:   true,
		AchievementSound:     true,
		AchievementPosition:  "top-center",
		CompassEnabled:       true,
		CompassHideOnStandby: false,
		MinimapEnabled:       true,
		MinimapHideOnStandby: false,
		AudioMasterVolume:    75,
		AudioMuted:           false,
		DangerZoneSound:      true,
		FlightAlertSound:     true,
		VoiceAlertEnabled:    false,
		AudioOutputMode:      "auto_single",
		ShowAirEnvelopes:       true,
		ShowNotchGuides:        true,
		AirSelectedPresets:     make(map[string]string),
		AirEnvelopeMode:        "own",
		AirThreatMissileID:     "",
		ShowAirThreatBand:      true,
		AirThreatBandWidthPct:  12,
		AirThreatBandOffsetPct: 0,
		ShowCasCorridors:       true,
		BombingGuideEnabled:       false,
		BombingSelectedBombID:     "",
		BombingBombByVehicle:      make(map[string]string),
		BombingBombsByVehicle:     make(map[string][]string),
		BombingManualTargetX:      nil,
		BombingManualTargetY:      nil,
		BombingAudioEnabled:       true,
		BombingReleaseDelaySec:    0.0,
		BombingReleaseLeadMs:      280,
		BombingFollowInGameMarker: true,
		PullupAlertMode:           "combat",
		PullupMarginSec:           1.1,
		FlightPhysicsMode:         "auto",
		StructuralWarnEnabled:     true,
		PullupCanopyEnabled:       true,
		BombingFuzeDelaySec:       0.0,
		BombingReleaseKey:         "Space",
		BombingSeriesKey:          "",
		GroundCompassMode:         "tape",
		ShowGroundRangeRings:      true,
		GroundRangeRing1M:     300,
		GroundRangeRing2M:     600,
		GroundRangeRing3M:     1000,
		GroundRangeRing1Color: "#38bdf8",
		GroundRangeRing2Color: "#e2e8f0",
		GroundRangeRing3Color: "#fbbf24",
		GroundRangeRingAlpha:  0.75,
		// [SLICE-3E: INTEL TRACKER]
		IntelTrackerEnabled: true,
		CasAutoHideMinimap:  true,
	}
}

func cloneLayerVisibility(src map[string]map[string]bool) map[string]map[string]bool {
	out := make(map[string]map[string]bool, len(src))
	for mapID, layers := range src {
		if layers == nil {
			continue
		}
		inner := make(map[string]bool, len(layers))
		for layerID, vis := range layers {
			inner[layerID] = vis
		}
		out[mapID] = inner
	}
	return out
}

func cloneUIState(st UIState) UIState {
	st.LayerVisibility = cloneLayerVisibility(st.LayerVisibility)
	if st.AirSelectedPresets != nil {
		cp := make(map[string]string, len(st.AirSelectedPresets))
		for k, v := range st.AirSelectedPresets {
			cp[k] = v
		}
		st.AirSelectedPresets = cp
	} else {
		st.AirSelectedPresets = make(map[string]string)
	}
	if st.BombingBombByVehicle != nil {
		cp := make(map[string]string, len(st.BombingBombByVehicle))
		for k, v := range st.BombingBombByVehicle {
			cp[k] = v
		}
		st.BombingBombByVehicle = cp
	} else {
		st.BombingBombByVehicle = make(map[string]string)
	}
	if st.BombingBombsByVehicle != nil {
		cp := make(map[string][]string, len(st.BombingBombsByVehicle))
		for k, list := range st.BombingBombsByVehicle {
			cp[k] = append([]string(nil), list...)
		}
		st.BombingBombsByVehicle = cp
	} else {
		st.BombingBombsByVehicle = make(map[string][]string)
	}
	if st.BombingManualTargetX != nil {
		v := *st.BombingManualTargetX
		st.BombingManualTargetX = &v
	}
	if st.BombingManualTargetY != nil {
		v := *st.BombingManualTargetY
		st.BombingManualTargetY = &v
	}
	return st
}

func normalizeVehicleKey(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	prevUnderscore := false
	for _, r := range s {
		switch r {
		case '-', ' ', '/', '\\', '[', ']', '(', ')', '.':
			if !prevUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				prevUnderscore = true
			}
		case '_':
			if !prevUnderscore && b.Len() > 0 {
				b.WriteByte('_')
				prevUnderscore = true
			}
		default:
			b.WriteRune(r)
			prevUnderscore = false
		}
	}
	return strings.Trim(b.String(), "_")
}

func clampGroundRangeRingM(v int) int {
	if v < 0 {
		return 0
	}
	if v > 4000 {
		return 4000
	}
	return v
}

func isValidHexColor(raw string) (string, bool) {
	s := strings.TrimSpace(strings.ToLower(raw))
	if !strings.HasPrefix(s, "#") {
		return "", false
	}
	hexPart := s[1:]
	if len(hexPart) != 3 && len(hexPart) != 6 {
		return "", false
	}
	for i := 0; i < len(hexPart); i++ {
		c := hexPart[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return "", false
		}
	}
	if len(hexPart) == 3 {
		return "#" + string([]byte{hexPart[0], hexPart[0], hexPart[1], hexPart[1], hexPart[2], hexPart[2]}), true
	}
	return "#" + hexPart, true
}

func normalizeHexColor(raw, fallback string) string {
	if norm, ok := isValidHexColor(raw); ok {
		return norm
	}
	return fallback
}

func clampGroundRangeRingAlpha(v float64) float64 {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return 0.75
	}
	if v < 0.15 {
		v = 0.15
	} else if v > 1.0 {
		v = 1.0
	}
	return math.Round(v*100) / 100
}

func normalizeUIState(st *UIState) {
	if st.Version < 1 {
		st.Version = 1
	}
	switch strings.TrimSpace(strings.ToLower(st.StrategyTier)) {
	case "conservative", "balanced", "aggressive":
		st.StrategyTier = strings.TrimSpace(strings.ToLower(st.StrategyTier))
	default:
		st.StrategyTier = "off"
	}
	st.ActiveMapID = strings.TrimSpace(st.ActiveMapID)
	if st.ActiveMapID == "" {
		st.ManualMapOverride = false
	}
	if st.LayerVisibility == nil {
		st.LayerVisibility = make(map[string]map[string]bool)
	}
	switch strings.TrimSpace(strings.ToLower(st.AirMode)) {
	case "on", "off":
		st.AirMode = strings.TrimSpace(strings.ToLower(st.AirMode))
	default:
		st.AirMode = "auto"
	}
	if st.AllyAlertRadiusM == 0 {
		st.AllyAlertRadiusM = 100
	} else if st.AllyAlertRadiusM < 40 {
		st.AllyAlertRadiusM = 40
	} else if st.AllyAlertRadiusM > 300 {
		st.AllyAlertRadiusM = 300
	}
	if st.WreckDangerRadiusM == 0 {
		st.WreckDangerRadiusM = 90
	} else if st.WreckDangerRadiusM < 40 {
		st.WreckDangerRadiusM = 40
	} else if st.WreckDangerRadiusM > 200 {
		st.WreckDangerRadiusM = 200
	}
	switch strings.TrimSpace(strings.ToLower(st.DangerZoneMode)) {
	case "circle":
		st.DangerZoneMode = "circle"
	default:
		st.DangerZoneMode = "intersect"
	}
	if !st.FollowPlayer && st.HeadingUp {
		st.HeadingUp = false
	}
	switch strings.TrimSpace(strings.ToLower(st.AchievementPosition)) {
	case "top-right":
		st.AchievementPosition = "top-right"
	default:
		st.AchievementPosition = "top-center"
	}
	if st.AudioMasterVolume < 0 {
		st.AudioMasterVolume = 0
	} else if st.AudioMasterVolume > 100 {
		st.AudioMasterVolume = 100
	}
	switch strings.TrimSpace(strings.ToLower(st.AudioOutputMode)) {
	case "all":
		st.AudioOutputMode = "all"
	default:
		st.AudioOutputMode = "auto_single"
	}
	if st.AirSelectedPresets == nil {
		st.AirSelectedPresets = make(map[string]string)
	}
	switch strings.TrimSpace(strings.ToLower(st.AirEnvelopeMode)) {
	case "threat":
		st.AirEnvelopeMode = "threat"
	default:
		st.AirEnvelopeMode = "own"
	}
	st.AirThreatMissileID = strings.TrimSpace(strings.ToLower(st.AirThreatMissileID))
	if st.AirThreatMissileID == "" {
		st.AirThreatMissileID = ""
	}
	if st.AirThreatBandWidthPct == 0 {
		st.AirThreatBandWidthPct = 12
	} else if st.AirThreatBandWidthPct < 4 {
		st.AirThreatBandWidthPct = 4
	} else if st.AirThreatBandWidthPct > 30 {
		st.AirThreatBandWidthPct = 30
	}
	if st.AirThreatBandOffsetPct < -30 {
		st.AirThreatBandOffsetPct = -30
	} else if st.AirThreatBandOffsetPct > 30 {
		st.AirThreatBandOffsetPct = 30
	}
	st.BombingSelectedBombID = strings.TrimSpace(strings.ToLower(st.BombingSelectedBombID))
	if st.BombingBombByVehicle == nil {
		st.BombingBombByVehicle = make(map[string]string)
	} else {
		normBombs := make(map[string]string, len(st.BombingBombByVehicle))
		for rawK, rawV := range st.BombingBombByVehicle {
			nk := normalizeVehicleKey(rawK)
			nv := strings.TrimSpace(strings.ToLower(rawV))
			if nk != "" && nv != "" {
				normBombs[nk] = nv
			}
		}
		st.BombingBombByVehicle = normBombs
	}
	if st.BombingManualTargetX == nil || st.BombingManualTargetY == nil ||
		math.IsNaN(*st.BombingManualTargetX) || math.IsInf(*st.BombingManualTargetX, 0) ||
		math.IsNaN(*st.BombingManualTargetY) || math.IsInf(*st.BombingManualTargetY, 0) {
		st.BombingManualTargetX = nil
		st.BombingManualTargetY = nil
	} else {
		cx := *st.BombingManualTargetX
		cy := *st.BombingManualTargetY
		if cx < 0 {
			cx = 0
		} else if cx > 1 {
			cx = 1
		}
		if cy < 0 {
			cy = 0
		} else if cy > 1 {
			cy = 1
		}
		st.BombingManualTargetX = &cx
		st.BombingManualTargetY = &cy
	}
	if math.IsNaN(st.BombingReleaseDelaySec) || math.IsInf(st.BombingReleaseDelaySec, 0) {
		st.BombingReleaseDelaySec = 0.0
	} else if st.BombingReleaseDelaySec < -0.2 {
		st.BombingReleaseDelaySec = -0.2
	} else if st.BombingReleaseDelaySec > 1.0 {
		st.BombingReleaseDelaySec = 1.0
	}
	st.BombingReleaseDelaySec = math.Round(st.BombingReleaseDelaySec*100) / 100

	if st.BombingBombsByVehicle == nil {
		st.BombingBombsByVehicle = make(map[string][]string)
	} else {
		cleanedBombs := make(map[string][]string, len(st.BombingBombsByVehicle))
		for rawK, list := range st.BombingBombsByVehicle {
			vk := normalizeVehicleKey(rawK)
			if vk == "" {
				continue
			}
			var clean []string
			seen := make(map[string]bool, len(list))
			for _, rawB := range list {
				bid := strings.TrimSpace(strings.ToLower(rawB))
				if bid != "" && !seen[bid] {
					seen[bid] = true
					clean = append(clean, bid)
					if len(clean) >= 12 {
						break
					}
				}
			}
			if len(clean) > 0 {
				cleanedBombs[vk] = clean
			}
		}
		st.BombingBombsByVehicle = cleanedBombs
	}

	if st.BombingReleaseLeadMs < 0 {
		st.BombingReleaseLeadMs = 0
	} else if st.BombingReleaseLeadMs > 800 {
		st.BombingReleaseLeadMs = 800
	}
	st.BombingReleaseLeadMs = int(math.Round(float64(st.BombingReleaseLeadMs)/10.0)) * 10

	switch strings.TrimSpace(strings.ToLower(st.PullupAlertMode)) {
	case "cruise", "visual_only":
		st.PullupAlertMode = strings.TrimSpace(strings.ToLower(st.PullupAlertMode))
	default:
		st.PullupAlertMode = "combat"
	}
	if math.IsNaN(st.PullupMarginSec) || math.IsInf(st.PullupMarginSec, 0) {
		if st.PullupAlertMode == "cruise" {
			st.PullupMarginSec = 2.7
		} else {
			st.PullupMarginSec = 1.1
		}
	} else if st.PullupMarginSec < -0.3 {
		st.PullupMarginSec = -0.3
	} else if st.PullupMarginSec > 3.0 {
		st.PullupMarginSec = 3.0
	}
	st.PullupMarginSec = math.Round(st.PullupMarginSec*10) / 10

	switch strings.TrimSpace(strings.ToLower(st.FlightPhysicsMode)) {
	case "rb", "ab":
		st.FlightPhysicsMode = strings.TrimSpace(strings.ToLower(st.FlightPhysicsMode))
	default:
		st.FlightPhysicsMode = "auto"
	}
	if math.IsNaN(st.BombingFuzeDelaySec) || math.IsInf(st.BombingFuzeDelaySec, 0) || st.BombingFuzeDelaySec < 0 {
		st.BombingFuzeDelaySec = 0
	} else if st.BombingFuzeDelaySec > 10.0 {
		st.BombingFuzeDelaySec = 10.0
	}
	st.BombingFuzeDelaySec = math.Round(st.BombingFuzeDelaySec*10) / 10
	st.BombingReleaseKey = strings.TrimSpace(st.BombingReleaseKey)
	if st.BombingReleaseKey == "" {
		st.BombingReleaseKey = "Space"
	}
	st.BombingSeriesKey = strings.TrimSpace(st.BombingSeriesKey)

	switch strings.TrimSpace(strings.ToLower(st.GroundCompassMode)) {
	case "compact_abs":
		st.GroundCompassMode = "compact_abs"
	default:
		st.GroundCompassMode = "tape"
	}
	st.GroundRangeRing1M = clampGroundRangeRingM(st.GroundRangeRing1M)
	st.GroundRangeRing2M = clampGroundRangeRingM(st.GroundRangeRing2M)
	st.GroundRangeRing3M = clampGroundRangeRingM(st.GroundRangeRing3M)
	st.GroundRangeRing1Color = normalizeHexColor(st.GroundRangeRing1Color, "#38bdf8")
	st.GroundRangeRing2Color = normalizeHexColor(st.GroundRangeRing2Color, "#e2e8f0")
	st.GroundRangeRing3Color = normalizeHexColor(st.GroundRangeRing3Color, "#fbbf24")
	if math.IsNaN(st.GroundRangeRingAlpha) || math.IsInf(st.GroundRangeRingAlpha, 0) || st.GroundRangeRingAlpha == 0 {
		st.GroundRangeRingAlpha = 0.75
	} else {
		st.GroundRangeRingAlpha = clampGroundRangeRingAlpha(st.GroundRangeRingAlpha)
	}
}

type Store struct {
	mu       sync.RWMutex
	filePath string
	state    UIState
	rawJSON  []byte

	subMu  sync.Mutex
	nextID uint64
	subs   map[uint64]chan []byte
}

func NewStore(routesDir string, defaults UIState) *Store {
	normalizeUIState(&defaults)
	s := &Store{
		filePath: filepath.Join(routesDir, "ui_state.json"),
		state:    cloneUIState(defaults),
		subs:     make(map[uint64]chan []byte),
	}
	s.loadFromDisk()
	raw, _ := json.Marshal(s.state)
	s.rawJSON = raw
	return s
}

func (s *Store) loadFromDisk() {
	raw, err := os.ReadFile(s.filePath)
	if err != nil || len(raw) == 0 {
		return
	}
	loaded := cloneUIState(s.state)
	if err := json.Unmarshal(raw, &loaded); err != nil {
		return
	}
	normalizeUIState(&loaded)
	s.state = cloneUIState(loaded)
}

func (s *Store) saveLocked() error {
	dir := filepath.Dir(s.filePath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	pretty, err := json.MarshalIndent(s.state, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.filePath + ".tmp"
	if err := os.WriteFile(tmp, pretty, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, s.filePath)
}

func (s *Store) Snapshot() UIState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneUIState(s.state)
}

func (s *Store) SnapshotJSON() []byte {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]byte, len(s.rawJSON))
	copy(out, s.rawJSON)
	return out
}

func (s *Store) Subscribe() (uint64, <-chan []byte, []byte, func()) {
	ch := make(chan []byte, 8)
	s.subMu.Lock()
	s.nextID++
	id := s.nextID
	s.subs[id] = ch
	s.subMu.Unlock()

	latest := s.SnapshotJSON()
	cancel := func() {
		s.subMu.Lock()
		if c, ok := s.subs[id]; ok {
			delete(s.subs, id)
			close(c)
		}
		s.subMu.Unlock()
	}
	return id, ch, latest, cancel
}

func (s *Store) broadcast(raw []byte) {
	if len(raw) == 0 {
		return
	}
	s.subMu.Lock()
	defer s.subMu.Unlock()
	for _, ch := range s.subs {
		cp := make([]byte, len(raw))
		copy(cp, raw)
		select {
		case ch <- cp:
		default:
			// Drop stale frame so slow SSE subscriber always gets latest state
			select {
			case <-ch:
			default:
			}
			select {
			case ch <- cp:
			default:
			}
		}
	}
}

func asBool(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

func asInt(v any) (int, bool) {
	switch n := v.(type) {
	case float64:
		return int(n), true
	case int:
		return n, true
	case int64:
		return int(n), true
	default:
		return 0, false
	}
}

func asString(v any) (string, bool) {
	str, ok := v.(string)
	return str, ok
}

func asFloat(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, !math.IsNaN(n) && !math.IsInf(n, 0)
	case float32:
		f := float64(n)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	default:
		return 0, false
	}
}

// Patch applies whitelisted partial updates to the shared UIState.
// Device-local or unknown keys are silently ignored.
func (s *Store) Patch(patch map[string]any, clientID string) (UIState, bool, error) {
	if len(patch) == 0 {
		return s.Snapshot(), false, nil
	}

	s.mu.Lock()
	next := cloneUIState(s.state)
	changed := false

	if v, ok := patch["strategy_tier"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			switch cand {
			case "off", "conservative", "balanced", "aggressive":
				if next.StrategyTier != cand {
					next.StrategyTier = cand
					changed = true
				}
			}
		}
	}

	if v, ok := patch["active_map_id"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(str)
			if next.ActiveMapID != cand {
				next.ActiveMapID = cand
				changed = true
			}
		}
	}

	if v, ok := patch["manual_map_override"]; ok {
		if b, ok := asBool(v); ok {
			if next.ManualMapOverride != b {
				next.ManualMapOverride = b
				changed = true
			}
		}
	}

	if v, ok := patch["layer_visibility"]; ok {
		if rawMaps, ok := v.(map[string]any); ok {
			for mapID, rawLayers := range rawMaps {
				mapID = strings.TrimSpace(mapID)
				if mapID == "" {
					continue
				}
				layerMap, ok := rawLayers.(map[string]any)
				if !ok {
					continue
				}
				dst := next.LayerVisibility[mapID]
				for layerID, rawVis := range layerMap {
					layerID = strings.TrimSpace(layerID)
					if layerID == "" {
						continue
					}
					b, ok := asBool(rawVis)
					if !ok {
						continue
					}
					if dst == nil {
						dst = make(map[string]bool)
						next.LayerVisibility[mapID] = dst
					}
					if prev, exists := dst[layerID]; !exists || prev != b {
						dst[layerID] = b
						changed = true
					}
				}
			}
		}
	}

	if v, ok := patch["air_mode"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			switch cand {
			case "auto", "on", "off":
				if next.AirMode != cand {
					next.AirMode = cand
					changed = true
				}
			}
		}
	}

	applyBool := func(key string, dst *bool) {
		if v, ok := patch[key]; ok {
			if b, ok := asBool(v); ok && *dst != b {
				*dst = b
				changed = true
			}
		}
	}

	applyBool("show_allies", &next.ShowAllies)
	applyBool("show_enemies", &next.ShowEnemies)
	applyBool("show_caps", &next.ShowCaps)
	applyBool("show_spawns", &next.ShowSpawns)
	applyBool("show_trail", &next.ShowTrail)
	applyBool("show_frontline", &next.ShowFrontline)
	applyBool("ally_loss_alert", &next.AllyLossAlert)
	applyBool("ally_loss_sound", &next.AllyLossSound)
	applyBool("achievement_enabled", &next.AchievementEnabled)
	applyBool("achievement_sound", &next.AchievementSound)
	applyBool("compass_enabled", &next.CompassEnabled)
	applyBool("compass_hide_on_standby", &next.CompassHideOnStandby)
	applyBool("minimap_enabled", &next.MinimapEnabled)
	applyBool("minimap_hide_on_standby", &next.MinimapHideOnStandby)
	applyBool("audio_muted", &next.AudioMuted)
	applyBool("danger_zone_sound", &next.DangerZoneSound)
	applyBool("flight_alert_sound", &next.FlightAlertSound)
	applyBool("voice_alert_enabled", &next.VoiceAlertEnabled)
	applyBool("show_air_envelopes", &next.ShowAirEnvelopes)
	applyBool("show_notch_guides", &next.ShowNotchGuides)
	applyBool("show_air_threat_band", &next.ShowAirThreatBand)
	applyBool("show_cas_corridors", &next.ShowCasCorridors)
	applyBool("bombing_guide_enabled", &next.BombingGuideEnabled)
	applyBool("bombing_audio_enabled", &next.BombingAudioEnabled)
	applyBool("bombing_follow_ingame_marker", &next.BombingFollowInGameMarker)
	applyBool("structural_warn_enabled", &next.StructuralWarnEnabled)
	applyBool("pullup_canopy_enabled", &next.PullupCanopyEnabled)
	applyBool("show_ground_range_rings", &next.ShowGroundRangeRings)
	// [SLICE-3E: INTEL TRACKER]
	applyBool("intel_tracker_enabled", &next.IntelTrackerEnabled)
	applyBool("cas_auto_hide_minimap", &next.CasAutoHideMinimap)

	applyGroundRangeRing := func(key string, dst *int) {
		if v, ok := patch[key]; ok {
			if f, ok := asFloat(v); ok {
				n := clampGroundRangeRingM(int(math.Round(f)))
				if *dst != n {
					*dst = n
					changed = true
				}
			}
		}
	}
	applyGroundRangeRing("ground_range_ring_1_m", &next.GroundRangeRing1M)
	applyGroundRangeRing("ground_range_ring_2_m", &next.GroundRangeRing2M)
	applyGroundRangeRing("ground_range_ring_3_m", &next.GroundRangeRing3M)

	applyGroundRangeRingColor := func(key string, dst *string) {
		if v, ok := patch[key]; ok {
			if str, okS := asString(v); okS {
				if norm, valid := isValidHexColor(str); valid && *dst != norm {
					*dst = norm
					changed = true
				}
			}
		}
	}
	applyGroundRangeRingColor("ground_range_ring_1_color", &next.GroundRangeRing1Color)
	applyGroundRangeRingColor("ground_range_ring_2_color", &next.GroundRangeRing2Color)
	applyGroundRangeRingColor("ground_range_ring_3_color", &next.GroundRangeRing3Color)

	if v, ok := patch["ground_range_ring_alpha"]; ok {
		if f, okF := asFloat(v); okF {
			clamped := clampGroundRangeRingAlpha(f)
			if math.Abs(next.GroundRangeRingAlpha-clamped) > 1e-6 {
				next.GroundRangeRingAlpha = clamped
				changed = true
			}
		}
	}

	if v, ok := patch["bombing_release_delay_sec"]; ok {
		if f, ok := asFloat(v); ok {
			if f < -0.2 {
				f = -0.2
			} else if f > 1.0 {
				f = 1.0
			}
			f = math.Round(f*100) / 100
			if math.Abs(next.BombingReleaseDelaySec-f) > 1e-6 {
				next.BombingReleaseDelaySec = f
				changed = true
			}
		}
	}

	if v, ok := patch["bombing_release_lead_ms"]; ok {
		if f, ok := asFloat(v); ok {
			if f < 0 {
				f = 0
			} else if f > 800 {
				f = 800
			}
			n := int(math.Round(f/10.0)) * 10
			if next.BombingReleaseLeadMs != n {
				next.BombingReleaseLeadMs = n
				changed = true
			}
		}
	}

	if v, ok := patch["bombing_fuze_delay_sec"]; ok {
		if f, ok := asFloat(v); ok {
			if f < 0 {
				f = 0
			} else if f > 10.0 {
				f = 10.0
			}
			f = math.Round(f*10) / 10
			if math.Abs(next.BombingFuzeDelaySec-f) > 1e-6 {
				next.BombingFuzeDelaySec = f
				changed = true
			}
		}
	}

	if v, ok := patch["bombing_release_key"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(str)
			if cand == "" {
				cand = "Space"
			}
			if next.BombingReleaseKey != cand {
				next.BombingReleaseKey = cand
				changed = true
			}
		}
	}

	if v, ok := patch["bombing_series_key"]; ok {
		if v == nil {
			if next.BombingSeriesKey != "" {
				next.BombingSeriesKey = ""
				changed = true
			}
		} else if str, ok := asString(v); ok {
			cand := strings.TrimSpace(str)
			if next.BombingSeriesKey != cand {
				next.BombingSeriesKey = cand
				changed = true
			}
		}
	}

	if v, ok := patch["flight_physics_mode"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			if cand == "auto" || cand == "rb" || cand == "ab" {
				if next.FlightPhysicsMode != cand {
					next.FlightPhysicsMode = cand
					changed = true
				}
			}
		}
	}

	if v, ok := patch["pullup_alert_mode"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			switch cand {
			case "combat", "cruise", "visual_only":
				if next.PullupAlertMode != cand {
					next.PullupAlertMode = cand
					changed = true
				}
			}
		}
	}

	if v, ok := patch["pullup_margin_sec"]; ok {
		if f, ok := asFloat(v); ok {
			if f < -0.3 {
				f = -0.3
			} else if f > 3.0 {
				f = 3.0
			}
			f = math.Round(f*10) / 10
			if math.Abs(next.PullupMarginSec-f) > 1e-6 {
				next.PullupMarginSec = f
				changed = true
			}
		}
	}

	if v, ok := patch["ground_compass_mode"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			if cand == "tape" || cand == "compact_abs" {
				if next.GroundCompassMode != cand {
					next.GroundCompassMode = cand
					changed = true
				}
			}
		}
	}

	if v, ok := patch["bombing_selected_bomb_id"]; ok {
		if v == nil {
			if next.BombingSelectedBombID != "" {
				next.BombingSelectedBombID = ""
				changed = true
			}
		} else if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			if next.BombingSelectedBombID != cand {
				next.BombingSelectedBombID = cand
				changed = true
			}
		}
	}

	if v, ok := patch["bombing_bomb_by_vehicle"]; ok {
		if rawMap, ok := v.(map[string]any); ok {
			if next.BombingBombByVehicle == nil {
				next.BombingBombByVehicle = make(map[string]string)
			}
			for rawK, rawBid := range rawMap {
				vk := normalizeVehicleKey(rawK)
				if vk == "" {
					continue
				}
				if rawBid == nil {
					if _, exists := next.BombingBombByVehicle[vk]; exists {
						delete(next.BombingBombByVehicle, vk)
						changed = true
					}
					continue
				}
				bid, okS := asString(rawBid)
				if !okS {
					continue
				}
				bid = strings.TrimSpace(strings.ToLower(bid))
				if bid == "" {
					if _, exists := next.BombingBombByVehicle[vk]; exists {
						delete(next.BombingBombByVehicle, vk)
						changed = true
					}
				} else if prev, exists := next.BombingBombByVehicle[vk]; !exists || prev != bid {
					next.BombingBombByVehicle[vk] = bid
					changed = true
				}
			}
		}
	}

	if v, ok := patch["bombing_bombs_by_vehicle"]; ok {
		if rawMap, ok := v.(map[string]any); ok {
			if next.BombingBombsByVehicle == nil {
				next.BombingBombsByVehicle = make(map[string][]string)
			}
			for rawK, rawList := range rawMap {
				vk := normalizeVehicleKey(rawK)
				if vk == "" {
					continue
				}
				if rawList == nil {
					if _, exists := next.BombingBombsByVehicle[vk]; exists {
						delete(next.BombingBombsByVehicle, vk)
						changed = true
					}
					continue
				}
				var clean []string
				seen := make(map[string]bool)
				switch arr := rawList.(type) {
				case []any:
					for _, item := range arr {
						if sItem, okS := asString(item); okS {
							bid := strings.TrimSpace(strings.ToLower(sItem))
							if bid != "" && !seen[bid] {
								seen[bid] = true
								clean = append(clean, bid)
								if len(clean) >= 12 {
									break
								}
							}
						}
					}
				case []string:
					for _, sItem := range arr {
						bid := strings.TrimSpace(strings.ToLower(sItem))
						if bid != "" && !seen[bid] {
							seen[bid] = true
							clean = append(clean, bid)
							if len(clean) >= 12 {
								break
							}
						}
					}
				default:
					continue
				}
				if len(clean) == 0 {
					if _, exists := next.BombingBombsByVehicle[vk]; exists {
						delete(next.BombingBombsByVehicle, vk)
						changed = true
					}
				} else {
					prev := next.BombingBombsByVehicle[vk]
					same := len(prev) == len(clean)
					if same {
						for i := range clean {
							if prev[i] != clean[i] {
								same = false
								break
							}
						}
					}
					if !same {
						next.BombingBombsByVehicle[vk] = clean
						changed = true
					}
				}
			}
		}
	}

	applyOptCoord := func(key string, dst **float64) {
		v, exists := patch[key]
		if !exists {
			return
		}
		if v == nil {
			if *dst != nil {
				*dst = nil
				changed = true
			}
			return
		}
		if f, ok := v.(float64); ok && !math.IsNaN(f) && !math.IsInf(f, 0) {
			if f < 0 {
				f = 0
			} else if f > 1 {
				f = 1
			}
			if *dst == nil || math.Abs(**dst-f) > 1e-6 {
				cp := f
				*dst = &cp
				changed = true
			}
		}
	}
	applyOptCoord("bombing_manual_target_x", &next.BombingManualTargetX)
	applyOptCoord("bombing_manual_target_y", &next.BombingManualTargetY)

	if v, ok := patch["air_threat_band_width_pct"]; ok {
		if n, ok := asInt(v); ok {
			if n < 4 {
				n = 4
			} else if n > 30 {
				n = 30
			}
			if next.AirThreatBandWidthPct != n {
				next.AirThreatBandWidthPct = n
				changed = true
			}
		}
	}

	if v, ok := patch["air_threat_band_offset_pct"]; ok {
		if n, ok := asInt(v); ok {
			if n < -30 {
				n = -30
			} else if n > 30 {
				n = 30
			}
			if next.AirThreatBandOffsetPct != n {
				next.AirThreatBandOffsetPct = n
				changed = true
			}
		}
	}

	if v, ok := patch["air_selected_presets"]; ok {
		if rawMap, ok := v.(map[string]any); ok {
			if next.AirSelectedPresets == nil {
				next.AirSelectedPresets = make(map[string]string)
			}
			for mk, rawPid := range rawMap {
				mk = strings.TrimSpace(mk)
				pid, okS := asString(rawPid)
				if mk == "" || !okS {
					continue
				}
				pid = strings.TrimSpace(pid)
				if pid == "" {
					if _, exists := next.AirSelectedPresets[mk]; exists {
						delete(next.AirSelectedPresets, mk)
						changed = true
					}
				} else if prev, exists := next.AirSelectedPresets[mk]; !exists || prev != pid {
					next.AirSelectedPresets[mk] = pid
					changed = true
				}
			}
		}
	}

	if v, ok := patch["air_envelope_mode"]; ok {
		if str, ok := asString(v); ok {
			cand := "own"
			if strings.TrimSpace(strings.ToLower(str)) == "threat" {
				cand = "threat"
			}
			if next.AirEnvelopeMode != cand {
				next.AirEnvelopeMode = cand
				changed = true
			}
		}
	}

	if v, ok := patch["air_threat_missile_id"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			if next.AirThreatMissileID != cand {
				next.AirThreatMissileID = cand
				changed = true
			}
		}
	}

	if v, ok := patch["audio_master_volume"]; ok {
		if n, ok := asInt(v); ok {
			if n < 0 {
				n = 0
			} else if n > 100 {
				n = 100
			}
			if next.AudioMasterVolume != n {
				next.AudioMasterVolume = n
				changed = true
			}
		}
	}

	if v, ok := patch["audio_output_mode"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			if cand == "all" || cand == "auto_single" {
				if next.AudioOutputMode != cand {
					next.AudioOutputMode = cand
					changed = true
				}
			}
		}
	}

	if v, ok := patch["ally_alert_radius_m"]; ok {
		if n, ok := asInt(v); ok {
			if n < 40 {
				n = 40
			} else if n > 300 {
				n = 300
			}
			if next.AllyAlertRadiusM != n {
				next.AllyAlertRadiusM = n
				changed = true
			}
		}
	}

	if v, ok := patch["wreck_danger_radius_m"]; ok {
		if n, ok := asInt(v); ok {
			if n < 40 {
				n = 40
			} else if n > 200 {
				n = 200
			}
			if next.WreckDangerRadiusM != n {
				next.WreckDangerRadiusM = n
				changed = true
			}
		}
	}

	if v, ok := patch["danger_zone_mode"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			if cand == "intersect" || cand == "circle" {
				if next.DangerZoneMode != cand {
					next.DangerZoneMode = cand
					changed = true
				}
			}
		}
	}

	if v, ok := patch["achievement_position"]; ok {
		if str, ok := asString(v); ok {
			cand := strings.TrimSpace(strings.ToLower(str))
			if cand == "top-center" || cand == "top-right" {
				if next.AchievementPosition != cand {
					next.AchievementPosition = cand
					changed = true
				}
			}
		}
	}

	// FollowPlayer / HeadingUp invariant
	followPatched, hasFollow := asBool(patch["follow_player"])
	headingPatched, hasHeading := asBool(patch["heading_up"])
	if hasFollow && next.FollowPlayer != followPatched {
		next.FollowPlayer = followPatched
		changed = true
	}
	if hasHeading && next.HeadingUp != headingPatched {
		next.HeadingUp = headingPatched
		changed = true
	}
	if hasFollow && !followPatched {
		if next.HeadingUp {
			next.HeadingUp = false
			changed = true
		}
	} else if hasHeading && headingPatched {
		if !next.FollowPlayer {
			next.FollowPlayer = true
			changed = true
		}
	}

	normalizeUIState(&next)

	if !changed {
		snap := cloneUIState(s.state)
		s.mu.Unlock()
		return snap, false, nil
	}

	next.Version = s.state.Version + 1
	next.UpdatedAtMs = time.Now().UnixMilli()
	next.UpdatedBy = strings.TrimSpace(clientID)

	s.state = next
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		return cloneUIState(next), true, err
	}
	raw, _ := json.Marshal(s.state)
	s.rawJSON = raw
	snap := cloneUIState(s.state)
	s.mu.Unlock()

	s.broadcast(raw)
	return snap, true, nil
}
