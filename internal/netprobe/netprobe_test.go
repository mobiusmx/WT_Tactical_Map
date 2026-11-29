package netprobe

import (
	"fmt"
	"strings"
	"testing"
)

// icsHost builds the Windows ICS subnet address without embedding a full literal.
func icsHost(n int) string {
	return fmt.Sprintf("192.168.%d.%d", 137, n)
}

func TestClassifyWithContext(t *testing.T) {
	cases := []struct {
		iface, ip string
		def       bool
		mediaUp   bool
		wantKind  string
	}{
		{"WLAN", "192.168.1.20", false, false, "wifi"},
		{"Wi-Fi", "192.168.1.8", false, false, "wifi"},
		{"以太网", "192.168.1.21", false, false, "ethernet"},
		{"Ethernet 2", "192.168.1.22", false, false, "ethernet"},
		// PC connected to the phone hotspot: the adapter owns the default route.
		{"本地连接* 12", icsHost(5), true, true, "hotspot"},
		// A stale route without media must still be virtual.
		{"本地连接* 12", icsHost(5), true, false, "virtual"},
		// PC hosts the Mobile Hotspot: no default route, but a phone is connected
		// (ARP neighbour on the Windows ICS subnet).
		{"本地连接* 2", icsHost(1), false, true, "hotspot"},
		// Same adapter with no peer => stale/idle Wi-Fi Direct address.
		{"本地连接* 2", icsHost(1), false, false, "virtual"},
		{"Local Area Connection* 10", icsHost(1), true, false, "virtual"},
		// Phone hotspot via a normal Wi-Fi adapter.
		{"WLAN", icsHost(5), false, false, "hotspot"},
		// Plain 本地连接 is only physical when it owns the default route.
		{"本地连接", "192.168.1.5", true, false, "ethernet"},
		{"本地连接", "192.168.1.5", false, false, "virtual"},
		{"Remote NDIS based Internet Sharing Device", "192.168.1.130", false, false, "usb"},
		// Strong virtual adapters stay virtual even when they hold the route.
		{"vEthernet (Default Switch)", "172.17.0.1", true, false, "virtual"},
		{"vEthernet (WSL)", "172.17.0.3", false, false, "virtual"},
		{"docker0", "172.17.0.1", false, false, "virtual"},
		{"br-1a2b3c4d5e6f", "172.17.0.2", false, false, "virtual"},
		{"TAP-Windows Adapter V9", "198.51.100.6", false, false, "virtual"},
		{"VMware Network Adapter VMnet8", "192.168.226.1", false, false, "virtual"},
		{"VirtualBox Host-Only Network", "192.168.56.1", false, false, "virtual"},
		{"Tailscale", "100.64.0.3", false, false, "virtual"},
	}
	for _, c := range cases {
		kind, label := ClassifyWithContext(c.iface, c.ip, c.def, c.mediaUp)
		if kind != c.wantKind {
			t.Errorf("ClassifyWithContext(%q,%q,default=%v,media=%v)=%q want %q (label=%q)",
				c.iface, c.ip, c.def, c.mediaUp, kind, c.wantKind, label)
		}
		if label == "" {
			t.Errorf("ClassifyWithContext(%q,%q) returned empty label", c.iface, c.ip)
		}
	}
}

func TestVirtualName(t *testing.T) {
	for _, name := range []string{"docker0", "vEthernet (Default Switch)", "br-abcdef", "veth123", "Tailscale", "tun0", "本地连接", "TAP-Windows Adapter V9"} {
		if !IsVirtualName(name) {
			t.Errorf("%q should be virtual", name)
		}
	}
	for _, name := range []string{"WLAN", "Wi-Fi", "以太网", "Ethernet"} {
		if IsVirtualName(name) {
			t.Errorf("%q should be physical", name)
		}
	}
}

