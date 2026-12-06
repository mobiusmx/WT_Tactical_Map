package wtclient

import (
	"math"
	"strings"
	"sync"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

const (
	gravityMps2          = 9.80665
	gasConstantAir       = 287.05287
	isaTempSeaLevel      = 288.15
	isaPresSeaLevel      = 101325.0
	isaLapseRate         = 0.0065
	isaTemp11k           = isaTempSeaLevel - isaLapseRate*11000.0
	isaPres11k           = 22632.06
	bombRK4Dt            = 0.05
	bombRK4MaxTime       = 180.0
	bombSystemLatencySec = 0.065 // 8111 poll + audio output latency compensation
)

// BombingConfig controls server-side bombing guidance evaluation.
type BombingConfig struct {
	Enabled            bool
	SelectedBombID     string
	BombByVehicle      map[string]string
	ManualTargetX      *float64
	ManualTargetY      *float64
	ShowCasCorridors   bool
	ReleaseDelaySec    float64
	ReleaseLeadMs      *int
	FuzeDelaySec       float64
	FollowInGameMarker bool
}

// BombSolveInput holds aerodynamic & kinematic initial conditions for RK4 trajectory integration.
type BombSolveInput struct {
	Bomb        offlinedata.BombSpec
	PlaneAltM   float64
	TargetElevM float64
	TasMps      float64
	ClimbMps    float64
}

// BombSolveResult summarizes the RK4 ballistic solution from release to ground impact.
type BombSolveResult struct {
	Valid          bool    `json:"valid"`
	DropRangeM     float64 `json:"drop_range_m"`
	TimeOfFlightS  float64 `json:"time_of_flight_sec"`
	ImpactSpeedMps float64 `json:"impact_speed_mps"`
}

// BombingGuidance is published in /api/state as "bombing_guidance" when active.
type BombingGuidance struct {
	Enabled              bool     `json:"enabled"`
	Valid                bool     `json:"valid"`
	BombID               string   `json:"bomb_id"`
	BombName             string   `json:"bomb_name"`
	BombShortTag         string   `json:"bomb_short_tag,omitempty"`
	BombMassKg           float64  `json:"bomb_mass_kg,omitempty"`
	BombDragLabel        string   `json:"bomb_drag_label,omitempty"`
	BombCategory         string   `json:"bomb_category"`
	IsRetarded           bool     `json:"is_retarded"`
	DropRangeM           float64  `json:"drop_range_m"`
	ReleaseRangeM        float64  `json:"release_range_m"`
	ReleaseDelaySec      float64  `json:"release_delay_sec"`
	TimeOfFlightS        float64  `json:"time_of_flight_sec"`
	ImpactSpeedMps       float64  `json:"impact_speed_mps"`
	DiveAngleDeg         float64  `json:"dive_angle_deg"`
	DiveTooSteep         bool     `json:"dive_too_steep"`
	PlaneAltM            float64  `json:"plane_alt_m"`
	TargetElevM          float64  `json:"target_elev_m"`
	ElevSource           string   `json:"elev_source"`   // "terrain_3c" | "estimated"
	TargetSource         string   `json:"target_source"` // "manual" | "ingame_marker" | "auto_base" | "none"
	TargetSourceTag      string   `json:"target_source_tag,omitempty"`
	TargetName           string   `json:"target_name,omitempty"`
	TargetAligned        bool     `json:"target_aligned"`
	TargetX              *float64 `json:"target_x,omitempty"`
	TargetY              *float64 `json:"target_y,omitempty"`
	CCIPX                *float64 `json:"ccip_x,omitempty"`
	CCIPY                *float64 `json:"ccip_y,omitempty"`
	ReleaseX             *float64 `json:"release_x,omitempty"`
	ReleaseY             *float64 `json:"release_y,omitempty"`
	DistToTargetM        *float64 `json:"dist_to_target_m,omitempty"`
	DistToReleaseM       *float64 `json:"dist_to_release_m,omitempty"`
	BearingDeg           *float64 `json:"bearing_deg,omitempty"`
	HeadingErrorDeg      *float64 `json:"heading_error_deg,omitempty"`
	LateralErrM          *float64 `json:"lateral_err_m,omitempty"`
	LateralZone          string   `json:"lateral_zone,omitempty"` // "green" | "yellow" | "red"
	AutoZoomScaleDeg     float64  `json:"auto_zoom_scale_deg,omitempty"`
	TimeToReleaseS       *float64 `json:"time_to_release_sec,omitempty"`
	InReleaseWindow      bool     `json:"in_release_window"`
	ReleaseBlockedReason string   `json:"release_blocked_reason,omitempty"`
	AttitudeUnstable     bool     `json:"attitude_unstable"`
	AttitudeHint         string   `json:"attitude_hint,omitempty"`
	BombOverspeed        bool     `json:"bomb_overspeed"`
	BombOverspeedHint    string   `json:"bomb_overspeed_hint,omitempty"`
	SweepMode            bool     `json:"sweep_mode"`
	SweepRemainM         *float64 `json:"sweep_remain_m,omitempty"`
	SystemLatencyMs      int      `json:"system_latency_ms,omitempty"`
	ReleaseLeadMs        int      `json:"release_lead_ms"`
	SmoothLongAccelMps2  float64  `json:"smooth_long_accel_mps2,omitempty"`
	RollLevelCue         string   `json:"roll_level_cue,omitempty"`
	TurnRateDegS         *float64 `json:"turn_rate_deg_s,omitempty"`
	PredictedTrackDeg    *float64 `json:"predicted_track_deg,omitempty"`
	ActivePitchManeuver  bool     `json:"active_pitch_maneuver,omitempty"`
	Reason               string   `json:"reason,omitempty"`
}

// ActiveBombDrop represents one released bomb salvo tracked until impact/detonation.
type ActiveBombDrop struct {
	ID              int     `json:"id"`
	BombID          string  `json:"bomb_id"`
	BombName        string  `json:"bomb_name"`
	Key             string  `json:"key,omitempty"`
	ReleasedAtMs    int64   `json:"released_at_ms"`
	ImpactAtMs      int64   `json:"impact_at_ms"`
	DetonateAtMs    int64   `json:"detonate_at_ms"`
	TotalFlightS    float64 `json:"total_flight_sec"`
	FuzeDelayS      float64 `json:"fuze_delay_sec"`
	RemainImpactS   float64 `json:"remain_impact_sec"`
	RemainDetonateS float64 `json:"remain_detonate_sec"`
	ImpactX         float64 `json:"impact_x"`
	ImpactY         float64 `json:"impact_y"`
	JustDetonated   bool    `json:"just_detonated"`
}

// oneEuroFilter implements an adaptive low-pass filter that heavily smooths
// jittery micro-movements while snapping immediately to intentional fast turns.
type oneEuroFilter struct {
	initialized bool
	prevX       float64
	prevEdx     float64
	minCutoff   float64
	beta        float64
	dCutoff     float64
}

func newOneEuroFilter(minCutoff, beta, dCutoff float64) oneEuroFilter {
	return oneEuroFilter{
		minCutoff: minCutoff,
		beta:      beta,
		dCutoff:   dCutoff,
	}
}

func (f *oneEuroFilter) Reset() {
	f.initialized = false
	f.prevX = 0
	f.prevEdx = 0
}

func oneEuroAlpha(cutoff, dt float64) float64 {
	if cutoff <= 0 || dt <= 0 {
		return 1.0
	}
	tau := 1.0 / (2.0 * math.Pi * cutoff)
	return 1.0 / (1.0 + tau/dt)
}

func (f *oneEuroFilter) Filter(x, dt float64) float64 {
	if !f.initialized || dt <= 0 || dt > 1.0 {
		f.initialized = true
		f.prevX = x
		f.prevEdx = 0
		return x
	}
	dx := (x - f.prevX) / dt
	aD := oneEuroAlpha(f.dCutoff, dt)
	edx := aD*dx + (1.0-aD)*f.prevEdx
	cutoff := f.minCutoff + f.beta*math.Abs(edx)
	a := oneEuroAlpha(cutoff, dt)
	out := a*x + (1.0-a)*f.prevX
	f.prevX = out
	f.prevEdx = edx
	return out
}

// BombingTracker maintains stateful smoothing, turn-rate/AoS lead, base-lock hysteresis,
// and multi-salvo bomb impact countdowns across frames.
type BombingTracker struct {
	mu                sync.Mutex
	lastMatchID       string
	lastAt            time.Time
	smoothVy          float64
	hasSmoothVy       bool
	prevRawVy         float64
	hasPrevRawVy      bool
	vyRate            float64
	prevInstVyRate    float64
	hasPrevInstVyRate bool
	prevPitchDeg      float64
	hasPrevPitch      bool
	smoothPitchRate   float64
	smoothGammaDeg    float64
	hasSmoothGamma    bool
	prevCompassDeg    float64
	hasPrevCompass    bool
	smoothCompassRate float64
	smoothPsiDot      float64
	smoothAoS         float64
	hasSmoothAoS      bool
	cdiFilter         oneEuroFilter
	lastTargetX       float64
	lastTargetY       float64
	hasLastTarget     bool
	lastDropRangeM    float64
	hasLastDropR      bool
	dropRangeRate     float64
	prevInstDropRate  float64
	hasPrevInstDropR  bool
	prevHorizMps      float64
	hasPrevHorizMps   bool
	smoothLongAccel   float64
	prevTasMps        float64
	hasPrevTasMps     bool
	smoothTasAccel    float64
	lockedBaseX       float64
	lockedBaseY       float64
	hasLockedBase     bool
	baseLockEngaged   bool
	manualWorldX      float64
	manualWorldZ      float64
	hasManualWorld    bool
	lastManualRawX    float64
	lastManualRawY    float64
	hasLastManualRaw  bool
	lastBounds        MapBounds
	hasLastBounds     bool
	nextDropID        int
	activeDrops       []ActiveBombDrop
	dropLogger        *BombDropLogger
}

func NewBombingTracker() *BombingTracker {
	return &BombingTracker{
		cdiFilter: newOneEuroFilter(0.85, 0.18, 1.0),
	}
}

func (bt *BombingTracker) resetMatchStateLocked() {
	bt.lastAt = time.Time{}
	bt.smoothVy = 0
	bt.hasSmoothVy = false
	bt.prevRawVy = 0
	bt.hasPrevRawVy = false
	bt.vyRate = 0
	bt.prevInstVyRate = 0
	bt.hasPrevInstVyRate = false
	bt.prevPitchDeg = 0
	bt.hasPrevPitch = false
	bt.smoothPitchRate = 0
	bt.smoothGammaDeg = 0
	bt.hasSmoothGamma = false
	bt.prevCompassDeg = 0
	bt.hasPrevCompass = false
	bt.smoothCompassRate = 0
	bt.smoothPsiDot = 0
	bt.smoothAoS = 0
	bt.hasSmoothAoS = false
	bt.cdiFilter.Reset()
	bt.lastTargetX = 0
	bt.lastTargetY = 0
	bt.hasLastTarget = false
	bt.lastDropRangeM = 0
	bt.hasLastDropR = false
	bt.dropRangeRate = 0
	bt.prevInstDropRate = 0
	bt.hasPrevInstDropR = false
	bt.prevHorizMps = 0
	bt.hasPrevHorizMps = false
	bt.smoothLongAccel = 0
	bt.prevTasMps = 0
	bt.hasPrevTasMps = false
	bt.smoothTasAccel = 0
	bt.lockedBaseX = 0
	bt.lockedBaseY = 0
	bt.hasLockedBase = false
	bt.baseLockEngaged = false
	bt.manualWorldX = 0
	bt.manualWorldZ = 0
	bt.hasManualWorld = false
	bt.lastManualRawX = 0
	bt.lastManualRawY = 0
	bt.hasLastManualRaw = false
	bt.lastBounds = MapBounds{}
	bt.hasLastBounds = false
	bt.activeDrops = nil
}

func (bt *BombingTracker) Reset() {
	bt.mu.Lock()
	defer bt.mu.Unlock()
	bt.lastMatchID = ""
	bt.resetMatchStateLocked()
}

// SetDropLogPath enables asynchronous JSONL bomb drop black-box logging to path.
func (bt *BombingTracker) SetDropLogPath(path string) {
	if bt == nil {
		return
	}
	bt.mu.Lock()
	old := bt.dropLogger
	if path != "" {
		bt.dropLogger = NewBombDropLogger(path)
	} else {
		bt.dropLogger = nil
	}
	bt.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// CloseDropLog flushes and closes the bomb drop black-box logger.
func (bt *BombingTracker) CloseDropLog() {
	if bt == nil {
		return
	}
	bt.mu.Lock()
	old := bt.dropLogger
	bt.dropLogger = nil
	bt.mu.Unlock()
	if old != nil {
		old.Close()
	}
}

// BombingEvalInput aggregates live telemetry, map context, and user config.
type BombingEvalInput struct {
	OfflineStore *offlinedata.Store
	Config       BombingConfig
	Telemetry    map[string]any
	MapInfo      map[string]any
	Objects      []map[string]any
	MatchID      string
}

func isaDensityAndSound(altM float64) (rho, soundMps float64) {
	h := altM
	if h < 0 {
		h = 0
	} else if h > 20000 {
		h = 20000
	}
	var temp, pres float64
	if h <= 11000.0 {
		temp = isaTempSeaLevel - isaLapseRate*h
		pres = isaPresSeaLevel * math.Pow(temp/isaTempSeaLevel, gravityMps2/(isaLapseRate*gasConstantAir))
	} else {
		temp = isaTemp11k
		pres = isaPres11k * math.Exp(-gravityMps2*(h-11000.0)/(gasConstantAir*temp))
	}
	rho = pres / (gasConstantAir * temp)
	soundMps = math.Sqrt(1.4 * gasConstantAir * temp)
	return rho, soundMps
}

func machDragMultiplier(mach float64) float64 {
	if mach <= 0.85 {
		return 1.0
	}
	if mach <= 1.05 {
		return 1.0 + ((mach-0.85)/0.20)*0.18
	}
	if mach <= 1.45 {
		return 1.18 - ((mach-1.05)/0.40)*0.08
	}
	return 1.10
}

func bombDragAreas(spec offlinedata.BombSpec) (cda0, cdaBrake, tOpen0, tOpen1 float64) {
	cal := spec.CaliberM
	if cal < 0.05 {
		cal = 0.25
	}
	area := math.Pi * (cal * 0.5) * (cal * 0.5)

	// Base zero-lift Cd referenced to frontal cross-section area (never conflate pylon drag_cx with free-fall Cd*A).
	baseCd := 0.112
	if spec.LengthM > 0 && cal > 0 {
		fineness := spec.LengthM / cal
		switch {
		case fineness >= 7.5:
			baseCd = 0.090 // streamlined low-drag GP (e.g. Mk82/83/84)
		case fineness <= 4.5:
			baseCd = 0.150 // stubby WWII GP
		default:
			baseCd = 0.112
		}
	}
	cxMult := 1.0
	if spec.CxK != nil && *spec.CxK > 0 {
		cxMult = *spec.CxK
		if cxMult < 0.4 {
			cxMult = 0.4
		} else if cxMult > 2.8 {
			cxMult = 2.8
		}
	}
	cda0 = baseCd * cxMult * area

	tOpen0 = 0.3
	tOpen1 = 0.55
	if len(spec.BrakeTimeS) >= 2 {
		tOpen0 = math.Max(0.05, spec.BrakeTimeS[0])
		tOpen1 = math.Max(tOpen0+0.05, spec.BrakeTimeS[1])
	} else if len(spec.BrakeTimeS) == 1 {
		tOpen0 = math.Max(0.05, spec.BrakeTimeS[0])
		tOpen1 = tOpen0 + 0.25
	}

	if spec.BrakeCxK != nil && *spec.BrakeCxK >= 1.0 {
		cdaBrake = cda0 + area*((*spec.BrakeCxK)*0.25)
	} else if strings.EqualFold(spec.Category, "retarded") {
		cdaBrake = cda0 + area*12.0
	} else {
		cdaBrake = cda0
	}
	return cda0, cdaBrake, tOpen0, tOpen1
}

// SolveBombTrajectory runs a lightweight fixed-step RK4 integration for bomb drop ballistics.
func SolveBombTrajectory(in BombSolveInput) BombSolveResult {
	if in.PlaneAltM <= in.TargetElevM+5.0 || in.TasMps < 20.0 {
		return BombSolveResult{Valid: false}
	}

	mass := in.Bomb.MassKg
	if mass <= 1.0 {
		mass = 240.0
	}
	cda0, cdaBrake, tOpen0, tOpen1 := bombDragAreas(in.Bomb)

	vy0 := in.ClimbMps
	maxVy := in.TasMps * 0.92
	if vy0 > maxVy {
		vy0 = maxVy
	} else if vy0 < -maxVy {
		vy0 = -maxVy
	}
	vx0 := math.Sqrt(math.Max(1.0, in.TasMps*in.TasMps-vy0*vy0))

	x := 0.0
	y := in.PlaneAltM
	vx := vx0
	vy := vy0
	t := 0.0
	dt := bombRK4Dt

	deriv := func(tc, yc, vxc, vyc float64) (dx, dy, dvx, dvy float64) {
		rho, sound := isaDensityAndSound(yc)
		spd := math.Hypot(vxc, vyc)
		cda := cda0
		if cdaBrake > cda0 && tc > tOpen0 {
			frac := (tc - tOpen0) / (tOpen1 - tOpen0)
			if frac > 1.0 {
				frac = 1.0
			}
			cda = cda0 + (cdaBrake-cda0)*frac
		}
		if sound > 1.0 {
			cda *= machDragMultiplier(spd / sound)
		}
		k := 0.5 * rho * spd * cda / mass
		return vxc, vyc, -k * vxc, -gravityMps2 - k*vyc
	}

	for t < bombRK4MaxTime && y > in.TargetElevM {
		dx1, dy1, dvx1, dvy1 := deriv(t, y, vx, vy)
		dx2, dy2, dvx2, dvy2 := deriv(t+0.5*dt, y+0.5*dt*dy1, vx+0.5*dt*dvx1, vy+0.5*dt*dvy1)
		dx3, dy3, dvx3, dvy3 := deriv(t+0.5*dt, y+0.5*dt*dy2, vx+0.5*dt*dvx2, vy+0.5*dt*dvy2)
		dx4, dy4, dvx4, dvy4 := deriv(t+dt, y+dt*dy3, vx+dt*dvx3, vy+dt*dvy3)

		nx := x + (dt/6.0)*(dx1+2*dx2+2*dx3+dx4)
		ny := y + (dt/6.0)*(dy1+2*dy2+2*dy3+dy4)
		nvx := vx + (dt/6.0)*(dvx1+2*dvx2+2*dvx3+dvx4)
		nvy := vy + (dt/6.0)*(dvy1+2*dvy2+2*dvy3+dvy4)

		if ny <= in.TargetElevM {
			denom := y - ny
			frac := 1.0
			if denom > 1e-6 {
				frac = (y - in.TargetElevM) / denom
				if frac < 0 {
					frac = 0
				} else if frac > 1 {
					frac = 1
				}
			}
			dropX := x + frac*(nx-x)
			tof := t + frac*dt
			ivx := vx + frac*(nvx-vx)
			ivy := vy + frac*(nvy-vy)
			return BombSolveResult{
				Valid:          true,
				DropRangeM:     math.Round(dropX*10) / 10,
				TimeOfFlightS:  math.Round(tof*100) / 100,
				ImpactSpeedMps: math.Round(math.Hypot(ivx, ivy)*10) / 10,
			}
		}

		x, y, vx, vy = nx, ny, nvx, nvy
		t += dt
	}

	return BombSolveResult{Valid: false}
}

func defaultFallbackBombSpec() offlinedata.BombSpec {
	return offlinedata.BombSpec{
		BombID:   "fallback_250kg",
		NameEn:   "250 kg GP",
		NameZh:   "250kg 常规炸弹",
		Category: "conventional",
		MassKg:   240.9,
		CaliberM: 0.273,
		DragCx:   0.0257,
	}
}

func bombDragLabel(spec offlinedata.BombSpec) string {
	if strings.EqualFold(spec.Category, "retarded") || (spec.BrakeCxK != nil && *spec.BrakeCxK >= 1.0) {
		return "高阻"
	}
	if strings.EqualFold(spec.Category, "guided") {
		return "制导"
	}
	cal := spec.CaliberM
	if cal > 0 && spec.LengthM > 0 && (spec.LengthM/cal) >= 6.5 {
		return "低阻"
	}
	low := strings.ToLower(spec.BombID + " " + spec.NameEn)
	if strings.Contains(low, "ldgp") || strings.Contains(low, "mk_82") || strings.Contains(low, "mk_83") || strings.Contains(low, "mk_84") {
		return "低阻"
	}
	return "常规"
}

func formatBombShortTag(spec offlinedata.BombSpec) string {
	idLow := strings.ToLower(spec.BombID)
	nameLow := strings.ToLower(spec.NameEn + " " + spec.NameZh)
	isRet := strings.EqualFold(spec.Category, "retarded") || (spec.BrakeCxK != nil && *spec.BrakeCxK >= 1.0)
	var tag string
	switch {
	case strings.Contains(idLow, "mk_84") || strings.Contains(idLow, "mk84") || strings.Contains(nameLow, "mk84"):
		tag = "Mk84"
	case strings.Contains(idLow, "mk_83") || strings.Contains(idLow, "mk83") || strings.Contains(nameLow, "mk83"):
		tag = "Mk83"
	case strings.Contains(idLow, "mk_82") || strings.Contains(idLow, "mk82") || strings.Contains(nameLow, "mk82"):
		tag = "Mk82"
	case strings.Contains(idLow, "anm65") || strings.Contains(idLow, "an_m65"):
		tag = "AN-M65"
	case strings.Contains(idLow, "anm64") || strings.Contains(idLow, "an_m64"):
		tag = "AN-M64"
	case strings.Contains(idLow, "fab_500") || strings.Contains(idLow, "fab500"):
		tag = "FAB-500"
	case strings.Contains(idLow, "fab_250") || strings.Contains(idLow, "fab250"):
		tag = "FAB-250"
	case strings.Contains(idLow, "sc_500") || strings.Contains(idLow, "sc500"):
		tag = "SC500"
	case strings.Contains(idLow, "sc_250") || strings.Contains(idLow, "sc250"):
		tag = "SC250"
	default:
		base := strings.TrimSpace(spec.NameEn)
		if base == "" {
			base = strings.TrimSpace(spec.NameZh)
		}
		if base == "" {
			base = spec.BombID
		}
		for _, drop := range []string{"2000 lb", "1000 lb", "500 lb", "250 lb", "LDGP", "Snakeye"} {
			base = strings.ReplaceAll(base, drop, "")
		}
		base = strings.Join(strings.Fields(base), " ")
		runes := []rune(base)
		if len(runes) > 14 {
			base = string(runes[:14])
		}
		tag = base
	}
	if tag == "" {
		tag = spec.BombID
	}
	if isRet && !strings.Contains(tag, "高阻") {
		tag += "·高阻"
	}
	return tag
}

func selectBombSpec(store *offlinedata.Store, vehType, preferredID string, bombByVehicle map[string]string) offlinedata.BombSpec {
	if store != nil {
		if vehType != "" && len(bombByVehicle) > 0 {
			rawLow := strings.ToLower(strings.TrimSpace(vehType))
			normVeh := offlinedata.NormalizeKey(vehType)
			for _, vk := range []string{rawLow, normVeh} {
				if vk == "" {
					continue
				}
				if mappedID := strings.TrimSpace(strings.ToLower(bombByVehicle[vk])); mappedID != "" {
					if b, ok := store.GetBombSpec(mappedID); ok {
						return b
					}
				}
			}
		}
		if preferredID != "" {
			if b, ok := store.GetBombSpec(preferredID); ok {
				return b
			}
		}
		if vehType != "" {
			if acB, ok := store.LookupAircraftBombs(vehType); ok {
				if defID := store.PickDefaultBombID(acB); defID != "" {
					if b, ok := store.GetBombSpec(defID); ok {
						return b
					}
				}
			}
		}
		if b, ok := store.GetBombSpec("us_500lb_mk_82_ldgp"); ok {
			return b
		}
	}
	return defaultFallbackBombSpec()
}

func resolvePlayerPosAndHeading(tel map[string]any, objects []map[string]any) (px, py, hdgDeg float64, okPos, okHdg bool) {
	playerObj, hasPos, _, x, y := findPlayerObjDetailed(objects)
	if hasPos && !math.IsNaN(x) && !math.IsInf(x, 0) && !math.IsNaN(y) && !math.IsInf(y, 0) {
		px, py, okPos = x, y, true
	}
	// Primary: high-precision /indicators compass heading (immune to map_obj quantization jitter)
	if tel != nil {
		if h, ok := toFloat(tel["heading_deg"]); ok && !math.IsNaN(h) && !math.IsInf(h, 0) {
			hdgDeg = wrapDeg360(h)
			okHdg = true
		}
	}
	// Fallback: map_obj.json player track vector when compass is absent
	if !okHdg && playerObj != nil {
		if dx, okX := toFloat(playerObj["dx"]); okX {
			if dy, okY := toFloat(playerObj["dy"]); okY && math.Hypot(dx, dy) > 1e-4 {
				hdgDeg = wrapDeg360(math.Atan2(dy, dx)*180.0/math.Pi + 90.0)
				okHdg = true
			}
		}
	}
	return px, py, hdgDeg, okPos, okHdg
}

func findInGameBombingMarker(objects []map[string]any) (tx, ty float64, name string, ok bool) {
	for _, o := range objects {
		if o == nil {
			continue
		}
		role, _ := o["role"].(string)
		if role != "ping" {
			continue
		}
		pk := strings.ToLower(strings.TrimSpace(stringVal(o["ping_kind"])))
		if pk != "bomb_target" {
			continue
		}
		ox, okX := toFloat(o["x"])
		oy, okY := toFloat(o["y"])
		if !okX || !okY {
			continue
		}
		return ox, oy, "轰炸目标·游戏标点", true
	}
	return 0, 0, "", false
}

// ConstantAngleReleaseResult holds the iterative constant-flight-path-angle release solution.
type ConstantAngleReleaseResult struct {
	Valid         bool
	TauStarS      float64
	ReleaseRangeM float64
	ReleaseAltM   float64
	DiveTooSteep  bool
}

// SolveConstantAngleRelease solves for release time tau* along a constant flight-path-angle ray:
// D0 - closingMps * tau - R_drop(H0 + vyMps * tau) = 0, then applies releaseDelaySec.
func SolveConstantAngleRelease(bomb offlinedata.BombSpec, altM, targetElevM, tasMps, vyMps, distM, closingMps, releaseDelaySec float64) ConstantAngleReleaseResult {
	if closingMps <= 15.0 || tasMps < 20.0 {
		return ConstantAngleReleaseResult{Valid: false}
	}
	res0 := SolveBombTrajectory(BombSolveInput{
		Bomb:        bomb,
		PlaneAltM:   altM,
		TargetElevM: targetElevM,
		TasMps:      tasMps,
		ClimbMps:    vyMps,
	})
	if !res0.Valid {
		return ConstantAngleReleaseResult{Valid: false}
	}

	evalF := func(tau float64) (f float64, rDrop float64, hTau float64, ok bool) {
		hTau = altM + vyMps*tau
		if hTau <= targetElevM+10.0 {
			return 0, 0, hTau, false
		}
		sol := SolveBombTrajectory(BombSolveInput{
			Bomb:        bomb,
			PlaneAltM:   hTau,
			TargetElevM: targetElevM,
			TasMps:      tasMps,
			ClimbMps:    vyMps,
		})
		if !sol.Valid {
			return 0, 0, hTau, false
		}
		rDrop = sol.DropRangeM
		f = (distM - closingMps*tau) - rDrop
		return f, rDrop, hTau, true
	}

	tau := (distM - res0.DropRangeM) / closingMps
	if vyMps < -1.0 {
		maxSafeTau := (altM - (targetElevM + 20.0)) / (-vyMps)
		if tau > maxSafeTau {
			// Check if aircraft hits ground before reaching release distance
			dAtGround := distM - closingMps*maxSafeTau
			solMin := SolveBombTrajectory(BombSolveInput{
				Bomb:        bomb,
				PlaneAltM:   targetElevM + 25.0,
				TargetElevM: targetElevM,
				TasMps:      tasMps,
				ClimbMps:    vyMps,
			})
			minDrop := 0.0
			if solMin.Valid {
				minDrop = solMin.DropRangeM
			}
			if dAtGround > minDrop+25.0 {
				return ConstantAngleReleaseResult{Valid: false, DiveTooSteep: true}
			}
			tau = maxSafeTau * 0.9
		}
	}

	// 4 secant/fixed-point iterations for tau*
	bestTau := tau
	bestRDrop := res0.DropRangeM
	bestAlt := altM
	for i := 0; i < 4; i++ {
		f0, r0, h0, ok0 := evalF(bestTau)
		if !ok0 {
			if vyMps < -1.0 {
				return ConstantAngleReleaseResult{Valid: false, DiveTooSteep: true}
			}
			break
		}
		bestRDrop = r0
		bestAlt = h0
		if math.Abs(f0) < 1.5 {
			break
		}
		eps := 0.25
		if bestTau < 0 {
			eps = -0.25
		}
		f1, _, _, ok1 := evalF(bestTau + eps)
		if ok1 {
			df := (f1 - f0) / eps
			if math.Abs(df) > 5.0 {
				step := f0 / df
				if step > 8.0 {
					step = 8.0
				} else if step < -8.0 {
					step = -8.0
				}
				bestTau -= step
				continue
			}
		}
		bestTau += f0 / closingMps
	}

	if vyMps < -1.0 && altM+vyMps*bestTau <= targetElevM+15.0 {
		return ConstantAngleReleaseResult{Valid: false, DiveTooSteep: true}
	}

	// Shift release range forward by closingMps * releaseDelaySec so ring edge aligns with T-0.0s
	effReleaseRange := bestRDrop + closingMps*releaseDelaySec
	if effReleaseRange < 0 {
		effReleaseRange = 0
	}
	return ConstantAngleReleaseResult{
		Valid:         true,
		TauStarS:      bestTau - releaseDelaySec,
		ReleaseRangeM: effReleaseRange,
		ReleaseAltM:   bestAlt,
	}
}

func worldDeltaAndBearing(ax, ay, bx, by float64, mapInfo map[string]any, mapW, mapH float64) (dWX, dWZ, distM, brgDeg float64) {
	if wxA, wzA, okA := offlinedata.NormalizedToWorld(ax, ay, mapInfo); okA {
		if wxB, wzB, okB := offlinedata.NormalizedToWorld(bx, by, mapInfo); okB {
			dWX = wxB - wxA
			dWZ = wzB - wzA
			distM = math.Hypot(dWX, dWZ)
			brgDeg = wrapDeg360(math.Atan2(dWX, dWZ) * 180.0 / math.Pi)
			return dWX, dWZ, distM, brgDeg
		}
	}
	dWX = (bx - ax) * mapW
	dWZ = (ay - by) * mapH
	distM = math.Hypot(dWX, dWZ)
	brgDeg = wrapDeg360(math.Atan2(dWX, dWZ) * 180.0 / math.Pi)
	return dWX, dWZ, distM, brgDeg
}

func autoBaseLabel(objects []map[string]any) (fullName, shortTag string) {
	if hasGroundBattleMarkers(objects) {
		return "轰炸目标·战区", "战区"
	}
	return "轰炸目标·敌方基地", "敌方基地"
}

func findAutoBombingBase(objects []map[string]any, mapInfo map[string]any, px, py, hdgDeg float64, hasHdg bool) (tx, ty float64, name string, ok bool) {
	mapW, mapH := 2000.0, 2000.0
	if b, hasB := ExtractMapBounds(mapInfo); hasB {
		mapW = b.Width()
		mapH = b.Height()
	}

	bestSectorDist := math.Inf(1)
	var sx, sy float64
	hasSector := false

	bestFwdDist := math.Inf(1)
	var fx, fy float64
	hasFwd := false

	bestAnyDist := math.Inf(1)
	var ax, ay float64
	hasAny := false

	for _, o := range objects {
		if o == nil {
			continue
		}
		tLow := strings.ToLower(strings.TrimSpace(stringVal(o["type"])))
		iLow := strings.ToLower(strings.TrimSpace(stringVal(o["icon"])))
		if tLow != "bombing_point" && !strings.Contains(iLow, "bombing") {
			continue
		}
		// Prefer hostile bombing points; skip clearly friendly blue points if colored
		if !isHostileColor(o) {
			r, _, b, hasCol := parseRGB(o)
			if hasCol && b > r+30 {
				continue
			}
		}
		ox, okX := toFloat(o["x"])
		oy, okY := toFloat(o["y"])
		if !okX || !okY {
			continue
		}
		_, _, distM, brg := worldDeltaAndBearing(px, py, ox, oy, mapInfo, mapW, mapH)
		if distM < bestAnyDist {
			bestAnyDist = distM
			ax, ay = ox, oy
			hasAny = true
		}
		if hasHdg {
			angDiff := math.Abs(signedAngleDiffDeg(brg, hdgDeg))
			if angDiff <= 45.0 && distM < bestSectorDist {
				bestSectorDist = distM
				sx, sy = ox, oy
				hasSector = true
			} else if angDiff <= 90.0 && distM < bestFwdDist {
				bestFwdDist = distM
				fx, fy = ox, oy
				hasFwd = true
			}
		}
	}

	fullName, _ := autoBaseLabel(objects)
	if hasSector {
		return sx, sy, fullName, true
	}
	if hasFwd {
		return fx, fy, fullName, true
	}
	if !hasHdg && hasAny {
		return ax, ay, fullName, true
	}
	return 0, 0, "", false
}

func stringVal(v any) string {
	s, _ := v.(string)
	return s
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

// ComputeBombingGuidance calculates real-time CCIP projection, drop range R_drop,
// target azimuth deviation, and release countdown T_release.
func ComputeBombingGuidance(in BombingEvalInput) *BombingGuidance {
	return evaluateBombingCore(nil, in, time.Time{})
}

// Evaluate computes bombing guidance with stateful smoothing, turn/AoS lead, and base-lock hysteresis.
func (bt *BombingTracker) Evaluate(in BombingEvalInput, now time.Time) *BombingGuidance {
	if bt == nil {
		return evaluateBombingCore(nil, in, now)
	}
	bt.mu.Lock()
	defer bt.mu.Unlock()
	return evaluateBombingCore(bt, in, now)
}

// RecordDrop snapshots the current RK4 time-of-flight and CCIP impact point when the player presses bomb release.
func (bt *BombingTracker) RecordDrop(in BombingEvalInput, key string, now time.Time) {
	if bt == nil || in.Telemetry == nil {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}
	bt.mu.Lock()
	defer bt.mu.Unlock()

	ccrpGuided := in.Config.Enabled
	evalIn := in
	evalIn.Config.Enabled = true
	g := evaluateBombingCore(bt, evalIn, now)
	if g == nil || !g.Valid || g.TimeOfFlightS <= 0.1 {
		return
	}
	if ccrpGuided && bt.dropLogger != nil && g.TargetSource != "none" {
		vehType, _ := in.Telemetry["vehicle_type"].(string)
		bomb := selectBombSpec(in.OfflineStore, vehType, in.Config.SelectedBombID, in.Config.BombByVehicle)
		cda0, _, _, _ := bombDragAreas(bomb)
		tasMps := 0.0
		if tasKmh, ok := toFloat(in.Telemetry["tas_kmh"]); ok && tasKmh > 20 {
			tasMps = tasKmh / 3.6
		} else if iasKmh, ok := toFloat(in.Telemetry["ias_kmh"]); ok && iasKmh > 20 {
			rho, _ := isaDensityAndSound(g.PlaneAltM)
			tasMps = (iasKmh / 3.6) * math.Sqrt(1.225/math.Max(0.2, rho))
		} else if spdKmh, ok := toFloat(in.Telemetry["speed_kmh"]); ok && spdKmh > 20 {
			tasMps = spdKmh / 3.6
		}
		vyMps, _ := toFloat(in.Telemetry["climb_mps"])
		groundSpdMps := math.Sqrt(math.Max(0.0, tasMps*tasMps-vyMps*vyMps))
		bt.dropLogger.Enqueue(BombDropLogEntry{
			TS:                  now.UTC().Format(time.RFC3339Nano),
			Vehicle:             vehType,
			BombID:              bomb.BombID,
			BombName:            g.BombName,
			Key:                 key,
			CdaM2:               math.Round(cda0*100000) / 100000,
			DragCx:              bomb.DragCx,
			GroundSpeedMps:      round1(groundSpdMps),
			TasMps:              round1(tasMps),
			AltMslM:             g.PlaneAltM,
			TargetElevM:         g.TargetElevM,
			ElevSource:          g.ElevSource,
			TargetSource:        g.TargetSource,
			PitchAngleDeg:       g.DiveAngleDeg,
			VyMps:               round1(vyMps),
			SmoothLongAccelMps2: g.SmoothLongAccelMps2,
			ReleaseLeadMs:       g.ReleaseLeadMs,
			ReleaseDelaySec:     g.ReleaseDelaySec,
			DropRangeM:          g.DropRangeM,
			ReleaseRangeM:       g.ReleaseRangeM,
			DistToTargetM:       g.DistToTargetM,
			DistToReleaseM:      g.DistToReleaseM,
			TimeToReleaseS:      g.TimeToReleaseS,
		})
	}
	fuze := in.Config.FuzeDelaySec
	if math.IsNaN(fuze) || math.IsInf(fuze, 0) || fuze < 0 {
		fuze = 0
	} else if fuze > 10.0 {
		fuze = 10.0
	}
	fuze = math.Round(fuze*10) / 10

	impX, impY := 0.5, 0.5
	if g.CCIPX != nil && g.CCIPY != nil {
		impX = *g.CCIPX
		impY = *g.CCIPY
	} else if g.TargetX != nil && g.TargetY != nil {
		impX = *g.TargetX
		impY = *g.TargetY
	}

	bt.nextDropID++
	relMs := now.UnixMilli()
	impMs := relMs + int64(math.Round(g.TimeOfFlightS*1000.0))
	detMs := impMs + int64(math.Round(fuze*1000.0))

	drop := ActiveBombDrop{
		ID:              bt.nextDropID,
		BombID:          g.BombID,
		BombName:        g.BombName,
		Key:             key,
		ReleasedAtMs:    relMs,
		ImpactAtMs:      impMs,
		DetonateAtMs:    detMs,
		TotalFlightS:    round1(g.TimeOfFlightS),
		FuzeDelayS:      fuze,
		RemainImpactS:   round1(g.TimeOfFlightS),
		RemainDetonateS: round1(g.TimeOfFlightS + fuze),
		ImpactX:         impX,
		ImpactY:         impY,
	}
	bt.activeDrops = append(bt.activeDrops, drop)
	if len(bt.activeDrops) > 12 {
		bt.activeDrops = bt.activeDrops[len(bt.activeDrops)-12:]
	}
}

// ActiveDropsSnapshot updates remaining countdowns and returns active bomb salvos for UI/minimap rendering.
func (bt *BombingTracker) ActiveDropsSnapshot(now time.Time) []ActiveBombDrop {
	if bt == nil {
		return nil
	}
	if now.IsZero() {
		now = time.Now()
	}
	nowMs := now.UnixMilli()

	bt.mu.Lock()
	defer bt.mu.Unlock()
	if len(bt.activeDrops) == 0 {
		return nil
	}

	kept := bt.activeDrops[:0]
	out := make([]ActiveBombDrop, 0, len(bt.activeDrops))
	for _, d := range bt.activeDrops {
		// Retain 1.5s after detonation for a brief flash on HUD/minimap, then prune.
		if nowMs > d.DetonateAtMs+1500 {
			continue
		}
		remImp := float64(d.ImpactAtMs-nowMs) / 1000.0
		if remImp < 0 {
			remImp = 0
		}
		remDet := float64(d.DetonateAtMs-nowMs) / 1000.0
		justDet := false
		if remDet <= 0 {
			remDet = 0
			justDet = true
		}
		d.RemainImpactS = round1(remImp)
		d.RemainDetonateS = round1(remDet)
		d.JustDetonated = justDet
		kept = append(kept, d)
		out = append(out, d)
	}
	bt.activeDrops = kept
	if len(out) == 0 {
		return nil
	}
	return out
}

func baseStillExistsNear(objects []map[string]any, lx, ly float64) (float64, float64, bool) {
	for _, o := range objects {
		if o == nil {
			continue
		}
		tLow := strings.ToLower(strings.TrimSpace(stringVal(o["type"])))
		iLow := strings.ToLower(strings.TrimSpace(stringVal(o["icon"])))
		if tLow != "bombing_point" && !strings.Contains(iLow, "bombing") {
			continue
		}
		ox, okX := toFloat(o["x"])
		oy, okY := toFloat(o["y"])
		if !okX || !okY {
			continue
		}
		if math.Hypot(ox-lx, oy-ly) < 0.015 {
			return ox, oy, true
		}
	}
	return 0, 0, false
}

func evaluateBombingCore(bt *BombingTracker, in BombingEvalInput, now time.Time) *BombingGuidance {
	if in.Telemetry == nil {
		return nil
	}
	if ResolveUAVKindFromTelemetry(in.Telemetry, nil, nil) != UAVKindNone {
		return nil
	}
	if bt != nil && in.MatchID != "" {
		if bt.lastMatchID != "" && bt.lastMatchID != in.MatchID {
			bt.resetMatchStateLocked()
		}
		bt.lastMatchID = in.MatchID
	}
	vehType, _ := in.Telemetry["vehicle_type"].(string)
	bomb := selectBombSpec(in.OfflineStore, vehType, in.Config.SelectedBombID, in.Config.BombByVehicle)
	bombName := bomb.NameZh
	if bombName == "" {
		bombName = bomb.NameEn
	}
	if bombName == "" {
		bombName = bomb.BombID
	}

	delaySec := 0.0
	if in.Config.ReleaseLeadMs == nil {
		delaySec = in.Config.ReleaseDelaySec
		if math.IsNaN(delaySec) || math.IsInf(delaySec, 0) {
			delaySec = 0.0
		} else if delaySec < -0.2 {
			delaySec = -0.2
		} else if delaySec > 1.0 {
			delaySec = 1.0
		}
		delaySec = math.Round(delaySec*100) / 100
	}

	out := &BombingGuidance{
		Enabled:         in.Config.Enabled,
		BombID:          bomb.BombID,
		BombName:        bombName,
		BombShortTag:    formatBombShortTag(bomb),
		BombMassKg:      round1(bomb.MassKg),
		BombDragLabel:   bombDragLabel(bomb),
		BombCategory:    bomb.Category,
		IsRetarded:      bomb.Category == "retarded" || (bomb.BrakeCxK != nil && *bomb.BrakeCxK >= 1.0),
		ReleaseDelaySec: delaySec,
		TargetSource:    "none",
		ElevSource:      "estimated",
	}

	altM, okAlt := toFloat(in.Telemetry["altitude_m"])
	if !okAlt {
		out.Reason = "no_altitude"
		return out
	}
	out.PlaneAltM = round1(altM)

	tasMps := 0.0
	if tasKmh, ok := toFloat(in.Telemetry["tas_kmh"]); ok && tasKmh > 20 {
		tasMps = tasKmh / 3.6
	} else if iasKmh, ok := toFloat(in.Telemetry["ias_kmh"]); ok && iasKmh > 20 {
		rho, _ := isaDensityAndSound(altM)
		tasMps = (iasKmh / 3.6) * math.Sqrt(1.225/math.Max(0.2, rho))
	} else if spdKmh, ok := toFloat(in.Telemetry["speed_kmh"]); ok && spdKmh > 20 {
		tasMps = spdKmh / 3.6
	}
	if tasMps < 20.0 {
		out.Reason = "low_speed"
		return out
	}

	rawClimbMps, _ := toFloat(in.Telemetry["climb_mps"])
	sinGamma := rawClimbMps / math.Max(20.0, tasMps)
	if sinGamma > 0.96 {
		sinGamma = 0.96
	} else if sinGamma < -0.96 {
		sinGamma = -0.96
	}
	rawGammaDeg := math.Asin(sinGamma) * 180.0 / math.Pi

	effClimbMps := rawClimbMps
	effGammaDeg := rawGammaDeg
	activePitchManeuver := false
	dt := 0.1
	if bt != nil {
		if now.IsZero() {
			now = time.Now()
		}
		if !bt.lastAt.IsZero() {
			dt = now.Sub(bt.lastAt).Seconds()
			if dt < 0.02 {
				dt = 0.02
			} else if dt > 1.0 {
				dt = 1.0
			}
		}
		bt.lastAt = now

		pitchDeg, hasPitch := toFloat(in.Telemetry["pitch_deg"])
		if hasPitch {
			if bt.hasPrevPitch && dt >= 0.02 {
				instPitchRate := (pitchDeg - bt.prevPitchDeg) / dt
				if instPitchRate > 90.0 {
					instPitchRate = 90.0
				} else if instPitchRate < -90.0 {
					instPitchRate = -90.0
				}
				alphaP := 1.0 - math.Exp(-dt/0.18)
				bt.smoothPitchRate += (instPitchRate - bt.smoothPitchRate) * alphaP
			}
			bt.prevPitchDeg = pitchDeg
			bt.hasPrevPitch = true
		}

		if bt.hasPrevRawVy && dt >= 0.02 {
			instRate := (rawClimbMps - bt.prevRawVy) / dt
			if instRate > 120.0 {
				instRate = 120.0
			} else if instRate < -120.0 {
				instRate = -120.0
			}
			if bt.hasPrevInstVyRate {
				nyqRate := 0.5 * (instRate + bt.prevInstVyRate)
				alphaR := 1.0 - math.Exp(-dt/0.24)
				bt.vyRate += (nyqRate - bt.vyRate) * alphaR
			}
			bt.prevInstVyRate = instRate
			bt.hasPrevInstVyRate = true
		}
		bt.prevRawVy = rawClimbMps
		bt.hasPrevRawVy = true

		// Steady-cruise exponential smoothing (tau=0.18s) suppresses ±1.5 m/s mouse micro-pitch jitter,
		// while agile tracking kicks in immediately during intentional dive/pull-up maneuvers.
		vyDiff := math.Abs(rawClimbMps - bt.smoothVy)
		activePitchManeuver = math.Abs(bt.vyRate) >= 1.5 || math.Abs(bt.smoothPitchRate) >= 2.0 || vyDiff >= 3.5
		out.ActivePitchManeuver = activePitchManeuver

		tauVy := 0.18
		if vyDiff >= 5.0 || math.Abs(bt.vyRate) >= 5.0 || math.Abs(bt.smoothPitchRate) >= 4.5 {
			tauVy = 0.07
		} else if activePitchManeuver {
			tauVy = 0.10
		}
		alpha := 1.0 - math.Exp(-dt/tauVy)
		if !bt.hasSmoothVy {
			bt.smoothVy = rawClimbMps
			bt.hasSmoothVy = true
		} else {
			bt.smoothVy += (rawClimbMps - bt.smoothVy) * alpha
		}
		vyLead := 0.0
		if math.Abs(bt.vyRate) >= 4.0 {
			vyLead = bt.vyRate * math.Min(0.12, dt*1.2)
			if vyLead > 18.0 {
				vyLead = 18.0
			} else if vyLead < -18.0 {
				vyLead = -18.0
			}
		}
		effClimbMps = bt.smoothVy + vyLead
		maxVy := tasMps * 0.92
		if effClimbMps > maxVy {
			effClimbMps = maxVy
		} else if effClimbMps < -maxVy {
			effClimbMps = -maxVy
		}

		sinEff := effClimbMps / math.Max(20.0, tasMps)
		if sinEff > 0.96 {
			sinEff = 0.96
		} else if sinEff < -0.96 {
			sinEff = -0.96
		}
		effGammaDeg = math.Asin(sinEff) * 180.0 / math.Pi
		bt.smoothGammaDeg = effGammaDeg
		bt.hasSmoothGamma = true
	}
	out.DiveAngleDeg = round1(effGammaDeg)

	px, py, baseHdgDeg, okPos, okHdg := resolvePlayerPosAndHeading(in.Telemetry, in.Objects)
	hasTerrain := in.OfflineStore != nil && in.OfflineStore.HasActiveTerrain()

	mapW, mapH := 2000.0, 2000.0
	curBounds, hasBounds := ExtractMapBounds(in.MapInfo)
	if hasBounds {
		mapW = curBounds.Width()
		mapH = curBounds.Height()
	}

	// Turn-rate estimation from smooth compass derivative + coordinated-turn bank physics (zero map_obj position diff),
	// plus short-window low-pass AoS filtering to suppress instructor micro-rudder jitter.
	psiDotDegS := 0.0
	effAoS := 0.0
	rollVal, hasRoll := toFloat(in.Telemetry["roll_deg"])
	if okHdg {
		var compassRate float64
		hasCompassRate := false
		if bt != nil {
			if bt.hasPrevCompass && dt >= 0.02 && dt <= 1.0 {
				instRate := signedAngleDiffDeg(baseHdgDeg, bt.prevCompassDeg) / dt
				if instRate > 60.0 {
					instRate = 60.0
				} else if instRate < -60.0 {
					instRate = -60.0
				}
				alphaC := 1.0 - math.Exp(-dt/0.30)
				bt.smoothCompassRate += (instRate - bt.smoothCompassRate) * alphaC
				compassRate = bt.smoothCompassRate
				hasCompassRate = true
			}
			bt.prevCompassDeg = baseHdgDeg
			bt.hasPrevCompass = true
		}

		var physPsiDot float64
		hasPhysRate := false
		if hasRoll && tasMps >= 40.0 {
			clampedRoll := rollVal
			if clampedRoll > 70.0 {
				clampedRoll = 70.0
			} else if clampedRoll < -70.0 {
				clampedRoll = -70.0
			}
			physPsiDot = (gravityMps2 * math.Tan(clampedRoll*math.Pi/180.0) / tasMps) * (180.0 / math.Pi)
			if physPsiDot > 35.0 {
				physPsiDot = 35.0
			} else if physPsiDot < -35.0 {
				physPsiDot = -35.0
			}
			hasPhysRate = true
		}

		switch {
		case hasCompassRate && hasPhysRate:
			psiDotDegS = 0.60*compassRate + 0.40*physPsiDot
		case hasCompassRate:
			psiDotDegS = compassRate
		case hasPhysRate:
			psiDotDegS = physPsiDot
		}
		if (!hasRoll || math.Abs(rollVal) < 2.0) && math.Abs(psiDotDegS) < 0.8 {
			psiDotDegS = 0.0
		}
		if bt != nil {
			bt.smoothPsiDot = psiDotDegS
		}

		if aosRaw, okAos := toFloat(in.Telemetry["aos_deg"]); okAos {
			if aosRaw > 15.0 {
				aosRaw = 15.0
			} else if aosRaw < -15.0 {
				aosRaw = -15.0
			}
			if bt != nil {
				if !bt.hasSmoothAoS || dt > 1.0 {
					bt.smoothAoS = aosRaw
					bt.hasSmoothAoS = true
				} else {
					alphaA := 1.0 - math.Exp(-dt/0.45)
					bt.smoothAoS += (aosRaw - bt.smoothAoS) * alphaA
				}
				effAoS = bt.smoothAoS
			} else {
				effAoS = aosRaw
			}
			if math.Abs(effAoS) < 0.25 {
				effAoS = 0.0
			}
		}

		trRound := round1(psiDotDegS)
		out.TurnRateDegS = &trRound
	}
	hdgDeg := baseHdgDeg

	// Strict target priority:
	// 1. Manual minimap target > 2. In-game marker (when enabled) > 3. Auto bombing base (with hysteresis)
	var targetX, targetY float64
	hasTarget := false
	if in.Config.ManualTargetX != nil && in.Config.ManualTargetY != nil {
		rawMX := *in.Config.ManualTargetX
		rawMY := *in.Config.ManualTargetY
		targetX, targetY = rawMX, rawMY
		if bt != nil && hasBounds {
			rawChanged := !bt.hasLastManualRaw ||
				math.Abs(rawMX-bt.lastManualRawX) > 1e-6 ||
				math.Abs(rawMY-bt.lastManualRawY) > 1e-6
			boundsChanged := bt.hasLastBounds &&
				(math.Abs(curBounds.MinX-bt.lastBounds.MinX) > 1.0 ||
					math.Abs(curBounds.MaxX-bt.lastBounds.MaxX) > 1.0 ||
					math.Abs(curBounds.MinY-bt.lastBounds.MinY) > 1.0 ||
					math.Abs(curBounds.MaxY-bt.lastBounds.MaxY) > 1.0)
			if rawChanged || !bt.hasManualWorld {
				if wx, wz, okW := offlinedata.NormalizedToWorld(rawMX, rawMY, in.MapInfo); okW {
					bt.manualWorldX = wx
					bt.manualWorldZ = wz
					bt.hasManualWorld = true
				}
				bt.lastManualRawX = rawMX
				bt.lastManualRawY = rawMY
				bt.hasLastManualRaw = true
				bt.lastBounds = curBounds
				bt.hasLastBounds = true
			} else if boundsChanged && bt.hasManualWorld {
				if rx, ry, okN := offlinedata.WorldToNormalized(bt.manualWorldX, bt.manualWorldZ, in.MapInfo); okN {
					targetX, targetY = rx, ry
				}
				bt.lastBounds = curBounds
				bt.hasLastBounds = true
			}
		}
		hasTarget = true
		out.TargetSource = "manual"
		out.TargetSourceTag = "手动标点"
		out.TargetName = "轰炸目标·手动标点"
		if bt != nil {
			bt.hasLockedBase = false
			bt.baseLockEngaged = false
		}
	} else {
		if bt != nil {
			bt.hasManualWorld = false
			bt.hasLastManualRaw = false
		}
		if in.Config.FollowInGameMarker {
			if mx, my, mName, okM := findInGameBombingMarker(in.Objects); okM {
				targetX, targetY = mx, my
				hasTarget = true
				out.TargetSource = "ingame_marker"
				out.TargetSourceTag = "游戏标点"
				out.TargetName = mName
				if bt != nil {
					bt.hasLockedBase = false
					bt.baseLockEngaged = false
				}
			}
		}
	}

	if !hasTarget && okPos {
		usedHysteresis := false
		baseFullName, baseShortTag := autoBaseLabel(in.Objects)
		if bt != nil && bt.hasLockedBase && bt.baseLockEngaged {
			if lx, ly, exists := baseStillExistsNear(in.Objects, bt.lockedBaseX, bt.lockedBaseY); exists {
				_, _, _, brgLocked := worldDeltaAndBearing(px, py, lx, ly, in.MapInfo, mapW, mapH)
				if !okHdg || math.Abs(signedAngleDiffDeg(brgLocked, hdgDeg)) <= 15.0 {
					targetX, targetY = lx, ly
					hasTarget = true
					out.TargetSource = "auto_base"
					out.TargetSourceTag = baseShortTag
					out.TargetName = baseFullName
					usedHysteresis = true
				} else {
					bt.baseLockEngaged = false
				}
			} else {
				bt.hasLockedBase = false
				bt.baseLockEngaged = false
			}
		}
		if !usedHysteresis {
			if bx, by, bName, okB := findAutoBombingBase(in.Objects, in.MapInfo, px, py, hdgDeg, okHdg); okB {
				targetX, targetY = bx, by
				hasTarget = true
				out.TargetSource = "auto_base"
				out.TargetSourceTag = baseShortTag
				out.TargetName = bName
				if bt != nil {
					bt.lockedBaseX = bx
					bt.lockedBaseY = by
					bt.hasLockedBase = true
				}
			}
		}
	}

	targetElevM := 0.0
	if hasTarget {
		txCopy, tyCopy := targetX, targetY
		out.TargetX = &txCopy
		out.TargetY = &tyCopy
		if hasTerrain && in.MapInfo != nil {
			if wx, wz, okW := offlinedata.NormalizedToWorld(targetX, targetY, in.MapInfo); okW {
				if elev, okE := in.OfflineStore.QueryElevation(wx, wz); okE {
					targetElevM = elev
					out.ElevSource = "terrain_3c"
				}
			}
		}
	} else if okPos && okHdg && hasTerrain && in.MapInfo != nil {
		pre := SolveBombTrajectory(BombSolveInput{
			Bomb:        bomb,
			PlaneAltM:   altM,
			TargetElevM: 0,
			TasMps:      tasMps,
			ClimbMps:    effClimbMps,
		})
		if pre.Valid {
			if wx0, wz0, okW := offlinedata.NormalizedToWorld(px, py, in.MapInfo); okW {
				rad := hdgDeg * math.Pi / 180.0
				wxImp := wx0 + math.Sin(rad)*pre.DropRangeM
				wzImp := wz0 + math.Cos(rad)*pre.DropRangeM
				if elev, okE := in.OfflineStore.QueryElevation(wxImp, wzImp); okE {
					targetElevM = elev
					out.ElevSource = "terrain_3c"
				}
			}
		}
	}
	out.TargetElevM = round1(targetElevM)

	res := SolveBombTrajectory(BombSolveInput{
		Bomb:        bomb,
		PlaneAltM:   altM,
		TargetElevM: targetElevM,
		TasMps:      tasMps,
		ClimbMps:    effClimbMps,
	})
	if !res.Valid {
		out.Reason = "below_target_elev"
		return out
	}

	out.Valid = true
	out.DropRangeM = res.DropRangeM
	out.ReleaseRangeM = res.DropRangeM
	out.TimeOfFlightS = res.TimeOfFlightS
	out.ImpactSpeedMps = res.ImpactSpeedMps

	leadMs := int(math.Round(bombSystemLatencySec * 1000.0))
	if in.Config.ReleaseLeadMs != nil {
		leadMs = *in.Config.ReleaseLeadMs
		if leadMs < 0 {
			leadMs = 0
		} else if leadMs > 800 {
			leadMs = 800
		}
		leadMs = int(math.Round(float64(leadMs)/10.0)) * 10
	}
	leadSec := float64(leadMs) / 1000.0
	out.SystemLatencyMs = leadMs
	out.ReleaseLeadMs = leadMs

	horizMps := math.Sqrt(math.Max(1.0, tasMps*tasMps-effClimbMps*effClimbMps))
	aLong := 0.0
	aTas := 0.0
	aVy := 0.0
	if bt != nil {
		if bt.hasPrevHorizMps && dt >= 0.02 && dt <= 1.0 {
			instAcc := (horizMps - bt.prevHorizMps) / dt
			if instAcc > 25.0 {
				instAcc = 25.0
			} else if instAcc < -25.0 {
				instAcc = -25.0
			}
			alphaAcc := 1.0 - math.Exp(-dt/0.35)
			bt.smoothLongAccel += (instAcc - bt.smoothLongAccel) * alphaAcc
		}
		bt.prevHorizMps = horizMps
		bt.hasPrevHorizMps = true

		if bt.hasPrevTasMps && dt >= 0.02 && dt <= 1.0 {
			instTasAcc := (tasMps - bt.prevTasMps) / dt
			if instTasAcc > 25.0 {
				instTasAcc = 25.0
			} else if instTasAcc < -25.0 {
				instTasAcc = -25.0
			}
			alphaTas := 1.0 - math.Exp(-dt/0.35)
			bt.smoothTasAccel += (instTasAcc - bt.smoothTasAccel) * alphaTas
		}
		bt.prevTasMps = tasMps
		bt.hasPrevTasMps = true

		aLong = bt.smoothLongAccel
		if aLong > 12.0 {
			aLong = 12.0
		} else if aLong < -12.0 {
			aLong = -12.0
		}
		if math.Abs(aLong) < 0.15 {
			aLong = 0
		}

		aTas = bt.smoothTasAccel
		if aTas > 12.0 {
			aTas = 12.0
		} else if aTas < -12.0 {
			aTas = -12.0
		}
		if math.Abs(aTas) < 0.15 {
			aTas = 0
		}

		aVy = bt.vyRate
		if aVy > 15.0 {
			aVy = 15.0
		} else if aVy < -15.0 {
			aVy = -15.0
		}
		if math.Abs(aVy) < 0.80 {
			aVy = 0
		}
	}
	out.SmoothLongAccelMps2 = round2(aLong)

	altAtLead := altM + effClimbMps*leadSec + 0.5*aVy*leadSec*leadSec
	if altAtLead <= targetElevM+5.0 {
		altAtLead = altM
	}
	tasAtLead := math.Max(20.0, tasMps+aTas*leadSec)
	vyAtLead := effClimbMps + aVy*leadSec
	maxVyLead := tasAtLead * 0.92
	if vyAtLead > maxVyLead {
		vyAtLead = maxVyLead
	} else if vyAtLead < -maxVyLead {
		vyAtLead = -maxVyLead
	}
	resLead := SolveBombTrajectory(BombSolveInput{
		Bomb:        bomb,
		PlaneAltM:   altAtLead,
		TargetElevM: targetElevM,
		TasMps:      tasAtLead,
		ClimbMps:    vyAtLead,
	})
	if !resLead.Valid {
		resLead = res
	}

	if bt != nil {
		if bt.hasLastDropR && dt >= 0.02 {
			instDr := (resLead.DropRangeM - bt.lastDropRangeM) / dt
			if instDr > 300.0 {
				instDr = 300.0
			} else if instDr < -300.0 {
				instDr = -300.0
			}
			if bt.hasPrevInstDropR {
				nyqDr := 0.5 * (instDr + bt.prevInstDropRate)
				alphaDr := 1.0 - math.Exp(-dt/0.28)
				bt.dropRangeRate += (nyqDr - bt.dropRangeRate) * alphaDr
			}
			bt.prevInstDropRate = instDr
			bt.hasPrevInstDropR = true
		}
		bt.lastDropRangeM = resLead.DropRangeM
		bt.hasLastDropR = true
	}

	// Project real-time CCIP impact point onto minimap normalized coordinates (updated below if two-stage fused)
	ccipRangeM := resLead.DropRangeM + math.Max(0.0, horizMps*leadSec+0.5*aLong*leadSec*leadSec)
	projectCCIP := func(projHdgDeg float64) {
		if okPos && okHdg && in.MapInfo != nil {
			if wx0, wz0, okW := offlinedata.NormalizedToWorld(px, py, in.MapInfo); okW {
				rad := projHdgDeg * math.Pi / 180.0
				wxImp := wx0 + math.Sin(rad)*ccipRangeM
				wzImp := wz0 + math.Cos(rad)*ccipRangeM
				if nx, ny, okN := offlinedata.WorldToNormalized(wxImp, wzImp, in.MapInfo); okN {
					out.CCIPX = &nx
					out.CCIPY = &ny
				}
			}
		}
	}
	projectCCIP(hdgDeg)

	if hasTarget && okPos && in.MapInfo != nil {
		dWX, dWZ, distM, brg := worldDeltaAndBearing(px, py, targetX, targetY, in.MapInfo, mapW, mapH)
		dRound := round1(distM)
		bRound := round1(brg)
		out.DistToTargetM = &dRound
		out.BearingDeg = &bRound

		effRangeForZoom := res.DropRangeM
		if okHdg {
			noseErrRaw := signedAngleDiffDeg(brg, baseHdgDeg)
			cosErr := math.Cos(noseErrRaw * math.Pi / 180.0)
			closingMps := horizMps * cosErr
			aClosing := aLong * cosErr
			deltaSLead := math.Max(0.0, closingMps*leadSec+0.5*aClosing*leadSec*leadSec)
			distAfterLead := distM - deltaSLead
			horizAtLead := math.Sqrt(math.Max(1.0, tasAtLead*tasAtLead-vyAtLead*vyAtLead))
			closingAtLead := horizAtLead * cosErr
			out.TargetAligned = closingMps > 15.0 && math.Abs(noseErrRaw) <= 60.0

			var tRel float64
			hasRelTime := false
			if closingMps > 15.0 && math.Abs(noseErrRaw) < 85.0 {
				ca := SolveConstantAngleRelease(bomb, altAtLead, targetElevM, tasAtLead, vyAtLead, distAfterLead, closingAtLead, delaySec)
				estApproachSec := (distAfterLead - resLead.DropRangeM) / math.Max(15.0, closingAtLead)
				inFinalAttackWindow := math.Abs(noseErrRaw) <= 15.0 && ((distM-res.DropRangeM) <= 2500.0 || estApproachSec <= 12.0)
				safeGroundTau := 999.0
				if effClimbMps < -1.0 {
					safeGroundTau = (altM - (targetElevM + 20.0)) / (-effClimbMps)
				}
				nearGroundRisk := safeGroundTau <= 4.5 || (altM-targetElevM) <= 450.0
				if ca.DiveTooSteep && inFinalAttackWindow && nearGroundRisk {
					out.DiveTooSteep = true
					out.Reason = "dive_too_steep"
					out.ReleaseBlockedReason = "dive_too_steep"
				} else {
					if ca.Valid {
						out.ReleaseRangeM = round1(ca.ReleaseRangeM + deltaSLead)
						effRangeForZoom = out.ReleaseRangeM
						tRel = round2(ca.TauStarS)
						hasRelTime = true
					} else {
						// Far-range descent or off-axis cruise: keep normal approach ETA without false DiveTooSteep
						out.ReleaseRangeM = round1(resLead.DropRangeM + deltaSLead + closingAtLead*delaySec)
						effRangeForZoom = out.ReleaseRangeM
						tRel = round2(estApproachSec - delaySec)
						hasRelTime = true
					}

					// Native CCRP real-time sweep trigger in final 4.5s
					if hasRelTime && math.Abs(noseErrRaw) <= 20.0 && tRel <= 4.5 {
						alongTrackM := distM * cosErr
						sweepRemainM := (alongTrackM - deltaSLead) - resLead.DropRangeM
						drDt := 0.0
						if bt != nil && activePitchManeuver {
							drDt = bt.dropRangeRate
						} else if math.Abs(effClimbMps) >= 5.0 {
							const altProbeDt = 0.5
							solNext := SolveBombTrajectory(BombSolveInput{
								Bomb:        bomb,
								PlaneAltM:   altAtLead + effClimbMps*altProbeDt,
								TargetElevM: targetElevM,
								TasMps:      tasAtLead,
								ClimbMps:    vyAtLead,
							})
							if solNext.Valid {
								drDt = (solNext.DropRangeM - resLead.DropRangeM) / altProbeDt
							}
						}
						maxDr := closingAtLead * 0.65
						if drDt > maxDr {
							drDt = maxDr
						} else if drDt < -maxDr {
							drDt = -maxDr
						}
						// sweepRemainM = (alongTrackM - deltaSLead) - DropRangeM(lead) => d(sweepRemainM)/dt = -(closingAtLead + drDt)
						sweepSpeedMps := math.Max(15.0, closingAtLead+drDt)
						tSweep := sweepRemainM/sweepSpeedMps - delaySec
						out.SweepMode = true
						srRound := round1(sweepRemainM)
						out.SweepRemainM = &srRound
						tRel = round2(tSweep)
						if !ca.Valid {
							out.ReleaseRangeM = round1(resLead.DropRangeM + deltaSLead + closingAtLead*delaySec)
							effRangeForZoom = out.ReleaseRangeM
						}
					}

					if hasRelTime {
						out.TimeToReleaseS = &tRel
						dRel := round1(distM - out.ReleaseRangeM)
						out.DistToReleaseM = &dRel
					}
				}
			}

			// Two-stage lateral fusion:
			// T_release > 6s: 100% pure nose heading (zero AoS/lead drift)
			// 6s -> 2s: smoothstep blend into filtered AoS + fixed short-horizon turn lead (clamped ±2.0°)
			wFinal := 0.0
			if hasRelTime {
				if tRel <= 2.0 {
					wFinal = 1.0
				} else if tRel < 6.0 {
					u := (6.0 - tRel) / 4.0
					wFinal = u * u * (3.0 - 2.0*u)
				}
			}
			shortLeadSec := delaySec + bombSystemLatencySec
			if shortLeadSec < 0.15 {
				shortLeadSec = 0.15
			} else if shortLeadSec > 0.25 {
				shortLeadSec = 0.25
			}
			turnLeadDeg := psiDotDegS * shortLeadSec
			if turnLeadDeg > 2.0 {
				turnLeadDeg = 2.0
			} else if turnLeadDeg < -2.0 {
				turnLeadDeg = -2.0
			}
			aosCorrDeg := effAoS * 0.85
			if aosCorrDeg > 4.0 {
				aosCorrDeg = 4.0
			} else if aosCorrDeg < -4.0 {
				aosCorrDeg = -4.0
			}
			fusedHdgDeg := wrapDeg360(baseHdgDeg + wFinal*(aosCorrDeg+turnLeadDeg))
			ptRound := round1(fusedHdgDeg)
			out.PredictedTrackDeg = &ptRound
			projectCCIP(fusedHdgDeg)

			rawErrDeg := signedAngleDiffDeg(brg, fusedHdgDeg)
			if bt != nil {
				if !bt.hasLastTarget || math.Hypot(targetX-bt.lastTargetX, targetY-bt.lastTargetY) > 0.005 {
					bt.cdiFilter.Reset()
				}
				bt.lastTargetX = targetX
				bt.lastTargetY = targetY
				bt.hasLastTarget = true
			}
			filteredErr := rawErrDeg
			if bt != nil {
				filteredErr = bt.cdiFilter.Filter(rawErrDeg, dt)
			}
			// ±0.15° zero-point micro-deadband
			if math.Abs(filteredErr) <= 0.15 {
				filteredErr = 0.0
			}
			errDeg := round1(filteredErr)
			out.HeadingErrorDeg = &errDeg

			// Geometrically consistent lateral offset derived from the exact displayed angle
			absErrRad := math.Abs(filteredErr) * math.Pi / 180.0
			latErrM := distM
			if math.Abs(filteredErr) < 90.0 {
				latErrM = distM * math.Sin(absErrRad)
			}
			latRound := round1(latErrM)
			out.LateralErrM = &latRound

			if hasRelTime && tRel > 6.0 {
				// Far-range alignment: pure angular zone decoupled from target distance
				absErrDeg := math.Abs(filteredErr)
				switch {
				case absErrDeg <= 1.5:
					out.LateralZone = "green"
				case absErrDeg <= 4.5:
					out.LateralZone = "yellow"
				default:
					out.LateralZone = "red"
				}
			} else {
				switch {
				case latErrM <= 45.0:
					out.LateralZone = "green"
				case latErrM <= 100.0:
					out.LateralZone = "yellow"
				default:
					out.LateralZone = "red"
				}
			}

			if hasRelTime && !out.DiveTooSteep {
				// Engage base lock hysteresis within 10-12s & <8 deg
				if bt != nil && out.TargetSource == "auto_base" && tRel >= -1.0 && tRel <= 12.0 && math.Abs(filteredErr) < 8.0 {
					bt.baseLockEngaged = true
				}

				// Bombing overspeed gating: strictly silent in cruise; active only when locked + aligned (<15 deg) + within T_release <= 12s
				if out.Enabled && math.Abs(filteredErr) < 15.0 && tRel >= -1.0 && tRel <= 12.0 {
					machVal, hasMach := toFloat(in.Telemetry["mach"])
					iasKmh, hasIas := toFloat(in.Telemetry["ias_kmh"])
					if (hasMach && machVal >= 0.98) || (hasIas && iasKmh >= 1120.0) {
						out.BombOverspeed = true
						out.BombOverspeedHint = "超速/开减速板"
					}
				}

				// Attitude instability & final 2s roll-level cue
				if tRel >= -1.0 && tRel <= 6.0 {
					rollAbs := 0.0
					if hasRoll {
						rollAbs = math.Abs(rollVal)
					}
					gDev := 0.0
					if g, ok := toFloat(in.Telemetry["g_load"]); ok {
						gDev = math.Abs(g - 1.0)
					}
					if rollAbs > 18.0 || gDev > 0.65 || math.Abs(rawGammaDeg-effGammaDeg) > 3.5 {
						out.AttitudeUnstable = true
						out.AttitudeHint = "稳住姿态"
					}
					if tRel <= 2.0 && (rollAbs > 10.0 || math.Abs(psiDotDegS) > 3.5) {
						if hasRoll && rollVal > 10.0 {
							out.RollLevelCue = "左压改平"
						} else if hasRoll && rollVal < -10.0 {
							out.RollLevelCue = "右压改平"
						} else {
							out.RollLevelCue = "改平"
						}
					}
				}

				inTimeOrDist := math.Abs(tRel) <= 0.22 || math.Abs(distM-out.ReleaseRangeM) <= 30.0
				if inTimeOrDist {
					if out.LateralZone == "red" {
						out.InReleaseWindow = false
						out.ReleaseBlockedReason = "lateral_off"
					} else if math.Abs(filteredErr) <= 12.0 {
						out.InReleaseWindow = true
					}
				}
			}

			if out.DistToReleaseM == nil {
				dRel := round1(distM - out.ReleaseRangeM)
				out.DistToReleaseM = &dRel
			}
			if out.TargetAligned && distM > 1.0 && out.ReleaseRangeM > 0 && distM >= out.ReleaseRangeM*0.85 {
				if tgtWX, tgtWZ, okW := offlinedata.NormalizedToWorld(targetX, targetY, in.MapInfo); okW {
					ux := -dWX / distM
					uz := -dWZ / distM
					relWX := tgtWX + ux*out.ReleaseRangeM
					relWZ := tgtWZ + uz*out.ReleaseRangeM
					if rx, ry, okN := offlinedata.WorldToNormalized(relWX, relWZ, in.MapInfo); okN {
						out.ReleaseX = &rx
						out.ReleaseY = &ry
					}
				}
			}
		} else {
			dRel := round1(distM - out.ReleaseRangeM)
			out.DistToReleaseM = &dRel
		}

		refR := math.Max(effRangeForZoom, math.Max(res.DropRangeM, 800.0))
		scaleDeg := math.Atan2(120.0, refR) * 180.0 / math.Pi
		if scaleDeg < 1.5 {
			scaleDeg = 1.5
		} else if scaleDeg > 5.0 {
			scaleDeg = 5.0
		}
		out.AutoZoomScaleDeg = round1(scaleDeg)
	}

	return out
}
