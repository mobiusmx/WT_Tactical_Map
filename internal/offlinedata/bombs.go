package offlinedata

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"unicode"
)

// GetBombSpec returns aerodynamic/explosive parameters for a single bomb_id.
func (s *Store) GetBombSpec(bombID string) (BombSpec, bool) {
	snap := s.cur()
	if snap == nil {
		return BombSpec{}, false
	}
	b, ok := snap.bombsByID[strings.ToLower(cleanText(bombID))]
	return b, ok
}

// ListBombs returns a copy of deduplicated indexed bombs sorted by bomb_id.
func (s *Store) ListBombs() []BombSpec {
	snap := s.cur()
	if snap == nil {
		return nil
	}
	src := snap.bombsUniqueList
	if len(src) == 0 {
		src = snap.bombsList
	}
	out := make([]BombSpec, len(src))
	copy(out, src)
	return out
}

func bombDragKind(spec BombSpec) string {
	if strings.EqualFold(spec.Category, "retarded") || (spec.BrakeCxK != nil && *spec.BrakeCxK >= 1.0) {
		return "retarded"
	}
	if strings.EqualFold(spec.Category, "guided") {
		return "guided"
	}
	if spec.CaliberM > 0 && spec.LengthM > 0 && (spec.LengthM/spec.CaliberM) >= 6.5 {
		return "low_drag"
	}
	low := strings.ToLower(spec.BombID + " " + spec.NameEn)
	if strings.Contains(low, "ldgp") || strings.Contains(low, "mk_82") || strings.Contains(low, "mk_83") || strings.Contains(low, "mk_84") {
		return "low_drag"
	}
	return "conventional"
}

func canonicalBombDedupKey(spec BombSpec) string {
	name := cleanText(spec.NameZh)
	if name == "" {
		name = cleanText(spec.NameEn)
	}
	if name == "" {
		name = cleanText(spec.BombID)
	}
	normName := strings.ToLower(strings.Join(strings.Fields(name), " "))
	massKg := int(math.Round(spec.MassKg))
	return fmt.Sprintf("%s|%d|%s", normName, massKg, bombDragKind(spec))
}

func canonicalBombIDScore(spec BombSpec) int {
	id := strings.ToLower(strings.TrimSpace(spec.BombID))
	score := 0
	for _, suf := range []string{
		"_cone_90", "_cone_45", "_90", "_45", "_vert", "_ang45",
		"_87", "_stuka", "_china", "_wasserbombe", "_mortar", "_short_fin", "_cone",
	} {
		if strings.HasSuffix(id, suf) || strings.Contains(id, suf+"_") {
			score -= 50
			break
		}
	}
	if len(id) >= 2 && id[len(id)-1] == 'x' && id[len(id)-2] >= '0' && id[len(id)-2] <= '9' {
		score -= 50
	}
	if strings.HasPrefix(id, "us_") && strings.Contains(id, "_ldgp") {
		score += 30
	} else if strings.Contains(id, "_samp_") {
		score -= 15
	}
	if strings.HasPrefix(id, "bomb_") || strings.Contains(id, "_depth_charge_") {
		score -= 10
	}
	return score
}

func dedupBombSpecs(list []BombSpec) []BombSpec {
	if len(list) == 0 {
		return nil
	}
	bestByKey := make(map[string]BombSpec, len(list))
	order := make([]string, 0, len(list))
	for _, b := range list {
		k := canonicalBombDedupKey(b)
		prev, exists := bestByKey[k]
		if !exists {
			bestByKey[k] = b
			order = append(order, k)
			continue
		}
		sb := canonicalBombIDScore(b)
		sp := canonicalBombIDScore(prev)
		if sb > sp || (sb == sp && (len(b.BombID) < len(prev.BombID) || (len(b.BombID) == len(prev.BombID) && b.BombID < prev.BombID))) {
			bestByKey[k] = b
		}
	}
	out := make([]BombSpec, 0, len(order))
	for _, k := range order {
		out = append(out, bestByKey[k])
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].BombID < out[j].BombID
	})
	return out
}

