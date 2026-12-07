package overlay

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	MinMinimapSizeCSS = 160
	MaxMinimapSizeCSS = 2400
	MinMapInnerScale  = 0.75
	MaxMapInnerScale  = 4.00
	MaxMapInnerOffset = 3200.0

	MinimapAnchorBottomRight = "bottom-right"
	MinimapAnchorTopRight    = "top-right"
	DockModeGround           = "ground"
	DockModeAir              = "air"
)

type HotkeyBinding struct {
	Ctrl  bool     `json:"ctrl"`
	Alt   bool     `json:"alt"`
	Shift bool     `json:"shift"`
	Key   string   `json:"key"`
	Keys  []string `json:"keys,omitempty"`
	VKs   []uint16 `json:"-"`
}

type OverlayBounds struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type OverlayConfig struct {
	Bounds                  OverlayBounds `json:"bounds"`
	Opacity                 float64       `json:"opacity"`
	HotkeyToggleVisible     HotkeyBinding `json:"hotkey_toggle_visible"`
	HotkeyToggleInteractive HotkeyBinding `json:"hotkey_toggle_interactive"`
	CompassEnabled          bool          `json:"compass_enabled"`
	CompassHideOnStandby    bool          `json:"compass_hide_on_standby"`
	CompassFovDeg           int           `json:"compass_fov_deg"`
	CompassOffsetY          int           `json:"compass_offset_y"`
	MinimapSize              int                             `json:"minimap_size"`
	MinimapOffsetX           int                             `json:"minimap_offset_x"`
	MinimapOffsetY           int                             `json:"minimap_offset_y"`
	MinimapAnchor            string                          `json:"minimap_anchor,omitempty"`
	AutoDockByMode           *bool                           `json:"auto_dock_by_mode,omitempty"`
	ActiveDockMode           string                          `json:"active_dock_mode,omitempty"`
	MinimapOpacity           float64                         `json:"minimap_opacity"`
	OverlayMapBgOpacity      *float64                        `json:"overlay_map_bg_opacity,omitempty"`
	OverlayTacticalOpacity   *float64                        `json:"overlay_tactical_opacity,omitempty"`
	OverlayDedupeNativeIcons  bool                            `json:"overlay_dedupe_native_icons,omitempty"`
	AutoAlignOnMatchStart     *bool                           `json:"auto_align_on_match_start,omitempty"`
	OverlayAutoRestoreBgInAir *bool                           `json:"overlay_auto_restore_bg_in_air,omitempty"`
	AutoAlignDebugDump        bool                            `json:"auto_align_debug_dump,omitempty"`
	MapInnerScale            float64                         `json:"map_inner_scale,omitempty"`
	MapInnerOffsetX          float64                         `json:"map_inner_offset_x,omitempty"`
	MapInnerOffsetY          float64                         `json:"map_inner_offset_y,omitempty"`
	MinimapEnabled           bool                            `json:"minimap_enabled"`
	MinimapHideOnStandby    bool          `json:"minimap_hide_on_standby"`
	MinimapFollowPlayer     bool          `json:"minimap_follow_player"`
	MinimapHeadingUp        bool          `json:"minimap_heading_up"`
	StrategyTier            string        `json:"strategy_tier"`
	AchievementEnabled      bool          `json:"achievement_enabled"`
	AchievementSound        bool          `json:"achievement_sound"`
	AchievementPosition     string        `json:"achievement_position"`
	FloatButtonEnabled      bool                            `json:"float_button_enabled"`
	FloatButtonPosSet       bool                            `json:"float_button_pos_set"`
	FloatButtonX            int                             `json:"float_button_x"`
	FloatButtonY            int                             `json:"float_button_y"`
	ActiveMonitorProfile    string                          `json:"active_monitor_profile,omitempty"`
	TargetMonitorMode       string                          `json:"target_monitor_mode,omitempty"`
	TargetMonitorKey        string                          `json:"target_monitor_key,omitempty"`
	MonitorProfiles         map[string]MonitorLayoutProfile `json:"monitor_profiles,omitempty"`
}

type FullscreenStatus struct {
	GameRunning     bool    `json:"game_running"`
	GameProcess     string  `json:"game_process,omitempty"`
	Exclusive       bool    `json:"exclusive"`
	WarningActive   bool    `json:"warning_active"`
	Message         string  `json:"message,omitempty"`
	LastCheckedAtTs float64 `json:"last_checked_at_ts,omitempty"`
}

type AchievementEvent struct {
	Seq        int     `json:"seq"`
	Tier       string  `json:"tier"` // "normal" | "legendary"
	Title      string  `json:"title"`
	Subtitle   string  `json:"subtitle,omitempty"`
	Badge      string  `json:"badge,omitempty"`
	DurationMs int     `json:"duration_ms"`
	Ts         float64 `json:"ts"`
}

type CapturedHotkey struct {
	Seq     int           `json:"seq"`
	Binding HotkeyBinding `json:"binding"`
	Label   string        `json:"label"`
	Ts      float64       `json:"ts"`
}

