package aihub

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	prefixDPAPI  = "enc:dpapi:"
	prefixAESGCM = "enc:aesgcm:"
)

func MaskKey(key string) string {
	k := strings.TrimSpace(key)
	if k == "" {
		return ""
	}
	if len(k) <= 8 {
		return "****"
	}
	return k[:4] + "****" + k[len(k)-4:]
}

// SanitizeError strips any sensitive API key strings from error messages before logging or persisting.
func SanitizeError(errText string, secrets ...string) string {
	out := strings.TrimSpace(errText)
	if out == "" {
		return ""
	}
	for _, sec := range secrets {
		s := strings.TrimSpace(sec)
		if len(s) >= 6 {
			out = strings.ReplaceAll(out, s, MaskKey(s))
		}
	}
	return out
}

func encryptSecret(plain, routesDir string) (string, error) {
	p := strings.TrimSpace(plain)
	if p == "" {
		return "", nil
	}
	if enc, ok := dpapiEncrypt([]byte(p)); ok {
		return prefixDPAPI + base64.StdEncoding.EncodeToString(enc), nil
	}
	key, err := loadOrCreateAESKey(routesDir)
	if err != nil {
		return "", err
	}
	enc, err := aesGCMEncrypt(key, []byte(p))
	if err != nil {
		return "", err
	}
	return prefixAESGCM + base64.StdEncoding.EncodeToString(enc), nil
}

func decryptSecret(stored, routesDir string) (string, error) {
	s := strings.TrimSpace(stored)
	if s == "" {
		return "", nil
	}
	if strings.HasPrefix(s, prefixDPAPI) {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, prefixDPAPI))
		if err != nil {
			return "", err
		}
		plain, ok := dpapiDecrypt(raw)
		if !ok {
			return "", errors.New("dpapi decrypt failed")
		}
		return string(plain), nil
	}
	if strings.HasPrefix(s, prefixAESGCM) {
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(s, prefixAESGCM))
		if err != nil {
			return "", err
		}
		key, err := loadOrCreateAESKey(routesDir)
		if err != nil {
			return "", err
		}
		plain, err := aesGCMDecrypt(key, raw)
		if err != nil {
			return "", err
		}
		return string(plain), nil
	}
	// Legacy plaintext fallback
	return s, nil
}

func loadOrCreateAESKey(routesDir string) ([]byte, error) {
	if strings.TrimSpace(routesDir) == "" {
		routesDir = "."
	}
	keyPath := filepath.Join(routesDir, ".ai_hub.key")
	if raw, err := os.ReadFile(keyPath); err == nil {
		decoded, errDec := base64.StdEncoding.DecodeString(strings.TrimSpace(string(raw)))
		if errDec == nil && len(decoded) == 32 {
			return decoded, nil
		}
	}
	if err := os.MkdirAll(routesDir, 0o755); err != nil {
		return nil, err
	}
	key := make([]byte, 32)
	if _, err := io.ReadFull(rand.Reader, key); err != nil {
		return nil, err
	}
	encoded := base64.StdEncoding.EncodeToString(key) + "\n"
	if err := os.WriteFile(keyPath, []byte(encoded), 0o600); err != nil {
		return nil, err
	}
	return key, nil
}

func aesGCMEncrypt(key, plaintext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, plaintext, nil), nil
}

func aesGCMDecrypt(key, ciphertext []byte) ([]byte, error) {
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	ns := gcm.NonceSize()
	if len(ciphertext) < ns {
		return nil, errors.New("ciphertext too short")
	}
	return gcm.Open(nil, ciphertext[:ns], ciphertext[ns:], nil)
}
