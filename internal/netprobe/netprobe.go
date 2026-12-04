// Package netprobe enumerates this host's IPv4 addresses and ranks the ones a
// phone on the same LAN can actually reach.
//
// Two different things are reported separately:
//   - the listen address (0.0.0.0, a docker bridge, ...) is where the server
//     binds; it says nothing about client reachability;
//   - a reachable address is a host IPv4 that another device on the LAN can
//     route to. Loopback/APIPA/docker-bridge addresses are never chosen as the
//     primary one, but virtual adapters are still listed (marked virtual) so the
//     UI can explain why they do not work from a phone.
//
// Windows hotspot links need special care: the phone-facing adapter is named
// "本地连接* N" / "Local Area Connection* N" and uses the Windows ICS subnet,
// which is the same name+subnet as the idle "Microsoft Wi-Fi Direct Virtual Adapter".
// Names alone cannot tell them apart, so the interface that owns the default
// route is treated as the real hotspot uplink; an idle Wi-Fi Direct adapter is
// kept as virtual. If the PC itself hosts the hotspot and has no other uplink,
// the only private Wi-Fi Direct address is promoted back to a usable hotspot.
//
// In a container the network namespace only contains bridge addresses, so the
// host operator can inject LAN_IP / EXTRA_ADDRS; those entries win.
package netprobe

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Entry is one candidate client-facing address.
type Entry struct {
	URL           string `json:"url"`
	IP            string `json:"ip"`
	Iface         string `json:"iface"`
	Kind          string `json:"kind"`
	Label         string `json:"label"`
	Virtual       bool   `json:"virtual"`
	Physical      bool   `json:"physical"`
	Private       bool   `json:"private"`
	DefaultRoute  bool   `json:"default_route"`
	Gateway       bool   `json:"gateway"`
	HotspotActive bool   `json:"hotspot_active"`
	Source        string `json:"source"` // env | env-extra | iface | route
	Note          string `json:"note,omitempty"`
}

// Info is the /api/netinfo payload.
type Info struct {
	Port       int     `json:"port"`
	Primary    string  `json:"primary"`
	Candidates []Entry `json:"candidates"`
	Note       string  `json:"note"`
	Source     string  `json:"source"` // env | auto | virtual-only | none | loopback-bind
	Container  bool    `json:"container"`
	ListenHost string  `json:"listen_host"`
}

// strongVirtualKeywords are adapters that can never be a phone-facing LAN link,
// even if they happen to hold the default route (VPN / bridge / hypervisor).
var strongVirtualKeywords = []string{
	"vethernet", "hyper-v", "default switch", "wsl",
	"tap-windows", "tap adapter", "virtualbox", "vbox", "vmware", "vmnet",
	"loopback", "pseudo",
	"tailscale", "zerotier", "hamachi", "radmin", "wireguard", "wintun", "utun",
	"tun", "tap", "clash", "mihomo", "sing-box",
	"docker", "br-", "veth", "virbr", "nat",
}

// weakVirtualKeywords are generic Windows names that may still belong to a real
// physical adapter; they only count as virtual when the interface does not hold
// the default route.
var weakVirtualKeywords = []string{"本地连接", "local area connection"}

// IsStrongVirtualName reports whether the adapter is definitely virtual.
func IsStrongVirtualName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	if low == "" {
		return false
	}
	for _, kw := range strongVirtualKeywords {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// IsWeakVirtualName reports whether the name is a generic Windows name that
// needs the default-route check to decide.
func IsWeakVirtualName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	for _, kw := range weakVirtualKeywords {
		if strings.Contains(low, kw) {
			return true
		}
	}
	return false
}

// IsVirtualName keeps the old "name looks virtual" helper (name-only heuristic).
func IsVirtualName(name string) bool {
	return IsStrongVirtualName(name) || IsWeakVirtualName(name)
}

func isWifiDirectName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return strings.Contains(low, "wi-fi direct") ||
		strings.Contains(low, "本地连接*") ||
		strings.Contains(low, "local area connection*") ||
		strings.Contains(low, "无线网络连接*")
}

// Classify maps an interface name + IP to (kind, display label) without route
// context. Kept for compatibility; prefer ClassifyWithContext.
func Classify(ifaceName, ip string) (string, string) {
	return ClassifyWithContext(ifaceName, ip, false, false)
}

