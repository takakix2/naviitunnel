package main

// The keys this program signs with: a machine's, and that of a computer that has logged in.

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func machineID(key ed25519.PrivateKey) string {
	return idOf(key.Public().(ed25519.PublicKey))
}

func idOf(pub ed25519.PublicKey) string {
	sum := sha256.Sum256(pub)
	return hex.EncodeToString(sum[:])
}

func keyPath() (string, error) {
	dir, err := stateDir()
	return filepath.Join(dir, "machine.key"), err
}

func loadKey() (ed25519.PrivateKey, error) {
	path, err := keyPath()
	if err != nil {
		return nil, err
	}
	key, err := readKey(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, fmt.Errorf("%w: this machine has no key yet: run  nlink setup --machine <relay-url>", errNeedsAPerson)
	}
	return key, err
}

func readKey(path string) (ed25519.PrivateKey, error) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	// A damaged key is an error, never a reason to make a new one: a new key is a new id, unknown to the relay.
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("%w: %s is damaged", errNeedsAPerson, path)
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: %s is damaged: %v", errNeedsAPerson, path, err)
	}
	key, ok := k.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("%w: %s is not an Ed25519 key", errNeedsAPerson, path)
	}
	return key, nil
}

// ensureKey returns the machine's key, making it the first time.
func ensureKey() (ed25519.PrivateKey, error) {
	path, err := keyPath()
	if err != nil {
		return nil, err
	}
	return ensureKeyAt(path)
}

func ensureKeyAt(path string) (ed25519.PrivateKey, error) {
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return readKey(path)
	}
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	der, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		return nil, err
	}
	return key, writePrivate(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}))
}

func pcKeyPath() (string, error) {
	dir, err := stateDir()
	return filepath.Join(dir, "pc.key"), err
}

// ensurePCKey returns the key this computer signs with, making it the first time.
func ensurePCKey() (ed25519.PrivateKey, error) {
	path, err := pcKeyPath()
	if err != nil {
		return nil, err
	}
	return ensureKeyAt(path)
}
