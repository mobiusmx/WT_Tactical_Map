package offlinedata

import (
	"math"
	"strings"
)

// ModuleLoadStat records load outcome and timing for a single offline dataset.
type ModuleLoadStat struct {
	Loaded bool   `json:"loaded"`
	Count  int    `json:"count"`
	LoadMs int64  `json:"load_ms"`
	Error  string `json:"error,omitempty"`
}

// LoadStats aggregates startup load timings for all offline assets.
type LoadStats struct {
	DataDir          string         `json:"data_dir"`
	TotalLoadMs      int64          `json:"total_load_ms"`
	AircraftSpecs    ModuleLoadStat `json:"aircraft_specs"`
	MissilesIndex    ModuleLoadStat `json:"missiles_index"`
	AircraftMissiles ModuleLoadStat `json:"aircraft_missiles"`
	BombsPhysics     ModuleLoadStat `json:"bombs_physics"`
	AircraftBombs    ModuleLoadStat `json:"aircraft_bombs"`
	TerrainIndex     ModuleLoadStat `json:"terrain_index"`
	CanopyIndex      ModuleLoadStat `json:"canopy_index"`
	CanopyForestMaps int            `json:"canopy_forest_maps"`
}

// AircraftSpec mirrors an entry in data/aircraft_specs.json.
type AircraftSpec struct {
	ModelKey             string   `json:"model_key"`
	RawID                string   `json:"raw_id"`
	Aliases              []string `json:"aliases,omitempty"`
	Category             string   `json:"category"` // "fixed_wing" | "helicopter"
	Role                 string   `json:"role"`
	Country              string   `json:"country"`
	NameEn               string   `json:"name_en"`
	NameZh               string   `json:"name_zh"`
	EmptyMassKg          float64  `json:"empty_mass_kg"`
	MaxTakeoffMassKg     float64  `json:"max_takeoff_mass_kg"`
	WingAreaM2           float64  `json:"wing_area_m2"`
	MaxGPos              float64  `json:"max_g_pos"`
	StallSpeedKmh        float64  `json:"stall_speed_kmh"`
	RefPulloutG          float64  `json:"ref_pullout_g"`
	RefTurnRadiusM       float64  `json:"ref_turn_radius_m"`
	HasRWR               bool     `json:"has_rwr"`
	RadarMaxRangeKm      float64  `json:"radar_max_range_km"`
	HasCountermeasures   bool     `json:"has_countermeasures"`
	CountermeasuresCount int      `json:"countermeasures_count"`
	BrRB                 float64  `json:"br_rb"`
	EngineType           string   `json:"engine_type,omitempty"`
	WaterRedlineC        float64  `json:"water_redline_c,omitempty"`
	OilRedlineC          float64  `json:"oil_redline_c,omitempty"`
	EngineRedlineC       float64  `json:"engine_redline_c,omitempty"`
	HasRetractGear       *bool    `json:"retractable_gear,omitempty"`
}

// MissileMeta mirrors an entry in data/missiles_index.json.
type MissileMeta struct {
	MissileID         string  `json:"missile_id"`
	NameEn            string  `json:"name_en"`
	NameZh            string  `json:"name_zh"`
	GuidanceType      string  `json:"guidance_type"`
	AllAspect         bool    `json:"all_aspect"`
	HasIRCCM          bool    `json:"has_irccm"`
	HasDL             bool    `json:"has_dl"`
	HasIOG            bool    `json:"has_iog"`
	LoadFactorMaxG    float64 `json:"load_factor_max_g"`
	EnvelopeFile      string  `json:"envelope_file"`
	SlM09HeadRMaxM    float64 `json:"sl_m09_head_r_max_m"`
	Hi6kM11HeadRMaxM  float64 `json:"hi6k_m11_head_r_max_m"`
}

// AircraftMissileRef describes one missile carried by an aircraft.
type AircraftMissileRef struct {
	ID           string `json:"id"`
	NameEn       string `json:"name_en"`
	NameZh       string `json:"name_zh"`
	GuidanceType string `json:"guidance_type"`
}

