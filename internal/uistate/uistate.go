package uistate

import (
	"encoding/json"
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
	ShowAirThreatBand      bool              `json:"show_air_threat_band"`
	AirThreatBandWidthPct  int               `json:"air_threat_band_width_pct"`
	AirThreatBandOffsetPct int               `json:"air_threat_band_offset_pct"`
	ShowCasCorridors       bool              `json:"show_cas_corridors"`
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
		ShowAirThreatBand:      true,
		AirThreatBandWidthPct:  12,
		AirThreatBandOffsetPct: 0,
		ShowCasCorridors:       true,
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
	return st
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
