package offlinedata

import (
	"sort"
	"strings"
	"unicode"
)

// LookupAircraft resolves an 8111 indicators.type string to an offline AircraftSpec.
func (s *Store) LookupAircraft(rawType string) (*AircraftSpec, bool) {
	snap := s.cur()
	if snap == nil || len(snap.aircraftByKey) == 0 {
		return nil, false
	}
	low := strings.ToLower(cleanText(rawType))
	if low == "" {
		return nil, false
	}
	if spec, ok := snap.aircraftByKey[low]; ok {
		return spec, true
	}
	nk := NormalizeKey(low)
	if nk == "" {
		return nil, false
	}
	if spec, ok := snap.aircraftByKey[nk]; ok {
		return spec, true
	}
	stripped := stripCountryPrefix(nk)
	if stripped != nk {
		if spec, ok := snap.aircraftByKey[stripped]; ok {
			return spec, true
		}
	}

	// Longest boundary-safe prefix/substring fallback for long model IDs (avoid short placeholders).
	if len(nk) < 4 {
		return nil, false
	}
	for _, k := range snap.aircraftKeys {
		if len(k) < 4 {
			continue
		}
		if strings.HasPrefix(nk, k+"_") || strings.HasPrefix(k, nk+"_") {
			return snap.aircraftByKey[k], true
		}
	}
	return nil, false
}

// AircraftSearchItem summarizes an aircraft entry for the frontend searchable selector.
type AircraftSearchItem struct {
	ModelKey      string  `json:"model_key"`
	RawID         string  `json:"raw_id"`
	NameEn        string  `json:"name_en"`
	NameZh        string  `json:"name_zh"`
	Country       string  `json:"country"`
	Role          string  `json:"role"`
	BrRB          float64 `json:"br_rb"`
	MissileCount  int     `json:"missile_count"`
	IronBombCount int     `json:"iron_bomb_count"`
}

// AircraftMissileDetail describes one legal air-to-air missile for an aircraft.
type AircraftMissileDetail struct {
	ID               string  `json:"id"`
	NameEn           string  `json:"name_en"`
	NameZh           string  `json:"name_zh"`
	GuidanceType     string  `json:"guidance_type"`
	AllAspect        bool    `json:"all_aspect"`
	HasIRCCM         bool    `json:"has_irccm"`
	SlM09HeadRMaxM   float64 `json:"sl_m09_head_r_max_m"`
	Hi6kM11HeadRMaxM float64 `json:"hi6k_m11_head_r_max_m"`
}

