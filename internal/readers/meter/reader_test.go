package meter

import (
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

func run(msgs []protocol.Message) *api.Meter {
	r := New()
	for _, m := range msgs {
		r.Handle(m)
	}
	b := api.NewBatch("s", "v", []string{api.ModeZvZ}, time.Time{}, time.Time{})
	r.Contribute(b)
	return b.Meter
}

func byName(m *api.Meter) map[string]api.MeterPlayer {
	out := map[string]api.MeterPlayer{}
	for _, p := range m.Players {
		out[p.Name] = p
	}
	return out
}

// The expected totals come from testdata/README.md (with deduplication).
func TestCombatSample(t *testing.T) {
	m := run(loadSample(t, "../../../testdata/meter/combate.jsonl"))
	got := byName(m)
	want := map[string]api.MeterPlayer{
		"Jogador153": {Name: "Jogador153", GuildName: "Guilda118", Damage: 19205, Healing: 435, DamageTaken: 4479},
		"Jogador460": {Name: "Jogador460", Damage: 2487, Healing: 0, DamageTaken: 303},
	}
	if len(got) != len(want) {
		t.Fatalf("players = %+v, want %+v", m.Players, want)
	}
	for name, w := range want {
		g := got[name]
		g.GuildName, w.GuildName = "", "" // guild checked below
		if g != w {
			t.Errorf("%s = %+v, want %+v", name, g, w)
		}
	}
	if got["Jogador153"].GuildName != "Guilda118" {
		t.Errorf("guild = %q", got["Jogador153"].GuildName)
	}
	if len(m.EventsHashes) == 0 {
		t.Fatal("no event hashes")
	}
	seen := map[string]bool{}
	for _, h := range m.EventsHashes {
		if seen[h] {
			t.Fatalf("hash %s sent twice", h)
		}
		seen[h] = true
	}
}

func join(id int64, name, guild string) protocol.Message {
	return protocol.Message{Kind: protocol.Response, Code: opJoin, Params: map[byte]any{0: id, 2: name, 58: guild}}
}

func character(id int64, name, guild string) protocol.Message {
	return protocol.Message{Kind: protocol.Event, Code: evNewCharacter, Params: map[byte]any{0: id, 1: name, 8: guild}}
}

func hit(target, causer int64, delta float32, at int32) protocol.Message {
	return protocol.Message{Kind: protocol.Event, Code: evHealthUpdate,
		Params: map[byte]any{0: target, 1: at, 2: delta, 4: byte(1), 5: byte(2), 6: causer, 7: int16(10)}}
}

func TestDamageHealingAndRepeat(t *testing.T) {
	msgs := []protocol.Message{
		join(1, "Eu", "G"),
		character(2, "Outro", "H"),
		hit(2, 1, -100, 1000),
		hit(2, 1, -100, 1000), // retransmission: same server time
		hit(2, 1, -100, 1001), // new hit with the same value
		hit(1, 2, -40, 1002),
		hit(1, 1, 30, 1003),    // self heal
		hit(1, 1, -5, 1004),    // self damage: taken, not dealt
		hit(99, 1, -7, 1005),   // mob target: dealt only
		hit(1, 99, -9, 1006),   // mob causer: taken only
		hit(98, 99, -50, 1007), // nobody known: ignored
	}
	m := run(msgs)
	got := byName(m)
	if p := got["Eu"]; p.Damage != 207 || p.Healing != 30 || p.DamageTaken != 54 {
		t.Errorf("Eu = %+v", p)
	}
	if p := got["Outro"]; p.Damage != 40 || p.Healing != 0 || p.DamageTaken != 200 {
		t.Errorf("Outro = %+v", p)
	}
	if len(m.EventsHashes) != 7 {
		t.Errorf("hashes = %d, want 7", len(m.EventsHashes))
	}
}

func TestHealthUpdatesList(t *testing.T) {
	msgs := []protocol.Message{
		join(1, "Eu", "G"),
		{Kind: protocol.Event, Code: evHealthUpdates, Params: map[byte]any{
			0: int64(50), 1: []int32{10, 11, 11}, 2: []float32{-30, -20, -20},
			4: []byte{1, 2, 2}, 5: []byte{3, 2, 2}, 6: []int16{1, 1, 1}, 7: []int16{5, 6, 6},
		}},
	}
	if p := byName(run(msgs))["Eu"]; p.Damage != 50 {
		t.Errorf("Eu = %+v, want damage 50 (repeated change counted once)", p)
	}
}

// Another reader in the same map sees other objectIds for the same players
// but must send the same hashes.
func TestHashSameAcrossReaders(t *testing.T) {
	a := run([]protocol.Message{join(1, "Eu", "G"), character(2, "Outro", "H"), hit(2, 1, -100, 1000)})
	b := run([]protocol.Message{join(7, "Outro", "H"), character(8, "Eu", "G"), hit(7, 8, -100, 1000)})
	if len(a.EventsHashes) != 1 || len(b.EventsHashes) != 1 || a.EventsHashes[0] != b.EventsHashes[0] {
		t.Fatalf("hashes differ: %v vs %v", a.EventsHashes, b.EventsHashes)
	}
}

func TestJoinForgetsOldObjectIDs(t *testing.T) {
	m := run([]protocol.Message{
		join(1, "Eu", "G"), character(2, "Outro", "H"),
		join(3, "Eu", "G"), // new map: objectId 2 is someone else now
		hit(4, 2, -10, 5),
	})
	if len(m.Players) != 0 {
		t.Fatalf("players = %+v, want none", m.Players)
	}
}

// The mainhand of evNewCharacter [40] goes as the weapon (ADR 0114 §9); the
// own player (opJoin) has none in the capture, so it goes empty.
func TestWeaponFromEquipment(t *testing.T) {
	r := New()
	r.ItemName = func(index int) (string, bool) {
		return map[int]string{6982: "T4_MAIN_FIRESTAFF@2"}[index], index == 6982
	}
	for _, m := range loadSample(t, "../../../testdata/meter/combate.jsonl") {
		r.Handle(m)
	}
	b := api.NewBatch("s", "v", []string{api.ModeZvZ}, time.Time{}, time.Time{})
	r.Contribute(b)
	got := byName(b.Meter)
	if got["Jogador460"].WeaponItemID != "T4_MAIN_FIRESTAFF@2" {
		t.Errorf("weapon of Jogador460 = %q", got["Jogador460"].WeaponItemID)
	}
	if got["Jogador153"].WeaponItemID != "" {
		t.Errorf("own weapon = %q, want empty", got["Jogador153"].WeaponItemID)
	}

	// Without ItemName, no weapon; an empty mainhand (0) keeps none.
	r = New()
	r.Handle(protocol.Message{Kind: protocol.Event, Code: evNewCharacter,
		Params: map[byte]any{0: int64(5), 1: "Ana", 40: []int16{0, 2359}}})
	r.ItemName = func(int) (string, bool) { return "X", true }
	r.Handle(protocol.Message{Kind: protocol.Event, Code: evNewCharacter,
		Params: map[byte]any{0: int64(5), 1: "Ana", 40: []int16{0, 2359}}})
	if len(r.weapons) != 0 {
		t.Errorf("weapons = %v, want none", r.weapons)
	}
}
