//go:build !windows

package netprobe

import "os"

// Non-Windows builds never need the iphlpapi helpers; the shared code paths
// read /proc instead.
func windowsDefaultRoutes() []defaultRoute { return nil }

func windowsHotspotPeers() (int, bool) { return 0, false }

func windowsMediaState(ifaceName string) bool {
	if data, err := os.ReadFile("/sys/class/net/" + ifaceName + "/operstate"); err == nil {
		return trimState(string(data))
	}
	return false
}

func trimState(s string) string {
	for len(s) > 0 && (s[len(s)-1] == '\n' || s[len(s)-1] == '\r' || s[len(s)-1] == ' ') {
		s = s[:len(s)-1]
	}
	return s
}
