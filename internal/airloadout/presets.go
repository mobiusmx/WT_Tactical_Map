package airloadout

import (
	"fmt"
	"strings"
)

// NormalizeModelKey canonicalizes WT aircraft type strings (e.g. "aircraft/f-16c" -> "f_16c").
func NormalizeModelKey(raw string) string {
	s := strings.TrimSpace(strings.ToLower(raw))
	s = strings.ReplaceAll(s, "\\", "/")
	for _, p := range []string{"aircraft/", "air/", "planes/"} {
		if strings.HasPrefix(s, p) {
			s = strings.TrimPrefix(s, p)
			break
		}
	}
	s = strings.ReplaceAll(s, "-", "_")
	s = strings.ReplaceAll(s, " ", "_")
	for strings.Contains(s, "__") {
		s = strings.ReplaceAll(s, "__", "_")
	}
	return strings.Trim(s, "_")
}

func makeEntry(key, name, nation string, aliases []string, presets []LoadoutPreset) AircraftEntry {
	return AircraftEntry{
		ModelKey:    key,
		DisplayName: name,
		Nation:      nation,
		Aliases:     aliases,
		Presets:     presets,
		Source:      "builtin",
	}
}

func p(id, name string, innerM, outerM int, innerLbl, outerLbl string) LoadoutPreset {
	return LoadoutPreset{
		ID:           id,
		Name:         name,
		InnerRadiusM: innerM,
		OuterRadiusM: outerM,
		InnerLabel:   innerLbl,
		OuterLabel:   outerLbl,
	}
}