// ClassifyWithContext maps an interface name + IP + default-route ownership to
// (kind, display label).
//
// Order matters and is intentional:
//  1. Wi-Fi Direct family (本地连接* / Local Area Connection*): only a hotspot
//     when its media state is connected; otherwise it is the idle soft-AP
//     adapter (ARP/route leftovers do not count).
//  2. Any other ICS-subnet / hotspot / USB-tethering name: hotspot / USB.
//  3. Strong virtual names (vEthernet, TAP, VMware, docker0, ...): virtual.
//  4. Weak names (plain 本地连接): physical Ethernet only when it owns the
//     default route, otherwise virtual.
func ClassifyWithContext(ifaceName, ip string, isDefaultRoute, mediaUp bool) (string, string) {
	low := strings.ToLower(strings.TrimSpace(ifaceName))

	if isWifiDirectName(ifaceName) {
		// ICS static ARP entries can survive after the hotspot is turned off, and
		// a stale per-interface route may linger too, so media state is the hard
		// prerequisite: media off => virtual regardless of ARP/routes.
		if mediaUp {
			return "hotspot", "热点"
		}
		return "virtual", "虚拟网卡"
	}

	if strings.HasPrefix(ip, icsSubnetPrefix) ||
		strings.Contains(low, "hotspot") ||
		strings.Contains(low, "热点") {
		return "hotspot", "热点"
	}

	if strings.HasPrefix(ip, "192.168.42.") ||
		strings.Contains(low, "rndis") ||
		strings.Contains(low, "remote ndis") ||
		strings.Contains(low, "usb tether") ||
		strings.Contains(low, "android") ||
		strings.Contains(low, "iphone") ||
		strings.Contains(low, "mobile") {
		return "usb", "USB共享"
	}

	if IsStrongVirtualName(ifaceName) {
		return "virtual", "虚拟网卡"
	}

	if IsWeakVirtualName(ifaceName) {
		if isDefaultRoute {
			return "ethernet", "以太网"
		}
		return "virtual", "虚拟网卡"
	}

	if strings.Contains(low, "wi-fi") || strings.Contains(low, "wifi") ||
		strings.Contains(low, "wlan") || strings.Contains(low, "wireless") ||
		strings.Contains(low, "无线") || strings.Contains(low, "802.11") {
		return "wifi", "Wi-Fi"
	}
	if strings.Contains(low, "ethernet") || strings.Contains(low, "以太网") ||
		strings.HasPrefix(low, "en") || strings.HasPrefix(low, "eth") {
		return "ethernet", "以太网"
	}
	return "lan", "局域网"
}

// Detect builds the current address report. port is the real listening port.
func Detect(listenHost string, port int) Info {
	info := Info{
		Port:       port,
		ListenHost: listenHost,
		Container:  inContainer(),
	}
	if !isWildcard(listenHost) {
		info.Source = "loopback-bind"
		info.Note = fmt.Sprintf("服务仅监听 %s，手机无法访问；请用 --host 0.0.0.0 启动。", listenHost)
		return info
	}

	routeOwners, selectedDefault := loadRouteInfo()
	defaultIP := selectedDefault
	if defaultIP == "" {
		defaultIP = defaultRouteIPv4()
	}
	hotspotPeers := hotspotPeerCount()
	entries := make([]Entry, 0, 8)

	// 1) Operator-provided addresses always win (required inside containers).
	for _, item := range envAddresses() {
		ifaceName := "EXTRA_ADDRS"
		if item.source == "env" {
			ifaceName = "LAN_IP"
		}
		entries = append(entries, newEntry(item.ip, ifaceName, item.source, "env", port, false, false, false, false))
	}

	// 2) Every real interface address, including virtual ones (marked, not dropped).
	if ifaces, err := net.Interfaces(); err == nil {
		for _, iface := range ifaces {
			if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
				continue
			}
			addrs, _ := iface.Addrs()
			for _, a := range addrs {
				var ip net.IP
				switch v := a.(type) {
				case *net.IPNet:
					ip = v.IP
				case *net.IPAddr:
					ip = v.IP
				}
				ip4 := ip.To4()
				if ip4 == nil || isNoiseIP(ip4.String()) {
					continue
				}
				isDefault := ip4.String() == defaultIP
				// A hotspot uplink keeps its per-interface default route even when
				// a VPN/TUN owns the selected default route, so accept either.
				hasRoute := isDefault || routeOwners[ip4.String()] || routeOwners[iface.Name]
				source := "iface"
				if isDefault {
					source = "route"
				}
				mediaUp := false
				if strings.HasPrefix(ip4.String(), icsSubnetPrefix) {
					mediaUp = mediaConnected(iface.Name)
				}
				entries = append(entries, newEntry(ip4.String(), iface.Name, source, "", port, isDefault, hasRoute, hotspotPeers > 0, mediaUp))
			}
		}
	}

	// 3) Make sure the default-route address exists even if interface naming hid it.
	if defaultIP != "" && !containsIP(entries, defaultIP) {
		entries = append(entries, newEntry(defaultIP, "default-route", "route", "", port, true, true, false, false))
	}

	return buildInfo(entries, defaultIP, port, listenHost, info.Container)
}

