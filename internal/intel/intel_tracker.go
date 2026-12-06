package intel

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	disappearBufferTTL  = 8 * time.Second
	spottedCacheTTL     = 3 * time.Second
	matchWindowBefore   = 2500 * time.Millisecond
	matchWindowAfter    = 1500 * time.Millisecond
	defaultMapWidthM    = 2048.0
	defaultMinSeenFrame = 3
	defaultMissedThresh = 3
	maxPendingEvents    = 80
	maxDiagSamples      = 15
	maxRecentLogs       = 120
)

type trackedAlly struct {
	id            int
	x             float64
	y             float64
	unitType      string // "ground" | "air"
	isPlayer      bool
	icon          string
	typeName      string
	seenFrames    int
	missedFrames  int
	lastSeenAt    time.Time
	firstMissedAt time.Time
}

type disappearedAlly struct {
	id            int
	x             float64
	y             float64
	unitType      string
	isPlayer      bool
	disappearedAt time.Time
	matched       bool
}

type pendingEnemyKill struct {
	hudID         int
	enemyID       string
	victimName    string
	victimVehicle string
	victimType    string // "ground" | "air"
	killTime      time.Time
}

type pendingFactionEvent struct {
	ev         ParsedHudEvent
	eventTime  time.Time
	victimType string
}

type spottedEnemyDot struct {
	x      float64
	y      float64
	blink  bool
	seenAt time.Time
}

// Tracker maintains match-scoped enemy dynamic rosters, kill chains, and spatial-temporal
// correlation between /hudmsg combat logs and /map_obj.json friendly disappearances.
type Tracker struct {
	mu sync.Mutex

	enabled       bool
	matchID       string
	inMatch       bool
	version       int64
	airLookup     AirLookupFunc
	minSeenFrames int

	lastMapWidthM    float64
	lastBoundsSig    string
	trackSeq         int
	tracks           []trackedAlly
	disappearBuf     []disappearedAlly
	pendingKills     []pendingEnemyKill
	spottedEnemies   []spottedEnemyDot
	lastProcessedDmg int

	// Zero-prior dynamic faction graph & backfill buffer
	knownFriendlies    map[string]bool
	knownEnemies       map[string]bool
	pendingEvents      []pendingFactionEvent
	lastSelfDeathCount int
	lastSelfDeathAt    time.Time
	lastHudKills       int

	enemies map[string]*EnemyRecord

	// Lightweight diagnostics (in-memory only)
	rawDmgReceived    int
	parsedEvents      int
	anchoredKills     int
	unparsedSamples   []string
	unresolvedSamples []string
	recentLogs        []IntelLogEntry

	// Optional mock state metadata (for offline visual demo only)
	mockActive   bool
	mockStage    string
	mockProgress int
	mockObjects  []map[string]any
}

// NewTracker constructs a new isolated intel tracker (enabled by default).
func NewTracker(airLookup AirLookupFunc) *Tracker {
	return &Tracker{
		enabled:         true,
		airLookup:       airLookup,
		minSeenFrames:   defaultMinSeenFrame,
		lastMapWidthM:   defaultMapWidthM,
		knownFriendlies: make(map[string]bool),
		knownEnemies:    make(map[string]bool),
		enemies:         make(map[string]*EnemyRecord),
	}
}

// SetEnabled toggles tracking computation on/off in real time.
func (t *Tracker) SetEnabled(enabled bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.enabled != enabled {
		t.enabled = enabled
		t.version++
	}
}

// IsEnabled reports whether tracking is enabled.
func (t *Tracker) IsEnabled() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.enabled
}

// SetMinSeenFrames overrides the minimum consecutive frames before a friendly track
// can enter the disappearance buffer (useful for tests/mock).
func (t *Tracker) SetMinSeenFrames(n int) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if n < 1 {
		n = 1
	}
	t.minSeenFrames = n
}

// Reset clears all match-scoped tracking buffers and enemy rosters.
func (t *Tracker) Reset() {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.resetLocked("")
}

func (t *Tracker) resetLocked(newMatchID string) {
	t.matchID = newMatchID
	t.inMatch = false
	t.lastMapWidthM = defaultMapWidthM
	t.lastBoundsSig = ""
	t.trackSeq = 0
	t.tracks = nil
	t.disappearBuf = nil
	t.pendingKills = nil
	t.spottedEnemies = nil
	t.lastProcessedDmg = 0
	t.knownFriendlies = make(map[string]bool)
	t.knownEnemies = make(map[string]bool)
	t.pendingEvents = nil
	t.lastSelfDeathCount = 0
	t.lastSelfDeathAt = time.Time{}
	t.lastHudKills = 0
	t.enemies = make(map[string]*EnemyRecord)
	t.rawDmgReceived = 0
	t.parsedEvents = 0
	t.anchoredKills = 0
	t.unparsedSamples = nil
	t.unresolvedSamples = nil
	t.recentLogs = nil
	t.version++
}

// SetMockStatus updates optional mock presentation metadata.
func (t *Tracker) SetMockStatus(active bool, stage string, progress int, objects []map[string]any) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.mockActive = active
	t.mockStage = stage
	t.mockProgress = progress
	if objects != nil {
		cp := make([]map[string]any, 0, len(objects))
		for _, o := range objects {
			if o == nil {
				continue
			}
			m := make(map[string]any, len(o))
			for k, v := range o {
				m[k] = v
			}
			cp = append(cp, m)
		}
		t.mockObjects = cp
	} else {
		t.mockObjects = nil
	}
	t.version++
}

