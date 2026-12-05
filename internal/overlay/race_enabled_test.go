//go:build race

package overlay

func maxAutoAlignMatchMs() int64 {
	// Race detector instrumentation slows CPU-bound ZNCC loops ~8-12x.
	return 10000
}
