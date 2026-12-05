package intel

import (
	"regexp"
	"strings"
	"unicode"
)

var (
	groundBlacklistPattern = regexp.MustCompile(`(?i)\b(?:tiger\s*(?:ii|iip|h1|e|1|2)|king\s*tiger|konigstiger|pzkpfw|panther|leopard|maus|su-(?:57|76|85|100|122|152)|isu-(?:122|152)|asu-(?:57|85)|2s\d+|zsu-|bmp-|bmd-|btr-|t-(?:34|44|54|55|62|64|72|80|90)|is-(?:1|2|3|4|6|7)|kv-(?:1|2|85)|m4a\d|m18|m24|m26|m41|m46|m47|m48|m60|m1a\d|abrams|challenger|chieftain|centurion|sherman|pershing|hellcat|pantsir|tunguska|gepard|flakpanzer|ostwind|wirbelwind|sdkfz|sd\.kfz)\b`)
	airVehiclePattern      = regexp.MustCompile(`(?i)(?:\b(?:p-?38|p-?39|p-?40|p-?47|p-?51|p-?61|p-?63|f4u|f6f|f8f|f7f|f2g|f-?4|f-?5|f-?8|f-?14|f-?15|f-?16|f/a-?18|fa-?18|f-?20|f-?22|f-?35|f-?80|f-?84|f-?86|f-?89|f-?100|f-?104|f-?105|f-?111|a-?10|a-?20|a-?26|a-?36|a-?4|a-?6|a-?7|av-?8|b-?17|b-?24|b-?25|b-?26|b-?29|b-?57|sb2c|sbd|tbf|tbd|pbj|bf\s*109|bf\s*110|fw\s*190|ta\s*152|me\s*262|me\s*163|me\s*410|ju\s*87|ju\s*88|ju\s*188|ju\s*288|he\s*111|he\s*162|he\s*177|do\s*217|do\s*335|ar\s*234|hs\s*129|mig-?\d+|su-?(?:6|7|9|11|17|22|24|25|27|30|33|34|35|39)|yak-?\d+|la-?\d+|lagg|i-?15|i-?16|i-?153|i-?185|il-?2|il-?10|il-?28|pe-?2|pe-?8|tu-?2|tu-?4|tu-?14|spitfire|hurricane|typhoon|tempest|mosquito|lancaster|beaufighter|meteor|vampire|venom|hunter|javelin|lightning|harrier|seafire|firefly|wyvern|shackleton|buccaneer|tornado|eurofighter|mirage|mystere|ouragan|etendard|rafale|a6m|ki-?\d+|j2m|n1k|b7a|g4m|r2y2|j-?\d+|q-?5|jh-?7|j-?21|j-?29|j-?32|j-?35|ja\s*37|aj\s*37|ajs\s*37|jas\s*39|gripen|draken|viggen|g\.?55|g\.?91|c\.?202|c\.?205|re\.?2005|sm\.?79|ah-?1|ah-?6|ah-?64|uh-?1|oh-?58|mh-?60|ka-?29|ka-?50|ka-?52|mi-?4|mi-?8|mi-?24|mi-?28|mi-?35|z-?9|z-?10|z-?11|z-?19|bo\s*105|ec-?665|sa\s*313|sa\s*316|sa\s*341|sa\s*342|gazelle|alouette|lynx|g-lynx|rooivalk|apache|cobra|huey|hind|havoc|alligator|mangusta|a-?129|t-?129|tiger\s*(?:uht|had|hap))[a-z0-9-]*\b|(?:直|直升机|战斗机|轰炸机|攻击机|强击机))`)
)

func normalizeHudText(raw string) string {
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
		if r == '\u200e' || r == '\u200f' || r == '\ufeff' {
			continue
		}
		b.WriteRune(r)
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
	{verb: "烧毁了", action: ActionKill},
	{verb: "烧毁", action: ActionKill},
	{verb: "炸毁了", action: ActionKill},
	{verb: "炸毁", action: ActionKill},
	{verb: "击毙了", action: ActionKill},
	{verb: "击毙", action: ActionKill},

	{verb: "严重损伤了", action: ActionDamage},
	{verb: "严重损伤", action: ActionDamage},
	{verb: "严重击伤了", action: ActionDamage},
	{verb: "严重击伤", action: ActionDamage},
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
