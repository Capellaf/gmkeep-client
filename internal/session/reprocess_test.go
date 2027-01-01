package session

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

// reprocessAPI answers Reprocess with err (nil: taken) and counts the calls.
type reprocessAPI struct {
	API
	err   error
	calls []string
}

func (a *reprocessAPI) Reprocess(_ context.Context, id string, m *api.Meter) (*api.ReprocessResponse, error) {
	a.calls = append(a.calls, id)
	if a.err != nil {
		return nil, a.err
	}
	return &api.ReprocessResponse{SessionID: id, Players: len(m.Players)}, nil
}

// sentSession is a ZvZ session sent by a client of version v, with its raw capture.
func sentSession(t *testing.T, r *Runner, id, v string, modes []string) {
	t.Helper()
	now := time.Now()
	if _, err := r.Sessions.Create(&store.Meta{ID: id, Modes: modes, StartedAt: now.Add(-time.Hour), StoppedAt: now, SentAt: now}); err != nil {
		t.Fatal(err)
	}
	w, err := protocol.CreateRaw(r.Sessions.RawPath(id))
	if err != nil {
		t.Fatal(err)
	}
	w.Write(now, "a", eventPacket(1))
	w.Close()
	b := api.NewBatch(id, v, modes, now.Add(-time.Hour), now)
	if err := b.Seal(); err != nil {
		t.Fatal(err)
	}
	if err := r.Sessions.SaveBatch(b); err != nil {
		t.Fatal(err)
	}
}

func reprocessRunner(t *testing.T, a *reprocessAPI) *Runner {
	return &Runner{
		Sessions: store.NewSessions(t.TempDir()),
		API:      a,
		Version:  MeterFixedIn,
		Log:      slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

func TestReprocessOldSendsOnceAndMarks(t *testing.T) {
	a := &reprocessAPI{}
	r := reprocessRunner(t, a)
	sentSession(t, r, "old", "0.7.0", []string{api.ModeZvZ})
	sentSession(t, r, "new", MeterFixedIn, []string{api.ModeZvZ})
	sentSession(t, r, "chests", "0.6.0", []string{api.ModeChests})

	if err := r.ReprocessOld(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.calls) != 1 || a.calls[0] != "old" {
		t.Fatalf("calls = %v, want [old]", a.calls)
	}
	if m, _ := r.Sessions.Load("old"); m.ReprocessedBy != MeterFixedIn {
		t.Fatalf("old not marked: %+v", m)
	}
	if err := r.ReprocessOld(context.Background()); err != nil || len(a.calls) != 1 {
		t.Fatalf("sent again: calls = %v, err = %v", a.calls, err)
	}
}

// A session already sent again by 0.7.2 or 0.8.0 lacks the control and
// debuffs (ADR 0154 §7), and one sent by 0.9.0 was counted with the old spell
// table (ADR 0155), one sent by 0.9.1 lacks the combat signals (ADR 0156) and
// one sent by 0.9.2 has the old coverage (ADR 0157) and one sent by 0.9.3
// lacks presence and effective healing (ADR 0158) and one sent by 0.10.x
// lacks health on hit and casts (ADR 0218): 0.11.0 sent them once more, and one sent
// by 0.17.1 lacks who was in the party (ADR 0328).
func TestReprocessAgainForEffects(t *testing.T) {
	a := &reprocessAPI{}
	r := reprocessRunner(t, a)
	sentSession(t, r, "resent", "0.7.0", []string{api.ModeZvZ})
	sentSession(t, r, "v080", "0.8.0", []string{api.ModeZvZ})
	sentSession(t, r, "v090", "0.9.0", []string{api.ModeZvZ})
	sentSession(t, r, "v091", "0.9.1", []string{api.ModeZvZ})
	sentSession(t, r, "v092", "0.9.2", []string{api.ModeZvZ})
	sentSession(t, r, "v093", "0.9.3", []string{api.ModeZvZ})
	sentSession(t, r, "v0102", "0.10.2", []string{api.ModeZvZ})
	sentSession(t, r, "v0110", "0.11.0", []string{api.ModeZvZ})
	sentSession(t, r, "v0171", "0.17.1", []string{api.ModeZvZ})
	m, _ := r.Sessions.Load("resent")
	m.ReprocessedBy = "0.7.2"
	r.Sessions.Save(m)
	if err := r.ReprocessOld(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.calls) != 9 {
		t.Fatalf("calls = %v, want all nine", a.calls)
	}
}

// An app without the route (404 with no code) or a network error: tried again on the next start.
func TestReprocessOldKeepsWhenTheAppCannotTakeIt(t *testing.T) {
	a := &reprocessAPI{err: &api.Error{Status: 404}}
	r := reprocessRunner(t, a)
	sentSession(t, r, "old", "0.7.0", []string{api.ModeZvZ})
	if err := r.ReprocessOld(context.Background()); err == nil {
		t.Fatal("want the error back")
	}
	if m, _ := r.Sessions.Load("old"); m.ReprocessedBy != "" {
		t.Fatalf("marked after a 404 without code: %+v", m)
	}
	a.err = &api.Error{Status: 403, Code: "session_other_device"}
	if err := r.ReprocessOld(context.Background()); err != nil {
		t.Fatal(err)
	}
	if m, _ := r.Sessions.Load("old"); m.ReprocessedBy != MeterFixedIn {
		t.Fatalf("refused for good but not marked: %+v", m)
	}
}

// A loot-only reading has no meter; a dev build never resends.
func TestReprocessOldSkips(t *testing.T) {
	a := &reprocessAPI{}
	r := reprocessRunner(t, a)
	sentSession(t, r, "loot", "0.7.0", []string{api.ModeZvZ})
	m, _ := r.Sessions.Load("loot")
	m.Only = []string{api.PartLoot}
	r.Sessions.Save(m)
	r.ReprocessOld(context.Background())
	r.Version = "dev"
	sentSession(t, r, "old", "0.7.0", []string{api.ModeZvZ})
	r.ReprocessOld(context.Background())
	if len(a.calls) != 0 {
		t.Fatalf("calls = %v, want none", a.calls)
	}
}

func TestOlderThan(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{{"0.7.0", "0.7.1", true}, {"0.7.1", "0.7.1", false}, {"v0.10.0", "0.7.1", false}, {"0.7.1-rc1", "0.7.1", false}, {"", "0.7.1", true}} {
		if got := olderThan(c.a, c.b); got != c.want {
			t.Errorf("olderThan(%q, %q) = %v", c.a, c.b, got)
		}
	}
}
