package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
)

const (
	// EncryptedPrefix identifies fields that are already encrypted at rest.
	EncryptedPrefix = "enc:v1:"
	defaultEnvKey   = "CERBERUS_SECRET_KEY"
)

var (
	ErrDecryptionFailed = errors.New("decryption failed: invalid ciphertext or secret key")
	ErrEmptyKey         = errors.New("encryption key cannot be empty")

	keyMu      sync.RWMutex
	currentKey []byte
)

// SetMasterKey overrides or sets the 32-byte encryption master key.
func SetMasterKey(key []byte) {
	keyMu.Lock()
	defer keyMu.Unlock()
	hash := sha256.Sum256(key)
	currentKey = hash[:]
}

// GetMasterKey returns the active master key, deriving it from CERBERUS_SECRET_KEY
// or a persistent fallback if not explicitly set.
func GetMasterKey() []byte {
	keyMu.RLock()
	if len(currentKey) == 32 {
		defer keyMu.RUnlock()
		return currentKey
	}
	keyMu.RUnlock()

	keyMu.Lock()
	defer keyMu.Unlock()
	if len(currentKey) == 32 {
		return currentKey
	}

	rawKey := os.Getenv(defaultEnvKey)
	if rawKey == "" {
		// Use stable default seed if env is unset
		rawKey = "cerberus-default-secure-vault-master-key-2026"
	}

	hash := sha256.Sum256([]byte(rawKey))
	currentKey = hash[:]
	return currentKey
}

// Encrypt encrypts plaintext using AES-256-GCM and returns an enc:v1: prefixed string.
// If plaintext is empty or already encrypted, it is returned as-is.
func Encrypt(plaintext string) (string, error) {
	if plaintext == "" {
		return "", nil
	}
	if strings.HasPrefix(plaintext, EncryptedPrefix) {
		return plaintext, nil
	}

	key := GetMasterKey()
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", fmt.Errorf("failed to create cipher block: %w", err)
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", fmt.Errorf("failed to create GCM: %w", err)
	}

	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("failed to generate nonce: %w", err)
	}

	ciphertext := gcm.Seal(nonce, nonce, []byte(plaintext), nil)
	encoded := base64.RawURLEncoding.EncodeToString(ciphertext)
	return EncryptedPrefix + encoded, nil
}

// Decrypt decrypts an enc:v1: prefixed ciphertext using AES-256-GCM.
// If the string does not have the prefix, it is assumed unencrypted and returned directly.
func Decrypt(ciphertext string) (string, error) {
	if ciphertext == "" {
		return "", nil
	}
	if !strings.HasPrefix(ciphertext, EncryptedPrefix) {
		return ciphertext, nil
	}

	raw := strings.TrimPrefix(ciphertext, EncryptedPrefix)
	data, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil {
		return "", ErrDecryptionFailed
	}

	key := GetMasterKey()
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}

	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}

	nonceSize := gcm.NonceSize()
	if len(data) < nonceSize {
		return "", ErrDecryptionFailed
	}

	nonce, encrypted := data[:nonceSize], data[nonceSize:]
	plaintext, err := gcm.Open(nil, nonce, encrypted, nil)
	if err != nil {
		return "", ErrDecryptionFailed
	}

	return string(plaintext), nil
}

// IsEncrypted returns true if value has the encrypted prefix.
func IsEncrypted(val string) bool {
	return strings.HasPrefix(val, EncryptedPrefix)
}
