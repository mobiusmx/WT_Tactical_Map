package intel

import "time"

// HudItem represents a single /hudmsg damage item (decoupled from wtclient.HudMsgItem).
type HudItem struct {
	ID     int     `json:"id"`
	Msg    string  `json:"msg"`
	Sender string  `json:"sender"`
	Enemy  bool    `json:"enemy"`
	Mode   string  `json:"mode"`
	Time   float64 `json:"time"`
}

// FrameInput carries a read-only frame observation into the intel tracker.
type FrameInput struct {
	Now                  time.Time
	MatchID              string
	InMatch              bool
	MatchEnding          bool
	MapInfo              map[string]any
	Objects              []map[string]any
	HudDamage            []HudItem
	ConfiguredOwner      string
	SelfDeathCount       int
	LatestSelfDeathModel string
	HudKills             int
}

// ParsedEventKind classifies a parsed hudmsg line with resolved polarity (backward-compatible).
type ParsedEventKind string

const (
	EventEnemyKillAlly   ParsedEventKind = "enemy_kill_ally"
	EventAllyKillEnemy   ParsedEventKind = "ally_kill_enemy"
	EventEnemyDamageAlly ParsedEventKind = "enemy_damage_ally"
	EventAllyDamageEnemy ParsedEventKind = "ally_damage_enemy"
	EventEnemyCrash      ParsedEventKind = "enemy_crash"
	EventAllyCrash       ParsedEventKind = "ally_crash"
	EventUnknown         ParsedEventKind = "unknown"
)

// ParsedActionKind separates the combat verb action from faction polarity.
type ParsedActionKind string

const (
	ActionUnknown ParsedActionKind = "unknown"
	ActionKill    ParsedActionKind = "kill"
	ActionDamage  ParsedActionKind = "damage"
	ActionCrash   ParsedActionKind = "crash"
)

// FactionHint indicates any explicit polarity signal present in the raw hudmsg item.
type FactionHint string

const (
	HintUnknown     FactionHint = "unknown"
	HintKillerEnemy FactionHint = "killer_enemy"
	HintKillerAlly  FactionHint = "killer_ally"
	HintActorEnemy  FactionHint = "actor_enemy"
	HintActorAlly   FactionHint = "actor_ally"
)

// ParsedHudEvent is the structured result of parsing one hudmsg line.
type ParsedHudEvent struct {
	Kind          ParsedEventKind
	Action        ParsedActionKind
	FactionHint   FactionHint
	KillerName    string
	KillerVehicle string
	VictimName    string
	VictimVehicle string
	Weapon        string
	IsAirVerb     bool
	KillerIsAir   bool
	VictimIsAir   bool
	RawMsg        string
	HudID         int
}

// KillChainNode represents one anchored kill event along an enemy's kill chain.
type KillChainNode struct {
	X             float64      `json:"x"`
	Y             float64      `json:"y"`
	Time          float64      `json:"time"`
	TimeMs        int64        `json:"time_ms"`
	VictimName    string       `json:"victimName,omitempty"`
	VictimVehicle string       `json:"victimVehicle"`
	Confidence    string       `json:"confidence"` // "high" | "low" | "converged"
	Candidates    [][2]float64 `json:"candidates,omitempty"`
}

// SpottedRef records the nearest recent spotted/blinking enemy map dot for calibration.
type SpottedRef struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	TimeMs int64   `json:"time_ms"`
	Blink  bool    `json:"blink"`
}

