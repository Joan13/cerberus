package crypto

import (
	"strings"
	"testing"
)

func TestCrypto_EncryptDecrypt(t *testing.T) {
	SetMasterKey([]byte("test-master-key-1234567890123456"))

	plaintext := "SuperSecretPassword123!"
	encrypted, err := Encrypt(plaintext)
	if err != nil {
		t.Fatalf("Encrypt failed: %v", err)
	}

	if !strings.HasPrefix(encrypted, EncryptedPrefix) {
		t.Errorf("expected encrypted string to have prefix %s, got %s", EncryptedPrefix, encrypted)
	}

	if encrypted == plaintext {
		t.Error("encrypted string should not match plaintext")
	}

	decrypted, err := Decrypt(encrypted)
	if err != nil {
		t.Fatalf("Decrypt failed: %v", err)
	}

	if decrypted != plaintext {
		t.Errorf("expected decrypted %s, got %s", plaintext, decrypted)
	}
}

func TestCrypto_Idempotent(t *testing.T) {
	SetMasterKey([]byte("test-master-key-1234567890123456"))

	plaintext := "AlreadyEncryptedPassword"
	enc1, err := Encrypt(plaintext)
	if err != nil {
		t.Fatalf("first Encrypt failed: %v", err)
	}

	enc2, err := Encrypt(enc1)
	if err != nil {
		t.Fatalf("second Encrypt failed: %v", err)
	}

	if enc1 != enc2 {
		t.Errorf("re-encrypting an encrypted string should be a no-op, got %s != %s", enc1, enc2)
	}
}

func TestCrypto_PlaintextFallback(t *testing.T) {
	// If a string is not encrypted (e.g. legacy plain config), Decrypt returns it as-is
	plain := "plain-unencrypted-secret"
	res, err := Decrypt(plain)
	if err != nil {
		t.Fatalf("Decrypt on plain string failed: %v", err)
	}
	if res != plain {
		t.Errorf("expected %s, got %s", plain, res)
	}
}
