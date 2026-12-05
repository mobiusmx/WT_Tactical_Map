package hotkeys

import (
	"strings"
	"time"
)

// BombReleaseEvent describes a snapshot bomb-release or bomb-series keypress while War Thunder is foregrounded.
type BombReleaseEvent struct {
	Key string
	VK  uint16
	At  time.Time
}

// BombReleaseListenerConfig configures the read-only GetAsyncKeyState bomb release watcher.
type BombReleaseListenerConfig struct {
	IsFlightActive func() bool
	IsSuppressed   func() bool
	GetReleaseKey  func() (uint16, string)
	GetSeriesKey   func() (uint16, string)
	OnRelease      func(BombReleaseEvent)
}

var bombKeyToVK = map[string]uint16{
	"space":       0x20,
	"enter":       0x0D,
	"tab":         0x09,
	"mouse4":      0x05,
	"mouse5":      0x06,
	"mousemiddle": 0x04,
	"shift":       0x10,
	"f1":          0x70,
	"f2":          0x71,
	"f3":          0x72,
	"f4":          0x73,
	"f5":          0x74,
	"f6":          0x75,
	"f7":          0x76,
	"f8":          0x77,
	"f9":          0x78,
	"f10":         0x79,
	"f11":         0x7A,
	"f12":         0x7B,
	"numpad0":     0x60,
	"numpad1":     0x61,
	"numpad2":     0x62,
	"numpad3":     0x63,
	"numpad4":     0x64,
	"numpad5":     0x65,
	"numpad6":     0x66,
	"numpad7":     0x67,
	"numpad8":     0x68,
	"numpad9":     0x69,
}

// ParseKeyToVK converts a user-configured key label (e.g. "Space", "B", "KeyN", "Mouse4") into a Win32 VK code.
func ParseKeyToVK(name string) uint16 {
	s := strings.TrimSpace(name)
	if s == "" {
		return 0
	}
	low := strings.ToLower(s)
	if vk, ok := bombKeyToVK[low]; ok {
		return vk
	}
	if strings.HasPrefix(low, "key") && len(low) == 4 {
		c := low[3]
		if c >= 'a' && c <= 'z' {
			return uint16(c - 'a' + 'A')
		}
	}
	if strings.HasPrefix(low, "digit") && len(low) == 6 {
		c := low[5]
		if c >= '0' && c <= '9' {
			return uint16(c)
		}
	}
	if len(low) == 1 {
		c := low[0]
		if c >= 'a' && c <= 'z' {
			return uint16(c - 'a' + 'A')
		}
		if c >= '0' && c <= '9' {
			return uint16(c)
		}
	}
	return 0
}