// EnemyRecord tracks an individual enemy player's dynamic roster profile in the current match.
type EnemyRecord struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	VehiclesHistory  []string        `json:"vehiclesHistory"`
	CurrentVehicle   string          `json:"currentVehicle"`
	IsAlive          bool            `json:"isAlive"`
	IsAirUnit        bool            `json:"isAirUnit"`
	Kills            int             `json:"kills"`
	Deaths           int             `json:"deaths"`
	CurrentLifeKills int             `json:"currentLifeKills"`
	LastActionTime   float64         `json:"lastActionTime"`
	LastActionTimeMs int64           `json:"lastActionTimeMs"`
	LastKillTimeMs   int64           `json:"lastKillTimeMs"`
	KillChain        []KillChainNode `json:"killChain"`
	HistoryKillChain []KillChainNode `json:"historyKillChain"`
	LastSpottedRef   *SpottedRef     `json:"lastSpottedRef,omitempty"`
}

// IntelSnapshot is the read-only payload broadcast to frontend clients.
type IntelSnapshot struct {
	Enabled            bool             `json:"enabled"`
	Version            int64            `json:"version"`
	MatchID            string           `json:"match_id"`
	InMatch            bool             `json:"in_match"`
	UpdatedAtMs        int64            `json:"updated_at_ms"`
	RawDmgReceived     int              `json:"raw_dmg_received"`
	ParsedEvents       int              `json:"parsed_events"`
	PendingEventsCount int              `json:"pending_events_count"`
	MockActive         bool             `json:"mock_active"`
	MockStage          string           `json:"mock_stage,omitempty"`
	MockProgress       int              `json:"mock_progress,omitempty"`
	MockObjects        []map[string]any `json:"mock_objects,omitempty"`
	ActiveAirCount     int              `json:"active_air_count"`
	ActiveAliveCount   int              `json:"active_alive_count"`
	Enemies            []EnemyRecord    `json:"enemies"`
}

// IntelLogEntry records one captured /hudmsg damage item and its live parse/faction/coordinate resolution status.
type IntelLogEntry struct {
	HudID         int      `json:"hud_id"`
	TimeMs        int64    `json:"time_ms"`
	RawMsg        string   `json:"raw_msg"`
	Action        string   `json:"action"`
	KillerName    string   `json:"killer_name,omitempty"`
	KillerVehicle string   `json:"killer_vehicle,omitempty"`
	Weapon        string   `json:"weapon,omitempty"`
	VictimName    string   `json:"victim_name,omitempty"`
	VictimVehicle string   `json:"victim_vehicle,omitempty"`
	FactionStatus string   `json:"faction_status"` // enemy_kill_ally | ally_kill_enemy | enemy_damage_ally | ally_damage_enemy | enemy_crash | ally_crash | teamkill | pending | unparsed
	CoordStatus   string   `json:"coord_status"`   // anchored_high | anchored_low | anchored_converged | waiting | missed | na
	CoordX        *float64 `json:"coord_x,omitempty"`
	CoordY        *float64 `json:"coord_y,omitempty"`
}

// IntelDiagnostics exposes lightweight in-memory troubleshooting counters via /api/debug/intel_diag.
type IntelDiagnostics struct {
	Enabled                  bool            `json:"enabled"`
	MatchID                  string          `json:"match_id"`
	InMatch                  bool            `json:"in_match"`
	RawDmgReceived           int             `json:"rawDmgReceived"`
	ParsedEvents             int             `json:"parsedEvents"`
	AnchoredKillsCount       int             `json:"anchoredKillsCount"`
	UnparsedSamples          []string        `json:"unparsedSamples"`
	UnresolvedFactionSamples []string        `json:"unresolvedFactionSamples"`
	RecentLogs               []IntelLogEntry `json:"recentLogs"`
	KnownFriendliesCount     int             `json:"knownFriendliesCount"`
	KnownEnemiesCount        int             `json:"knownEnemiesCount"`
	PendingEventsCount       int             `json:"pendingEventsCount"`
	TrackedAlliesCount       int             `json:"trackedAlliesCount"`
	DisappearBufCount        int             `json:"disappearBufCount"`
}

// AirLookupFunc optionally resolves whether a vehicle name is an air unit via external offline data.
type AirLookupFunc func(vehicleName string) (isAir bool, known bool)
