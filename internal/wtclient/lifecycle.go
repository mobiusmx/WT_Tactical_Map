package wtclient

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strings"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

type MatchState string

const (
	MatchStandby     MatchState = "standby"
	MatchActive      MatchState = "active"
	MatchGracePeriod MatchState = "grace_period"
	MatchSettling    MatchState = "settling"
)

type PlayerLifeState string

const (
	PlayerWaitingSpawn PlayerLifeState = "waiting_spawn"
	PlayerAlive        PlayerLifeState = "alive"
	PlayerPendingDead  PlayerLifeState = "pending_dead"
	PlayerDead         PlayerLifeState = "dead"
)

type VehicleSubMode string

const (
	SubModeGround VehicleSubMode = "ground"
	SubModeHeli   VehicleSubMode = "heli"
	SubModeAir    VehicleSubMode = "air"
)

const (
	GracePeriodDuration       = 40 * time.Second
	OverlayHideExitDuration   = 1800 * time.Millisecond
	MatchSettleExitDuration   = 7000 * time.Millisecond
	MapObjFrozenExitDuration  = 2000 * time.Millisecond
	LostLinkExitDuration      = 25 * time.Second
	OfflineExitDuration       = 3000 * time.Millisecond
	SelfDeathConfirmDuration  = 2000 * time.Millisecond
	SelfDeathFallbackDuration = SelfDeathConfirmDuration
	RespawnConfirmDuration    = 3000 * time.Millisecond
	SelfDeathDedupWindow      = 10 * time.Second
)

type HudMsgItem struct {
	ID     int     `json:"id"`
	Msg    string  `json:"msg"`
	Sender string  `json:"sender"`
	Enemy  bool    `json:"enemy"`
	Mode   string  `json:"mode"`
	Time   float64 `json:"time"`
}

type HudMsgResponse struct {
	Events []HudMsgItem `json:"events"`
	Damage []HudMsgItem `json:"damage"`
}

type SelfDeathEvent struct {
	Seq       int      `json:"seq"`
	Source    string   `json:"source"`
	X         *float64 `json:"x,omitempty"`
	Y         *float64 `json:"y,omitempty"`
	OffMap    bool     `json:"off_map,omitempty"`
	Model     string   `json:"model,omitempty"`
	SubMode   string   `json:"sub_mode"`
	Timestamp float64  `json:"timestamp"`
	HudMsgID  int      `json:"hudmsg_id,omitempty"`
	Message   string   `json:"message,omitempty"`
}

type AllyDeathHudEvent struct {
	ID          int    `json:"id"`
	TimestampMs int64  `json:"ts_ms"`
	Message     string `json:"msg"`
}

type EndedMatchSnapshot struct {
	MatchID      string   `json:"match_id"`
	MatchSeq     int      `json:"match_seq"`
	StartedAt    int64    `json:"started_at"`
	EndedAt      int64    `json:"ended_at"`
	MapID        string   `json:"map_id,omitempty"`
	MapSignature string   `json:"map_signature,omitempty"`
	SelfDeaths   int      `json:"self_deaths"`
	HudKills     int      `json:"hud_kills"`
	HudResult    string   `json:"hud_result,omitempty"`
	SubModesUsed []string `json:"sub_modes_used,omitempty"`
	EndReason    string   `json:"end_reason"`
}

type LifecycleInput struct {
	Now             time.Time
	MapInfo         map[string]any
	MapInfoValid    bool
	MatchedMapID    string
	MapSignature    string
	Objects         []map[string]any
	Indicators      map[string]any
	StateData       map[string]any
	Telemetry       map[string]any
	HudResp          *HudMsgResponse
	HudPolled        bool
	ConfiguredOwner       string
	HostOffline           bool
	HostOfflineSince      time.Time
	ExplicitExitConfirmed bool
	ExplicitExitReason    string
	LinkLost              bool
	TelemetryError        bool
}

var (
	uavPattern = regexp.MustCompile(`(?i)(uav|ucav|drone|recon_micro|micro_uav|scout_uav|mq[_-]?1|mq[_-]?9|predator|reaper|orion|wing[_-]?loong|wingloong|forpost|lancet|switchblade|bayraktar|tb2|hermes|korsar|granat|orlan)`)
	heliModelPattern = regexp.MustCompile(`(?i)(?:(?:^|[_/-])(?:ah|uh|oh|mh|ch|mi|ka|wz|hk)[_-]|(?:^|[_/-])z[_-](?:9|10|11|19)(?:$|[_/-]|[a-z])|(?:^|[_/-])sa[_-]?3\d{1,2}|(?:^|[_/-])(?:bo[_-]?105|ec[_-]?665|h[_-]?34|a[_-]?129|t[_-]?129|g[_-]?lynx|ab[_-]?205|apache|cobra|huey|hind|hokum|havoc|alligator|lynx|rooivalk|alouette|gazelle|wasp|wessex|little[_-]?bird|heli(?:copter)?)(?:$|[_/-]|[0-9])|(?:^|[_/-])tiger[_-]?(?:had|hap|uht|h)(?:$|[_/-])|^tiger$)`)
	airIconPattern   = regexp.MustCompile(`(?i)(fighter|bomber|assault|attacker|interceptor|plane|aircraft)`)
	nukePattern      = regexp.MustCompile(`(?i)(_nuke|nuclear)`)

	cnSelfDeathPatterns = []string{
		"你已离开载具", "你离开了自己的载具", "你的载具被摧毁", "你的载具已被摧毁", "你的乘员已被击昏",
		"你坠毁", "你已坠毁", "你已阵亡", "你摔毁", "你坠海", "你被击落", "你被击毁", "你被摧毁", "你被烧毁", "你被炸毁",
	}
	enSelfDeathPatterns = []string{
		"you left your vehicle", "you were destroyed", "you have been destroyed",
		"you crashed", "you drowned", "you burned down",
		"you have been shot down", "you were shot down", "your vehicle was destroyed",
		"your vehicle has been destroyed", "your crew was knocked out",
		"you were killed by", "you were destroyed by",
	}
	cnPlayerKillPatterns = []string{"你击毁了", "你摧毁了", "你击落了", "击毁了"}
	enPlayerKillPatterns = []string{"you destroyed", "you shot down"}
	cnVictoryPatterns    = []string{"任务完成", "战斗胜利", "我方胜利"}
	enVictoryPatterns    = []string{"mission accomplished", "victory"}
	cnDefeatPatterns     = []string{"任务失败", "战斗失败", "我方失败"}
	enDefeatPatterns     = []string{"mission failed", "defeat"}
	allyDeathKeywords    = []string{
		"destroyed", "shot down", "crashed", "left the vehicle", "bailed out", "burned down", "drowned",
		"击毁", "摧毁", "击落", "坠毁", "离开载具", "跳伞", "烧毁", "坠海", "阵亡",
	}
)

