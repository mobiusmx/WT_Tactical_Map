package wtclient

import (
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

type WreckPoint struct {
	X          float64 `json:"x"`
	Y          float64 `json:"y"`
	Ts         int64   `json:"ts"`
	IsSelf     bool    `json:"isSelf"`
	Confidence string  `json:"confidence,omitempty"`
	Model      string  `json:"model,omitempty"`
	Seq        int     `json:"seq,omitempty"`
	WX         float64 `json:"-"`
	WY         float64 `json:"-"`
	HasWorld   bool    `json:"-"`
}

type DangerPair struct {
	I        int     `json:"i"`
	J        int     `json:"j"`
	X1       float64 `json:"x1"`
	Y1       float64 `json:"y1"`
	X2       float64 `json:"x2"`
	Y2       float64 `json:"y2"`
	MX       float64 `json:"mx"`
	MY       float64 `json:"my"`
	RNorm    float64 `json:"rNorm"`
	LatestTs int64   `json:"latestTs"`
}

type DangerZone struct {
	Mode       string       `json:"mode"`
	X          float64      `json:"x"`
	Y          float64      `json:"y"`
	RadiusNorm float64      `json:"radiusNorm"`
	RNorm      float64      `json:"rNorm,omitempty"`
	Count      int          `json:"count"`
	HasSelf    bool         `json:"hasSelf"`
	LatestTs   int64        `json:"latestTs"`
	TTLMs      int64        `json:"ttlMs"`
	Alpha      float64      `json:"alpha"`
	Pairs      []DangerPair `json:"pairs,omitempty"`
	Hull       [][2]float64 `json:"hull,omitempty"`
}

type DangerSnapshot struct {
	Version           int64        `json:"version"`
	MatchID           string       `json:"match_id"`
	RadiusM           int          `json:"radius_m"`
	Mode              string       `json:"mode"`
	TTLMs             int64        `json:"ttl_ms"`
	AllyWrecks        []WreckPoint `json:"ally_wrecks"`
	SelfWrecks        []WreckPoint `json:"self_wrecks"`
	DangerZones       []DangerZone `json:"danger_zones"`
	DangerZonesCircle []DangerZone `json:"danger_zones_circle"`
}

type allyTrack struct {
	id           int
	x            float64
	y            float64
	bornAt       int64
	bornX        float64
	bornY        float64
	icon         string
	typeName     string
	color        string
	lastSeenAt   int64
	seenFrames   int
	missedFrames int
}

type pendingAllyLoss struct {
	id         int
	x          float64
	y          float64
	icon       string
	typeName   string
	seenFrames int
	lastSeenAt int64
	queuedAt   int64
}

func clampF(v, min, max float64) float64 {
	if v < min {
		return min
	}
	if v > max {
		return max
	}
	return v
}

func ComputeDangerFade(ageMs, ttlMs int64) float64 {
	if ttlMs < 1000 {
		ttlMs = 120000
	}
	progress := clampF(float64(ageMs)/float64(ttlMs), 0, 1)
	if progress >= 1 {
		return 0
	}
	if progress <= 0.4 {
		return 1 - progress*0.2
	}
	t := (progress - 0.4) / 0.6
	return 0.92 * math.Pow(1-t, 1.5)
}

func sampleLensPoints(x1, y1, x2, y2, rNorm float64, steps int) [][2]float64 {
	d := math.Hypot(x2-x1, y2-y1)
	pts := make([][2]float64, 0, steps*2+4)
	if d <= 1e-5 {
		for i := 0; i < 12; i++ {
			a := (float64(i) / 12.0) * math.Pi * 2
			pts = append(pts, [2]float64{x1 + math.Cos(a)*rNorm, y1 + math.Sin(a)*rNorm})
		}
		return pts
	}
	if d >= rNorm*1.995 {
		return pts
	}
	theta := math.Atan2(y2-y1, x2-x1)
	halfAngle := math.Acos(clampF(d/(2*rNorm), -1, 1))
	for i := 0; i <= steps; i++ {
		a := theta - halfAngle + (2*halfAngle*float64(i))/float64(steps)
		pts = append(pts, [2]float64{x1 + math.Cos(a)*rNorm, y1 + math.Sin(a)*rNorm})
	}
	for i := 0; i <= steps; i++ {
		a := theta + math.Pi - halfAngle + (2*halfAngle*float64(i))/float64(steps)
		pts = append(pts, [2]float64{x2 + math.Cos(a)*rNorm, y2 + math.Sin(a)*rNorm})
	}
	return pts
}

func computeConvexHull(points [][2]float64) [][2]float64 {
	if len(points) < 3 {
		return nil
	}
	sorted := make([][2]float64, len(points))
	copy(sorted, points)
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i][0] != sorted[j][0] {
			return sorted[i][0] < sorted[j][0]
		}
		return sorted[i][1] < sorted[j][1]
	})
	cross := func(o, a, b [2]float64) float64 {
		return (a[0]-o[0])*(b[1]-o[1]) - (a[1]-o[1])*(b[0]-o[0])
	}
	lower := make([][2]float64, 0, len(sorted))
	for _, p := range sorted {
		for len(lower) >= 2 && cross(lower[len(lower)-2], lower[len(lower)-1], p) <= 0 {
			lower = lower[:len(lower)-1]
		}
		lower = append(lower, p)
	}
	upper := make([][2]float64, 0, len(sorted))
	for i := len(sorted) - 1; i >= 0; i-- {
		p := sorted[i]
		for len(upper) >= 2 && cross(upper[len(upper)-2], upper[len(upper)-1], p) <= 0 {
			upper = upper[:len(upper)-1]
		}
		upper = append(upper, p)
	}
	lower = lower[:len(lower)-1]
	upper = upper[:len(upper)-1]
	return append(lower, upper...)
}

