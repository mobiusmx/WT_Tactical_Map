package history

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"wt-tactical-map/internal/aihub"
)

const MaxHistoryRecords = 100

type ScoreBreakdown struct {
	Base           int `json:"base"`
	Survival       int `json:"survival"`
	Presence       int `json:"presence"`
	Pressure       int `json:"pressure"`
	Recon          int `json:"recon,omitempty"`
	ZeroDeathBonus int `json:"zero_death_bonus"`
	DeathPenalty   int `json:"death_penalty"`
	LowActiveAdj   int `json:"low_active_adj,omitempty"`
	ConfidenceAdj  int `json:"confidence_adj,omitempty"`
}

type TrackPoint struct {
	TSec         int     `json:"t_sec"`
	X            float64 `json:"x"`
	Y            float64 `json:"y"`
	AltM         float64 `json:"alt_m,omitempty"`
	SubMode      string  `json:"sub_mode,omitempty"`
	SegmentBreak bool    `json:"segment_break,omitempty"`
}

type AirCombatEvent struct {
	ID           string   `json:"id"`
	Type         string   `json:"type"` // "bomb_drop" | "low_pullup" | "high_g_danger" | "overspeed_danger" | "missile_threat"
	TSec         int      `json:"t_sec"`
	Timestamp    int64    `json:"timestamp"`
	X            float64  `json:"x"`
	Y            float64  `json:"y"`
	ImpactX      *float64 `json:"impact_x,omitempty"`
	ImpactY      *float64 `json:"impact_y,omitempty"`
	AltM         float64  `json:"alt_m,omitempty"`
	BombMode     string   `json:"bomb_mode,omitempty"` // "level" | "loft" | "dive"
	DiveAngleDeg float64  `json:"dive_angle_deg,omitempty"`
	BombID       string   `json:"bomb_id,omitempty"`
	BombName     string   `json:"bomb_name,omitempty"`
	FlightSec    float64  `json:"flight_sec,omitempty"`
	FuzeSec      float64  `json:"fuze_sec,omitempty"`
	DetonateSec  float64  `json:"detonate_sec,omitempty"`
	SalvoCount   int      `json:"salvo_count,omitempty"`
	AglM         *float64 `json:"agl_m,omitempty"`
	IasKmh       int      `json:"ias_kmh,omitempty"`
	Mach         float64  `json:"mach,omitempty"`
	GLoad        float64  `json:"g_load,omitempty"`
	Reason       string   `json:"reason,omitempty"`
	ThreatCount  int      `json:"threat_count,omitempty"`
	ThreatDistM  int      `json:"threat_dist_m,omitempty"`
	Sector       string   `json:"sector,omitempty"`
	Summary      string   `json:"summary"`
}

type AirCombatSummary struct {
	BombDrops          int            `json:"bomb_drops"`
	BombModes          map[string]int `json:"bomb_modes,omitempty"`
	MinPullupAglM      *float64       `json:"min_pullup_agl_m,omitempty"`
	MaxGLoad           float64        `json:"max_g_load,omitempty"`
	MaxIasKmh          int            `json:"max_ias_kmh,omitempty"`
	MaxMach            float64        `json:"max_mach,omitempty"`
	PullupCount        int            `json:"pullup_count,omitempty"`
	HighGCount         int            `json:"high_g_count,omitempty"`
	OverspeedCount     int            `json:"overspeed_count,omitempty"`
	MissileThreatPeaks int            `json:"missile_threat_peaks,omitempty"`
	TotalDangerEvents  int            `json:"total_danger_events,omitempty"`
}

type MatchTitle struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Allusion string `json:"allusion"`
	Reason   string `json:"reason"`
	Category string `json:"category"` // "ground" | "air" | "mixed"
}

type MatchInput struct {
	MapName            string            `json:"map_name"`
	MapID              string            `json:"map_id,omitempty"`
	Vehicle            string            `json:"vehicle"`
	GroundClass        string            `json:"ground_class,omitempty"`
	MatchID            string            `json:"match_id,omitempty"`
	MatchSeq           int               `json:"match_seq,omitempty"`
	MatchKey           string            `json:"match_key,omitempty"`
	StartedAt          int64             `json:"started_at,omitempty"`
	EndedAt            int64             `json:"ended_at,omitempty"`
	DurationSec        int               `json:"duration_sec"`
	DistanceM          int               `json:"distance_m"`
	MaxSpeedKmh        int               `json:"max_speed_kmh"`
	SelfDeaths         int               `json:"self_deaths"`
	HudKills           int               `json:"hud_kills,omitempty"`
	HudHitsTaken       int               `json:"hud_hits_taken,omitempty"`
	HudHitsDealt       int               `json:"hud_hits_dealt,omitempty"`
	PeakCapLead        int               `json:"peak_cap_lead,omitempty"`
	HudDeaths          int               `json:"hud_deaths,omitempty"`
	HudResult          string            `json:"hud_result,omitempty"`
	SubModesUsed       []string          `json:"sub_modes_used,omitempty"`
	NearbyAllyLosses   int               `json:"nearby_ally_losses"`
	StrategyTier       string            `json:"strategy_tier"`
	AliveSec           int               `json:"alive_sec,omitempty"`
	MaxLifeSec         int               `json:"max_life_sec,omitempty"`
	CombatZoneSec      int               `json:"combat_zone_sec,omitempty"`
	HoldZoneSec        int               `json:"hold_zone_sec,omitempty"`
	PressureSurviveSec int               `json:"pressure_survive_sec,omitempty"`
	CapPresenceSec     int               `json:"cap_presence_sec,omitempty"`
	CapFlipNearby      int               `json:"cap_flip_nearby,omitempty"`
	DroneSec           int               `json:"drone_sec,omitempty"`
	DroneDistanceM     int               `json:"drone_distance_m,omitempty"`
	DroneCombatSec     int               `json:"drone_combat_sec,omitempty"`
	EverValidAlive     *bool             `json:"ever_valid_alive,omitempty"`
	Timestamp          float64           `json:"timestamp,omitempty"`
	TrackPoints        []TrackPoint      `json:"track_points,omitempty"`
	AirEvents          []AirCombatEvent  `json:"air_events,omitempty"`
	AirSummary         *AirCombatSummary `json:"air_summary,omitempty"`
	Titles             []MatchTitle      `json:"titles,omitempty"`
}