func normPlayerKey(name string) string {
	return strings.ToLower(strings.TrimSpace(name))
}

func pushSampleRing(ring *[]string, val string) {
	v := strings.TrimSpace(val)
	if v == "" {
		return
	}
	*ring = append(*ring, v)
	if len(*ring) > maxDiagSamples {
		*ring = (*ring)[len(*ring)-maxDiagSamples:]
	}
}

func toFloatAny(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case float32:
		return float64(x), true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	default:
		return 0, false
	}
}

func toIntAny(v any) int {
	switch x := v.(type) {
	case float64:
		return int(x)
	case int:
		return x
	case int64:
		return int(x)
	default:
		return 0
	}
}

func strAny(v any) string {
	s, _ := v.(string)
	return s
}

func clampVal(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func extractMapWidthAndSig(mi map[string]any) (widthM float64, sig string) {
	widthM = defaultMapWidthM
	if mi == nil {
		return widthM, ""
	}
	parsePair := func(key string) (float64, float64, bool) {
		switch arr := mi[key].(type) {
		case []any:
			if len(arr) >= 2 {
				x, ok0 := toFloatAny(arr[0])
				y, ok1 := toFloatAny(arr[1])
				return x, y, ok0 && ok1
			}
		case []float64:
			if len(arr) >= 2 {
				return arr[0], arr[1], true
			}
		}
		return 0, 0, false
	}
	minX, minY, okMin := parsePair("map_min")
	maxX, maxY, okMax := parsePair("map_max")
	if okMin && okMax {
		w := math.Abs(maxX - minX)
		if w > 50 {
			widthM = w
		}
		return widthM, formatBoundsSig(minX, minY, maxX, maxY)
	}
	return widthM, ""
}

func formatBoundsSig(minX, minY, maxX, maxY float64) string {
	return string([]byte{
		byte(int(minX) & 0xff), byte(int(minY) & 0xff),
		byte(int(maxX) & 0xff), byte(int(maxY) & 0xff),
	}) + "|" +
		itoaApprox(minX) + "," + itoaApprox(maxX)
}

func itoaApprox(f float64) string {
	i := int(math.Round(f))
	if i == 0 {
		return "0"
	}
	neg := false
	if i < 0 {
		neg = true
		i = -i
	}
	var buf [20]byte
	pos := len(buf)
	for i > 0 {
		pos--
		buf[pos] = byte('0' + i%10)
		i /= 10
	}
	if neg {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:])
}

func classifyUnitType(obj map[string]any) (isTrackedAlly bool, isPlayer bool, unitType string, x float64, y float64) {
	if obj == nil {
		return false, false, "", 0, 0
	}
	role := strAny(obj["role"])
	if role != "ally" && role != "player" {
		return false, false, "", 0, 0
	}
	if uav, ok := obj["is_uav"].(bool); ok && uav {
		return false, false, "", 0, 0
	}
	x, okX := toFloatAny(obj["x"])
	y, okY := toFloatAny(obj["y"])
	if !okX || !okY || x < -0.05 || x > 1.05 || y < -0.05 || y > 1.05 {
		return false, false, "", 0, 0
	}
	tLow := strings.ToLower(strings.TrimSpace(strAny(obj["type"])))
	iLow := strings.ToLower(strings.TrimSpace(strAny(obj["icon"])))
	isPl := role == "player"
	if tLow == "aircraft" || tLow == "helicopter" || tLow == "fighter" || tLow == "bomber" || tLow == "assault" ||
		strings.Contains(iLow, "fighter") || strings.Contains(iLow, "bomber") ||
		strings.Contains(iLow, "assault") || strings.Contains(iLow, "heli") {
		return true, isPl, "air", x, y
	}
	return true, isPl, "ground", x, y
}