func stripSearchSymbols(raw string) string {
	s := strings.ToLower(cleanText(raw))
	if s == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range s {
		if r >= 0xE000 && r <= 0xF8FF {
			// Skip War Thunder private-use nation/premium icons
			continue
		}
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

var chineseAircraftAliases = []struct {
	zhPrefix string
	tokens   []string
	country  string
}{
	{"歼", []string{"j", "歼"}, "china"},
	{"苏", []string{"su", "苏"}, ""},
	{"米格", []string{"mig", "米格"}, ""},
	{"大黄蜂", []string{"fa18", "f18"}, ""},
	{"战隼", []string{"f16"}, ""},
	{"雄猫", []string{"f14"}, ""},
	{"鬼怪", []string{"f4"}, ""},
	{"幻影", []string{"mirage"}, ""},
	{"阵风", []string{"rafale"}, ""},
	{"台风", []string{"typhoon", "ef2000"}, ""},
	{"鹰狮", []string{"jas39", "gripen"}, ""},
}

func aircraftSearchTokens(spec *AircraftSpec) []string {
	raws := make([]string, 0, 4+len(spec.Aliases))
	raws = append(raws, spec.NameEn, spec.NameZh, spec.ModelKey, spec.RawID)
	raws = append(raws, spec.Aliases...)

	seen := make(map[string]struct{}, len(raws)*2)
	tokens := make([]string, 0, len(raws)*2)
	addTok := func(t string) {
		if t == "" {
			return
		}
		if _, ok := seen[t]; !ok {
			seen[t] = struct{}{}
			tokens = append(tokens, t)
		}
	}
	for _, r := range raws {
		st := stripSearchSymbols(r)
		if st == "" {
			continue
		}
		addTok(st)
		// Normalize F/A-18 -> fa18... AND f18... so "F18" matches "F/A-18C Late"
		if strings.HasPrefix(st, "fa18") {
			addTok("f18" + st[4:])
		}
	}
	return tokens
}

func scoreAircraftMatch(spec *AircraftSpec, qRaw, qStrip string, missileCount int) (int, bool) {
	if qStrip == "" {
		score := spec.BrRB
		if missileCount > 0 {
			score += 20
		}
		if strings.Contains(strings.ToLower(spec.ModelKey), "killstreak") {
			score -= 50
		}
		return int(score * 10), true
	}

	tokens := aircraftSearchTokens(spec)
	bestTier := 0
	for _, tok := range tokens {
		if tok == qStrip {
			if bestTier < 120 {
				bestTier = 120
			}
			break
		}
		if strings.HasPrefix(tok, qStrip) {
			if bestTier < 85 {
				bestTier = 85
			}
		} else if strings.Contains(tok, qStrip) {
			if bestTier < 35 {
				bestTier = 35
			}
		}
	}

	// Chinese aviation alias expansion (e.g. "歼" -> J-series, "苏" -> Su-series)
	if bestTier == 0 {
		for _, al := range chineseAircraftAliases {
			if strings.Contains(qRaw, al.zhPrefix) {
				if al.country != "" && spec.Country != al.country {
					continue
				}
				rem := stripSearchSymbols(strings.ReplaceAll(qRaw, al.zhPrefix, ""))
				for _, pt := range al.tokens {
					target := pt + rem
					for _, tok := range tokens {
						if tok == target {
							if bestTier < 110 {
								bestTier = 110
							}
						} else if strings.HasPrefix(tok, target) {
							if bestTier < 80 {
								bestTier = 80
							}
						}
					}
				}
			}
		}
	}

	if bestTier == 0 {
		return 0, false
	}

	score := float64(bestTier) + spec.BrRB*1.5
	if missileCount > 0 {
		score += 15
	}
	mkLow := strings.ToLower(spec.ModelKey)
	if strings.Contains(mkLow, "killstreak") || strings.Contains(mkLow, "missile_test") {
		score -= 55
	}
	return int(score * 10), true
}

// SearchAircraft searches offline aircraft_specs by Chinese/English name, model_key, raw_id, or aliases.
// Performs symbol-stripped fuzzy matching (F18 -> F/A-18C, F4S -> F-4S, J10 -> J-10A) and relevance ranking.
func (s *Store) SearchAircraft(q string, fixedWingOnly bool, limit int) []AircraftSearchItem {
	snap := s.cur()
	if snap == nil || len(snap.aircraftList) == 0 {
		return nil
	}
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	qLow := strings.ToLower(cleanText(q))
	qStrip := stripSearchSymbols(qLow)

	type scoredItem struct {
		item  AircraftSearchItem
		score int
	}
	matches := make([]scoredItem, 0, 64)
	for _, spec := range snap.aircraftList {
		if spec == nil {
			continue
		}
		if fixedWingOnly && spec.Category != "" && spec.Category != "fixed_wing" {
			continue
		}
		mCnt := 0
		if acM, ok := s.LookupAircraftMissiles(spec.ModelKey); ok && acM != nil {
			mCnt = len(acM.Missiles)
		}
		ironBombs, _ := s.ResolveIronBombOptionsForAircraft(spec.ModelKey)
		sc, matched := scoreAircraftMatch(spec, qLow, qStrip, mCnt)
		if !matched {
			continue
		}
		matches = append(matches, scoredItem{
			score: sc,
			item: AircraftSearchItem{
				ModelKey:      spec.ModelKey,
				RawID:         spec.RawID,
				NameEn:        spec.NameEn,
				NameZh:        spec.NameZh,
				Country:       spec.Country,
				Role:          spec.Role,
				BrRB:          spec.BrRB,
				MissileCount:  mCnt,
				IronBombCount: len(ironBombs),
			},
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		if matches[i].item.BrRB != matches[j].item.BrRB {
			return matches[i].item.BrRB > matches[j].item.BrRB
		}
		return matches[i].item.ModelKey < matches[j].item.ModelKey
	})

	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]AircraftSearchItem, len(matches))
	for i := range matches {
		out[i] = matches[i].item
	}
	return out
}

// GetAircraftMissileDetails returns the AircraftSpec and all legal air-to-air missiles for a model.
func (s *Store) GetAircraftMissileDetails(rawModel string) (*AircraftSpec, []AircraftMissileDetail) {
	if s == nil {
		return nil, nil
	}
	spec, _ := s.LookupAircraft(rawModel)
	lookupKey := rawModel
	if spec != nil && spec.ModelKey != "" {
		lookupKey = spec.ModelKey
	}
	acM, ok := s.LookupAircraftMissiles(lookupKey)
	if !ok && spec != nil && spec.RawID != "" {
		acM, ok = s.LookupAircraftMissiles(spec.RawID)
	}
	if !ok || acM == nil {
		return spec, nil
	}
	details := make([]AircraftMissileDetail, 0, len(acM.Missiles))
	for _, m := range acM.Missiles {
		d := AircraftMissileDetail{
			ID:           m.ID,
			NameEn:       m.NameEn,
			NameZh:       m.NameZh,
			GuidanceType: m.GuidanceType,
		}
		if meta, okMeta := s.GetMissileMeta(m.ID); okMeta {
			if d.NameEn == "" {
				d.NameEn = meta.NameEn
			}
			if d.NameZh == "" {
				d.NameZh = meta.NameZh
			}
			if d.GuidanceType == "" {
				d.GuidanceType = meta.GuidanceType
			}
			d.AllAspect = meta.AllAspect
			d.HasIRCCM = meta.HasIRCCM
			d.SlM09HeadRMaxM = meta.SlM09HeadRMaxM
			d.Hi6kM11HeadRMaxM = meta.Hi6kM11HeadRMaxM
		}
		details = append(details, d)
	}
	return spec, details
}