// IsUAVVehicle reports whether a vehicle type string or map object represents a recon/attack UAV.
func IsUAVVehicle(vehicleType string, obj map[string]any) bool {
	if obj != nil {
		if b, ok := obj["is_uav"].(bool); ok && b {
			return true
		}
	}
	var parts []string
	if strings.TrimSpace(vehicleType) != "" {
		parts = append(parts, vehicleType)
	}
	if obj != nil {
		for _, k := range []string{"type", "icon", "name", "shortName"} {
			if s, ok := obj[k].(string); ok && strings.TrimSpace(s) != "" {
				parts = append(parts, s)
			}
		}
	}
	if len(parts) == 0 {
		return false
	}
	return uavPattern.MatchString(strings.Join(parts, " "))
}

// IsUAVObject reports whether a map object is a UAV.
func IsUAVObject(obj map[string]any) bool {
	return IsUAVVehicle("", obj)
}

// DetectVehicleSubMode determines ground / heli / air / isNuke / isUAV from live 8111 telemetry.
func DetectVehicleSubMode(indicators, stateData, playerObj, telemetry map[string]any) (subMode VehicleSubMode, isNuke bool, isUAV bool) {
	vehType, _ := telemetry["vehicle_type"].(string)
	if vehType == "" && indicators != nil {
		vehType, _ = indicators["type"].(string)
	}
	army, _ := telemetry["army"].(string)
	if army == "" && indicators != nil {
		army, _ = indicators["army"].(string)
	}
	armyLow := strings.ToLower(strings.TrimSpace(army))
	vehLow := strings.ToLower(strings.TrimSpace(vehType))

	isUAV = IsUAVVehicle(vehType, playerObj)
	isNuke = nukePattern.MatchString(vehLow)

	pTypeLow := ""
	pIconLow := ""
	if playerObj != nil {
		if s, ok := playerObj["type"].(string); ok {
			pTypeLow = strings.ToLower(strings.TrimSpace(s))
		}
		if s, ok := playerObj["icon"].(string); ok {
			pIconLow = strings.ToLower(strings.TrimSpace(s))
		}
	}

	// Priority 1: /map_obj.json player icon/type ("Fighter"/"Bomber"/"Assault" -> fixed-wing, "Helicopter" -> heli)
	if !isUAV {
		switch pTypeLow {
		case "fighter", "bomber", "assault", "attacker", "interceptor":
			return SubModeAir, isNuke, false
		case "helicopter":
			return SubModeHeli, isNuke, false
		}
	}
	if pTypeLow == "helicopter" || strings.Contains(pIconLow, "heli") {
		return SubModeHeli, isNuke, isUAV
	}

	// Priority 1.5: Offline aircraft_specs.json exact category ("helicopter" / "fixed_wing")
	if !isUAV && telemetry != nil && armyLow != "tank" && pTypeLow != "ground_model" && pTypeLow != "tank" {
		if spec, ok := telemetry["aircraft_spec"].(*offlinedata.AircraftSpec); ok && spec != nil {
			switch spec.Category {
			case "helicopter":
				return SubModeHeli, isNuke, false
			case "fixed_wing":
				return SubModeAir, isNuke, false
			}
		}
	}

	// Priority 2: /indicators helicopter-exclusive instruments (NOT radio_altitude / prop_pitch) & heli model code
	hasHeliIndicator := false
	if indicators != nil {
		for _, k := range []string{"rotor_rpm", "collective", "collective_pitch", "rpm_rotor", "rotor_pitch", "cyclic_pitch"} {
			if _, ok := indicators[k]; ok {
				hasHeliIndicator = true
				break
			}
		}
	}

	isHeliModel := heliModelPattern.MatchString(vehLow)
	if strings.Contains(armyLow, "heli") ||
		((strings.Contains(armyLow, "air") || pTypeLow == "aircraft" || (stateData != nil && stateData["valid"] == true)) &&
			(hasHeliIndicator || isHeliModel)) {
		return SubModeHeli, isNuke, isUAV
	}

	hasFixedWingState := false
	if stateData != nil {
		if v, ok := stateData["valid"].(bool); ok && v {
			for _, k := range []string{"IAS, km/h", "AoA, deg", "Mach", "M", "aileron, %", "flaps, %"} {
				if _, exists := stateData[k]; exists {
					hasFixedWingState = true
					break
				}
			}
		}
	}

	if !isUAV && (isNuke || strings.Contains(armyLow, "air") || pTypeLow == "aircraft" || airIconPattern.MatchString(pIconLow) || hasFixedWingState) {
		return SubModeAir, isNuke, false
	}

	return SubModeGround, isNuke, isUAV
}

