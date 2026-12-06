//go:build windows

package hotkeys

import (
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"wt-tactical-map/internal/crashlog"
)

const processQueryLimitedInfo = 0x1000

func isWTProcessExe(exePath string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exePath)))
	return base == "aces.exe" || base == "aces-min-cpu.exe" || base == "wt.exe"
}

// StartBombReleaseListener polls GetAsyncKeyState (read-only) for the configured bomb release
// and bomb series keys strictly when fixed-wing flight is active and War Thunder is foregrounded.
func StartBombReleaseListener(cfg BombReleaseListenerConfig) func() {
	user32 := syscall.NewLazyDLL("user32.dll")
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	procGetAsyncKeyState := user32.NewProc("GetAsyncKeyState")
	procGetForegroundWindow := user32.NewProc("GetForegroundWindow")
	procGetWindowThreadProcessId := user32.NewProc("GetWindowThreadProcessId")
	procOpenProcess := kernel32.NewProc("OpenProcess")
	procCloseHandle := kernel32.NewProc("CloseHandle")
	procQueryFullProcessImageNameW := kernel32.NewProc("QueryFullProcessImageNameW")

	if err := procGetAsyncKeyState.Find(); err != nil {
		return func() {}
	}

	var lastHWND uintptr
	var lastIsWT bool

	isWTForeground := func() bool {
		hwnd, _, _ := procGetForegroundWindow.Call()
		if hwnd == 0 {
			lastHWND = 0
			lastIsWT = false
			return false
		}
		if hwnd == lastHWND {
			return lastIsWT
		}
		lastHWND = hwnd
		lastIsWT = false

		var pid uint32
		_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			return false
		}
		hProc, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
		if hProc == 0 {
			return false
		}
		defer procCloseHandle.Call(hProc)

		buf := make([]uint16, 512)
		size := uint32(len(buf))
		r1, _, _ := procQueryFullProcessImageNameW.Call(hProc, 0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size)))
		if r1 != 0 && size > 0 {
			exe := syscall.UTF16ToString(buf[:size])
			lastIsWT = isWTProcessExe(exe)
		}
		return lastIsWT
	}

	isKeyDown := func(vk uint16) bool {
		if vk == 0 {
			return false
		}
		r1, _, _ := procGetAsyncKeyState.Call(uintptr(vk))
		return (r1 & 0x8000) != 0
	}

	stopCh := make(chan struct{})
	prevDown := make(map[uint16]bool, 4)
	lastFireAt := make(map[uint16]time.Time, 4)

	go func() {
		defer crashlog.Recover("hotkeys.StartBombReleaseListener")
		ticker := time.NewTicker(20 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-stopCh:
				return
			case <-ticker.C:
				if cfg.IsFlightActive != nil && !cfg.IsFlightActive() {
					clear(prevDown)
					continue
				}
				if cfg.IsSuppressed != nil && cfg.IsSuppressed() {
					clear(prevDown)
					continue
				}
				if !isWTForeground() {
					clear(prevDown)
					continue
				}
				// Ignore Ctrl+Space / Alt+Space system combinations
				if isKeyDown(0x11) || isKeyDown(0x12) {
					clear(prevDown)
					continue
				}

				type keyTarget struct {
					vk    uint16
					label string
				}
				var targets [2]keyTarget
				nTargets := 0

				relVK := uint16(0x20)
				relLabel := "Space"
				if cfg.GetReleaseKey != nil {
					if v, lbl := cfg.GetReleaseKey(); v != 0 {
						relVK = v
						if lbl != "" {
							relLabel = lbl
						}
					}
				}
				targets[0] = keyTarget{vk: relVK, label: relLabel}
				nTargets = 1

				if cfg.GetSeriesKey != nil {
					if svk, slbl := cfg.GetSeriesKey(); svk != 0 && svk != relVK {
						targets[1] = keyTarget{vk: svk, label: slbl}
						nTargets = 2
					}
				}

				now := time.Now()
				for i := 0; i < nTargets; i++ {
					t := targets[i]
					down := isKeyDown(t.vk)
					if down && !prevDown[t.vk] {
						if lastFireAt[t.vk].IsZero() || now.Sub(lastFireAt[t.vk]) >= 180*time.Millisecond {
							lastFireAt[t.vk] = now
							if cfg.OnRelease != nil {
								cfg.OnRelease(BombReleaseEvent{Key: t.label, VK: t.vk, At: now})
							}
						}
					}
					prevDown[t.vk] = down
				}
			}
		}
	}()

	var stopOnce sync.Once
	return func() {
		stopOnce.Do(func() {
			close(stopCh)
		})
	}
}
