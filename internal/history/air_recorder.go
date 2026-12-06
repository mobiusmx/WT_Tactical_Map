package history

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"
)

const (
	maxTrackPointsPerMatch = 240
	trackSampleMinSec      = 1.5
	trackSampleMinDist     = 0.008
	bombSalvoMergeWindow   = 1500 * time.Millisecond
	pullupCooldown         = 8 * time.Second
	pullupSettleDelay      = 2 * time.Second
	highGCooldown          = 8 * time.Second
	overspeedCooldown      = 10 * time.Second
	missileThreatCooldown  = 12 * time.Second
)

// MatchAirBundle holds the collected trajectory, air combat events, and summary for one match.
type MatchAirBundle struct {
	MatchID     string            `json:"match_id,omitempty"`
	MapID       string            `json:"map_id,omitempty"`
	TrackPoints []TrackPoint      `json:"track_points,omitempty"`
	AirEvents   []AirCombatEvent  `json:"air_events,omitempty"`
	AirSummary  *AirCombatSummary `json:"air_summary,omitempty"`
}

type pullupEpisode struct {
	active        bool
	startedAt     time.Time
	lastActiveAt  time.Time
	minAglM       float64
	minX          float64
	minY          float64
	iasKmh        int
	reason        string
	startDeaths   int
	tSec          int
}

type dangerEpisode struct {
	active    bool
	startedAt time.Time
	peakG     float64
	peakIas   int
	peakMach  float64
	x         float64
	y         float64
	tSec      int
}

type activeAirSession struct {
	matchID       string
	mapID         string
	startedAt     time.Time
	lastSeenAt    time.Time
	lastSampleAt  time.Time
	lastSampleX   float64
	lastSampleY   float64
	hasLastSample     bool
	lastSampleSubMode string
	lastSelfDeaths    int
	sawGround         bool
	pendingBreak      bool

	trackPoints []TrackPoint
	events      []AirCombatEvent
	seenBombIDs map[int]bool
	eventSeq    int

	lastBombAt       time.Time
	lastBombID       string
	lastBombMode     string
	lastBombIdx      int
	lastPullupAt     time.Time
	lastHighGAt      time.Time
	lastOverspeedAt  time.Time
	lastThreatAt     time.Time

	pullupEp    pullupEpisode
	highGEp     dangerEpisode
	overspeedEp dangerEpisode

	maxGLoad  float64
	maxIasKmh int
	maxMach   float64
}

// AirEventCollector passively subscribes to live state frames and collects per-match
// trajectory points and deduplicated/throttled air combat events without touching 8111 polling.
type AirEventCollector struct {
	mu      sync.Mutex
	cur     *activeAirSession
	recent  map[string]MatchAirBundle
	order   []string
}

func NewAirEventCollector() *AirEventCollector {
	return &AirEventCollector{
		recent: make(map[string]MatchAirBundle),
	}
}

func toFloatAny(v any) (float64, bool) {
	switch t := v.(type) {
	case float64:
		return t, !math.IsNaN(t) && !math.IsInf(t, 0)
	case float32:
		f := float64(t)
		return f, !math.IsNaN(f) && !math.IsInf(f, 0)
	case int:
		return float64(t), true
	case int64:
		return float64(t), true
	case json.Number:
		f, err := t.Float64()
		return f, err == nil && !math.IsNaN(f) && !math.IsInf(f, 0)
	default:
		return 0, false
	}
}

func toIntAny(v any) (int, bool) {
	if f, ok := toFloatAny(v); ok {
		return int(math.Round(f)), true
	}
	return 0, false
}

