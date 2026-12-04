package offlinedata

import "strings"

// LookupAircraft resolves an 8111 indicators.type string to an offline AircraftSpec.
func (s *Store) LookupAircraft(rawType string) (*AircraftSpec, bool) {
	if s == nil || len(s.aircraftByKey) == 0 {
		return nil, false
	}
	low := strings.ToLower(cleanText(rawType))
	if low == "" {
		return nil, false
	}
	if spec, ok := s.aircraftByKey[low]; ok {
		return spec, true
	}
	nk := NormalizeKey(low)
	if nk == "" {
		return nil, false
	}
	if spec, ok := s.aircraftByKey[nk]; ok {
		return spec, true
	}
	stripped := stripCountryPrefix(nk)
	if stripped != nk {
		if spec, ok := s.aircraftByKey[stripped]; ok {
			return spec, true
		}
	}

	// Longest boundary-safe prefix/substring fallback for long model IDs (avoid short placeholders).
	if len(nk) < 4 {
		return nil, false
	}
	for _, k := range s.aircraftKeys {
		if len(k) < 4 {
			continue
		}
		if strings.HasPrefix(nk, k+"_") || strings.HasPrefix(k, nk+"_") {
			return s.aircraftByKey[k], true
		}
	}
	return nil, false
}

// AircraftSearchItem summarizes an aircraft entry for the frontend searchable selector.
type AircraftSearchItem struct {
	ModelKey     string  `json:"model_key"`
	RawID        string  `json:"raw_id"`
	NameEn       string  `json:"name_en"`
	NameZh       string  `json:"name_zh"`
	Country      string  `json:"country"`
	Role         string  `json:"role"`
	BrRB         float64 `json:"br_rb"`
	MissileCount int     `json:"missile_count"`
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

// SearchAircraft searches offline aircraft_specs by Chinese/English name, model_key, raw_id, or aliases.
func (s *Store) SearchAircraft(q string, fixedWingOnly bool, limit int) []AircraftSearchItem {
	if s == nil || len(s.aircraftList) == 0 {
		return nil
	}
	if limit <= 0 || limit > 100 {
		limit = 40
	}
	qLow := strings.ToLower(cleanText(q))
	qNorm := NormalizeKey(qLow)
	out := make([]AircraftSearchItem, 0, limit)
	for _, spec := range s.aircraftList {
		if spec == nil {
			continue
		}
		if fixedWingOnly && spec.Category != "" && spec.Category != "fixed_wing" {
			continue
		}
		if qLow != "" {
			matched := strings.Contains(strings.ToLower(spec.ModelKey), qLow) ||
				strings.Contains(strings.ToLower(spec.RawID), qLow) ||
				strings.Contains(strings.ToLower(spec.NameEn), qLow) ||
				strings.Contains(strings.ToLower(spec.NameZh), qLow) ||
				(qNorm != "" && strings.Contains(NormalizeKey(spec.ModelKey), qNorm))
			if !matched {
				for _, al := range spec.Aliases {
					if strings.Contains(strings.ToLower(al), qLow) {
						matched = true
						break
					}
				}
			}
			if !matched {
				continue
			}
		}
		mCnt := 0
		if acM, ok := s.LookupAircraftMissiles(spec.ModelKey); ok && acM != nil {
			mCnt = len(acM.Missiles)
		}
		out = append(out, AircraftSearchItem{
			ModelKey:     spec.ModelKey,
			RawID:        spec.RawID,
			NameEn:       spec.NameEn,
			NameZh:       spec.NameZh,
			Country:      spec.Country,
			Role:         spec.Role,
			BrRB:         spec.BrRB,
			MissileCount: mCnt,
		})
		if len(out) >= limit {
			break
		}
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