func compactBombSearchText(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for _, r := range strings.ToLower(s) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func bombCategoryRank(cat string) int {
	switch strings.ToLower(strings.TrimSpace(cat)) {
	case "conventional":
		return 0
	case "retarded":
		return 1
	case "guided":
		return 2
	default:
		return 3
	}
}

// SearchBombs filters deduplicated bombs by case-insensitive substring or symbol-stripped fuzzy query and optional category.
// category="iron" matches both conventional and retarded iron bombs (excluding guided munitions).
func (s *Store) SearchBombs(query, category string, limit int) []BombSpec {
	snap := s.cur()
	if snap == nil {
		return nil
	}
	src := snap.bombsUniqueList
	if len(src) == 0 {
		src = snap.bombsList
	}
	if len(src) == 0 {
		return nil
	}
	q := strings.ToLower(cleanText(query))
	compactQ := compactBombSearchText(q)
	cat := strings.ToLower(cleanText(category))
	type scoredBomb struct {
		spec  BombSpec
		score int
	}
	matches := make([]scoredBomb, 0, len(src))
	for _, b := range src {
		if cat == "iron" {
			if b.Category != "conventional" && b.Category != "retarded" {
				continue
			}
		} else if cat != "" && b.Category != cat {
			continue
		}
		score := 0
		if q != "" {
			hay := strings.ToLower(b.BombID + " " + b.NameEn + " " + b.NameZh)
			direct := strings.Contains(hay, q)
			compactHit := false
			if compactQ != "" {
				cID := compactBombSearchText(b.BombID)
				cEn := compactBombSearchText(b.NameEn)
				cZh := compactBombSearchText(b.NameZh)
				compactHit = strings.Contains(cID, compactQ) || strings.Contains(cEn, compactQ) || strings.Contains(cZh, compactQ)
				if cID == compactQ || cEn == compactQ {
					score += 4
				} else if strings.HasPrefix(cID, compactQ) || strings.HasPrefix(cEn, compactQ) {
					score += 2
				}
			}
			if !direct && !compactHit {
				continue
			}
			if direct {
				score += 1
			}
		}
		matches = append(matches, scoredBomb{spec: b, score: score})
	}
	if q != "" {
		sort.SliceStable(matches, func(i, j int) bool {
			ri := bombCategoryRank(matches[i].spec.Category)
			rj := bombCategoryRank(matches[j].spec.Category)
			if ri != rj {
				return ri < rj
			}
			if matches[i].score != matches[j].score {
				return matches[i].score > matches[j].score
			}
			if matches[i].spec.MassKg != matches[j].spec.MassKg {
				return matches[i].spec.MassKg > matches[j].spec.MassKg
			}
			return matches[i].spec.BombID < matches[j].spec.BombID
		})
	}
	out := make([]BombSpec, 0, len(matches))
	for _, m := range matches {
		out = append(out, m.spec)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// LookupAircraftBombs resolves an 8111 aircraft type or model_key to its offline bomb loadout entry.
func (s *Store) LookupAircraftBombs(rawModel string) (*AircraftBombEntry, bool) {
	snap := s.cur()
	if snap == nil || len(snap.acBombsByKey) == 0 {
		return nil, false
	}
	lookupExact := func(cand string) (*AircraftBombEntry, bool) {
		low := strings.ToLower(cleanText(cand))
		if low == "" {
			return nil, false
		}
		if e, ok := snap.acBombsByKey[low]; ok {
			return e, true
		}
		nk := NormalizeKey(low)
		if nk == "" {
			return nil, false
		}
		if e, ok := snap.acBombsByKey[nk]; ok {
			return e, true
		}
		stripped := stripCountryPrefix(nk)
		if stripped != nk {
			if e, ok := snap.acBombsByKey[stripped]; ok {
				return e, true
			}
		}
		return nil, false
	}

	if e, ok := lookupExact(rawModel); ok {
		return e, true
	}

	// If rawModel maps to a known AircraftSpec, only match its own canonical keys/aliases (never prefix-match onto killstreak/other submodels).
	if spec, ok := s.LookupAircraft(rawModel); ok && spec != nil {
		cands := make([]string, 0, 2+len(spec.Aliases))
		cands = append(cands, spec.ModelKey, spec.RawID)
		cands = append(cands, spec.Aliases...)
		for _, c := range cands {
			if e, found := lookupExact(c); found {
				return e, true
			}
		}
		return nil, false
	}

	nk := NormalizeKey(strings.ToLower(cleanText(rawModel)))
	if len(nk) < 4 {
		return nil, false
	}
	allowSpecial := strings.Contains(nk, "killstreak") || strings.Contains(nk, "missile_test")
	for _, k := range snap.acBombKeys {
		if len(k) < 4 {
			continue
		}
		if !allowSpecial && (strings.Contains(k, "killstreak") || strings.Contains(k, "missile_test")) {
			continue
		}
		if strings.HasPrefix(nk, k+"_") || strings.HasPrefix(k, nk+"_") {
			return snap.acBombsByKey[k], true
		}
	}
	return nil, false
}

func pickDefaultBombIDFromSpecs(specs []BombSpec) string {
	if len(specs) == 0 {
		return ""
	}
	rankCat := func(c string) int {
		switch strings.ToLower(strings.TrimSpace(c)) {
		case "conventional":
			return 3
		case "retarded":
			return 2
		case "guided":
			return 1
		default:
			return 0
		}
	}
	bestID := specs[0].BombID
	bestRank := -1
	bestMass := -1.0
	for _, b := range specs {
		rk := rankCat(b.Category)
		if rk > bestRank || (rk == bestRank && b.MassKg > bestMass) {
			bestRank = rk
			bestMass = b.MassKg
			bestID = b.BombID
		}
	}
	return bestID
}

// PickDefaultBombID selects the primary iron bomb (conventional > retarded > guided, then heaviest mass).
func (s *Store) PickDefaultBombID(entry *AircraftBombEntry) string {
	if entry == nil || len(entry.Bombs) == 0 {
		return ""
	}
	rankCat := func(c string) int {
		switch strings.ToLower(strings.TrimSpace(c)) {
		case "conventional":
			return 3
		case "retarded":
			return 2
		case "guided":
			return 1
		default:
			return 0
		}
	}
	bestID := entry.Bombs[0].ID
	bestRank := -1
	bestMass := -1.0
	for _, b := range entry.Bombs {
		rk := rankCat(b.Category)
		mass := 0.0
		if spec, ok := s.GetBombSpec(b.ID); ok {
			mass = spec.MassKg
			if rk == 0 {
				rk = rankCat(spec.Category)
			}
		}
		if rk > bestRank || (rk == bestRank && mass > bestMass) {
			bestRank = rk
			bestMass = mass
			bestID = b.ID
		}
	}
	return bestID
}

// ResolveBombOptionsForAircraft returns deduplicated enriched BombSpec options and default bomb_id for an aircraft.
func (s *Store) ResolveBombOptionsForAircraft(rawModel string) ([]BombSpec, string) {
	if s == nil {
		return nil, ""
	}
	entry, ok := s.LookupAircraftBombs(rawModel)
	if !ok || entry == nil || len(entry.Bombs) == 0 {
		return nil, ""
	}
	raw := make([]BombSpec, 0, len(entry.Bombs))
	seen := make(map[string]bool, len(entry.Bombs))
	for _, ref := range entry.Bombs {
		if ref.ID == "" || seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		if spec, found := s.GetBombSpec(ref.ID); found {
			raw = append(raw, spec)
		}
	}
	out := dedupBombSpecs(raw)
	if len(out) == 0 {
		return nil, ""
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			order := map[string]int{"conventional": 0, "retarded": 1, "guided": 2}
			return order[out[i].Category] < order[out[j].Category]
		}
		if out[i].MassKg != out[j].MassKg {
			return out[i].MassKg > out[j].MassKg
		}
		return out[i].BombID < out[j].BombID
	})
	return out, pickDefaultBombIDFromSpecs(out)
}

// ResolveIronBombOptionsForAircraft returns deduplicated conventional and retarded iron bombs for an aircraft plus default iron bomb_id.
func (s *Store) ResolveIronBombOptionsForAircraft(rawModel string) ([]BombSpec, string) {
	allOpts, _ := s.ResolveBombOptionsForAircraft(rawModel)
	if len(allOpts) == 0 {
		return nil, ""
	}
	iron := make([]BombSpec, 0, len(allOpts))
	for _, b := range allOpts {
		if b.Category == "conventional" || b.Category == "retarded" {
			iron = append(iron, b)
		}
	}
	if len(iron) == 0 {
		return nil, ""
	}
	return iron, pickDefaultBombIDFromSpecs(iron)
}
