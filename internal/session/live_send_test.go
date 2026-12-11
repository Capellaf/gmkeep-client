package session

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

func lootAt(hash string) api.LootEvent {
	return api.LootEvent{EventHash: hash, TS: time.Unix(100, 0), LooterName: "Ana", ItemID: "T6_BAG", Qty: 1}
}

func meterOf(damage int64) *api.Meter {
	return &api.Meter{Players: []api.MeterPlayer{{Name: "Ana", Damage: damage}}}
}

func TestLiveSenderSendsOnlyWhatIsNew(t *testing.T) {
	l := &liveSender{}
	b := &api.Batch{Loot: []api.LootEvent{lootAt("a")}, Meter: meterOf(10)}
	d := l.next(b)
	if d == nil || d.Seq != 1 || len(d.Loot) != 1 || d.Meter == nil {
		t.Fatalf("first delta = %+v", d)
	}
	l.ack()
	// Nothing new: no delta at all.
	if d := l.next(b); d != nil {
		t.Fatalf("delta without news = %+v", d)
	}
	// A new loot and the same meter: only the loot, a new seq.
	b.Loot = append(b.Loot, lootAt("b"))
	d = l.next(b)
	if d == nil || d.Seq != 2 || len(d.Loot) != 1 || d.Loot[0].EventHash != "b" || d.Meter != nil {
		t.Fatalf("second delta = %+v", d)
	}
	l.ack()
	// The meter changed: it goes whole (a snapshot), with the deaths.
	b.Meter = meterOf(30)
	b.Deaths = []api.Death{{TS: time.Unix(101, 0), VictimName: "Bia"}}
	d = l.next(b)
	if d == nil || d.Meter == nil || d.Meter.Players[0].Damage != 30 || len(d.Deaths) != 1 || len(d.Loot) != 0 {
		t.Fatalf("third delta = %+v", d)
	}
}

func TestLiveSenderResendsWhatWasNotAcknowledged(t *testing.T) {
	l := &liveSender{}
	b := &api.Batch{Loot: []api.LootEvent{lootAt("a")}}
	first := l.next(b)
	// The send failed (no ack): the next one carries it again with what is new, under a new seq.
	b.Loot = append(b.Loot, lootAt("b"))
	again := l.next(b)
	if first.Seq != 1 || again == nil || again.Seq != 2 || len(again.Loot) != 2 {
		t.Fatalf("resend = %+v", again)
	}
}

// New effect hits go with the players; the next delta starts after the last
// acknowledged one (ADR 0154 §8).
func TestLiveSenderSendsEffectHitsOnce(t *testing.T) {
	l := &liveSender{}
	effects := &api.MeterEffects{Names: []api.EffectName{{Name: "Ana"}}, At: []int64{1}, Caster: []int{0}, Target: []int{0}, Spell: []int64{7}}
	b := &api.Batch{Meter: &api.Meter{Players: meterOf(10).Players, Effects: effects}, EffectsUpTo: 3}
	d := l.next(b)
	if d == nil || d.Meter == nil || d.Meter.Effects != effects {
		t.Fatalf("first delta = %+v", d)
	}
	if l.effects != 0 {
		t.Fatalf("counted before the ack: %d", l.effects)
	}
	l.ack()
	if l.effects != 3 {
		t.Fatalf("effects sent = %d, want 3", l.effects)
	}
	// Same players, new effects: the meter goes again with them.
	b.EffectsUpTo = 5
	if d := l.next(b); d == nil || d.Meter == nil || d.Meter.Effects == nil {
		t.Fatalf("second delta = %+v", d)
	}
	// No ack (the send failed): the next one starts at 3 again.
	b.Meter.Effects, b.EffectsUpTo = nil, 3
	if d := l.next(b); d != nil {
		t.Fatalf("delta without news = %+v", d)
	}
	if l.effects != 3 {
		t.Fatalf("effects sent = %d after a failed send", l.effects)
	}
}

func TestLiveSenderSplitsABigBacklog(t *testing.T) {
	l := &liveSender{}
	b := &api.Batch{}
	for i := 0; i < liveMaxRows+20; i++ {
		b.Loot = append(b.Loot, lootAt(string(rune('a'+i%26))+time.Duration(i).String()))
	}
	if d := l.next(b); len(d.Loot) != liveMaxRows {
		t.Fatalf("first part = %d", len(d.Loot))
	}
	l.ack()
	if d := l.next(b); len(d.Loot) != 20 {
		t.Fatalf("rest = %d", len(d.Loot))
	}
}