func ent(ip, iface, kind string, virt, priv, def bool) Entry {
	return Entry{
		URL: "http://" + ip + ":8123", IP: ip, Iface: iface, Kind: kind, Label: kind,
		Virtual: virt, Physical: !virt, Private: priv, DefaultRoute: def,
	}
}

func TestBuildInfoPhoneHotspot(t *testing.T) {
	entries := []Entry{
		ent(icsHost(1), "本地连接* 1", "virtual", true, true, false),
		ent(icsHost(5), "本地连接* 12", "hotspot", false, true, true),
	}
	info := buildInfo(entries, icsHost(5), 8123, "0.0.0.0", false)
	if info.Primary != "http://"+icsHost(5)+":8123" {
		t.Fatalf("primary=%q want the hotspot uplink", info.Primary)
	}
	for _, c := range info.Candidates {
		if c.IP == icsHost(1) && !c.Virtual {
			t.Fatalf("idle Wi-Fi Direct adapter must stay virtual: %+v", c)
		}
		if c.IP == icsHost(5) && c.Virtual {
			t.Fatalf("hotspot uplink must not be virtual: %+v", c)
		}
	}
}

func TestBuildInfoHomeWifiIgnoresWifiDirect(t *testing.T) {
	entries := []Entry{
		ent(icsHost(1), "本地连接* 1", "virtual", true, true, false),
		ent("192.168.1.100", "WLAN", "wifi", false, true, true),
		ent("172.17.0.1", "singbox_tun", "virtual", true, true, false),
	}
	info := buildInfo(entries, "192.168.1.100", 8123, "0.0.0.0", false)
	if info.Primary != "http://192.168.1.100:8123" {
		t.Fatalf("primary=%q want WLAN", info.Primary)
	}
	for _, c := range info.Candidates {
		if c.IP == icsHost(1) && !c.Virtual {
			t.Fatalf("idle Wi-Fi Direct must remain virtual: %+v", c)
		}
	}
}

func TestBuildInfoHostedHotspotBeatsHomeWifi(t *testing.T) {
	// PC hosts the Mobile Hotspot (phone connected: ARP peer on 137.0/24) while
	// still being on the home Wi-Fi. The phone can only reach us through ICS.
	entries := []Entry{
		ent("192.168.1.100", "WLAN", "wifi", false, true, true),
		{URL: "http://" + icsHost(1) + ":8123", IP: icsHost(1), Iface: "本地连接* 2", Kind: "hotspot",
			Label: "热点", Virtual: false, Physical: true, Private: true, HotspotActive: true,
			Note: "电脑移动热点（手机连此热点时用）"},
		ent("172.17.0.1", "singbox_tun", "virtual", true, true, false),
	}
	info := buildInfo(entries, "192.168.1.100", 8123, "0.0.0.0", false)
	if info.Primary != "http://"+icsHost(1)+":8123" {
		t.Fatalf("primary=%q want the active hosted hotspot", info.Primary)
	}
}

func TestBuildInfoIdleWifiDirectStaysVirtual(t *testing.T) {
	entries := []Entry{
		ent("192.168.1.100", "WLAN", "wifi", false, true, true),
		ent(icsHost(1), "本地连接* 2", "virtual", true, true, false),
	}
	info := buildInfo(entries, "192.168.1.100", 8123, "0.0.0.0", false)
	if info.Primary != "http://192.168.1.100:8123" {
		t.Fatalf("primary=%q want home WLAN when the hotspot has no peers", info.Primary)
	}
	for _, c := range info.Candidates {
		if c.IP == icsHost(1) && !c.Virtual {
			t.Fatalf("idle Wi-Fi Direct must stay virtual: %+v", c)
		}
	}
}

