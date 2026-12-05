//go:build !race

package overlay

func maxAutoAlignMatchMs() int64 {
	return 400
}
