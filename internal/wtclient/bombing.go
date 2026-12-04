package wtclient

import (
	"math"
	"strings"
	"time"

	"wt-tactical-map/internal/offlinedata"
)

const (
	gravityMps2     = 9.80665
	gasConstantAir  = 287.05287
	isaTempSeaLevel = 288.15
	isaPresSeaLevel = 101325.0
	isaLapseRate    = 0.0065
	isaTemp11k      = isaTempSeaLevel - isaLapseRate*11000.0
	isaPres11k      = 22632.06
	bombRK4Dt       = 0.05
	bombRK4MaxTime  = 180.0
)

// BombingConfig controls server-side bombing guidance evaluation.
type BombingConfig struct {
	Enabled            bool
	SelectedBombID     string
	ManualTargetX      *float64
	ManualTargetY      *float64
	ShowCasCorridors   bool
	ReleaseDelaySec    float64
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
	TargetName           string   `json:"target_name,omitempty"`
	TargetX              *float64 `json:"target_x,omitempty"`
	TargetY              *float64 `json:"target_y,omitempty"`
	CCIPX                *float64 `json:"ccip_x,omitempty"`
	CCIPY                *float64 `json:"ccip_y,omitempty"`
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
	Reason               string   `json:"reason,omitempty"`
}

// BombingTracker maintains stateful smoothing and base-lock hysteresis across frames.
type BombingTracker struct {
	lastMatchID     string
	lastAt          time.Time
	smoothVy        float64
	hasSmoothVy     bool
	smoothGammaDeg  float64
	hasSmoothGamma  bool
	lockedBaseX     float64
	lockedBaseY     float64
	hasLockedBase   bool
	baseLockEngaged bool
}

func NewBombingTracker() *BombingTracker {
	return &BombingTracker{}
}

func (bt *BombingTracker) Reset() {
	bt.lastMatchID = ""
	bt.lastAt = time.Time{}
	bt.smoothVy = 0
	bt.hasSmoothVy = false
	bt.smoothGammaDeg = 0
	bt.hasSmoothGamma = false
	bt.lockedBaseX = 0
	bt.lockedBaseY = 0
	bt.hasLockedBase = false
	bt.baseLockEngaged = false
}

// BombingEvalInput aggregates live telemetry, map context, and user config.
type BombingEvalInput struct {
	OfflineStore *offlinedata.Store
	Config       BombingConfig
	Telemetry    map[string]any
	MapInfo      map[string]any
	Objects      []map[string]any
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
		return 1.0 + ((mach-0.85)/0.20)*0.35
	}
	return 1.25
}

