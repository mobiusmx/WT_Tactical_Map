package gallery

import (
	"sort"
	"strings"
	"unicode"

	"wt-tactical-map/internal/offlinedata"
)

type builtinVehicleDef struct {
	Key       string
	NameEn    string
	NameZh    string
	Country   string
	Army      string // "ground" | "air" | "heli"
	EnQuery   string
	ZhQuery   string
	WTLiveTag string
	Aliases   []string
}

var builtinVehicles = []builtinVehicleDef{
	// USA Ground
	{Key: "us_m1a2_sep", NameEn: "M1A2 SEP", NameZh: "M1A2 SEP 艾布拉姆斯", Country: "usa", Army: "ground", EnQuery: "M1A2 SEP", ZhQuery: "M1A2 SEP", WTLiveTag: "m1a2sep", Aliases: []string{"abrams", "艾布拉姆斯"}},
	{Key: "us_m1a2_sep_v2", NameEn: "M1A2 SEP V2", NameZh: "M1A2 SEP V2", Country: "usa", Army: "ground", EnQuery: "M1A2 SEP V2", ZhQuery: "M1A2 SEP V2", WTLiveTag: "m1a2sepv2"},
	{Key: "us_m1a2_abrams", NameEn: "M1A2 Abrams", NameZh: "M1A2 艾布拉姆斯", Country: "usa", Army: "ground", EnQuery: "M1A2", ZhQuery: "M1A2", WTLiveTag: "m1a2"},
	{Key: "us_m1a1_hc", NameEn: "M1A1 HC", NameZh: "M1A1 HC", Country: "usa", Army: "ground", EnQuery: "M1A1 HC", ZhQuery: "M1A1 HC", WTLiveTag: "m1a1hc", Aliases: []string{"m1a1", "abrams"}},
	{Key: "us_m1a1_aim", NameEn: "M1A1 AIM", NameZh: "M1A1 AIM", Country: "usa", Army: "ground", EnQuery: "M1A1 AIM", ZhQuery: "M1A1 AIM", WTLiveTag: "m1a1aim"},
	{Key: "us_m1_abrams", NameEn: "M1 Abrams", NameZh: "M1 艾布拉姆斯", Country: "usa", Army: "ground", EnQuery: "M1 Abrams", ZhQuery: "M1 艾布拉姆斯", WTLiveTag: "m1abrams"},
	{Key: "us_hstvl", NameEn: "HSTV-L", NameZh: "HSTV-L", Country: "usa", Army: "ground", EnQuery: "HSTV-L", ZhQuery: "HSTV-L", WTLiveTag: "hstvl"},
	{Key: "us_m3a3_bradley", NameEn: "M3A3 Bradley", NameZh: "M3A3 布雷德利", Country: "usa", Army: "ground", EnQuery: "M3A3 Bradley", ZhQuery: "M3A3 布雷德利", WTLiveTag: "m3a3bradley"},
	{Key: "us_adats", NameEn: "ADATS", NameZh: "ADATS", Country: "usa", Army: "ground", EnQuery: "ADATS", ZhQuery: "ADATS", WTLiveTag: "adats"},
	{Key: "us_m18_hellcat", NameEn: "M18 Hellcat", NameZh: "M18 地狱猫", Country: "usa", Army: "ground", EnQuery: "M18 Hellcat", ZhQuery: "M18 地狱猫", WTLiveTag: "m18"},
	{Key: "us_m4a3e8_76w_sherman", NameEn: "M4A3 (76) W", NameZh: "M4A3 谢尔曼", Country: "usa", Army: "ground", EnQuery: "M4A3 Sherman", ZhQuery: "谢尔曼", WTLiveTag: "m4a3"},
	{Key: "us_t29", NameEn: "T29", NameZh: "T29 重型坦克", Country: "usa", Army: "ground", EnQuery: "T29", ZhQuery: "T29", WTLiveTag: "t29"},

	// USSR Ground
	{Key: "ussr_t_80bvm", NameEn: "T-80BVM", NameZh: "T-80BVM", Country: "ussr", Army: "ground", EnQuery: "T-80BVM", ZhQuery: "T-80BVM", WTLiveTag: "t80bvm"},
	{Key: "ussr_t_80u", NameEn: "T-80U", NameZh: "T-80U", Country: "ussr", Army: "ground", EnQuery: "T-80U", ZhQuery: "T-80U", WTLiveTag: "t80u"},
	{Key: "ussr_t_90m", NameEn: "T-90M", NameZh: "T-90M 突破-3", Country: "ussr", Army: "ground", EnQuery: "T-90M", ZhQuery: "T-90M", WTLiveTag: "t90m"},
	{Key: "ussr_t_90a", NameEn: "T-90A", NameZh: "T-90A", Country: "ussr", Army: "ground", EnQuery: "T-90A", ZhQuery: "T-90A", WTLiveTag: "t90a"},
	{Key: "ussr_t_72b3", NameEn: "T-72B3", NameZh: "T-72B3", Country: "ussr", Army: "ground", EnQuery: "T-72B3", ZhQuery: "T-72B3", WTLiveTag: "t72b3"},
	{Key: "ussr_t_72av_turms", NameEn: "T-72AV (TURMS-T)", NameZh: "T-72AV 叙利亚", Country: "ussr", Army: "ground", EnQuery: "T-72AV", ZhQuery: "T-72AV", WTLiveTag: "t72av"},
	{Key: "ussr_2s38", NameEn: "2S38", NameZh: "2S38 衍生型", Country: "ussr", Army: "ground", EnQuery: "2S38", ZhQuery: "2S38", WTLiveTag: "2s38"},
	{Key: "ussr_bmp_2m", NameEn: "BMP-2M", NameZh: "BMP-2M", Country: "ussr", Army: "ground", EnQuery: "BMP-2M", ZhQuery: "BMP-2M", WTLiveTag: "bmp2m"},
	{Key: "ussr_pantsir_s1", NameEn: "Pantsir-S1", NameZh: "铠甲-S1", Country: "ussr", Army: "ground", EnQuery: "Pantsir-S1", ZhQuery: "铠甲-S1", WTLiveTag: "pantsirs1"},
	{Key: "ussr_t_34_85_zis_53", NameEn: "T-34-85", NameZh: "T-34-85", Country: "ussr", Army: "ground", EnQuery: "T-34-85", ZhQuery: "T-34-85", WTLiveTag: "t3485"},
	{Key: "ussr_is_2_1944", NameEn: "IS-2 (1944)", NameZh: "IS-2 (1944)", Country: "ussr", Army: "ground", EnQuery: "IS-2", ZhQuery: "IS-2", WTLiveTag: "is2"},

	// Germany Ground
	{Key: "germ_leopard_2a7v", NameEn: "Leopard 2A7V", NameZh: "豹 2A7V", Country: "germany", Army: "ground", EnQuery: "Leopard 2A7V", ZhQuery: "豹2A7V", WTLiveTag: "leopard2a7v", Aliases: []string{"豹2", "leopard"}},
	{Key: "germ_leopard_2a6", NameEn: "Leopard 2A6", NameZh: "豹 2A6", Country: "germany", Army: "ground", EnQuery: "Leopard 2A6", ZhQuery: "豹2A6", WTLiveTag: "leopard2a6"},
	{Key: "germ_leopard_2a5", NameEn: "Leopard 2A5", NameZh: "豹 2A5", Country: "germany", Army: "ground", EnQuery: "Leopard 2A5", ZhQuery: "豹2A5", WTLiveTag: "leopard2a5"},
	{Key: "germ_leopard_2a4", NameEn: "Leopard 2A4", NameZh: "豹 2A4", Country: "germany", Army: "ground", EnQuery: "Leopard 2A4", ZhQuery: "豹2A4", WTLiveTag: "leopard2a4"},
	{Key: "germ_leopard_2_pl", NameEn: "Leopard 2 PL", NameZh: "豹 2PL", Country: "germany", Army: "ground", EnQuery: "Leopard 2 PL", ZhQuery: "豹2PL", WTLiveTag: "leopard2pl"},
	{Key: "germ_puma_vjtf", NameEn: "PUMA VJTF", NameZh: "美洲狮", Country: "germany", Army: "ground", EnQuery: "PUMA", ZhQuery: "美洲狮", WTLiveTag: "puma"},
	{Key: "germ_flarakrad", NameEn: "FlaRakRad", NameZh: "罗兰防空卡车", Country: "germany", Army: "ground", EnQuery: "FlaRakRad", ZhQuery: "FlaRakRad", WTLiveTag: "flarakrad"},
	{Key: "germ_pzkpfw_vi_ausf_h1_tiger", NameEn: "Tiger H1", NameZh: "虎式 H1", Country: "germany", Army: "ground", EnQuery: "Tiger H1", ZhQuery: "虎式", WTLiveTag: "tigerh1"},
	{Key: "germ_pzkpfw_vi_ausf_b_tiger_iip", NameEn: "Tiger II (P)", NameZh: "虎王 (P)", Country: "germany", Army: "ground", EnQuery: "Tiger II", ZhQuery: "虎王", WTLiveTag: "tiger2"},
	{Key: "germ_pzkpfw_v_ausf_a_panther", NameEn: "Panther A", NameZh: "黑豹 A", Country: "germany", Army: "ground", EnQuery: "Panther A", ZhQuery: "黑豹", WTLiveTag: "panthera"},

	// China Ground
	{Key: "cn_ztz_99a", NameEn: "ZTZ99A", NameZh: "ZTZ99A", Country: "china", Army: "ground", EnQuery: "ZTZ99A", ZhQuery: "99A", WTLiveTag: "ztz99a", Aliases: []string{"99a", "ztz99"}},
	{Key: "cn_vt_4b", NameEn: "VT4A1", NameZh: "VT4A1", Country: "china", Army: "ground", EnQuery: "VT4A1", ZhQuery: "VT4", WTLiveTag: "vt4a1"},
	{Key: "cn_wz_1001", NameEn: "WZ1001(E) LCT", NameZh: "WZ1001(E)", Country: "china", Army: "ground", EnQuery: "WZ1001", ZhQuery: "WZ1001", WTLiveTag: "wz1001"},
	{Key: "cn_ztz_96a", NameEn: "ZTZ96A", NameZh: "ZTZ96A", Country: "china", Army: "ground", EnQuery: "ZTZ96A", ZhQuery: "96A", WTLiveTag: "ztz96a"},
	{Key: "cn_zbd_04a", NameEn: "ZBD04A", NameZh: "ZBD04A 步战车", Country: "china", Army: "ground", EnQuery: "ZBD04A", ZhQuery: "04A", WTLiveTag: "zbd04a"},
	{Key: "cn_hq_17", NameEn: "HQ-17", NameZh: "红旗-17", Country: "china", Army: "ground", EnQuery: "HQ-17", ZhQuery: "红旗17", WTLiveTag: "hq17"},
	{Key: "cn_ztz_59a", NameEn: "Type 59", NameZh: "59式", Country: "china", Army: "ground", EnQuery: "Type 59", ZhQuery: "59式", WTLiveTag: "type59"},

	// UK / Japan / France / Italy / Sweden / Israel Ground
	{Key: "uk_challenger_2", NameEn: "Challenger 2", NameZh: "挑战者 2", Country: "britain", Army: "ground", EnQuery: "Challenger 2", ZhQuery: "挑战者2", WTLiveTag: "challenger2"},
	{Key: "uk_challenger_3_td", NameEn: "Challenger 3 TD", NameZh: "挑战者 3 TD", Country: "britain", Army: "ground", EnQuery: "Challenger 3", ZhQuery: "挑战者3", WTLiveTag: "challenger3"},
	{Key: "jp_type_10", NameEn: "Type 10", NameZh: "10式主战坦克", Country: "japan", Army: "ground", EnQuery: "Type 10", ZhQuery: "10式", WTLiveTag: "type10"},
	{Key: "jp_tkx", NameEn: "TKX", NameZh: "TKX", Country: "japan", Army: "ground", EnQuery: "TKX", ZhQuery: "TKX", WTLiveTag: "tkx"},
	{Key: "jp_type_90", NameEn: "Type 90", NameZh: "90式", Country: "japan", Army: "ground", EnQuery: "Type 90", ZhQuery: "90式", WTLiveTag: "type90"},
	{Key: "fr_leclerc_sxxi", NameEn: "Leclerc SXXI", NameZh: "勒克莱尔 SXXI", Country: "france", Army: "ground", EnQuery: "Leclerc SXXI", ZhQuery: "勒克莱尔", WTLiveTag: "leclerc"},
	{Key: "it_ariete_amv", NameEn: "Ariete AMV", NameZh: "公羊 AMV", Country: "italy", Army: "ground", EnQuery: "Ariete AMV", ZhQuery: "公羊", WTLiveTag: "ariete"},
	{Key: "sw_strv_122b_plss", NameEn: "Strv 122B PLSS", NameZh: "Strv 122B", Country: "sweden", Army: "ground", EnQuery: "Strv 122B", ZhQuery: "Strv 122", WTLiveTag: "strv122b"},
	{Key: "sw_cv_90120", NameEn: "CV 90120", NameZh: "CV 90120", Country: "sweden", Army: "ground", EnQuery: "CV 90120", ZhQuery: "CV90120", WTLiveTag: "cv90120"},
	{Key: "il_merkava_mk_4m", NameEn: "Merkava Mk.4M", NameZh: "梅卡瓦 Mk.4M", Country: "israel", Army: "ground", EnQuery: "Merkava Mk.4M", ZhQuery: "梅卡瓦", WTLiveTag: "merkavamk4"},

	// Key Aircraft overrides for clean WT Live & Chinese queries
	{Key: "fa_18c_late", NameEn: "F/A-18C Late", NameZh: "F/A-18C 后期型", Country: "usa", Army: "air", EnQuery: "F/A-18C", ZhQuery: "F/A-18C", WTLiveTag: "fa18c", Aliases: []string{"fa18c", "f18c", "大黄蜂"}},
	{Key: "f_16c", NameEn: "F-16C", NameZh: "F-16C 战隼", Country: "usa", Army: "air", EnQuery: "F-16C", ZhQuery: "F-16C", WTLiveTag: "f16c", Aliases: []string{"f16", "战隼"}},
	{Key: "f_15e", NameEn: "F-15E", NameZh: "F-15E 攻击鹰", Country: "usa", Army: "air", EnQuery: "F-15E", ZhQuery: "F-15E", WTLiveTag: "f15e"},
	{Key: "su_27sm", NameEn: "Su-27SM", NameZh: "苏-27SM", Country: "ussr", Army: "air", EnQuery: "Su-27SM", ZhQuery: "Su-27", WTLiveTag: "su27sm"},
	{Key: "j_10a", NameEn: "J-10A", NameZh: "歼-10A", Country: "china", Army: "air", EnQuery: "J-10A", ZhQuery: "歼-10", WTLiveTag: "j10a", Aliases: []string{"j10", "歼10"}},
	{Key: "j_11a", NameEn: "J-11A", NameZh: "歼-11A", Country: "china", Army: "air", EnQuery: "J-11A", ZhQuery: "歼-11", WTLiveTag: "j11a"},
	{Key: "mig_29smt", NameEn: "MiG-29SMT", NameZh: "米格-29SMT", Country: "ussr", Army: "air", EnQuery: "MiG-29SMT", ZhQuery: "米格-29", WTLiveTag: "mig29smt"},
	{Key: "rafale_c_f3", NameEn: "Rafale C F3", NameZh: "阵风 C F3", Country: "france", Army: "air", EnQuery: "Rafale C", ZhQuery: "阵风", WTLiveTag: "rafale"},
	{Key: "ef_2000", NameEn: "EF-2000", NameZh: "台风 EF-2000", Country: "germany", Army: "air", EnQuery: "EF-2000", ZhQuery: "台风", WTLiveTag: "ef2000"},
	{Key: "jas_39c", NameEn: "JAS39C", NameZh: "JAS39C 鹰狮", Country: "sweden", Army: "air", EnQuery: "JAS39C", ZhQuery: "鹰狮", WTLiveTag: "jas39c"},
}