type MatchRecord struct {
	ID                 string            `json:"id"`
	Timestamp          int64             `json:"timestamp"`
	MatchID            string            `json:"match_id,omitempty"`
	MatchSeq           int               `json:"match_seq,omitempty"`
	MatchKey           string            `json:"match_key,omitempty"`
	StartedAt          int64             `json:"started_at,omitempty"`
	EndedAt            int64             `json:"ended_at,omitempty"`
	SettledAt          int64             `json:"settled_at,omitempty"`
	MapName            string            `json:"map_name"`
	MapID              string            `json:"map_id,omitempty"`
	Vehicle            string            `json:"vehicle"`
	GroundClass        string            `json:"ground_class,omitempty"`
	DurationSec        int               `json:"duration_sec"`
	AliveSec           int               `json:"alive_sec,omitempty"`
	MaxLifeSec         int               `json:"max_life_sec,omitempty"`
	CombatZoneSec      int               `json:"combat_zone_sec,omitempty"`
	HoldZoneSec        int               `json:"hold_zone_sec,omitempty"`
	PressureSurviveSec int               `json:"pressure_survive_sec,omitempty"`
	CapPresenceSec     int               `json:"cap_presence_sec,omitempty"`
	CapFlipNearby      int               `json:"cap_flip_nearby,omitempty"`
	DroneSec           int               `json:"drone_sec,omitempty"`
	DroneDistanceM     int               `json:"drone_distance_m,omitempty"`
	DroneCombatSec     int               `json:"drone_combat_sec,omitempty"`
	DistanceM          int               `json:"distance_m"`
	MaxSpeedKmh        int               `json:"max_speed_kmh"`
	SelfDeaths         int               `json:"self_deaths"`
	HudKills           int               `json:"hud_kills,omitempty"`
	HudHitsTaken       int               `json:"hud_hits_taken,omitempty"`
	HudHitsDealt       int               `json:"hud_hits_dealt,omitempty"`
	PeakCapLead        int               `json:"peak_cap_lead,omitempty"`
	HudDeaths          int               `json:"hud_deaths,omitempty"`
	HudResult          string            `json:"hud_result,omitempty"`
	SubModesUsed       []string          `json:"sub_modes_used,omitempty"`
	NearbyAllyLosses   int               `json:"nearby_ally_losses"`
	StrategyTier       string            `json:"strategy_tier"`
	Score              int               `json:"score"`
	Delta              int               `json:"delta"`
	Source             string            `json:"source"` // "rule" | "ai"
	Confidence         string            `json:"confidence,omitempty"`
	Breakdown          *ScoreBreakdown   `json:"breakdown,omitempty"`
	Tags               []string          `json:"tags,omitempty"`
	Comment            string            `json:"comment"`
	ManualResult       string            `json:"manual_result,omitempty"` // "" | "win" | "loss"
	ManualNote         string            `json:"manual_note,omitempty"`
	FallbackNote       string            `json:"fallback_note,omitempty"`
	TrackPoints        []TrackPoint      `json:"track_points,omitempty"`
	AirEvents          []AirCombatEvent  `json:"air_events,omitempty"`
	AirSummary         *AirCombatSummary `json:"air_summary,omitempty"`
	Titles             []MatchTitle      `json:"titles,omitempty"`
}

type Summary struct {
	Count              int     `json:"count"`
	LatestScore        *int    `json:"latest_score"`
	AvgScore           float64 `json:"avg_score"`
	Delta              int     `json:"delta"`
	Trend              string  `json:"trend"`      // "up" | "down" | "flat"
	TrendText          string  `json:"trend_text"` // "上升趋势" | "下滑趋势" | "波动平稳"
	SessionCount       int     `json:"session_count"`
	SessionAvg         float64 `json:"session_avg"`
	SessionDurationMin int     `json:"session_duration_min"`
	AlertLevel         string  `json:"alert_level,omitempty"` // "" | "warn" | "hot"
	AlertText          string  `json:"alert_text,omitempty"`
	SuggestTier        string  `json:"suggest_tier,omitempty"` // "" | "conservative"
}

type RuleEval struct {
	Score      int
	Breakdown  ScoreBreakdown
	Tags       []string
	Confidence string
	Comment    string
}

type AIConfig struct {
	Enabled bool   `json:"enabled"`
	BaseURL string `json:"base_url"`
	APIKey  string `json:"api_key"`
	Model   string `json:"model"`
}

type Store struct {
	mu          sync.Mutex
	historyPath string
	aiCfgPath   string
	records     []MatchRecord
	aiCfg       AIConfig
	aiHub       *aihub.Hub
	httpClient  *http.Client
}

func (s *Store) SetAIHub(h *aihub.Hub) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.aiHub = h
}

func NewStore(routesDir string) *Store {
	s := &Store{
		historyPath: filepath.Join(routesDir, "match_history.json"),
		aiCfgPath:   filepath.Join(routesDir, "ai_config.json"),
		aiCfg: AIConfig{
			Enabled: false,
			BaseURL: "https://api.openai.com/v1",
			Model:   "gpt-4o-mini",
		},
		httpClient: &http.Client{Timeout: 15 * time.Second},
	}
	s.loadFromDisk()
	return s
}

func (s *Store) loadFromDisk() {
	if raw, err := os.ReadFile(s.historyPath); err == nil {
		var recs []MatchRecord
		if json.Unmarshal(raw, &recs) == nil {
			s.records = recs
		}
	}
	if raw, err := os.ReadFile(s.aiCfgPath); err == nil {
		var cfg AIConfig
		if json.Unmarshal(raw, &cfg) == nil {
			if cfg.BaseURL == "" {
				cfg.BaseURL = "https://api.openai.com/v1"
			}
			if cfg.Model == "" {
				cfg.Model = "gpt-4o-mini"
			}
			s.aiCfg = cfg
		}
	}
}