// AircraftMissileEntry mirrors an entry in data/aircraft_missiles_map.json.
type AircraftMissileEntry struct {
	ModelKey string               `json:"model_key"`
	RawID    string               `json:"raw_id"`
	Aliases  []string             `json:"aliases,omitempty"`
	NameEn   string               `json:"name_en"`
	NameZh   string               `json:"name_zh"`
	Country  string               `json:"country"`
	Missiles []AircraftMissileRef `json:"missiles"`
}

// BombSpec mirrors an entry in data/bombs_physics.json.
type BombSpec struct {
	BombID             string    `json:"bomb_id"`
	BlkPath            string    `json:"blk_path"`
	NameEn             string    `json:"name_en"`
	NameZh             string    `json:"name_zh"`
	Category           string    `json:"category"` // "conventional" | "retarded" | "guided"
	GuidanceType       *string   `json:"guidance_type"`
	IsGlideBomb        bool      `json:"is_glide_bomb"`
	BulletType         string    `json:"bullet_type"`
	IconType           string    `json:"icon_type"`
	MassKg             float64   `json:"mass_kg"`
	ExplosiveMassKg    float64   `json:"explosive_mass_kg"`
	ExplosiveType      string    `json:"explosive_type"`
	TntEquivalentKg    float64   `json:"tnt_equivalent_kg"`
	CaliberM           float64   `json:"caliber_m"`
	LengthM            float64   `json:"length_m"`
	DragCx             float64   `json:"drag_cx"`
	CxK                *float64  `json:"cx_k"`
	BrakeCxK           *float64  `json:"brake_cx_k"`
	BrakeTimeS         []float64 `json:"brake_time_s"`
	BrakeArmM          *float64  `json:"brake_arm_m"`
	DistFromCmToStabM  float64   `json:"dist_from_cm_to_stab_m"`
	WingAreaMult       *float64  `json:"wing_area_mult"`
}

// AircraftBombRef describes one bomb carried by an aircraft in data/aircraft_bombs_map.json.
type AircraftBombRef struct {
	ID       string `json:"id"`
	NameEn   string `json:"name_en"`
	NameZh   string `json:"name_zh"`
	Category string `json:"category"`
}

// AircraftBombEntry mirrors an entry in data/aircraft_bombs_map.json.
type AircraftBombEntry struct {
	ModelKey string            `json:"model_key"`
	RawID    string            `json:"raw_id"`
	Aliases  []string          `json:"aliases,omitempty"`
	NameEn   string            `json:"name_en"`
	NameZh   string            `json:"name_zh"`
	Country  string            `json:"country"`
	Bombs    []AircraftBombRef `json:"bombs"`
}

// SectorPoint represents one interpolated angular sector (0=head-on, 90=right beam, 180=tail).
type SectorPoint struct {
	AngleDeg int     `json:"angle_deg"`
	RMaxM    float64 `json:"r_max_m"`
	RNezM    float64 `json:"r_nez_m"`
	RMinM    float64 `json:"r_min_m"`
}

// PhysicsEnvelope is the real-time bilinearly interpolated 24-sector missile envelope.
type PhysicsEnvelope struct {
	MissileID     string        `json:"missile_id"`
	NameEn        string        `json:"name_en"`
	NameZh        string        `json:"name_zh"`
	DisplayName   string        `json:"display_name"`
	GuidanceType  string        `json:"guidance_type"`
	AllAspect     bool          `json:"all_aspect"`
	HasIRCCM      bool          `json:"has_irccm"`
	HasDL         bool          `json:"has_dl"`
	HasIOG        bool          `json:"has_iog"`
	Role          string        `json:"role"` // "own" | "threat"
	AltM          float64       `json:"alt_m"`
	Mach          float64       `json:"mach"`
	HeadOnRMaxM   int           `json:"head_on_r_max_m"`
	HeadOnRNezM   int           `json:"head_on_r_nez_m"`
	Sectors       []SectorPoint `json:"sectors"`
}

