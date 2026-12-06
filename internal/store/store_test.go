package store

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
)

// xorProtector stands in for DPAPI in tests that run on any OS.
type xorProtector struct{}

func (xorProtector) Protect(p []byte) ([]byte, error) { return xor(p), nil }
func (xorProtector) Unprotect(b []byte) ([]byte, error) {
	return xor(b), nil
}
func xor(b []byte) []byte {
	out := make([]byte, len(b))
	for i := range b {
		out[i] = b[i] ^ 0x5a
	}
	return out
}

func TestTokenSavedAndRead(t *testing.T) {
	dir := t.TempDir()
	s := &TokenStore{Path: filepath.Join(dir, "GMKeep", "device.token"), Protector: xorProtector{}}
	if _, err := s.Load(); !errors.Is(err, ErrNoToken) {
		t.Fatalf("load before save: %v", err)
	}
	if err := s.Save("tok-123"); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(s.Path)
	if bytes.Contains(raw, []byte("tok-123")) {
		t.Fatal("token stored in clear text")
	}
	got, err := s.Load()
	if err != nil || got != "tok-123" {
		t.Fatalf("load = %q, %v", got, err)
	}
	if err := s.Delete(); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); !errors.Is(err, ErrNoToken) {
		t.Fatalf("load after delete: %v", err)
	}
	if err := s.Save(" "); err == nil {
		t.Fatal("empty token accepted")
	}
}

func TestValidSessionIDRejectsPaths(t *testing.T) {
	for _, id := range []string{"", "..", "../x", `a\b`, "a/b", "a b", "-x"} {
		if ValidSessionID(id) {
			t.Errorf("%q accepted", id)
		}
	}
	for _, id := range []string{"0f8c1d2e-3b4a-4c5d-8e9f-0a1b2c3d4e5f", "abc_1"} {
		if !ValidSessionID(id) {
			t.Errorf("%q rejected", id)
		}
	}
}

func TestSessionsPendingAndCleanup(t *testing.T) {
	s := NewSessions(t.TempDir())
	t0 := time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)
	sent := &Meta{ID: "old", StartedAt: t0, SentAt: t0.Add(time.Hour)}
	recent := &Meta{ID: "recent", StartedAt: t0.Add(24 * time.Hour), SentAt: t0.Add(5 * 24 * time.Hour)}
	pending := &Meta{ID: "pending", StartedAt: t0.Add(-time.Hour)}
	for _, m := range []*Meta{sent, recent, pending} {
		if _, err := s.Create(m); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(s.RawPath(m.ID), []byte("raw"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Create keeps an existing session as is.
	again, err := s.Create(&Meta{ID: "old", StartedAt: t0.Add(99 * time.Hour)})
	if err != nil || !again.StartedAt.Equal(t0) {
		t.Fatalf("create again = %+v, %v", again, err)
	}

	p, err := s.Pending()
	if err != nil || len(p) != 1 || p[0].ID != "pending" {
		t.Fatalf("pending = %v, %v", p, err)
	}

	removed, err := s.Cleanup(t0.Add(8 * 24 * time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if len(removed) != 1 || removed[0] != "old" {
		t.Fatalf("removed = %v", removed)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "old")); !os.IsNotExist(err) {
		t.Fatal("old session folder still there")
	}
	for _, id := range []string{"recent", "pending"} {
		if _, err := os.Stat(s.RawPath(id)); err != nil {
			t.Fatalf("%s raw removed: %v", id, err)
		}
	}
}

func TestBatchRoundTrip(t *testing.T) {
	s := NewSessions(t.TempDir())
	if _, err := s.Create(&Meta{ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	b := api.NewBatch("s1", "1.0.0", []string{api.ModeChests}, time.Now(), time.Now())
	if err := b.Seal(); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveBatch(b); err != nil {
		t.Fatal(err)
	}
	got, err := s.LoadBatch("s1")
	if err != nil || got.ImportHash != b.ImportHash {
		t.Fatalf("load batch = %+v, %v", got, err)
	}
	// Re-sealing the loaded batch gives the same hash: a resend is the same import.
	if err := got.Seal(); err != nil || got.ImportHash != b.ImportHash {
		t.Fatalf("hash changed after reload: %s vs %s", got.ImportHash, b.ImportHash)
	}
}
