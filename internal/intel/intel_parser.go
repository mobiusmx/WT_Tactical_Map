package intel

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	groundBlacklistPattern = regexp.MustCompile(`(?i)\b(?:tiger\s*(?:ii|iip|h1|e|1|2)|king\s*tiger|konigstiger|pzkpfw|panther|leopard|maus|su-(?:57|76|85|100|122|152)|isu-(?:122|152)|asu-(?:57|85)|2s\d+|zsu-|bmp-|bmd-|btr-|t-(?:34|44|54|55|62|64|72|80|90)|is-(?:1|2|3|4|6|7)|kv-(?:1|2|85)|m4a\d|m18|m24|m26|m41|m46|m47|m48|m60|m1a\d|abrams|challenger|chieftain|centurion|sherman|pershing|hellcat|pantsir|tunguska|gepard|flakpanzer|ostwind|wirbelwind|sdkfz|sd\.kfz)\b|(?:坦克|自行火炮|坦歼|防空车|装甲车|步兵战车|虎式|黑豹|谢尔曼|潘兴|鼠式)`)
	airVehiclePattern      = regexp.MustCompile(`(?i)(?:\b(?:p-?38|p-?39|p-?40|p-?47|p-?51|p-?61|p-?63|f4u|f6f|f8f|f7f|f2g|f-?4|f-?5|f-?8|f-?14|f-?15|f-?16|f/a-?18|fa-?18|f-?20|f-?22|f-?35|f-?80|f-?84|f-?86|f-?89|f-?100|f-?104|f-?105|f-?111|a-?10|a-?20|a-?26|a-?36|a-?4|a-?6|a-?7|av-?8|b-?17|b-?24|b-?25|b-?26|b-?29|b-?57|sb2c|sbd|tbf|tbd|pbj|bf\s*109|bf\s*110|fw\s*190|ta\s*152|me\s*262|me\s*163|me\s*410|ju\s*87|ju\s*88|ju\s*188|ju\s*288|he\s*111|he\s*162|he\s*177|do\s*217|do\s*335|ar\s*234|hs\s*129|mig-?\d+|su-?(?:6|7|9|11|17|22|24|25|27|30|33|34|35|39)|yak-?\d+|la-?\d+|lagg|i-?15|i-?16|i-?153|i-?185|il-?2|il-?10|il-?28|pe-?2|pe-?8|tu-?2|tu-?4|tu-?14|spitfire|hurricane|typhoon|tempest|mosquito|lancaster|beaufighter|meteor|vampire|venom|hunter|javelin|lightning|harrier|seafire|firefly|wyvern|shackleton|buccaneer|tornado|eurofighter|mirage|mystere|ouragan|etendard|rafale|a6m|ki-?\d+|j2m|n1k|b7a|g4m|r2y2|j-?\d+|q-?5|jh-?7|j-?21|j-?29|j-?32|j-?35|ja\s*37|aj\s*37|ajs\s*37|jas\s*39|gripen|draken|viggen|g\.?55|g\.?91|c\.?202|c\.?205|re\.?2005|sm\.?79|ah-?1|ah-?6|ah-?64|uh-?1|oh-?58|mh-?60|ka-?29|ka-?50|ka-?52|mi-?4|mi-?8|mi-?24|mi-?28|mi-?35|z-?9|z-?10|z-?11|z-?19|bo\s*105|ec-?665|sa\s*313|sa\s*316|sa\s*341|sa\s*342|gazelle|alouette|lynx|g-lynx|rooivalk|apache|cobra|huey|hind|havoc|alligator|mangusta|a-?129|t-?129|tiger\s*(?:uht|had|hap))[a-z0-9-]*\b|(?:直|直升机|武直|战斗机|轰炸机|攻击机|强击机|截击机|歼-|强-|轰-|伊尔-|雅克-|米格-|喷火|飓风|野马|雷电|零战|斯图卡))`)
)