func writeJSONAtomic(path string, v any) error {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func clampInt(v, min, max int) int {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func clampFloat(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func abs64(v int64) int64 {
	if v < 0 {
		return -v
	}
	return v
}

func fallbackText(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return strings.TrimSpace(s)
}

func stripVehiclePrefix(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, "\\", "/")
	low := strings.ToLower(s)
	for _, p := range []string{"tankmodels/", "groundmodels/", "aircraft/", "ships/"} {
		if strings.HasPrefix(low, p) {
			s = strings.TrimSpace(s[len(p):])
			low = strings.ToLower(s)
			break
		}
	}
	return s
}

func isPlaceholderVehicle(v string) bool {
	s := strings.ToLower(strings.TrimSpace(stripVehiclePrefix(v)))
	if len(s) == 1 && ((s[0] >= 'a' && s[0] <= 'z') || (s[0] >= '0' && s[0] <= '9')) {
		return true
	}
	switch s {
	case "", "未知载具", "unknown", "tankmodel", "tankmodels", "dummy_plane", "载具", "陆战载具", "none", "null":
		return true
	}
	if strings.HasSuffix(s, "(未知)") {
		return true
	}
	return strings.HasPrefix(s, "tankmodel")
}

// IsGhostMatchInput reports whether an incoming match record is an empty/ghost transitional artifact.
// Only discards sessions where effective alive duration < 15s AND distance < 50m AND
// (never entered valid alive vehicle state OR placeholder vehicle OR no combat/cap/death events).
// Unknown map names with genuine >=15s gameplay are always preserved.
func IsGhostMatchInput(in MatchInput) (bool, string) {
	isBadVeh := isPlaceholderVehicle(in.Vehicle)

	aliveSec := in.AliveSec
	if aliveSec <= 0 && in.EverValidAlive == nil {
		aliveSec = in.DurationSec
	}
	hasCombatEvent := in.SelfDeaths > 0 || in.HudKills > 0 || in.CapPresenceSec >= 5 || in.CapFlipNearby > 0
	everValidAlive := !isBadVeh && aliveSec > 0
	if in.EverValidAlive != nil {
		everValidAlive = *in.EverValidAlive
	}

	if aliveSec < 15 && in.DistanceM < 50 && (!everValidAlive || isBadVeh || !hasCombatEvent) {
		return true, "ghost_empty_session"
	}
	return false, ""
}

func cleanVehicleName(raw, groundClass string) string {
	s := stripVehiclePrefix(raw)
	if !isPlaceholderVehicle(s) {
		return s
	}
	switch strings.ToLower(strings.TrimSpace(groundClass)) {
	case "light_tank":
		return "轻坦(未知)"
	case "medium_tank":
		return "中坦(未知)"
	case "heavy_tank":
		return "重坦(未知)"
	case "tank_destroyer":
		return "坦歼(未知)"
	case "spaa":
		return "防空(未知)"
	default:
		return "陆战载具"
	}
}

func ComputeRuleScoreV2(in MatchInput) RuleEval {
	hasDerived := in.AliveSec > 0 ||
		in.CombatZoneSec > 0 ||
		in.HoldZoneSec > 0 ||
		in.PressureSurviveSec > 0 ||
		in.MaxLifeSec > 0 ||
		in.CapPresenceSec > 0 ||
		in.CapFlipNearby > 0 ||
		in.DroneSec > 0 ||
		in.DroneDistanceM > 0 ||
		in.DroneCombatSec > 0

	durSec := maxInt(1, in.DurationSec)
	aliveSec := in.AliveSec
	if !hasDerived || aliveSec <= 0 {
		aliveSec = int(math.Round(float64(durSec) * 0.9))
	}
	aliveSec = clampInt(aliveSec, 1, durSec)

	effDroneSec := 0
	if in.DroneCombatSec > 0 {
		effDroneSec = clampInt(in.DroneCombatSec, 0, aliveSec)
	} else if in.DroneSec > 0 {
		if in.DroneDistanceM >= 300 {
			effDroneSec = clampInt(in.DroneSec, 0, aliveSec)
		} else {
			effDroneSec = clampInt(in.DroneSec/2, 0, aliveSec)
		}
	}

	combatSec := in.CombatZoneSec
	if !hasDerived {
		if in.DistanceM >= 180 {
			combatSec = int(math.Round(float64(aliveSec) * 0.85))
		} else {
			combatSec = int(math.Round(float64(aliveSec) * 0.30))
		}
	}
	if effDroneSec > combatSec && (in.DroneCombatSec > 0 || in.DroneDistanceM >= 300) {
		combatSec = effDroneSec
	}
	combatSec = clampInt(combatSec, 0, aliveSec)

	deaths := maxInt(0, in.SelfDeaths)
	maxLifeSec := in.MaxLifeSec
	if maxLifeSec <= 0 {
		maxLifeSec = aliveSec / (deaths + 1)
	}
	if maxLifeSec > aliveSec {
		maxLifeSec = aliveSec
	}

	effMin := (float64(combatSec) + 0.35*float64(aliveSec-combatSec)) / 60.0
	avgLifeMin := float64(aliveSec) / float64(deaths+1) / 60.0
	maxLifeMin := float64(maxLifeSec) / 60.0
	lifeRef := math.Max(avgLifeMin, maxLifeMin*0.75)
	frontRatio := clampFloat(float64(combatSec)/math.Max(60.0, float64(aliveSec)), 0.15, 1.0)

	// 1. Base
	base := 55

	// 2. Survival & endurance (0..26)
	sTime := clampInt(int(math.Round(14.0*(1.0-math.Exp(-effMin/6.5)))), 0, 14)
	sLife := clampInt(int(math.Round(clampFloat((lifeRef-1.2)*2.6, 0, 12)*frontRatio)), 0, 12)
	sSurv := clampInt(sTime+sLife, 0, 26)

	// 3. Mobility / Hold-line / Cap presence (0..16)
	distM := maxInt(0, in.DistanceM)
	sMob := clampInt(int(math.Round(10.0*(1.0-math.Exp(-float64(distM)/1100.0)))), 0, 10)
	sHold := clampInt(int(math.Round(float64(maxInt(0, in.HoldZoneSec))/45.0)), 0, 10)
	sStyle := clampInt(int(math.Round(math.Max(float64(sMob), float64(sHold))+0.35*math.Min(float64(sMob), float64(sHold)))), 0, 12)
	sCap := clampInt(maxInt(0, in.CapFlipNearby)*3+clampInt(maxInt(0, in.CapPresenceSec)/35, 0, 3), 0, 6)
	sPres := clampInt(sStyle+sCap, 0, 16)

	// 4. Pressure survival compensation (0..12)
	sPt := clampInt(int(math.Round(float64(maxInt(0, in.PressureSurviveSec))/45.0)), 0, 6)
	sHc := 0
	nearby := maxInt(0, in.NearbyAllyLosses)
	if nearby >= 2 && avgLifeMin >= 2.5 {
		sHc = 4
		if deaths == 0 {
			sHc += 2
		}
	} else if nearby >= 1 && deaths == 0 && effMin >= 3.0 {
		sHc = 3
	} else if nearby >= 2 && combatSec >= 240 {
		sHc = 2
	}
	sPress := clampInt(sPt+sHc, 0, 12)

	// 5. Zero-death frontline bonus (0 or 4)
	bZero := 0
	if deaths == 0 && ((hasDerived && combatSec >= 120) || (!hasDerived && effMin >= 3.0 && distM >= 250)) {
		bZero = 4
	}

	// 6. Death & pace penalty (-24..0)
	basePens := []int{0, 6, 11, 15, 18, 20}
	basePen := basePens[minInt(deaths, 5)]
	deathWeight := 0.55
	switch {
	case avgLifeMin < 1.2:
		deathWeight = 1.25
	case avgLifeMin < 2.5:
		deathWeight = 1.00
	case avgLifeMin < 4.5:
		deathWeight = 0.75
	}
	pDeath := -clampInt(int(math.Round(float64(basePen)*deathWeight)), 0, 24)

	// 7. UAV recon support (0..5, full credit when flying within 3000m combat coverage)
	sRecon := 0
	if effDroneSec >= 20 && (in.DroneDistanceM >= 150 || effDroneSec >= 45) {
		sRecon = clampInt(int(math.Round(float64(effDroneSec)/45.0)), 0, 5)
	}

	// 8. Low-active / AFK / ultra-short adjustment
	lowActiveAdj := 0
	if durSec < 60 && deaths == 0 {
		sSurv = 0
		lowActiveAdj = -6
	} else if durSec >= 180 && combatSec < 30 && distM < 100 {
		if effDroneSec >= 45 && in.DroneDistanceM >= 250 {
			lowActiveAdj = 0
		} else {
			lowActiveAdj = -8
		}
	}

	raw := base + sSurv + sPres + sPress + sRecon + bZero + pDeath + lowActiveAdj

	// Confidence & Bayesian shrinkage
	mapTrim := strings.TrimSpace(in.MapName)
	isUnknownMap := mapTrim == "" || mapTrim == "未知地图"
	isPhVeh := isPlaceholderVehicle(in.Vehicle)
	confidence := "normal"
	finalScore := raw
	confAdj := 0
	if isUnknownMap || durSec < 90 || (isPhVeh && !hasDerived) {
		confidence = "low"
		finalScore = int(math.Round(float64(raw)*0.8 + 65.0*0.2))
		confAdj = finalScore - raw
	} else if hasDerived && durSec >= 120 && combatSec >= 60 {
		confidence = "high"
	}

	score := clampInt(finalScore, 15, 98)

	// Scene tags (priority order, max 2)
	tags := make([]string, 0, 2)
	addTag := func(t string) {
		if len(tags) < 2 {
			tags = append(tags, t)
		}
	}
	if nearby >= 2 && (in.PressureSurviveSec >= 90 || avgLifeMin >= 2.5) {
		addTag("flank_anchor")
	}
	if in.HoldZoneSec >= 180 && frontRatio >= 0.5 && deaths <= 2 {
		addTag("iron_defender")
	}
	if durSec >= 600 && deaths >= 3 && avgLifeMin >= 2.2 {
		addTag("marathon_grinder")
	}
	if deaths == 0 && effMin >= 4.0 && score >= 82 {
		addTag("clean_carry")
	}
	if effDroneSec >= 90 && (in.DroneDistanceM >= 400 || effDroneSec >= 120) {
		addTag("recon_eye")
	}
	if in.CapFlipNearby >= 1 || in.CapPresenceSec >= 70 {
		addTag("cap_contributor")
	}
	if distM >= 1800 && sMob >= 8 {
		addTag("mobile_flanker")
	}
	if deaths >= 2 && avgLifeMin < 1.5 {
		addTag("fast_attrition")
	}
	if combatSec < 45 && distM < 150 && effDroneSec < 45 && (in.AirSummary == nil || (in.AirSummary.BombDrops == 0 && in.AirSummary.TotalDangerEvents == 0)) {
		addTag("low_presence")
	}
	if in.AirSummary != nil {
		if in.AirSummary.BombDrops > 0 {
			addTag("air_bomber")
		}
		if in.AirSummary.PullupCount > 0 && deaths == 0 {
			addTag("low_pullup_save")
		}
		if (in.AirSummary.HighGCount > 0 || in.AirSummary.OverspeedCount > 0) && deaths == 0 {
			addTag("high_g_survivor")
		}
		if in.AirSummary.MissileThreatPeaks >= 2 && deaths == 0 {
			addTag("bvr_evader")
		}
	}

	vehLabel := cleanVehicleName(in.Vehicle, in.GroundClass)
	durMin := math.Max(1.0, float64(durSec)/60.0)
	holdMin := math.Max(1.0, float64(in.HoldZoneSec)/60.0)
	var comment string
	primaryTag := ""
	if len(tags) > 0 {
		primaryTag = tags[0]
	}

	switch primaryTag {
	case "flank_anchor":
		comment = fmt.Sprintf("侧翼高压下顶住了场面：附近 %d 名友军失守后仍持续周旋（单命均存 %.1fm），有效拖住了对手推进节奏。", nearby, avgLifeMin)
	case "iron_defender":
		comment = fmt.Sprintf("扎实的卡线牵制局：%s 在前线稳守约 %.0f 分钟，虽未大范围转场但持续提供了阵地存在感与火力威慑。", vehLabel, holdMin)
	case "marathon_grinder":
		comment = fmt.Sprintf("打满后期的硬仗：历时 %.0f 分钟、多车轮换持续在线（单命均存 %.1fm），一直撑到残局没掉线，后续可留意高危区减少非必要换血。", durMin, avgLifeMin)
	case "clean_carry":
		comment = fmt.Sprintf("高存活稳健局：%s 前线在场 %.1f 分钟且零战损，持续在线压制对手，节奏控制非常出色。", vehLabel, effMin)
	case "recon_eye":
		comment = fmt.Sprintf("出色的战场之眼：%s 配合侦察无人机巡航约 %.1f 分钟（%dm），持续为团队提供高空视野与侧翼信息压制。", vehLabel, float64(in.DroneSec)/60.0, in.DroneDistanceM)
	case "cap_contributor":
		comment = fmt.Sprintf("积极参与控点节奏：据点周边有效在场，配合 %dm 机动稳住了战线主动权。", distM)
	case "mobile_flanker":
		comment = fmt.Sprintf("高频机动转场：%s 推进约 %dm、单命均存 %.1fm，大范围拉扯为己方创造了侧翼空间。", vehLabel, distM, avgLifeMin)
	case "fast_attrition":
		comment = fmt.Sprintf("本局交换过快（%.0f 分钟战损 %d 次，单命仅 %.1fm），疑似撞上敌方架点线，下局可切保守二线或等队友探明高危区再进。", durMin, deaths, avgLifeMin)
	case "low_presence":
		comment = "本局前线有效在场时间较短，主要停留在后方安全区，未采集到明显推进或卡点数据。"
	default:
		switch {
		case score >= 78:
			comment = fmt.Sprintf("节奏稳健的一局：%s 有效在场 %.1f 分钟、机动 %dm（单命均存 %.1fm），持续提供了可靠前线存在感。", vehLabel, effMin, distM, avgLifeMin)
		case score >= 62:
			comment = fmt.Sprintf("中规中矩的对局：%s 历时 %.0f 分钟推进 %dm（战损 %d 次，单命均存 %.1fm），稳住阵线同时可多留意高危交火区。", vehLabel, durMin, distM, deaths, avgLifeMin)
		default:
			comment = fmt.Sprintf("本局遭遇较大压力（历时 %.0f 分钟战损 %d 次，单命 %.1fm），建议下局放缓首波接敌节奏，依托掩体打反手。", durMin, deaths, avgLifeMin)
		}
	}

	if in.AirSummary != nil && (in.AirSummary.BombDrops > 0 || in.AirSummary.TotalDangerEvents > 0) {
		var airBits []string
		if in.AirSummary.BombDrops > 0 {
			modeTxt := ""
			if in.AirSummary.BombModes["loft"] > 0 {
				modeTxt = "含仰角甩投"
			} else if in.AirSummary.BombModes["dive"] > 0 {
				modeTxt = "含俯冲轰炸"
			}
			if modeTxt != "" {
				airBits = append(airBits, fmt.Sprintf("投弹%d波次(%s)", in.AirSummary.BombDrops, modeTxt))
			} else {
				airBits = append(airBits, fmt.Sprintf("投弹%d波次", in.AirSummary.BombDrops))
			}
		}
		if in.AirSummary.PullupCount > 0 && in.AirSummary.MinPullupAglM != nil {
			airBits = append(airBits, fmt.Sprintf("擦地拉起最低AGL %.0fm", *in.AirSummary.MinPullupAglM))
		}
		if in.AirSummary.HighGCount > 0 && in.AirSummary.MaxGLoad > 0 {
			airBits = append(airBits, fmt.Sprintf("峰值%.1fG过载保翼", in.AirSummary.MaxGLoad))
		}
		if in.AirSummary.MissileThreatPeaks > 0 {
			airBits = append(airBits, fmt.Sprintf("高危空空威胁%d次", in.AirSummary.MissileThreatPeaks))
		}
		if len(airBits) > 0 {
			comment = fmt.Sprintf("空战表现：%s。%s", strings.Join(airBits, "，"), comment)
		}
	}

	return RuleEval{
		Score: score,
		Breakdown: ScoreBreakdown{
			Base:           base,
			Survival:       sSurv,
			Presence:       sPres,
			Pressure:       sPress,
			Recon:          sRecon,
			ZeroDeathBonus: bZero,
			DeathPenalty:   pDeath,
			LowActiveAdj:   lowActiveAdj,
			ConfidenceAdj:  confAdj,
		},
		Tags:       tags,
		Confidence: confidence,
		Comment:    comment,
	}
}

func ComputeRuleScore(in MatchInput) (int, string) {
	ev := ComputeRuleScoreV2(in)
	return ev.Score, ev.Comment
}

func effectiveEndedAt(r MatchRecord) int64 {
	if r.EndedAt > 0 {
		return r.EndedAt
	}
	return r.Timestamp
}

func effectiveStartedAt(r MatchRecord) int64 {
	if r.StartedAt > 0 {
		return r.StartedAt
	}
	end := effectiveEndedAt(r)
	if end > 0 && r.DurationSec > 0 {
		return end - int64(r.DurationSec)
	}
	return end
}

func recAvgLifeMin(r MatchRecord) float64 {
	dur := maxInt(1, r.DurationSec)
	alive := r.AliveSec
	if alive <= 0 {
		alive = int(math.Round(float64(dur) * 0.9))
	}
	alive = clampInt(alive, 1, dur)
	return float64(alive) / float64(maxInt(0, r.SelfDeaths)+1) / 60.0
}

func ComputeSummary(recs []MatchRecord) Summary {
	n := len(recs)
	if n == 0 {
		return Summary{
			Count:     0,
			Trend:     "flat",
			TrendText: "暂无记录",
		}
	}
	sum := 0
	for _, r := range recs {
		sum += r.Score
	}
	avg := math.Round((float64(sum)/float64(n))*10) / 10
	latest := recs[n-1].Score
	delta := 0
	if n >= 2 {
		delta = latest - recs[n-2].Score
	}

	trend := "flat"
	trendText := "波动平稳"
	if n >= 4 {
		recentAvg := float64(recs[n-1].Score+recs[n-2].Score+recs[n-3].Score) / 3.0
		prevSum := 0
		for i := 0; i < n-3; i++ {
			prevSum += recs[i].Score
		}
		prevAvg := float64(prevSum) / float64(n-3)
		if recentAvg > prevAvg+2.5 {
			trend = "up"
			trendText = "上升趋势"
		} else if recentAvg < prevAvg-2.5 {
			trend = "down"
			trendText = "下滑趋势"
		}
	} else if n >= 2 {
		if delta >= 4 {
			trend = "up"
			trendText = "上升趋势"
		} else if delta <= -4 {
			trend = "down"
			trendText = "下滑趋势"
		}
	}

	// Cluster latest session (adjacent matches <= 30 min gap)
	sessStartIdx := n - 1
	for i := n - 1; i > 0; i-- {
		gap := effectiveStartedAt(recs[i]) - effectiveEndedAt(recs[i-1])
		if gap > 1800 {
			break
		}
		sessStartIdx = i - 1
	}
	sessRecs := recs[sessStartIdx:]
	sessSum := 0
	for _, r := range sessRecs {
		sessSum += r.Score
	}
	sessCount := len(sessRecs)
	sessAvg := math.Round((float64(sessSum)/float64(sessCount))*10) / 10
	sessDurSec := effectiveEndedAt(recs[n-1]) - effectiveStartedAt(sessRecs[0])
	if sessDurSec < 0 {
		sessDurSec = 0
	}
	sessDurMin := int(math.Round(float64(sessDurSec) / 60.0))

	// State alerts
	alertLevel := ""
	alertText := ""
	suggestTier := ""

	if n >= 3 {
		last3 := recs[n-3:]
		shortLifeCnt := 0
		allHigh := true
		last3Sum := 0
		for _, r := range last3 {
			if recAvgLifeMin(r) < 1.5 {
				shortLifeCnt++
			}
			if r.Score < 80 {
				allHigh = false
			}
			last3Sum += r.Score
		}
		last3Avg := float64(last3Sum) / 3.0
		twoDrops := last3[1].Score < last3[0].Score && last3[2].Score < last3[1].Score

		if shortLifeCnt >= 2 && (last3Avg <= avg-5.0 || twoDrops) {
			alertLevel = "warn"
			alertText = "近 3 局单命存活偏短且分数走低，建议歇 5 分钟或先切保守路线稳节奏。"
			suggestTier = "conservative"
		} else if sessCount >= 5 && sessDurMin >= 90 {
			prevSessCnt := sessCount - 3
			prevSessSum := 0
			for i := 0; i < prevSessCnt; i++ {
				prevSessSum += sessRecs[i].Score
			}
			prevSessAvg := float64(prevSessSum) / float64(prevSessCnt)
			if last3Avg <= prevSessAvg-8.0 {
				alertLevel = "warn"
				alertText = "本轮已连续作战超过 90 分钟且近期状态下滑，建议稍作休整。"
				suggestTier = "conservative"
			}
		}

		if alertLevel == "" && allHigh {
			alertLevel = "hot"
			alertText = "近期手感火热（连续 3 局 80+ 分），状态极佳，保持当前节奏！"
		}
	}

	return Summary{
		Count:              n,
		LatestScore:        &latest,
		AvgScore:           avg,
		Delta:              delta,
		Trend:              trend,
		TrendText:          trendText,
		SessionCount:       sessCount,
		SessionAvg:         sessAvg,
		SessionDurationMin: sessDurMin,
		AlertLevel:         alertLevel,
		AlertText:          alertText,
		SuggestTier:        suggestTier,
	}
}

func (s *Store) GetHistory() ([]MatchRecord, Summary) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := make([]MatchRecord, len(s.records))
	copy(cp, s.records)
	return cp, ComputeSummary(cp)
}

func (s *Store) ClearHistory() ([]MatchRecord, Summary, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.records = []MatchRecord{}
	err := writeJSONAtomic(s.historyPath, s.records)
	return []MatchRecord{}, ComputeSummary(s.records), err
}

func maskKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "****"
	}
	return k[:4] + "****" + k[len(k)-4:]
}

