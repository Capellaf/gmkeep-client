package meter

import (
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

func TestParty(t *testing.T) {
	t0 := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)
	g := func(n byte) []byte { b := make([]byte, 16); b[0] = n; return b }
	at := func(s int, code uint16, p map[byte]any) protocol.Message {
		return protocol.Message{Kind: protocol.Event, Code: code, Params: p, Time: t0.Add(time.Duration(s) * time.Second)}
	}
	r := New()
	for _, m := range []protocol.Message{
		// The list of the party comes before the opJoin that gives the own id.
		at(0, evPartyInCluster, map[byte]any{0: append(append([]byte{}, g(1)...), g(2)...)}),
		{Kind: protocol.Response, Code: opJoin, Time: t0, Params: map[byte]any{0: int64(1), 1: g(1), 2: "Eu", 58: "G"}},
		at(1, evNewCharacter, map[byte]any{0: int64(2), 1: "Dois", 7: g(2)}),
		at(1, evNewCharacter, map[byte]any{0: int64(3), 1: "Tres", 7: g(3)}),
		at(1, evNewCharacter, map[byte]any{0: int64(4), 1: "Fora", 7: g(4)}),
		at(10, evHealthUpdate, map[byte]any{0: int64(2), 1: int32(100_000), 2: float32(-5), 3: float32(50), 6: int64(1), 7: int16(10)}),
		at(20, evPartySetRoleFlag, map[byte]any{0: int32(6), 1: g(3)}),
		at(30, evPartyPlayerLeft, map[byte]any{1: g(2)}),
		at(50, evPartyPlayerJoined, map[byte]any{1: g(2), 2: "Dois"}),
		at(60, evPartySetRoleFlag, map[byte]any{1: g(9)}), // never named: left out
		at(70, evPartyDisbanded, nil),
		at(80, evUpdateFame, nil),
	} {
		r.Handle(m)
	}
	// Presence alone puts nobody on the totals: the others did something.
	for _, n := range []string{"Eu", "Dois", "Tres", "Fora"} {
		r.player(player{name: n})
	}
	batch := api.NewBatch("s", "v", []string{api.ModeZvZ}, time.Time{}, time.Time{})
	r.Contribute(batch)
	b := batch.Meter
	got := map[string][][2]int64{}
	prev := int64(0)
	for i, w := range b.Party.Who {
		prev += b.Party.From[i]
		n := b.Players[w].Name
		got[n] = append(got[n], [2]int64{(prev - 90_000) / 1000, (prev + b.Party.Len[i] - 90_000) / 1000})
	}
	want := map[string][][2]int64{"Eu": {{0, 70}}, "Dois": {{0, 30}, {50, 70}}, "Tres": {{0, 70}}}
	if len(got) != len(want) {
		t.Fatalf("party %v", got)
	}
	for n, w := range want {
		if len(got[n]) != len(w) {
			t.Fatalf("%s %v, want %v", n, got[n], w)
		}
		for i := range w {
			if got[n][i] != w[i] {
				t.Errorf("%s %v, want %v", n, got[n], w)
			}
		}
	}
}