// liveAPI answers the heartbeats like the app: live from the first one on when live is set, never when not.
type liveAPI struct {
	mu     sync.Mutex
	live   bool
	nextIn int
	refuse bool
	stopAt int
	deltas []*api.LiveDelta
	beats  []time.Time
}

func (a *liveAPI) Heartbeat(_ context.Context, _ string, _ *api.Counters, d *api.LiveDelta) (*api.HeartbeatResponse, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.beats = append(a.beats, time.Now())
	a.deltas = append(a.deltas, d)
	if len(a.beats) >= a.stopAt {
		return &api.HeartbeatResponse{Stop: true}, nil
	}
	if a.refuse && d != nil {
		return nil, &api.Error{Status: 400, Code: api.CodeInvalidBody}
	}
	return &api.HeartbeatResponse{NextIn: a.nextIn, Live: a.live}, nil
}
func (a *liveAPI) Stop(context.Context, string) error { return nil }
func (a *liveAPI) Import(context.Context, *api.Batch) (*api.ImportResponse, error) {
	return &api.ImportResponse{Status: "imported"}, nil
}
func (a *liveAPI) LiveVault(context.Context, string, api.Vault) error       { return nil }
func (a *liveAPI) LiveTab(context.Context, string, api.ChestSnapshot) error { return nil }
func (a *liveAPI) Reprocess(context.Context, string, *api.Meter) (*api.ReprocessResponse, error) {
	return &api.ReprocessResponse{}, nil
}

// growingReader is a loot reader that sees one more loot every time it is asked.
type growingReader struct {
	mu sync.Mutex
	n  int
}

func (g *growingReader) Mode() string            { return api.ModeZvZ }
func (g *growingReader) Handle(protocol.Message) {}
func (g *growingReader) Contribute(b *api.Batch) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.n++
	for i := 0; i < g.n; i++ {
		b.Loot = append(b.Loot, lootAt(time.Duration(i).String()))
	}
}

func liveRunner(t *testing.T, a *liveAPI) *Runner {
	t.Helper()
	r, _ := newRunner(t, nil)
	r.API = a
	r.HeartbeatEvery = time.Hour
	r.LiveFirstBeat = 5 * time.Millisecond
	// next_in is in seconds: a negative jitter brings the test down to milliseconds.
	r.Jitter = func() time.Duration { return -time.Second + 5*time.Millisecond }
	r.Readers = func([]string) []protocol.Reader { return []protocol.Reader{&growingReader{}} }
	return r
}

func TestRecordSendsDeltasWhileTheAppIsLive(t *testing.T) {
	a := &liveAPI{live: true, nextIn: 1, stopAt: 4}
	r := liveRunner(t, a)
	if _, err := r.Record(context.Background(), &store.Meta{ID: "l1", Modes: []string{"loot"}}, fakeCapture(1), nil); err != nil {
		t.Fatal(err)
	}
	// The first beat only asks; then every beat carries what is new, in order.
	if len(a.deltas) != 4 || a.deltas[0] != nil {
		t.Fatalf("deltas = %+v", a.deltas)
	}
	for i, d := range a.deltas[1:] {
		if d == nil || d.Seq != i+1 || len(d.Loot) == 0 {
			t.Fatalf("delta %d = %+v", i+1, d)
		}
	}
}

func TestRecordSendsNoDeltaToAnOlderAppOrWithoutASlot(t *testing.T) {
	for _, a := range []*liveAPI{{live: false, nextIn: 1, stopAt: 3}, {live: true, nextIn: 0, stopAt: 1}} {
		r := liveRunner(t, a)
		if a.nextIn == 0 {
			// An older app: after the first beat, every HeartbeatEvery.
			r.HeartbeatEvery = 5 * time.Millisecond
			a.stopAt = 3
		}
		if _, err := r.Record(context.Background(), &store.Meta{ID: "l2", Modes: []string{"meter"}}, fakeCapture(1), nil); err != nil {
			t.Fatal(err)
		}
		for _, d := range a.deltas {
			if d != nil {
				t.Fatalf("delta sent to %+v", a)
			}
		}
	}
}

func TestRecordDropsADeltaTheAppRefuses(t *testing.T) {
	a := &liveAPI{live: true, nextIn: 1, stopAt: 4, refuse: true}
	r := liveRunner(t, a)
	if _, err := r.Record(context.Background(), &store.Meta{ID: "l3", Modes: []string{"loot"}}, fakeCapture(1), nil); err != nil {
		t.Fatal(err)
	}
	// Refused for good: the next send no longer repeats the refused loots.
	if a.deltas[1] == nil || a.deltas[2] == nil || len(a.deltas[2].Loot) != 1 {
		t.Fatalf("deltas = %+v", a.deltas)
	}
}