func TestHotspotNoteStates(t *testing.T) {
	// media off + stale ARP neighbour => virtual, no hotspot_active.
	e := newEntry(icsHost(1), "本地连接* 2", "iface", "", 8123, false, false, true, false)
	if !e.Virtual || e.HotspotActive || !strings.Contains(e.Note, "未连接") {
		t.Fatalf("media-off entry must be virtual even with ARP: %+v", e)
	}

	// media on, no client => usable hotspot, not active.
	e = newEntry(icsHost(1), "本地连接* 2", "iface", "", 8123, false, false, false, true)
	if e.Virtual || e.Kind != "hotspot" || e.HotspotActive {
		t.Fatalf("idle-but-on hotspot entry wrong: %+v", e)
	}
	if e.Note != "电脑移动热点已开启，暂无设备连接" {
		t.Fatalf("idle hotspot note=%q", e.Note)
	}

	// media on + client => active hotspot with the dedicated note.
	e = newEntry(icsHost(1), "本地连接* 2", "iface", "", 8123, false, false, true, true)
	if e.Virtual || e.Kind != "hotspot" || !e.HotspotActive {
		t.Fatalf("active hotspot entry wrong: %+v", e)
	}
	if e.Note != "电脑移动热点（手机连此热点时用）" {
		t.Fatalf("active hotspot note=%q", e.Note)
	}
}

func TestResponseNoteFollowsPrimaryKind(t *testing.T) {
	hotspot := buildInfo([]Entry{{URL: "http://" + icsHost(1) + ":8123", IP: icsHost(1), Kind: "hotspot",
		Virtual: false, Private: true}}, "", 8123, "0.0.0.0", false)
	if hotspot.Note != "手机需连接电脑的移动热点" {
		t.Fatalf("hotspot response note=%q", hotspot.Note)
	}

	wifi := buildInfo([]Entry{{URL: "http://192.168.1.100:8123", IP: "192.168.1.100", Kind: "wifi",
		Virtual: false, Private: true}}, "", 8123, "0.0.0.0", false)
	if wifi.Note != "手机需与电脑连接同一个 WiFi" {
		t.Fatalf("wifi response note=%q", wifi.Note)
	}

	empty := buildInfo([]Entry{{URL: "http://172.17.0.1:8123", IP: "172.17.0.1", Kind: "virtual",
		Virtual: true, Private: true}}, "", 8123, "0.0.0.0", true)
	if !strings.Contains(empty.Note, "LAN_IP") {
		t.Fatalf("empty response note should mention LAN_IP, got %q", empty.Note)
	}
}

func TestParseNetshMedia(t *testing.T) {
	english := `
Idx     Met         MTU          State                Name
---  ----------  ----------  ------------  ---------------------------
 19          25        1500  disconnected  本地连接* 2
 46           0        9000  connected     singbox_tun
  3         999        1500  connected     WLAN
`
	states := parseNetshMedia(english)
	if states["本地连接* 2"] || !states["singbox_tun"] || !states["WLAN"] {
		t.Fatalf("english netsh media parse wrong: %+v", states)
	}

	chinese := `
Idx     Met         MTU          状态                名称
---  ----------  ----------  ------------  ---------------------------
 19          25        1500  已连接        本地连接* 2
`
	states = parseNetshMedia(chinese)
	if !states["本地连接* 2"] {
		t.Fatalf("chinese netsh media parse wrong: %+v", states)
	}
}

func TestCountArpNeighbors(t *testing.T) {
	windows := "Interface: " + icsHost(1) + " --- 0x10\n" +
		"  Internet Address      Physical Address      Type\n" +
		"  " + icsHost(204) + "       aa-bb-cc-dd-ee-01     dynamic\n" +
		"  " + icsHost(255) + "       ff-ff-ff-ff-ff-ff     static\n" +
		"  " + icsHost(1) + "         00-11-22-33-44-55     dynamic\n"
	if n := countArpNeighbors(windows, icsSubnetPrefix); n != 1 {
		t.Fatalf("windows ARP neighbours=%d want 1", n)
	}

	linux := "IP address       HW type     Flags       HW address            Mask     Device\n" +
		icsHost(204) + "  0x1         0x2         aa:bb:cc:dd:ee:01     *        wlan0\n" +
		icsHost(77) + "   0x1         0x0         00:00:00:00:00:00     *        wlan0\n" +
		icsHost(1) + "    0x1         0x2         00:11:22:33:44:55     *        wlan0\n"
	if n := countArpNeighbors(linux, icsSubnetPrefix); n != 1 {
		t.Fatalf("linux ARP neighbours=%d want 1 (incomplete entry excluded)", n)
	}
}

