package store

import (
	"path/filepath"
	"testing"
)

func TestDPAPITokenRoundTrip(t *testing.T) {
	s := NewTokenStore(t.TempDir())
	if err := s.Save("real-dpapi-token"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil || got != "real-dpapi-token" {
		t.Fatalf("load = %q, %v", got, err)
	}
	if filepath.Base(s.Path) != "device.token" {
		t.Fatalf("path = %s", s.Path)
	}
}