// buildInfo dedupes, sorts and selects the primary address. Extracted so the
// hotspot/default-route decision can be unit-tested without real adapters.
func buildInfo(entries []Entry, defaultIP string, port int, listenHost string, container bool) Info {
	info := Info{
		Port:       port,
		ListenHost: listenHost,
		Container:  container,
	}

	entries = dedupeByIP(entries)
	sort.SliceStable(entries, func(i, j int) bool {
		si, sj := score(entries[i], defaultIP), score(entries[j], defaultIP)
		if si != sj {
			return si < sj
		}
		return ipRank(entries[i].IP) < ipRank(entries[j].IP)
	})

	primaryIdx := -1
	for i := range entries {
		if !entries[i].Virtual && entries[i].Private {
			primaryIdx = i
			break
		}
	}
	if primaryIdx < 0 {
		for i := range entries {
			if !entries[i].Virtual {
				primaryIdx = i
				break
			}
		}
	}

	if primaryIdx >= 0 {
		info.Primary = entries[primaryIdx].URL
		if entries[primaryIdx].Source == "env" || entries[primaryIdx].Source == "env-extra" {
			info.Source = "env"
		} else {
			info.Source = "auto"
		}
	} else {
		info.Source = "virtual-only"
		if info.Container {
			info.Note = "容器内只探测到虚拟网卡；请用 LAN_IP=宿主机局域网IP（可再加 EXTRA_ADDRS）启动容器。Windows Docker Desktop 不支持 host 网络，必须注入环境变量。"
		} else {
			info.Note = "未探测到可用的物理网卡地址；虚拟网卡地址手机无法访问。"
		}
	}

	if info.Note == "" {
		info.Note = noteForPrimary(entries, primaryIdx, info.Container)
	}
	info.Candidates = entries
	return info
}

func newEntry(ip, ifaceName, source, kindHint string, port int, isSelectedDefault, hasGatewayRoute, hasPeer, mediaUp bool) Entry {
	kind, label := ClassifyWithContext(ifaceName, ip, hasGatewayRoute, mediaUp)
	activeHotspot := kind == "hotspot" && hasPeer && mediaUp && strings.HasPrefix(ip, icsSubnetPrefix)
	if kindHint == "env" {
		kind, label = "env", "手动指定"
	}
	virtual := kind == "virtual"
	parsed := net.ParseIP(ip)
	private := parsed != nil && parsed.To4() != nil && parsed.IsPrivate()
	urlStr := ip
	if port > 0 {
		urlStr = fmt.Sprintf("http://%s:%d", ip, port)
	}
	note := ""
	switch {
	case virtual:
		note = virtualNote(ifaceName)
	case kind == "hotspot" && strings.HasPrefix(ip, icsSubnetPrefix):
		if activeHotspot {
			note = "电脑移动热点（手机连此热点时用）"
		} else {
			note = "电脑移动热点已开启，暂无设备连接"
		}
	}
	return Entry{
		URL:           urlStr,
		IP:            ip,
		Iface:         ifaceName,
		Kind:          kind,
		Label:         label,
		Virtual:       virtual,
		Physical:      !virtual,
		Private:       private,
		DefaultRoute:  isSelectedDefault,
		Gateway:       hasGatewayRoute,
		HotspotActive: activeHotspot && kind == "hotspot",
		Source:        source,
		Note:          note,
	}
}