// Step advances the tracker by one polling frame.
func (t *Tracker) Step(in FrameInput) {
	t.mu.Lock()
	defer t.mu.Unlock()

	if !t.enabled {
		return
	}
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}

	if in.MatchID != "" && in.MatchID != t.matchID {
		t.resetLocked(in.MatchID)
	}
	t.inMatch = in.InMatch

	if owner := normPlayerKey(in.ConfiguredOwner); owner != "" {
		t.knownFriendlies[owner] = true
	}

	selfDeathTriggered := false
	if in.SelfDeathCount > t.lastSelfDeathCount {
		t.lastSelfDeathCount = in.SelfDeathCount
		t.lastSelfDeathAt = now
		selfDeathTriggered = true
	}
	hudKillTriggered := false
	if in.HudKills > t.lastHudKills {
		t.lastHudKills = in.HudKills
		hudKillTriggered = true
	}

	widthM, boundsSig := extractMapWidthAndSig(in.MapInfo)
	if widthM > 0 {
		t.lastMapWidthM = widthM
	}
	if boundsSig != "" && t.lastBoundsSig != "" && boundsSig != t.lastBoundsSig {
		// Map viewport bounds changed (e.g. ground<->air zoom switch): reset active tracks without false disappearances
		t.tracks = nil
	}
	if boundsSig != "" {
		t.lastBoundsSig = boundsSig
	}

	changed := false

	// 1. Update recent spotted enemy dot cache (for optional reference calibration)
	for _, o := range in.Objects {
		if o == nil || strAny(o["role"]) != "enemy" {
			continue
		}
		ex, okX := toFloatAny(o["x"])
		ey, okY := toFloatAny(o["y"])
		if !okX || !okY {
			continue
		}
		blink := toIntAny(o["blink"]) > 0
		if scouted, _ := o["scouted"].(bool); blink || scouted {
			t.spottedEnemies = append(t.spottedEnemies, spottedEnemyDot{
				x: ex, y: ey, blink: blink, seenAt: now,
			})
		}
	}
	spotCutoff := now.Add(-spottedCacheTTL)
	keptSpots := t.spottedEnemies[:0]
	for _, sp := range t.spottedEnemies {
		if !sp.seenAt.Before(spotCutoff) {
			keptSpots = append(keptSpots, sp)
		}
	}
	t.spottedEnemies = keptSpots

	// 2. Friendly Greedy Nearest-Neighbor tracker
	type allyObs struct {
		x, y     float64
		unitType string
		isPlayer bool
		icon     string
		typeName string
	}
	var allies []allyObs
	for _, o := range in.Objects {
		ok, isPl, ut, ax, ay := classifyUnitType(o)
		if ok {
			allies = append(allies, allyObs{
				x: ax, y: ay, unitType: ut, isPlayer: isPl,
				icon:     strAny(o["icon"]),
				typeName: strAny(o["type"]),
			})
		}
	}

	groundThresh := clampVal(65.0/t.lastMapWidthM, 0.022, 0.055)
	airThresh := clampVal(260.0/t.lastMapWidthM, 0.045, 0.14)

	type matchPair struct {
		ti, ai int
		cost   float64
	}
	var pairs []matchPair
	for ti, tr := range t.tracks {
		thresh := groundThresh
		if tr.unitType == "air" {
			thresh = airThresh
		}
		for ai, al := range allies {
			if tr.unitType != al.unitType {
				continue
			}
			dist := math.Hypot(tr.x-al.x, tr.y-al.y)
			if dist <= thresh {
				pen := 0.0
				if tr.icon != "" && al.icon != "" && tr.icon != al.icon {
					pen += 0.008
				}
				pairs = append(pairs, matchPair{ti: ti, ai: ai, cost: dist + pen})
			}
		}
	}
	sort.Slice(pairs, func(i, j int) bool { return pairs[i].cost < pairs[j].cost })

	matchedTracks := make(map[int]bool, len(t.tracks))
	matchedAllies := make(map[int]bool, len(allies))
	for _, p := range pairs {
		if matchedTracks[p.ti] || matchedAllies[p.ai] {
			continue
		}
		matchedTracks[p.ti] = true
		matchedAllies[p.ai] = true
		al := allies[p.ai]
		t.tracks[p.ti].x = al.x
		t.tracks[p.ti].y = al.y
		t.tracks[p.ti].isPlayer = al.isPlayer
		t.tracks[p.ti].icon = al.icon
		t.tracks[p.ti].typeName = al.typeName
		t.tracks[p.ti].missedFrames = 0
		t.tracks[p.ti].firstMissedAt = time.Time{}
		t.tracks[p.ti].seenFrames++
		t.tracks[p.ti].lastSeenAt = now
	}

	prevTrackCount := len(t.tracks)
	var nextTracks []trackedAlly
	var expiredTracks []trackedAlly
	for ti, tr := range t.tracks {
		if !matchedTracks[ti] {
			if tr.missedFrames == 0 {
				tr.firstMissedAt = now
			}
			tr.missedFrames++
		}
		if tr.missedFrames >= defaultMissedThresh {
			expiredTracks = append(expiredTracks, tr)
		} else {
			nextTracks = append(nextTracks, tr)
		}
	}
	for ai, al := range allies {
		if matchedAllies[ai] {
			continue
		}
		t.trackSeq++
		nextTracks = append(nextTracks, trackedAlly{
			id:         t.trackSeq,
			x:          al.x,
			y:          al.y,
			unitType:   al.unitType,
			isPlayer:   al.isPlayer,
			icon:       al.icon,
			typeName:   al.typeName,
			seenFrames: 1,
			lastSeenAt: now,
		})
	}
	t.tracks = nextTracks

	// Filter out match-end / full-map wipe / mass camera switch dropouts
	newDisappearAdded := false
	massDropout := (len(allies) == 0 && prevTrackCount >= 3) || len(expiredTracks) >= 6
	if in.InMatch && !in.MatchEnding && !massDropout {
		for _, tr := range expiredTracks {
			if tr.seenFrames < t.minSeenFrames {
				continue
			}
			disappearedAt := tr.firstMissedAt
			if disappearedAt.IsZero() {
				disappearedAt = now
			}
			t.disappearBuf = append(t.disappearBuf, disappearedAlly{
				id:            tr.id,
				x:             tr.x,
				y:             tr.y,
				unitType:      tr.unitType,
				isPlayer:      tr.isPlayer,
				disappearedAt: disappearedAt,
			})
			newDisappearAdded = true
		}
	}

	// Prune disappearance buffer older than 6s
	bufCutoff := now.Add(-disappearBufferTTL)
	keptBuf := t.disappearBuf[:0]
	for _, d := range t.disappearBuf {
		if !d.disappearedAt.Before(bufCutoff) {
			keptBuf = append(keptBuf, d)
		}
	}
	t.disappearBuf = keptBuf

	// 2b. If new friendly disappearance just arrived, try resolving pending faction-unknown kills first!
	if newDisappearAdded && len(t.pendingEvents) > 0 {
		if t.resolvePendingWithNewDisappearLocked(now) {
			changed = true
		}
	}

	// 3. Resolve any pending kills waiting for delayed map_obj disappearance (up to t + 3.5s)
	if len(t.pendingKills) > 0 {
		var remPending []pendingEnemyKill
		for _, pk := range t.pendingKills {
			if now.Sub(pk.killTime) > matchWindowAfter {
				t.updateLogCoordLocked(pk.hudID, "missed", nil, nil)
				continue
			}
			if t.tryResolveKillNodeLocked(pk, now) {
				changed = true
			} else {
				remPending = append(remPending, pk)
			}
		}
		t.pendingKills = remPending
	}

	// 4. Process incoming /hudmsg damage events
	for _, item := range in.HudDamage {
		if item.ID > 0 && item.ID <= t.lastProcessedDmg {
			continue
		}
		if item.ID > t.lastProcessedDmg {
			t.lastProcessedDmg = item.ID
		}
		t.rawDmgReceived++

		ev := ParseHudDamage(item, in.ConfiguredOwner, t.airLookup)
		logEntry := IntelLogEntry{
			HudID:         item.ID,
			TimeMs:        now.UnixMilli(),
			RawMsg:        strings.TrimSpace(item.Msg),
			Action:        string(ev.Action),
			KillerName:    ev.KillerName,
			KillerVehicle: ev.KillerVehicle,
			Weapon:        ev.Weapon,
			VictimName:    ev.VictimName,
			VictimVehicle: ev.VictimVehicle,
			FactionStatus: "pending",
			CoordStatus:   "na",
		}
		if ev.Action == ActionUnknown {
			logEntry.FactionStatus = "unparsed"
			t.appendRecentLogLocked(logEntry)
			pushSampleRing(&t.unparsedSamples, item.Msg)
			continue
		}
		t.appendRecentLogLocked(logEntry)
		t.parsedEvents++

		if t.processParsedEventZeroPriorLocked(ev, now, &selfDeathTriggered, &hudKillTriggered) {
			changed = true
		}
	}

	if changed {
		t.version++
	}
}

