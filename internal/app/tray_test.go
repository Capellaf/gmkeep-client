package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
)

func testApp(t *testing.T, version string) *App {
	t.Helper()
	return &App{opts: Options{Version: version}, dir: t.TempDir(), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestAnnounceUpdateOncePerVersion(t *testing.T) {
	a := testApp(t, "0.7.0")
	if a.announceUpdate() {
		t.Fatal("announced on the first tray start")
	}
	if a.announceUpdate() {
		t.Fatal("announced the same version twice")
	}
	a.opts.Version = "0.7.1"
	if !a.announceUpdate() {
		t.Fatal("did not announce the new version")
	}
}

func TestSelfUpdateSkipsDevBuilds(t *testing.T) {
	old := latestRelease
	latestRelease = "http://127.0.0.1:1/never-called"
	defer func() { latestRelease = old }()
	started, err := testApp(t, "dev").selfUpdate(context.Background(), "")
	if started || err != nil {
		t.Fatalf("dev build: started=%v err=%v", started, err)
	}
}