// BuiltinAircraftEntries returns curated missile envelope presets covering 10 nations.
func BuiltinAircraftEntries() []AircraftEntry {
	return []AircraftEntry{
		// USA
		makeEntry("f_15c", "F-15C MSIP II / Eagle", "美", []string{"f_15c_msip", "f_15a", "f_15e", "f_15"}, []LoadoutPreset{
			p("amraam", "AIM-120 + AIM-9M", 3800, 35000, "AIM-9M NEZ", "AIM-120C/B"),
			p("sparrow", "AIM-7M + AIM-9M", 3500, 20000, "AIM-9M NEZ", "AIM-7M"),
		}),
		makeEntry("f_16c", "F-16C / ADF / A", "美", []string{"f_16c_block_50", "f_16a", "f_16a_adf", "f_16"}, []LoadoutPreset{
			p("amraam", "AIM-120 + AIM-9M", 3800, 32000, "AIM-9M NEZ", "AIM-120"),
			p("sparrow", "AIM-7M + AIM-9L", 3200, 18000, "AIM-9L NEZ", "AIM-7M"),
		}),
		makeEntry("f_14b", "F-14A / B Tomcat", "美", []string{"f_14a", "f_14a_early", "f_14"}, []LoadoutPreset{
			p("phoenix", "AIM-54 + AIM-7M", 3500, 50000, "AIM-9L/M", "AIM-54A/C"),
			p("sparrow", "AIM-7F/M + AIM-9", 3200, 22000, "AIM-9 NEZ", "AIM-7F/M"),
		}),
		makeEntry("fa_18c", "F/A-18A / C Hornet", "美", []string{"f_a_18c", "f_18c", "f_18a"}, []LoadoutPreset{
			p("amraam", "AIM-120 + AIM-9M", 3800, 32000, "AIM-9M NEZ", "AIM-120"),
			p("sparrow", "AIM-7P + AIM-9M", 3500, 20000, "AIM-9M NEZ", "AIM-7P"),
		}),
		makeEntry("f_4s", "F-4S / E / J Phantom II", "美", []string{"f_4e", "f_4j", "f_4c"}, []LoadoutPreset{
			p("sparrow", "AIM-7F + AIM-9H/G", 2800, 16000, "AIM-9 NEZ", "AIM-7F"),
			p("dogfight", "全红外 AIM-9", 2800, 4500, "NEZ", "AIM-9"),
		}),

		// USSR / Russia
		makeEntry("su_27sm", "Su-27SM / Su-30 / Su-34", "苏/俄", []string{"su_27", "su_30sm", "su_34", "su_33"}, []LoadoutPreset{
			p("r77", "R-77 + R-73", 4200, 28000, "R-73 NEZ", "R-77"),
			p("r27er", "R-27ER + R-73", 4200, 36000, "R-73 NEZ", "R-27ER"),
		}),
		makeEntry("mig_29smt", "MiG-29SMT / 9-13 / 9-12", "苏/俄", []string{"mig_29", "mig_29_9_13", "mig_29_9_12"}, []LoadoutPreset{
			p("r77", "R-77 + R-73", 4000, 26000, "R-73 NEZ", "R-77"),
			p("r27er", "R-27ER + R-73", 4000, 32000, "R-73 NEZ", "R-27ER"),
			p("r27r", "R-27R + R-60M", 2600, 18000, "R-60M NEZ", "R-27R"),
		}),
		makeEntry("mig_23mld", "MiG-23MLD / ML / MLA", "苏/俄", []string{"mig_23ml", "mig_23mla", "mig_23m"}, []LoadoutPreset{
			p("r24", "R-24R/T + R-60M", 2600, 16000, "R-60M NEZ", "R-24R/T"),
		}),
		makeEntry("mig_21bis", "MiG-21bis / SMT / MF", "苏/俄", []string{"mig_21smt", "mig_21mf", "mig_21_s"}, []LoadoutPreset{
			p("r60m", "R-60M / R-60", 2400, 4200, "R-60M NEZ", "R-60M"),
		}),

		// China
		makeEntry("j_10a", "J-10A", "中", []string{"j_10"}, []LoadoutPreset{
			p("pl12", "PL-12 + PL-8B", 4000, 30000, "PL-8B NEZ", "PL-12"),
		}),
		makeEntry("j_11a", "J-11A / J-11", "中", []string{"j_11", "j_11b"}, []LoadoutPreset{
			p("r77", "R-77 + R-73", 4200, 28000, "R-73 NEZ", "R-77"),
			p("r27er", "R-27ER + R-73", 4200, 35000, "R-73 NEZ", "R-27ER"),
		}),
		makeEntry("jf_17", "JF-17 Thunder", "中", []string{"fc_1"}, []LoadoutPreset{
			p("sd10", "SD-10 + PL-5EII", 3600, 28000, "PL-5EII NEZ", "SD-10"),
		}),
		makeEntry("j_8f", "J-8F / J-8B", "中", []string{"j_8b"}, []LoadoutPreset{
			p("pl12", "PL-12 + PL-8", 3600, 26000, "PL-8 NEZ", "PL-12"),
			p("pl11", "PL-11 + PL-5C", 2800, 15000, "PL-5C NEZ", "PL-11"),
		}),
		makeEntry("j_7e", "J-7E / J-7D", "中", []string{"j_7d"}, []LoadoutPreset{
			p("pl5b", "PL-5B / PL-7", 2800, 4800, "NEZ", "PL-5B/7"),
		}),

		// Germany
		makeEntry("ef_2000", "Eurofighter Typhoon / EF-2000", "德", []string{"typhoon", "ef2000", "eurofighter"}, []LoadoutPreset{
			p("amraam", "AIM-120B + AIM-9M", 4000, 36000, "格斗 NEZ", "AIM-120B"),
		}),
		makeEntry("f_4f_ice", "F-4F KWS LV (ICE)", "德", []string{"f_4f_kws", "f_4f"}, []LoadoutPreset{
			p("amraam", "AIM-120B + AIM-9L", 3400, 28000, "AIM-9L NEZ", "AIM-120B"),
		}),
		makeEntry("mig_29g", "MiG-29G", "德", nil, []LoadoutPreset{
			p("r27er", "R-27ER + R-73", 4000, 32000, "R-73 NEZ", "R-27ER"),
		}),

		// UK
		makeEntry("tornado_f3", "Tornado F.3 / Late", "英", []string{"tornado_f3_late", "tornado"}, []LoadoutPreset{
			p("amraam", "AIM-120B + AIM-9M", 3600, 30000, "AIM-9M NEZ", "AIM-120B"),
			p("skyflash", "Skyflash + AIM-9L", 3200, 16000, "AIM-9L NEZ", "Skyflash"),
		}),
		makeEntry("gripen_c_uk", "JAS39C Gripen (UK/ZA)", "英", []string{"sea_harrier_fa2", "harrier_fa2"}, []LoadoutPreset{
			p("derby", "AIM-120 / R-Darter + AIM-9M", 3800, 30000, "AIM-9M NEZ", "中距主动弹"),
		}),

		// France
		makeEntry("rafale_c", "Rafale C F3", "法", []string{"rafale"}, []LoadoutPreset{
			p("mica", "MICA-EM + Magic 2", 4200, 28000, "Magic 2 NEZ", "MICA-EM"),
		}),
		makeEntry("mirage_2000_5f", "Mirage 2000-5F / C / 4000", "法", []string{"mirage_2000c", "mirage_2000", "mirage_4000"}, []LoadoutPreset{
			p("mica", "MICA-EM + Magic 2", 4000, 27000, "Magic 2 NEZ", "MICA-EM"),
			p("s530d", "Super 530D + Magic 2", 3400, 18000, "Magic 2 NEZ", "530D"),
		}),

		// Japan
		makeEntry("f_15j_m", "F-15J(M) / F-15J", "日", []string{"f_15j"}, []LoadoutPreset{
			p("aam4", "AAM-4 + AAM-3", 4000, 36000, "AAM-3 NEZ", "AAM-4"),
			p("sparrow", "AIM-7M + AAM-3", 3600, 20000, "AAM-3 NEZ", "AIM-7M"),
		}),
		makeEntry("f_16aj", "F-16AJ / F-4EJ Kai", "日", []string{"f_4ej_kai", "f_4ej"}, []LoadoutPreset{
			p("sparrow", "AIM-7F/M + AIM-9L", 3200, 18000, "AIM-9L NEZ", "AIM-7F/M"),
		}),

		// Italy
		makeEntry("av_8b_plus", "AV-8B Plus / Tornado ADV / F-16A ADF", "意", []string{"tornado_adv", "f_104s_asa"}, []LoadoutPreset{
			p("amraam", "AIM-120 + AIM-9M", 3600, 28000, "AIM-9M NEZ", "AIM-120"),
			p("aspide", "Aspide + AIM-9L", 3000, 15000, "AIM-9L NEZ", "Aspide"),
		}),

		// Sweden
		makeEntry("jas39c", "JAS39C / JAS39A Gripen", "瑞", []string{"jas39a", "jas_39c", "jas_39a"}, []LoadoutPreset{
			p("rb99", "RB 99 (AIM-120) + RB 74", 3800, 32000, "RB 74 NEZ", "RB 99"),
		}),
		makeEntry("ja37d", "JA37D / JA37C Viggen", "瑞", []string{"ja37c", "ja_37d"}, []LoadoutPreset{
			p("skyflash", "RB 71 (Skyflash) + RB 74", 3200, 16000, "RB 74 NEZ", "RB 71"),
		}),

		// Israel
		makeEntry("f_15i", "F-15I Ra'am / Baz", "以", []string{"baz", "baz_meshupar"}, []LoadoutPreset{
			p("amraam", "AIM-120 + Python 3 / AIM-9M", 4000, 35000, "格斗 NEZ", "AIM-120"),
		}),
		makeEntry("f_16c_barak", "F-16C Barak II / Netz / Kfir", "以", []string{"barak_ii", "netz", "kfir_c7", "kfir_c10"}, []LoadoutPreset{
			p("derby", "Derby / AIM-120 + Python 3", 3800, 28000, "格斗 NEZ", "Derby/120"),
		}),
	}
}

