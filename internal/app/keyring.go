package app

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"

	"github.com/zalando/go-keyring"
)

// SaveAPIKey stores API key in OS keyring first, and falls back to encrypted local storage.
func SaveAPIKey(key string) error {
	if key == "" {
		return errors.New("API 키가 비어 있습니다")
	}
	if err := keyring.Set(keyringServiceName, keyringOpenAIAPIKeyField, key); err == nil {
		return nil
	}
	if err := saveFallbackEncrypted(key); err != nil {
		return fmt.Errorf("API 키 저장 실패: %w", err)
	}
	return nil
}

// LoadAPIKey loads API key from OS keyring first, then fallback encrypted storage.
func LoadAPIKey() (string, error) {
	v, err := keyring.Get(keyringServiceName, keyringOpenAIAPIKeyField)
	if err == nil && v != "" {
		return v, nil
	}
	fallback, ferr := loadFallbackEncrypted()
	if ferr == nil && fallback != "" {
		return fallback, nil
	}
	// Both methods failed — return empty so user can re-enter in settings.
	return "", nil
}

func saveFallbackEncrypted(plain string) error {
	p, err := fallbackSecretPath()
	if err != nil {
		return err
	}
	key := deriveFallbackKey()
	block, err := aes.NewCipher(key)
	if err != nil {
		return err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return err
	}
	cipherText := gcm.Seal(nil, nonce, []byte(plain), nil)
	blob := append(nonce, cipherText...)
	return os.WriteFile(p, blob, 0o600)
}

func loadFallbackEncrypted() (string, error) {
	p, err := fallbackSecretPath()
	if err != nil {
		return "", err
	}
	blob, err := os.ReadFile(p)
	if err != nil {
		return "", err
	}
	key := deriveFallbackKey()
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(blob) < gcm.NonceSize() {
		return "", errors.New("저장된 키 데이터가 손상되었습니다")
	}
	nonce := blob[:gcm.NonceSize()]
	cipherText := blob[gcm.NonceSize():]
	plain, err := gcm.Open(nil, nonce, cipherText, nil)
	if err != nil {
		// Decryption failed — likely different machine. Return empty gracefully.
		return "", nil
	}
	return string(plain), nil
}

// deriveFallbackKey uses a fixed salt and the current username only,
// so the key survives hostname changes and machine migrations.
func deriveFallbackKey() []byte {
	u, _ := user.Current()
	source := "ytstt-fallback-key-v2"
	if u != nil {
		source += "|" + u.Username
	}
	sum := sha256.Sum256([]byte(source))
	return sum[:]
}

