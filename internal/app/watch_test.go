package app

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

type fakeRoster struct {
	mu   sync.Mutex
	sent []api.Roster
}

func (f *fakeRoster) SendRoster(_ context.Context, r api.Roster) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, r)
	return nil
}

func (f *fakeRoster) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.sent)
}

func TestParseWatchLink(t *testing.T) {
	l, err := ParseLink("gmkeep://watch")
	if err != nil || l.Action != "watch" {
		t.Fatalf("got %+v, %v", l, err)
	}
}

// The watch sends the list once when it changes, nothing while it does not,
// and again after watchKeep while the game sends traffic.
func TestWatchLoopSendsOnChangeAndKeepAlive(t *testing.T) {
	oldGap, oldKeep := watchGap, watchKeep
	t.Cleanup(func() { watchGap, watchKeep = oldGap, oldKeep })
	watchGap, watchKeep = 5*time.Millisecond, time.Minute
	var clockMu sync.Mutex
	clock := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	now := func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return clock }
	advance := func(d time.Duration) { clockMu.Lock(); clock = clock.Add(d); clockMu.Unlock() }

	var handle func(protocol.Message)
	subscribe := func(h func(protocol.Message)) error { handle = h; return nil }
	sender := &fakeRoster{}
	stop := make(chan struct{})
	done := make(chan error, 1)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var relogs atomic.Int32
	go func() {
		done <- watchLoop(context.Background(), log, subscribe, sender, stop, now, func() { relogs.Add(1) })
	}()

	for handle == nil {
		time.Sleep(time.Millisecond)
	}
	login := protocol.Message{Kind: protocol.Event, Code: 103, Params: map[byte]any{2: []string{"Ana", "Bia"}, 3: []bool{true, false}}}
	handle(login)
	time.Sleep(40 * time.Millisecond)
	if n := sender.count(); n != 1 {
		t.Fatalf("after the login list: %d sends, want 1", n)
	}
	// No change: nothing more, then a keep-alive once watchKeep passed with traffic.
	advance(30 * time.Second)
	handle(protocol.Message{Kind: protocol.Event, Code: 1})
	time.Sleep(30 * time.Millisecond)
	if n := sender.count(); n != 1 {
		t.Fatalf("without a change: %d sends, want 1", n)
	}
	advance(31 * time.Second)
	handle(protocol.Message{Kind: protocol.Event, Code: 1})
	time.Sleep(30 * time.Millisecond)
	if n := sender.count(); n != 2 {
		t.Fatalf("after the keep-alive: %d sends, want 2", n)
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if r := sender.sent[0]; !r.Complete || len(r.Online) != 1 || r.Online[0] != "Ana" {
		t.Fatalf("sent %+v", r)
	}
	if n := relogs.Load(); n != 0 {
		t.Fatalf("asked to relog %d times after the login list", n)
	}
}

// With the game already logged in (traffic, no login list), the watch asks
// once to relog, after watchRelogAfter.
func TestWatchLoopAsksToRelogOnce(t *testing.T) {
	oldGap := watchGap
	t.Cleanup(func() { watchGap = oldGap })
	watchGap = 5 * time.Millisecond
	var clockMu sync.Mutex
	clock := time.Date(2026, 12, 9, 22, 0, 0, 0, time.UTC)
	now := func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return clock }
	advance := func(d time.Duration) { clockMu.Lock(); clock = clock.Add(d); clockMu.Unlock() }

	var handle func(protocol.Message)
	subscribe := func(h func(protocol.Message)) error { handle = h; return nil }
	stop := make(chan struct{})
	done := make(chan error, 1)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	var relogs atomic.Int32
	go func() {
		done <- watchLoop(context.Background(), log, subscribe, &fakeRoster{}, stop, now, func() { relogs.Add(1) })
	}()
	for handle == nil {
		time.Sleep(time.Millisecond)
	}
	handle(protocol.Message{Kind: protocol.Event, Code: 1})
	time.Sleep(30 * time.Millisecond)
	if n := relogs.Load(); n != 0 {
		t.Fatalf("asked to relog %d times right away", n)
	}
	advance(watchRelogAfter)
	time.Sleep(30 * time.Millisecond)
	advance(time.Minute)
	time.Sleep(30 * time.Millisecond)
	if n := relogs.Load(); n != 1 {
		t.Fatalf("asked to relog %d times, want 1", n)
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestNewerInstalledRestartsTheWatchOnlyForANewerCopy(t *testing.T) {
	dir := t.TempDir()
	if _, ok := newerInstalled(dir, "0.10.0"); ok {
		t.Fatal("no version file: nothing to restart on")
	}
	if err := os.WriteFile(filepath.Join(dir, versionFile), []byte("0.10.0\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, ok := newerInstalled(dir, "0.10.0"); ok {
		t.Fatal("same version: no restart")
	}
	if v, ok := newerInstalled(dir, "0.9.3"); !ok || v != "0.10.0" {
		t.Fatalf("older running copy: got %q %v", v, ok)
	}
}