var builtinByKey = func() map[string]builtinVehicleDef {
	m := make(map[string]builtinVehicleDef, len(builtinVehicles))
	for _, v := range builtinVehicles {
		m[strings.ToLower(v.Key)] = v
		m[offlinedata.NormalizeKey(v.Key)] = v
	}
	return m
}()

var builtinByAlias = func() map[string]builtinVehicleDef {
	m := make(map[string]builtinVehicleDef, len(builtinVehicles)*4)
	add := func(k string, v builtinVehicleDef) {
		low := strings.ToLower(strings.TrimSpace(k))
		if low != "" {
			if _, exists := m[low]; !exists {
				m[low] = v
			}
		}
		if stripped := stripAlphaNum(low); stripped != "" {
			if _, exists := m[stripped]; !exists {
				m[stripped] = v
			}
		}
	}
	for _, v := range builtinVehicles {
		add(v.NameEn, v)
		add(v.EnQuery, v)
		add(v.WTLiveTag, v)
		add(v.NameZh, v)
		for _, a := range v.Aliases {
			add(a, v)
		}
	}
	return m
}()

var countryPrefixes = []string{
	"ussr_", "germ_", "usa_", "gbr_", "jpn_", "chn_", "ita_", "fra_", "swe_", "isr_",
	"us_", "ger_", "uk_", "jp_", "cn_", "it_", "fr_", "sw_", "il_",
}