func (s *Store) GetAIConfigMasked() map[string]any {
	s.mu.Lock()
	defer s.mu.Unlock()
	return map[string]any{
		"enabled":        s.aiCfg.Enabled,
		"base_url":       s.aiCfg.BaseURL,
		"model":          s.aiCfg.Model,
		"has_api_key":    strings.TrimSpace(s.aiCfg.APIKey) != "",
		"api_key_masked": maskKey(s.aiCfg.APIKey),
	}
}

func (s *Store) SaveAIConfig(enabled bool, baseURL, apiKey, model string) (map[string]any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if strings.TrimSpace(baseURL) != "" {
		s.aiCfg.BaseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	}
	if strings.TrimSpace(model) != "" {
		s.aiCfg.Model = strings.TrimSpace(model)
	}
	if strings.TrimSpace(apiKey) != "" {
		s.aiCfg.APIKey = strings.TrimSpace(apiKey)
	}
	s.aiCfg.Enabled = enabled

	if err := writeJSONAtomic(s.aiCfgPath, s.aiCfg); err != nil {
		return nil, err
	}
	return map[string]any{
		"enabled":        s.aiCfg.Enabled,
		"base_url":       s.aiCfg.BaseURL,
		"model":          s.aiCfg.Model,
		"has_api_key":    strings.TrimSpace(s.aiCfg.APIKey) != "",
		"api_key_masked": maskKey(s.aiCfg.APIKey),
	}, nil
}