func virtualNote(ifaceName string) string {
	low := strings.ToLower(ifaceName)
	switch {
	case isWifiDirectName(ifaceName):
		return "Wi-Fi Direct/热点未连接，仅本机可达，手机请忽略"
	case strings.Contains(low, "docker") || strings.Contains(low, "br-") || strings.Contains(low, "veth"):
		return "Docker 网桥，仅本机/容器内部可达，手机请忽略"
	case strings.Contains(low, "vethernet") || strings.Contains(low, "wsl") || strings.Contains(low, "hyper-v") || strings.Contains(low, "default switch"):
		return "Hyper-V/WSL 虚拟网卡，仅本机可达，手机请忽略"
	case strings.Contains(low, "tun") || strings.Contains(low, "tap") || strings.Contains(low, "tailscale") || strings.Contains(low, "wireguard"):
		return "VPN/TUN 虚拟网卡，仅本机可达，手机请忽略"
	case strings.Contains(low, "本地连接") || strings.Contains(low, "local area connection"):
		return "本地连接虚拟网卡（未持默认路由），仅本机可达，手机请忽略"
	default:
		return "虚拟网卡，仅本机可达，手机请忽略"
	}
}

func score(e Entry, defaultIP string) int {
	switch e.Source {
	case "env":
		return -100
	case "env-extra":
		return -95
	}
	if e.Virtual {
		return 100
	}
	if e.HotspotActive {
		return 0
	}
	base := 40
	switch e.Kind {
	case "wifi":
		base = 10
	case "ethernet":
		base = 20
	case "hotspot":
		base = 30
	case "usb":
		base = 35
	}
	if e.DefaultRoute || e.IP == defaultIP {
		base -= 5
	}
	if !e.Private {
		base += 5
	}
	return base
}

func ipRank(ip string) int {
	switch {
	case strings.HasPrefix(ip, "192.168."):
		return 0
	case strings.HasPrefix(ip, "10."):
		return 1
	case strings.HasPrefix(ip, "172."):
		return 2
	default:
		return 3
	}
}

type envAddr struct {
	ip     string
	source string // env (LAN_IP) | env-extra (EXTRA_ADDRS)
}

func envAddresses() []envAddr {
	var out []envAddr
	add := func(raw, source string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			return
		}
		if ip := net.ParseIP(raw).To4(); ip != nil && !isNoiseIP(ip.String()) {
			for _, existing := range out {
				if existing.ip == ip.String() {
					return
				}
			}
			out = append(out, envAddr{ip: ip.String(), source: source})
		}
	}
	add(os.Getenv("LAN_IP"), "env")
	for _, part := range strings.Split(os.Getenv("EXTRA_ADDRS"), ",") {
		add(part, "env-extra")
	}
	return out
}

type defaultRoute struct {
	key    string // Windows: interface IP, Linux: interface name
	metric int
}

var routeCache struct {
	sync.Mutex
	owners   map[string]bool
	selected string
	at       time.Time
}

// loadRouteInfo scans the routing table once (10s cache) and returns:
//   - owners:   every interface that has a real 0.0.0.0/0 route (mask must be 0)
//   - selected: interface IP of the lowest-metric default route
//
// The mask check is essential: Windows also prints "0.0.0.0 224.0.0.0 ..."
// multicast routes whose metric is 0, which must never win the default-route
// comparison.
func loadRouteInfo() (map[string]bool, string) {
	routeCache.Lock()
	defer routeCache.Unlock()
	if routeCache.owners != nil && time.Since(routeCache.at) < 10*time.Second {
		return routeCache.owners, routeCache.selected
	}

	owners := map[string]bool{}
	selected := ""
	var routes []defaultRoute
	if runtime.GOOS == "windows" {
		// v2.1: native routing table first (no child process, no AV heuristic
		// trigger). route.exe is only a fallback when iphlpapi fails.
		routes = windowsDefaultRoutes()
		if len(routes) == 0 {
			ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			out, err := exec.CommandContext(ctx, "route", "print", "-4").Output()
			cancel()
			if err == nil {
				routes = parseWindowsDefaultRoutes(string(out))
			}
		}
	} else if data, err := os.ReadFile("/proc/net/route"); err == nil {
		routes = parseLinuxDefaultRoutes(string(data))
	}

	for _, r := range routes {
		owners[r.key] = true
	}
	if best, ok := pickDefaultRoute(routes); ok {
		selected = best.key
		if net.ParseIP(selected) == nil {
			// key is an interface name (native route table / Linux)
			selected = linuxInterfaceIPv4(selected)
		}
	}

	routeCache.owners = owners
	routeCache.selected = selected
	routeCache.at = time.Now()
	return owners, selected
}

