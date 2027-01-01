package session

import (
	"bytes"
	"context"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/codes"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

func guid(b byte) []byte { return bytes.Repeat([]byte{b}, 16) }

func liveEv(name string, p map[byte]any) protocol.Message {
	for c := uint16(0); c < 1000; c++ {
		if codes.EventName(c) == name {
			return protocol.Message{Time: time.Unix(1_700_000_000, 0), Kind: protocol.Event, Code: c, Params: p}
		}
	}
	panic("unknown event " + name)
}

// feed returns a subscribe function that hands msgs to the phase at once.
func feed(msgs ...protocol.Message) func(func(protocol.Message)) error {
	return func(handle func(protocol.Message)) error {
		for _, m := range msgs {
			handle(m)
		}
		return nil
	}
}

// islandChest is a guild chest and a personal bank opened together, then one
// tab of each.
func islandChest() []protocol.Message {
	return []protocol.Message{
		liveEv("evGuildVaultInfo", map[byte]any{0: int64(1), 1: "guild@owner@@ISLAND@x", 2: append(guid(1), guid(2)...), 3: []string{"A", "B"}}),
		liveEv("evBankVaultInfo", map[byte]any{0: int64(1), 1: "owner@@ISLAND@x", 2: guid(7), 3: []string{"@BUILDINGS_T1_BANK"}}),
		liveEv("evAttachItemContainer", map[byte]any{0: int64(1), 2: guid(7), 3: []byte{0, 0}}),
		liveEv("evAttachItemContainer", map[byte]any{0: int64(1), 2: guid(2), 3: []byte{0, 0}}),
	}
}

func TestChestLiveSendsGuildHeaderAndTabButNotPersonalBank(t *testing.T) {
	srv, client := newFakeServer(t)
	r, _ := newRunner(t, client)
	r.LiveBeatEvery = time.Hour
	r.LiveIdle = 300 * time.Millisecond

	reason, err := r.chestLive(context.Background(), "c1", feed(islandChest()...), nil)
	if err != nil || reason != StoppedByIdle {
		t.Fatalf("chest live = %s, %v", reason, err)
	}
	if len(srv.lives) != 2 {
		t.Fatalf("lives = %+v", srv.lives)
	}
	vault, tab := srv.lives[0], srv.lives[1]
	tabs, _ := vault["tabs"].([]any)
	if vault["kind"] != "vault" || vault["location"] != "guild@owner@@ISLAND@x" || len(tabs) != 2 {
		t.Fatalf("vault = %+v", vault)
	}
	if first, _ := tabs[0].(map[string]any); first["name"] != "A" || len(first["game_tab_id"].(string)) != 36 {
		t.Fatalf("vault tab = %+v", tabs[0])
	}
	if tab["kind"] != "tab" || tab["tab_name"] != "B" || tab["location"] != "guild@owner@@ISLAND@x" {
		t.Fatalf("tab = %+v", tab)
	}
	if _, ok := tab["items"].([]any); !ok {
		t.Fatalf("tab without items list: %+v", tab)
	}
}

func TestChestLiveEndsWhenIdleAndKeepsBeating(t *testing.T) {
	srv, client := newFakeServer(t)
	r, _ := newRunner(t, client)
	r.LiveBeatEvery = 10 * time.Millisecond
	r.LiveIdle = 100 * time.Millisecond

	start := time.Now()
	reason, err := r.chestLive(context.Background(), "c1", feed(), nil)
	if err != nil || reason != StoppedByIdle {
		t.Fatalf("chest live = %s, %v", reason, err)
	}
	if time.Since(start) < r.LiveIdle {
		t.Fatal("ended before the idle time")
	}
	if srv.beats == 0 || srv.beatBodies[0] != "{}" {
		t.Fatalf("beats=%d bodies=%v", srv.beats, srv.beatBodies)
	}
	if len(srv.lives) != 0 {
		t.Fatalf("lives = %+v", srv.lives)
	}
}

func TestChestLiveStopsOnAppStopAndOnTray(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.stopOnBeat = true
	r, _ := newRunner(t, client)
	r.LiveBeatEvery = 10 * time.Millisecond
	if reason, _ := r.chestLive(context.Background(), "c1", feed(), nil); reason != StoppedByApp {
		t.Fatalf("app stop = %s", reason)
	}

	srv.stopOnBeat = false
	r.LiveBeatEvery = time.Hour
	stop := make(chan struct{})
	close(stop)
	if reason, _ := r.chestLive(context.Background(), "c1", feed(), stop); reason != StoppedByUser {
		t.Fatalf("tray stop = %s", reason)
	}
}

// A new reading started while the chest phase waits for "Concluir" takes the PC at once (it used to give up after
// 20 s with "another reading is running").
func TestChestLiveYieldsWhenALaterStartAsks(t *testing.T) {
	_, client := newFakeServer(t)
	r, _ := newRunner(t, client)
	r.LiveBeatEvery = time.Hour
	r.LiveIdle = time.Hour
	check := make(chan struct{}, 1)
	check <- struct{}{}
	r.CheckNow = check
	done := make(chan StopReason, 1)
	go func() {
		reason, _ := r.chestLive(context.Background(), "c1", feed(), nil)
		done <- reason
	}()
	select {
	case reason := <-done:
		if reason != StoppedByYield {
			t.Fatalf("reason = %s", reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the chest phase kept the PC")
	}
}

func TestChestLiveRetriesOnceAndGoesOn(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.failLives = 2 // the header fails twice and is dropped; the tab goes through
	r, _ := newRunner(t, client)
	r.LiveBeatEvery = time.Hour
	r.LiveIdle = 300 * time.Millisecond

	reason, err := r.chestLive(context.Background(), "c1", feed(islandChest()...), nil)
	if err != nil || reason != StoppedByIdle {
		t.Fatalf("chest live = %s, %v", reason, err)
	}
	if len(srv.lives) != 1 || srv.lives[0]["kind"] != "tab" {
		t.Fatalf("lives = %+v", srv.lives)
	}
}

// What was read leaves the PC only in the import, after the stop (GMKeep ADR 0293).
func TestHeartbeatCarriesNothingRead(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.stopOnBeat = true
	r, _ := newRunner(t, client)
	for id, mode := range map[string]string{"z1": api.ModeZvZ, "c1": api.ModeChests} {
		if _, err := r.Record(context.Background(), &store.Meta{ID: id, Modes: []string{mode}}, fakeCapture(2), nil); err != nil {
			t.Fatal(err)
		}
	}
	if len(srv.beatBodies) != 2 || srv.beatBodies[0] != "{}" || srv.beatBodies[1] != "{}" {
		t.Fatalf("heartbeat bodies = %q", srv.beatBodies)
	}
}

// paceAPI answers next_in and stops at the third beat.
type paceAPI struct {
	API
	beats int
}

func (a *paceAPI) Heartbeat(context.Context, string) (*api.HeartbeatResponse, error) {
	a.beats++
	return &api.HeartbeatResponse{Stop: a.beats == 3, NextIn: 1}, nil
}

func TestRecordFollowsThePaceOfTheApp(t *testing.T) {
	a := &paceAPI{}
	r, _ := newRunner(t, a)
	r.HeartbeatEvery = time.Hour
	r.FirstBeat = 5 * time.Millisecond
	// next_in is in seconds: a negative jitter brings the test down to milliseconds.
	r.Jitter = func() time.Duration { return -time.Second + 5*time.Millisecond }
	reason, err := r.Record(context.Background(), &store.Meta{ID: "p1", Modes: []string{api.ModeZvZ}}, fakeCapture(1), nil)
	if err != nil || reason != StoppedByApp || a.beats != 3 {
		t.Fatalf("record = %s, %v, beats=%d", reason, err, a.beats)
	}
}

func TestFinishReturnsTheNextSession(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.next = &api.Next{SessionID: "c2", Phase: api.PhaseChestLive}
	r, _ := newRunner(t, client)
	if _, err := r.Sessions.Create(&store.Meta{ID: "z1", Modes: []string{api.ModeZvZ}, StoppedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	next, err := r.Finish(context.Background(), "z1")
	if err != nil || next == nil || next.SessionID != "c2" || next.Phase != api.PhaseChestLive {
		t.Fatalf("finish = %+v, %v", next, err)
	}
}