// IsPlaceholderDisplayName reports whether an aircraft display name is empty or a placeholder token (e.g. "...", "dummy_plane").
func IsPlaceholderDisplayName(s string) bool {
	low := strings.ToLower(strings.TrimSpace(s))
	switch low {
	case "", ".", "..", "...", "…", "dummy_plane", "unknown", "unknown_fixed_wing", "none", "null":
		return true
	}
	return false
}

// ResolveFallback computes Tier-3 default missile envelopes from speed/Mach/era.
func ResolveFallback(rawModel string, iasKmh, tasKmh, mach float64) ResolvedAirEnvelope {
	key := NormalizeModelKey(rawModel)
	disp := strings.TrimSpace(rawModel)
	if strings.EqualFold(key, "dummy_plane") {
		disp = "机型同步中"
	} else if IsPlaceholderDisplayName(disp) {
		disp = "待识别机型"
	}

	modernHint := strings.Contains(key, "f_14") || strings.Contains(key, "f_15") ||
		strings.Contains(key, "f_16") || strings.Contains(key, "f_18") ||
		strings.Contains(key, "su_27") || strings.Contains(key, "su_30") ||
		strings.Contains(key, "mig_29") || strings.Contains(key, "j_10") ||
		strings.Contains(key, "j_11") || strings.Contains(key, "mirage_2000") ||
		strings.Contains(key, "gripen") || strings.Contains(key, "jas39") ||
		strings.Contains(key, "typhoon") || strings.Contains(key, "rafale")

	if mach >= 0.95 || tasKmh >= 950 || iasKmh >= 820 || modernHint {
		presets := []LoadoutPreset{
			p("fallback_modern_bvr", "现代超音速默认 (BVR)", 3500, 22000, "格斗 NEZ", "默认中距"),
			p("fallback_modern_ir", "现代格斗巡航", 3500, 10000, "格斗 NEZ", "近中距"),
		}
		return ResolvedAirEnvelope{
			ModelKey:       key,
			DisplayName:    disp,
			Source:         "fallback",
			TierLabel:      "时代兜底 · 现代超音速",
			ActivePresetID: presets[0].ID,
			ActivePreset:   presets[0],
			Presets:        presets,
		}
	}

	earlyJetHint := strings.Contains(key, "mig_") || strings.Contains(key, "f_86") ||
		strings.Contains(key, "f_4") || strings.Contains(key, "f_104") ||
		strings.Contains(key, "hunter") || strings.Contains(key, "sabre") ||
		strings.Contains(key, "su_7") || strings.Contains(key, "su_17") ||
		strings.Contains(key, "mirage") || strings.Contains(key, "j_7") ||
		strings.Contains(key, "j_8") || strings.Contains(key, "a_10") ||
		strings.Contains(key, "su_25")

	if tasKmh >= 560 || iasKmh >= 520 || earlyJetHint {
		presets := []LoadoutPreset{
			p("fallback_early_jet", "早期喷气默认", 2200, 8000, "早期格斗 NEZ", "早期导弹"),
		}
		return ResolvedAirEnvelope{
			ModelKey:       key,
			DisplayName:    disp,
			Source:         "fallback",
			TierLabel:      "时代兜底 · 早期/亚音速喷气",
			ActivePresetID: presets[0].ID,
			ActivePreset:   presets[0],
			Presets:        presets,
		}
	}

	presets := []LoadoutPreset{
		p("fallback_prop", "螺旋桨/低速机默认", 800, 2500, "机炮射界", "警戒圈"),
	}
	return ResolvedAirEnvelope{
		ModelKey:       key,
		DisplayName:    disp,
		Source:         "fallback",
		TierLabel:      fmt.Sprintf("时代兜底 · 低速/螺旋桨"),
		ActivePresetID: presets[0].ID,
		ActivePreset:   presets[0],
		Presets:        presets,
	}
}