func (t *Tracker) markFriendlyEnemyPairLocked(friendlyName, enemyName string) (added bool) {
	fk := normPlayerKey(friendlyName)
	ek := normPlayerKey(enemyName)
	if fk != "" && !t.knownEnemies[fk] && !t.knownFriendlies[fk] {
		t.knownFriendlies[fk] = true
		added = true
	}
	if ek != "" && !t.knownFriendlies[ek] && !t.knownEnemies[ek] {
		t.knownEnemies[ek] = true
		added = true
	}
	return added
}

func (t *Tracker) isKnownFriendly(name string) bool {
	k := normPlayerKey(name)
	return k != "" && t.knownFriendlies[k]
}

func (t *Tracker) isKnownEnemy(name string) bool {
	k := normPlayerKey(name)
	return k != "" && t.knownEnemies[k]
}

func (t *Tracker) hasRecentPlayerDisappearLocked(at time.Time) bool {
	if !t.lastSelfDeathAt.IsZero() {
		dt := at.Sub(t.lastSelfDeathAt)
		if dt >= -matchWindowAfter && dt <= matchWindowBefore {
			return true
		}
	}
	for _, d := range t.disappearBuf {
		if !d.isPlayer || d.matched {
			continue
		}
		if !d.disappearedAt.Before(at.Add(-matchWindowBefore)) &&
			!d.disappearedAt.After(at.Add(matchWindowAfter)) {
			return true
		}
	}
	return false
}

func inferVictimType(ev ParsedHudEvent) string {
	if ev.VictimIsAir || ev.IsAirVerb {
		return "air"
	}
	return "ground"
}