type OverlaySnapshot struct {
	Supported           bool               `json:"supported"`
	Running             bool               `json:"running"`
	Visible             bool               `json:"visible"`
	Interactive         bool               `json:"interactive"`
	MinimapHoverActive  bool               `json:"minimap_hover_active"`
	ToastActive         bool               `json:"toast_active"`
	HotkeysEnabled      bool               `json:"hotkeys_enabled"`
	HotkeyCaptureActive bool               `json:"hotkey_capture_active"`
	LastCapturedHotkey  *CapturedHotkey    `json:"last_captured_hotkey,omitempty"`
	Error               string             `json:"error,omitempty"`
	BrowserPath         string             `json:"browser_path,omitempty"`
	Config              OverlayConfig      `json:"config"`
	Fullscreen          FullscreenStatus   `json:"fullscreen"`
	AchievementSeq      int                 `json:"achievement_seq"`
	Achievements        []AchievementEvent  `json:"achievements"`
	CapturingHide       bool                `json:"capturing_hide,omitempty"`
	AirManualBgOpacity  *float64            `json:"air_manual_bg_opacity"`
	TwoPointAlignActive  bool                `json:"two_point_align_active,omitempty"`
	TwoPointAlignSeq     int                 `json:"two_point_align_seq,omitempty"`
	CasMinimapAutoHidden bool                `json:"cas_minimap_auto_hidden,omitempty"`
	CasMinimapTempReveal bool                `json:"cas_minimap_temp_reveal,omitempty"`
	CasTempRevealSeq     int                 `json:"cas_temp_reveal_seq,omitempty"`
	Monitors            []MonitorDescriptor `json:"monitors,omitempty"`
	ActiveMonitorKey    string              `json:"active_monitor_key,omitempty"`
	GameMonitorKey      string              `json:"game_monitor_key,omitempty"`
}

var keyToVKMap = map[string]uint16{
	"Ctrl":           0x11,
	"Alt":            0x12,
	"Shift":          0x10,
	"MouseMiddle":    0x04,
	"Mouse4":         0x05,
	"Mouse5":         0x06,
	"NumpadEnter":    0x0D,
	"Tab":            0x09,
	"CapsLock":       0x14,
	"Space":          0x20,
	"PageUp":         0x21,
	"PageDown":       0x22,
	"End":            0x23,
	"Home":           0x24,
	"Insert":         0x2D,
	"Delete":         0x2E,
	"Numpad0":        0x60,
	"Numpad1":        0x61,
	"Numpad2":        0x62,
	"Numpad3":        0x63,
	"Numpad4":        0x64,
	"Numpad5":        0x65,
	"Numpad6":        0x66,
	"Numpad7":        0x67,
	"Numpad8":        0x68,
	"Numpad9":        0x69,
	"NumpadMultiply": 0x6A,
	"NumpadAdd":      0x6B,
	"NumpadSubtract": 0x6D,
	"NumpadDecimal":  0x6E,
	"NumpadDivide":   0x6F,
	"Semicolon":      0xBA,
	"Equal":          0xBB,
	"Comma":          0xBC,
	"Minus":          0xBD,
	"Period":         0xBE,
	"Slash":          0xBF,
	"Backquote":      0xC0,
	"BracketLeft":    0xDB,
	"Backslash":      0xDC,
	"BracketRight":   0xDD,
	"Quote":          0xDE,
}

var numpadNumLockOffVKMap = map[string]uint16{
	"Numpad0":       0x2D, // VK_INSERT
	"Numpad1":       0x23, // VK_END
	"Numpad2":       0x28, // VK_DOWN
	"Numpad3":       0x22, // VK_NEXT
	"Numpad4":       0x25, // VK_LEFT
	"Numpad5":       0x0C, // VK_CLEAR
	"Numpad6":       0x27, // VK_RIGHT
	"Numpad7":       0x24, // VK_HOME
	"Numpad8":       0x26, // VK_UP
	"Numpad9":       0x21, // VK_PRIOR
	"NumpadDecimal": 0x2E, // VK_DELETE
}

// NumpadFallbackVK returns the NumLock-OFF virtual key code for a numpad key.
func NumpadFallbackVK(key string) (uint16, bool) {
	norm := NormalizeKey(key)
	vk, ok := numpadNumLockOffVKMap[norm]
	return vk, ok
}

var vkToKeyMap = func() map[uint16]string {
	m := make(map[uint16]string, len(keyToVKMap)+48)
	for k, vk := range keyToVKMap {
		m[vk] = k
	}
	for c := byte('A'); c <= byte('Z'); c++ {
		k := "Key" + string(c)
		m[uint16(c)] = k
	}
	for d := byte('0'); d <= byte('9'); d++ {
		k := "Digit" + string(d)
		m[uint16(d)] = k
	}
	for i := 1; i <= 12; i++ {
		k := "F" + string(rune('0'+i/10)) + string(rune('0'+i%10))
		if i < 10 {
			k = "F" + string(rune('0'+i))
		}
		m[uint16(0x6F+i)] = k
	}
	return m
}()

