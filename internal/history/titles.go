package history

import (
	"fmt"
	"math"
)

// EvaluateMatchTitles derives up to 2 historical-allusion titles for a match,
// preserving all classic ground/general titles while adding air combat triggers.
func EvaluateMatchTitles(in MatchInput, ev RuleEval) []MatchTitle {
	durSec := maxInt(1, in.DurationSec)
	aliveSec := in.AliveSec
	if aliveSec <= 0 {
		aliveSec = int(math.Round(float64(durSec) * 0.9))
	}
	aliveSec = clampInt(aliveSec, 1, durSec)
	deaths := maxInt(0, in.SelfDeaths)
	avgLifeMin := float64(aliveSec) / float64(deaths+1) / 60.0

	air := in.AirSummary
	if air == nil && len(in.AirEvents) > 0 {
		air = ComputeAirSummary(in.AirEvents)
	}

	var loftDrops, diveDrops, levelDrops int
	var maxBombAltM float64
	if air != nil {
		loftDrops = air.BombModes["loft"]
		diveDrops = air.BombModes["dive"]
		levelDrops = air.BombModes["level"]
	}
	for _, e := range in.AirEvents {
		if e.Type == "bomb_drop" && e.AltM > maxBombAltM {
			maxBombAltM = e.AltM
		}
	}

	titles := make([]MatchTitle, 0, 2)
	addTitle := func(t MatchTitle) {
		if len(titles) >= 2 {
			return
		}
		for _, ex := range titles {
			if ex.ID == t.ID {
				return
			}
		}
		titles = append(titles, t)
	}

	// 1. Air combat specialty titles (high highlight value)
	if air != nil && air.PullupCount > 0 && air.MinPullupAglM != nil && *air.MinPullupAglM <= 80.0 && deaths == 0 {
		addTitle(MatchTitle{
			ID:       "low_pullup_lingbo",
			Name:     "贴地惊鸿 · 凌波微步",
			Allusion: "曹植《洛神赋》：“凌波微步，罗袜生尘。”",
			Reason:   fmt.Sprintf("擦地极限拉起救机（最低 AGL %.0fm）且零战损脱险", *air.MinPullupAglM),
			Category: "air",
		})
	}
	if loftDrops > 0 {
		addTitle(MatchTitle{
			ID:       "loft_feijiang",
			Name:     "飞将百步 · 仰天抛投",
			Allusion: "《史记·李将军列传》：飞将军百步穿杨，仰射破敌。",
			Reason:   fmt.Sprintf("完成 %d 波次大角度仰角甩投（最高投弹高度 %.0fm）", loftDrops, maxBombAltM),
			Category: "air",
		})
	}
	if air != nil && (air.HighGCount > 0 || air.OverspeedCount > 0) && deaths == 0 {
		addTitle(MatchTitle{
			ID:       "high_g_ironwing",
			Name:     "铁翼惊雷 · 过载保翼",
			Allusion: "高表速重压下及时松杆保翼，如良将临危勒马。",
			Reason:   fmt.Sprintf("顶住 %.1fG 峰值过载与极速险情，全程稳住翼梁未断翅", air.MaxGLoad),
			Category: "air",
		})
	}
	if diveDrops > 0 && deaths >= 1 {
		addTitle(MatchTitle{
			ID:       "kamikaze",
			Name:     "神风特攻队",
			Allusion: "决死俯冲投弹，一往无前而不计归途。",
			Reason:   fmt.Sprintf("执行 %d 波次俯冲轰炸后伴随战损（%d 死）", diveDrops, deaths),
			Category: "air",
		})
	} else if air != nil && air.PullupCount > 0 && air.MinPullupAglM != nil && *air.MinPullupAglM <= 60.0 && deaths >= 1 {
		addTitle(MatchTitle{
			ID:       "kamikaze",
			Name:     "神风特攻队",
			Allusion: "贴地绝命俯冲，差之毫厘。",
			Reason:   fmt.Sprintf("超低空拉起极限 AGL %.0fm 且本局战损 %d 次", *air.MinPullupAglM, deaths),
			Category: "air",
		})
	} else if diveDrops > 0 && deaths == 0 {
		addTitle(MatchTitle{
			ID:       "dive_eagle",
			Name:     "雷霆俯冲 · 鹰击长空",
			Allusion: "《诗经》：如鹰如隼，一击必中而全身退。",
			Reason:   fmt.Sprintf("完成 %d 波次精准俯冲轰炸且零战损返航", diveDrops),
			Category: "air",
		})
	}

	// 2. Classic historical allusion titles (ground & air shared)
	if (ev.Score >= 82 && deaths == 0 && (in.CombatZoneSec >= 180 || (air != nil && air.BombDrops > 0))) ||
		(in.HudKills >= 4 && deaths <= 1) {
		addTitle(MatchTitle{
			ID:       "feishui_advantage",
			Name:     "八十万对六十万，优势在我",
			Allusion: "淝水之战前夕经典名言，本局节奏与战果全面压制。",
			Reason:   fmt.Sprintf("综合评分 %d 分、战损 %d 次，全场节奏稳居上风", ev.Score, deaths),
			Category: "mixed",
		})
	}
	if (in.PressureSurviveSec >= 120 && deaths <= 1) ||
		(air != nil && air.MissileThreatPeaks >= 2 && deaths == 0) ||
		(in.DroneSec >= 90 && deaths == 0) {
		reason := fmt.Sprintf("高压区周旋 %ds 仅战损 %d 次，白嫖视野与牵制", in.PressureSurviveSec, deaths)
		if air != nil && air.MissileThreatPeaks >= 2 && deaths == 0 {
			reason = fmt.Sprintf("%d 次直面高危空空导弹扇区威胁仍全身而退", air.MissileThreatPeaks)
		}
		addTitle(MatchTitle{
			ID:       "caochuan_arrows",
			Name:     "草船借箭",
			Allusion: "《三国演义》诸葛亮大雾借箭，敌火纷飞而我方毫发无伤。",
			Reason:   reason,
			Category: "mixed",
		})
	}
	if (in.NearbyAllyLosses >= 2 && (in.PressureSurviveSec >= 90 || avgLifeMin >= 2.5)) ||
		(air != nil && air.MissileThreatPeaks >= 3 && aliveSec >= 120) {
		reason := fmt.Sprintf("附近 %d 名友军连续失守后仍孤身顶住侧翼", in.NearbyAllyLosses)
		if air != nil && air.MissileThreatPeaks >= 3 {
			reason = fmt.Sprintf("空战遭遇 %d 次多向导弹高危包夹仍顽强周旋", air.MissileThreatPeaks)
		}
		addTitle(MatchTitle{
			ID:       "gaixia_siege",
			Name:     "兵困垓下",
			Allusion: "《史记·项羽本纪》四面楚歌之下仍奋力突围死战。",
			Reason:   reason,
			Category: "mixed",
		})
	}
	if in.HoldZoneSec >= 150 && deaths >= 2 {
		addTitle(MatchTitle{
			ID:       "masu_jieting",
			Name:     "马谡守街亭",
			Allusion: "《三国志》固守险要却未能保住防线，虽死犹守。",
			Reason:   fmt.Sprintf("长期低速卡线 %ds 但仍累计战损 %d 次", in.HoldZoneSec, deaths),
			Category: "ground",
		})
	}
	if deaths >= 2 && avgLifeMin < 1.8 && in.DistanceM >= 600 {
		addTitle(MatchTitle{
			ID:       "yishui_farewell",
			Name:     "风萧萧兮易水寒",
			Allusion: "《战国策》壮士一去不复还，高频前压换血。",
			Reason:   fmt.Sprintf("高频机动 %dm，单命均存 %.1f 分钟、战损 %d 次", in.DistanceM, avgLifeMin, deaths),
			Category: "ground",
		})
	}
	if levelDrops > 0 && maxBombAltM >= 2500.0 {
		addTitle(MatchTitle{
			ID:       "high_alt_ccrp",
			Name:     "高空神算 · 运筹帷幄",
			Allusion: "《史记》运筹帷幄之中，决胜千里之外。",
			Reason:   fmt.Sprintf("%.0fm 高空平飞 CCRP 精准投弹 %d 波次", maxBombAltM, levelDrops),
			Category: "air",
		})
	}

	return titles
}
