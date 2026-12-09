package roster

import (
	"testing"

	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// The sample (testdata/README.md): the login list with 102 members and 19
// online, 3 logins of members already online, then 3 logouts, of which only
// Jogador14 was online.
func TestLoginListThenLoginsAndLogouts(t *testing.T) {
	msgs := loadSample(t, "../../../testdata/roster/login-e-entradas.jsonl")
	r := New()
	if r.Roster().Complete {
		t.Fatal("complete before the login list")
	}
	if !r.Handle(msgs[0]) {
		t.Fatal("the login list should change the roster")
	}
	got := r.Roster()
	if !got.Complete || len(got.Online) != 19 {
		t.Fatalf("after the login list: complete=%v online=%d, want true 19", got.Complete, len(got.Online))
	}
	changed := 0
	for _, m := range msgs[1:] {
		if r.Handle(m) {
			changed++
		}
	}
	got = r.Roster()
	if changed != 1 || len(got.Online) != 18 {
		t.Fatalf("changes=%d online=%d, want 1 18", changed, len(got.Online))
	}
	for _, n := range got.Online {
		if n == "Jogador14" {
			t.Fatal("Jogador14 logged out")
		}
	}
	if got.Online[0] != "Jogador02" {
		t.Fatalf("not sorted: %v", got.Online[:3])
	}
}

func TestPartialListFromLoginsOnly(t *testing.T) {
	r := New()
	r.Handle(protocol.Message{Kind: protocol.Event, Code: evGuildPlayerUpdated, Params: map[byte]any{1: "Ana", 2: true}})
	r.Handle(protocol.Message{Kind: protocol.Event, Code: evGuildPlayerUpdated, Params: map[byte]any{1: "Bia", 2: true}})
	r.Handle(protocol.Message{Kind: protocol.Event, Code: evGuildPlayerUpdated, Params: map[byte]any{1: "ana"}})
	got := r.Roster()
	if got.Complete || len(got.Online) != 1 || got.Online[0] != "Bia" {
		t.Fatalf("got %+v", got)
	}
	// The small evGuildUpdate has no members: nothing changes.
	if r.Handle(protocol.Message{Kind: protocol.Event, Code: evGuildUpdate, Params: map[byte]any{15: "Guilda01"}}) {
		t.Fatal("small evGuildUpdate changed the roster")
	}
}