func bombDragAreas(spec offlinedata.BombSpec) (cda0, cdaBrake, tOpen0, tOpen1 float64) {
	cal := spec.CaliberM
	if cal < 0.05 {
		cal = 0.25
	}
	area := math.Pi * (cal * 0.5) * (cal * 0.5)

	dcx := spec.DragCx
	if dcx <= 0 {
		dcx = 0.015
	}
	if spec.CxK != nil && *spec.CxK > 0 {
		cda0 = math.Max(dcx, 0.24*(*spec.CxK)*area)
	} else {
		cda0 = math.Max(dcx, 0.12*area)
	}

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
		cdaBrake = cda0 * 4.5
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

func selectBombSpec(store *offlinedata.Store, vehType, preferredID string) offlinedata.BombSpec {
	if store != nil {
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
	playerObj, onMap, x, y := findPlayerObj(objects)
	if onMap {
		px, py, okPos = x, y, true
	}
	// Prefer high-precision floating-point ground track vector (dx, dy) from map_obj.json
	if playerObj != nil {
		if dx, okX := toFloat(playerObj["dx"]); okX {
			if dy, okY := toFloat(playerObj["dy"]); okY && math.Hypot(dx, dy) > 1e-4 {
				hdgDeg = wrapDeg360(math.Atan2(dy, dx)*180.0/math.Pi + 90.0)
				okHdg = true
			}
		}
	}
	if !okHdg && tel != nil {
		if h, ok := toFloat(tel["heading_deg"]); ok && !math.IsNaN(h) && !math.IsInf(h, 0) {
			hdgDeg = wrapDeg360(h)
			okHdg = true
		}
	}
	return px, py, hdgDeg, okPos, okHdg
}

func findInGameBombingMarker(objects []map[string]any) (tx, ty float64, name string, ok bool) {
	bestRank := -1
	for _, o := range objects {
		if o == nil {
			continue
		}
		role, _ := o["role"].(string)
		if role != "ping" {
			continue
		}
		ox, okX := toFloat(o["x"])
		oy, okY := toFloat(o["y"])
		if !okX || !okY {
			continue
		}
		pk := strings.ToLower(strings.TrimSpace(stringVal(o["ping_kind"])))
		rank := 1
		lbl := "游戏内指示标"
		switch {
		case pk == "bomb_target":
			rank = 4
			lbl = "轰炸指示标"
		case isHostileColor(o):
			rank = 3
			lbl = "游戏内指示标"
		case pk == "squad":
			rank = 2
			lbl = "小队标点"
		}
		if rank >= bestRank {
			bestRank = rank
			tx, ty = ox, oy
			name = lbl
			ok = true
		}
	}
	return tx, ty, name, ok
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

func findAutoBombingBase(objects []map[string]any, mapInfo map[string]any, px, py, hdgDeg float64, hasHdg bool) (tx, ty float64, name string, ok bool) {
	mapW, mapH := 2000.0, 2000.0
	if b, hasB := ExtractMapBounds(mapInfo); hasB {
		mapW = b.Width()
		mapH = b.Height()
	}

	bestSectorDist := math.Inf(1)
	var sx, sy float64
	hasSector := false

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
		dxM := (ox - px) * mapW
		dyM := (oy - py) * mapH
		distM := math.Hypot(dxM, dyM)
		if distM < bestAnyDist {
			bestAnyDist = distM
			ax, ay = ox, oy
			hasAny = true
		}
		if hasHdg {
			brg := wrapDeg360(math.Atan2(dyM, dxM)*180.0/math.Pi + 90.0)
			if math.Abs(signedAngleDiffDeg(brg, hdgDeg)) <= 45.0 && distM < bestSectorDist {
				bestSectorDist = distM
				sx, sy = ox, oy
				hasSector = true
			}
		}
	}

	if hasSector {
		return sx, sy, "敌方战区", true
	}
	if hasAny {
		return ax, ay, "敌方战区", true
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

// ComputeBombingGuidance calculates real-time CCIP projection, drop range R_drop,
// target azimuth deviation, and release countdown T_release.
func ComputeBombingGuidance(in BombingEvalInput) *BombingGuidance {
	return evaluateBombingCore(nil, in, time.Time{})
}

// Evaluate computes bombing guidance with stateful smoothing and base-lock hysteresis.
func (bt *BombingTracker) Evaluate(in BombingEvalInput, now time.Time) *BombingGuidance {
	return evaluateBombingCore(bt, in, now)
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
	vehType, _ := in.Telemetry["vehicle_type"].(string)
	bomb := selectBombSpec(in.OfflineStore, vehType, in.Config.SelectedBombID)
	bombName := bomb.NameZh
	if bombName == "" {
		bombName = bomb.NameEn
	}
	if bombName == "" {
		bombName = bomb.BombID
	}

	delaySec := in.Config.ReleaseDelaySec
	if math.IsNaN(delaySec) || math.IsInf(delaySec, 0) || delaySec < 0 {
		delaySec = 0
	} else if delaySec > 1.0 {
		delaySec = 1.0
	}
	delaySec = math.Round(delaySec*100) / 100

	out := &BombingGuidance{
		Enabled:         in.Config.Enabled,
		BombID:          bomb.BombID,
		BombName:        bombName,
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
	if bt != nil {
		if now.IsZero() {
			now = time.Now()
		}
		dt := 0.1
		if !bt.lastAt.IsZero() {
			dt = now.Sub(bt.lastAt).Seconds()
			if dt < 0.02 {
				dt = 0.02
			} else if dt > 1.0 {
				dt = 1.0
			}
		}
		bt.lastAt = now
		alpha := 1.0 - math.Exp(-dt*3.5)
		if !bt.hasSmoothVy {
			bt.smoothVy = rawClimbMps
			bt.hasSmoothVy = true
		} else {
			bt.smoothVy += (rawClimbMps - bt.smoothVy) * alpha
		}
		if !bt.hasSmoothGamma {
			bt.smoothGammaDeg = rawGammaDeg
			bt.hasSmoothGamma = true
		} else {
			bt.smoothGammaDeg += (rawGammaDeg - bt.smoothGammaDeg) * alpha
		}
		effClimbMps = bt.smoothVy
		effGammaDeg = bt.smoothGammaDeg
	}
	out.DiveAngleDeg = round1(effGammaDeg)

	px, py, hdgDeg, okPos, okHdg := resolvePlayerPosAndHeading(in.Telemetry, in.Objects)
	hasTerrain := in.OfflineStore != nil && in.OfflineStore.HasActiveTerrain()

	mapW, mapH := 2000.0, 2000.0
	if b, hasB := ExtractMapBounds(in.MapInfo); hasB {
		mapW = b.Width()
		mapH = b.Height()
	}

	// Strict target priority:
	// 1. Manual minimap target > 2. In-game marker (when enabled) > 3. Auto bombing base (with hysteresis)
	var targetX, targetY float64
	hasTarget := false
	if in.Config.ManualTargetX != nil && in.Config.ManualTargetY != nil {
		targetX = *in.Config.ManualTargetX
		targetY = *in.Config.ManualTargetY
		hasTarget = true
		out.TargetSource = "manual"
		out.TargetName = "手动目标"
		if bt != nil {
			bt.hasLockedBase = false
			bt.baseLockEngaged = false
		}
	} else if in.Config.FollowInGameMarker {
		if mx, my, mName, okM := findInGameBombingMarker(in.Objects); okM {
			targetX, targetY = mx, my
			hasTarget = true
			out.TargetSource = "ingame_marker"
			out.TargetName = mName
			if bt != nil {
				bt.hasLockedBase = false
				bt.baseLockEngaged = false
			}
		}
	}

	if !hasTarget && okPos {
		usedHysteresis := false
		if bt != nil && bt.hasLockedBase && bt.baseLockEngaged {
			if lx, ly, exists := baseStillExistsNear(in.Objects, bt.lockedBaseX, bt.lockedBaseY); exists {
				brgLocked := wrapDeg360(math.Atan2((ly-py)*mapH, (lx-px)*mapW)*180.0/math.Pi + 90.0)
				if !okHdg || math.Abs(signedAngleDiffDeg(brgLocked, hdgDeg)) <= 15.0 {
					targetX, targetY = lx, ly
					hasTarget = true
					out.TargetSource = "auto_base"
					out.TargetName = "敌方战区"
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

	// Project real-time CCIP impact point onto minimap normalized coordinates
	if okPos && okHdg && in.MapInfo != nil {
		if wx0, wz0, okW := offlinedata.NormalizedToWorld(px, py, in.MapInfo); okW {
			rad := hdgDeg * math.Pi / 180.0
			wxImp := wx0 + math.Sin(rad)*res.DropRangeM
			wzImp := wz0 + math.Cos(rad)*res.DropRangeM
			if nx, ny, okN := offlinedata.WorldToNormalized(wxImp, wzImp, in.MapInfo); okN {
				out.CCIPX = &nx
				out.CCIPY = &ny
			}
		}
	}

	if hasTarget && okPos && in.MapInfo != nil {
		dxM := (targetX - px) * mapW
		dyM := (targetY - py) * mapH
		distM := math.Hypot(dxM, dyM)
		brg := wrapDeg360(math.Atan2(dyM, dxM)*180.0/math.Pi + 90.0)
		dRound := round1(distM)
		bRound := round1(brg)
		out.DistToTargetM = &dRound
		out.BearingDeg = &bRound

		effRangeForZoom := res.DropRangeM
		if okHdg {
			errDegRaw := signedAngleDiffDeg(brg, hdgDeg)
			errDeg := round1(errDegRaw)
			out.HeadingErrorDeg = &errDeg

			absErrRad := math.Abs(errDegRaw) * math.Pi / 180.0
			latErrM := distM
			if math.Abs(errDegRaw) < 90.0 {
				latErrM = distM * math.Sin(absErrRad)
			}
			latRound := round1(latErrM)
			out.LateralErrM = &latRound
			switch {
			case latErrM <= 45.0:
				out.LateralZone = "green"
			case latErrM <= 100.0:
				out.LateralZone = "yellow"
			default:
				out.LateralZone = "red"
			}

			horizMps := math.Sqrt(math.Max(1.0, tasMps*tasMps-effClimbMps*effClimbMps))
			closingMps := horizMps * math.Cos(errDegRaw*math.Pi/180.0)
			if closingMps > 15.0 && math.Abs(errDegRaw) < 75.0 {
				ca := SolveConstantAngleRelease(bomb, altM, targetElevM, tasMps, effClimbMps, distM, closingMps, delaySec)
				if ca.DiveTooSteep {
					out.DiveTooSteep = true
					out.Reason = "dive_too_steep"
					out.ReleaseBlockedReason = "dive_too_steep"
				} else if ca.Valid {
					out.ReleaseRangeM = round1(ca.ReleaseRangeM)
					effRangeForZoom = out.ReleaseRangeM
					tRel := round1(ca.TauStarS)
					out.TimeToReleaseS = &tRel
					dRel := round1(distM - out.ReleaseRangeM)
					out.DistToReleaseM = &dRel

					// Engage base lock hysteresis within 10-12s & <8 deg
					if bt != nil && out.TargetSource == "auto_base" && tRel >= -1.0 && tRel <= 12.0 && math.Abs(errDegRaw) < 8.0 {
						bt.baseLockEngaged = true
					}

					// Attitude instability check within final 6s
					if tRel >= -1.0 && tRel <= 6.0 {
						rollAbs := 0.0
						if r, ok := toFloat(in.Telemetry["roll_deg"]); ok {
							rollAbs = math.Abs(r)
						}
						gDev := 0.0
						if g, ok := toFloat(in.Telemetry["g_load"]); ok {
							gDev = math.Abs(g - 1.0)
						}
						if rollAbs > 18.0 || gDev > 0.65 || math.Abs(rawGammaDeg-effGammaDeg) > 3.5 {
							out.AttitudeUnstable = true
							out.AttitudeHint = "稳住姿态"
						}
					}

					inTimeOrDist := math.Abs(tRel) <= 0.35 || math.Abs(distM-out.ReleaseRangeM) <= 35.0
					if inTimeOrDist {
						if out.LateralZone == "red" {
							out.InReleaseWindow = false
							out.ReleaseBlockedReason = "lateral_off"
						} else if math.Abs(errDegRaw) <= 12.0 {
							out.InReleaseWindow = true
						}
					}
				}
			}
			if out.DistToReleaseM == nil {
				dRel := round1(distM - out.ReleaseRangeM)
				out.DistToReleaseM = &dRel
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