func ComputeDangerZonesGo(wrecks []WreckPoint, mapWidthM float64, radiusM int, nowMs int64, mode string, ttlMs int64) []DangerZone {
	if ttlMs < 20000 {
		ttlMs = 120000
	} else if ttlMs > 300000 {
		ttlMs = 300000
	}
	rMeters := clampF(float64(radiusM), 30, 250)
	if mapWidthM <= 0 {
		mapWidthM = 2048
	}
	largeMapScale := 1.0
	if mapWidthM > 2000 {
		largeMapScale = clampF(1+((mapWidthM-2000)/2200)*0.85, 1.0, 2.0)
	}
	effectiveRMeters := rMeters * largeMapScale
	minRNorm := 0.028
	if mapWidthM > 6000 {
		minRNorm = 0.014
	}
	rNorm := clampF(effectiveRMeters/mapWidthM, minRNorm, 0.15)

	valid := make([]WreckPoint, 0, len(wrecks))
	for _, wk := range wrecks {
		if nowMs-wk.Ts >= 0 && nowMs-wk.Ts <= ttlMs {
			valid = append(valid, wk)
		}
	}
	if len(valid) < 2 {
		return []DangerZone{}
	}

	zones := make([]DangerZone, 0, 4)

	if mode != "circle" && mode != "cluster" {
		overlapEdge := rNorm * 1.98
		var allPairs []DangerPair
		for i := 0; i < len(valid); i++ {
			for j := i + 1; j < len(valid); j++ {
				a, b := valid[i], valid[j]
				if math.Hypot(a.X-b.X, a.Y-b.Y) < overlapEdge {
					latest := a.Ts
					if b.Ts > latest {
						latest = b.Ts
					}
					allPairs = append(allPairs, DangerPair{
						I: i, J: j,
						X1: a.X, Y1: a.Y, X2: b.X, Y2: b.Y,
						MX: (a.X + b.X) * 0.5, MY: (a.Y + b.Y) * 0.5,
						RNorm: rNorm, LatestTs: latest,
					})
				}
			}
		}
		if len(allPairs) == 0 {
			return zones
		}
		mergeDist := math.Max(rNorm*1.65, clampF(135/mapWidthM, 0.042, 0.12))
		visited := make([]bool, len(allPairs))
		for pi := 0; pi < len(allPairs); pi++ {
			if visited[pi] {
				continue
			}
			queue := []int{pi}
			visited[pi] = true
			var group []DangerPair
			for len(queue) > 0 {
				cur := queue[0]
				queue = queue[1:]
				p := allPairs[cur]
				group = append(group, p)
				for pj := 0; pj < len(allPairs); pj++ {
					if visited[pj] {
						continue
					}
					q := allPairs[pj]
					shares := p.I == q.I || p.I == q.J || p.J == q.I || p.J == q.J
					nearMid := math.Hypot(p.MX-q.MX, p.MY-q.MY) <= mergeDist
					if shares || nearMid {
						visited[pj] = true
						queue = append(queue, pj)
					}
				}
			}
			members := map[int]bool{}
			hasSelf := false
			var latestTs int64
			var sx, sy float64
			for _, pr := range group {
				members[pr.I] = true
				members[pr.J] = true
				if valid[pr.I].IsSelf || valid[pr.J].IsSelf {
					hasSelf = true
				}
				if pr.LatestTs > latestTs {
					latestTs = pr.LatestTs
				}
				sx += pr.MX
				sy += pr.MY
			}
			alpha := ComputeDangerFade(nowMs-latestTs, ttlMs)
			if alpha <= 0.01 {
				continue
			}
			cx := sx / float64(len(group))
			cy := sy / float64(len(group))
			maxMidDist := 0.0
			for _, pr := range group {
				d := math.Hypot(pr.MX-cx, pr.MY-cy)
				if d > maxMidDist {
					maxMidDist = d
				}
			}
			var hull [][2]float64
			if len(group) >= 2 {
				allPts := make([][2]float64, 0, len(group)*18)
				for _, pr := range group {
					allPts = append(allPts, sampleLensPoints(pr.X1, pr.Y1, pr.X2, pr.Y2, pr.RNorm, 8)...)
				}
				if h := computeConvexHull(allPts); len(h) >= 3 {
					hull = h
				}
			}
			zones = append(zones, DangerZone{
				Mode:       "intersect",
				X:          cx,
				Y:          cy,
				RadiusNorm: clampF(maxMidDist+rNorm*0.55, rNorm*0.45, 0.18),
				RNorm:      rNorm,
				Count:      len(members),
				HasSelf:    hasSelf,
				LatestTs:   latestTs,
				TTLMs:      ttlMs,
				Alpha:      alpha,
				Pairs:      group,
				Hull:       hull,
			})
		}
		return zones
	}

	// Circle mode
	maxCircleMeters := clampF(math.Max(135, rMeters*1.45), 130, 150)
	maxCircleNorm := clampF(maxCircleMeters/mapWidthM, 0.032, 0.105)
	overlapDist := math.Min(rNorm*2.0, maxCircleNorm*1.6)
	visited := make([]bool, len(valid))
	for i := 0; i < len(valid); i++ {
		if visited[i] {
			continue
		}
		seed := valid[i]
		queue := []int{i}
		visited[i] = true
		var cluster []WreckPoint
		for len(queue) > 0 {
			idx := queue[0]
			queue = queue[1:]
			cluster = append(cluster, valid[idx])
			for j := 0; j < len(valid); j++ {
				if visited[j] {
					continue
				}
				if math.Hypot(valid[idx].X-valid[j].X, valid[idx].Y-valid[j].Y) <= overlapDist &&
					math.Hypot(valid[j].X-seed.X, valid[j].Y-seed.Y) <= maxCircleNorm*1.35 {
					visited[j] = true
					queue = append(queue, j)
				}
			}
		}
		if len(cluster) < 2 {
			continue
		}
		var sx, sy float64
		hasSelf := false
		var latestTs int64
		for _, c := range cluster {
			sx += c.X
			sy += c.Y
			if c.IsSelf {
				hasSelf = true
			}
			if c.Ts > latestTs {
				latestTs = c.Ts
			}
		}
		alpha := ComputeDangerFade(nowMs-latestTs, ttlMs)
		if alpha <= 0.01 {
			continue
		}
		cx := sx / float64(len(cluster))
		cy := sy / float64(len(cluster))
		minR := math.Min(rNorm, maxCircleNorm)
		maxR := minR
		for _, c := range cluster {
			d := math.Hypot(c.X-cx, c.Y-cy) + minR*0.72
			if d > maxR {
				maxR = d
			}
		}
		zones = append(zones, DangerZone{
			Mode:       "circle",
			X:          cx,
			Y:          cy,
			RadiusNorm: clampF(maxR, minR, maxCircleNorm),
			Count:      len(cluster),
			HasSelf:    hasSelf,
			LatestTs:   latestTs,
			TTLMs:      ttlMs,
			Alpha:      alpha,
		})
	}
	return zones
}

