package offlinedata

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type rawSector struct {
	AngleDeg int     `json:"angle_deg"`
	RMaxM    float64 `json:"r_max_m"`
	RNezM    float64 `json:"r_nez_m"`
	RMinM    float64 `json:"r_min_m"`
}

type rawGridPoint struct {
	AltM       float64     `json:"alt_m"`
	LaunchMach float64     `json:"launch_mach"`
	Sectors    []rawSector `json:"sectors"`
}

type rawEnvelopeFile struct {
	MissileID    string         `json:"missile_id"`
	NameEn       string         `json:"name_en"`
	NameZh       string         `json:"name_zh"`
	GuidanceType string         `json:"guidance_type"`
	AllAspect    bool           `json:"all_aspect"`
	HasIRCCM     bool           `json:"has_irccm"`
	HasDL        bool           `json:"has_dl"`
	HasIOG       bool           `json:"has_iog"`
	Envelopes    []rawGridPoint `json:"envelopes"`

	alts  []float64
	machs []float64
	grid  [][]*rawGridPoint // [altIdx][machIdx]
}

// LookupAircraftMissiles resolves an 8111 aircraft type to its offline missile list.
func (s *Store) LookupAircraftMissiles(rawModel string) (*AircraftMissileEntry, bool) {
	snap := s.cur()
	if snap == nil || len(snap.acMissilesByKey) == 0 {
		return nil, false
	}
	low := strings.ToLower(cleanText(rawModel))
	if low == "" {
		return nil, false
	}
	if e, ok := snap.acMissilesByKey[low]; ok {
		return e, true
	}
	nk := NormalizeKey(low)
	if nk == "" {
		return nil, false
	}
	if e, ok := snap.acMissilesByKey[nk]; ok {
		return e, true
	}
	stripped := stripCountryPrefix(nk)
	if stripped != nk {
		if e, ok := snap.acMissilesByKey[stripped]; ok {
			return e, true
		}
	}
	if len(nk) < 4 {
		return nil, false
	}
	for _, k := range snap.acMissileKeys {
		if len(k) < 4 {
			continue
		}
		if strings.HasPrefix(nk, k+"_") || strings.HasPrefix(k, nk+"_") {
			return snap.acMissilesByKey[k], true
		}
	}
	return nil, false
}

// ListMissiles returns a copy of all indexed missiles.
func (s *Store) ListMissiles() []MissileMeta {
	snap := s.cur()
	if snap == nil {
		return nil
	}
	out := make([]MissileMeta, len(snap.missilesList))
	copy(out, snap.missilesList)
	return out
}

// GetMissileMeta returns metadata for a single missile_id.
func (s *Store) GetMissileMeta(missileID string) (MissileMeta, bool) {
	snap := s.cur()
	if snap == nil {
		return MissileMeta{}, false
	}
	m, ok := snap.missilesByID[strings.ToLower(cleanText(missileID))]
	return m, ok
}

// PickDefaultMissileID selects the primary air-to-air missile (ARH > SARH > IR, then longest range).
func (s *Store) PickDefaultMissileID(entry *AircraftMissileEntry) string {
	if entry == nil || len(entry.Missiles) == 0 {
		return ""
	}
	rankGuidance := func(g string) int {
		switch strings.ToUpper(strings.TrimSpace(g)) {
		case "ARH":
			return 3
		case "SARH":
			return 2
		case "IR":
			return 1
		default:
			return 0
		}
	}
	bestID := entry.Missiles[0].ID
	bestRank := -1
	bestRange := -1.0
	for _, m := range entry.Missiles {
		rk := rankGuidance(m.GuidanceType)
		rng := 0.0
		if meta, ok := s.GetMissileMeta(m.ID); ok {
			rng = meta.SlM09HeadRMaxM
		}
		if rk > bestRank || (rk == bestRank && rng > bestRange) {
			bestRank = rk
			bestRange = rng
			bestID = m.ID
		}
	}
	return bestID
}