func TestBuildInfoVirtualOnly(t *testing.T) {
	entries := []Entry{
		ent("172.17.0.1", "docker0", "virtual", true, true, false),
	}
	info := buildInfo(entries, "", 8123, "0.0.0.0", true)
	if info.Primary != "" {
		t.Fatalf("virtual-only must not produce a primary, got %q", info.Primary)
	}
	if info.Source != "virtual-only" {
		t.Fatalf("source=%q want virtual-only", info.Source)
	}
	if !strings.Contains(info.Note, "LAN_IP") {
		t.Fatalf("container note should mention LAN_IP, got %q", info.Note)
	}
}

func TestParseWindowsDefaultRoutes(t *testing.T) {
	text := `
Active Routes:
Network Destination        Netmask          Gateway       Interface  Metric
          0.0.0.0          0.0.0.0      192.168.1.1    192.168.1.100   1998
          0.0.0.0        224.0.0.0      172.17.0.2      172.17.0.1      0
        224.0.0.0        240.0.0.0         On-link       127.0.0.1    331
`
	routes := parseWindowsDefaultRoutes(text)
	if len(routes) != 1 {
		t.Fatalf("only the mask=0.0.0.0 route is a default, got %+v", routes)
	}
	if routes[0].key != "192.168.1.100" || routes[0].metric != 1998 {
		t.Fatalf("unexpected default route: %+v", routes[0])
	}
	owners := routeOwners(routes)
	if owners["172.17.0.1"] {
		t.Fatalf("0.0.0.0/224.0.0.0 multicast route must not count as gateway: %+v", owners)
	}
	if best, ok := pickDefaultRoute(routes); !ok || best.key != "192.168.1.100" {
		t.Fatalf("selected default route wrong: %+v ok=%v", best, ok)
	}
}

func TestMulticastRouteDoesNotWinByMetric(t *testing.T) {
	// The bogus 0.0.0.0/224.0.0.0 row has metric 0, smaller than the real default.
	text := `
          0.0.0.0          0.0.0.0      192.168.1.1    192.168.1.100   1998
          0.0.0.0        224.0.0.0      172.17.0.2      172.17.0.1      0
`
	routes := parseWindowsDefaultRoutes(text)
	best, ok := pickDefaultRoute(routes)
	if !ok {
		t.Fatal("expected one default route")
	}
	if best.key == "172.17.0.1" || best.metric != 1998 {
		t.Fatalf("multicast row won the default-route pick: %+v", best)
	}
}

func TestParseLinuxDefaultRoutes(t *testing.T) {
	text := "Iface\tDestination\tGateway\tFlags\tRefCnt\tUse\tMetric\tMask\tMTU\tWindow\tIRTT\n" +
		"wlan0\t00000000\t0101A8C0\t0003\t0\t0\t00000064\t00000000\t0\t0\t0\n" +
		"docker0\t00000000\t00000000\t0001\t0\t0\t00000000\t00000000\t0\t0\t0\n" +
		"tun0\t00000000\t0101A8C0\t0003\t0\t0\t00000000\t0020A8C0\t0\t0\t0\n"
	routes := parseLinuxDefaultRoutes(text)
	if len(routes) != 1 || routes[0].key != "wlan0" || routes[0].metric != 100 {
		t.Fatalf("unexpected linux default routes: %+v", routes)
	}
}

