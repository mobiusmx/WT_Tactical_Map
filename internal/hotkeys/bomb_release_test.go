package hotkeys

import "testing"

func TestParseKeyToVK(t *testing.T) {
	cases := []struct {
		in   string
		want uint16
	}{
		{"Space", 0x20},
		{"space", 0x20},
		{"B", 'B'},
		{"b", 'B'},
		{"KeyN", 'N'},
		{"Digit4", '4'},
		{"Mouse4", 0x05},
		{"Mouse5", 0x06},
		{"Numpad0", 0x60},
		{"", 0},
		{"UnknownKeyName", 0},
	}
	for _, tc := range cases {
		if got := ParseKeyToVK(tc.in); got != tc.want {
			t.Fatalf("ParseKeyToVK(%q) = 0x%X, want 0x%X", tc.in, got, tc.want)
		}
	}
}