// DangerTracker maintains authoritative match-scoped ally & self wrecks and
// danger-zone aggregations on the Go backend so PC and all mobile clients stay 100% in sync.
type DangerTracker struct {
	mu           sync.Mutex
	matchID      string
	version      int64
	radiusM      int
	mode         string
	ttlMs        int64
	trackSeq     int
	resetAtMs    int64
	tracks       []allyTrack
	pending      []pendingAllyLoss
	allyWrecks   []WreckPoint
	selfWrecks   []WreckPoint
	seenSelfSeqs  map[int]bool
	lastMapW      float64
	lastBounds    MapBounds
	hasLastBounds bool
	lastZones     []DangerZone
	lastCircles   []DangerZone
}

func NewDangerTracker() *DangerTracker {
	return &DangerTracker{
		radiusM:      90,
		mode:         "intersect",
		ttlMs:        120000,
		seenSelfSeqs: map[int]bool{},
		lastMapW:     2048,
	}
}

func (d *DangerTracker) Reset() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.resetLocked("")
}

func (d *DangerTracker) resetLocked(newMatchID string) {
	d.matchID = newMatchID
	d.tracks = nil
	d.pending = nil
	d.allyWrecks = nil
	d.selfWrecks = nil
	d.seenSelfSeqs = map[int]bool{}
	d.lastZones = nil
	d.lastCircles = nil
	d.resetAtMs = 0
	d.lastBounds = MapBounds{}
	d.hasLastBounds = false
	d.version++
}