var keyAliasMap = map[string]string{
	"CTRL": "Ctrl", "CONTROL": "Ctrl", "CONTROLLEFT": "Ctrl", "CONTROLRIGHT": "Ctrl", "LCTRL": "Ctrl", "RCTRL": "Ctrl",
	"ALT": "Alt", "MENU": "Alt", "ALTLEFT": "Alt", "ALTRIGHT": "Alt", "LALT": "Alt", "RALT": "Alt",
	"SHIFT": "Shift", "SHIFTLEFT": "Shift", "SHIFTRIGHT": "Shift", "LSHIFT": "Shift", "RSHIFT": "Shift",
	"MOUSE3": "MouseMiddle", "MOUSEMIDDLE": "MouseMiddle", "MBUTTON": "MouseMiddle",
	"MOUSE4": "Mouse4", "XBUTTON1": "Mouse4",
	"MOUSE5": "Mouse5", "XBUTTON2": "Mouse5",
	"TAB": "Tab", "CAPSLOCK": "CapsLock", "SPACE": "Space",
	"PAGEUP": "PageUp", "PAGEDOWN": "PageDown", "END": "End", "HOME": "Home",
	"INSERT": "Insert", "DELETE": "Delete",
	"SEMICOLON": "Semicolon", ";": "Semicolon",
	"EQUAL": "Equal", "=": "Equal",
	"COMMA": "Comma", ",": "Comma",
	"MINUS": "Minus", "-": "Minus",
	"PERIOD": "Period", ".": "Period",
	"SLASH": "Slash", "/": "Slash",
	"BACKQUOTE": "Backquote", "`": "Backquote", "~": "Backquote",
	"BRACKETLEFT": "BracketLeft", "[": "BracketLeft",
	"BACKSLASH": "Backslash", `\`: "Backslash",
	"BRACKETRIGHT": "BracketRight", "]": "BracketRight",
	"QUOTE": "Quote", "'": "Quote",
	"NUMPAD0": "Numpad0", "NUM0": "Numpad0",
	"NUMPAD1": "Numpad1", "NUM1": "Numpad1",
	"NUMPAD2": "Numpad2", "NUM2": "Numpad2",
	"NUMPAD3": "Numpad3", "NUM3": "Numpad3",
	"NUMPAD4": "Numpad4", "NUM4": "Numpad4",
	"NUMPAD5": "Numpad5", "NUM5": "Numpad5",
	"NUMPAD6": "Numpad6", "NUM6": "Numpad6",
	"NUMPAD7": "Numpad7", "NUM7": "Numpad7",
	"NUMPAD8": "Numpad8", "NUM8": "Numpad8",
	"NUMPAD9": "Numpad9", "NUM9": "Numpad9",
	"NUMPADMULTIPLY": "NumpadMultiply", "MULTIPLY": "NumpadMultiply",
	"NUMPADADD": "NumpadAdd", "ADD": "NumpadAdd",
	"NUMPADSUBTRACT": "NumpadSubtract", "SUBTRACT": "NumpadSubtract",
	"NUMPADDECIMAL": "NumpadDecimal", "DECIMAL": "NumpadDecimal",
	"NUMPADDIVIDE": "NumpadDivide", "DIVIDE": "NumpadDivide",
	"NUMPADENTER": "NumpadEnter",
}

func NormalizeKey(k string) string {
	s := strings.TrimSpace(k)
	if s == "" {
		return ""
	}
	if _, ok := keyToVKMap[s]; ok {
		return s
	}
	up := strings.ToUpper(s)
	if len(s) == 1 && s[0] >= 'a' && s[0] <= 'z' {
		return "Key" + strings.ToUpper(s)
	}
	if len(s) == 1 && s[0] >= 'A' && s[0] <= 'Z' {
		return "Key" + s
	}
	if len(s) == 1 && s[0] >= '0' && s[0] <= '9' {
		return "Digit" + s
	}
	if strings.HasPrefix(up, "KEY") && len(up) == 4 && up[3] >= 'A' && up[3] <= 'Z' {
		return "Key" + up[3:]
	}
	if strings.HasPrefix(up, "DIGIT") && len(up) == 6 && up[5] >= '0' && up[5] <= '9' {
		return "Digit" + up[5:]
	}
	if strings.HasPrefix(up, "F") && len(up) >= 2 && len(up) <= 3 {
		if n, ok := parseSmallInt(up[1:]); ok && n >= 1 && n <= 12 {
			return up
		}
	}
	if canon, ok := keyAliasMap[up]; ok {
		return canon
	}
	return s
}

func parseSmallInt(s string) (int, bool) {
	if s == "" {
		return 0, false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return 0, false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n, true
}

func KeyToVK(k string) (uint16, bool) {
	norm := NormalizeKey(k)
	if norm == "" {
		return 0, false
	}
	if vk, ok := keyToVKMap[norm]; ok {
		return vk, true
	}
	if strings.HasPrefix(norm, "Key") && len(norm) == 4 {
		c := norm[3]
		if c >= 'A' && c <= 'Z' {
			return uint16(c), true
		}
	}
	if strings.HasPrefix(norm, "Digit") && len(norm) == 6 {
		c := norm[5]
		if c >= '0' && c <= '9' {
			return uint16(c), true
		}
	}
	if strings.HasPrefix(norm, "F") {
		if n, ok := parseSmallInt(norm[1:]); ok && n >= 1 && n <= 12 {
			return uint16(0x6F + n), true
		}
	}
	return 0, false
}

func VKToKey(vk uint16) (string, bool) {
	k, ok := vkToKeyMap[vk]
	return k, ok
}

func KeyDisplayLabel(k string) string {
	norm := NormalizeKey(k)
	switch {
	case strings.HasPrefix(norm, "Key") && len(norm) == 4:
		return norm[3:]
	case strings.HasPrefix(norm, "Digit") && len(norm) == 6:
		return norm[5:]
	case norm == "Mouse4":
		return "鼠标侧键4"
	case norm == "Mouse5":
		return "鼠标侧键5"
	case norm == "MouseMiddle":
		return "鼠标中键"
	case norm == "Backquote":
		return "`"
	case norm == "BracketLeft":
		return "["
	case norm == "BracketRight":
		return "]"
	case norm == "Backslash":
		return `\`
	case norm == "Semicolon":
		return ";"
	case norm == "Quote":
		return "'"
	case norm == "Comma":
		return ","
	case norm == "Period":
		return "."
	case norm == "Slash":
		return "/"
	case norm == "Minus":
		return "-"
	case norm == "Equal":
		return "="
	case norm == "NumpadAdd":
		return "小键盘+"
	case norm == "NumpadSubtract":
		return "小键盘-"
	case norm == "NumpadMultiply":
		return "小键盘*"
	case norm == "NumpadDivide":
		return "小键盘/"
	case norm == "NumpadDecimal":
		return "小键盘."
	case norm == "NumpadEnter":
		return "小键盘Enter"
	default:
		return norm
	}
}

func NormalizeHotkeyBinding(b HotkeyBinding) (HotkeyBinding, bool) {
	seen := make(map[string]struct{}, 3)
	keys := make([]string, 0, 3)
	vks := make([]uint16, 0, 3)

	appendKey := func(raw string) {
		if len(keys) >= 3 {
			return
		}
		norm := NormalizeKey(raw)
		if norm == "" {
			return
		}
		vk, ok := KeyToVK(norm)
		if !ok {
			return
		}
		if _, exists := seen[norm]; exists {
			return
		}
		seen[norm] = struct{}{}
		keys = append(keys, norm)
		vks = append(vks, vk)
	}

	if len(b.Keys) > 0 {
		for _, k := range b.Keys {
			appendKey(k)
		}
	} else {
		if b.Ctrl {
			appendKey("Ctrl")
		}
		if b.Alt {
			appendKey("Alt")
		}
		if b.Shift {
			appendKey("Shift")
		}
		if b.Key != "" {
			appendKey(b.Key)
		}
	}

	if len(keys) == 0 {
		return HotkeyBinding{}, false
	}

	out := HotkeyBinding{
		Keys: keys,
		VKs:  vks,
	}
	var nonModKey string
	for _, k := range keys {
		switch k {
		case "Ctrl":
			out.Ctrl = true
		case "Alt":
			out.Alt = true
		case "Shift":
			out.Shift = true
		default:
			nonModKey = k
		}
	}
	if nonModKey != "" {
		out.Key = nonModKey
	} else {
		out.Key = keys[len(keys)-1]
	}
	return out, true
}

func FormatHotkey(b HotkeyBinding) string {
	norm, ok := NormalizeHotkeyBinding(b)
	if !ok {
		return "未绑定"
	}
	parts := make([]string, 0, len(norm.Keys))
	for _, k := range norm.Keys {
		parts = append(parts, KeyDisplayLabel(k))
	}
	return strings.Join(parts, "+")
}

// MultiHotkeyEvaluator evaluates arbitrary multi-key bindings ([]uint16) on rising edge,
// latching each binding until released and deferring subset bindings briefly (~90ms)
// so longer combos (e.g. Numpad1+Numpad2) never misfire a bound subset (e.g. Numpad1).
type MultiHotkeyEvaluator struct {
	latched      []bool
	suppressed   []bool
	pendingSince []time.Time
	lastFiredAt  time.Time
}

func (e *MultiHotkeyEvaluator) Reset() {
	for i := range e.latched {
		e.latched[i] = false
		e.suppressed[i] = false
		e.pendingSince[i] = time.Time{}
	}
}

func (e *MultiHotkeyEvaluator) ensureLen(n int) {
	if len(e.latched) == n {
		return
	}
	e.latched = make([]bool, n)
	e.suppressed = make([]bool, n)
	e.pendingSince = make([]time.Time, n)
}

func isVKSubset(sub, sup []uint16) bool {
	if len(sub) == 0 || len(sup) <= len(sub) {
		return false
	}
	for _, a := range sub {
		found := false
		for _, b := range sup {
			if a == b {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// Step returns the index of the triggered binding, or -1 if none triggered on this tick.
func (e *MultiHotkeyEvaluator) Step(now time.Time, bindings []HotkeyBinding, isDown func(key string, vk uint16) bool) int {
	const subsetDeferWindow = 90 * time.Millisecond
	const cooldownWindow = 180 * time.Millisecond

	e.ensureLen(len(bindings))
	normed := make([]HotkeyBinding, len(bindings))
	allDown := make([]bool, len(bindings))

	for i, b := range bindings {
		nb, ok := NormalizeHotkeyBinding(b)
		if !ok {
			continue
		}
		normed[i] = nb
		down := true
		for j, vk := range nb.VKs {
			if !isDown(nb.Keys[j], vk) {
				down = false
				break
			}
		}
		allDown[i] = down
		if !down {
			e.latched[i] = false
			e.suppressed[i] = false
		}
	}

	// Process longest combos first so supersets win and suppress their subsets.
	order := make([]int, len(bindings))
	for i := range order {
		order[i] = i
	}
	for i := 0; i < len(order); i++ {
		for j := i + 1; j < len(order); j++ {
			if len(normed[order[j]].VKs) > len(normed[order[i]].VKs) {
				order[i], order[j] = order[j], order[i]
			}
		}
	}

	triggered := -1
	canFire := e.lastFiredAt.IsZero() || now.Sub(e.lastFiredAt) >= cooldownWindow

	for _, idx := range order {
		if len(normed[idx].VKs) == 0 {
			continue
		}
		if allDown[idx] {
			if e.latched[idx] || e.suppressed[idx] {
				continue
			}
			hasSuperset := false
			for j := range normed {
				if j != idx && isVKSubset(normed[idx].VKs, normed[j].VKs) {
					hasSuperset = true
					break
				}
			}
			if !hasSuperset {
				if canFire && triggered == -1 {
					triggered = idx
					e.lastFiredAt = now
					e.latched[idx] = true
					e.pendingSince[idx] = time.Time{}
					for j := range normed {
						if j != idx && isVKSubset(normed[j].VKs, normed[idx].VKs) {
							e.suppressed[j] = true
							e.pendingSince[j] = time.Time{}
						}
					}
					canFire = false
				}
			} else {
				if e.pendingSince[idx].IsZero() {
					e.pendingSince[idx] = now
				} else if now.Sub(e.pendingSince[idx]) >= subsetDeferWindow && canFire && triggered == -1 {
					triggered = idx
					e.lastFiredAt = now
					e.latched[idx] = true
					e.pendingSince[idx] = time.Time{}
					canFire = false
				}
			}
		} else if !e.pendingSince[idx].IsZero() {
			// Quick tap released within defer window: fire now if not suppressed by a superset.
			if !e.suppressed[idx] && canFire && triggered == -1 {
				triggered = idx
				e.lastFiredAt = now
				canFire = false
			}
			e.pendingSince[idx] = time.Time{}
		}
	}

	return triggered
}

func floatPtr(v float64) *float64 { return &v }
func boolPtr(v bool) *bool        { return &v }

func DefaultOverlayConfig() OverlayConfig {
	return OverlayConfig{
		Bounds:                  OverlayBounds{X: 0, Y: 0, Width: 0, Height: 0},
		Opacity:                 0.92,
		HotkeyToggleVisible:     HotkeyBinding{Alt: true, Key: "KeyO", Keys: []string{"Alt", "KeyO"}},
		HotkeyToggleInteractive: HotkeyBinding{Alt: true, Key: "KeyL", Keys: []string{"Alt", "KeyL"}},
		CompassEnabled:          true,
		CompassHideOnStandby:    false,
		CompassFovDeg:           120,
		CompassOffsetY:          44,
		MinimapSize:               320,
		MinimapOffsetX:            18,
		MinimapOffsetY:            18,
		MinimapAnchor:             MinimapAnchorBottomRight,
		AutoDockByMode:            boolPtr(true),
		ActiveDockMode:            DockModeGround,
		MinimapOpacity:            0.88,
		OverlayMapBgOpacity:       floatPtr(0.88),
		OverlayTacticalOpacity:    floatPtr(1.0),
		AutoAlignOnMatchStart:     boolPtr(true),
		OverlayAutoRestoreBgInAir: boolPtr(true),
		MapInnerScale:             1.0,
		MinimapEnabled:          true,
		MinimapHideOnStandby:    false,
		MinimapFollowPlayer:     false,
		MinimapHeadingUp:        false,
		StrategyTier:            "balanced",
		AchievementEnabled:      true,
		AchievementSound:        true,
		AchievementPosition:     "top-center",
		FloatButtonEnabled:      true,
		FloatButtonPosSet:       false,
		FloatButtonX:            0,
		FloatButtonY:            0,
		TargetMonitorMode:       "auto_game",
	}
}

func ValidateAndClamp(cfg OverlayConfig) OverlayConfig {
	def := DefaultOverlayConfig()
	if cfg.Opacity == 0 {
		cfg.Opacity = def.Opacity
	}
	if cfg.Opacity < 0.25 {
		cfg.Opacity = 0.25
	} else if cfg.Opacity > 1.0 {
		cfg.Opacity = 1.0
	}

	if cfg.CompassFovDeg == 0 {
		cfg.CompassFovDeg = def.CompassFovDeg
	}
	if cfg.CompassFovDeg < 80 {
		cfg.CompassFovDeg = 80
	} else if cfg.CompassFovDeg > 160 {
		cfg.CompassFovDeg = 160
	}

	if cfg.CompassOffsetY < -40 {
		cfg.CompassOffsetY = -40
	} else if cfg.CompassOffsetY > 300 {
		cfg.CompassOffsetY = 300
	}

	if cfg.MinimapSize == 0 {
		cfg.MinimapSize = def.MinimapSize
	}
	if cfg.MinimapSize < MinMinimapSizeCSS {
		cfg.MinimapSize = MinMinimapSizeCSS
	} else if cfg.MinimapSize > MaxMinimapSizeCSS {
		cfg.MinimapSize = MaxMinimapSizeCSS
	}

	if cfg.MinimapOffsetX < -200 {
		cfg.MinimapOffsetX = -200
	} else if cfg.MinimapOffsetX > 7680 {
		cfg.MinimapOffsetX = 7680
	}
	if cfg.MinimapOffsetY < -200 {
		cfg.MinimapOffsetY = -200
	} else if cfg.MinimapOffsetY > 4320 {
		cfg.MinimapOffsetY = 4320
	}

	if cfg.MinimapOpacity == 0 {
		cfg.MinimapOpacity = def.MinimapOpacity
	}
	if cfg.MinimapOpacity < 0.25 {
		cfg.MinimapOpacity = 0.25
	} else if cfg.MinimapOpacity > 1.0 {
		cfg.MinimapOpacity = 1.0
	}

	if cfg.OverlayMapBgOpacity == nil {
		v := cfg.MinimapOpacity
		cfg.OverlayMapBgOpacity = &v
	} else {
		v := *cfg.OverlayMapBgOpacity
		if v < 0.0 {
			v = 0.0
		} else if v > 1.0 {
			v = 1.0
		}
		cfg.OverlayMapBgOpacity = &v
	}

	if cfg.OverlayTacticalOpacity == nil {
		v := 1.0
		cfg.OverlayTacticalOpacity = &v
	} else {
		v := *cfg.OverlayTacticalOpacity
		if v < 0.20 {
			v = 0.20
		} else if v > 1.0 {
			v = 1.0
		}
		cfg.OverlayTacticalOpacity = &v
	}

	if cfg.AutoAlignOnMatchStart == nil {
		v := true
		cfg.AutoAlignOnMatchStart = &v
	}

	if cfg.AutoDockByMode == nil {
		v := true
		cfg.AutoDockByMode = &v
	}
	cfg.ActiveDockMode = NormalizeDockMode(cfg.ActiveDockMode)
	if cfg.MinimapAnchor == "" {
		if cfg.ActiveDockMode == DockModeAir {
			cfg.MinimapAnchor = MinimapAnchorTopRight
		} else {
			cfg.MinimapAnchor = MinimapAnchorBottomRight
		}
	} else {
		cfg.MinimapAnchor = NormalizeMinimapAnchor(cfg.MinimapAnchor, MinimapAnchorBottomRight)
	}

	if cfg.OverlayAutoRestoreBgInAir == nil {
		v := true
		cfg.OverlayAutoRestoreBgInAir = &v
	}

	if cfg.MapInnerScale == 0 {
		cfg.MapInnerScale = 1.0
	} else if cfg.MapInnerScale < MinMapInnerScale {
		cfg.MapInnerScale = MinMapInnerScale
	} else if cfg.MapInnerScale > MaxMapInnerScale {
		cfg.MapInnerScale = MaxMapInnerScale
	}

	if cfg.MapInnerOffsetX < -MaxMapInnerOffset {
		cfg.MapInnerOffsetX = -MaxMapInnerOffset
	} else if cfg.MapInnerOffsetX > MaxMapInnerOffset {
		cfg.MapInnerOffsetX = MaxMapInnerOffset
	}
	if cfg.MapInnerOffsetY < -MaxMapInnerOffset {
		cfg.MapInnerOffsetY = -MaxMapInnerOffset
	} else if cfg.MapInnerOffsetY > MaxMapInnerOffset {
		cfg.MapInnerOffsetY = MaxMapInnerOffset
	}

	switch cfg.StrategyTier {
	case "off", "conservative", "balanced", "aggressive":
	default:
		cfg.StrategyTier = def.StrategyTier
	}

	if cfg.AchievementPosition != "top-right" {
		cfg.AchievementPosition = "top-center"
	}

	if visNorm, ok := NormalizeHotkeyBinding(cfg.HotkeyToggleVisible); ok {
		cfg.HotkeyToggleVisible = visNorm
	} else {
		cfg.HotkeyToggleVisible, _ = NormalizeHotkeyBinding(def.HotkeyToggleVisible)
	}
	if intNorm, ok := NormalizeHotkeyBinding(cfg.HotkeyToggleInteractive); ok {
		cfg.HotkeyToggleInteractive = intNorm
	} else {
		cfg.HotkeyToggleInteractive, _ = NormalizeHotkeyBinding(def.HotkeyToggleInteractive)
	}

	if cfg.Bounds.Width < 0 {
		cfg.Bounds.Width = 0
	}
	if cfg.Bounds.Height < 0 {
		cfg.Bounds.Height = 0
	}
	if cfg.FloatButtonX < -16000 {
		cfg.FloatButtonX = -16000
	} else if cfg.FloatButtonX > 16000 {
		cfg.FloatButtonX = 16000
	}
	if cfg.FloatButtonY < -16000 {
		cfg.FloatButtonY = -16000
	} else if cfg.FloatButtonY > 16000 {
		cfg.FloatButtonY = 16000
	}
	cfg.TargetMonitorKey = strings.TrimSpace(cfg.TargetMonitorKey)
	if cfg.TargetMonitorMode != "manual" {
		cfg.TargetMonitorMode = "auto_game"
	} else if cfg.TargetMonitorKey == "" {
		cfg.TargetMonitorMode = "auto_game"
	}
	if cfg.MonitorProfiles == nil {
		cfg.MonitorProfiles = make(map[string]MonitorLayoutProfile)
	} else {
		for k, p := range cfg.MonitorProfiles {
			scale := p.ScaleFactor
			if scale < 0.5 || scale > 4.0 {
				scale = 1.0
			}
			EnsureProfileModeLayouts(&p, p.Bounds, scale)
			cfg.MonitorProfiles[k] = p
		}
	}
	return cfg
}

func loadOverlayConfig(configPath string) OverlayConfig {
	cfg := DefaultOverlayConfig()
	raw, err := os.ReadFile(configPath)
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(raw, &cfg)
	return ValidateAndClamp(cfg)
}

var overlayConfigSaveMu sync.Mutex

func cloneHotkeyBinding(b HotkeyBinding) HotkeyBinding {
	if len(b.Keys) > 0 {
		b.Keys = append([]string(nil), b.Keys...)
	}
	if len(b.VKs) > 0 {
		b.VKs = append([]uint16(nil), b.VKs...)
	}
	return b
}

// CloneOverlayConfig returns a deep copy of OverlayConfig so callers outside the manager lock
// never race on MonitorProfiles maps, hotkey slices, or pointer fields.
func CloneOverlayConfig(cfg OverlayConfig) OverlayConfig {
	cfg.HotkeyToggleVisible = cloneHotkeyBinding(cfg.HotkeyToggleVisible)
	cfg.HotkeyToggleInteractive = cloneHotkeyBinding(cfg.HotkeyToggleInteractive)
	if cfg.OverlayMapBgOpacity != nil {
		v := *cfg.OverlayMapBgOpacity
		cfg.OverlayMapBgOpacity = &v
	}
	if cfg.OverlayTacticalOpacity != nil {
		v := *cfg.OverlayTacticalOpacity
		cfg.OverlayTacticalOpacity = &v
	}
	if cfg.AutoAlignOnMatchStart != nil {
		v := *cfg.AutoAlignOnMatchStart
		cfg.AutoAlignOnMatchStart = &v
	}
	if cfg.AutoDockByMode != nil {
		v := *cfg.AutoDockByMode
		cfg.AutoDockByMode = &v
	}
	if cfg.OverlayAutoRestoreBgInAir != nil {
		v := *cfg.OverlayAutoRestoreBgInAir
		cfg.OverlayAutoRestoreBgInAir = &v
	}
	if cfg.MonitorProfiles != nil {
		cp := make(map[string]MonitorLayoutProfile, len(cfg.MonitorProfiles))
		for k, v := range cfg.MonitorProfiles {
			if v.GroundLayout != nil {
				gl := *v.GroundLayout
				v.GroundLayout = &gl
			}
			if v.AirLayout != nil {
				al := *v.AirLayout
				v.AirLayout = &al
			}
			cp[k] = v
		}
		cfg.MonitorProfiles = cp
	}
	return cfg
}

func saveOverlayConfig(configPath string, cfg OverlayConfig) error {
	cfg = ValidateAndClamp(CloneOverlayConfig(cfg))
	dir := filepath.Dir(configPath)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	overlayConfigSaveMu.Lock()
	defer overlayConfigSaveMu.Unlock()
	tmp := configPath + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, configPath)
}

// MatchAlignContext provides live match readiness and cached map.img bytes for AutoAlign.
type MatchAlignContext struct {
	InMatch         bool
	IsGroundScale   bool
	IsAirContext    bool
	MapGeneration   int
	PlayerAlive     bool
	MapImageBytes   []byte
	GridStepX       float64
	GridStepY       float64
	WorldSpanX      float64
	WorldSpanY      float64
}

// AutoAlignSource supplies the current match state and map.img bytes without coupling to wtclient.
type AutoAlignSource func() MatchAlignContext

type sharedCore struct {
	mu                  sync.Mutex
	baseDir             string
	configPath          string
	cfg                 OverlayConfig
	onChange            func()
	supported           bool
	running             bool
	visible             bool
	interactive         bool
	minimapHoverActive  bool
	toastActive         bool
	hotkeysEnabled      bool
	hotkeyCaptureActive bool
	captureSeq          int
	lastCaptured        *CapturedHotkey
	lastErr             string
	browserPath         string
	fullscreen          FullscreenStatus
	exclusiveSeenAt     time.Time
	fullscreenDismissed bool
	achievementSeq      int
	achievements        []AchievementEvent
	minimapRect         MinimapClientRect
	capturingHide       bool
	airManualBgOpacity  *float64
	twoPointAlignActive  bool
	twoPointAlignSeq     int
	casMinimapAutoHidden bool
	casMinimapTempReveal bool
	casTempRevealSeq     int
	alignSource         AutoAlignSource
	lastAutoAlignGen    int
	monitors            []MonitorDescriptor
	activeMonitorKey    string
	gameMonitorKey      string
	lastMonitorTarget   MonitorTargetState
	hasMonitorTarget    bool
}

func (c *sharedCore) SetAutoAlignSource(fn AutoAlignSource) {
	c.mu.Lock()
	c.alignSource = fn
	c.mu.Unlock()
}

func newSharedCore(baseDir, routesDir string, supported bool) sharedCore {
	cfgPath := filepath.Join(routesDir, "overlay_config.json")
	return sharedCore{
		baseDir:    baseDir,
		configPath: cfgPath,
		cfg:        loadOverlayConfig(cfgPath),
		supported:  supported,
		visible:    true,
	}
}

func (c *sharedCore) applyConfigPatchLocked(patch map[string]any) error {
	curRaw, err := json.Marshal(c.cfg)
	if err != nil {
		return err
	}
	var merged map[string]any
	if err := json.Unmarshal(curRaw, &merged); err != nil {
		return err
	}
	for k, v := range patch {
		merged[k] = v
	}
	nextRaw, err := json.Marshal(merged)
	if err != nil {
		return err
	}
	var nextCfg OverlayConfig
	if err := json.Unmarshal(nextRaw, &nextCfg); err != nil {
		return err
	}
	nextCfg = ValidateAndClamp(nextCfg)
	if nextCfg.OverlayAutoRestoreBgInAir != nil && !*nextCfg.OverlayAutoRestoreBgInAir {
		c.airManualBgOpacity = nil
	}
	c.cfg = nextCfg
	return saveOverlayConfig(c.configPath, nextCfg)
}

func (c *sharedCore) setAirManualBgOpacityLocked(v *float64) *float64 {
	if v == nil {
		c.airManualBgOpacity = nil
		return nil
	}
	clamped := *v
	if clamped < 0.0 {
		clamped = 0.0
	} else if clamped > 1.0 {
		clamped = 1.0
	}
	c.airManualBgOpacity = &clamped
	cp := clamped
	return &cp
}

func (c *sharedCore) pushAchievementLocked(tier, title, subtitle, badge string, durationMs int) AchievementEvent {
	tLow := strings.ToLower(strings.TrimSpace(tier))
	if tLow != "legendary" {
		tLow = "normal"
	}
	if strings.TrimSpace(title) == "" {
		if tLow == "legendary" {
			title = "末日审判 · 战术核弹就绪"
		} else {
			title = "战术亮牌 · 战局高光时刻"
		}
	}
	if durationMs <= 0 {
		if tLow == "legendary" {
			durationMs = 5000
		} else {
			durationMs = 4500
		}
	}
	if durationMs < 2000 {
		durationMs = 2000
	} else if durationMs > 10000 {
		durationMs = 10000
	}
	c.achievementSeq++
	evt := AchievementEvent{
		Seq:        c.achievementSeq,
		Tier:       tLow,
		Title:      strings.TrimSpace(title),
		Subtitle:   strings.TrimSpace(subtitle),
		Badge:      strings.TrimSpace(badge),
		DurationMs: durationMs,
		Ts:         float64(time.Now().UnixNano()) / 1e9,
	}
	c.achievements = append(c.achievements, evt)
	if len(c.achievements) > 20 {
		c.achievements = append([]AchievementEvent(nil), c.achievements[len(c.achievements)-20:]...)
	}
	return evt
}

func (c *sharedCore) snapshotLocked() OverlaySnapshot {
	ach := make([]AchievementEvent, len(c.achievements))
	copy(ach, c.achievements)
	var capCopy *CapturedHotkey
	if c.lastCaptured != nil {
		cp := *c.lastCaptured
		cp.Binding = cloneHotkeyBinding(cp.Binding)
		capCopy = &cp
	}
	var monsCopy []MonitorDescriptor
	if len(c.monitors) > 0 {
		monsCopy = make([]MonitorDescriptor, len(c.monitors))
		copy(monsCopy, c.monitors)
	}
	var airManualBgCopy *float64
	if c.airManualBgOpacity != nil {
		v := *c.airManualBgOpacity
		airManualBgCopy = &v
	}
	return OverlaySnapshot{
		Supported:           c.supported,
		Running:             c.running,
		Visible:             c.visible,
		Interactive:         c.interactive,
		MinimapHoverActive:  c.minimapHoverActive,
		ToastActive:         c.toastActive,
		HotkeysEnabled:      c.hotkeysEnabled,
		HotkeyCaptureActive: c.hotkeyCaptureActive,
		LastCapturedHotkey:  capCopy,
		Error:               c.lastErr,
		BrowserPath:         c.browserPath,
		Config:              CloneOverlayConfig(c.cfg),
		Fullscreen:          c.fullscreen,
		AchievementSeq:      c.achievementSeq,
		Achievements:        ach,
		CapturingHide:       c.capturingHide,
		AirManualBgOpacity:  airManualBgCopy,
		TwoPointAlignActive:  c.twoPointAlignActive,
		TwoPointAlignSeq:     c.twoPointAlignSeq,
		CasMinimapAutoHidden: c.casMinimapAutoHidden,
		CasMinimapTempReveal: c.casMinimapTempReveal,
		CasTempRevealSeq:     c.casTempRevealSeq,
		Monitors:            monsCopy,
		ActiveMonitorKey:    c.activeMonitorKey,
		GameMonitorKey:      c.gameMonitorKey,
	}
}
