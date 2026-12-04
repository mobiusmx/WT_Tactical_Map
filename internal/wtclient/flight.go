package wtclient

import (
	"math"
	"strings"
	"time"
)

// NearestAirfieldInfo describes the closest friendly airfield relative to the player.
type NearestAirfieldInfo struct {
	X             float64  `json:"x"`
	Y             float64  `json:"y"`
	DistM         int      `json:"dist_m"`
	BearingDeg    int      `json:"bearing_deg"`
	RelBearingDeg *int     `json:"rel_bearing_deg,omitempty"`
	ETASec        *int     `json:"eta_sec,omitempty"`
}

// FlightTracker maintains stateful flight telemetry calculations across frames
// (fuel burn EWMA, continuous overheat duration, and CAS/Air safety warnings).
type FlightTracker struct {
	lastMatchID    string
	lastVehicleKey string
	lastFuelKg     float64
	lastFuelAt     time.Time
	fuelBurnKgps   float64
	fuelSamples    int
	overheatSince  time.Time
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
	v, ok := firstFloatFromKeys(indicators, []string{"radio_altitude", "altitude_radar"})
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

// EnrichTelemetry augments base telemetry with Air/Heli CAS flight metrics:
// radio altitude, AoA, G-load, WEP/afterburner, fuel burn ETA, overheat duration/level,
// and stall / overspeed / low-altitude pull-up risk flags.
func (ft *FlightTracker) EnrichTelemetry(tel, indicators, st map[string]any, subMode VehicleSubMode, matchID string, now time.Time) {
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

	// 4. Flight safety risks (Air / Heli only)
	stallRisk := false
	overspeedRisk := false
	pullupRisk := false

	isFlight := subMode == SubModeAir || subMode == SubModeHeli
	if isFlight {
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
		machVal, hasMach := toFloat(tel["mach"])

		if subMode == SubModeAir {
			if hasAlt && effAlt > 35.0 && hasSpd {
				if (hasAoA && aoaVal >= 14.0 && effSpd < 290.0) ||
					(effSpd > 25.0 && effSpd < 165.0 && hasClimb && climbMps < -1.5) {
					stallRisk = true
				}
			}
			if (hasMach && machVal >= 0.96) ||
				(hasSpd && effSpd >= 1180.0) ||
				(hasSpd && effSpd >= 740.0 && hasMach && machVal < 0.72) {
				overspeedRisk = true
			}
			if hasAlt && effAlt > 10.0 && effAlt <= 450.0 && hasClimb && climbMps <= -15.0 && hasSpd && effSpd >= 220.0 {
				tti := effAlt / math.Abs(climbMps)
				if tti <= 6.5 {
					pullupRisk = true
				}
			}
		} else if subMode == SubModeHeli {
			if hasSpd && effSpd >= 310.0 {
				overspeedRisk = true
			}
			if hasAlt && effAlt > 5.0 && effAlt <= 120.0 && hasClimb && climbMps <= -10.0 && hasSpd && effSpd >= 60.0 {
				tti := effAlt / math.Abs(climbMps)
				if tti <= 5.0 {
					pullupRisk = true
				}
			}
		}
	}

	warnings := make([]string, 0, 5)
	if pullupRisk {
		warnings = append(warnings, "pullup")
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