func (d *DangerTracker) SetConfig(radiusM int, mode string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if radiusM > 0 {
		if radiusM < 40 {
			radiusM = 40
		} else if radiusM > 200 {
			radiusM = 200
		}
		d.radiusM = radiusM
	}
	if mode == "circle" || mode == "intersect" {
		d.mode = mode
	}
	nowMs := time.Now().UnixMilli()
	d.recomputeLocked(nowMs)
	d.version++
}

func isGroundAllyForTracker(obj map[string]any, playerX, playerY float64, hasPlayer bool) bool {
	if obj == nil {
		return false
	}
	role, _ := obj["role"].(string)
	if role != "ally" {
		return false
	}
	x, okX := toFloat(obj["x"])
	y, okY := toFloat(obj["y"])
	if !okX || !okY || x < -0.1 || x > 1.1 || y < -0.1 || y > 1.1 {
		return false
	}
	if IsUAVObject(obj) {
		return false
	}
	if hasPlayer && math.Hypot(x-playerX, y-playerY) < 1e-4 {
		return false
	}
	tLow := strings.ToLower(strings.TrimSpace(strVal(obj["type"])))
	iLow := strings.ToLower(strings.TrimSpace(strVal(obj["icon"])))
	if tLow == "aircraft" || tLow == "helicopter" ||
		strings.Contains(iLow, "fighter") || strings.Contains(iLow, "bomber") ||
		strings.Contains(iLow, "assault") || strings.Contains(iLow, "heli") {
		return false
	}
	return true
}

func strVal(v any) string {
	s, _ := v.(string)
	return s
}

func (d *DangerTracker) recomputeLocked(nowMs int64) {
	combined := make([]WreckPoint, 0, len(d.allyWrecks))
	for _, w := range d.allyWrecks {
		if nowMs-w.Ts <= d.ttlMs {
			combined = append(combined, w)
		}
	}
	// Player self-death wrecks are rendered independently on the topmost layer for the full match;
	// keep them out of ComputeDangerZonesGo so yellow intersection polygons never swallow them.
	d.lastZones = ComputeDangerZonesGo(combined, d.lastMapW, d.radiusM, nowMs, "intersect", d.ttlMs)
	d.lastCircles = ComputeDangerZonesGo(combined, d.lastMapW, d.radiusM, nowMs, "circle", d.ttlMs)
}

func (d *DangerTracker) attachWorldCoords(wk *WreckPoint) {
	if wk == nil || !d.hasLastBounds {
		return
	}
	dx := d.lastBounds.MaxX - d.lastBounds.MinX
	dy := d.lastBounds.MaxY - d.lastBounds.MinY
	if math.Abs(dx) < 1 || math.Abs(dy) < 1 {
		return
	}
	wk.WX = d.lastBounds.MinX + wk.X*dx
	wk.WY = d.lastBounds.MinY + wk.Y*dy
	wk.HasWorld = true
}

