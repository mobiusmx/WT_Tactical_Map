package offlinedata

import (
	"sort"
	"strings"
)

// GetBombSpec returns aerodynamic/explosive parameters for a single bomb_id.
func (s *Store) GetBombSpec(bombID string) (BombSpec, bool) {
	if s == nil {
		return BombSpec{}, false
	}
	b, ok := s.bombsByID[strings.ToLower(cleanText(bombID))]
	return b, ok
}

// ListBombs returns a copy of all indexed bombs sorted by bomb_id.
func (s *Store) ListBombs() []BombSpec {
	if s == nil {
		return nil
	}
	out := make([]BombSpec, len(s.bombsList))
	copy(out, s.bombsList)
	return out
}

// SearchBombs filters bombs by case-insensitive substring query and optional category.
func (s *Store) SearchBombs(query, category string, limit int) []BombSpec {
	if s == nil || len(s.bombsList) == 0 {
		return nil
	}
	q := strings.ToLower(cleanText(query))
	cat := strings.ToLower(cleanText(category))
	out := make([]BombSpec, 0, len(s.bombsList))
	for _, b := range s.bombsList {
		if cat != "" && b.Category != cat {
			continue
		}
		if q != "" {
			hay := strings.ToLower(b.BombID + " " + b.NameEn + " " + b.NameZh)
			if !strings.Contains(hay, q) {
				continue
			}
		}
		out = append(out, b)
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out
}

// LookupAircraftBombs resolves an 8111 aircraft type to its offline bomb loadout entry.
func (s *Store) LookupAircraftBombs(rawModel string) (*AircraftBombEntry, bool) {
	if s == nil || len(s.acBombsByKey) == 0 {
		return nil, false
	}
	low := strings.ToLower(cleanText(rawModel))
	if low == "" {
		return nil, false
	}
	if e, ok := s.acBombsByKey[low]; ok {
		return e, true
	}
	nk := NormalizeKey(low)
	if nk == "" {
		return nil, false
	}
	if e, ok := s.acBombsByKey[nk]; ok {
		return e, true
	}
	stripped := stripCountryPrefix(nk)
	if stripped != nk {
		if e, ok := s.acBombsByKey[stripped]; ok {
			return e, true
		}
	}
	if len(nk) < 4 {
		return nil, false
	}
	for _, k := range s.acBombKeys {
		if len(k) < 4 {
			continue
		}
		if strings.HasPrefix(nk, k+"_") || strings.HasPrefix(k, nk+"_") {
			return s.acBombsByKey[k], true
		}
	}
	return nil, false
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

// ResolveBombOptionsForAircraft returns enriched BombSpec options and default bomb_id for an aircraft.
func (s *Store) ResolveBombOptionsForAircraft(rawModel string) ([]BombSpec, string) {
	if s == nil {
		return nil, ""
	}
	entry, ok := s.LookupAircraftBombs(rawModel)
	if !ok || entry == nil || len(entry.Bombs) == 0 {
		return nil, ""
	}
	out := make([]BombSpec, 0, len(entry.Bombs))
	seen := make(map[string]bool, len(entry.Bombs))
	for _, ref := range entry.Bombs {
		if ref.ID == "" || seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		if spec, found := s.GetBombSpec(ref.ID); found {
			out = append(out, spec)
		}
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
	return out, s.PickDefaultBombID(entry)
}
