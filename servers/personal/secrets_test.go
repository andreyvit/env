package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSecretRoundTripAndTamper(t *testing.T) {
	keys := Keyring{"default": {1, 2, 3}}
	first, err := encryptSecret(keys, "default", "test secret")
	if err != nil {
		t.Fatal(err)
	}
	second, err := encryptSecret(keys, "default", "test secret")
	if err != nil {
		t.Fatal(err)
	}
	if first == second {
		t.Fatal("encryption reused nonce")
	}
	plain, err := decryptSecret(keys, first)
	if err != nil || plain != "test secret" {
		t.Fatal("round trip failed")
	}
	_, encoded, _ := strings.Cut(first, ":")
	sealed, _ := base64.StdEncoding.DecodeString(encoded)
	sealed[len(sealed)-1] ^= 1
	for _, invalid := range []string{"plaintext", "missing:" + encoded, "default:bad base64", "default:" + base64.StdEncoding.EncodeToString(sealed)} {
		if _, err := decryptSecret(keys, invalid); err == nil {
			t.Fatal("invalid or tampered secret accepted")
		}
	}
	if _, err := decryptSecret(Keyring{"default": {4}}, first); err == nil {
		t.Fatal("wrong key accepted")
	}
}

func TestKeyringValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "keyring")
	key := strings.Repeat("ab", 32)
	for _, tc := range []struct {
		contents string
		valid    bool
	}{
		{"# comment\ndefault=" + key + "\n", true},
		{"default=bad\n", false},
		{"default=" + key + "\ndefault=" + key, false},
		{"bad:name=" + key, false},
		{"", false},
	} {
		if err := os.WriteFile(path, []byte(tc.contents), 0600); err != nil {
			t.Fatal(err)
		}
		keys, err := loadKeyring(path)
		if (err == nil) != tc.valid {
			t.Fatalf("unexpected keyring validation result: %v", err)
		}
		if tc.valid && keys["default"][0] != 0xab {
			t.Fatal("key decoded incorrectly")
		}
	}
}
