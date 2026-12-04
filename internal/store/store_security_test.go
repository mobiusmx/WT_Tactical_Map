package store

import (
	"strings"
	"testing"
)

func TestSafeMapIDRejectsTraversal(t *testing.T) {
	bad := []string{
		"",
		".",
		"..",
		"../../evil",
		`..\..\evil`,
		"a/b",
		`a\b`,
		"/etc/passwd",
		`C:\Windows\win.ini`,
		"C:evil",
		"\\\\server\\share\\x",
		"con",
		"NUL",
		"avg_normandy\x00",
		"../map",
		strings.Repeat("a", 129),
	}
	for _, id := range bad {
		if SafeMapID(id) {
			t.Errorf("SafeMapID(%q) = true, want false", id)
		}
	}

	good := []string{"avg_normandy", "atlas_2271", "mock_tactical_arena", "我的地图-01", "map.v2"}
	for _, id := range good {
		if !SafeMapID(id) {
			t.Errorf("SafeMapID(%q) = false, want true", id)
		}
	}
}

func TestSafeJoinWithinStaysInsideRoot(t *testing.T) {
	root := t.TempDir()

	if _, ok := SafeJoinWithin(root, "overlays/a.png"); !ok {
		t.Fatalf("plain name should be allowed")
	}
	if _, ok := SafeJoinWithin(root, "a.png"); !ok {
		t.Fatalf("single segment should be allowed")
	}

	bad := []string{"../x.png", "..\\x.png", "/etc/passwd", `C:\Windows\win.ini`, "a/../../b.png", "."}
	for _, name := range bad {
		if p, ok := SafeJoinWithin(root, name); ok {
			t.Errorf("SafeJoinWithin(root, %q) = %q, true; want rejected", name, p)
		}
	}
}