// inferPolarityLocked attempts to resolve an event's faction polarity using:
// 1) Explicit hudmsg hints (you/enemy=true)
// 2) Known faction graph (knownFriendlies / knownEnemies)
// 3) Seed anchor #1: local player death
// 4) Seed anchor #2: matching friendly blue-dot disappearance in [t-4.5s, t+3.5s]
// 5) Seed anchor #3: local hud kill (when no friendly disappearance conflicts)
func (t *Tracker) inferPolarityLocked(ev ParsedHudEvent, eventTime time.Time, selfDeathTriggered, hudKillTriggered *bool) (ParsedEventKind, bool) {
	kKey := normPlayerKey(ev.KillerName)
	vKey := normPlayerKey(ev.VictimName)

	switch ev.Action {
	case ActionCrash:
		if ev.FactionHint == HintActorEnemy || t.isKnownEnemy(ev.VictimName) {
			if vKey != "" {
				t.knownEnemies[vKey] = true
			}
			return EventEnemyCrash, true
		}
		if ev.FactionHint == HintActorAlly || t.isKnownFriendly(ev.VictimName) {
			if vKey != "" {
				t.knownFriendlies[vKey] = true
			}
			return EventAllyCrash, true
		}
		return EventUnknown, false

	case ActionKill, ActionDamage:
		// Guard against obvious same-faction teamkill
		if kKey != "" && vKey != "" {
			if t.knownFriendlies[kKey] && t.knownFriendlies[vKey] {
				return EventUnknown, true // resolved as teamkill; ignore for enemy roster
			}
			if t.knownEnemies[kKey] && t.knownEnemies[vKey] {
				return EventUnknown, true
			}
		}

		// 1. Explicit hint from parser ("你被...", "你击毁...", enemy=true)
		if ev.FactionHint == HintKillerEnemy {
			t.markFriendlyEnemyPairLocked(ev.VictimName, ev.KillerName)
			if ev.Action == ActionKill {
				return EventEnemyKillAlly, true
			}
			return EventEnemyDamageAlly, true
		}
		if ev.FactionHint == HintKillerAlly {
			t.markFriendlyEnemyPairLocked(ev.KillerName, ev.VictimName)
			if ev.Action == ActionKill {
				return EventAllyKillEnemy, true
			}
			return EventAllyDamageEnemy, true
		}

		// 2. Existing faction graph propagation
		if t.isKnownFriendly(ev.VictimName) || t.isKnownEnemy(ev.KillerName) {
			t.markFriendlyEnemyPairLocked(ev.VictimName, ev.KillerName)
			if ev.Action == ActionKill {
				return EventEnemyKillAlly, true
			}
			return EventEnemyDamageAlly, true
		}
		if t.isKnownFriendly(ev.KillerName) || t.isKnownEnemy(ev.VictimName) {
			t.markFriendlyEnemyPairLocked(ev.KillerName, ev.VictimName)
			if ev.Action == ActionKill {
				return EventAllyKillEnemy, true
			}
			return EventAllyDamageEnemy, true
		}

		// 3. Seed anchor #1: local player death
		if ev.Action == ActionKill {
			sd := selfDeathTriggered != nil && *selfDeathTriggered
			if sd || t.hasRecentPlayerDisappearLocked(eventTime) {
				if selfDeathTriggered != nil {
					*selfDeathTriggered = false
				}
				t.markFriendlyEnemyPairLocked(ev.VictimName, ev.KillerName)
				return EventEnemyKillAlly, true
			}

			// 4. Seed anchor #2: friendly blue dot disappeared in [t - 4.5s, t + 3.5s]
			vType := inferVictimType(ev)
			if len(t.findDisappearCandidatesLocked(eventTime, vType)) > 0 {
				t.markFriendlyEnemyPairLocked(ev.VictimName, ev.KillerName)
				return EventEnemyKillAlly, true
			}

			// 5. Seed anchor #3: local hud kill (only when no friendly blue dot disappearance matched)
			if hudKillTriggered != nil && *hudKillTriggered {
				*hudKillTriggered = false
				t.markFriendlyEnemyPairLocked(ev.KillerName, ev.VictimName)
				return EventAllyKillEnemy, true
			}
		}
	}

	return EventUnknown, false
}

func (t *Tracker) resolvePendingWithNewDisappearLocked(now time.Time) bool {
	anyResolved := false
	for i := 0; i < len(t.pendingEvents); i++ {
		pe := t.pendingEvents[i]
		if pe.ev.Action != ActionKill {
			continue
		}
		// Only seed via blue-dot disappearance if within the [t - 4.5s, t + 3.5s] window
		if now.Sub(pe.eventTime) > matchWindowAfter {
			continue
		}
		if len(t.findDisappearCandidatesLocked(pe.eventTime, pe.victimType)) > 0 {
			t.markFriendlyEnemyPairLocked(pe.ev.VictimName, pe.ev.KillerName)
			t.pendingEvents = append(t.pendingEvents[:i], t.pendingEvents[i+1:]...)
			i--
			t.updateLogFactionLocked(pe.ev.HudID, pe.ev.RawMsg, string(EventEnemyKillAlly))
			evCopy := pe.ev
			evCopy.Kind = EventEnemyKillAlly
			if t.applyResolvedEventLocked(evCopy, pe.eventTime) {
				anyResolved = true
			}
			if t.backfillPendingEventsLocked() {
				anyResolved = true
			}
		}
	}
	return anyResolved
}

func (t *Tracker) backfillPendingEventsLocked() bool {
	anyChanged := false
	for {
		progressed := false
		var remaining []pendingFactionEvent
		for _, pe := range t.pendingEvents {
			kind, resolved := t.inferPolarityLocked(pe.ev, pe.eventTime, nil, nil)
			if !resolved {
				remaining = append(remaining, pe)
				continue
			}
			progressed = true
			if kind == EventUnknown {
				t.updateLogFactionLocked(pe.ev.HudID, pe.ev.RawMsg, "teamkill")
				continue
			}
			t.updateLogFactionLocked(pe.ev.HudID, pe.ev.RawMsg, string(kind))
			evCopy := pe.ev
			evCopy.Kind = kind
			if t.applyResolvedEventLocked(evCopy, pe.eventTime) {
				anyChanged = true
			}
		}
		t.pendingEvents = remaining
		if !progressed {
			break
		}
	}
	return anyChanged
}

func (t *Tracker) processParsedEventZeroPriorLocked(ev ParsedHudEvent, eventTime time.Time, selfDeathTriggered, hudKillTriggered *bool) bool {
	kind, resolved := t.inferPolarityLocked(ev, eventTime, selfDeathTriggered, hudKillTriggered)
	if !resolved {
		t.pendingEvents = append(t.pendingEvents, pendingFactionEvent{
			ev:         ev,
			eventTime:  eventTime,
			victimType: inferVictimType(ev),
		})
		if len(t.pendingEvents) > maxPendingEvents {
			t.pendingEvents = t.pendingEvents[len(t.pendingEvents)-maxPendingEvents:]
		}
		pushSampleRing(&t.unresolvedSamples, ev.RawMsg)
		return false
	}

	if kind == EventUnknown {
		t.updateLogFactionLocked(ev.HudID, ev.RawMsg, "teamkill")
	} else {
		t.updateLogFactionLocked(ev.HudID, ev.RawMsg, string(kind))
	}

	// Strictly backfill earlier pending events BEFORE applying the current event
	// so chronological kill/death order is preserved!
	changed := false
	if len(t.pendingEvents) > 0 {
		if t.backfillPendingEventsLocked() {
			changed = true
		}
	}

	if kind != EventUnknown {
		ev.Kind = kind
		if t.applyResolvedEventLocked(ev, eventTime) {
			changed = true
		}
	}
	// Run one more pass in case the current event unlocked remaining pending items
	if len(t.pendingEvents) > 0 {
		if t.backfillPendingEventsLocked() {
			changed = true
		}
	}
	return changed
}

