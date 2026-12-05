package airloadout

// LoadoutPreset defines one missile/weapon envelope configuration for an aircraft.
type LoadoutPreset struct {
	ID            string   `json:"id"`
	Name          string   `json:"name"`
	InnerRadiusM  int      `json:"inner_radius_m"`
	OuterRadiusM  int      `json:"outer_radius_m"`
	InnerLabel    string   `json:"inner_label,omitempty"`
	OuterLabel    string   `json:"outer_label,omitempty"`
	Note          string   `json:"note,omitempty"`
	MissileIDs    []string `json:"missile_ids,omitempty"`
	BombIDs       []string `json:"bomb_ids,omitempty"`
	DefaultBombID string   `json:"default_bomb_id,omitempty"`
}

// AircraftEntry represents an aircraft and its missile envelope presets.
type AircraftEntry struct {
	ModelKey    string          `json:"model_key"`
	DisplayName string          `json:"display_name"`
	Nation      string          `json:"nation,omitempty"`
	Aliases     []string        `json:"aliases,omitempty"`
	Presets     []LoadoutPreset `json:"presets"`
	Source      string          `json:"source,omitempty"` // "user" | "builtin" | "fallback"
	UpdatedAt   int64           `json:"updated_at,omitempty"`
}

// ResolvedAirEnvelope is attached to /api/state when in fixed-wing Air mode.
type ResolvedAirEnvelope struct {
	ModelKey          string          `json:"model_key"`
	DisplayName       string          `json:"display_name"`
	Source            string          `json:"source"` // "offline_physics" | "user" | "builtin" | "fallback"
	TierLabel         string          `json:"tier_label"`
	ActivePresetID    string          `json:"active_preset_id"`
	ActivePreset      LoadoutPreset   `json:"active_preset"`
	Presets           []LoadoutPreset `json:"presets"`
	PhysicsEnvelope   any             `json:"physics_envelope,omitempty"`
	AvailableMissiles any             `json:"available_missiles,omitempty"`
	EnvelopeMode      string          `json:"envelope_mode,omitempty"` // "own" | "threat"
	ThreatMissileID   string          `json:"threat_missile_id,omitempty"`
}

// UserLibraryFile is persisted to user_extensions/air_loadouts.json.
type UserLibraryFile struct {
	Version  int                      `json:"version"`
	Aircraft map[string]AircraftEntry `json:"aircraft"`
}

type UpsertPresetInput struct {
	ModelKey      string   `json:"model_key"`
	DisplayName   string   `json:"display_name"`
	PresetID      string   `json:"preset_id"`
	PresetName    string   `json:"preset_name"`
	InnerRadiusM  int      `json:"inner_radius_m"`
	OuterRadiusM  int      `json:"outer_radius_m"`
	InnerLabel    string   `json:"inner_label"`
	OuterLabel    string   `json:"outer_label"`
	Note          string   `json:"note"`
	MissileIDs    []string `json:"missile_ids,omitempty"`
	BombIDs       []string `json:"bomb_ids,omitempty"`
	DefaultBombID string   `json:"default_bomb_id,omitempty"`
}

type DeletePresetInput struct {
	ModelKey string `json:"model_key"`
	PresetID string `json:"preset_id"`
}

type VisionExtractResult struct {
	ModelKey     string `json:"model_key"`
	DisplayName  string `json:"display_name"`
	PresetName   string `json:"preset_name"`
	InnerLabel   string `json:"inner_label"`
	OuterLabel   string `json:"outer_label"`
	InnerRadiusM int    `json:"inner_radius_m"`
	OuterRadiusM int    `json:"outer_radius_m"`
	Confidence   string `json:"confidence"`
	Note         string `json:"note"`
	RawModel     string `json:"raw_model,omitempty"`
}
