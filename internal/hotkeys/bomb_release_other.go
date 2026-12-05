//go:build !windows

package hotkeys

func StartBombReleaseListener(_ BombReleaseListenerConfig) func() {
	return func() {}
}
