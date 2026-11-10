package main

import (
	"bufio"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/nacl/secretbox"
)

type Keyring map[string][32]byte

func loadKeyring(path string) (Keyring, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open keyring: %w", err)
	}
	defer f.Close()
	keys := make(Keyring)
	scanner := bufio.NewScanner(f)
	for lineNo := 1; scanner.Scan(); lineNo++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, encoded, ok := strings.Cut(line, "=")
		name = strings.TrimSpace(name)
		if !ok || name == "" || strings.ContainsAny(name, ": \t\r\n") {
			return nil, fmt.Errorf("invalid keyring entry on line %d", lineNo)
		}
		if _, exists := keys[name]; exists {
			return nil, fmt.Errorf("duplicate keyring entry on line %d", lineNo)
		}
		decoded, err := hex.DecodeString(strings.TrimSpace(encoded))
		if err != nil || len(decoded) != 32 {
			return nil, fmt.Errorf("keyring entry on line %d must contain a 32-byte hex key", lineNo)
		}
		keys[name] = [32]byte(decoded)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read keyring: %w", err)
	}
	if len(keys) == 0 {
		return nil, fmt.Errorf("keyring is empty")
	}
	return keys, nil
}

// encryptSecret stores the random 24-byte nonce before the authenticated ciphertext.
func encryptSecret(keys Keyring, keyName, plaintext string) (string, error) {
	key, ok := keys[keyName]
	if !ok {
		return "", fmt.Errorf("encryption key %q not found", keyName)
	}
	var nonce [24]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return "", fmt.Errorf("generate encryption nonce: %w", err)
	}
	sealed := secretbox.Seal(nonce[:], []byte(plaintext), &nonce, &key)
	return keyName + ":" + base64.StdEncoding.EncodeToString(sealed), nil
}

func decryptSecret(keys Keyring, encrypted string) (string, error) {
	name, encoded, ok := strings.Cut(encrypted, ":")
	if !ok {
		return "", fmt.Errorf("secret must use keyname:base64 format")
	}
	key, ok := keys[name]
	if !ok {
		return "", fmt.Errorf("secret decryption key not found")
	}
	sealed, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(sealed) < 24+secretbox.Overhead {
		return "", fmt.Errorf("invalid encrypted secret")
	}
	var nonce [24]byte
	copy(nonce[:], sealed[:24])
	plaintext, ok := secretbox.Open(nil, sealed[24:], &nonce, &key)
	if !ok {
		return "", fmt.Errorf("secret authentication failed")
	}
	return string(plaintext), nil
}