func cleanWTDisplayText(raw string) string {
	var b strings.Builder
	for _, r := range raw {
		if r >= 0xE000 && r <= 0xF8FF {
			continue
		}
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}

func stripCountry(key string) string {
	low := strings.ToLower(strings.TrimSpace(key))
	for _, p := range countryPrefixes {
		if strings.HasPrefix(low, p) && len(low) > len(p) {
			return low[len(p):]
		}
	}
	return low
}

func stripAlphaNum(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func isPlaceholderModel(raw string) bool {
	low := strings.ToLower(strings.TrimSpace(raw))
	if low == "" || len(low) <= 1 {
		return true
	}
	return low == "tankmodel" || low == "tankmodels" || low == "dummy_plane" || low == "unknown" || low == "none"
}

func humanizeVehicleCode(raw string) string {
	s := stripCountry(offlinedata.NormalizeKey(raw))
	if s == "" {
		return strings.TrimSpace(raw)
	}
	// Trim trailing variant qualifiers that hurt broad gallery matches if long
	parts := strings.Split(s, "_")
	var clean []string
	for i, p := range parts {
		if p == "" {
			continue
		}
		if i > 1 && (p == "late" || p == "early" || p == "mid" || p == "prem" || p == "premium") {
			continue
		}
		clean = append(clean, strings.ToUpper(p))
	}
	if len(clean) == 0 {
		return strings.ToUpper(s)
	}
	// Format common aircraft prefixes: F 16C -> F-16C, FA 18C -> F/A-18C, SU 27SM -> Su-27SM
	if clean[0] == "FA" && len(clean) >= 2 {
		rest := strings.Join(clean[1:], " ")
		return "F/A-" + rest
	}
	if len(clean) >= 2 && (clean[0] == "F" || clean[0] == "A" || clean[0] == "J" || clean[0] == "SU" || clean[0] == "MIG" || clean[0] == "T" || clean[0] == "IS" || clean[0] == "KV" || clean[0] == "BMP" || clean[0] == "ZTZ") {
		head := clean[0]
		if head == "SU" {
			head = "Su"
		} else if head == "MIG" {
			head = "MiG"
		}
		return head + "-" + strings.Join(clean[1:], " ")
	}
	return strings.Join(clean, " ")
}

// NormalizeVehicleKeywords converts an internal vehicle code or user search text
// into normalized English/Chinese search terms and WT Live tag.
func NormalizeVehicleKeywords(raw string, offStore *offlinedata.Store) VehicleKeywords {
	cleaned := cleanWTDisplayText(raw)
	if cleaned == "" {
		return VehicleKeywords{}
	}
	nk := offlinedata.NormalizeKey(cleaned)
	stripped := stripCountry(nk)

	// 1. Check curated builtin overrides first (exact key, then alias/display match)
	for _, cand := range []string{strings.ToLower(cleaned), nk, stripped} {
		if def, ok := builtinByKey[cand]; ok {
			disp := def.NameZh
			if disp == "" {
				disp = def.NameEn
			}
			return VehicleKeywords{
				RawKey:      def.Key,
				DisplayName: disp,
				EnQuery:     def.EnQuery,
				ZhQuery:     def.ZhQuery,
				WTLiveTag:   def.WTLiveTag,
				Army:        def.Army,
			}
		}
	}
	for _, cand := range []string{strings.ToLower(cleaned), stripAlphaNum(cleaned)} {
		if cand == "" {
			continue
		}
		if def, ok := builtinByAlias[cand]; ok {
			disp := def.NameZh
			if disp == "" {
				disp = def.NameEn
			}
			return VehicleKeywords{
				RawKey:      def.Key,
				DisplayName: disp,
				EnQuery:     def.EnQuery,
				ZhQuery:     def.ZhQuery,
				WTLiveTag:   def.WTLiveTag,
				Army:        def.Army,
			}
		}
	}

	// 2. Check offline aircraft_specs (covers fixed-wing + helicopters)
	if offStore != nil {
		if spec, ok := offStore.LookupAircraft(cleaned); ok && spec != nil {
			en := cleanWTDisplayText(spec.NameEn)
			zh := cleanWTDisplayText(spec.NameZh)
			if en == "" {
				en = humanizeVehicleCode(spec.ModelKey)
			}
			if zh == "" {
				zh = en
			}
			army := "air"
			if spec.Category == "helicopter" {
				army = "heli"
			}
			return VehicleKeywords{
				RawKey:      spec.ModelKey,
				DisplayName: zh,
				EnQuery:     en,
				ZhQuery:     zh,
				WTLiveTag:   stripAlphaNum(en),
				Army:        army,
			}
		}
	}

	// 3. Generic fallback
	en := humanizeVehicleCode(cleaned)
	if hasCJK(cleaned) {
		en = cleaned
	}
	return VehicleKeywords{
		RawKey:      nk,
		DisplayName: en,
		EnQuery:     en,
		ZhQuery:     cleaned,
		WTLiveTag:   stripAlphaNum(en),
	}
}

func hasCJK(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Han, r) {
			return true
		}
	}
	return false
}