func (d *DangerTracker) reprojectToBoundsLocked(b MapBounds) bool {
	dx := b.MaxX - b.MinX
	dy := b.MaxY - b.MinY
	if math.Abs(dx) < 1 || math.Abs(dy) < 1 {
		return false
	}
	reproj := func(list []WreckPoint) bool {
		changed := false
		for i := range list {
			if !list[i].HasWorld {
				continue
			}
			nx := (list[i].WX - b.MinX) / dx
			ny := (list[i].WY - b.MinY) / dy
			if math.Abs(nx-list[i].X) > 1e-5 || math.Abs(ny-list[i].Y) > 1e-5 {
				list[i].X = nx
				list[i].Y = ny
				changed = true
			}
		}
		return changed
	}
	c1 := reproj(d.allyWrecks)
	c2 := reproj(d.selfWrecks)
	return c1 || c2
}

func (d *DangerTracker) syncSelfDeathsLocked(nowMs int64, selfDeaths []SelfDeathEvent) bool {
	changed := false
	for _, ev := range selfDeaths {
		if ev.Seq <= 0 || d.seenSelfSeqs[ev.Seq] {
			continue
		}
		d.seenSelfSeqs[ev.Seq] = true
		if ev.OffMap {
			continue
		}
		if ev.X != nil && ev.Y != nil {
			if *ev.X < 0 || *ev.X > 1 || *ev.Y < 0 || *ev.Y > 1 {
				continue
			}
			tsMs := int64(ev.Timestamp * 1000)
			if tsMs <= 0 {
				tsMs = nowMs
			}
			wk := WreckPoint{
				X:      *ev.X,
				Y:      *ev.Y,
				Ts:     tsMs,
				IsSelf: true,
				Model:  ev.Model,
				Seq:    ev.Seq,
			}
			d.attachWorldCoords(&wk)
			d.selfWrecks = append(d.selfWrecks, wk)
			changed = true
		}
	}
	if changed {
		sort.SliceStable(d.selfWrecks, func(i, j int) bool {
			return d.selfWrecks[i].Seq < d.selfWrecks[j].Seq
		})
	}
	return changed
}

// SyncSelfDeaths merges player self-death wrecks even during MatchGracePeriod when map_info is temporarily invalid.
func (d *DangerTracker) SyncSelfDeaths(now time.Time, matchID string, selfDeaths []SelfDeathEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	nowMs := now.UnixMilli()
	if matchID != "" && matchID != d.matchID {
		d.resetLocked(matchID)
		d.resetAtMs = nowMs
	} else if d.resetAtMs == 0 {
		d.resetAtMs = nowMs
	}
	if d.syncSelfDeathsLocked(nowMs, selfDeaths) {
		d.version++
	}
}

