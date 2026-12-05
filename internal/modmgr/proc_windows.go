//go:build windows

package modmgr

import (
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

const th32csSnapProcess = 0x00000002

type processEntry32W struct {
	dwSize              uint32
	cntUsage            uint32
	th32ProcessID       uint32
	th32DefaultHeapID   uintptr
	th32ModuleID        uint32
	cntThreads          uint32
	th32ParentProcessID uint32
	pcPriClassBase      int32
	dwFlags             uint32
	szExeFile           [260]uint16
}

var (
	modKernel32                  = syscall.NewLazyDLL("kernel32.dll")
	procCreateToolhelp32Snapshot = modKernel32.NewProc("CreateToolhelp32Snapshot")
	procProcess32FirstW          = modKernel32.NewProc("Process32FirstW")
	procProcess32NextW           = modKernel32.NewProc("Process32NextW")
	procCloseHandle              = modKernel32.NewProc("CloseHandle")
)

func isWTBinaryName(name string) bool {
	low := strings.ToLower(strings.TrimSpace(name))
	return low == "aces.exe" || low == "aces-min-cpu.exe" || low == "aces_be.exe"
}

// detectWTProcessRunning performs a strictly read-only process snapshot scan
// without calling OpenProcess, avoiding any EAC/BattlEye handle interaction.
func detectWTProcessRunning() bool {
	if err := procCreateToolhelp32Snapshot.Find(); err != nil {
		return false
	}
	snap, _, _ := procCreateToolhelp32Snapshot.Call(th32csSnapProcess, 0)
	if snap == 0 || snap == ^uintptr(0) {
		return false
	}
	defer procCloseHandle.Call(snap)

	var entry processEntry32W
	entry.dwSize = uint32(unsafe.Sizeof(entry))
	r1, _, _ := procProcess32FirstW.Call(snap, uintptr(unsafe.Pointer(&entry)))
	if r1 == 0 {
		return false
	}
	for {
		exe := syscall.UTF16ToString(entry.szExeFile[:])
		if isWTBinaryName(exe) {
			return true
		}
		entry.szExeFile[0] = 0
		r2, _, _ := procProcess32NextW.Call(snap, uintptr(unsafe.Pointer(&entry)))
		if r2 == 0 {
			break
		}
	}
	return false
}

// OpenFolderInExplorer opens an existing directory in Windows Explorer.
func OpenFolderInExplorer(dir string) error {
	abs, err := filepath.Abs(filepath.Clean(dir))
	if err != nil {
		return err
	}
	return exec.Command("explorer.exe", abs).Start()
}