func (t *Tracker) ensureEnemyLocked(name, vehicle string, isAir bool, now time.Time) *EnemyRecord {
	key := strings.TrimSpace(name)
	if key == "" {
		return nil
	}
	rec, exists := t.enemies[key]
	if !exists {
		rec = &EnemyRecord{
			ID:               key,
			Name:             key,
			VehiclesHistory:  []string{},
			KillChain:        []KillChainNode{},
			HistoryKillChain: []KillChainNode{},
		}
		t.enemies[key] = rec
	}

	cleanedVeh := CleanVehicleName(vehicle)
	if cleanedVeh != "" {
		// Respawn or vehicle switch: reset current life kill chain and append history
		if !rec.IsAlive || (rec.CurrentVehicle != "" && !strings.EqualFold(rec.CurrentVehicle, cleanedVeh)) {
			rec.CurrentLifeKills = 0
			rec.KillChain = []KillChainNode{}
		}
		rec.CurrentVehicle = cleanedVeh
		rec.IsAirUnit = isAir || IsAirVehicleName(cleanedVeh, t.airLookup)
		appendUniqueVehicle(&rec.VehiclesHistory, cleanedVeh)
	} else if isAir {
		rec.IsAirUnit = true
	}

	rec.IsAlive = true
	nowMs := now.UnixMilli()
	if nowMs >= rec.LastActionTimeMs {
		rec.LastActionTime = float64(now.UnixNano()) / 1e9
		rec.LastActionTimeMs = nowMs
	}
	return rec
}

func appendUniqueVehicle(list *[]string, veh string) {
	if veh == "" {
		return
	}
	for _, v := range *list {
		if strings.EqualFold(v, veh) {
			return
		}
	}
	*list = append(*list, veh)
}

func (t *Tracker) findNearestSpottedRefLocked(x, y float64, now time.Time) *SpottedRef {
	bestDist := 0.25
	var best *SpottedRef
	for _, sp := range t.spottedEnemies {
		dt := now.Sub(sp.seenAt)
		if dt < 0 {
			dt = -dt
		}
		if dt > 2*time.Second {
			continue
		}
		d := math.Hypot(sp.x-x, sp.y-y)
		if d <= bestDist {
			bestDist = d
			best = &SpottedRef{
				X:      sp.x,
				Y:      sp.y,
				TimeMs: sp.seenAt.UnixMilli(),
				Blink:  sp.blink,
			}
		}
	}
	return best
}

func (t *Tracker) findDisappearCandidatesLocked(killTime time.Time, unitType string) []int {
	collect := func(filterType bool) []int {
		var idxs []int
		for i, d := range t.disappearBuf {
			if d.matched {
				continue
			}
			if filterType && unitType != "" && d.unitType != "" && d.unitType != unitType {
				continue
			}
			if d.disappearedAt.Before(killTime.Add(-matchWindowBefore)) ||
				d.disappearedAt.After(killTime.Add(matchWindowAfter)) {
				continue
			}
			idxs = append(idxs, i)
		}
		return idxs
	}
	idxs := collect(true)
	if len(idxs) == 0 && unitType != "" {
		// Cross-domain fallback: e.g. unknown victim vehicle or air/ground icon mismatch
		idxs = collect(false)
	}
	return idxs
}

func (t *Tracker) convergeLowConfidenceNodesLocked(rec *EnemyRecord, anchorX, anchorY float64) {
	if rec == nil || len(rec.KillChain) == 0 {
		return
	}
	for i := range rec.KillChain {
		node := &rec.KillChain[i]
		if node.Confidence != "low" || len(node.Candidates) < 2 {
			continue
		}
		bestIdx := 0
		bestDist := math.MaxFloat64
		for ci, cand := range node.Candidates {
			d := math.Hypot(cand[0]-anchorX, cand[1]-anchorY)
			if d < bestDist {
				bestDist = d
				bestIdx = ci
			}
		}
		node.X = node.Candidates[bestIdx][0]
		node.Y = node.Candidates[bestIdx][1]
		node.Confidence = "converged"
		node.Candidates = nil
	}
	// Mirror convergence onto history nodes with matching TimeMs
	for hi := range rec.HistoryKillChain {
		hnode := &rec.HistoryKillChain[hi]
		if hnode.Confidence != "low" {
			continue
		}
		for _, kn := range rec.KillChain {
			if kn.TimeMs == hnode.TimeMs && kn.Confidence == "converged" {
				hnode.X = kn.X
				hnode.Y = kn.Y
				hnode.Confidence = "converged"
				hnode.Candidates = nil
				break
			}
		}
	}
}