func (d *DangerTracker) Step(
	now time.Time,
	matchID string,
	mapInfo map[string]any,
	objects []map[string]any,
	hudAllyDeaths []AllyDeathHudEvent,
	selfDeaths []SelfDeathEvent,
	matchEnding bool,
) {
	d.mu.Lock()
	defer d.mu.Unlock()

	nowMs := now.UnixMilli()
	if matchID != "" && matchID != d.matchID {
		d.resetLocked(matchID)
		d.resetAtMs = nowMs
	} else if d.resetAtMs == 0 {
		d.resetAtMs = nowMs
	}

	changed := false

	if b, ok := ExtractMapBounds(mapInfo); ok && b.Width() > 0 {
		d.lastMapW = b.Width()
		boundsChanged := !d.hasLastBounds ||
			math.Abs(d.lastBounds.MinX-b.MinX) > 1 ||
			math.Abs(d.lastBounds.MaxX-b.MaxX) > 1 ||
			math.Abs(d.lastBounds.MinY-b.MinY) > 1 ||
			math.Abs(d.lastBounds.MaxY-b.MaxY) > 1
		if boundsChanged {
			if d.hasLastBounds && d.reprojectToBoundsLocked(b) {
				changed = true
			}
			d.lastBounds = b
			d.hasLastBounds = true
		}
	}

	// 1. Sync self wrecks from authoritative Pipeline A death events (permanent for full match)
	if d.syncSelfDeathsLocked(nowMs, selfDeaths) {
		changed = true
	}

	// 2. Pipeline B ally disappearance tracking (native 8Hz)
	_, hasPlayer, px, py := findPlayerObj(objects)
	var allies []map[string]any
	for _, o := range objects {
		if isGroundAllyForTracker(o, px, py, hasPlayer) {
			allies = append(allies, o)
		}
	}

	matchThresh := clampF(55.0/d.lastMapW, 0.018, 0.045)
	type pair struct {
		ti, ai int
		cost   float64
	}
	var pairs []pair
	for ti, tr := range d.tracks {
		for ai, al := range allies {
			ax, _ := toFloat(al["x"])
			ay, _ := toFloat(al["y"])
			dist := math.Hypot(tr.x-ax, tr.y-ay)
			if dist <= matchThresh {
				pen := 0.0
				if tr.icon != "" && strVal(al["icon"]) != "" && tr.icon != strVal(al["icon"]) {
					pen += 0.008
				}
				if tr.typeName != "" && strVal(al["type"]) != "" && tr.typeName != strVal(al["type"]) {
					pen += 0.008
				}
				if tr.color != "" && strVal(al["color"]) != "" && tr.color != strVal(al["color"]) {
					pen += 0.006
				}
				pairs = append(pairs, pair{ti: ti, ai: ai, cost: dist + pen})
			}
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].cost < pairs[j].cost })

	matchedTracks := map[int]bool{}
	matchedAllies := map[int]bool{}
	for _, p := range pairs {
		if matchedTracks[p.ti] || matchedAllies[p.ai] {
			continue
		}
		matchedTracks[p.ti] = true
		matchedAllies[p.ai] = true
		al := allies[p.ai]
		ax, _ := toFloat(al["x"])
		ay, _ := toFloat(al["y"])
		d.tracks[p.ti].x = ax
		d.tracks[p.ti].y = ay
		d.tracks[p.ti].icon = strVal(al["icon"])
		d.tracks[p.ti].typeName = strVal(al["type"])
		d.tracks[p.ti].color = strVal(al["color"])
		d.tracks[p.ti].lastSeenAt = nowMs
		d.tracks[p.ti].missedFrames = 0
		d.tracks[p.ti].seenFrames++
	}

	var activeTracks []allyTrack
	var expiredTracks []allyTrack
	for ti, tr := range d.tracks {
		if !matchedTracks[ti] {
			tr.missedFrames++
		}
		if tr.missedFrames >= 3 {
			expiredTracks = append(expiredTracks, tr)
		} else {
			activeTracks = append(activeTracks, tr)
		}
	}
	for ai, al := range allies {
		if matchedAllies[ai] {
			continue
		}
		ax, _ := toFloat(al["x"])
		ay, _ := toFloat(al["y"])
		d.trackSeq++
		activeTracks = append(activeTracks, allyTrack{
			id:         d.trackSeq,
			x:          ax,
			y:          ay,
			bornAt:     nowMs,
			bornX:      ax,
			bornY:      ay,
			icon:       strVal(al["icon"]),
			typeName:   strVal(al["type"]),
			color:      strVal(al["color"]),
			lastSeenAt: nowMs,
			seenFrames: 1,
		})
	}
	d.tracks = activeTracks

	if nowMs-d.resetAtMs >= 1500 {
		for _, tr := range expiredTracks {
			if tr.seenFrames < 4 {
				continue
			}
			d.pending = append(d.pending, pendingAllyLoss{
				id:         tr.id,
				x:          tr.x,
				y:          tr.y,
				icon:       tr.icon,
				typeName:   tr.typeName,
				seenFrames: tr.seenFrames,
				lastSeenAt: tr.lastSeenAt,
				queuedAt:   nowMs,
			})
		}
	}

	if len(d.pending) > 0 {
		hasHudHit := func(lastSeenAt int64) bool {
			for _, ev := range hudAllyDeaths {
				diff := ev.TimestampMs - lastSeenAt
				if diff < 0 {
					diff = -diff
				}
				if diff <= 2500 {
					return true
				}
			}
			return false
		}
		sort.Slice(d.pending, func(i, j int) bool {
			return d.pending[i].lastSeenAt < d.pending[j].lastSeenAt
		})
		collectiveIdx := map[int]bool{}
		for i := 0; i < len(d.pending); i++ {
			j := i
			startTs := d.pending[i].lastSeenAt
			for j+1 < len(d.pending) && d.pending[j+1].lastSeenAt-startTs <= 1500 {
				j++
			}
			if j-i+1 >= 3 {
				for k := i; k <= j; k++ {
					if nowMs-d.pending[k].lastSeenAt >= 1500 && !hasHudHit(d.pending[k].lastSeenAt) {
						collectiveIdx[k] = true
					}
				}
			}
		}
		var rem []pendingAllyLoss
		for i, p := range d.pending {
			if !collectiveIdx[i] {
				rem = append(rem, p)
			}
		}

		claimedTracks := map[int]bool{}
		var nextPending []pendingAllyLoss
		for _, p := range rem {
			bestIdx := -1
			var bestBornAt int64 = math.MaxInt64
			for ti, tr := range d.tracks {
				if claimedTracks[tr.id] {
					continue
				}
				if tr.bornAt <= p.lastSeenAt || tr.bornAt > p.lastSeenAt+1500 {
					continue
				}
				if p.icon != "" && tr.icon != "" && p.icon != tr.icon {
					continue
				}
				if p.typeName != "" && tr.typeName != "" && p.typeName != tr.typeName {
					continue
				}
				distM := math.Hypot(tr.bornX-p.x, tr.bornY-p.y) * d.lastMapW
				dtSec := math.Max(0.125, float64(tr.bornAt-p.lastSeenAt)/1000.0)
				if distM <= 80.0 || distM/dtSec > 28.0 {
					if tr.bornAt < bestBornAt {
						bestBornAt = tr.bornAt
						bestIdx = ti
					}
				}
			}
			if bestIdx >= 0 {
				claimedTracks[d.tracks[bestIdx].id] = true
				if p.seenFrames > d.tracks[bestIdx].seenFrames {
					d.tracks[bestIdx].seenFrames = p.seenFrames
				}
				continue
			}
			if nowMs-p.lastSeenAt >= 1500 {
				hudHit := false
				for _, ev := range hudAllyDeaths {
					diff := ev.TimestampMs - p.lastSeenAt
					if diff < 0 {
						diff = -diff
					}
					if diff <= 2500 {
						hudHit = true
						break
					}
				}
				if hudHit {
					wk := WreckPoint{
						X: p.x, Y: p.y, Ts: nowMs, IsSelf: false, Confidence: "high",
					}
					d.attachWorldCoords(&wk)
					d.allyWrecks = append(d.allyWrecks, wk)
					changed = true
				} else if matchEnding {
					// Suppress unconfirmed fallback on match ending
				} else if nowMs-p.lastSeenAt >= 3500 {
					wk := WreckPoint{
						X: p.x, Y: p.y, Ts: nowMs, IsSelf: false, Confidence: "low",
					}
					d.attachWorldCoords(&wk)
					d.allyWrecks = append(d.allyWrecks, wk)
					changed = true
				} else {
					nextPending = append(nextPending, p)
				}
			} else {
				nextPending = append(nextPending, p)
			}
		}
		d.pending = nextPending
		if len(d.allyWrecks) > 64 {
			d.allyWrecks = d.allyWrecks[len(d.allyWrecks)-64:]
		}
	}

	// Prune expired wrecks
	keptAlly := d.allyWrecks[:0]
	for _, w := range d.allyWrecks {
		if nowMs-w.Ts <= d.ttlMs {
			keptAlly = append(keptAlly, w)
		} else {
			changed = true
		}
	}
	d.allyWrecks = keptAlly

	d.recomputeLocked(nowMs)
	if changed {
		d.version++
	}
}

func (d *DangerTracker) Snapshot(now time.Time) DangerSnapshot {
	d.mu.Lock()
	defer d.mu.Unlock()
	nowMs := now.UnixMilli()
	if len(d.allyWrecks)+len(d.selfWrecks) >= 2 && (len(d.lastZones) == 0 && len(d.lastCircles) == 0) {
		d.recomputeLocked(nowMs)
	}
	allyCp := make([]WreckPoint, len(d.allyWrecks))
	copy(allyCp, d.allyWrecks)
	selfCp := make([]WreckPoint, len(d.selfWrecks))
	copy(selfCp, d.selfWrecks)
	zonesCp := make([]DangerZone, len(d.lastZones))
	copy(zonesCp, d.lastZones)
	circlesCp := make([]DangerZone, len(d.lastCircles))
	copy(circlesCp, d.lastCircles)
	return DangerSnapshot{
		Version:           d.version,
		MatchID:           d.matchID,
		RadiusM:           d.radiusM,
		Mode:              d.mode,
		TTLMs:             d.ttlMs,
		AllyWrecks:        allyCp,
		SelfWrecks:        selfCp,
		DangerZones:       zonesCp,
		DangerZonesCircle: circlesCp,
	}
}
