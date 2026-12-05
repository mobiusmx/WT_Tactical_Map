package wtclient

import (
	"math"
	"strings"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

// NearestAirfieldInfo describes an airfield/heliport beacon relative to the player.
type NearestAirfieldInfo struct {
	X             float64 `json:"x"`
	Y             float64 `json:"y"`
	DistM         int     `json:"dist_m"`
	BearingDeg    int     `json:"bearing_deg"`
	RelBearingDeg *int    `json:"rel_bearing_deg,omitempty"`
	ETASec        *int    `json:"eta_sec,omitempty"`
	Kind          string  `json:"kind,omitempty"`         // "runway" | "air_spawn" | "heliport" | "heli_spawn"
	RunwayLenM    int     `json:"runway_len_m,omitempty"` // world runway length in meters when segment-based
}

// FlightConfig controls user-tunable flight safety & pull-up sensitivity.
type FlightConfig struct {
	PullupAlertMode       string  // "combat" | "cruise" | "visual_only"
	PullupMarginSec       float64 // -0.3 ~ 3.0 seconds
	PhysicsMode           string  // "auto" | "rb" | "ab"
	StructuralWarnEnabled bool    // high-G wing-rip & Vne structural overspeed protection
}

// ClimbAdvice provides dynamic optimal climb angle guidance for fixed-wing takeoff/climb.
type ClimbAdvice struct {
	Active    bool   `json:"active"`
	CurDeg    int    `json:"cur_deg"`
	RecDeg    int    `json:"rec_deg"`
	OptIasKmh int    `json:"opt_ias_kmh"`
	Trend     string `json:"trend"` // "up" | "down" | "hold"
}

// FlightTerrainContext supplies optional offline elevation + airfield + aircraft spec
// for forward terrain-profile CFIT pull-up warning.
type FlightTerrainContext struct {
	QueryElevation          func(worldX, worldZ float64) (float64, bool)
	MapInfo                 map[string]any
	Objects                 []map[string]any
	NearestFriendlyAirfield *NearestAirfieldInfo
	AircraftSpec            *offlinedata.AircraftSpec
	Config                  FlightConfig
}

// FlightTracker maintains stateful flight telemetry calculations across frames
// (fuel burn EWMA, continuous overheat duration, and CAS/Air safety warnings).
type FlightTracker struct {
	lastMatchID         string
	lastVehicleKey      string
	lastFuelKg          float64
	lastFuelAt          time.Time
	fuelBurnKgps        float64
	fuelSamples         int
	overheatSince       time.Time
	climbPositiveStreak int
	smoothRecClimbDeg   float64
	hasSmoothRecClimb   bool
	abDetected          bool
	abNyStreak          int
	ridgeHitStreak      int
	prevGLoad           float64
	hasPrevG            bool
	prevGAt             time.Time
}

func NewFlightTracker() *FlightTracker {
	return &FlightTracker{}
}

func (ft *FlightTracker) Reset() {
	ft.lastMatchID = ""
	ft.lastVehicleKey = ""
	ft.lastFuelKg = 0
	ft.lastFuelAt = time.Time{}
	ft.fuelBurnKgps = 0
	ft.fuelSamples = 0
	ft.overheatSince = time.Time{}
	ft.climbPositiveStreak = 0
	ft.smoothRecClimbDeg = 0
	ft.hasSmoothRecClimb = false
	ft.abDetected = false
	ft.abNyStreak = 0
	ft.ridgeHitStreak = 0
	ft.prevGLoad = 0
	ft.hasPrevG = false
	ft.prevGAt = time.Time{}
}

func wrapDeg360(deg float64) float64 {
	d := math.Mod(deg, 360.0)
	if d < 0 {
		d += 360.0
	}
	return d
}

func signedAngleDiffDeg(targetDeg, baseDeg float64) float64 {
	d := math.Mod(targetDeg-baseDeg+540.0, 360.0) - 180.0
	if d < -180.0 {
		d += 360.0
	}
	return d
}

const maxValidRadioAltM = 1550.0

const (
	strikeUCAVDefaultStallKmh  = 95.0
	strikeUCAVMaxValidStallKmh = 125.0
	defaultFixedWingStallKmh   = 175.0
)

func resolveEffectiveStallSpeedKmh(spec *offlinedata.AircraftSpec, uavKind UAVKind) float64 {
	if uavKind == UAVKindStrike {
		if spec != nil && spec.StallSpeedKmh >= 45.0 && spec.StallSpeedKmh <= strikeUCAVMaxValidStallKmh {
			return spec.StallSpeedKmh
		}
		return strikeUCAVDefaultStallKmh
	}
	if spec != nil && spec.StallSpeedKmh >= 30.0 {
		return spec.StallSpeedKmh
	}
	return defaultFixedWingStallKmh
}

func evaluateStallRisk(
	uavKind UAVKind,
	hasAlt bool, effAlt float64,
	hasSpd bool, effSpd float64,
	hasAoA bool, aoaVal float64,
	hasClimb bool, climbMps float64,
	hasPitch bool, pitchDeg float64,
	hasThrottle bool, throttlePct float64,
	spec *offlinedata.AircraftSpec,
) bool {
	if uavKind == UAVKindRecon {
		return false
	}
	if !hasAlt || effAlt <= 35.0 || !hasSpd || effSpd <= 25.0 {
		return false
	}

	// Powered level / gentle-climb stable cruise must not false-alarm on slow aircraft or unknown fixed-wings.
	stableLevelCruise := hasClimb && math.Abs(climbMps) < 2.0 &&
		hasThrottle && throttlePct >= 50.0 &&
		(!hasAoA || aoaVal < 12.0)
	if stableLevelCruise && effSpd >= 90.0 && effSpd <= 150.0 {
		return false
	}

	stallKmh := resolveEffectiveStallSpeedKmh(spec, uavKind)
	warnSpdKmh := stallKmh * 1.35
	lowWarnSpdKmh := stallKmh * 1.12
	extremeCritSpdKmh := stallKmh * 0.82
	if uavKind == UAVKindStrike {
		warnSpdKmh = stallKmh * 1.22
		lowWarnSpdKmh = stallKmh * 1.05
		extremeCritSpdKmh = stallKmh * 0.80
	}

	if effSpd >= warnSpdKmh {
		return false
	}

	// Deep below 1G stall speed: trigger unless clearly unloading in a nose-down low-AoA recovery dive.
	// Unknown fixed-wings (spec == nil) only trigger unconditionally below 75 km/h; above 75 km/h require aerodynamic stall cues.
	if effSpd < extremeCritSpdKmh {
		if spec == nil && uavKind == UAVKindNone && effSpd >= 75.0 {
			// Fall through to aerodynamic stall confirmation below.
		} else {
			if hasAoA && aoaVal < 6.0 && hasPitch && pitchDeg <= -15.0 {
				return false
			}
			return true
		}
	}

	// Inside stall warning zone [extremeCritSpdKmh, warnSpdKmh):
	// require aerodynamic stall confirmation so stable low-AoA level cruise / auto-orbit stays silent.
	if hasAoA {
		if effSpd <= lowWarnSpdKmh {
			if aoaVal >= 12.0 {
				return true
			}
		} else if aoaVal >= 14.0 {
			return true
		}
		if aoaVal < 9.0 {
			return effSpd < stallKmh && hasClimb && climbMps <= -6.0
		}
	}

	if effSpd <= lowWarnSpdKmh {
		if hasPitch && pitchDeg >= 18.0 {
			return true
		}
		if hasClimb && climbMps <= -4.5 {
			return true
		}
	}

	return false
}

func firstFloatFromKeys(src map[string]any, keys []string) (float64, bool) {
	if src == nil {
		return 0, false
	}
	for _, k := range keys {
		if v, ok := toFloat(src[k]); ok && !math.IsNaN(v) && !math.IsInf(v, 0) {
			return v, true
		}
	}
	return 0, false
}

// extractValidRadioAlt returns a validated radar/radio altitude in meters only when
// /indicators reports an in-range echo. High-altitude zero-dropouts (0m while flying
// well above ground) and out-of-range values are rejected so HUD falls back to ALT.
func extractValidRadioAlt(indicators, tel map[string]any) (float64, bool) {
	v, ok := firstFloatFromKeys(indicators, []string{"radio_altitude", "altitude_radar", "radar_altitude"})
	if !ok || v < 0 || v > maxValidRadioAltM {
		return 0, false
	}
	baroAlt, hasBaro := toFloat(tel["altitude_m"])
	if v <= 0.5 && hasBaro && baroAlt > 120.0 {
		ias, hasIas := toFloat(tel["ias_kmh"])
		spd, hasSpd := toFloat(tel["speed_kmh"])
		climb, hasClimb := toFloat(tel["climb_mps"])
		airborne := (hasIas && ias > 80.0) || (hasSpd && spd > 80.0) || (hasClimb && math.Abs(climb) > 2.5)
		if airborne {
			return 0, false
		}
	}
	if hasBaro && baroAlt >= 0 && v > baroAlt+100.0 {
		return 0, false
	}
	return math.Round(v*10) / 10, true
}

// EnrichTelemetry augments base telemetry with Air/Heli CAS flight metrics.
func (ft *FlightTracker) EnrichTelemetry(tel, indicators, st map[string]any, subMode VehicleSubMode, matchID string, now time.Time) {
	ft.EnrichTelemetryWithContext(tel, indicators, st, subMode, matchID, now, nil)
}

func isGearExtended(indicators, st map[string]any) bool {
	if v, ok := firstFloatFromKeys(st, []string{"gear, %"}); ok && v > 5.0 {
		return true
	}
	if v, ok := firstFloatFromKeys(indicators, []string{"gears", "gear_l", "gear_r", "gear_c"}); ok && v > 0.05 {
		return true
	}
	return false
}

func isPullupSilenced(tel, indicators, st map[string]any, effSpdKmh, climbMps float64, ctx *FlightTerrainContext) bool {
	if isGearExtended(indicators, st) {
		return true
	}
	stallKmh := 0.0
	if ctx != nil && ctx.AircraftSpec != nil && ctx.AircraftSpec.StallSpeedKmh > 0 {
		stallKmh = ctx.AircraftSpec.StallSpeedKmh
	}
	minSafeSpd := math.Max(220.0, stallKmh*1.25)
	if effSpdKmh < minSafeSpd {
		return true
	}
	if ctx != nil && ctx.NearestFriendlyAirfield != nil {
		afDist := ctx.NearestFriendlyAirfield.DistM
		if afDist < 1500 {
			return true
		}
		if afDist < 2500 && (effSpdKmh < 400.0 || climbMps > -5.0) {
			return true
		}
	}
	return false
}

type terrainPullupResult struct {
	Triggered       bool
	Caution         bool
	Level           string // "none" | "caution" | "critical"
	Reason          string // "" | "terrain_ridge" | "ground_dive"
	AudioSuppressed bool
	GroundElevM     float64
	TerrainAglM     float64
	HasGround       bool
	ImpactSec       int
	TTISec          float64
	TPulloutSec     float64
	DeltaEM         float64
	MinClearM       float64
	AheadMaxM       float64
	SafeMarginM     float64
}

func resolveFlightMarginSec(cfg FlightConfig) (mode string, margin float64) {
	mode = strings.TrimSpace(strings.ToLower(cfg.PullupAlertMode))
	switch mode {
	case "cruise", "visual_only":
	default:
		mode = "combat"
	}
	margin = cfg.PullupMarginSec
	if math.IsNaN(margin) || math.IsInf(margin, 0) {
		if mode == "cruise" {
			margin = 2.7
		} else {
			margin = 1.1
		}
	} else if margin < -0.3 {
		margin = -0.3
	} else if margin > 3.0 {
		margin = 3.0
	}
	return mode, math.Round(margin*10) / 10
}

func resolveEffectivePhysicsMode(cfg FlightConfig, abDetected bool) string {
	pm := strings.TrimSpace(strings.ToLower(cfg.PhysicsMode))
	switch pm {
	case "rb":
		return "rb"
	case "ab":
		return "ab"
	default:
		if abDetected {
			return "ab"
		}
		return "rb"
	}
}

func computePulloutEnvelopeParams(spec *offlinedata.AircraftSpec, effPhysicsMode string) (nEff, hFloor float64) {
	refG := computeRefPulloutG(spec)
	// High-maneuverability fighters (e.g. F/A-18C Late, F-16, Su-27) get tighter H_floor and higher n_eff;
	// heavy bombers/attackers keep conservative buffers.
	switch {
	case refG >= 4.2:
		nEff = refG * 1.05
		hFloor = 12.0
	case refG < 3.5:
		nEff = refG * 0.90
		hFloor = 28.0
	default:
		frac := (refG - 3.5) / 0.7
		nEff = refG * (0.90 + 0.15*frac)
		hFloor = 28.0 - 16.0*frac
	}
	if effPhysicsMode == "ab" {
		nEff *= 1.42
		if nEff > 9.5 {
			nEff = 9.5
		}
		hFloor = math.Max(10.0, hFloor*0.72)
	}
	if nEff < 1.8 {
		nEff = 1.8
	}
	return nEff, hFloor
}

// evaluateChinesePulloutEnvelope implements the aerodynamic level-off height envelope:
// H_req = (V^2 / ((n_eff - 1) * g)) * (1 - cos(gamma)) + |Vy| * (t_margin + t_roll) + H_floor
// Level flight (gamma ~ 0, Vy ~ 0) yields H_req = H_floor with Vy >= -1.5 silent gate -> naturally silent.
func evaluateChinesePulloutEnvelope(trueAglM, tasMps, vy, rollAbsDeg, tMargin float64, spec *offlinedata.AircraftSpec, effPhysicsMode string) (level string, hReq float64, tti float64, tPullout float64) {
	if vy >= -1.5 {
		return "none", 0, 0, 0
	}
	v := math.Max(30.0, tasMps)
	sinGamma := math.Min(0.99, math.Max(0.0, -vy/v))
	cosGamma := math.Sqrt(math.Max(0.0, 1.0-sinGamma*sinGamma))

	nEff, hFloor := computePulloutEnvelopeParams(spec, effPhysicsMode)
	g := 9.80665
	hArc := ((v * v) / ((nEff - 1.0) * g)) * (1.0 - cosGamma)

	// High bank angles DO NOT suppress voice; instead add roll-recovery time margin.
	tRoll := 0.0
	if rollAbsDeg > 15.0 {
		tRoll = (rollAbsDeg - 15.0) / 140.0
		if tRoll > 0.85 {
			tRoll = 0.85
		}
	}
	effReact := tMargin + tRoll
	hReact := math.Abs(vy) * effReact
	hReq = math.Max(hFloor, hArc+hReact+hFloor)

	tti = math.Max(0.1, (trueAglM-hFloor)/math.Abs(vy))
	gammaDown := math.Asin(sinGamma)
	tPullout = (v * gammaDown) / ((nEff - 1.0) * g)
	if tPullout < 0.25 {
		tPullout = 0.25
	}

	if trueAglM <= hReq {
		return "critical", hReq, tti, tPullout
	}
	if vy < -3.0 && trueAglM <= hReq*1.30+25.0 {
		return "caution", hReq, tti, tPullout
	}
	return "none", hReq, tti, tPullout
}

func estimateStructuralLimits(spec *offlinedata.AircraftSpec, effPhysicsMode string) (gPosRed, gNegRed, vneKmh, mne float64) {
	gPosRed = 9.0
	gNegRed = -3.5
	vneKmh = 1280.0
	mne = 1.65

	if spec != nil {
		if spec.MaxGPos > 2.0 {
			gPosRed = spec.MaxGPos
		}
		role := strings.ToLower(spec.Role)
		br := spec.BrRB
		switch {
		case br >= 10.0 || (spec.HasRWR && br >= 9.3):
			vneKmh = 1440.0
			mne = 2.05
			if role == "strike" || role == "attacker" || role == "bomber" {
				vneKmh = 1280.0
				mne = 1.45
			}
		case br >= 6.7:
			frac := math.Min(1.0, math.Max(0.0, (br-6.7)/3.3))
			vneKmh = 1040.0 + frac*220.0
			mne = 0.98 + frac*0.32
			if role == "bomber" {
				vneKmh -= 120.0
				mne -= 0.12
			}
		default:
			vneKmh = 760.0
			if spec.StallSpeedKmh > 120 {
				vneKmh = math.Max(720.0, math.Min(920.0, spec.StallSpeedKmh*4.2))
			}
			mne = 0.78
			if role == "bomber" {
				vneKmh -= 90.0
			}
		}
	}
	if effPhysicsMode == "ab" {
		gPosRed *= 1.35
		gNegRed *= 1.35
		vneKmh *= 1.12
		mne *= 1.12
	}
	return gPosRed, gNegRed, vneKmh, mne
}

func computeRefPulloutG(spec *offlinedata.AircraftSpec) float64 {
	refG := 3.5
	if spec != nil && spec.RefPulloutG > 0 {
		refG = spec.RefPulloutG
	}
	if refG < 2.0 {
		refG = 2.0
	} else if refG > 6.5 {
		refG = 6.5
	}
	return refG
}

func computeDynamicPulloutTimeSec(tasMps, vy, eHit, altM, horizMps, tti float64, refPulloutG float64) float64 {
	if tasMps < 30.0 {
		tasMps = 30.0
	}
	aPull := math.Max(1.0, refPulloutG-1.0) * 9.81
	gammaDown := 0.0
	if vy < 0 {
		sinG := -vy / tasMps
		if sinG > 0.98 {
			sinG = 0.98
		}
		gammaDown = math.Asin(sinG)
	}
	thetaClimb := 0.0
	if eHit+25.0 > altM {
		distAhead := math.Max(50.0, horizMps*math.Max(0.5, tti))
		thetaClimb = math.Atan2((eHit+25.0)-altM, distAhead)
	}
	deltaGamma := gammaDown + thetaClimb
	if deltaGamma < 0.14 {
		deltaGamma = 0.14
	}
	tPull := (tasMps * deltaGamma) / aPull
	if tPull < 0.4 {
		tPull = 0.4
	} else if tPull > 5.0 {
		tPull = 5.0
	}
	return tPull
}

func evaluateForwardTerrainPullup(tel map[string]any, altM, effSpdKmh, climbMps float64, climbPosStreak int, ctx *FlightTerrainContext) terrainPullupResult {
	res := terrainPullupResult{Level: "none"}
	if ctx == nil || ctx.QueryElevation == nil || ctx.MapInfo == nil {
		return res
	}
	playerObj, playerOnMap, px, py := findPlayerObj(ctx.Objects)
	if !playerOnMap {
		return res
	}
	wx0, wz0, okWorld := offlinedata.NormalizedToWorld(px, py, ctx.MapInfo)
	if !okWorld {
		return res
	}
	ground0, okG0 := ctx.QueryElevation(wx0, wz0)
	if !okG0 {
		return res
	}
	res.GroundElevM = math.Round(ground0*10) / 10
	res.TerrainAglM = math.Round((altM-ground0)*10) / 10
	res.HasGround = true

	// Use TAS when available, fallback to IAS/speed
	tasKmh := effSpdKmh
	if v, ok := toFloat(tel["tas_kmh"]); ok && v > 50 {
		tasKmh = v
	}
	if tasKmh < 240.0 || res.TerrainAglM > 2500.0 {
		return res
	}

	// Heading unit vector in world (X=East, Z=North)
	var dirX, dirZ float64
	hasDir := false
	if hdg, ok := toFloat(tel["heading_deg"]); ok && !math.IsNaN(hdg) {
		rad := hdg * math.Pi / 180.0
		dirX = math.Sin(rad)
		dirZ = math.Cos(rad)
		hasDir = true
	} else if playerObj != nil {
		if dx, okX := toFloat(playerObj["dx"]); okX {
			if dy, okY := toFloat(playerObj["dy"]); okY {
				norm := math.Hypot(dx, dy)
				if norm > 1e-5 {
					dirX = dx / norm
					dirZ = -dy / norm
					hasDir = true
				}
			}
		}
	}
	if !hasDir {
		return res
	}

	tasMps := tasKmh / 3.6
	vy := climbMps
	horizSq := tasMps*tasMps - vy*vy
	horizMps := tasMps * 0.2
	if horizSq > 0 {
		horizMps = math.Sqrt(horizSq)
	}

	refPulloutG := computeRefPulloutG(ctx.AircraftSpec)
	aPull := math.Max(1.0, refPulloutG-1.0) * 9.81
	diveDropM := 0.0
	if vy < 0 {
		diveDropM = (-vy)*0.8 + (vy*vy)/(2.0*aPull)
	}
	spdFactor := tasMps * 0.12
	if spdFactor < 15.0 {
		spdFactor = 15.0
	} else if spdFactor > 60.0 {
		spdFactor = 60.0
	}
	baseMarginM := 35.0 + spdFactor*(3.5/refPulloutG)
	safeMarginM := math.Max(45.0, baseMarginM+diveDropM)
	res.SafeMarginM = math.Round(safeMarginM)

	minClear := math.Inf(1)
	aheadMax := ground0
	const dtStep = 0.5
	const maxLookaheadS = 6.0
	const impactClearThreshM = 20.0

	prevT := 0.0
	prevClear := altM - ground0
	prevElev := ground0
	hitFound := false
	hitTTI := 0.0
	hitElev := ground0

	for step := 1; step <= int(maxLookaheadS/dtStep); step++ {
		ft := float64(step) * dtStep
		wx := wx0 + dirX*horizMps*ft
		wz := wz0 + dirZ*horizMps*ft
		predAlt := altM + vy*ft
		gElev, ok := ctx.QueryElevation(wx, wz)
		if !ok {
			continue
		}
		if gElev > aheadMax {
			aheadMax = gElev
		}
		clearance := predAlt - gElev
		if clearance < minClear {
			minClear = clearance
		}
		if !hitFound && clearance <= impactClearThreshM {
			denom := prevClear - clearance
			frac := 1.0
			if denom > 1e-4 {
				frac = (prevClear - impactClearThreshM) / denom
				if frac < 0 {
					frac = 0
				} else if frac > 1 {
					frac = 1
				}
			}
			hitTTI = prevT + frac*(ft-prevT)
			hitElev = prevElev + frac*(gElev-prevElev)
			hitFound = true
		}
		prevT = ft
		prevClear = clearance
		prevElev = gElev
	}

	if !math.IsInf(minClear, 1) {
		res.MinClearM = math.Round(minClear*10) / 10
	}
	res.AheadMaxM = math.Round(aheadMax*10) / 10

	if !hitFound {
		return res
	}

	tPullout := computeDynamicPulloutTimeSec(tasMps, vy, math.Max(hitElev, aheadMax), altM, horizMps, hitTTI, refPulloutG)
	_, tMargin := resolveFlightMarginSec(ctx.Config)
	// Decoupled forward ridge check: require close range, genuine steep rise above player altitude,
	// and inability of current climb rate to clear the ridge.
	maxRidgeWindow := math.Min(4.5, tPullout+math.Max(0.5, tMargin)+1.0)
	deltaE := math.Max(hitElev, aheadMax) - ground0
	if deltaE < 60.0 || aheadMax <= altM+15.0 || hitTTI > maxRidgeWindow {
		return res
	}
	res.Reason = "terrain_ridge"
	res.DeltaEM = math.Round(deltaE*10) / 10
	res.TTISec = math.Round(hitTTI*10) / 10
	res.TPulloutSec = math.Round(tPullout*10) / 10
	impSec := int(math.Ceil(hitTTI))
	if impSec < 1 {
		impSec = 1
	}
	res.ImpactSec = impSec

	if hitTTI <= math.Min(3.6, tPullout+math.Max(0.3, tMargin)) {
		res.Triggered = true
		res.Level = "critical"
	} else {
		res.Caution = true
		res.Level = "caution"
	}
	return res
}

func estimateOptimalClimbIAS(spec *offlinedata.AircraftSpec, altM float64, tel map[string]any) float64 {
	br := 0.0
	stall := 175.0
	role := ""
	hasRWR := false
	if spec != nil {
		br = spec.BrRB
		if spec.StallSpeedKmh > 60 {
			stall = spec.StallSpeedKmh
		}
		role = strings.ToLower(spec.Role)
		hasRWR = spec.HasRWR
	}

	var baseIas float64
	switch {
	case br >= 10.0 || (hasRWR && br >= 9.3):
		// Modern supersonic jets
		baseIas = 720.0
		if role == "strike" || role == "attacker" || role == "bomber" {
			baseIas = 620.0
		}
	case br >= 6.7:
		// Early / transonic jets: interpolate 460 -> 580
		frac := (br - 6.7) / 3.3
		if frac < 0 {
			frac = 0
		} else if frac > 1 {
			frac = 1
		}
		baseIas = 460.0 + frac*120.0
		if role == "strike" || role == "attacker" || role == "bomber" {
			baseIas -= 40.0
		}
	default:
		// Props / early aircraft
		baseIas = stall * 1.55
		if role == "fighter" {
			baseIas += 15.0
		} else if role == "bomber" {
			baseIas -= 25.0
		}
		if baseIas < 210.0 {
			baseIas = 210.0
		} else if baseIas > 310.0 {
			baseIas = 310.0
		}
	}

	// Smoothly tighten optimal climb IAS above 3000m to prevent high-altitude stall
	if altM > 3000.0 {
		altFactor := 1.0 - 0.025*((altM-3000.0)/1000.0)
		if altFactor < 0.72 {
			altFactor = 0.72
		}
		baseIas *= altFactor
	}
	minSafe := math.Max(stall*1.32, 190.0)
	if baseIas < minSafe {
		baseIas = minSafe
	}
	return math.Round(baseIas)
}

func (ft *FlightTracker) computeClimbAdvice(tel map[string]any, subMode VehicleSubMode, spec *offlinedata.AircraftSpec, pullupRisk, stallRisk bool) *ClimbAdvice {
	if subMode != SubModeAir || pullupRisk || stallRisk || tel == nil {
		ft.hasSmoothRecClimb = false
		return nil
	}
	if isUAV, _ := tel["is_uav"].(bool); isUAV {
		ft.hasSmoothRecClimb = false
		return nil
	}
	iasKmh, okIas := toFloat(tel["ias_kmh"])
	tasKmh, okTas := toFloat(tel["tas_kmh"])
	climbMps, okClimb := toFloat(tel["climb_mps"])
	altM, _ := toFloat(tel["altitude_m"])
	if !okIas || iasKmh < 120.0 || !okClimb || climbMps < -1.5 {
		ft.hasSmoothRecClimb = false
		return nil
	}
	if rollDeg, ok := toFloat(tel["roll_deg"]); ok && math.Abs(rollDeg) > 30.0 {
		ft.hasSmoothRecClimb = false
		return nil
	}
	if gLoad, ok := toFloat(tel["g_load"]); ok && (gLoad > 2.2 || gLoad < 0.3) {
		ft.hasSmoothRecClimb = false
		return nil
	}

	effTasMps := iasKmh / 3.6
	if okTas && tasKmh > 50 {
		effTasMps = tasKmh / 3.6
	}
	sinGamma := climbMps / math.Max(30.0, effTasMps)
	if sinGamma > 0.96 {
		sinGamma = 0.96
	} else if sinGamma < -0.96 {
		sinGamma = -0.96
	}
	gammaDeg := math.Asin(sinGamma) * 180.0 / math.Pi

	thrPct, _ := toFloat(tel["throttle_pct"])
	inClimbState := gammaDeg >= 1.5 || (thrPct >= 90.0 && altM < 6000.0)
	if !inClimbState {
		ft.hasSmoothRecClimb = false
		return nil
	}

	optIas := estimateOptimalClimbIAS(spec, altM, tel)
	kPitch := 0.065
	maxRecDeg := 24.0
	if spec != nil && spec.BrRB >= 6.7 {
		kPitch = 0.045
		maxRecDeg = 32.0
	}
	if altM > 4000.0 {
		tighten := (altM - 4000.0) / 1000.0 * 1.4
		maxRecDeg = math.Max(8.0, maxRecDeg-tighten)
	}

	rawRec := gammaDeg + (iasKmh-optIas)*kPitch
	if rawRec < 4.0 {
		rawRec = 4.0
	} else if rawRec > maxRecDeg {
		rawRec = maxRecDeg
	}

	if !ft.hasSmoothRecClimb {
		ft.smoothRecClimbDeg = rawRec
		ft.hasSmoothRecClimb = true
	} else {
		ft.smoothRecClimbDeg = 0.75*ft.smoothRecClimbDeg + 0.25*rawRec
	}

	curRounded := int(math.Round(gammaDeg))
	recRounded := int(math.Round(ft.smoothRecClimbDeg))
	trend := "hold"
	if recRounded >= curRounded+2 {
		trend = "up"
	} else if recRounded <= curRounded-2 {
		trend = "down"
	}

	return &ClimbAdvice{
		Active:    true,
		CurDeg:    curRounded,
		RecDeg:    recRounded,
		OptIasKmh: int(optIas),
		Trend:     trend,
	}
}

// EnrichTelemetryWithContext augments base telemetry with Air/Heli CAS flight metrics
// and optional 1s-5s forward terrain-profile CFIT pull-up warning.
func (ft *FlightTracker) EnrichTelemetryWithContext(tel, indicators, st map[string]any, subMode VehicleSubMode, matchID string, now time.Time, terrainCtx *FlightTerrainContext) {
	if tel == nil {
		return
	}
	if valid, _ := tel["valid"].(bool); !valid {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}

	vehType, _ := tel["vehicle_type"].(string)
	vehKey := strings.ToLower(strings.TrimSpace(vehType))
	if matchID != "" && matchID != ft.lastMatchID {
		ft.Reset()
		ft.lastMatchID = matchID
		ft.lastVehicleKey = vehKey
	} else if vehKey != "" && ft.lastVehicleKey != "" && vehKey != ft.lastVehicleKey {
		// Vehicle switched mid-match: reset per-aircraft burn/overheat accumulators
		ft.lastFuelKg = 0
		ft.lastFuelAt = time.Time{}
		ft.fuelBurnKgps = 0
		ft.fuelSamples = 0
		ft.overheatSince = time.Time{}
		ft.climbPositiveStreak = 0
		ft.smoothRecClimbDeg = 0
		ft.hasSmoothRecClimb = false
		ft.abDetected = false
		ft.abNyStreak = 0
		ft.ridgeHitStreak = 0
		ft.prevGLoad = 0
		ft.hasPrevG = false
		ft.prevGAt = time.Time{}
		ft.lastVehicleKey = vehKey
	} else if vehKey != "" && ft.lastVehicleKey == "" {
		ft.lastVehicleKey = vehKey
	}

	// 1. Radio altitude, AoA, G-load, WEP / afterburner
	var radioAltM any
	radioAltVal, hasRadioAlt := extractValidRadioAlt(indicators, tel)
	if hasRadioAlt {
		radioAltM = radioAltVal
	}

	var aoaDeg any
	var hasAoA bool
	var aoaVal float64
	if v, ok := firstFloatFromKeys(st, []string{"AoA, deg"}); ok {
		aoaVal = math.Round(v*10) / 10
		aoaDeg = aoaVal
		hasAoA = true
	} else if v, ok := firstFloatFromKeys(indicators, []string{"aoa", "AoA"}); ok {
		aoaVal = math.Round(v*10) / 10
		aoaDeg = aoaVal
		hasAoA = true
	}

	var gLoad any
	if v, ok := firstFloatFromKeys(st, []string{"Ny"}); ok {
		gLoad = math.Round(v*10) / 10
	} else if v, ok := firstFloatFromKeys(indicators, []string{"g_meter", "aviahorizon_g"}); ok {
		gLoad = math.Round(v*10) / 10
	}

	wepActive := false
	if thrPct, ok := toFloat(tel["throttle_pct"]); ok && thrPct >= 101.0 {
		wepActive = true
	} else if thrRaw, ok := firstFloatFromKeys(indicators, []string{"throttle"}); ok && thrRaw > 1.01 && thrRaw <= 1.5 {
		wepActive = true
	}

	tel["radio_alt_m"] = radioAltM
	tel["radio_alt_valid"] = hasRadioAlt
	if hasRadioAlt {
		tel["alt_source"] = "agl"
	} else {
		tel["alt_source"] = "alt"
	}
	tel["aoa_deg"] = aoaDeg
	tel["g_load"] = gLoad
	tel["wep_active"] = wepActive
	tel["afterburner"] = wepActive

	// 2. Fuel burn rate & remaining time estimation
	var fuelRemSec any
	var fuelBurnKgps any
	fuelLow, _ := tel["fuel_low"].(bool)

	if curFuel, ok := toFloat(tel["fuel_kg"]); ok && curFuel >= 0 {
		if !ft.lastFuelAt.IsZero() {
			dt := now.Sub(ft.lastFuelAt).Seconds()
			if curFuel > ft.lastFuelKg+1.0 {
				// Refueled / respawned with fuller tank
				ft.fuelBurnKgps = 0
				ft.fuelSamples = 0
				ft.lastFuelKg = curFuel
				ft.lastFuelAt = now
			} else if dt >= 0.5 && dt <= 30.0 {
				delta := ft.lastFuelKg - curFuel
				if delta > 0.01 {
					instRate := delta / dt
					if ft.fuelSamples == 0 || ft.fuelBurnKgps <= 0 {
						ft.fuelBurnKgps = instRate
					} else {
						ft.fuelBurnKgps = 0.65*ft.fuelBurnKgps + 0.35*instRate
					}
					ft.fuelSamples++
					ft.lastFuelKg = curFuel
					ft.lastFuelAt = now
				} else if dt >= 5.0 {
					// Advance timestamp slowly if fuel unchanged
					ft.lastFuelKg = curFuel
					ft.lastFuelAt = now
				}
			} else if dt > 30.0 {
				ft.lastFuelKg = curFuel
				ft.lastFuelAt = now
			}
		} else {
			ft.lastFuelKg = curFuel
			ft.lastFuelAt = now
		}

		if ft.fuelBurnKgps > 0.005 {
			burnRounded := math.Round(ft.fuelBurnKgps*100) / 100
			fuelBurnKgps = burnRounded
			rem := int(math.Round(curFuel / ft.fuelBurnKgps))
			if rem < 0 {
				rem = 0
			} else if rem > 36000 {
				rem = 36000
			}
			fuelRemSec = rem
			if rem <= 180 {
				fuelLow = true
			}
		}
	}

	tel["fuel_rem_sec"] = fuelRemSec
	tel["fuel_burn_kgps"] = fuelBurnKgps
	tel["fuel_low"] = fuelLow

	// 3. Overheat duration & severity level
	overheat, _ := tel["engine_overheat"].(bool)
	overheatSec := 0
	if overheat {
		if ft.overheatSince.IsZero() {
			ft.overheatSince = now
		}
		overheatSec = int(math.Round(now.Sub(ft.overheatSince).Seconds()))
		if overheatSec < 0 {
			overheatSec = 0
		}
	} else {
		ft.overheatSince = time.Time{}
	}

	waterVal, hasWater := toFloat(tel["water_temp_c"])
	oilVal, hasOil := toFloat(tel["oil_temp_c"])
	engVal, hasEng := toFloat(tel["engine_temp_c"])

	overheatLevel := "none"
	if (overheat && overheatSec >= 8) ||
		(hasWater && waterVal >= 115.0) ||
		(hasOil && oilVal >= 118.0) ||
		(hasEng && !hasWater && engVal >= 900.0) {
		overheatLevel = "critical"
	} else if overheat ||
		(hasWater && waterVal >= 102.0) ||
		(hasOil && oilVal >= 104.0) ||
		(hasEng && !hasWater && engVal >= 820.0) {
		overheatLevel = "warn"
	}

	tel["overheat_sec"] = overheatSec
	tel["overheat_level"] = overheatLevel

	// 4. Flight safety risks (Air / Heli only; recon UAVs are strictly silenced)
	stallRisk := false
	overspeedRisk := false
	highGRisk := false
	pullupRisk := false

	var acSpec *offlinedata.AircraftSpec
	var flightCfg FlightConfig
	if terrainCtx != nil {
		acSpec = terrainCtx.AircraftSpec
		flightCfg = terrainCtx.Config
	} else {
		flightCfg = FlightConfig{
			PullupAlertMode:       "combat",
			PullupMarginSec:       1.1,
			PhysicsMode:           "auto",
			StructuralWarnEnabled: true,
		}
	}
	if acSpec == nil {
		if sp, ok := tel["aircraft_spec"].(*offlinedata.AircraftSpec); ok {
			acSpec = sp
		}
	}

	uavKind := ResolveUAVKindFromTelemetryWithState(tel, indicators, st, acSpec)
	if uavKind != UAVKindNone {
		tel["is_uav"] = true
		tel["is_recon_uav"] = uavKind == UAVKindRecon
		tel["is_strike_ucav"] = uavKind == UAVKindStrike
		tel["uav_kind"] = string(uavKind)
	}

	isFlight := subMode == SubModeAir || subMode == SubModeHeli
	if uavKind == UAVKindRecon {
		ft.ridgeHitStreak = 0
		ft.hasSmoothRecClimb = false
		tel["pullup_reason"] = ""
		tel["pullup_caution"] = false
		tel["pullup_level"] = "none"
		tel["pullup_audio_suppressed"] = false
		tel["pullup_voice_muted"] = true
		tel["climb_advice"] = nil
	} else if isFlight {
		effAlt := 0.0
		hasAlt := false
		if hasRadioAlt && radioAltVal >= 0 {
			effAlt = radioAltVal
			hasAlt = true
		} else if altV, ok := toFloat(tel["altitude_m"]); ok {
			effAlt = altV
			hasAlt = true
		}

		effSpd := 0.0
		hasSpd := false
		if iasV, ok := toFloat(tel["ias_kmh"]); ok {
			effSpd = iasV
			hasSpd = true
		} else if spdV, ok := toFloat(tel["speed_kmh"]); ok {
			effSpd = spdV
			hasSpd = true
		}

		climbMps, hasClimb := toFloat(tel["climb_mps"])
		if hasClimb && climbMps > 2.5 {
			ft.climbPositiveStreak++
		} else {
			ft.climbPositiveStreak = 0
		}
		machVal, hasMach := toFloat(tel["mach"])
		pitchDeg, hasPitch := toFloat(tel["pitch_deg"])
		throttlePct, hasThrottle := toFloat(tel["throttle_pct"])
		if !hasThrottle && st != nil {
			if v, ok := firstFloatFromKeys(st, []string{"throttle 1, %", "throttle, %"}); ok {
				throttlePct = v
				hasThrottle = true
			}
		}
		if !hasThrottle && indicators != nil {
			if v, ok := toFloat(indicators["throttle"]); ok {
				if v <= 1.5 {
					v *= 100.0
				}
				throttlePct = v
				hasThrottle = true
			}
		}
		pullupReason := ""
		pullupCaution := false
		pullupLevel := "none"
		flightMode, tMargin := resolveFlightMarginSec(flightCfg)
		pullupVoiceMuted := flightMode == "visual_only"

		// Detect Arcade (AB) high-G physics automatically from /state Ny peaks
		gNow, hasGNow := toFloat(gLoad)
		refPullG := computeRefPulloutG(acSpec)
		if hasGNow {
			if math.Abs(gNow) > refPullG*1.15 {
				ft.abNyStreak++
				if ft.abNyStreak >= 2 || math.Abs(gNow) > refPullG*1.35 {
					ft.abDetected = true
				}
			} else {
				ft.abNyStreak = 0
			}
		}
		effPhysicsMode := resolveEffectivePhysicsMode(flightCfg, ft.abDetected)
		tel["physics_mode_effective"] = effPhysicsMode

		var gDot float64
		if hasGNow {
			if ft.hasPrevG && !ft.prevGAt.IsZero() {
				dtG := now.Sub(ft.prevGAt).Seconds()
				if dtG >= 0.02 && dtG <= 1.0 {
					gDot = (gNow - ft.prevGLoad) / dtG
				}
			}
			ft.prevGLoad = gNow
			ft.hasPrevG = true
			ft.prevGAt = now
		}

		if subMode == SubModeAir {
			stallRisk = evaluateStallRisk(
				uavKind,
				hasAlt, effAlt,
				hasSpd, effSpd,
				hasAoA, aoaVal,
				hasClimb, climbMps,
				hasPitch, pitchDeg,
				hasThrottle, throttlePct,
				acSpec,
			)

			// High-G wing-rip & Vne structural overspeed protection (independent from bombing overspeed)
			gPosRed, gNegRed, vneKmh, mne := estimateStructuralLimits(acSpec, effPhysicsMode)
			tel["g_limit_pos"] = math.Round(gPosRed*10) / 10
			tel["vne_kmh"] = math.Round(vneKmh)
			structuralMuted := !flightCfg.StructuralWarnEnabled
			tel["structural_warn_muted"] = structuralMuted

			rollAbs := 0.0
			if r, ok := toFloat(tel["roll_deg"]); ok {
				rollAbs = math.Abs(r)
			}

			if !structuralMuted && hasSpd {
				highSpeed := effSpd >= vneKmh*0.62 || (hasMach && machVal >= 0.78)
				if highSpeed && hasGNow {
					rollFactor := 1.0
					if rollAbs > 35.0 {
						rollFactor = 1.0 - math.Min(0.12, (rollAbs-35.0)/300.0)
					}
					if gNow >= gPosRed*0.86*rollFactor || gNow <= gNegRed*0.85 || (gDot >= 5.5 && gNow >= gPosRed*0.72) {
						highGRisk = true
						tel["high_g_hint"] = "过载·减速松杆"
					}
				}
				if effSpd >= vneKmh*0.93 || (hasMach && machVal >= mne*0.95) {
					overspeedRisk = true
					tel["vne_hint"] = "极速·减速"
				}
			}

			silenced := isPullupSilenced(tel, indicators, st, effSpd, climbMps, terrainCtx)
			baroAlt, hasBaroAlt := toFloat(tel["altitude_m"])

			// Resolve ground elevation and true AGL (radio altimeter > baro - terrain_3c > baro fallback)
			trueAgl := 0.0
			hasTrueAgl := false
			aglSource := "baro_fallback"
			if hasRadioAlt && radioAltVal >= 0 {
				trueAgl = radioAltVal
				hasTrueAgl = true
				aglSource = "radio_alt"
			}

			var tr terrainPullupResult
			if terrainCtx != nil && terrainCtx.QueryElevation != nil && hasBaroAlt && hasSpd {
				tr = evaluateForwardTerrainPullup(tel, baroAlt, effSpd, climbMps, ft.climbPositiveStreak, terrainCtx)
				if tr.HasGround {
					tel["ground_elev_m"] = tr.GroundElevM
					tel["terrain_elev_m"] = tr.GroundElevM
					tel["terrain_agl_m"] = tr.TerrainAglM
					tel["terrain_ahead_max_m"] = tr.AheadMaxM
					tel["pullup_safe_margin_m"] = tr.SafeMarginM
					tel["terrain_clearance_m"] = tr.MinClearM
					if !hasTrueAgl {
						trueAgl = tr.TerrainAglM
						hasTrueAgl = true
						aglSource = "terrain_3c"
					}
				}
			}
			if !hasTrueAgl && hasAlt {
				trueAgl = effAlt
				hasTrueAgl = true
			}
			if hasTrueAgl {
				tel["true_agl_m"] = math.Round(trueAgl*10) / 10
			}
			tel["agl_source"] = aglSource

			if !silenced && hasSpd {
				// 1. Forward ridge collision requires 3 consecutive frames to eliminate single-frame spike false alarms
				if tr.Triggered {
					ft.ridgeHitStreak++
				} else {
					ft.ridgeHitStreak = 0
				}
				if tr.Triggered && ft.ridgeHitStreak >= 3 {
					pullupRisk = true
					pullupLevel = "critical"
					pullupReason = "terrain_ridge"
					tel["terrain_impact_sec"] = tr.ImpactSec
					tel["pullup_tti_sec"] = tr.TTISec
					tel["pullup_t_pullout_sec"] = tr.TPulloutSec
				} else {
					// 2. Chinese-avionics level-off height envelope (silent in level flight, no |roll|>35 suppression)
					tasMps := effSpd / 3.6
					if t, ok := toFloat(tel["tas_kmh"]); ok && t > 50 {
						tasMps = t / 3.6
					}
					if hasTrueAgl && hasClimb {
						envLvl, hReq, tti, tPull := evaluateChinesePulloutEnvelope(trueAgl, tasMps, climbMps, rollAbs, tMargin, acSpec, effPhysicsMode)
						if hReq > 0 {
							tel["pullup_h_req_m"] = math.Round(hReq*10) / 10
						}
						if envLvl == "critical" {
							pullupRisk = true
							pullupLevel = "critical"
							pullupReason = "ground_dive"
							impSec := int(math.Ceil(tti))
							if impSec < 1 {
								impSec = 1
							}
							tel["terrain_impact_sec"] = impSec
							tel["pullup_tti_sec"] = math.Round(tti*10) / 10
							tel["pullup_t_pullout_sec"] = math.Round(tPull*10) / 10
						} else if envLvl == "caution" || tr.Caution || (tr.Triggered && ft.ridgeHitStreak > 0) {
							pullupCaution = true
							pullupLevel = "caution"
							if tr.Triggered || tr.Caution {
								pullupReason = "terrain_ridge"
								tel["terrain_impact_sec"] = tr.ImpactSec
								tel["pullup_tti_sec"] = tr.TTISec
								tel["pullup_t_pullout_sec"] = tr.TPulloutSec
							} else {
								pullupReason = "ground_dive"
								impSec := int(math.Ceil(tti))
								if impSec < 1 {
									impSec = 1
								}
								tel["terrain_impact_sec"] = impSec
								tel["pullup_tti_sec"] = math.Round(tti*10) / 10
								tel["pullup_t_pullout_sec"] = math.Round(tPull*10) / 10
							}
						}
					}
				}
			} else {
				ft.ridgeHitStreak = 0
			}
			if ca := ft.computeClimbAdvice(tel, subMode, acSpec, pullupRisk, stallRisk); ca != nil {
				tel["climb_advice"] = ca
			} else {
				tel["climb_advice"] = nil
			}
		} else if subMode == SubModeHeli {
			if hasSpd && effSpd >= 310.0 {
				overspeedRisk = true
			}
			tel["climb_advice"] = nil
			// Pull-up warning is fixed-wing only per avionics spec.
		}
		tel["pullup_reason"] = pullupReason
		tel["pullup_caution"] = pullupCaution
		tel["pullup_level"] = pullupLevel
		tel["pullup_audio_suppressed"] = false
		tel["pullup_voice_muted"] = pullupVoiceMuted
	} else {
		tel["climb_advice"] = nil
	}

	warnings := make([]string, 0, 6)
	if pullupRisk {
		warnings = append(warnings, "pullup")
	}
	if highGRisk {
		warnings = append(warnings, "high_g")
	}
	if stallRisk {
		warnings = append(warnings, "stall")
	}
	if overspeedRisk {
		warnings = append(warnings, "overspeed")
	}
	if overheatLevel == "critical" || overheat {
		warnings = append(warnings, "overheat")
	}
	if fuelLow {
		warnings = append(warnings, "fuel_low")
	}

	tel["stall_risk"] = stallRisk
	tel["high_g_risk"] = highGRisk
	tel["overspeed_risk"] = overspeedRisk
	tel["pullup_risk"] = pullupRisk
	tel["flight_warnings"] = warnings
}

// ComputeNearestFriendlyAirfield locates the closest friendly airfield to the player
// and computes distance (m), compass bearing (deg), relative bearing (deg), and ETA (sec).
func ComputeNearestFriendlyAirfield(objects []map[string]any, mapInfo map[string]any, headingDeg *float64, speedKmh *float64) *NearestAirfieldInfo {
	playerObj, playerOnMap, px, py := findPlayerObj(objects)
	if !playerOnMap {
		return nil
	}

	mapW := 2000.0
	mapH := 2000.0
	if b, ok := ExtractMapBounds(mapInfo); ok {
		mapW = b.Width()
		mapH = b.Height()
	}

	var best *NearestAirfieldInfo
	bestDist := math.Inf(1)

	for _, o := range objects {
		if o == nil {
			continue
		}
		role, _ := o["role"].(string)
		tLow, _ := o["type"].(string)
		if role != "airfield" && strings.ToLower(strings.TrimSpace(tLow)) != "airfield" {
			continue
		}
		if isHostileColor(o) {
			continue
		}
		ax, okX := toFloat(o["x"])
		ay, okY := toFloat(o["y"])
		if !okX || !okY {
			sx, ok0 := toFloat(o["sx"])
			sy, ok1 := toFloat(o["sy"])
			ex, ok2 := toFloat(o["ex"])
			ey, ok3 := toFloat(o["ey"])
			if ok0 && ok1 && ok2 && ok3 {
				ax = (sx + ex) / 2.0
				ay = (sy + ey) / 2.0
			} else {
				continue
			}
		}

		dxM := (ax - px) * mapW
		dyM := (ay - py) * mapH
		distM := math.Hypot(dxM, dyM)
		if distM < bestDist {
			bestDist = distM
			bearing := int(math.Round(wrapDeg360(math.Atan2(dyM, dxM)*180.0/math.Pi+90.0))) % 360
			best = &NearestAirfieldInfo{
				X:          ax,
				Y:          ay,
				DistM:      int(math.Round(distM)),
				BearingDeg: bearing,
			}
		}
	}

	if best == nil {
		return nil
	}

	var effHeading *float64
	if headingDeg != nil && !math.IsNaN(*headingDeg) {
		h := wrapDeg360(*headingDeg)
		effHeading = &h
	} else if playerObj != nil {
		if dx, okX := toFloat(playerObj["dx"]); okX {
			if dy, okY := toFloat(playerObj["dy"]); okY && (dx != 0 || dy != 0) {
				h := wrapDeg360(math.Atan2(dy, dx)*180.0/math.Pi + 90.0)
				effHeading = &h
			}
		}
	}
	if effHeading != nil {
		rel := int(math.Round(signedAngleDiffDeg(float64(best.BearingDeg), *effHeading)))
		best.RelBearingDeg = &rel
	}

	if speedKmh != nil && *speedKmh > 40.0 {
		mps := *speedKmh / 3.6
		eta := int(math.Round(float64(best.DistM) / mps))
		if eta < 0 {
			eta = 0
		}
		best.ETASec = &eta
	}

	return best
}

func resolvePlayerHeadingDeg(playerObj map[string]any, headingDeg *float64) *float64 {
	if headingDeg != nil && !math.IsNaN(*headingDeg) {
		h := wrapDeg360(*headingDeg)
		return &h
	}
	if playerObj != nil {
		if dx, okX := toFloat(playerObj["dx"]); okX {
			if dy, okY := toFloat(playerObj["dy"]); okY && (dx != 0 || dy != 0) {
				h := wrapDeg360(math.Atan2(dy, dx)*180.0/math.Pi + 90.0)
				return &h
			}
		}
	}
	return nil
}

func buildAirfieldBeacon(ax, ay, px, py, mapW, mapH float64, kind string, runwayLenM int, effHeading *float64, speedKmh *float64) *NearestAirfieldInfo {
	dxM := (ax - px) * mapW
	dyM := (ay - py) * mapH
	distM := math.Hypot(dxM, dyM)
	bearing := int(math.Round(wrapDeg360(math.Atan2(dyM, dxM)*180.0/math.Pi+90.0))) % 360
	info := &NearestAirfieldInfo{
		X:          ax,
		Y:          ay,
		DistM:      int(math.Round(distM)),
		BearingDeg: bearing,
		Kind:       kind,
		RunwayLenM: runwayLenM,
	}
	if effHeading != nil {
		rel := int(math.Round(signedAngleDiffDeg(float64(info.BearingDeg), *effHeading)))
		info.RelBearingDeg = &rel
	}
	if speedKmh != nil && *speedKmh > 40.0 {
		mps := *speedKmh / 3.6
		eta := int(math.Round(float64(info.DistM) / mps))
		if eta < 0 {
			eta = 0
		}
		info.ETASec = &eta
	}
	return info
}

// ComputeEnemyAirfields locates the nearest hostile fixed-wing airfield/air-spawn
// and nearest hostile helicopter pad/spawn from /map_obj.json.
// Long runways (>=400m) map to fixed-wing; short runways/pads (<350m) map to heli.
// In pure air battles with multiple long runways and no heliport, enemyHeli stays nil.
func ComputeEnemyAirfields(objects []map[string]any, mapInfo map[string]any, headingDeg *float64, speedKmh *float64) (enemyFixed *NearestAirfieldInfo, enemyHeli *NearestAirfieldInfo) {
	playerObj, playerOnMap, px, py := findPlayerObj(objects)
	if !playerOnMap {
		return nil, nil
	}
	mapW := 2000.0
	mapH := 2000.0
	if b, ok := ExtractMapBounds(mapInfo); ok {
		mapW = b.Width()
		mapH = b.Height()
	}

	bestFixedDist := math.Inf(1)
	bestSpawnFixedDist := math.Inf(1)
	var bestSpawnFixed *NearestAirfieldInfo

	bestHeliDist := math.Inf(1)
	bestSpawnHeliDist := math.Inf(1)
	var bestSpawnHeli *NearestAirfieldInfo

	effHeading := resolvePlayerHeadingDeg(playerObj, headingDeg)

	for _, o := range objects {
		if o == nil || !isHostileColor(o) {
			continue
		}
		role, _ := o["role"].(string)
		typeStr, _ := o["type"].(string)
		iconStr, _ := o["icon"].(string)
		tLow := strings.ToLower(strings.TrimSpace(typeStr))
		iLow := strings.ToLower(strings.TrimSpace(iconStr))

		if role == "airfield" || tLow == "airfield" {
			sx, ok0 := toFloat(o["sx"])
			sy, ok1 := toFloat(o["sy"])
			ex, ok2 := toFloat(o["ex"])
			ey, ok3 := toFloat(o["ey"])
			hasSeg := ok0 && ok1 && ok2 && ok3
			ax, okX := toFloat(o["x"])
			ay, okY := toFloat(o["y"])
			if !okX || !okY {
				if hasSeg {
					ax = (sx + ex) / 2.0
					ay = (sy + ey) / 2.0
				} else {
					continue
				}
			}

			distM := math.Hypot((ax-px)*mapW, (ay-py)*mapH)
			if hasSeg {
				lenM := math.Hypot((ex-sx)*mapW, (ey-sy)*mapH)
				if lenM >= 400.0 {
					if distM < bestFixedDist {
						bestFixedDist = distM
						enemyFixed = buildAirfieldBeacon(ax, ay, px, py, mapW, mapH, "runway", int(math.Round(lenM)), effHeading, speedKmh)
					}
				} else if lenM < 350.0 {
					if distM < bestHeliDist {
						bestHeliDist = distM
						enemyHeli = buildAirfieldBeacon(ax, ay, px, py, mapW, mapH, "heliport", int(math.Round(lenM)), effHeading, speedKmh)
					}
				}
			} else if strings.Contains(iLow, "heli") || strings.Contains(tLow, "heli") {
				if distM < bestHeliDist {
					bestHeliDist = distM
					enemyHeli = buildAirfieldBeacon(ax, ay, px, py, mapW, mapH, "heliport", 0, effHeading, speedKmh)
				}
			} else {
				if distM < bestFixedDist {
					bestFixedDist = distM
					enemyFixed = buildAirfieldBeacon(ax, ay, px, py, mapW, mapH, "runway", 0, effHeading, speedKmh)
				}
			}
			continue
		}

		if role == "spawn_enemy" || strings.HasPrefix(tLow, "respawn_base") {
			ax, okX := toFloat(o["x"])
			ay, okY := toFloat(o["y"])
			if !okX || !okY {
				continue
			}
			distM := math.Hypot((ax-px)*mapW, (ay-py)*mapH)
			if strings.Contains(tLow, "heli") || strings.Contains(iLow, "heli") {
				if distM < bestSpawnHeliDist {
					bestSpawnHeliDist = distM
					bestSpawnHeli = buildAirfieldBeacon(ax, ay, px, py, mapW, mapH, "heli_spawn", 0, effHeading, speedKmh)
				}
			} else if containsAny(tLow, []string{"fighter", "bomber", "assault", "attacker"}) ||
				containsAny(iLow, []string{"fighter", "bomber", "assault", "attacker"}) {
				if distM < bestSpawnFixedDist {
					bestSpawnFixedDist = distM
					bestSpawnFixed = buildAirfieldBeacon(ax, ay, px, py, mapW, mapH, "air_spawn", 0, effHeading, speedKmh)
				}
			}
		}
	}

	if enemyFixed == nil {
		enemyFixed = bestSpawnFixed
	}
	if enemyHeli == nil {
		enemyHeli = bestSpawnHeli
	}
	return enemyFixed, enemyHeli
}