func (t *Tracker) tryResolveKillNodeLocked(pk pendingEnemyKill, now time.Time) bool {
	rec, ok := t.enemies[pk.enemyID]
	if !ok || !rec.IsAlive {
		return true
	}
	cands := t.findDisappearCandidatesLocked(pk.killTime, pk.victimType)
	if len(cands) == 0 {
		return false
	}

	var node KillChainNode
	node.Time = float64(pk.killTime.UnixNano()) / 1e9
	node.TimeMs = pk.killTime.UnixMilli()
	node.VictimName = pk.victimName
	node.VictimVehicle = pk.victimVehicle

	if len(cands) == 1 {
		d := &t.disappearBuf[cands[0]]
		d.matched = true
		node.X = d.x
		node.Y = d.y
		node.Confidence = "high"
		t.convergeLowConfidenceNodesLocked(rec, node.X, node.Y)
		t.anchoredKills++
		nx, ny := node.X, node.Y
		t.updateLogCoordLocked(pk.hudID, "anchored_high", &nx, &ny)
	} else {
		var sx, sy float64
		pts := make([][2]float64, 0, len(cands))
		for _, ci := range cands {
			pt := t.disappearBuf[ci]
			sx += pt.x
			sy += pt.y
			pts = append(pts, [2]float64{pt.x, pt.y})
		}
		node.X = sx / float64(len(cands))
		node.Y = sy / float64(len(cands))
		node.Confidence = "low"
		node.Candidates = pts
		t.anchoredKills++
		nx, ny := node.X, node.Y
		t.updateLogCoordLocked(pk.hudID, "anchored_low", &nx, &ny)
	}

	rec.KillChain = append(rec.KillChain, node)
	rec.HistoryKillChain = append(rec.HistoryKillChain, node)
	if ref := t.findNearestSpottedRefLocked(node.X, node.Y, now); ref != nil {
		rec.LastSpottedRef = ref
	}
	return true
}

func (t *Tracker) applyResolvedEventLocked(ev ParsedHudEvent, eventTime time.Time) bool {
	switch ev.Kind {
	case EventEnemyKillAlly:
		rec := t.ensureEnemyLocked(ev.KillerName, ev.KillerVehicle, ev.KillerIsAir, eventTime)
		if rec == nil {
			return false
		}
		rec.Kills++
		rec.CurrentLifeKills++
		evMs := eventTime.UnixMilli()
		if evMs > rec.LastKillTimeMs {
			rec.LastKillTimeMs = evMs
		}

		victimType := inferVictimType(ev)
		victimVeh := CleanVehicleName(ev.VictimVehicle)
		if victimVeh == "" {
			victimVeh = ev.VictimName
		}

		pk := pendingEnemyKill{
			hudID:         ev.HudID,
			enemyID:       rec.ID,
			victimName:    ev.VictimName,
			victimVehicle: victimVeh,
			victimType:    victimType,
			killTime:      eventTime,
		}
		if !t.tryResolveKillNodeLocked(pk, eventTime) {
			t.updateLogCoordLocked(ev.HudID, "waiting", nil, nil)
			t.pendingKills = append(t.pendingKills, pk)
		}
		return true

	case EventEnemyDamageAlly:
		rec := t.ensureEnemyLocked(ev.KillerName, ev.KillerVehicle, ev.KillerIsAir, eventTime)
		return rec != nil

	case EventAllyKillEnemy, EventEnemyCrash:
		targetName := strings.TrimSpace(ev.VictimName)
		if targetName == "" {
			return false
		}
		rec, exists := t.enemies[targetName]
		if !exists {
			rec = &EnemyRecord{
				ID:               targetName,
				Name:             targetName,
				VehiclesHistory:  []string{},
				KillChain:        []KillChainNode{},
				HistoryKillChain: []KillChainNode{},
			}
			t.enemies[targetName] = rec
		}
		cleanedVeh := CleanVehicleName(ev.VictimVehicle)
		if cleanedVeh != "" {
			rec.CurrentVehicle = cleanedVeh
			rec.IsAirUnit = ev.VictimIsAir || IsAirVehicleName(cleanedVeh, t.airLookup)
			appendUniqueVehicle(&rec.VehiclesHistory, cleanedVeh)
		}
		rec.IsAlive = false
		rec.Deaths++
		rec.CurrentLifeKills = 0
		evMs := eventTime.UnixMilli()
		if evMs >= rec.LastActionTimeMs {
			rec.LastActionTime = float64(eventTime.UnixNano()) / 1e9
			rec.LastActionTimeMs = evMs
		}
		// Immediately extinguish active kill chain upon death/crash
		rec.KillChain = []KillChainNode{}

		keptPK := t.pendingKills[:0]
		for _, pk := range t.pendingKills {
			if pk.enemyID != rec.ID {
				keptPK = append(keptPK, pk)
			}
		}
		t.pendingKills = keptPK
		return true
	}
	return false
}

func enemyPriorityRank(r EnemyRecord) int {
	if r.IsAlive && r.IsAirUnit {
		return 0
	}
	if r.IsAlive && r.CurrentLifeKills >= 2 {
		return 1
	}
	if r.IsAlive {
		return 2
	}
	return 3
}

func (t *Tracker) appendRecentLogLocked(entry IntelLogEntry) {
	t.recentLogs = append(t.recentLogs, entry)
	if len(t.recentLogs) > maxRecentLogs {
		t.recentLogs = t.recentLogs[len(t.recentLogs)-maxRecentLogs:]
	}
}