func (s *Store) getEnvelopeFile(missileID string) (*rawEnvelopeFile, bool) {
	mid := strings.ToLower(cleanText(missileID))
	if mid == "" {
		return nil, false
	}
	s.envMu.RLock()
	if cached, ok := s.envelopeCache[mid]; ok {
		s.envMu.RUnlock()
		return cached, true
	}
	s.envMu.RUnlock()

	fname := "envelope_" + mid + ".json"
	if snap := s.cur(); snap != nil {
		if meta, ok := snap.missilesByID[mid]; ok && meta.EnvelopeFile != "" {
			fname = meta.EnvelopeFile
		}
	}
	raw, err := os.ReadFile(filepath.Join(s.dataDir, fname))
	if err != nil {
		return nil, false
	}
	var env rawEnvelopeFile
	if err := json.Unmarshal(raw, &env); err != nil || len(env.Envelopes) == 0 {
		return nil, false
	}
	env.MissileID = strings.ToLower(cleanText(env.MissileID))
	if env.MissileID == "" {
		env.MissileID = mid
	}
	env.NameEn = cleanText(env.NameEn)
	env.NameZh = cleanText(env.NameZh)
	env.GuidanceType = strings.ToUpper(cleanText(env.GuidanceType))

	altSet := map[float64]bool{}
	machSet := map[float64]bool{}
	for i := range env.Envelopes {
		altSet[env.Envelopes[i].AltM] = true
		machSet[env.Envelopes[i].LaunchMach] = true
	}
	env.alts = make([]float64, 0, len(altSet))
	for a := range altSet {
		env.alts = append(env.alts, a)
	}
	sort.Float64s(env.alts)

	env.machs = make([]float64, 0, len(machSet))
	for m := range machSet {
		env.machs = append(env.machs, m)
	}
	sort.Float64s(env.machs)

	env.grid = make([][]*rawGridPoint, len(env.alts))
	for i := range env.grid {
		env.grid[i] = make([]*rawGridPoint, len(env.machs))
	}
	for i := range env.Envelopes {
		pt := &env.Envelopes[i]
		ai := sort.SearchFloat64s(env.alts, pt.AltM)
		mi := sort.SearchFloat64s(env.machs, pt.LaunchMach)
		if ai < len(env.alts) && mi < len(env.machs) {
			env.grid[ai][mi] = pt
		}
	}

	s.envMu.Lock()
	s.envelopeCache[mid] = &env
	s.envMu.Unlock()
	return &env, true
}

func findBracket(axis []float64, val float64) (i0, i1 int, frac float64) {
	n := len(axis)
	if n <= 1 || val <= axis[0] {
		return 0, 0, 0
	}
	if val >= axis[n-1] {
		return n - 1, n - 1, 0
	}
	idx := sort.SearchFloat64s(axis, val)
	if idx == 0 {
		return 0, 0, 0
	}
	if axis[idx] == val {
		return idx, idx, 0
	}
	lo, hi := idx-1, idx
	span := axis[hi] - axis[lo]
	if span <= 1e-9 {
		return lo, lo, 0
	}
	return lo, hi, (val - axis[lo]) / span
}

// InterpolateEnvelope bilinearly interpolates the 24-sector missile envelope
// across altitude (altM) and launch Mach number (mach).
func (s *Store) InterpolateEnvelope(missileID string, altM, mach float64, role string) (*PhysicsEnvelope, bool) {
	env, ok := s.getEnvelopeFile(missileID)
	if !ok || len(env.alts) == 0 || len(env.machs) == 0 {
		return nil, false
	}
	if mach <= 0 {
		mach = 0.85
	}
	if role != "threat" {
		role = "own"
	}

	a0, a1, fa := findBracket(env.alts, altM)
	m0, m1, fm := findBracket(env.machs, mach)

	p00 := env.grid[a0][m0]
	p10 := env.grid[a1][m0]
	p01 := env.grid[a0][m1]
	p11 := env.grid[a1][m1]
	if p00 == nil {
		p00 = &env.Envelopes[0]
	}
	if p10 == nil {
		p10 = p00
	}
	if p01 == nil {
		p01 = p00
	}
	if p11 == nil {
		p11 = p01
	}

	nSec := len(p00.Sectors)
	sectors := make([]SectorPoint, nSec)
	var headMax, headNez int

	for i := 0; i < nSec; i++ {
		s00 := p00.Sectors[i]
		s10 := p10.Sectors[i]
		s01 := p01.Sectors[i]
		s11 := p11.Sectors[i]

		bilerp := func(v00, v10, v01, v11 float64) float64 {
			c0 := v00 + (v10-v00)*fa
			c1 := v01 + (v11-v01)*fa
			return math.Round(c0 + (c1-c0)*fm)
		}
		rMax := bilerp(s00.RMaxM, s10.RMaxM, s01.RMaxM, s11.RMaxM)
		rNez := bilerp(s00.RNezM, s10.RNezM, s01.RNezM, s11.RNezM)
		rMin := bilerp(s00.RMinM, s10.RMinM, s01.RMinM, s11.RMinM)

		sectors[i] = SectorPoint{
			AngleDeg: s00.AngleDeg,
			RMaxM:    rMax,
			RNezM:    rNez,
			RMinM:    rMin,
		}
		if s00.AngleDeg == 0 {
			headMax = int(rMax)
			headNez = int(rNez)
		}
	}

	disp := env.NameEn
	if disp == "" {
		disp = env.NameZh
	}
	if disp == "" {
		disp = env.MissileID
	}

	return &PhysicsEnvelope{
		MissileID:    env.MissileID,
		NameEn:       env.NameEn,
		NameZh:       env.NameZh,
		DisplayName:  disp,
		GuidanceType: env.GuidanceType,
		AllAspect:    env.AllAspect,
		HasIRCCM:     env.HasIRCCM,
		HasDL:        env.HasDL,
		HasIOG:       env.HasIOG,
		Role:         role,
		AltM:         math.Round(altM),
		Mach:         math.Round(mach*100) / 100,
		HeadOnRMaxM:  headMax,
		HeadOnRNezM:  headNez,
		Sectors:      sectors,
	}, true
}