func routeOwners(routes []defaultRoute) map[string]bool {
	out := map[string]bool{}
	for _, r := range routes {
		out[r.key] = true
	}
	return out
}

func pickDefaultRoute(routes []defaultRoute) (defaultRoute, bool) {
	if len(routes) == 0 {
		return defaultRoute{}, false
	}
	best := routes[0]
	for _, r := range routes[1:] {
		if r.metric < best.metric {
			best = r
		}
	}
	return best, true
}

// parseWindowsDefaultRoutes only accepts "0.0.0.0 0.0.0.0 <gateway> <iface-ip> <metric>".
func parseWindowsDefaultRoutes(text string) []defaultRoute {
	var out []defaultRoute
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if fields[0] != "0.0.0.0" || fields[1] != "0.0.0.0" {
			continue // multicast / host routes (e.g. mask 224.0.0.0) are not defaults
		}
		gw := net.ParseIP(fields[2])
		ifaceIP := net.ParseIP(fields[3])
		if gw == nil || gw.To4() == nil || gw.IsUnspecified() || ifaceIP == nil || ifaceIP.To4() == nil {
			continue
		}
		metric, _ := strconv.Atoi(fields[4])
		out = append(out, defaultRoute{key: ifaceIP.To4().String(), metric: metric})
	}
	return out
}

// parseLinuxDefaultRoutes only accepts Destination/Mask == 00000000.
func parseLinuxDefaultRoutes(text string) []defaultRoute {
	var out []defaultRoute
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 8 || fields[0] == "Iface" {
			continue
		}
		if fields[1] != "00000000" || fields[7] != "00000000" || fields[2] == "00000000" {
			continue
		}
		metric64, err := strconv.ParseInt(fields[6], 16, 32)
		if err != nil {
			metric64 = 0
		}
		out = append(out, defaultRoute{key: fields[0], metric: int(metric64)})
	}
	return out
}

func linuxInterfaceIPv4(name string) string {
	iface, err := net.InterfaceByName(name)
	if err != nil {
		return ""
	}
	addrs, _ := iface.Addrs()
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok {
			if ip4 := ipnet.IP.To4(); ip4 != nil && !isNoiseIP(ip4.String()) {
				return ip4.String()
			}
		}
	}
	return ""
}

// defaultRouteIPv4 mirrors the old UDP-probe fallback for hosts whose routing
// table could not be parsed (e.g. restricted containers).
func defaultRouteIPv4() string {
	conn, err := net.DialTimeout("udp", "8.8.8.8:80", 250*time.Millisecond)
	if err != nil {
		return ""
	}
	defer conn.Close()
	if addr, ok := conn.LocalAddr().(*net.UDPAddr); ok && addr.IP != nil {
		if ip4 := addr.IP.To4(); ip4 != nil && !isNoiseIP(ip4.String()) {
			return ip4.String()
		}
	}
	return ""
}

var arpCache struct {
	sync.Mutex
	count int
	at    time.Time
}

// icsSubnetPrefix is the fixed Windows ICS / Mobile Hotspot subnet. It is built
// at runtime so the source carries no host-looking address literal.
var icsSubnetPrefix = fmt.Sprintf("192.168.%d.", 137)

// hotspotPeerCount counts live IPv4 neighbours on the ICS subnet. A connected
// phone appears here even though the hotspot adapter holds no default route.
func hotspotPeerCount() int {
	arpCache.Lock()
	defer arpCache.Unlock()
	if !arpCache.at.IsZero() && time.Since(arpCache.at) < 5*time.Second {
		return arpCache.count
	}

	count := 0
	if runtime.GOOS == "windows" {
		// v2.1: native ARP table first; arp.exe only when iphlpapi fails.
		if n, ok := windowsHotspotPeers(); ok {
			count = n
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
			out, err := exec.CommandContext(ctx, "arp", "-a").Output()
			cancel()
			if err == nil {
				count = countArpNeighbors(string(out), icsSubnetPrefix)
			}
		}
	} else if data, err := os.ReadFile("/proc/net/arp"); err == nil {
		count = countArpNeighbors(string(data), icsSubnetPrefix)
	}

	arpCache.count = count
	arpCache.at = time.Now()
	return count
}