func (t *Tracker) updateLogFactionLocked(hudID int, rawMsg string, factionStatus string) {
	for i := len(t.recentLogs) - 1; i >= 0; i-- {
		if (hudID > 0 && t.recentLogs[i].HudID == hudID) ||
			(hudID == 0 && t.recentLogs[i].RawMsg == rawMsg) {
			t.recentLogs[i].FactionStatus = factionStatus
			return
		}
	}
}

func (t *Tracker) updateLogCoordLocked(hudID int, coordStatus string, x, y *float64) {
	if hudID <= 0 {
		return
	}
	for i := len(t.recentLogs) - 1; i >= 0; i-- {
		if t.recentLogs[i].HudID == hudID {
			t.recentLogs[i].CoordStatus = coordStatus
			if x != nil && y != nil {
				xv, yv := *x, *y
				t.recentLogs[i].CoordX = &xv
				t.recentLogs[i].CoordY = &yv
			} else {
				t.recentLogs[i].CoordX = nil
				t.recentLogs[i].CoordY = nil
			}
			return
		}
	}
}

// Diagnostics returns lightweight in-memory diagnostics for /api/debug/intel_diag.
func (t *Tracker) Diagnostics() IntelDiagnostics {
	t.mu.Lock()
	defer t.mu.Unlock()

	unparsed := append([]string(nil), t.unparsedSamples...)
	unresolved := append([]string(nil), t.unresolvedSamples...)
	if unparsed == nil {
		unparsed = []string{}
	}
	if unresolved == nil {
		unresolved = []string{}
	}
	logs := make([]IntelLogEntry, len(t.recentLogs))
	copy(logs, t.recentLogs)

	return IntelDiagnostics{
		Enabled:                  t.enabled,
		MatchID:                  t.matchID,
		InMatch:                  t.inMatch,
		RawDmgReceived:           t.rawDmgReceived,
		ParsedEvents:             t.parsedEvents,
		AnchoredKillsCount:       t.anchoredKills,
		UnparsedSamples:          unparsed,
		UnresolvedFactionSamples: unresolved,
		RecentLogs:               logs,
		KnownFriendliesCount:     len(t.knownFriendlies),
		KnownEnemiesCount:        len(t.knownEnemies),
		PendingEventsCount:       len(t.pendingEvents),
		TrackedAlliesCount:       len(t.tracks),
		DisappearBufCount:        len(t.disappearBuf),
	}
}

// FormatPendingSummary returns a concise debug string (unused in hot path).
func formatPendingSummary(ev ParsedHudEvent) string {
	return fmt.Sprintf("%s:%s->%s", ev.Action, ev.KillerName, ev.VictimName)
}

// Snapshot returns an immutable copy of the current enemy roster and metadata, sorted by threat priority.
func (t *Tracker) Snapshot(now time.Time) IntelSnapshot {
	t.mu.Lock()
	defer t.mu.Unlock()

	if now.IsZero() {
		now = time.Now()
	}

	if !t.enabled {
		return IntelSnapshot{
			Enabled:     false,
			Version:     t.version,
			MatchID:     t.matchID,
			InMatch:     t.inMatch,
			UpdatedAtMs: now.UnixMilli(),
			Enemies:     []EnemyRecord{},
		}
	}

	out := make([]EnemyRecord, 0, len(t.enemies))
	activeAir := 0
	activeAlive := 0
	for _, rec := range t.enemies {
		cp := *rec
		cp.VehiclesHistory = append([]string(nil), rec.VehiclesHistory...)
		cp.KillChain = append([]KillChainNode(nil), rec.KillChain...)
		cp.HistoryKillChain = append([]KillChainNode(nil), rec.HistoryKillChain...)
		if rec.LastSpottedRef != nil {
			sp := *rec.LastSpottedRef
			cp.LastSpottedRef = &sp
		}
		if cp.IsAlive {
			activeAlive++
			if cp.IsAirUnit {
				activeAir++
			}
		}
		out = append(out, cp)
	}

	sort.SliceStable(out, func(i, j int) bool {
		ri := enemyPriorityRank(out[i])
		rj := enemyPriorityRank(out[j])
		if ri != rj {
			return ri < rj
		}
		if out[i].CurrentLifeKills != out[j].CurrentLifeKills {
			return out[i].CurrentLifeKills > out[j].CurrentLifeKills
		}
		if out[i].Kills != out[j].Kills {
			return out[i].Kills > out[j].Kills
		}
		if out[i].LastActionTimeMs != out[j].LastActionTimeMs {
			return out[i].LastActionTimeMs > out[j].LastActionTimeMs
		}
		return out[i].Name < out[j].Name
	})

	var mockObjsCp []map[string]any
	if t.mockActive && len(t.mockObjects) > 0 {
		mockObjsCp = make([]map[string]any, 0, len(t.mockObjects))
		for _, o := range t.mockObjects {
			m := make(map[string]any, len(o))
			for k, v := range o {
				m[k] = v
			}
			mockObjsCp = append(mockObjsCp, m)
		}
	}

	return IntelSnapshot{
		Enabled:            true,
		Version:            t.version,
		MatchID:            t.matchID,
		InMatch:            t.inMatch,
		UpdatedAtMs:        now.UnixMilli(),
		RawDmgReceived:     t.rawDmgReceived,
		ParsedEvents:       t.parsedEvents,
		PendingEventsCount: len(t.pendingEvents),
		MockActive:         t.mockActive,
		MockStage:          t.mockStage,
		MockProgress:       t.mockProgress,
		MockObjects:        mockObjsCp,
		ActiveAirCount:     activeAir,
		ActiveAliveCount:   activeAlive,
		Enemies:            out,
	}
}