func canonicalPairStr(v any) string {
	arr, ok := v.([]any)
	if !ok {
		if fArr, ok2 := v.([]float64); ok2 && len(fArr) >= 2 {
			return fmt.Sprintf("%d,%d", int(math.Round(fArr[0])), int(math.Round(fArr[1])))
		}
		return ""
	}
	if len(arr) < 2 {
		return ""
	}
	f0, ok0 := toFloat(arr[0])
	f1, ok1 := toFloat(arr[1])
	if !ok0 || !ok1 {
		return ""
	}
	return fmt.Sprintf("%d,%d", int(math.Round(f0)), int(math.Round(f1)))
}

func extractQuantizedCaps(objects []map[string]any) []string {
	var out []string
	seen := map[string]bool{}
	for _, o := range objects {
		if o == nil {
			continue
		}
		role, _ := o["role"].(string)
		if role != "capture_zone" {
			tLow, _ := o["type"].(string)
			if !strings.Contains(strings.ToLower(tLow), "capture_zone") {
				continue
			}
		}
		x, okX := toFloat(o["x"])
		y, okY := toFloat(o["y"])
		if !okX || !okY {
			continue
		}
		key := fmt.Sprintf("%d,%d", int(math.Round(x*100)), int(math.Round(y*100)))
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func extractQuantizedAirfields(objects []map[string]any) []string {
	var out []string
	seen := map[string]bool{}
	for _, o := range objects {
		if o == nil {
			continue
		}
		role, _ := o["role"].(string)
		tLow, _ := o["type"].(string)
		if role != "airfield" && strings.ToLower(strings.TrimSpace(tLow)) != "airfield" {
			continue
		}
		var key string
		if sx, ok0 := toFloat(o["sx"]); ok0 {
			sy, _ := toFloat(o["sy"])
			ex, _ := toFloat(o["ex"])
			ey, _ := toFloat(o["ey"])
			key = fmt.Sprintf("%d,%d-%d,%d", int(math.Round(sx*100)), int(math.Round(sy*100)), int(math.Round(ex*100)), int(math.Round(ey*100)))
		} else if x, ok1 := toFloat(o["x"]); ok1 {
			y, _ := toFloat(o["y"])
			key = fmt.Sprintf("%d,%d", int(math.Round(x*100)), int(math.Round(y*100)))
		}
		if key != "" && !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func overlapRatio(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	setB := make(map[string]bool, len(b))
	for _, item := range b {
		setB[item] = true
	}
	hits := 0
	for _, item := range a {
		if setB[item] {
			hits++
		}
	}
	denom := len(a)
	if len(b) > denom {
		denom = len(b)
	}
	return float64(hits) / float64(denom)
}

// ComputeMatchID computes a stable match fingerprint excluding hud_type so switching
// between tank, helicopter, and aircraft inside the same match keeps the same ID.
func ComputeMatchID(mapInfo map[string]any, matchedMapID, mapSig string, objects []map[string]any) string {
	var gridSize, gridSteps, genStr string
	if mapInfo != nil {
		gridSize = canonicalPairStr(mapInfo["grid_size"])
		gridSteps = canonicalPairStr(mapInfo["grid_steps"])
		if g := mapInfo["map_generation"]; g != nil {
			genStr = fmt.Sprintf("%v", g)
		}
	}
	mapKey := strings.TrimSpace(matchedMapID)
	if mapKey == "" {
		mapKey = strings.TrimSpace(mapSig)
	}
	caps := extractQuantizedCaps(objects)
	afs := extractQuantizedAirfields(objects)

	canonical := fmt.Sprintf("grid=%s|steps=%s|map=%s|gen=%s|caps=%s|afs=%s",
		gridSize, gridSteps, mapKey, genStr, strings.Join(caps, ";"), strings.Join(afs, ";"))
	sum := sha256.Sum256([]byte(canonical))
	return "m_" + hex.EncodeToString(sum[:])[:16]
}

// MatchLifecycleFSM manages match identity, 40s respawn grace period, sub-mode switching,
// and dual-pipeline self vs ally death tracking.
type MatchLifecycleFSM struct {
	State           MatchState
	MatchID         string
	MatchSeq        int
	StartedAt       time.Time
	LastActiveAt    time.Time
	GraceStartedAt  time.Time
	OfflineSince    time.Time
	PlayerLife      PlayerLifeState
	EverAlive       bool
	SubMode         VehicleSubMode
	IsNuke          bool
	IsUAV           bool
	SubModesUsed    map[VehicleSubMode]bool
	PlayerName         string
	LastAlivePos         *[2]float64
	LastAliveModel       string
	LastAliveOutOfBounds bool
	LastGroundPos        *[2]float64
	LastGroundModel      string
	ValidFalseSince      time.Time
	PlayerMissingSince   time.Time
	PendingDeadSince     time.Time
	AliveConfirmSince    time.Time
	PendingDeadPos       *[2]float64
	PendingDeadOffMap    bool
	PendingDeadModel     string
	ExplicitExitSince    time.Time
	OverlayHidden        bool
	WasBriefDropout      bool
	UAVControl         bool
	UAVGraceUntil      time.Time

	LockedGen       string
	LockedBaseMap   string
	LockedGridKey   string
	LockedCaps      []string
	LockedAirfields []string

	LastEvtID                 int
	LastDmgID                 int
	LastHudDeathID            int
	SelfDeaths                int
	DeathEvents               []SelfDeathEvent
	LastSelfDeathAt           time.Time
	HudDeathPendingSpawnReset bool
	HudKills                  int
	HudResult                 string
	RecentAllyDeaths          []AllyDeathHudEvent
	EndedSnapshot             *EndedMatchSnapshot
}

func NewMatchLifecycleFSM() *MatchLifecycleFSM {
	return &MatchLifecycleFSM{
		State:        MatchStandby,
		PlayerLife:   PlayerWaitingSpawn,
		SubMode:      SubModeGround,
		SubModesUsed: map[VehicleSubMode]bool{},
	}
}

func (f *MatchLifecycleFSM) baseMapKey(matchedMapID, mapSig string) string {
	if s := strings.TrimSpace(matchedMapID); s != "" {
		return s
	}
	return strings.TrimSpace(mapSig)
}

func (f *MatchLifecycleFSM) isSameMatch(in LifecycleInput, candidateID string, hudRolledBack bool) bool {
	if hudRolledBack {
		return false
	}
	if candidateID != "" && candidateID == f.MatchID {
		return true
	}
	curGen := ""
	curGrid := ""
	if in.MapInfo != nil {
		if g := in.MapInfo["map_generation"]; g != nil {
			curGen = fmt.Sprintf("%v", g)
		}
		curGrid = canonicalPairStr(in.MapInfo["grid_size"])
	}
	curBase := f.baseMapKey(in.MatchedMapID, in.MapSignature)
	sameBase := f.LockedBaseMap != "" && curBase != "" && curBase == f.LockedBaseMap
	sameGen := f.LockedGen != "" && curGen != "" && curGen == f.LockedGen
	sameGrid := f.LockedGridKey != "" && curGrid != "" && curGrid == f.LockedGridKey

	curCaps := extractQuantizedCaps(in.Objects)
	curAfs := extractQuantizedAirfields(in.Objects)
	capsMatch := len(f.LockedCaps) > 0 && overlapRatio(f.LockedCaps, curCaps) >= 0.5
	afsMatch := len(f.LockedAirfields) > 0 && overlapRatio(f.LockedAirfields, curAfs) >= 0.5

	if sameBase ||
		(sameGen && curGen != "" && curGen != "0") ||
		(len(in.Objects) == 0 && (sameGen || sameGrid)) ||
		capsMatch ||
		afsMatch {
		return true
	}
	return false
}

func (f *MatchLifecycleFSM) startNewMatch(in LifecycleInput, now time.Time) {
	f.MatchSeq++
	f.State = MatchActive
	f.MatchID = ComputeMatchID(in.MapInfo, in.MatchedMapID, in.MapSignature, in.Objects)
	f.StartedAt = now
	f.LastActiveAt = now
	f.GraceStartedAt = time.Time{}
	f.OfflineSince = time.Time{}
	f.PlayerLife = PlayerWaitingSpawn
	f.EverAlive = false
	f.SubMode = SubModeGround
	f.IsNuke = false
	f.IsUAV = false
	f.SubModesUsed = map[VehicleSubMode]bool{}
	f.LastAlivePos = nil
	f.LastAliveModel = ""
	f.LastAliveOutOfBounds = false
	f.LastGroundPos = nil
	f.LastGroundModel = ""
	f.ValidFalseSince = time.Time{}
	f.PlayerMissingSince = time.Time{}
	f.PendingDeadSince = time.Time{}
	f.AliveConfirmSince = time.Time{}
	f.PendingDeadPos = nil
	f.PendingDeadOffMap = false
	f.PendingDeadModel = ""
	f.ExplicitExitSince = time.Time{}
	f.OverlayHidden = false
	f.WasBriefDropout = false
	f.UAVControl = false
	f.UAVGraceUntil = time.Time{}
	f.LastHudDeathID = 0
	f.SelfDeaths = 0
	f.DeathEvents = nil
	f.LastSelfDeathAt = time.Time{}
	f.HudDeathPendingSpawnReset = false
	f.HudKills = 0
	f.HudResult = ""
	f.RecentAllyDeaths = nil

	f.LockedBaseMap = f.baseMapKey(in.MatchedMapID, in.MapSignature)
	if in.MapInfo != nil {
		if g := in.MapInfo["map_generation"]; g != nil {
			f.LockedGen = fmt.Sprintf("%v", g)
		} else {
			f.LockedGen = ""
		}
		f.LockedGridKey = canonicalPairStr(in.MapInfo["grid_size"])
	} else {
		f.LockedGen = ""
		f.LockedGridKey = ""
	}
	f.LockedCaps = extractQuantizedCaps(in.Objects)
	f.LockedAirfields = extractQuantizedAirfields(in.Objects)
}

func (f *MatchLifecycleFSM) finalizeMatch(reason string, now time.Time) {
	if f.MatchID == "" {
		return
	}
	endedAt := f.LastActiveAt
	if endedAt.IsZero() {
		endedAt = now
	}
	modes := make([]string, 0, len(f.SubModesUsed))
	for _, m := range []VehicleSubMode{SubModeGround, SubModeHeli, SubModeAir} {
		if f.SubModesUsed[m] {
			modes = append(modes, string(m))
		}
	}
	f.EndedSnapshot = &EndedMatchSnapshot{
		MatchID:      f.MatchID,
		MatchSeq:     f.MatchSeq,
		StartedAt:    f.StartedAt.Unix(),
		EndedAt:      endedAt.Unix(),
		MapID:        f.LockedBaseMap,
		MapSignature: f.LockedBaseMap,
		SelfDeaths:   f.SelfDeaths,
		HudKills:     f.HudKills,
		HudResult:    f.HudResult,
		SubModesUsed: modes,
		EndReason:    reason,
	}
	f.State = MatchStandby
	f.MatchID = ""
	f.PlayerLife = PlayerWaitingSpawn
	f.EverAlive = false
	f.LastAlivePos = nil
	f.LastAliveModel = ""
	f.LastAliveOutOfBounds = false
	f.LastGroundPos = nil
	f.LastGroundModel = ""
	f.ValidFalseSince = time.Time{}
	f.PlayerMissingSince = time.Time{}
	f.PendingDeadSince = time.Time{}
	f.AliveConfirmSince = time.Time{}
	f.PendingDeadPos = nil
	f.PendingDeadOffMap = false
	f.PendingDeadModel = ""
	f.ExplicitExitSince = time.Time{}
	f.OverlayHidden = false
	f.WasBriefDropout = false
	f.GraceStartedAt = time.Time{}
	f.OfflineSince = time.Time{}
	f.LastEvtID = 0
	f.LastDmgID = 0
	f.LastHudDeathID = 0
}

func (f *MatchLifecycleFSM) bestDeathPos(isUAV bool) *[2]float64 {
	if (f.UAVControl || isUAV) && f.LastGroundPos != nil {
		return f.LastGroundPos
	}
	if f.LastAlivePos != nil {
		return f.LastAlivePos
	}
	return f.LastGroundPos
}

func extractVehicleModel(in LifecycleInput) string {
	if in.Telemetry != nil {
		if m, _ := in.Telemetry["vehicle_type"].(string); strings.TrimSpace(m) != "" {
			return strings.TrimSpace(m)
		}
	}
	if in.Indicators != nil {
		if m, _ := in.Indicators["type"].(string); strings.TrimSpace(m) != "" {
			return strings.TrimSpace(m)
		}
	}
	return ""
}

func (f *MatchLifecycleFSM) recordSelfDeath(source, msg string, hudID int, now time.Time) {
	pos := f.bestDeathPos(f.IsUAV)
	offMap := f.LastAliveOutOfBounds && !f.UAVControl && !f.IsUAV
	model := f.LastAliveModel
	if (f.UAVControl || f.IsUAV || model == "") && f.LastGroundModel != "" {
		model = f.LastGroundModel
	}
	f.recordSelfDeathAt(source, msg, hudID, now, pos, offMap, model)
}

func (f *MatchLifecycleFSM) recordSelfDeathAt(source, msg string, hudID int, now time.Time, pos *[2]float64, offMap bool, model string) {
	if hudID > 0 {
		f.LastHudDeathID = hudID
	}
	if !f.LastSelfDeathAt.IsZero() && now.Sub(f.LastSelfDeathAt) <= SelfDeathDedupWindow {
		return
	}
	f.SelfDeaths++
	f.LastSelfDeathAt = now
	var xp, yp *float64
	isOffMap := offMap || pos == nil || pos[0] < 0 || pos[0] > 1 || pos[1] < 0 || pos[1] > 1
	if !isOffMap && pos != nil {
		xv, yv := pos[0], pos[1]
		xp, yp = &xv, &yv
	}
	if model == "" {
		model = f.LastAliveModel
		if (f.UAVControl || f.IsUAV || model == "") && f.LastGroundModel != "" {
			model = f.LastGroundModel
		}
	}
	f.DeathEvents = append(f.DeathEvents, SelfDeathEvent{
		Seq:       f.SelfDeaths,
		Source:    source,
		X:         xp,
		Y:         yp,
		OffMap:    isOffMap,
		Model:     model,
		SubMode:   string(f.SubMode),
		Timestamp: float64(now.UnixNano()) / 1e9,
		HudMsgID:  hudID,
		Message:   msg,
	})
}

func matchesAny(low string, patterns []string) bool {
	for _, p := range patterns {
		if strings.Contains(low, p) {
			return true
		}
	}
	return false
}

func (f *MatchLifecycleFSM) processHudMsgs(resp *HudMsgResponse, configuredOwner string, now time.Time) (rolledBack bool, selfDeathID int, selfDeathMsg string) {
	if resp == nil {
		return false, 0, ""
	}
	owner := strings.TrimSpace(configuredOwner)
	if owner == "" {
		owner = f.PlayerName
	}

	maxEvt := 0
	for _, ev := range resp.Events {
		if ev.ID > maxEvt {
			maxEvt = ev.ID
		}
	}
	maxDmg := 0
	for _, dm := range resp.Damage {
		if dm.ID > maxDmg {
			maxDmg = dm.ID
		}
	}
	if (f.LastEvtID > 0 && maxEvt > 0 && maxEvt < f.LastEvtID) ||
		(f.LastDmgID > 0 && maxDmg > 0 && maxDmg < f.LastDmgID) {
		return true, 0, ""
	}

	handleItems := func(items []HudMsgItem, isDamage bool) {
		for _, item := range items {
			if isDamage && item.ID <= f.LastDmgID && f.LastDmgID > 0 {
				continue
			}
			if !isDamage && item.ID <= f.LastEvtID && f.LastEvtID > 0 {
				continue
			}
			msg := strings.TrimSpace(item.Msg)
			if msg == "" {
				continue
			}
			low := strings.ToLower(msg)

			if matchesAny(low, cnVictoryPatterns) || matchesAny(low, enVictoryPatterns) {
				f.HudResult = "victory"
			} else if matchesAny(low, cnDefeatPatterns) || matchesAny(low, enDefeatPatterns) {
				f.HudResult = "defeat"
			}

			if !isDamage {
				continue
			}

			isSelf := matchesAny(low, cnSelfDeathPatterns) || matchesAny(low, enSelfDeathPatterns)
			if !isSelf && strings.Contains(low, "你被") &&
				matchesAny(low, []string{"击毁", "击落", "摧毁", "烧毁", "炸毁", "撞毁"}) {
				isSelf = true
			}
			if !isSelf && owner != "" {
				ownerLow := strings.ToLower(owner)
				if item.Enemy && strings.Contains(low, ownerLow) && !strings.HasPrefix(low, ownerLow+" ") &&
					matchesAny(low, []string{"destroyed", "shot down", "killed", "crashed", "击毁", "击落", "摧毁", "坠毁", "阵亡"}) {
					isSelf = true
				}
			}

			if isSelf {
				selfDeathID = item.ID
				selfDeathMsg = msg
				continue
			}

			isPlayerKill := matchesAny(low, cnPlayerKillPatterns) || matchesAny(low, enPlayerKillPatterns)
			if !isPlayerKill && !item.Enemy && owner != "" && strings.HasPrefix(low, strings.ToLower(owner)) &&
				(strings.Contains(low, "destroyed") || strings.Contains(low, "shot down") || strings.Contains(low, "击毁") || strings.Contains(low, "击落")) {
				isPlayerKill = true
			}
			if isPlayerKill {
				f.HudKills++
				continue
			}

			// Pipeline B: Friendly casualty / crash event for ±2.5s cross-validation
			if item.Enemy || matchesAny(low, allyDeathKeywords) {
				f.RecentAllyDeaths = append(f.RecentAllyDeaths, AllyDeathHudEvent{
					ID:          item.ID,
					TimestampMs: now.UnixMilli(),
					Message:     msg,
				})
			}
		}
	}

	handleItems(resp.Events, false)
	handleItems(resp.Damage, true)

	if maxEvt > f.LastEvtID {
		f.LastEvtID = maxEvt
	}
	if maxDmg > f.LastDmgID {
		f.LastDmgID = maxDmg
	}

	// Prune ally death HUD events older than 60s
	cutoff := now.Add(-60 * time.Second).UnixMilli()
	kept := f.RecentAllyDeaths[:0]
	for _, ev := range f.RecentAllyDeaths {
		if ev.TimestampMs >= cutoff {
			kept = append(kept, ev)
		}
	}
	if len(kept) > 30 {
		kept = kept[len(kept)-30:]
	}
	f.RecentAllyDeaths = kept

	return false, selfDeathID, selfDeathMsg
}

func findPlayerObj(objects []map[string]any) (map[string]any, bool, float64, float64) {
	o, _, ib, px, py := findPlayerObjDetailed(objects)
	return o, ib, px, py
}

func findPlayerObjDetailed(objects []map[string]any) (obj map[string]any, hasPos bool, inBounds bool, px float64, py float64) {
	for _, o := range objects {
		if o == nil {
			continue
		}
		if role, _ := o["role"].(string); role == "player" {
			x, okX := toFloat(o["x"])
			y, okY := toFloat(o["y"])
			if okX && okY {
				ib := x >= 0 && x <= 1 && y >= 0 && y <= 1
				return o, true, ib, x, y
			}
			return o, false, false, 0, 0
		}
	}
	return nil, false, false, 0, 0
}

func hasValidTel(indicators, stateData map[string]any) bool {
	if indicators != nil {
		if v, ok := indicators["valid"].(bool); ok && v {
			return true
		}
	}
	if stateData != nil {
		if v, ok := stateData["valid"].(bool); ok && v {
			return true
		}
	}
	return false
}

// Step advances the match lifecycle FSM and dual-pipeline death detectors by one polling frame.
func (f *MatchLifecycleFSM) Step(in LifecycleInput) {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	playerObj, playerHasPos, playerInBounds, px, py := findPlayerObjDetailed(in.Objects)
	validTel := hasValidTel(in.Indicators, in.StateData)
	subMode, isNuke, isUAV := DetectVehicleSubMode(in.Indicators, in.StateData, playerObj, in.Telemetry)

	if f.State == MatchStandby {
		if !in.MapInfoValid || in.ExplicitExitConfirmed {
			return
		}
		f.startNewMatch(in, now)
	}

	rolledBack, hudSelfID, hudSelfMsg := f.processHudMsgs(in.HudResp, in.ConfiguredOwner, now)
	candID := ""
	if in.MapInfoValid {
		candID = ComputeMatchID(in.MapInfo, in.MatchedMapID, in.MapSignature, in.Objects)
	}

	// Detect explicit transition to a different match
	if rolledBack || (in.MapInfoValid && !f.isSameMatch(in, candID, false)) {
		f.finalizeMatch("new_match", now)
		if in.MapInfoValid {
			f.startNewMatch(in, now)
			_, hudSelfID, hudSelfMsg = f.processHudMsgs(in.HudResp, in.ConfiguredOwner, now)
		} else {
			return
		}
	}

	// Fast exit when War Thunder 8111 port is genuinely offline (process exited),
	// distinct from in-match respawn/vehicle-select where 8111 stays reachable.
	if f.State == MatchActive || f.State == MatchGracePeriod {
		if in.HostOffline {
			if f.OfflineSince.IsZero() {
				if !in.HostOfflineSince.IsZero() {
					f.OfflineSince = in.HostOfflineSince
				} else {
					f.OfflineSince = now
				}
			}
			if now.Sub(f.OfflineSince) >= OfflineExitDuration {
				f.finalizeMatch("game_offline", now)
				return
			}
		} else {
			f.OfflineSince = time.Time{}
		}
	}

	// Decouple Layer 1 (overlay UI quick hide @ 1.8s, reversible) & Layer 2 (match auto-settle @ 7.0s)
	// strictly on explicit HTTP 200 exit confirmation (Path A: map_info.valid=false;
	// Path B: mission.status != running; Path C: indicators & state invalid + map_obj frozen/empty).
	// Transient HTTP timeouts / EOF / connection resets freeze state without advancing exit timers.
	if f.State == MatchActive || f.State == MatchGracePeriod {
		if in.LinkLost {
			f.finalizeMatch("link_lost_timeout", now)
			return
		}
		if in.ExplicitExitConfirmed {
			if f.ExplicitExitSince.IsZero() {
				f.ExplicitExitSince = now
			}
			if !f.GraceStartedAt.IsZero() && now.Sub(f.GraceStartedAt) >= GracePeriodDuration {
				f.finalizeMatch("grace_timeout_hangar", now)
				return
			}
			if now.Sub(f.ExplicitExitSince) >= MatchSettleExitDuration {
				reason := strings.TrimSpace(in.ExplicitExitReason)
				if reason == "" {
					reason = "hangar_exit"
				}
				f.finalizeMatch(reason, now)
				return
			}
			if now.Sub(f.ExplicitExitSince) >= OverlayHideExitDuration {
				f.OverlayHidden = true
			}
		} else if in.MapInfoValid {
			f.ExplicitExitSince = time.Time{}
			f.OverlayHidden = false
		}
	}

	// Update match state (ACTIVE vs GRACE_PERIOD)
	// Note: aircraft/heli flying out of [0,1] bounds while validTel==true are 100% alive & active!
	if f.State == MatchActive {
		if !in.MapInfoValid && !in.ExplicitExitConfirmed {
			// Network timeout / transient glitch: freeze match state and keep waiting without entering grace/settle.
		} else if !in.MapInfoValid || in.ExplicitExitConfirmed || (f.EverAlive && !playerInBounds && !validTel) {
			f.State = MatchGracePeriod
			f.GraceStartedAt = now
		} else {
			f.LastActiveAt = now
		}
	} else if f.State == MatchGracePeriod {
		if in.MapInfoValid && !in.ExplicitExitConfirmed && (playerInBounds || validTel) {
			f.State = MatchActive
			f.GraceStartedAt = time.Time{}
			f.LastActiveAt = now
		} else if !f.GraceStartedAt.IsZero() && now.Sub(f.GraceStartedAt) >= GracePeriodDuration {
			if in.ExplicitExitConfirmed {
				f.finalizeMatch("grace_timeout_hangar", now)
				return
			}
			// Same map still loaded (e.g. spectating) or transient link stall: stay in GRACE_PERIOD.
		}
	}

	// Pipeline A: Strict 4-state Player Life FSM (WAITING_SPAWN -> ALIVE -> PENDING_DEAD -> DEAD -> ALIVE)
	// Aircraft out-of-bounds or missing map_obj icon NEVER triggers death while telemetry is valid.
	f.IsUAV = isUAV
	f.IsNuke = isNuke
	vehModel := extractVehicleModel(in)
	if isUAV {
		f.UAVControl = true
		f.UAVGraceUntil = now.Add(3500 * time.Millisecond)
	} else if f.UAVControl && validTel {
		f.UAVControl = false
		f.UAVGraceUntil = now.Add(2500 * time.Millisecond)
	}

	// Freeze life FSM during transient HTTP timeouts/errors so network glitches never cause false deaths.
	if in.TelemetryError {
		return
	}

	updateAliveSnapshot := func() {
		if isUAV || f.UAVControl {
			return
		}
		f.SubMode = subMode
		f.SubModesUsed[subMode] = true
		if playerHasPos {
			if playerInBounds {
				pos := [2]float64{px, py}
				f.LastAlivePos = &pos
				f.LastAliveOutOfBounds = false
				if subMode == SubModeGround {
					f.LastGroundPos = &pos
				}
			} else {
				f.LastAliveOutOfBounds = true
			}
		} else if subMode == SubModeAir || subMode == SubModeHeli {
			f.LastAliveOutOfBounds = true
		}
		if vehModel != "" {
			f.LastAliveModel = vehModel
			if subMode == SubModeGround {
				f.LastGroundModel = vehModel
			}
		}
	}

	switch f.PlayerLife {
	case PlayerWaitingSpawn:
		f.PendingDeadSince = time.Time{}
		f.AliveConfirmSince = time.Time{}
		f.ValidFalseSince = time.Time{}
		f.PlayerMissingSince = time.Time{}
		f.WasBriefDropout = false
		if hudSelfID > 0 && hudSelfID != f.LastHudDeathID && f.EverAlive {
			f.recordSelfDeath("hudmsg_delayed", hudSelfMsg, hudSelfID, now)
			f.PlayerLife = PlayerDead
			f.HudDeathPendingSpawnReset = true
			return
		}
		if (validTel || playerInBounds) && !isUAV {
			f.PlayerLife = PlayerAlive
			f.EverAlive = true
			f.HudDeathPendingSpawnReset = false
			updateAliveSnapshot()
		}
		return

	case PlayerDead:
		// Respawn latch: NEVER record another death until player has been stably alive (>= 3.0s).
		f.PendingDeadSince = time.Time{}
		f.ValidFalseSince = time.Time{}
		f.PlayerMissingSince = time.Time{}
		if hudSelfID > 0 {
			f.LastHudDeathID = hudSelfID
		}
		if validTel && !isUAV && in.MapInfoValid {
			if f.AliveConfirmSince.IsZero() {
				f.AliveConfirmSince = now
			} else if now.Sub(f.AliveConfirmSince) >= RespawnConfirmDuration {
				f.PlayerLife = PlayerAlive
				f.EverAlive = true
				f.AliveConfirmSince = time.Time{}
				f.HudDeathPendingSpawnReset = false
				updateAliveSnapshot()
			}
		} else {
			f.AliveConfirmSince = time.Time{}
		}
		return

	case PlayerAlive:
		// Evidence B: Authoritative hudmsg self-death
		if hudSelfID > 0 && hudSelfID != f.LastHudDeathID {
			f.recordSelfDeath("hudmsg", hudSelfMsg, hudSelfID, now)
			f.PlayerLife = PlayerDead
			f.AliveConfirmSince = time.Time{}
			f.HudDeathPendingSpawnReset = true
			return
		}
		if validTel {
			f.PendingDeadSince = time.Time{}
			f.ValidFalseSince = time.Time{}
			updateAliveSnapshot()
			return
		}
		// Telemetry valid==false while ALIVE (only when in-match map_info.valid==true and not exiting)
		if !in.MapInfoValid || in.ExplicitExitConfirmed {
			return
		}
		f.PlayerLife = PlayerPendingDead
		f.PendingDeadSince = now
		f.ValidFalseSince = now
		f.PendingDeadPos = f.bestDeathPos(isUAV)
		f.PendingDeadOffMap = f.LastAliveOutOfBounds && !f.UAVControl && !isUAV
		f.PendingDeadModel = f.LastAliveModel
		if (f.UAVControl || isUAV || f.PendingDeadModel == "") && f.LastGroundModel != "" {
			f.PendingDeadModel = f.LastGroundModel
		}
		return

	case PlayerPendingDead:
		if !in.MapInfoValid || in.ExplicitExitConfirmed {
			f.PlayerLife = PlayerAlive
			f.PendingDeadSince = time.Time{}
			f.ValidFalseSince = time.Time{}
			return
		}
		// Evidence B: Authoritative hudmsg self-death arrived during pending window
		if hudSelfID > 0 && hudSelfID != f.LastHudDeathID {
			f.recordSelfDeathAt("hudmsg", hudSelfMsg, hudSelfID, now, f.PendingDeadPos, f.PendingDeadOffMap, f.PendingDeadModel)
			f.PlayerLife = PlayerDead
			f.PendingDeadSince = time.Time{}
			f.ValidFalseSince = time.Time{}
			f.AliveConfirmSince = time.Time{}
			f.HudDeathPendingSpawnReset = true
			return
		}
		if validTel {
			// Fast respawn / vehicle switch to a DIFFERENT vehicle within <2.0s
			if !isUAV && !f.UAVControl && vehModel != "" && f.PendingDeadModel != "" &&
				!strings.EqualFold(f.PendingDeadModel, "dummy_plane") && !strings.EqualFold(vehModel, "dummy_plane") &&
				!strings.EqualFold(vehModel, f.PendingDeadModel) {
				f.recordSelfDeathAt("fast_respawn_vehicle_switch", f.PendingDeadModel+" -> "+vehModel, 0, now, f.PendingDeadPos, f.PendingDeadOffMap, f.PendingDeadModel)
				f.PlayerLife = PlayerDead
				f.PendingDeadSince = time.Time{}
				f.ValidFalseSince = time.Time{}
				f.AliveConfirmSince = now
				f.HudDeathPendingSpawnReset = false
				f.LastAliveModel = vehModel
				if playerInBounds {
					pos := [2]float64{px, py}
					f.LastAlivePos = &pos
					f.LastAliveOutOfBounds = false
				}
				return
			}
			// Transient flicker / camera / pod switch on same vehicle -> 0 false deaths
			f.PlayerLife = PlayerAlive
			f.PendingDeadSince = time.Time{}
			f.ValidFalseSince = time.Time{}
			updateAliveSnapshot()
			return
		}
		// Evidence A: Sustained HTTP 200 valid==false >= threshold
		confirmDur := SelfDeathConfirmDuration
		if f.UAVControl || (!f.UAVGraceUntil.IsZero() && now.Before(f.UAVGraceUntil)) {
			if playerInBounds {
				return
			}
			confirmDur = 4000 * time.Millisecond
		}
		if !f.PendingDeadSince.IsZero() && now.Sub(f.PendingDeadSince) >= confirmDur {
			src := "telemetry_fallback"
			reasonMsg := "valid=false >= 2.0s"
			if f.UAVControl || (!f.UAVGraceUntil.IsZero() && now.Before(f.UAVGraceUntil)) {
				src = "uav_tank_lost"
				reasonMsg = "telemetry & player missing >= 4.0s"
			}
			f.recordSelfDeathAt(src, reasonMsg, 0, now, f.PendingDeadPos, f.PendingDeadOffMap, f.PendingDeadModel)
			f.PlayerLife = PlayerDead
			f.PendingDeadSince = time.Time{}
			f.ValidFalseSince = time.Time{}
			f.AliveConfirmSince = time.Time{}
			f.HudDeathPendingSpawnReset = false
		}
		return
	}
}

// Snapshot returns the JSON-serializable lifecycle payload for /api/state.
func (f *MatchLifecycleFSM) Snapshot(now time.Time) map[string]any {
	if now.IsZero() {
		now = time.Now()
	}
	graceRem := 0
	if f.State == MatchGracePeriod && !f.GraceStartedAt.IsZero() {
		rem := GracePeriodDuration - now.Sub(f.GraceStartedAt)
		if rem > 0 {
			graceRem = int(math.Ceil(rem.Seconds()))
		}
	}
	var startedTs any
	if !f.StartedAt.IsZero() {
		startedTs = float64(f.StartedAt.UnixNano()) / 1e9
	}
	modes := make([]string, 0, len(f.SubModesUsed))
	for _, m := range []VehicleSubMode{SubModeGround, SubModeHeli, SubModeAir} {
		if f.SubModesUsed[m] {
			modes = append(modes, string(m))
		}
	}
	return map[string]any{
		"state":               string(f.State),
		"match_id":            f.MatchID,
		"match_seq":           f.MatchSeq,
		"started_ts":          startedTs,
		"player_life_state":   string(f.PlayerLife),
		"sub_mode":            string(f.SubMode),
		"is_nuke":             f.IsNuke,
		"is_uav":              f.IsUAV,
		"sub_modes_used":      modes,
		"grace_remaining_sec": graceRem,
		"overlay_hidden":      f.OverlayHidden,
		"self_deaths":         f.SelfDeaths,
		"death_events":        f.DeathEvents,
		"hud_kills":           f.HudKills,
		"hud_result":          f.HudResult,
		"ended_match":         f.EndedSnapshot,
	}
}