// SearchVehicles searches both offline aircraft specs and curated ground vehicles.
func SearchVehicles(q string, limit int, offStore *offlinedata.Store) []VehicleEntry {
	if limit <= 0 || limit > 120 {
		limit = 50
	}
	qClean := strings.TrimSpace(cleanWTDisplayText(q))
	qLow := strings.ToLower(qClean)
	qStrip := stripAlphaNum(qLow)

	seen := make(map[string]bool)
	var out []VehicleEntry

	addEntry := func(e VehicleEntry) {
		k := strings.ToLower(e.Key)
		if k == "" || seen[k] {
			return
		}
		seen[k] = true
		out = append(out, e)
	}

	// Curated ground + key aircraft
	type scoredBuiltin struct {
		def   builtinVehicleDef
		score int
	}
	var groundMatches []scoredBuiltin
	for _, def := range builtinVehicles {
		if qClean == "" {
			groundMatches = append(groundMatches, scoredBuiltin{def: def, score: 10})
			continue
		}
		sc := 0
		fields := append([]string{def.Key, def.NameEn, def.NameZh, def.EnQuery, def.ZhQuery, def.WTLiveTag}, def.Aliases...)
		for _, f := range fields {
			fl := strings.ToLower(f)
			fs := stripAlphaNum(fl)
			if fl == qLow || (qStrip != "" && fs == qStrip) {
				if sc < 120 {
					sc = 120
				}
			} else if strings.HasPrefix(fl, qLow) || (qStrip != "" && strings.HasPrefix(fs, qStrip)) {
				if sc < 85 {
					sc = 85
				}
			} else if strings.Contains(fl, qLow) || (qStrip != "" && strings.Contains(fs, qStrip)) {
				if sc < 45 {
					sc = 45
				}
			}
		}
		if sc > 0 {
			groundMatches = append(groundMatches, scoredBuiltin{def: def, score: sc})
		}
	}
	sort.Slice(groundMatches, func(i, j int) bool {
		if groundMatches[i].score != groundMatches[j].score {
			return groundMatches[i].score > groundMatches[j].score
		}
		return groundMatches[i].def.Key < groundMatches[j].def.Key
	})
	for _, m := range groundMatches {
		disp := m.def.NameZh
		if disp == "" {
			disp = m.def.NameEn
		}
		addEntry(VehicleEntry{
			Key:         m.def.Key,
			NameEn:      m.def.NameEn,
			NameZh:      m.def.NameZh,
			DisplayName: disp,
			Country:     m.def.Country,
			Army:        m.def.Army,
			EnQuery:     m.def.EnQuery,
			ZhQuery:     m.def.ZhQuery,
			WTLiveTag:   m.def.WTLiveTag,
		})
	}

	// Offline aircraft & helicopters
	if offStore != nil {
		airList := offStore.SearchAircraft(qClean, false, limit)
		for _, a := range airList {
			if isPlaceholderModel(a.ModelKey) {
				continue
			}
			kw := NormalizeVehicleKeywords(a.ModelKey, offStore)
			en := cleanWTDisplayText(a.NameEn)
			zh := cleanWTDisplayText(a.NameZh)
			if en == "" {
				en = kw.EnQuery
			}
			if zh == "" {
				zh = en
			}
			addEntry(VehicleEntry{
				Key:         a.ModelKey,
				NameEn:      en,
				NameZh:      zh,
				DisplayName: zh,
				Country:     a.Country,
				Army:        kw.Army,
				BrRB:        a.BrRB,
				EnQuery:     kw.EnQuery,
				ZhQuery:     kw.ZhQuery,
				WTLiveTag:   kw.WTLiveTag,
			})
		}
	}

	if len(out) > limit {
		out = out[:limit]
	}
	return out
}
