//go:build windows

package netprobe

import (
	"net"
	"syscall"
	"time"
	"unsafe"
)

// v2.1: Windows network facts come from iphlpapi instead of spawning
// route.exe / arp.exe / netsh.exe. Spawning system network tools at startup is
// a classic "network reconnaissance" heuristic that antivirus engines score
// against; the native calls carry the same information with no child process.
var (
	iphlpapiDLL           = syscall.NewLazyDLL("iphlpapi.dll")
	procGetIpForwardTable = iphlpapiDLL.NewProc("GetIpForwardTable")
	procGetIpNetTable     = iphlpapiDLL.NewProc("GetIpNetTable")
)

// MIB_IPFORWARDROW, 15 DWORDs (iphlpapi.h).
type mibIPForwardRow struct {
	Dest      uint32
	Mask      uint32
	Policy    uint32
	NextHop   uint32
	IfIndex   uint32
	RouteType uint32
	Proto     uint32
	Age       uint32
	NextHopAS uint32
	Metric1   uint32
	Metric2   uint32
	Metric3   uint32
	Metric4   uint32
	Metric5   uint32
}

const mibIPForwardRowSize = 60

// MIB_IPNETROW, 24 bytes (iphlpapi.h).
type mibIPNetRow struct {
	Index       uint32
	PhysAddrLen uint32
	PhysAddr    [8]byte
	Addr        uint32
	NetType     uint32
}

const mibIPNetRowSize = 24

// windowsDefaultRoutes returns every real 0.0.0.0/0 route with its interface
// IPv4 address (falling back to the interface name) and effective metric.
func windowsDefaultRoutes() []defaultRoute {
	buf, n, ok := callIpHlpTable(procGetIpForwardTable)
	if !ok || n == 0 {
		return nil
	}
	out := make([]defaultRoute, 0, n)
	for i := uint32(0); i < n; i++ {
		off := 4 + int(i)*mibIPForwardRowSize
		if off+mibIPForwardRowSize > len(buf) {
			break
		}
		row := (*mibIPForwardRow)(unsafe.Pointer(&buf[off]))
		if row.Dest != 0 || row.Mask != 0 {
			continue // not a default route
		}
		if row.NextHop == 0 {
			continue // on-link/interface route, not a gateway route
		}
		name, ip := interfaceByIndex(int(row.IfIndex))
		key := ip
		if key == "" {
			key = name
		}
		if key == "" {
			continue
		}
		out = append(out, defaultRoute{key: key, metric: int(row.Metric1)})
	}
	return out
}

// windowsHotspotPeers counts live IPv4 neighbours on the Windows ICS subnet.
// ok=false means the native table could not be read at all.
func windowsHotspotPeers() (int, bool) {
	buf, n, ok := callIpHlpTable(procGetIpNetTable)
	if !ok {
		return 0, false
	}
	count := 0
	for i := uint32(0); i < n; i++ {
		off := 4 + int(i)*mibIPNetRowSize
		if off+mibIPNetRowSize > len(buf) {
			break
		}
		row := (*mibIPNetRow)(unsafe.Pointer(&buf[off]))
		if row.NetType == 2 { // MIB_IPNET_TYPE_INVALID
			continue
		}
		ip := net.IPv4(byte(row.Addr), byte(row.Addr>>8), byte(row.Addr>>16), byte(row.Addr>>24)).String()
		if !isHotspotPeerIP(ip) {
			continue
		}
		if isBroadcastMAC(row.PhysAddr[:], int(row.PhysAddrLen)) {
			continue
		}
		count++
	}
	return count, true
}

func isBroadcastMAC(mac []byte, length int) bool {
	if length <= 0 || length > len(mac) {
		length = len(mac)
	}
	allFF, allZero := true, true
	for _, b := range mac[:length] {
		if b != 0xff {
			allFF = false
		}
		if b != 0x00 {
			allZero = false
		}
	}
	return allFF || allZero
}

// windowsMediaState reports whether the adapter with this friendly name is
// operationally up (Go derives FlagUp from GetAdaptersAddresses OperStatus).
func windowsMediaState(ifaceName string) bool {
	mediaCache.Lock()
	defer mediaCache.Unlock()
	if mediaCache.states == nil || time.Since(mediaCache.at) >= 5*time.Second {
		states := map[string]bool{}
		if ifaces, err := net.Interfaces(); err == nil {
			for _, iface := range ifaces {
				states[iface.Name] = iface.Flags&net.FlagUp != 0
			}
		}
		mediaCache.states = states
		mediaCache.at = time.Now()
	}
	return mediaCache.states[ifaceName]
}

func interfaceByIndex(idx int) (string, string) {
	iface, err := net.InterfaceByIndex(idx)
	if err != nil || iface == nil {
		return "", ""
	}
	addrs, _ := iface.Addrs()
	for _, a := range addrs {
		ipnet, ok := a.(*net.IPNet)
		if !ok {
			continue
		}
		ip4 := ipnet.IP.To4()
		if ip4 == nil || isNoiseIP(ip4.String()) {
			continue
		}
		return iface.Name, ip4.String()
	}
	return iface.Name, ""
}

// callIpHlpTable wraps the two-call "ask size, then fill buffer" pattern used
// by GetIpForwardTable / GetIpNetTable.
func callIpHlpTable(proc *syscall.LazyProc) ([]byte, uint32, bool) {
	size := uint32(0)
	_, _, _ = proc.Call(0, uintptr(unsafe.Pointer(&size)), 0)
	if size == 0 {
		return nil, 0, false
	}
	// Leave slack: the table can grow between the sizing call and the read.
	buf := make([]byte, size+1024)
	got := size + 1024
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&got)), 0)
	if r != 0 {
		return nil, 0, false
	}
	n := *(*uint32)(unsafe.Pointer(&buf[0]))
	return buf, n, true
}
