//go:build !windows

package overlay

func enumerateMonitors() []MonitorDescriptor {
	return []MonitorDescriptor{
		{
			ProfileKey:  BuildMonitorProfileKey("", "PRIMARY", 1920, 1080),
			DeviceName:  "PRIMARY",
			MonitorRect: ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
			WorkRect:    ScreenRect{Left: 0, Top: 0, Right: 1920, Bottom: 1080},
			Width:       1920,
			Height:      1080,
			IsPrimary:   true,
		},
	}
}