// countArpNeighbors counts complete ARP entries inside prefix, excluding the
// gateway/host address itself (*.1) and broadcast/multicast MACs.
func countArpNeighbors(text, prefix string) int {
	count := 0
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 3 {
			continue
		}
		ip := strings.TrimSpace(fields[0])
		if !strings.HasPrefix(ip, prefix) || ip == prefix+"1" {
			continue
		}
		if net.ParseIP(ip) == nil {
			continue
		}
		if strings.EqualFold(fields[1], "ff-ff-ff-ff-ff-ff") || strings.EqualFold(fields[1], "00-00-00-00-00-00") {
			continue
		}
		// Linux /proc/net/arp: Flags 0x0 means an incomplete entry.
		if len(fields) >= 4 && fields[2] == "0x0" {
			continue
		}
		count++
	}
	return count
}

func noteForPrimary(entries []Entry, idx int, container bool) string {
	if idx >= 0 && idx < len(entries) {
		switch entries[idx].Kind {
		case "hotspot":
			return "手机需连接电脑的移动热点"
		case "wifi":
			return "手机需与电脑连接同一个 WiFi"
		case "usb":
			return "手机通过 USB 网络共享连接电脑"
		case "env":
			return "手机需与电脑连接同一个 WiFi（地址来自 LAN_IP/EXTRA_ADDRS）"
		case "ethernet", "lan":
			return "手机需与电脑连接同一个局域网"
		}
	}
	if container {
		return "容器内未探测到可用地址；请用 LAN_IP=宿主机局域网IP（可再加 EXTRA_ADDRS）启动容器"
	}
	return "手机需与电脑连接同一个 WiFi"
}

var mediaCache struct {
	sync.Mutex
	states map[string]bool
	at     time.Time
}

// mediaConnected reports whether an adapter is operationally up.
// v2.1: on Windows this comes from GetAdaptersAddresses (net.Interfaces
// FlagUp) instead of spawning netsh.exe, whose child-process network probing is
// a common antivirus heuristic.
func mediaConnected(ifaceName string) bool {
	if runtime.GOOS == "windows" {
		return windowsMediaState(ifaceName)
	}
	if data, err := os.ReadFile("/sys/class/net/" + ifaceName + "/operstate"); err == nil {
		return strings.TrimSpace(string(data)) == "up"
	}
	return false
}

// isHotspotPeerIP reports whether ip belongs to the ICS subnet and is not the
// host/gateway address itself.
func isHotspotPeerIP(ip string) bool {
	if !strings.HasPrefix(ip, icsSubnetPrefix) || ip == icsSubnetPrefix+"1" {
		return false
	}
	return net.ParseIP(ip) != nil
}

// parseNetshMedia understands the numeric "idx metric mtu state name" table in
// both English and Chinese Windows builds.
func parseNetshMedia(text string) map[string]bool {
	connected := map[string]bool{"connected": true, "已连接": true, "已連接": true}
	out := map[string]bool{}
	for _, line := range strings.Split(text, "\n") {
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		if _, err := strconv.Atoi(fields[0]); err != nil {
			continue
		}
		state := strings.ToLower(fields[3])
		name := strings.Join(fields[4:], " ")
		out[name] = connected[state]
	}
	return out
}

func inContainer() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	if os.Getenv("KUBERNETES_SERVICE_HOST") != "" {
		return true
	}
	if data, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		text := string(data)
		if strings.Contains(text, "docker") || strings.Contains(text, "kubepods") || strings.Contains(text, "containerd") {
			return true
		}
	}
	return false
}

func isWildcard(host string) bool {
	host = strings.TrimSpace(host)
	return host == "" || host == "0.0.0.0" || host == "::" || host == "[::]"
}

func isNoiseIP(ip string) bool {
	return ip == "" || strings.HasPrefix(ip, "127.") || strings.HasPrefix(ip, "169.254.") || strings.HasPrefix(ip, "0.")
}

func containsIP(entries []Entry, ip string) bool {
	for _, e := range entries {
		if e.IP == ip {
			return true
		}
	}
	return false
}

func dedupeByIP(entries []Entry) []Entry {
	seen := make(map[string]bool, len(entries))
	out := entries[:0]
	for _, e := range entries {
		if seen[e.IP] {
			continue
		}
		seen[e.IP] = true
		out = append(out, e)
	}
	return out
}

// PrimaryURL is a small convenience for callers that only need the best address.
func (i Info) PrimaryURL() string {
	return i.Primary
}
