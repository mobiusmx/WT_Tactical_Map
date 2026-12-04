package store

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

type MatchedLayout struct {
	Mode         string  `json:"mode"` // "domination" | "battle" | "conquest" | "unknown"
	Label        string  `json:"label"`
	CapCount     int     `json:"cap_count"`
	ScaleVariant string  `json:"scale_variant,omitempty"` // "compact" | "large" | ""
	LayoutID     string  `json:"layout_id,omitempty"`
	LayoutName   string  `json:"layout_name,omitempty"`
	CapSignature string  `json:"cap_signature,omitempty"`
	Confidence   float64 `json:"confidence"`
}

// DetectBattleLayout infers the live match layout (domination / battle / conquest)
// and map scale variant (compact vs large) from capture zones, grid_size, and
// workbench_meta.layouts.
func DetectBattleLayout(mapInfo map[string]any, objects []map[string]any, mapEntry map[string]any) MatchedLayout {
	type pt struct{ x, y float64 }
	var caps []pt
	var allySpawns []pt
	var enemySpawns []pt

	for _, o := range objects {
		if o == nil {
			continue
		}
		role, _ := o["role"].(string)
		x, okX := toFloat64(o["x"])
		y, okY := toFloat64(o["y"])
		if !okX || !okY {
			continue
		}
		switch role {
		case "capture_zone":
			caps = append(caps, pt{x, y})
		case "spawn_ally":
			tLow, _ := o["type"].(string)
			if strings.Contains(strings.ToLower(tLow), "tank") || !strings.Contains(strings.ToLower(tLow), "air") {
				allySpawns = append(allySpawns, pt{x, y})
			}
		case "spawn_enemy":
			tLow, _ := o["type"].(string)
			if strings.Contains(strings.ToLower(tLow), "tank") || !strings.Contains(strings.ToLower(tLow), "air") {
				enemySpawns = append(enemySpawns, pt{x, y})
			}
		}
	}

	capCount := len(caps)
	mode := "unknown"
	label := "未知布局"
	targetPostfix := ""
	switch {
	case capCount >= 3:
		mode = "domination"
		label = "支配 · 三点占领"
		targetPostfix = "_dom"
	case capCount == 2:
		mode = "battle"
		label = "战区 · 双基地战斗"
		targetPostfix = "_bttl"
	case capCount == 1:
		mode = "conquest"
		label = "单点争夺"
		targetPostfix = "_conq"
	}

	sigParts := make([]string, 0, len(caps))
	for _, c := range caps {
		sigParts = append(sigParts, fmt.Sprintf("%d,%d", int(math.Round(c.x*100)), int(math.Round(c.y*100))))
	}
	sort.Strings(sigParts)
	capSig := strings.Join(sigParts, ";")

	// Determine scale variant (compact city vs large province) from grid_size vs physical_hints
	scaleVariant := ""
	var curGridW float64
	if mapInfo != nil {
		if gs, ok := safeFloatPair(mapInfo["grid_size"]); ok && gs[0] > 0 {
			curGridW = gs[0]
		}
	}
	if curGridW > 0 && mapEntry != nil {
		if hints, ok := mapEntry["physical_hints"].([]any); ok && len(hints) > 1 {
			maxHintGrid := 0.0
			minHintGrid := math.MaxFloat64
			for _, rawH := range hints {
				if hMap, ok := rawH.(map[string]any); ok {
					if gs, ok2 := safeFloatPair(hMap["grid_size"]); ok2 && gs[0] > 0 {
						if gs[0] > maxHintGrid {
							maxHintGrid = gs[0]
						}
						if gs[0] < minHintGrid {
							minHintGrid = gs[0]
						}
					}
				}
			}
			if maxHintGrid > 0 && minHintGrid < maxHintGrid*0.85 {
				if curGridW < maxHintGrid*0.75 {
					scaleVariant = "compact"
				} else {
					scaleVariant = "large"
				}
			}
		}
	}

	// Optional Conquest index (1/2/3) by lateral projection along ally->enemy axis
	conqHint := ""
	if mode == "conquest" && len(caps) == 1 {
		c := caps[0]
		latVal := c.x
		if len(allySpawns) > 0 && len(enemySpawns) > 0 {
			ax, ay := allySpawns[0].x, allySpawns[0].y
			ex, ey := enemySpawns[0].x, enemySpawns[0].y
			dx, dy := ex-ax, ey-ay
			ln := math.Hypot(dx, dy)
			if ln > 0.05 {
				latX, latY := -dy/ln, dx/ln
				proj := (c.x-(ax+ex)/2)*latX + (c.y-(ay+ey)/2)*latY
				latVal = 0.5 + proj
			}
		}
		switch {
		case latVal < 0.42:
			conqHint = "1"
		case latVal > 0.58:
			conqHint = "3"
		default:
			conqHint = "2"
		}
	}

	bestLayoutID := ""
	bestLayoutName := ""
	bestScore := -1
	if mapEntry != nil {
		if meta, ok := mapEntry["workbench_meta"].(map[string]any); ok {
			if layouts, ok := meta["layouts"].([]any); ok {
				for _, rawL := range layouts {
					lm, ok := rawL.(map[string]any)
					if !ok {
						continue
					}
					lid, _ := lm["id"].(string)
					lname, _ := lm["name"].(string)
					lpost, _ := lm["postfix"].(string)
					lidLow := strings.ToLower(lid)
					postLow := strings.ToLower(lpost)

					sc := 0
					if targetPostfix != "" {
						if strings.HasPrefix(postLow, targetPostfix) || strings.Contains(lidLow, targetPostfix) {
							sc += 10
						} else {
							continue
						}
					}
					if conqHint != "" && (strings.HasSuffix(postLow, conqHint) || strings.HasSuffix(lidLow, "conq"+conqHint)) {
						sc += 4
					}
					if scaleVariant == "large" && (strings.Contains(lidLow, "province") || strings.Contains(lname, "大")) {
						sc += 3
					} else if scaleVariant == "compact" && !strings.Contains(lidLow, "province") && !strings.Contains(lname, "大") {
						sc += 2
					}
					if !strings.Contains(lidLow, "_02") {
						sc += 1
					}
					if sc > bestScore {
						bestScore = sc
						bestLayoutID = lid
						bestLayoutName = lname
					}
				}
			}
		}
	}

	conf := 0.0
	if mode != "unknown" {
		conf = 0.75
		if bestLayoutID != "" {
			conf = 0.92
		}
	}

	return MatchedLayout{
		Mode:         mode,
		Label:        label,
		CapCount:     capCount,
		ScaleVariant: scaleVariant,
		LayoutID:     bestLayoutID,
		LayoutName:   bestLayoutName,
		CapSignature: capSig,
		Confidence:   conf,
	}
}