func normalizeHudText(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		switch {
		case r == '\u3000' || r == '\u00a0' || r == '\u202f' || r == '\u205f' || (r >= '\u2000' && r <= '\u200a'):
			b.WriteRune(' ')
		case (r >= '\u200b' && r <= '\u200f') || (r >= '\u202a' && r <= '\u202e') || r == '\u2060' || r == '\ufeff':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

func isDecorationSymbol(r rune) bool {
	if r >= 0xE000 && r <= 0xF8FF {
		return true
	}
	switch r {
	case '▀', '▄', '▃', '▂', '▁', '▅', '▆', '▇', '█', '▉', '▊', '▋', '▌', '▍', '▎', '▏',
		'␗', '␘', '␙', '␚', '◄', '►', '◊', '★', '☆', '◌', '●', '◆', '▲', '▼':
		return true
	}
	return false
}

// CleanVehicleName strips War Thunder private-use nation/premium icons and directional marks
// while preserving vehicle parentheses, hyphens, and slashes (e.g. "Tiger II (H)", "F/A-18C (Late)").
func CleanVehicleName(raw string) string {
	if raw == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(raw))
	for _, r := range raw {
		if r == '\u3000' {
			b.WriteRune(' ')
			continue
		}
		if r == '\u200e' || r == '\u200f' || r == '\ufeff' || isDecorationSymbol(r) {
			continue
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(strings.TrimSpace(b.String())), " ")
}

// IsAirVehicleName reports whether a vehicle display name corresponds to a fixed-wing aircraft or helicopter.
func IsAirVehicleName(vehicle string, airLookup AirLookupFunc) bool {
	cleaned := CleanVehicleName(vehicle)
	if cleaned == "" {
		return false
	}
	if groundBlacklistPattern.MatchString(cleaned) {
		return false
	}
	if airLookup != nil {
		if isAir, known := airLookup(cleaned); known {
			return isAir
		}
	}
	return airVehiclePattern.MatchString(cleaned)
}

// ExtractActorAndVehicle extracts player name and parenthesized vehicle name using reverse balanced-paren scanning.
// Supports squad tags (e.g. "[ABC] Player Name"), symbols, spaces, and nested vehicle parentheses
// (e.g. "M4A3 (76) W", "Tiger II (H)", "F/A-18C (Late)", "Sd.Kfz. 234/2").
func ExtractActorAndVehicle(segment string) (playerName string, vehicleName string) {
	s := normalizeHudText(segment)
	s = strings.TrimRight(s, ".。!！;；,，")
	s = strings.TrimSpace(s)
	if s == "" {
		return "", ""
	}

	runes := []rune(s)
	n := len(runes)
	if n == 0 {
		return "", ""
	}

	last := runes[n-1]
	if last == ')' || last == '）' {
		depth := 0
		openIdx := -1
		for i := n - 1; i >= 0; i-- {
			r := runes[i]
			if r == ')' || r == '）' {
				depth++
			} else if r == '(' || r == '（' {
				depth--
				if depth == 0 {
					openIdx = i
					break
				}
			}
		}
		if openIdx >= 0 {
			veh := CleanVehicleName(string(runes[openIdx+1 : n-1]))
			player := strings.TrimSpace(string(runes[:openIdx]))
			// Handle War Thunder bot / single-token "(Vehicle)" without player name
			if player == "" {
				return veh, veh
			}
			return player, veh
		}
	}

	cleaned := CleanVehicleName(s)
	return cleaned, ""
}

func isWordBoundaryRune(r rune) bool {
	return unicode.IsSpace(r) || r == ')' || r == '）' || r == '(' || r == '（' || r == ',' || r == '.' || r == ':'
}

// findTwoActorVerbSplit locates the verb split position in "<killer> <verb> <victim>".
// When multiple matches exist (e.g., player nickname contains "摧毁"), it prefers a match
// whose left side ends with a closing parenthesis or is "你"/"You".
func findTwoActorVerbSplit(text, verb string, needLeadingSpace, needTrailingSpace bool) int {
	lowText := strings.ToLower(text)
	lowVerb := strings.ToLower(verb)
	offset := 0
	fallbackIdx := -1

	for {
		idx := strings.Index(lowText[offset:], lowVerb)
		if idx < 0 {
			break
		}
		abs := offset + idx
		end := abs + len(lowVerb)

		okLead := true
		if needLeadingSpace && abs > 0 {
			prev := rune(lowText[abs-1])
			okLead = isWordBoundaryRune(prev)
		}
		okTrail := true
		if needTrailingSpace && end < len(lowText) {
			next := rune(lowText[end])
			okTrail = isWordBoundaryRune(next)
		}

		if okLead && okTrail && abs > 0 && end < len(text) {
			leftTrim := strings.TrimSpace(text[:abs])
			if leftTrim != "" {
				if strings.HasSuffix(leftTrim, ")") || strings.HasSuffix(leftTrim, "）") ||
					strings.EqualFold(leftTrim, "你") || strings.EqualFold(leftTrim, "you") {
					return abs
				}
				if fallbackIdx < 0 {
					fallbackIdx = abs
				}
			}
		}
		offset = abs + 1
		if offset >= len(lowText) {
			break
		}
	}
	return fallbackIdx
}

func findVerbBoundary(text, verb string, needLeadingSpace, needTrailingSpace bool) int {
	lowText := strings.ToLower(text)
	lowVerb := strings.ToLower(verb)
	offset := 0
	for {
		idx := strings.Index(lowText[offset:], lowVerb)
		if idx < 0 {
			return -1
		}
		abs := offset + idx
		end := abs + len(lowVerb)

		okLead := true
		if needLeadingSpace && abs > 0 {
			prev := rune(lowText[abs-1])
			okLead = isWordBoundaryRune(prev)
		}
		okTrail := true
		if needTrailingSpace && end < len(lowText) {
			next := rune(lowText[end])
			okTrail = isWordBoundaryRune(next)
		}
		if okLead && okTrail {
			return abs
		}
		offset = abs + 1
		if offset >= len(lowText) {
			return -1
		}
	}
}

type verbRule struct {
	verb              string
	action            ParsedActionKind
	isAirVerb         bool
	needLeadingSpace  bool
	needTrailingSpace bool
}

// Ordered longest-match first so "摧毁了" precedes "摧毁", "严重损伤了" precedes "重创", etc.
var twoActorVerbRules = []verbRule{
	{verb: "击落了", action: ActionKill, isAirVerb: true},
	{verb: "击落", action: ActionKill, isAirVerb: true},
	{verb: "摧毁了", action: ActionKill},
	{verb: "摧毁", action: ActionKill},
	{verb: "击毁了", action: ActionKill},
	{verb: "击毁", action: ActionKill},
	{verb: "击沉了", action: ActionKill},
	{verb: "击沉", action: ActionKill},
	{verb: "撞毁了", action: ActionKill},
	{verb: "撞毁", action: ActionKill},
	{verb: "消灭了", action: ActionKill},
	{verb: "消灭", action: ActionKill},
	{verb: "烧毁了", action: ActionKill},
	{verb: "烧毁", action: ActionKill},
	{verb: "炸毁了", action: ActionKill},
	{verb: "炸毁", action: ActionKill},
	{verb: "击毙了", action: ActionKill},
	{verb: "击毙", action: ActionKill},

	{verb: "造成了严重损伤", action: ActionDamage},
	{verb: "造成了致命伤害", action: ActionDamage},
	{verb: "造成严重损伤", action: ActionDamage},
	{verb: "造成致命伤害", action: ActionDamage},
	{verb: "严重损伤了", action: ActionDamage},
	{verb: "严重损伤", action: ActionDamage},
	{verb: "严重击伤了", action: ActionDamage},
	{verb: "严重击伤", action: ActionDamage},
	{verb: "严重受损", action: ActionDamage},
	{verb: "致命伤害", action: ActionDamage},
	{verb: "击伤了", action: ActionDamage},
	{verb: "击伤", action: ActionDamage},
	{verb: "重创了", action: ActionDamage},
	{verb: "重创", action: ActionDamage},
	{verb: "引燃了", action: ActionDamage},
	{verb: "引燃", action: ActionDamage},
	{verb: "点燃了", action: ActionDamage},
	{verb: "点燃", action: ActionDamage},

	{verb: "shot down", action: ActionKill, isAirVerb: true, needLeadingSpace: true, needTrailingSpace: true},
	{verb: "destroyed", action: ActionKill, needLeadingSpace: true, needTrailingSpace: true},
	{verb: "severely damaged", action: ActionDamage, needLeadingSpace: true, needTrailingSpace: true},
	{verb: "critically damaged", action: ActionDamage, needLeadingSpace: true, needTrailingSpace: true},
	{verb: "set afire", action: ActionDamage, needLeadingSpace: true, needTrailingSpace: true},
}

var crashVerbRules = []struct {
	verb      string
	isAirVerb bool
}{
	{verb: "已坠毁", isAirVerb: true},
	{verb: "坠毁了", isAirVerb: true},
	{verb: "坠毁", isAirVerb: true},
	{verb: "坠海了", isAirVerb: true},
	{verb: "坠海", isAirVerb: true},
	{verb: "跳伞了", isAirVerb: true},
	{verb: "跳伞", isAirVerb: true},
	{verb: "已离开载具"},
	{verb: "离开了载具"},
	{verb: "离开载具"},
	{verb: "已击毁"},
	{verb: "已摧毁"},
	{verb: "起火烧毁"},
	{verb: "燃烧殆尽"},
	{verb: "失事", isAirVerb: true},
	{verb: "撞地", isAirVerb: true},
	{verb: "触雷"},
	{verb: "已沉没"},
	{verb: "沉没"},
	{verb: "自毁了"},
	{verb: "自毁"},
	{verb: "淹死了"},
	{verb: "烧毁了"},
	{verb: "has crashed", isAirVerb: true},
	{verb: "crashed", isAirVerb: true},
	{verb: "has left the vehicle"},
	{verb: "left the vehicle"},
	{verb: "bailed out", isAirVerb: true},
	{verb: "drowned"},
	{verb: "burned down"},
	{verb: "wrecked"},
	{verb: "self-destructed"},
}

func resolveSelfName(raw string, configuredOwner string) string {
	trimmed := strings.TrimSpace(raw)
	low := strings.ToLower(trimmed)
	if low == "你" || low == "you" {
		if strings.TrimSpace(configuredOwner) != "" {
			return strings.TrimSpace(configuredOwner)
		}
		return "You"
	}
	return trimmed
}

func legacyKindFromActionAndHint(action ParsedActionKind, hint FactionHint) ParsedEventKind {
	switch action {
	case ActionKill:
		switch hint {
		case HintKillerEnemy:
			return EventEnemyKillAlly
		case HintKillerAlly:
			return EventAllyKillEnemy
		}
	case ActionDamage:
		switch hint {
		case HintKillerEnemy:
			return EventEnemyDamageAlly
		case HintKillerAlly:
			return EventAllyDamageEnemy
		}
	case ActionCrash:
		switch hint {
		case HintActorEnemy:
			return EventEnemyCrash
		case HintActorAlly:
			return EventAllyCrash
		}
	}
	return EventUnknown
}

// ParseHudDamage parses a single War Thunder /hudmsg damage item into a structured combat event.
func ParseHudDamage(item HudItem, configuredOwner string, airLookup AirLookupFunc) ParsedHudEvent {
	msg := normalizeHudText(item.Msg)
	out := ParsedHudEvent{
		Kind:        EventUnknown,
		Action:      ActionUnknown,
		FactionHint: HintUnknown,
		RawMsg:      strings.TrimSpace(item.Msg),
		HudID:       item.ID,
	}
	if msg == "" {
		return out
	}

	low := strings.ToLower(msg)

	// 1. Passive self-death: "你被 X 击毁/击落" or "You were destroyed/shot down by X"
	for _, pat := range []struct {
		prefix    string
		suffix    string
		isAirVerb bool
	}{
		{prefix: "你被 ", suffix: " 击落", isAirVerb: true},
		{prefix: "你被", suffix: "击落", isAirVerb: true},
		{prefix: "你被 ", suffix: " 击毁"},
		{prefix: "你被", suffix: "击毁"},
		{prefix: "你被 ", suffix: " 摧毁"},
		{prefix: "你被", suffix: "摧毁"},
		{prefix: "你被 ", suffix: " 击沉"},
		{prefix: "你被", suffix: "击沉"},
		{prefix: "你被 ", suffix: " 炸毁"},
		{prefix: "你被", suffix: "炸毁"},
		{prefix: "你被 ", suffix: " 烧毁"},
		{prefix: "你被", suffix: "烧毁"},
	} {
		if strings.HasPrefix(msg, pat.prefix) && strings.Contains(msg, pat.suffix) {
			rest := strings.TrimPrefix(msg, pat.prefix)
			if idx := strings.LastIndex(rest, pat.suffix); idx >= 0 {
				killerSeg := strings.TrimSpace(rest[:idx])
				kName, kVeh := ExtractActorAndVehicle(killerSeg)
				if kName == "" && kVeh != "" {
					kName = kVeh
				}
				if kName != "" {
					out.Action = ActionKill
					out.FactionHint = HintKillerEnemy
					out.Kind = EventEnemyKillAlly
					out.KillerName = kName
					out.KillerVehicle = kVeh
					out.VictimName = resolveSelfName("你", configuredOwner)
					out.IsAirVerb = pat.isAirVerb
					out.KillerIsAir = IsAirVehicleName(kVeh, airLookup)
					out.VictimIsAir = pat.isAirVerb
					return out
				}
			}
		}
	}

	for _, pat := range []struct {
		phrase    string
		isAirVerb bool
	}{
		{phrase: "you were shot down by ", isAirVerb: true},
		{phrase: "you have been shot down by ", isAirVerb: true},
		{phrase: "you were destroyed by "},
		{phrase: "you have been destroyed by "},
	} {
		if idx := strings.Index(low, pat.phrase); idx >= 0 {
			killerSeg := strings.TrimSpace(msg[idx+len(pat.phrase):])
			kName, kVeh := ExtractActorAndVehicle(killerSeg)
			if kName == "" && kVeh != "" {
				kName = kVeh
			}
			if kName != "" {
				out.Action = ActionKill
				out.FactionHint = HintKillerEnemy
				out.Kind = EventEnemyKillAlly
				out.KillerName = kName
				out.KillerVehicle = kVeh
				out.VictimName = resolveSelfName("You", configuredOwner)
				out.IsAirVerb = pat.isAirVerb
				out.KillerIsAir = IsAirVehicleName(kVeh, airLookup)
				out.VictimIsAir = pat.isAirVerb
				return out
			}
		}
	}

	// 1b. Passive generic: "<victim> was destroyed by <killer>" / "<victim> was shot down by <killer>"
	for _, pat := range []struct {
		phrase    string
		isAirVerb bool
	}{
		{phrase: " was shot down by ", isAirVerb: true},
		{phrase: " has been shot down by ", isAirVerb: true},
		{phrase: " was destroyed by "},
		{phrase: " has been destroyed by "},
	} {
		if idx := strings.Index(low, pat.phrase); idx > 0 {
			vSeg := strings.TrimSpace(msg[:idx])
			kSeg := strings.TrimSpace(msg[idx+len(pat.phrase):])
			vName, vVeh := ExtractActorAndVehicle(vSeg)
			kName, kVeh := ExtractActorAndVehicle(kSeg)
			if kName != "" && vName != "" {
				hint := HintUnknown
				if item.Enemy {
					hint = HintKillerEnemy
				}
				out.Action = ActionKill
				out.FactionHint = hint
				out.Kind = legacyKindFromActionAndHint(ActionKill, hint)
				out.KillerName = kName
				out.KillerVehicle = kVeh
				out.VictimName = vName
				out.VictimVehicle = vVeh
				out.IsAirVerb = pat.isAirVerb
				out.KillerIsAir = IsAirVehicleName(kVeh, airLookup)
				out.VictimIsAir = pat.isAirVerb || IsAirVehicleName(vVeh, airLookup)
				return out
			}
		}
	}

	// 1c. Generalized Chinese passive: "<victim> 被 <killer> 击落/击毁/摧毁/击沉/烧毁/炸毁/击毙"
	if ok := parseCNPassive(msg, item, configuredOwner, airLookup, &out); ok {
		return out
	}

	// 1d. Chinese "将/对/使" patterns: "<killer> 将 <victim> 击毁", "<killer> 对 <victim> 造成...", "<killer> 使 <victim> 着火"
	if ok := parseCNBaDuiShi(msg, item, configuredOwner, airLookup, &out); ok {
		return out
	}

	// 2. Active two-actor kill/damage verbs: "<killer> <verb> <victim>"
	for _, rule := range twoActorVerbRules {
		idx := findTwoActorVerbSplit(msg, rule.verb, rule.needLeadingSpace, rule.needTrailingSpace)
		if idx <= 0 {
			continue
		}
		left := strings.TrimSpace(msg[:idx])
		right := strings.TrimSpace(msg[idx+len(rule.verb):])
		if left == "" || right == "" {
			continue
		}
		if strings.HasPrefix(strings.ToLower(right), "by ") {
			continue
		}

		kName, kVeh := ExtractActorAndVehicle(left)
		vName, vVeh := ExtractActorAndVehicle(right)
		leftIsYou := strings.EqualFold(strings.TrimSpace(left), "你") || strings.EqualFold(strings.TrimSpace(left), "you")
		if leftIsYou {
			kName = resolveSelfName(left, configuredOwner)
			kVeh = ""
		}
		rightIsYou := strings.EqualFold(strings.TrimSpace(right), "你") || strings.EqualFold(strings.TrimSpace(right), "you")
		if rightIsYou {
			vName = resolveSelfName(right, configuredOwner)
			vVeh = ""
		}

		if kName == "" && vName == "" {
			continue
		}

		hint := HintUnknown
		if leftIsYou {
			hint = HintKillerAlly
		} else if rightIsYou {
			hint = HintKillerEnemy
		} else if item.Enemy {
			hint = HintKillerEnemy
		}

		out.Action = rule.action
		out.FactionHint = hint
		out.Kind = legacyKindFromActionAndHint(rule.action, hint)
		out.KillerName = kName
		out.KillerVehicle = kVeh
		out.VictimName = vName
		out.VictimVehicle = vVeh
		out.IsAirVerb = rule.isAirVerb
		out.KillerIsAir = IsAirVehicleName(kVeh, airLookup)
		out.VictimIsAir = rule.isAirVerb || IsAirVehicleName(vVeh, airLookup)
		return out
	}

	// 2b. Modern War Thunder arrow / weapon / icon-separated kill-feed formats:
	// e.g. "倔乡胡 (M7) -> M61 -> wczhendezhishila (四号坦克 H 型)" or PUA/icon weapon dividers
	if ok := parseArrowOrWeaponSeparated(msg, item, configuredOwner, airLookup, &out); ok {
		return out
	}

	// 3. Single-actor crash / leave vehicle / bail out
	for _, cr := range crashVerbRules {
		idx := findVerbBoundary(msg, cr.verb, false, false)
		if idx <= 0 {
			continue
		}
		actorSeg := strings.TrimSpace(msg[:idx])
		if actorSeg == "" {
			continue
		}
		tail := strings.TrimSpace(msg[idx+len(cr.verb):])
		tail = strings.TrimRight(tail, ".。!！")
		if tail != "" {
			continue
		}
		name, veh := ExtractActorAndVehicle(actorSeg)
		if name == "" {
			continue
		}
		hint := HintUnknown
		if item.Enemy {
			hint = HintActorEnemy
		}
		out.Action = ActionCrash
		out.FactionHint = hint
		out.Kind = legacyKindFromActionAndHint(ActionCrash, hint)
		out.VictimName = name
		out.VictimVehicle = veh
		out.IsAirVerb = cr.isAirVerb
		out.VictimIsAir = cr.isAirVerb || IsAirVehicleName(veh, airLookup)
		return out
	}

	return out
}

func isSelfPronoun(s string) bool {
	t := strings.TrimSpace(s)
	return t == "你" || strings.EqualFold(t, "you")
}

func applyTwoActorResult(
	left, right, weapon string,
	action ParsedActionKind,
	isAirVerb bool,
	item HudItem,
	configuredOwner string,
	airLookup AirLookupFunc,
	out *ParsedHudEvent,
) bool {
	kName, kVeh := ExtractActorAndVehicle(left)
	vName, vVeh := ExtractActorAndVehicle(right)
	leftIsYou := isSelfPronoun(left)
	if leftIsYou {
		kName = resolveSelfName(left, configuredOwner)
		kVeh = ""
	}
	rightIsYou := isSelfPronoun(right)
	if rightIsYou {
		vName = resolveSelfName(right, configuredOwner)
		vVeh = ""
	}
	if kName == "" || vName == "" {
		return false
	}

	hint := HintUnknown
	if leftIsYou {
		hint = HintKillerAlly
	} else if rightIsYou {
		hint = HintKillerEnemy
	} else if item.Enemy {
		hint = HintKillerEnemy
	}

	cleanWeapon := CleanVehicleName(weapon)
	kAir := IsAirVehicleName(kVeh, airLookup)
	if !kAir && cleanWeapon != "" && !groundBlacklistPattern.MatchString(kVeh) && isAirWeaponHint(weapon) {
		kAir = true
	}

	out.Action = action
	out.FactionHint = hint
	out.Kind = legacyKindFromActionAndHint(action, hint)
	out.KillerName = kName
	out.KillerVehicle = kVeh
	out.VictimName = vName
	out.VictimVehicle = vVeh
	out.Weapon = cleanWeapon
	out.IsAirVerb = isAirVerb
	out.KillerIsAir = kAir
	out.VictimIsAir = isAirVerb || IsAirVehicleName(vVeh, airLookup)
	return true
}

func isAirWeaponHint(s string) bool {
	if s == "" {
		return false
	}
	if strings.Contains(s, "✈") {
		return true
	}
	low := strings.ToLower(s)
	for _, kw := range []string{
		"aim-", "r-60", "r-73", "r-27", "r-77", "pl-", "magic", "python",
		"fab-", "gbu-", "agm-", "kh-", "炸弹", "导弹", "空空",
	} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func isDamageWeaponOrHint(s string) bool {
	if s == "" {
		return false
	}
	if strings.Contains(s, "🔥") {
		return true
	}
	low := strings.ToLower(s)
	for _, kw := range []string{"起火", "着火", "重创", "严重损伤", "致命", "fire", "crit"} {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

func parseCNPassive(msg string, item HudItem, configuredOwner string, airLookup AirLookupFunc, out *ParsedHudEvent) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(msg), ".。!！;；,， ")
	if trimmed == "" {
		return false
	}
	suffixes := []struct {
		suffix    string
		isAirVerb bool
	}{
		{"击落了", true}, {"击落", true},
		{"击毁了", false}, {"击毁", false},
		{"摧毁了", false}, {"摧毁", false},
		{"击沉了", false}, {"击沉", false},
		{"烧毁了", false}, {"烧毁", false},
		{"炸毁了", false}, {"炸毁", false},
		{"击毙了", false}, {"击毙", false},
	}

	var matchedSuffix string
	var matchedAir bool
	for _, sf := range suffixes {
		if strings.HasSuffix(trimmed, sf.suffix) {
			matchedSuffix = sf.suffix
			matchedAir = sf.isAirVerb
			break
		}
	}
	if matchedSuffix == "" {
		return false
	}

	body := strings.TrimSpace(strings.TrimSuffix(trimmed, matchedSuffix))
	// Scan for "被" outside parentheses
	depth := 0
	beiIdx := -1
	for idx, r := range body {
		if r == '(' || r == '（' {
			depth++
			continue
		}
		if r == ')' || r == '）' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth == 0 && r == '被' {
			vPart := strings.TrimSpace(body[:idx])
			kPart := strings.TrimSpace(body[idx+len("被"):])
			if vPart != "" && kPart != "" &&
				(isSelfPronoun(vPart) || strings.HasSuffix(vPart, ")") || strings.HasSuffix(vPart, "）") ||
					strings.HasSuffix(kPart, ")") || strings.HasSuffix(kPart, "）")) {
				beiIdx = idx
				break
			}
		}
	}
	if beiIdx <= 0 {
		return false
	}
	victimSeg := strings.TrimSpace(body[:beiIdx])
	killerSeg := strings.TrimSpace(body[beiIdx+len("被"):])
	return applyTwoActorResult(killerSeg, victimSeg, "", ActionKill, matchedAir, item, configuredOwner, airLookup, out)
}

func parseCNBaDuiShi(msg string, item HudItem, configuredOwner string, airLookup AirLookupFunc, out *ParsedHudEvent) bool {
	trimmed := strings.TrimRight(strings.TrimSpace(msg), ".。!！;；,， ")
	if trimmed == "" {
		return false
	}

	type clausePattern struct {
		mid       string
		suffix    string
		action    ParsedActionKind
		isAirVerb bool
	}
	patterns := []clausePattern{
		{mid: "将", suffix: "击落了", action: ActionKill, isAirVerb: true},
		{mid: "将", suffix: "击落", action: ActionKill, isAirVerb: true},
		{mid: "将", suffix: "击毁了", action: ActionKill},
		{mid: "将", suffix: "击毁", action: ActionKill},
		{mid: "将", suffix: "摧毁了", action: ActionKill},
		{mid: "将", suffix: "摧毁", action: ActionKill},
		{mid: "将", suffix: "击沉了", action: ActionKill},
		{mid: "将", suffix: "击沉", action: ActionKill},
		{mid: "将", suffix: "烧毁了", action: ActionKill},
		{mid: "将", suffix: "烧毁", action: ActionKill},
		{mid: "将", suffix: "炸毁了", action: ActionKill},
		{mid: "将", suffix: "炸毁", action: ActionKill},
		{mid: "对", suffix: "造成了严重损伤", action: ActionDamage},
		{mid: "对", suffix: "造成了致命伤害", action: ActionDamage},
		{mid: "对", suffix: "造成严重损伤", action: ActionDamage},
		{mid: "对", suffix: "造成致命伤害", action: ActionDamage},
		{mid: "使", suffix: "起火", action: ActionDamage},
		{mid: "使", suffix: "着火", action: ActionDamage},
	}

	for _, pat := range patterns {
		if !strings.HasSuffix(trimmed, pat.suffix) {
			continue
		}
		body := strings.TrimSpace(strings.TrimSuffix(trimmed, pat.suffix))
		depth := 0
		for idx, r := range body {
			if r == '(' || r == '（' {
				depth++
				continue
			}
			if r == ')' || r == '）' {
				if depth > 0 {
					depth--
				}
				continue
			}
			if depth == 0 && strings.HasPrefix(body[idx:], pat.mid) {
				left := strings.TrimSpace(body[:idx])
				right := strings.TrimSpace(body[idx+len(pat.mid):])
				if left != "" && right != "" &&
					(isSelfPronoun(left) || isSelfPronoun(right) ||
						strings.HasSuffix(left, ")") || strings.HasSuffix(left, "）") ||
						strings.HasSuffix(right, ")") || strings.HasSuffix(right, "）")) {
					if applyTwoActorResult(left, right, "", pat.action, pat.isAirVerb, item, configuredOwner, airLookup, out) {
						return true
					}
				}
			}
		}
	}
	return false
}

func isWeaponDividerRune(r rune) bool {
	if isDecorationSymbol(r) || (r >= 0x2400 && r <= 0x243F) {
		return true
	}
	switch r {
	case '⚔', '☠', '💥', '💣', '✈', '🔥', '🔫', '🚀', '🎯':
		return true
	}
	return false
}

func splitBetweenWeaponAndVictim(between string) (weapon string, victimName string, ok bool) {
	// 1. icon/hud_msg_mp_dmg/<token>
	const iconPrefix = "icon/hud_msg_mp_dmg/"
	if idx := strings.Index(between, iconPrefix); idx >= 0 {
		rest := between[idx:]
		spIdx := strings.IndexAny(rest, " \t")
		if spIdx > 0 {
			tok := strings.TrimSpace(rest[:spIdx])
			v := strings.TrimSpace(rest[spIdx:])
			if v != "" {
				return tok, v, true
			}
		}
	}

	// 2. PUA / WT weapon symbol divider
	lastIconEnd := -1
	for idx, r := range between {
		if isWeaponDividerRune(r) {
			lastIconEnd = idx + len(string(r))
		}
	}
	if lastIconEnd > 0 {
		after := strings.TrimSpace(between[lastIconEnd:])
		if after != "" {
			if sep := lastDoubleSpaceOrTab(after); sep >= 0 {
				wPre := strings.TrimSpace(between[:lastIconEnd])
				wMid := strings.TrimSpace(after[:sep])
				v := strings.TrimSpace(after[sep:])
				if v != "" {
					return strings.TrimSpace(wPre + " " + wMid), v, true
				}
			}
			return strings.TrimSpace(between[:lastIconEnd]), after, true
		}
	}

	// 3. Double-space or tab weapon separator (excluding chat/objective lines)
	for _, reject := range []string{":", "：", "占领", "获得", "成就", "任务", "captured", "achieved"} {
		if strings.Contains(strings.ToLower(between), reject) {
			return "", "", false
		}
	}
	if sep := lastDoubleSpaceOrTab(between); sep > 0 {
		w := strings.TrimSpace(between[:sep])
		v := strings.TrimSpace(between[sep:])
		if w != "" && v != "" {
			return w, v, true
		}
	}
	return "", "", false
}

func lastDoubleSpaceOrTab(s string) int {
	iTab := strings.LastIndexByte(s, '\t')
	iSp := strings.LastIndex(s, "  ")
	if iTab > iSp {
		return iTab
	}
	return iSp
}

func parseArrowOrWeaponSeparated(msg string, item HudItem, configuredOwner string, airLookup AirLookupFunc, out *ParsedHudEvent) bool {
	// A. Explicit arrows outside parentheses
	arrowTokens := []string{"-->", "->", "—>", "→", "➔", "➜", "➤", "⟶", "►", "»"}
	type span struct{ start, end int }
	var arrows []span
	depth := 0
	skipUntil := 0
	for idx, r := range msg {
		if idx < skipUntil {
			continue
		}
		if r == '(' || r == '（' {
			depth++
			continue
		}
		if r == ')' || r == '）' {
			if depth > 0 {
				depth--
			}
			continue
		}
		if depth != 0 {
			continue
		}
		rest := msg[idx:]
		for _, tok := range arrowTokens {
			if strings.HasPrefix(rest, tok) {
				arrows = append(arrows, span{start: idx, end: idx + len(tok)})
				skipUntil = idx + len(tok)
				break
			}
		}
	}

	if len(arrows) >= 1 {
		left := strings.TrimSpace(msg[:arrows[0].start])
		lastArr := arrows[len(arrows)-1]
		right := strings.TrimSpace(msg[lastArr.end:])
		weapon := ""
		if len(arrows) >= 2 {
			weapon = strings.TrimSpace(msg[arrows[0].end:lastArr.start])
		}
		if left != "" && right != "" {
			_, kVeh := ExtractActorAndVehicle(left)
			_, vVeh := ExtractActorAndVehicle(right)
			if kVeh != "" || vVeh != "" || isSelfPronoun(left) || isSelfPronoun(right) {
				act := ActionKill
				if isDamageWeaponOrHint(weapon) {
					act = ActionDamage
				}
				if applyTwoActorResult(left, right, weapon, act, false, item, configuredOwner, airLookup, out) {
					return true
				}
			}
		}
	}

	// B. Weapon icon / PUA / icon/hud_msg_mp_dmg/ / multi-space divider between two "(Vehicle)" actors
	trimmed := strings.TrimRight(strings.TrimSpace(msg), ".。!！;；,， ")
	runes := []rune(trimmed)
	n := len(runes)
	if n < 6 {
		return false
	}
	if runes[n-1] != ')' && runes[n-1] != '）' {
		return false
	}

	// Find matching open paren for trailing victim vehicle
	rDepth := 0
	rightOpenRune := -1
	for i := n - 1; i >= 0; i-- {
		r := runes[i]
		if r == ')' || r == '）' {
			rDepth++
		} else if r == '(' || r == '（' {
			rDepth--
			if rDepth == 0 {
				rightOpenRune = i
				break
			}
		}
	}
	if rightOpenRune <= 0 {
		return false
	}

	// Find first balanced close paren for killer vehicle before rightOpenRune
	lDepth := 0
	firstCloseRune := -1
	for i := 0; i < rightOpenRune; i++ {
		r := runes[i]
		if r == '(' || r == '（' {
			lDepth++
		} else if r == ')' || r == '）' {
			if lDepth > 0 {
				lDepth--
				if lDepth == 0 {
					firstCloseRune = i
					break
				}
			}
		}
	}
	if firstCloseRune <= 0 || firstCloseRune >= rightOpenRune {
		return false
	}

	left := strings.TrimSpace(string(runes[:firstCloseRune+1]))
	between := string(runes[firstCloseRune+1 : rightOpenRune])
	vVehRaw := string(runes[rightOpenRune+1 : n-1])
	kName, kVeh := ExtractActorAndVehicle(left)
	if kName == "" || kVeh == "" {
		return false
	}
	weapon, vNameRaw, ok := splitBetweenWeaponAndVictim(between)
	if !ok {
		return false
	}
	right := strings.TrimSpace(vNameRaw) + " (" + vVehRaw + ")"
	act := ActionKill
	if isDamageWeaponOrHint(weapon) || isDamageWeaponOrHint(between) {
		act = ActionDamage
	}
	return applyTwoActorResult(left, right, weapon, act, false, item, configuredOwner, airLookup, out)
}
