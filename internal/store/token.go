// Package store keeps the client's local state under %LOCALAPPDATA%\GMKeep:
// the device token (protected with the user's DPAPI) and the session folders.
package store

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
)

// ErrNoToken means this PC was not paired yet (or the token was removed).
var ErrNoToken = errors.New("no device token")

// Protector encrypts data so only the current Windows user can read it.
type Protector interface {
	Protect(plain []byte) ([]byte, error)
	Unprotect(blob []byte) ([]byte, error)
}

// TokenStore saves the device token in one file, encrypted by Protector.
type TokenStore struct {
	Path      string
	Protector Protector
}

// NewTokenStore returns the token store in dir, protected with DPAPI.
func NewTokenStore(dir string) *TokenStore {
	return &TokenStore{Path: filepath.Join(dir, "device.token"), Protector: DPAPI{}}
}

// Save encrypts and writes the token.
func (s *TokenStore) Save(token string) error {
	if strings.TrimSpace(token) == "" {
		return errors.New("empty token")
	}
	blob, err := s.Protector.Protect([]byte(token))
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.Path), 0o700); err != nil {
		return err
	}
	tmp := s.Path + ".tmp"
	if err := os.WriteFile(tmp, blob, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.Path)
}

// Load reads and decrypts the token. It returns ErrNoToken when there is none.
func (s *TokenStore) Load() (string, error) {
	blob, err := os.ReadFile(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return "", ErrNoToken
	}
	if err != nil {
		return "", err
	}
	plain, err := s.Protector.Unprotect(blob)
	if err != nil {
		return "", err
	}
	if len(plain) == 0 {
		return "", ErrNoToken
	}
	return string(plain), nil
}

// Delete removes the token, for example after the app revoked this PC.
func (s *TokenStore) Delete() error {
	err := os.Remove(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
