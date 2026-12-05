//go:build !windows

package modmgr

import "os/exec"

func detectWTProcessRunning() bool {
	return false
}

// OpenFolderInExplorer opens a directory in the system file manager.
func OpenFolderInExplorer(dir string) error {
	return exec.Command("xdg-open", dir).Start()
}