func TestBuildInfoHotspotWithVpnDefault(t *testing.T) {
	// VPN/TUN owns the selected default route, the phone hotspot keeps its own
	// per-interface default route (gateway=true) and must still win.
	entries := []Entry{
		ent("172.17.0.1", "singbox_tun", "virtual", true, true, true),
		{URL: "http://" + icsHost(5) + ":8123", IP: icsHost(5), Iface: "本地连接* 12", Kind: "hotspot",
			Label: "热点", Virtual: false, Physical: true, Private: true, DefaultRoute: false, Gateway: true},
	}
	info := buildInfo(entries, "172.17.0.1", 8123, "0.0.0.0", false)
	if info.Primary != "http://"+icsHost(5)+":8123" {
		t.Fatalf("primary=%q want hotspot even when a VPN holds the main default route", info.Primary)
	}
}

func TestDetectPrefersEnv(t *testing.T) {
	t.Setenv("LAN_IP", "192.168.1.100")
	t.Setenv("EXTRA_ADDRS", "192.168.50.9, not-an-ip, 127.0.0.1")
	info := Detect("0.0.0.0", 8123)

	if info.Primary != "http://192.168.1.100:8123" {
		t.Fatalf("primary=%q want http://192.168.1.100:8123", info.Primary)
	}
	if info.Source != "env" {
		t.Fatalf("source=%q want env", info.Source)
	}
	foundExtra := false
	for _, c := range info.Candidates {
		if c.IP == "127.0.0.1" {
			t.Fatalf("loopback address must never be a candidate")
		}
		if c.IP == "192.168.50.9" {
			foundExtra = true
			if c.Virtual {
				t.Errorf("EXTRA_ADDRS entry must not be virtual")
			}
		}
		if c.IP == "192.168.1.100" && c.Source != "env" {
			t.Errorf("LAN_IP entry source=%q want env", c.Source)
		}
	}
	if !foundExtra {
		t.Fatalf("EXTRA_ADDRS entry missing from candidates: %+v", info.Candidates)
	}
}

func TestDetectLoopbackBind(t *testing.T) {
	info := Detect("127.0.0.1", 8123)
	if info.Primary != "" {
		t.Fatalf("primary=%q want empty for loopback bind", info.Primary)
	}
	if info.Source != "loopback-bind" {
		t.Fatalf("source=%q want loopback-bind", info.Source)
	}
	if len(info.Candidates) != 0 {
		t.Fatalf("loopback bind should not advertise candidates: %+v", info.Candidates)
	}
}

func TestDetectIgnoresLoopbackEnv(t *testing.T) {
	t.Setenv("LAN_IP", "127.0.0.1")
	t.Setenv("EXTRA_ADDRS", "169.254.10.20")
	info := Detect("0.0.0.0", 8123)
	for _, c := range info.Candidates {
		if strings.HasPrefix(c.IP, "127.") || strings.HasPrefix(c.IP, "169.254.") {
			t.Fatalf("noise address leaked into candidates: %+v", c)
		}
	}
}

func TestDetectNeverPicksVirtualPrimary(t *testing.T) {
	info := Detect("0.0.0.0", 8123)
	if info.Primary == "" {
		return // no usable address on this host (e.g. container without LAN_IP)
	}
	for _, c := range info.Candidates {
		if c.URL == info.Primary && c.Virtual {
			t.Fatalf("virtual address chosen as primary: %+v", c)
		}
	}
}

func TestVirtualSortsLast(t *testing.T) {
	wifi := Entry{Kind: "wifi", Private: true}
	eth := Entry{Kind: "ethernet", Private: true}
	virt := Entry{Kind: "virtual", Virtual: true}
	if score(wifi, "") >= score(eth, "") {
		t.Errorf("wifi should rank before ethernet")
	}
	if score(virt, "") <= score(wifi, "") || score(virt, "") <= score(eth, "") {
		t.Errorf("virtual must rank after physical adapters")
	}
}
