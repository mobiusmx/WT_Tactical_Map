//go:build !windows

package aihub

func dpapiEncrypt(_ []byte) ([]byte, bool) {
	return nil, false
}

func dpapiDecrypt(_ []byte) ([]byte, bool) {
	return nil, false
}