// TerrainMapEntry mirrors a map record in data/terrain/terrain_index.json.
type TerrainMapEntry struct {
	LevelID         string      `json:"level_id"`
	NameZh          string      `json:"name_zh"`
	NameEn          string      `json:"name_en"`
	Source          string      `json:"source"`
	File            string      `json:"file"`
	FileSizeBytes   int64       `json:"file_size_bytes"`
	GridW           int         `json:"grid_w"`
	GridH           int         `json:"grid_h"`
	WorldMinX       float64     `json:"world_min_x"`
	WorldMinZ       float64     `json:"world_min_z"`
	WorldMaxX       float64     `json:"world_max_x"`
	WorldMaxZ       float64     `json:"world_max_z"`
	MinHM           float64     `json:"min_h_m"`
	MaxHM           float64     `json:"max_h_m"`
	WaterLevelM     float64     `json:"water_level_m"`
	TankMapCoord    [][]float64 `json:"tankMapCoord"`
	TankGridSteps   []float64   `json:"tankGridSteps"`
	TankGridZero    []float64   `json:"tankGridZero"`
	MapCoord        [][]float64 `json:"mapCoord"`
	GridSteps       []float64   `json:"gridSteps"`
	GridZero        []float64   `json:"gridZero"`
	MinimapDHash        string      `json:"minimap_dhash"`
	TankMinimapHash     string      `json:"tank_minimap_dhash"`
	AirMinimapHash      string      `json:"air_minimap_dhash"`
	CanopyFile          string      `json:"canopy_file,omitempty"`
	CanopyFileSizeBytes int64       `json:"canopy_file_size_bytes,omitempty"`
	CanopyW             int         `json:"canopy_w,omitempty"`
	CanopyH             int         `json:"canopy_h,omitempty"`
	CanopyScaleM        float64     `json:"canopy_scale_m,omitempty"`
	CanopyMaxM          float64     `json:"canopy_max_m,omitempty"`
	CanopyMeanForestM   float64     `json:"canopy_mean_forest_m,omitempty"`
	CanopyForestPct     float64     `json:"canopy_forest_pct,omitempty"`
	CanopyStatus        string      `json:"canopy_status,omitempty"`
}

// TerrainMatch summarizes the matched offline terrain map for /api/state.
type TerrainMatch struct {
	LevelID         string  `json:"level_id"`
	NameZh          string  `json:"name_zh"`
	NameEn          string  `json:"name_en"`
	MatchMethod     string  `json:"match_method"` // "coord_unique" | "coord+dhash" | "dhash_only"
	HammingDist     int     `json:"hamming_dist"`
	HmapLoaded      bool    `json:"hmap_loaded"`
	CanopyLoaded    bool    `json:"canopy_loaded"`
	CanopyMaxM      float64 `json:"canopy_max_m"`
	CanopyForestPct float64 `json:"canopy_forest_pct"`
	MinHM           float64 `json:"min_h_m"`
	MaxHM           float64 `json:"max_h_m"`
	WaterLevelM     float64 `json:"water_level_m"`
}

var countryPrefixes = []string{
	"ussr_", "germ_", "usa_", "gbr_", "jpn_", "chn_", "ita_", "fra_", "swe_", "isr_",
	"us_", "ger_", "uk_", "jp_", "cn_", "it_", "fr_", "sw_", "il_",
}

func cleanText(s string) string {
	s = strings.ReplaceAll(s, "\u200b", "")
	s = strings.ReplaceAll(s, "\ufeff", "")
	return strings.TrimSpace(s)
}

// NormalizeKey canonicalizes aircraft or missile model identifiers for matching.
func NormalizeKey(raw string) string {
	s := strings.ToLower(cleanText(raw))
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

func stripCountryPrefix(normKey string) string {
	for _, p := range countryPrefixes {
		if strings.HasPrefix(normKey, p) && len(normKey) > len(p) {
			return normKey[len(p):]
		}
	}
	return normKey
}

// SpeedOfSound returns standard ISA speed of sound (m/s) at altitude altM.
func SpeedOfSound(altM float64) float64 {
	if altM < 0 {
		altM = 0
	}
	if altM > 11000 {
		return 295.07
	}
	tempK := 288.15 - 0.0065*altM
	return math.Sqrt(1.4 * 287.05287 * tempK)
}