func buildAIPrompt(in MatchInput, ruleEval RuleEval, recent []MatchRecord) string {
	recentBrief := make([]string, 0, 5)
	startIdx := 0
	if len(recent) > 5 {
		startIdx = len(recent) - 5
	}
	for _, r := range recent[startIdx:] {
		recentBrief = append(recentBrief, fmt.Sprintf("[%s/%s:%d分/%ds]", r.MapName, cleanVehicleName(r.Vehicle, r.GroundClass), r.Score, r.DurationSec))
	}

	airCtx := ""
	if in.AirSummary != nil && (in.AirSummary.BombDrops > 0 || in.AirSummary.TotalDangerEvents > 0 || in.AirSummary.MaxIasKmh > 0) {
		s := in.AirSummary
		minAglStr := "无"
		if s.MinPullupAglM != nil {
			minAglStr = fmt.Sprintf("%.0fm", *s.MinPullupAglM)
		}
		airCtx += fmt.Sprintf(
			"\n【空战专项遥测】投弹总波次=%d（平飞%d/甩投%d/俯冲%d），拉起告警=%d次（最低AGL %s），高过载险情=%d次（峰值%.1fG），极速险情=%d次（峰值%d km/h / M%.2f），高危空空导弹威胁=%d次。",
			s.BombDrops, s.BombModes["level"], s.BombModes["loft"], s.BombModes["dive"],
			s.PullupCount, minAglStr, s.HighGCount, s.MaxGLoad, s.OverspeedCount, s.MaxIasKmh, s.MaxMach, s.MissileThreatPeaks,
		)
	}
	if len(in.AirEvents) > 0 {
		limit := len(in.AirEvents)
		if limit > 8 {
			limit = 8
		}
		evParts := make([]string, 0, limit)
		for _, ev := range in.AirEvents[:limit] {
			evParts = append(evParts, fmt.Sprintf("%02d:%02d %s", ev.TSec/60, ev.TSec%60, ev.Summary))
		}
		airCtx += "\n【关键空战事件时间轴】" + strings.Join(evParts, "；") + "。"
	}
	titles := in.Titles
	if len(titles) == 0 {
		titles = EvaluateMatchTitles(in, ruleEval)
	}
	if len(titles) > 0 {
		tParts := make([]string, 0, len(titles))
		for _, t := range titles {
			tParts = append(tParts, fmt.Sprintf("[%s](%s)", t.Name, t.Reason))
		}
		airCtx += "\n【本局历史典故称号】" + strings.Join(tParts, "、") + "。"
	}

	bd := ruleEval.Breakdown
	return fmt.Sprintf(
		"你是《战争雷霆》陆空战术复盘助手“基米”。请根据本局遥测、空战事件（如有）、规则参考拆解与近期战绩，给出 15~98 的整数评分、特征标签(tags)与一句简短犀利的中文复盘（不超过 95 字，不要出现“测距”二字）。\n"+
			"【硬性约束】\n"+
			"1. 本地 8111 遥测不含击杀、助攻、抗伤与胜负数据，严禁在评语中编造击杀数或断言本局输赢。\n"+
			"2. 在陆战/空战历史模式中，活着卡线牵制、吸引火力、高空甩投、俯冲轰炸、贴地拉起救机或过载松杆保翼均具有高战术价值。\n"+
			"3. 若存在【空战专项遥测】或【关键空战事件时间轴】，请自然点评其中真实发生的甩投/俯冲/拉起/保翼操作细节。\n"+
			"4. 请以规则参考分 %d 分为锚点，结合近期走势做 ±12 分以内的合理微调。\n"+
			"【本局数据】地图=%s，载具=%s，历时=%d秒，有效存活=%d秒，最长单命=%d秒，前线在场=%d秒，低速卡线=%d秒，高压续命=%d秒，据点停留=%d秒，参与翻点=%d次，无人机侦察=%d秒/%dm，机动=%dm，阵亡=%d次，近距友军失守=%d次，策略档=%s。%s\n"+
			"【规则拆解】参考分=%d（基准%d + 生存%d + 存在%d + 承压%d + 侦察%d + 零死%d + 战损%d），预设标签=%v。\n"+
			"【近期战绩】%s\n"+
			"请严格只输出 JSON：{\"score\": 82, \"tags\": [\"flank_anchor\"], \"comment\": \"...\"}",
		ruleEval.Score,
		fallbackText(in.MapName, "未知地图"),
		cleanVehicleName(in.Vehicle, in.GroundClass),
		in.DurationSec,
		in.AliveSec,
		in.MaxLifeSec,
		in.CombatZoneSec,
		in.HoldZoneSec,
		in.PressureSurviveSec,
		in.CapPresenceSec,
		in.CapFlipNearby,
		in.DroneSec,
		in.DroneDistanceM,
		in.DistanceM,
		in.SelfDeaths,
		in.NearbyAllyLosses,
		fallbackText(in.StrategyTier, "off"),
		airCtx,
		ruleEval.Score, bd.Base, bd.Survival, bd.Presence, bd.Pressure, bd.Recon, bd.ZeroDeathBonus, bd.DeathPenalty,
		ruleEval.Tags,
		strings.Join(recentBrief, " "),
	)
}