func strAny(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func boolAny(v any) bool {
	b, _ := v.(bool)
	return b
}

// ComputeAirSummary aggregates air combat events into a compact statistical summary.
func ComputeAirSummary(events []AirCombatEvent) *AirCombatSummary {
	sum := &AirCombatSummary{
		BombModes: map[string]int{
			"level": 0,
			"loft":  0,
			"dive":  0,
		},
	}
	for _, ev := range events {
		switch ev.Type {
		case "bomb_drop":
			salvo := ev.SalvoCount
			if salvo <= 0 {
				salvo = 1
			}
			sum.BombDrops += salvo
			mode := ev.BombMode
			if mode != "loft" && mode != "dive" {
				mode = "level"
			}
			sum.BombModes[mode] += salvo
		case "low_pullup":
			sum.PullupCount++
			sum.TotalDangerEvents++
			if ev.AglM != nil {
				if sum.MinPullupAglM == nil || *ev.AglM < *sum.MinPullupAglM {
					v := math.Round(*ev.AglM*10) / 10
					sum.MinPullupAglM = &v
				}
			}
		case "high_g_danger":
			sum.HighGCount++
			sum.TotalDangerEvents++
		case "overspeed_danger":
			sum.OverspeedCount++
			sum.TotalDangerEvents++
		case "missile_threat":
			sum.MissileThreatPeaks++
			sum.TotalDangerEvents++
		}
		if math.Abs(ev.GLoad) > sum.MaxGLoad {
			sum.MaxGLoad = math.Round(math.Abs(ev.GLoad)*10) / 10
		}
		if ev.IasKmh > sum.MaxIasKmh {
			sum.MaxIasKmh = ev.IasKmh
		}
		if ev.Mach > sum.MaxMach {
			sum.MaxMach = math.Round(ev.Mach*100) / 100
		}
	}
	return sum
}

func downsampleTrackPoints(pts []TrackPoint, maxN int) []TrackPoint {
	if len(pts) <= maxN || maxN < 4 {
		cp := make([]TrackPoint, len(pts))
		copy(cp, pts)
		return cp
	}
	out := make([]TrackPoint, 0, maxN)
	step := float64(len(pts)-1) / float64(maxN-1)
	prevIdx := -1
	for i := 0; i < maxN-1; i++ {
		idx := int(math.Round(float64(i) * step))
		if idx >= len(pts) {
			idx = len(pts) - 1
		}
		pt := pts[idx]
		if prevIdx >= 0 {
			for k := prevIdx + 1; k <= idx; k++ {
				if pts[k].SegmentBreak {
					pt.SegmentBreak = true
					break
				}
			}
		}
		out = append(out, pt)
		prevIdx = idx
	}
	lastPt := pts[len(pts)-1]
	if prevIdx >= 0 {
		for k := prevIdx + 1; k < len(pts); k++ {
			if pts[k].SegmentBreak {
				lastPt.SegmentBreak = true
				break
			}
		}
	}
	out = append(out, lastPt)
	return out
}

func buildBundleLocked(sess *activeAirSession) MatchAirBundle {
	if sess == nil {
		return MatchAirBundle{}
	}
	events := make([]AirCombatEvent, len(sess.events))
	copy(events, sess.events)
	sum := ComputeAirSummary(events)
	if sess.maxGLoad > sum.MaxGLoad {
		sum.MaxGLoad = math.Round(sess.maxGLoad*10) / 10
	}
	if sess.maxIasKmh > sum.MaxIasKmh {
		sum.MaxIasKmh = sess.maxIasKmh
	}
	if sess.maxMach > sum.MaxMach {
		sum.MaxMach = math.Round(sess.maxMach*100) / 100
	}
	return MatchAirBundle{
		MatchID:     sess.matchID,
		MapID:       sess.mapID,
		TrackPoints: downsampleTrackPoints(sess.trackPoints, maxTrackPointsPerMatch),
		AirEvents:   events,
		AirSummary:  sum,
	}
}

func (c *AirEventCollector) archiveCurrentLocked(now time.Time) {
	if c.cur == nil {
		return
	}
	c.flushEpisodesLocked(c.cur, now, true)
	bundle := buildBundleLocked(c.cur)
	key := c.cur.matchID
	if key == "" {
		key = "_last"
	}
	c.recent[key] = bundle
	c.recent["_latest"] = bundle
	c.order = append(c.order, key)
	if len(c.order) > 12 {
		old := c.order[0]
		c.order = c.order[1:]
		if old != "_latest" && old != key {
			delete(c.recent, old)
		}
	}
	c.cur = nil
}

// ConsumeStateJSON parses a raw /api/stream JSON frame and updates the active match bundle.
func (c *AirEventCollector) ConsumeStateJSON(raw []byte) {
	if len(raw) == 0 {
		return
	}
	var frame map[string]any
	if err := json.Unmarshal(raw, &frame); err != nil || frame == nil {
		return
	}
	c.ConsumeFrame(frame, time.Now())
}

// ConsumeFrame processes a decoded live state map at timestamp now (exported for deterministic tests).
func (c *AirEventCollector) ConsumeFrame(frame map[string]any, now time.Time) {
	if frame == nil {
		return
	}
	if now.IsZero() {
		now = time.Now()
	}

	c.mu.Lock()
	defer c.mu.Unlock()

	status := strAny(frame["status"])
	if status != "active" {
		if c.cur != nil {
			c.archiveCurrentLocked(now)
		}
		return
	}

	lc, _ := frame["lifecycle"].(map[string]any)
	matchID := strAny(lc["match_id"])
	if matchID == "" {
		if m, ok := frame["match"].(map[string]any); ok {
			if seq, okSeq := toIntAny(m["seq"]); okSeq && seq > 0 {
				matchID = fmt.Sprintf("seq_%d", seq)
			}
		}
	}
	if c.cur != nil && matchID != "" && c.cur.matchID != "" && c.cur.matchID != matchID {
		c.archiveCurrentLocked(now)
	}
	if c.cur == nil {
		startedAt := now
		if m, ok := frame["match"].(map[string]any); ok {
			if stSec, okSt := toFloatAny(m["started_ts"]); okSt && stSec > 1e6 {
				startedAt = time.Unix(int64(stSec), 0)
			}
		}
		c.cur = &activeAirSession{
			matchID:     matchID,
			startedAt:   startedAt,
			lastSeenAt:  now,
			seenBombIDs: make(map[int]bool),
			lastBombIdx: -1,
		}
	}
	sess := c.cur
	sess.lastSeenAt = now
	if matchID != "" && sess.matchID == "" {
		sess.matchID = matchID
	}

	if mid := strAny(frame["matched_map_id"]); mid != "" {
		sess.mapID = mid
	} else if tm, ok := frame["terrain_map"].(map[string]any); ok && tm != nil {
		if lid := strAny(tm["level_id"]); lid != "" {
			sess.mapID = lid
		}
	}

	tSec := int(math.Max(0, math.Round(now.Sub(sess.startedAt).Seconds())))
	subMode := strAny(lc["sub_mode"])
	if subMode == "" {
		subMode = "ground"
	}
	isUAV := boolAny(lc["is_uav"])
	selfDeaths, _ := toIntAny(lc["self_deaths"])

	tel, _ := frame["telemetry"].(map[string]any)
	objs, _ := frame["objects"].([]any)
	playerObj, px, py, hasPlayer := findPlayerObjAndPos(objs)
	altM, _ := toFloatAny(tel["altitude_m"])
	iasKmh, _ := toFloatAny(tel["ias_kmh"])
	speedKmh, _ := toFloatAny(tel["speed_kmh"])
	isReconUAV := isReconUAVFrame(lc, tel, playerObj)

	// 1. Sample base trajectory (ground / heli / air), excluding recon UAV excursions
	if hasPlayer {
		if isReconUAV {
			sess.lastSelfDeaths = selfDeaths
		} else {
			dt := 0.0
			dNorm := 0.0
			if sess.hasLastSample {
				dt = now.Sub(sess.lastSampleAt).Seconds()
				dNorm = math.Hypot(px-sess.lastSampleX, py-sess.lastSampleY)
			}
			mapW, mapH := extractMapSizeMeters(frame, subMode)
			dMeters := 0.0
			if sess.hasLastSample {
				dMeters = math.Hypot((px-sess.lastSampleX)*mapW, (py-sess.lastSampleY)*mapH)
			}
			dropUnmarkedDrone := false
			segBreak := sess.pendingBreak
			if sess.hasLastSample && sess.lastSampleSubMode == "ground" && subMode == "ground" &&
				selfDeaths == sess.lastSelfDeaths && dt > 0 && dt <= 6.0 &&
				(dNorm >= 0.12 || dMeters > math.Max(200.0, dt*50.0)) {
				if altM >= 60 || iasKmh >= 80 || speedKmh >= 115 {
					dropUnmarkedDrone = true
					sess.pendingBreak = true
				} else {
					segBreak = true
				}
			}
			if dropUnmarkedDrone {
				sess.lastSelfDeaths = selfDeaths
			} else {
				if sess.hasLastSample {
					if subMode != sess.lastSampleSubMode || selfDeaths > sess.lastSelfDeaths || (dt <= 6.0 && dNorm >= 0.12) {
						segBreak = true
					}
				}
				shouldSample := !sess.hasLastSample ||
					segBreak ||
					dt >= trackSampleMinSec ||
					dNorm >= trackSampleMinDist
				if shouldSample {
					sess.trackPoints = append(sess.trackPoints, TrackPoint{
						TSec:         tSec,
						X:            round4(px),
						Y:            round4(py),
						AltM:         math.Round(altM),
						SubMode:      subMode,
						SegmentBreak: segBreak,
					})
					sess.lastSampleAt = now
					sess.lastSampleX = px
					sess.lastSampleY = py
					sess.hasLastSample = true
					sess.lastSampleSubMode = subMode
					sess.lastSelfDeaths = selfDeaths
					sess.pendingBreak = false
					if subMode == "ground" {
						sess.sawGround = true
					}
				}
			}
		}
	}

	// Only fixed-wing non-UAV collects air combat events
	if subMode != "air" || isUAV || tel == nil {
		c.flushEpisodesLocked(sess, now, false)
		return
	}

	if gNow, okG := toFloatAny(tel["g_load"]); okG && math.Abs(gNow) > sess.maxGLoad {
		sess.maxGLoad = math.Abs(gNow)
	}
	if ias, okIas := toIntAny(tel["ias_kmh"]); okIas && ias > sess.maxIasKmh {
		sess.maxIasKmh = ias
	}
	if mach, okM := toFloatAny(tel["mach"]); okM && mach > sess.maxMach {
		sess.maxMach = mach
	}

	// 2. Bomb drop events from active_bombs
	c.collectBombEventsLocked(sess, frame, tel, px, py, hasPlayer, altM, tSec, now)

	// 3. Low pullup save event
	c.collectPullupEventLocked(sess, tel, px, py, hasPlayer, selfDeaths, tSec, now)

	// 4. High-G & Vne structural danger events
	c.collectDangerEventsLocked(sess, tel, px, py, hasPlayer, tSec, now)

	// 5. High-threat AAM sector peak event
	c.collectMissileThreatLocked(sess, frame, tel, objs, px, py, hasPlayer, tSec, now)
}

func (c *AirEventCollector) collectBombEventsLocked(
	sess *activeAirSession,
	frame, tel map[string]any,
	px, py float64,
	hasPlayer bool,
	altM float64,
	tSec int,
	now time.Time,
) {
	drops, _ := frame["active_bombs"].([]any)
	if len(drops) == 0 {
		return
	}
	bg, _ := frame["bombing_guidance"].(map[string]any)
	diveAngle, hasDiveAngle := toFloatAny(bg["dive_angle_deg"])
	if !hasDiveAngle {
		climb, okC := toFloatAny(tel["climb_mps"])
		tasKmh, okT := toFloatAny(tel["tas_kmh"])
		if okC && okT && tasKmh > 60 {
			sinG := math.Max(-0.96, math.Min(0.96, climb/(tasKmh/3.6)))
			diveAngle = math.Asin(sinG) * 180.0 / math.Pi
		}
	}
	bombMode := "level"
	modeLabel := "平飞投弹"
	if diveAngle >= 6.0 {
		bombMode = "loft"
		modeLabel = "仰角甩投"
	} else if diveAngle <= -8.0 {
		bombMode = "dive"
		modeLabel = "俯冲投弹"
	}

	for _, raw := range drops {
		d, ok := raw.(map[string]any)
		if !ok || d == nil {
			continue
		}
		id, okID := toIntAny(d["id"])
		if !okID || id <= 0 || sess.seenBombIDs[id] {
			continue
		}
		sess.seenBombIDs[id] = true

		bombID := strAny(d["bomb_id"])
		bombName := strAny(d["bomb_name"])
		if bombName == "" {
			bombName = bombID
		}
		if bombName == "" {
			bombName = "航弹"
		}
		flightSec, _ := toFloatAny(d["total_flight_sec"])
		fuzeSec, _ := toFloatAny(d["fuze_delay_sec"])
		detSec := math.Round((flightSec+fuzeSec)*10) / 10
		impX, okIX := toFloatAny(d["impact_x"])
		impY, okIY := toFloatAny(d["impact_y"])

		// Merge rapid salvo releases within 1.5s for the same bomb type & mode
		if sess.lastBombIdx >= 0 &&
			sess.lastBombIdx < len(sess.events) &&
			now.Sub(sess.lastBombAt) <= bombSalvoMergeWindow &&
			sess.lastBombID == bombID &&
			sess.lastBombMode == bombMode {
			ev := &sess.events[sess.lastBombIdx]
			if ev.SalvoCount <= 0 {
				ev.SalvoCount = 1
			}
			ev.SalvoCount++
			ev.Summary = formatBombSummary(modeLabel, bombName, flightSec, fuzeSec, ev.SalvoCount)
			sess.lastBombAt = now
			continue
		}

		xPos, yPos := 0.5, 0.5
		if hasPlayer {
			xPos, yPos = px, py
		} else if okIX && okIY {
			xPos, yPos = impX, impY
		}
		var ixPtr, iyPtr *float64
		if okIX && okIY {
			ixv, iyv := round4(impX), round4(impY)
			ixPtr, iyPtr = &ixv, &iyv
		}
		sess.eventSeq++
		ev := AirCombatEvent{
			ID:           fmt.Sprintf("ae_%d", sess.eventSeq),
			Type:         "bomb_drop",
			TSec:         tSec,
			Timestamp:    now.Unix(),
			X:            round4(xPos),
			Y:            round4(yPos),
			ImpactX:      ixPtr,
			ImpactY:      iyPtr,
			AltM:         math.Round(altM),
			BombMode:     bombMode,
			DiveAngleDeg: math.Round(diveAngle*10) / 10,
			BombID:       bombID,
			BombName:     bombName,
			FlightSec:    math.Round(flightSec*10) / 10,
			FuzeSec:      math.Round(fuzeSec*10) / 10,
			DetonateSec:  detSec,
			SalvoCount:   1,
			Summary:      formatBombSummary(modeLabel, bombName, flightSec, fuzeSec, 1),
		}
		sess.events = append(sess.events, ev)
		sess.lastBombIdx = len(sess.events) - 1
		sess.lastBombAt = now
		sess.lastBombID = bombID
		sess.lastBombMode = bombMode
	}
}

func formatBombSummary(modeLabel, bombName string, flightSec, fuzeSec float64, salvo int) string {
	salvoTag := ""
	if salvo > 1 {
		salvoTag = fmt.Sprintf(" ×%d", salvo)
	}
	if fuzeSec > 0 {
		return fmt.Sprintf("%s %s%s · 滞空 %.1fs (引信+%.1fs)", modeLabel, bombName, salvoTag, flightSec, fuzeSec)
	}
	return fmt.Sprintf("%s %s%s · 滞空 %.1fs", modeLabel, bombName, salvoTag, flightSec)
}

func resolveTrueAglM(tel map[string]any) (float64, bool) {
	for _, k := range []string{"true_agl_m", "radio_alt_m", "terrain_agl_m", "altitude_m"} {
		if v, ok := toFloatAny(tel[k]); ok && v >= 0 {
			return v, true
		}
	}
	return 0, false
}

func (c *AirEventCollector) collectPullupEventLocked(
	sess *activeAirSession,
	tel map[string]any,
	px, py float64,
	hasPlayer bool,
	selfDeaths int,
	tSec int,
	now time.Time,
) {
	pullupRisk := boolAny(tel["pullup_risk"])
	agl, hasAgl := resolveTrueAglM(tel)
	ias, _ := toIntAny(tel["ias_kmh"])
	climb, _ := toFloatAny(tel["climb_mps"])
	reason := strAny(tel["pullup_reason"])

	ep := &sess.pullupEp
	if pullupRisk {
		if !ep.active {
			if !sess.lastPullupAt.IsZero() && now.Sub(sess.lastPullupAt) < pullupCooldown {
				return
			}
			ep.active = true
			ep.startedAt = now
			ep.lastActiveAt = now
			ep.minAglM = 99999
			if hasAgl {
				ep.minAglM = agl
			}
			ep.minX, ep.minY = px, py
			ep.iasKmh = ias
			ep.reason = reason
			ep.startDeaths = selfDeaths
			ep.tSec = tSec
		} else {
			ep.lastActiveAt = now
			if hasAgl && agl < ep.minAglM {
				ep.minAglM = agl
				if hasPlayer {
					ep.minX, ep.minY = px, py
				}
			}
			if ias > ep.iasKmh {
				ep.iasKmh = ias
			}
			if reason != "" {
				ep.reason = reason
			}
		}
		return
	}

	if ep.active {
		if hasAgl && agl < ep.minAglM {
			ep.minAglM = agl
			if hasPlayer {
				ep.minX, ep.minY = px, py
			}
		}
		// Settle once climbing out (climb >= 0) or 2s after pullup warning cleared
		if climb >= 0 || now.Sub(ep.lastActiveAt) >= pullupSettleDelay {
			if selfDeaths <= ep.startDeaths {
				c.commitPullupEpisodeLocked(sess)
			} else {
				*ep = pullupEpisode{}
			}
		}
	}
}

func (c *AirEventCollector) commitPullupEpisodeLocked(sess *activeAirSession) {
	ep := &sess.pullupEp
	if !ep.active {
		return
	}
	aglVal := math.Round(ep.minAglM*10) / 10
	if aglVal > 5000 {
		*ep = pullupEpisode{}
		return
	}
	sess.eventSeq++
	xPos, yPos := ep.minX, ep.minY
	if xPos == 0 && yPos == 0 {
		xPos, yPos = 0.5, 0.5
	}
	tag := "擦地拉起"
	if ep.reason == "terrain_ridge" {
		tag = "山体极限拉起"
	}
	sess.events = append(sess.events, AirCombatEvent{
		ID:        fmt.Sprintf("ae_%d", sess.eventSeq),
		Type:      "low_pullup",
		TSec:      ep.tSec,
		Timestamp: ep.lastActiveAt.Unix(),
		X:         round4(xPos),
		Y:         round4(yPos),
		AglM:      &aglVal,
		IasKmh:    ep.iasKmh,
		Reason:    ep.reason,
		Summary:   fmt.Sprintf("%s · 最低 AGL %.0fm", tag, aglVal),
	})
	sess.lastPullupAt = ep.lastActiveAt
	*ep = pullupEpisode{}
}

func (c *AirEventCollector) collectDangerEventsLocked(
	sess *activeAirSession,
	tel map[string]any,
	px, py float64,
	hasPlayer bool,
	tSec int,
	now time.Time,
) {
	ias, _ := toIntAny(tel["ias_kmh"])
	mach, _ := toFloatAny(tel["mach"])
	gLoad, _ := toFloatAny(tel["g_load"])

	// High-G episode
	highG := boolAny(tel["high_g_risk"])
	if highG {
		ep := &sess.highGEp
		if !ep.active && (sess.lastHighGAt.IsZero() || now.Sub(sess.lastHighGAt) >= highGCooldown) {
			ep.active = true
			ep.startedAt = now
			ep.peakG = math.Abs(gLoad)
			ep.peakIas = ias
			ep.peakMach = mach
			ep.x, ep.y = px, py
			ep.tSec = tSec
		} else if ep.active {
			if math.Abs(gLoad) > ep.peakG {
				ep.peakG = math.Abs(gLoad)
				if hasPlayer {
					ep.x, ep.y = px, py
				}
			}
			if ias > ep.peakIas {
				ep.peakIas = ias
			}
			if mach > ep.peakMach {
				ep.peakMach = mach
			}
		}
	} else if sess.highGEp.active {
		c.commitDangerEpisodeLocked(sess, "high_g_danger", &sess.highGEp, now)
		sess.lastHighGAt = now
	}

	// Structural Vne overspeed episode
	overspeed := boolAny(tel["overspeed_risk"])
	if overspeed {
		ep := &sess.overspeedEp
		if !ep.active && (sess.lastOverspeedAt.IsZero() || now.Sub(sess.lastOverspeedAt) >= overspeedCooldown) {
			ep.active = true
			ep.startedAt = now
			ep.peakG = math.Abs(gLoad)
			ep.peakIas = ias
			ep.peakMach = mach
			ep.x, ep.y = px, py
			ep.tSec = tSec
		} else if ep.active {
			if ias > ep.peakIas {
				ep.peakIas = ias
				if hasPlayer {
					ep.x, ep.y = px, py
				}
			}
			if mach > ep.peakMach {
				ep.peakMach = mach
			}
		}
	} else if sess.overspeedEp.active {
		c.commitDangerEpisodeLocked(sess, "overspeed_danger", &sess.overspeedEp, now)
		sess.lastOverspeedAt = now
	}
}

func (c *AirEventCollector) commitDangerEpisodeLocked(sess *activeAirSession, kind string, ep *dangerEpisode, now time.Time) {
	if !ep.active {
		return
	}
	sess.eventSeq++
	xPos, yPos := ep.x, ep.y
	if xPos == 0 && yPos == 0 {
		xPos, yPos = 0.5, 0.5
	}
	summary := fmt.Sprintf("高过载防断翅 · %.1fG / IAS %d km/h", ep.peakG, ep.peakIas)
	if kind == "overspeed_danger" {
		summary = fmt.Sprintf("结构极速险情 · IAS %d km/h (M%.2f)", ep.peakIas, ep.peakMach)
	}
	sess.events = append(sess.events, AirCombatEvent{
		ID:        fmt.Sprintf("ae_%d", sess.eventSeq),
		Type:      kind,
		TSec:      ep.tSec,
		Timestamp: now.Unix(),
		X:         round4(xPos),
		Y:         round4(yPos),
		IasKmh:    ep.peakIas,
		Mach:      math.Round(ep.peakMach*100) / 100,
		GLoad:     math.Round(ep.peakG*10) / 10,
		Summary:   summary,
	})
	*ep = dangerEpisode{}
}

func (c *AirEventCollector) collectMissileThreatLocked(
	sess *activeAirSession,
	frame, tel map[string]any,
	objs []any,
	px, py float64,
	hasPlayer bool,
	tSec int,
	now time.Time,
) {
	if !hasPlayer || len(objs) == 0 {
		return
	}
	if !sess.lastThreatAt.IsZero() && now.Sub(sess.lastThreatAt) < missileThreatCooldown {
		return
	}

	mapW, mapH := 32000.0, 32000.0
	if mi, ok := frame["map_info"].(map[string]any); ok && mi != nil {
		if bMin, ok0 := mi["map_min"].([]any); ok0 && len(bMin) >= 2 {
			if bMax, ok1 := mi["map_max"].([]any); ok1 && len(bMax) >= 2 {
				minX, _ := toFloatAny(bMin[0])
				minY, _ := toFloatAny(bMin[1])
				maxX, _ := toFloatAny(bMax[0])
				maxY, _ := toFloatAny(bMax[1])
				if math.Abs(maxX-minX) > 100 {
					mapW = math.Abs(maxX - minX)
				}
				if math.Abs(maxY-minY) > 100 {
					mapH = math.Abs(maxY - minY)
				}
			}
		}
	}

	// Determine threat threshold radius from active envelope (head-on NEZ or inner preset, clamped 3000~12000m)
	threshM := 4800.0
	if ae, ok := frame["air_envelope"].(map[string]any); ok && ae != nil {
		if pe, ok2 := ae["physics_envelope"].(map[string]any); ok2 && pe != nil {
			if rNez, ok3 := toFloatAny(pe["head_on_r_nez_m"]); ok3 && rNez > 1000 {
				threshM = math.Max(3000, math.Min(12000, rNez))
			}
		} else if ap, ok2 := ae["active_preset"].(map[string]any); ok2 && ap != nil {
			if ir, ok3 := toFloatAny(ap["inner_radius_m"]); ok3 && ir > 1000 {
				threshM = math.Max(3000, math.Min(12000, ir))
			}
		}
	}

	hdgDeg, hasHdg := toFloatAny(tel["heading_deg"])
	threatCnt := 0
	minDistM := math.Inf(1)
	closestSector := ""

	for _, raw := range objs {
		o, ok := raw.(map[string]any)
		if !ok || o == nil {
			continue
		}
		if strAny(o["role"]) != "enemy" {
			continue
		}
		tLow := strings.ToLower(strAny(o["type"]))
		iLow := strings.ToLower(strAny(o["icon"]))
		isAir := tLow == "aircraft" || strings.Contains(iLow, "fighter") || strings.Contains(iLow, "bomber") || strings.Contains(iLow, "assault") || strings.Contains(iLow, "attacker")
		if !isAir {
			continue
		}
		ox, okX := toFloatAny(o["x"])
		oy, okY := toFloatAny(o["y"])
		if !okX || !okY {
			continue
		}
		dxM := (ox - px) * mapW
		dyM := (oy - py) * mapH
		distM := math.Hypot(dxM, dyM)
		if distM <= threshM {
			threatCnt++
			if distM < minDistM {
				minDistM = distM
				brg := math.Mod(math.Atan2(dyM, dxM)*180.0/math.Pi+90.0+360.0, 360.0)
				rel := brg
				if hasHdg {
					rel = math.Mod(brg-hdgDeg+360.0, 360.0)
				}
				clock := int(math.Round(rel/30.0)) % 12
				if clock == 0 {
					clock = 12
				}
				closestSector = fmt.Sprintf("%d点钟", clock)
			}
		}
	}

	if threatCnt == 0 {
		return
	}

	sess.eventSeq++
	distInt := int(math.Round(minDistM))
	sess.events = append(sess.events, AirCombatEvent{
		ID:          fmt.Sprintf("ae_%d", sess.eventSeq),
		Type:        "missile_threat",
		TSec:        tSec,
		Timestamp:   now.Unix(),
		X:           round4(px),
		Y:           round4(py),
		ThreatCount: threatCnt,
		ThreatDistM: distInt,
		Sector:      closestSector,
		Summary:     fmt.Sprintf("高危导弹威胁 · %s %d架敌机进入 %.1fkm", closestSector, threatCnt, float64(distInt)/1000.0),
	})
	sess.lastThreatAt = now
}

func (c *AirEventCollector) flushEpisodesLocked(sess *activeAirSession, now time.Time, force bool) {
	if sess == nil {
		return
	}
	if sess.pullupEp.active && (force || now.Sub(sess.pullupEp.lastActiveAt) >= pullupSettleDelay) {
		c.commitPullupEpisodeLocked(sess)
	}
	if sess.highGEp.active && force {
		c.commitDangerEpisodeLocked(sess, "high_g_danger", &sess.highGEp, now)
	}
	if sess.overspeedEp.active && force {
		c.commitDangerEpisodeLocked(sess, "overspeed_danger", &sess.overspeedEp, now)
	}
}

// SnapshotOrConsume returns the collected trajectory & air combat events for matchID
// (falling back to the latest active/ended session if matchID is empty or already archived).
func (c *AirEventCollector) SnapshotOrConsume(matchID string) MatchAirBundle {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := time.Now()
	if c.cur != nil && (matchID == "" || c.cur.matchID == matchID) {
		c.flushEpisodesLocked(c.cur, now, true)
		return buildBundleLocked(c.cur)
	}
	if matchID != "" {
		if b, ok := c.recent[matchID]; ok {
			return b
		}
	}
	if b, ok := c.recent["_latest"]; ok {
		return b
	}
	return MatchAirBundle{}
}

func findPlayerNormPos(objs []any) (float64, float64, bool) {
	for _, raw := range objs {
		o, ok := raw.(map[string]any)
		if !ok || o == nil {
			continue
		}
		if strAny(o["role"]) != "player" {
			continue
		}
		x, okX := toFloatAny(o["x"])
		y, okY := toFloatAny(o["y"])
		if okX && okY && x >= 0 && x <= 1 && y >= 0 && y <= 1 {
			return x, y, true
		}
	}
	return 0, 0, false
}

func findPlayerObjAndPos(objs []any) (map[string]any, float64, float64, bool) {
	for _, raw := range objs {
		o, ok := raw.(map[string]any)
		if !ok || o == nil {
			continue
		}
		if strAny(o["role"]) != "player" {
			continue
		}
		x, okX := toFloatAny(o["x"])
		y, okY := toFloatAny(o["y"])
		if okX && okY && x >= 0 && x <= 1 && y >= 0 && y <= 1 {
			return o, x, y, true
		}
		return o, 0, 0, false
	}
	return nil, 0, 0, false
}

func extractMapSizeMeters(frame map[string]any, subMode string) (float64, float64) {
	defSize := 2048.0
	if subMode == "air" || subMode == "heli" {
		defSize = 32000.0
	}
	if frame != nil {
		if mi, ok := frame["map_info"].(map[string]any); ok && mi != nil {
			if bMin, ok0 := mi["map_min"].([]any); ok0 && len(bMin) >= 2 {
				if bMax, ok1 := mi["map_max"].([]any); ok1 && len(bMax) >= 2 {
					minX, _ := toFloatAny(bMin[0])
					minY, _ := toFloatAny(bMin[1])
					maxX, _ := toFloatAny(bMax[0])
					maxY, _ := toFloatAny(bMax[1])
					w := math.Abs(maxX - minX)
					h := math.Abs(maxY - minY)
					if w > 100 && h > 100 {
						return w, h
					}
				}
			}
		}
		if ph, ok := frame["physical_hint"].(map[string]any); ok && ph != nil {
			w, okW := toFloatAny(ph["width_m"])
			h, okH := toFloatAny(ph["height_m"])
			if okW && w > 100 {
				if !okH || h <= 100 {
					h = w
				}
				return w, h
			}
		}
	}
	return defSize, defSize
}

func isReconUAVFrame(lc, tel, playerObj map[string]any) bool {
	if boolAny(lc["is_recon_uav"]) || boolAny(tel["is_recon_uav"]) {
		return true
	}
	if strings.EqualFold(strAny(lc["uav_kind"]), "recon_uav") || strings.EqualFold(strAny(tel["uav_kind"]), "recon_uav") {
		return true
	}
	isStrike := boolAny(lc["is_strike_ucav"]) || boolAny(tel["is_strike_ucav"])
	if (boolAny(lc["is_uav"]) || boolAny(tel["is_uav"])) && !isStrike {
		return true
	}
	vehType := strings.ToLower(strAny(tel["vehicle_type"]))
	if vehType == "dummy_plane" {
		return true
	}
	var parts []string
	if vehType != "" {
		parts = append(parts, vehType)
	}
	if playerObj != nil {
		if boolAny(playerObj["is_recon_uav"]) || (boolAny(playerObj["is_uav"]) && !boolAny(playerObj["is_strike_ucav"])) {
			return true
		}
		for _, k := range []string{"type", "icon", "name", "shortName"} {
			if s := strings.ToLower(strAny(playerObj[k])); s != "" {
				parts = append(parts, s)
			}
		}
	}
	combined := strings.Join(parts, " ")
	for _, kw := range []string{
		"recon_micro", "micro_uav", "scout_uav", "recon_uav", "recon_drone",
		"quadcopter", "orlan", "granat", "forpost",
	} {
		if strings.Contains(combined, kw) {
			return true
		}
	}
	return false
}

func round4(v float64) float64 {
	return math.Round(v*10000) / 10000
}
