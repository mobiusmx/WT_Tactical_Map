//go:build windows

package gallery

import (
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

var (
	modAdvapi32          = syscall.NewLazyDLL("advapi32.dll")
	procRegOpenKeyExW    = modAdvapi32.NewProc("RegOpenKeyExW")
	procRegQueryValueExW = modAdvapi32.NewProc("RegQueryValueExW")
	procRegCloseKey      = modAdvapi32.NewProc("RegCloseKey")
)

const (
	hkeyCurrentUser   = uintptr(0x80000001)
	keyQueryValue     = 0x0001
	regSZ             = 1
	regExpandSZ       = 2
	regDword          = 4
	winInetRegSubKey  = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`
	proxyCacheTTL     = 5 * time.Second
)

type winProxySnapshot struct {
	enabled  bool
	server   string
	override string
	loadedAt time.Time
}

var (
	winProxyMu    sync.Mutex
	winProxyCache winProxySnapshot
)

func regOpenInternetSettings() (syscall.Handle, bool) {
	if err := procRegOpenKeyExW.Find(); err != nil {
		return 0, false
	}
	subKeyPtr, err := syscall.UTF16PtrFromString(winInetRegSubKey)
	if err != nil {
		return 0, false
	}
	var hKey syscall.Handle
	r0, _, _ := procRegOpenKeyExW.Call(
		hkeyCurrentUser,
		uintptr(unsafe.Pointer(subKeyPtr)),
		0,
		keyQueryValue,
		uintptr(unsafe.Pointer(&hKey)),
	)
	if r0 != 0 {
		return 0, false
	}
	return hKey, true
}

func regQueryDWORD(hKey syscall.Handle, name string) (uint32, bool) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return 0, false
	}
	var typ uint32
	var val uint32
	size := uint32(unsafe.Sizeof(val))
	r0, _, _ := procRegQueryValueExW.Call(
		uintptr(hKey),
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&val)),
		uintptr(unsafe.Pointer(&size)),
	)
	if r0 != 0 || typ != regDword {
		return 0, false
	}
	return val, true
}

func regQueryString(hKey syscall.Handle, name string) (string, bool) {
	namePtr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return "", false
	}
	var typ uint32
	var size uint32
	r0, _, _ := procRegQueryValueExW.Call(
		uintptr(hKey),
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		0,
		uintptr(unsafe.Pointer(&size)),
	)
	if r0 != 0 || size == 0 || size > 65536 {
		return "", false
	}
	buf := make([]uint16, (size+1)/2)
	r1, _, _ := procRegQueryValueExW.Call(
		uintptr(hKey),
		uintptr(unsafe.Pointer(namePtr)),
		0,
		uintptr(unsafe.Pointer(&typ)),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if r1 != 0 || (typ != regSZ && typ != regExpandSZ) {
		return "", false
	}
	return syscall.UTF16ToString(buf), true
}

func readWindowsSystemProxy() winProxySnapshot {
	winProxyMu.Lock()
	defer winProxyMu.Unlock()
	if time.Since(winProxyCache.loadedAt) < proxyCacheTTL {
		return winProxyCache
	}
	snap := winProxySnapshot{loadedAt: time.Now()}
	hKey, ok := regOpenInternetSettings()
	if ok {
		defer procRegCloseKey.Call(uintptr(hKey))
		if en, okEn := regQueryDWORD(hKey, "ProxyEnable"); okEn {
			snap.enabled = en != 0
		}
		if srv, okSrv := regQueryString(hKey, "ProxyServer"); okSrv {
			snap.server = strings.TrimSpace(srv)
		}
		if ovr, okOvr := regQueryString(hKey, "ProxyOverride"); okOvr {
			snap.override = strings.TrimSpace(ovr)
		}
	}
	winProxyCache = snap
	return snap
}

func isLoopbackRequest(req *http.Request) bool {
	if req == nil || req.URL == nil {
		return false
	}
	host := strings.ToLower(strings.TrimSpace(req.URL.Hostname()))
	if host == "localhost" || host == "127.0.0.1" || host == "::1" {
		return true
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return true
	}
	return false
}

func shouldBypassWindowsProxy(host, override string) bool {
	if strings.TrimSpace(override) == "" {
		return false
	}
	lowHost := strings.ToLower(strings.TrimSpace(host))
	for _, entry := range strings.Split(override, ";") {
		pat := strings.ToLower(strings.TrimSpace(entry))
		if pat == "" {
			continue
		}
		if pat == "<local>" && !strings.Contains(lowHost, ".") {
			return true
		}
		if pat == lowHost {
			return true
		}
		if strings.HasPrefix(pat, "*.") && strings.HasSuffix(lowHost, pat[1:]) {
			return true
		}
		if strings.HasPrefix(pat, ".") && strings.HasSuffix(lowHost, pat) {
			return true
		}
		if strings.HasSuffix(pat, "*") && strings.HasPrefix(lowHost, strings.TrimSuffix(pat, "*")) {
			return true
		}
	}
	return false
}

func parseWindowsProxyServer(raw, scheme string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var chosen string
	if strings.Contains(raw, "=") {
		byScheme := make(map[string]string)
		for _, part := range strings.Split(raw, ";") {
			kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
			if len(kv) != 2 {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(kv[0]))
			v := strings.TrimSpace(kv[1])
			if k != "" && v != "" {
				byScheme[k] = v
			}
		}
		lowScheme := strings.ToLower(scheme)
		if v, ok := byScheme[lowScheme]; ok {
			chosen = v
		} else if v, ok := byScheme["https"]; ok {
			chosen = v
		} else if v, ok := byScheme["http"]; ok {
			chosen = v
		} else if v, ok := byScheme["socks"]; ok {
			chosen = "socks5://" + strings.TrimPrefix(v, "socks5://")
		}
	} else {
		chosen = raw
	}
	if chosen == "" {
		return nil
	}
	if !strings.Contains(chosen, "://") {
		chosen = "http://" + chosen
	}
	u, err := url.Parse(chosen)
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

// SystemAwareProxy resolves proxy settings from environment variables first, then Windows Internet Settings.
// Loopback hosts always bypass proxies so local httptest.Server unit tests stay isolated.
func SystemAwareProxy(req *http.Request) (*url.URL, error) {
	if isLoopbackRequest(req) {
		return nil, nil
	}
	if u, err := http.ProxyFromEnvironment(req); err == nil && u != nil {
		return u, nil
	} else if err != nil {
		return nil, err
	}

	snap := readWindowsSystemProxy()
	if !snap.enabled || snap.server == "" {
		return nil, nil
	}
	if req != nil && req.URL != nil && shouldBypassWindowsProxy(req.URL.Hostname(), snap.override) {
		return nil, nil
	}
	scheme := "https"
	if req != nil && req.URL != nil && req.URL.Scheme != "" {
		scheme = req.URL.Scheme
	}
	return parseWindowsProxyServer(snap.server, scheme), nil
}

// NewExternalHTTPClient creates an HTTP client that inherits env and Windows system proxies.
func NewExternalHTTPClient(timeout time.Duration) *http.Client {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	tr := &http.Transport{
		Proxy:                 SystemAwareProxy,
		DialContext:           (&net.Dialer{Timeout: 8 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          32,
		IdleConnTimeout:       30 * time.Second,
		TLSHandshakeTimeout:   8 * time.Second,
		ResponseHeaderTimeout: 15 * time.Second,
		ExpectContinueTimeout: 1 * time.Second,
	}
	return &http.Client{
		Timeout:   timeout,
		Transport: tr,
	}
}