func parseAIResponse(rawContent string, ruleEval RuleEval) (int, []string, string, error) {
	content := strings.TrimSpace(rawContent)
	if idx := strings.Index(content, "{"); idx >= 0 {
		if end := strings.LastIndex(content, "}"); end > idx {
			content = content[idx : end+1]
		}
	}

	var parsed struct {
		Score   int      `json:"score"`
		Tags    []string `json:"tags"`
		Comment string   `json:"comment"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return 0, nil, "", err
	}
	if parsed.Score <= 0 && parsed.Comment == "" {
		return 0, nil, "", fmt.Errorf("empty AI JSON fields")
	}

	minAllowed := clampInt(ruleEval.Score-12, 15, 98)
	maxAllowed := clampInt(ruleEval.Score+12, 15, 98)
	clampedScore := clampInt(parsed.Score, minAllowed, maxAllowed)
	cleanComment := strings.ReplaceAll(strings.TrimSpace(parsed.Comment), "测距", "定位")
	return clampedScore, parsed.Tags, cleanComment, nil
}

func (s *Store) evaluateWithAIHub(hub *aihub.Hub, in MatchInput, ruleEval RuleEval, recent []MatchRecord) (int, []string, string, error) {
	userPrompt := buildAIPrompt(in, ruleEval, recent)
	res, err := hub.ChatText(context.Background(), aihub.TextChatRequest{
		SystemPrompt: "只输出合法 JSON 对象，格式为 {\"score\": 整数, \"tags\": [\"...\"], \"comment\": \"中文评语\"}。",
		UserPrompt:   userPrompt,
		Temperature:  0.4,
	})
	if err != nil {
		return 0, nil, "", err
	}
	return parseAIResponse(res.Content, ruleEval)
}

func (s *Store) evaluateWithAI(cfg AIConfig, in MatchInput, ruleEval RuleEval, recent []MatchRecord) (int, []string, string, error) {
	endpoint := strings.TrimRight(cfg.BaseURL, "/")
	if !strings.HasSuffix(endpoint, "/chat/completions") {
		endpoint += "/chat/completions"
	}

	userPrompt := buildAIPrompt(in, ruleEval, recent)

	reqBody := map[string]any{
		"model": cfg.Model,
		"messages": []map[string]string{
			{"role": "system", "content": "只输出合法 JSON 对象，格式为 {\"score\": 整数, \"tags\": [\"...\"], \"comment\": \"中文评语\"}。"},
			{"role": "user", "content": userPrompt},
		},
		"temperature": 0.4,
	}
	rawReq, _ := json.Marshal(reqBody)

	req, err := http.NewRequest("POST", endpoint, bytes.NewReader(rawReq))
	if err != nil {
		return 0, nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+cfg.APIKey)

	resp, err := s.httpClient.Do(req)
	if err != nil {
		return 0, nil, "", err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 512*1024))
	if err != nil {
		return 0, nil, "", err
	}
	if resp.StatusCode >= 400 {
		return 0, nil, "", fmt.Errorf("AI HTTP %d: %s", resp.StatusCode, string(rawResp))
	}

	var apiResp struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(rawResp, &apiResp); err != nil || len(apiResp.Choices) == 0 {
		return 0, nil, "", fmt.Errorf("unexpected AI response shape")
	}

	content := strings.TrimSpace(apiResp.Choices[0].Message.Content)
	if idx := strings.Index(content, "{"); idx >= 0 {
		if end := strings.LastIndex(content, "}"); end > idx {
			content = content[idx : end+1]
		}
	}

	var parsed struct {
		Score   int      `json:"score"`
		Tags    []string `json:"tags"`
		Comment string   `json:"comment"`
	}
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return 0, nil, "", err
	}
	if parsed.Score <= 0 && parsed.Comment == "" {
		return 0, nil, "", fmt.Errorf("empty AI JSON fields")
	}

	minAllowed := clampInt(ruleEval.Score-12, 15, 98)
	maxAllowed := clampInt(ruleEval.Score+12, 15, 98)
	clampedScore := clampInt(parsed.Score, minAllowed, maxAllowed)
	cleanComment := strings.ReplaceAll(strings.TrimSpace(parsed.Comment), "测距", "定位")
	return clampedScore, parsed.Tags, cleanComment, nil
}

func mergeTags(base, extra []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, 3)
	for _, list := range [][]string{base, extra} {
		for _, t := range list {
			t = strings.TrimSpace(t)
			if t == "" || seen[t] {
				continue
			}
			seen[t] = true
			out = append(out, t)
			if len(out) >= 3 {
				return out
			}
		}
	}
	return out
}

func (s *Store) RecordMatch(in MatchInput) (MatchRecord, []MatchRecord, Summary, error) {
	settledAt := time.Now().Unix()
	endedAt := in.EndedAt
	if endedAt <= 0 || endedAt > settledAt+60 {
		endedAt = settledAt
	}
	startedAt := in.StartedAt
	if startedAt <= 0 && in.DurationSec > 0 {
		startedAt = endedAt - int64(in.DurationSec)
	}
	if startedAt <= 0 || startedAt > endedAt {
		startedAt = endedAt - int64(maxInt(1, in.DurationSec))
	}
	durSec := maxInt(1, in.DurationSec)
	if endedAt > startedAt {
		durSec = int(endedAt - startedAt)
	}
	in.DurationSec = durSec
	in.EndedAt = endedAt
	in.StartedAt = startedAt

	if in.AirSummary == nil && len(in.AirEvents) > 0 {
		in.AirSummary = ComputeAirSummary(in.AirEvents)
	}
	if len(in.Titles) == 0 {
		in.Titles = EvaluateMatchTitles(in, ComputeRuleScoreV2(in))
	}

	s.mu.Lock()
	cfg := s.aiCfg
	hub := s.aiHub
	recent := make([]MatchRecord, len(s.records))
	copy(recent, s.records)
	s.mu.Unlock()

	ruleEval := ComputeRuleScoreV2(in)
	if len(in.Titles) == 0 {
		in.Titles = EvaluateMatchTitles(in, ruleEval)
	}
	score := ruleEval.Score
	comment := ruleEval.Comment
	tags := ruleEval.Tags
	source := "rule"
	fallbackNote := ""

	if hub != nil {
		if hub.IsTextReady() {
			aiScore, aiTags, aiComment, err := s.evaluateWithAIHub(hub, in, ruleEval, recent)
			if err == nil {
				score = aiScore
				if aiComment != "" {
					comment = aiComment
				}
				if len(aiTags) > 0 {
					tags = mergeTags(ruleEval.Tags, aiTags)
				}
				source = "ai"
			} else {
				slot := hub.ResolveTextSlot()
				fallbackNote = "AI 调用失败已回退规则打分: " + aihub.SanitizeError(err.Error(), slot.APIKey)
				if len(fallbackNote) > 160 {
					fallbackNote = fallbackNote[:160]
				}
			}
		}
	} else if cfg.Enabled && strings.TrimSpace(cfg.BaseURL) != "" && strings.TrimSpace(cfg.APIKey) != "" {
		aiScore, aiTags, aiComment, err := s.evaluateWithAI(cfg, in, ruleEval, recent)
		if err == nil {
			score = aiScore
			if aiComment != "" {
				comment = aiComment
			}
			if len(aiTags) > 0 {
				tags = mergeTags(ruleEval.Tags, aiTags)
			}
			source = "ai"
		} else {
			fallbackNote = "AI 调用失败已回退规则打分: " + aihub.SanitizeError(err.Error(), cfg.APIKey)
			if len(fallbackNote) > 160 {
				fallbackNote = fallbackNote[:160]
			}
		}
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	bd := ruleEval.Breakdown
	rec := MatchRecord{
		ID:                 fmt.Sprintf("m_%d", time.Now().UnixNano()),
		Timestamp:          settledAt,
		MatchID:            strings.TrimSpace(in.MatchID),
		MatchSeq:           in.MatchSeq,
		MatchKey:           strings.TrimSpace(in.MatchKey),
		StartedAt:          startedAt,
		EndedAt:            endedAt,
		SettledAt:          settledAt,
		MapName:            fallbackText(in.MapName, "未知地图"),
		MapID:              strings.TrimSpace(in.MapID),
		Vehicle:            cleanVehicleName(in.Vehicle, in.GroundClass),
		GroundClass:        strings.TrimSpace(in.GroundClass),
		DurationSec:        durSec,
		AliveSec:           in.AliveSec,
		MaxLifeSec:         in.MaxLifeSec,
		CombatZoneSec:      in.CombatZoneSec,
		HoldZoneSec:        in.HoldZoneSec,
		PressureSurviveSec: in.PressureSurviveSec,
		CapPresenceSec:     in.CapPresenceSec,
		CapFlipNearby:      in.CapFlipNearby,
		DroneSec:           in.DroneSec,
		DroneDistanceM:     in.DroneDistanceM,
		DroneCombatSec:     in.DroneCombatSec,
		DistanceM:          in.DistanceM,
		MaxSpeedKmh:        in.MaxSpeedKmh,
		SelfDeaths:         in.SelfDeaths,
		HudKills:           in.HudKills,
		HudHitsTaken:       in.HudHitsTaken,
		HudHitsDealt:       in.HudHitsDealt,
		PeakCapLead:        in.PeakCapLead,
		HudDeaths:          in.HudDeaths,
		HudResult:          strings.TrimSpace(in.HudResult),
		SubModesUsed:       append([]string(nil), in.SubModesUsed...),
		NearbyAllyLosses:   in.NearbyAllyLosses,
		StrategyTier:       fallbackText(in.StrategyTier, "off"),
		Score:              score,
		Source:             source,
		Confidence:         ruleEval.Confidence,
		Breakdown:          &bd,
		Tags:               tags,
		Comment:            comment,
		FallbackNote:       fallbackNote,
		TrackPoints:        append([]TrackPoint(nil), in.TrackPoints...),
		AirEvents:          append([]AirCombatEvent(nil), in.AirEvents...),
		AirSummary:         in.AirSummary,
		Titles:             append([]MatchTitle(nil), in.Titles...),
	}

	// Idempotent deduplication against last 3 records
	dupIdx := -1
	startCheck := maxInt(0, len(s.records)-3)
	for i := len(s.records) - 1; i >= startCheck; i-- {
		ex := s.records[i]
		sameMatchID := rec.MatchID != "" && ex.MatchID == rec.MatchID
		sameKey := rec.MatchKey != "" && ex.MatchKey == rec.MatchKey
		sameWindow := strings.EqualFold(ex.MapName, rec.MapName) && abs64(effectiveEndedAt(ex)-rec.EndedAt) <= 15
		if sameMatchID || sameKey || sameWindow {
			dupIdx = i
			break
		}
	}

	if dupIdx >= 0 {
		ex := s.records[dupIdx]
		better := rec.DurationSec > ex.DurationSec || (rec.DurationSec == ex.DurationSec && rec.DistanceM > ex.DistanceM)
		if !better {
			cp := make([]MatchRecord, len(s.records))
			copy(cp, s.records)
			return ex, cp, ComputeSummary(cp), nil
		}
		rec.ID = ex.ID
		rec.ManualResult = ex.ManualResult
		rec.ManualNote = ex.ManualNote
		if rec.MapID == "" {
			rec.MapID = ex.MapID
		}
		if len(rec.TrackPoints) == 0 && len(ex.TrackPoints) > 0 {
			rec.TrackPoints = ex.TrackPoints
		}
		if len(rec.AirEvents) == 0 && len(ex.AirEvents) > 0 {
			rec.AirEvents = ex.AirEvents
			if rec.AirSummary == nil {
				rec.AirSummary = ex.AirSummary
			}
		}
		if rec.AirSummary == nil && ex.AirSummary != nil {
			rec.AirSummary = ex.AirSummary
		}
		if len(rec.Titles) == 0 && len(ex.Titles) > 0 {
			rec.Titles = ex.Titles
		}
		s.records[dupIdx] = rec
		for i := dupIdx; i < len(s.records); i++ {
			if i == 0 {
				s.records[i].Delta = 0
			} else {
				s.records[i].Delta = s.records[i].Score - s.records[i-1].Score
			}
		}
		rec = s.records[dupIdx]
	} else {
		if len(s.records) > 0 {
			rec.Delta = rec.Score - s.records[len(s.records)-1].Score
		}
		s.records = append(s.records, rec)
		if len(s.records) > MaxHistoryRecords {
			s.records = append([]MatchRecord(nil), s.records[len(s.records)-MaxHistoryRecords:]...)
		}
	}

	err := writeJSONAtomic(s.historyPath, s.records)
	cp := make([]MatchRecord, len(s.records))
	copy(cp, s.records)
	return rec, cp, ComputeSummary(cp), err
}

func truncateRunes(s string, maxRunes int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= maxRunes {
		return s
	}
	rs := []rune(s)
	return string(rs[:maxRunes])
}

func (s *Store) AnnotateMatch(id, manualResult, manualNote string) (MatchRecord, []MatchRecord, Summary, error) {
	id = strings.TrimSpace(id)
	res := strings.ToLower(strings.TrimSpace(manualResult))
	if res != "" && res != "win" && res != "loss" {
		return MatchRecord{}, nil, Summary{}, fmt.Errorf("invalid manual_result: %s", manualResult)
	}
	note := truncateRunes(manualNote, 80)

	s.mu.Lock()
	defer s.mu.Unlock()

	foundIdx := -1
	for i := range s.records {
		if s.records[i].ID == id {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		return MatchRecord{}, nil, Summary{}, fmt.Errorf("record not found: %s", id)
	}

	s.records[foundIdx].ManualResult = res
	s.records[foundIdx].ManualNote = note
	if err := writeJSONAtomic(s.historyPath, s.records); err != nil {
		return MatchRecord{}, nil, Summary{}, err
	}
	cp := make([]MatchRecord, len(s.records))
	copy(cp, s.records)
	return s.records[foundIdx], cp, ComputeSummary(cp), nil
}
