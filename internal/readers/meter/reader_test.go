package meter

import (
	"fmt"
	"math"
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
		"Jogador153": {Name: "Jogador153", GuildName: "Guilda118", Damage: 19205, Healing: 435, DamageTaken: 4479, HealingEff: 435},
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
	checkHitsMatchTotals(t, m)
}

// hitCount is how many hits the batch carries.
func hitCount(m *api.Meter) int {
	if m.Hits == nil {
		return 0
	}
	return len(m.Hits.At)
}

// checkHitsMatchTotals rebuilds the totals from the hits (the rule the app
// uses, ADR 0148 §2) and compares them with the players sent.
func checkHitsMatchTotals(t *testing.T, m *api.Meter) {
	t.Helper()
	h := m.Hits
	if h == nil {
		t.Fatal("no hits")
	}
	n := len(h.At)
	if len(h.Causer) != n || len(h.Target) != n || len(h.Spell) != n || len(h.Delta) != n {
		t.Fatalf("columns with different lengths: %d %d %d %d %d", n, len(h.Causer), len(h.Target), len(h.Spell), len(h.Delta))
	}
	type sums struct{ damage, healing, taken float64 }
	got := make([]sums, len(h.Names))
	for i := range n {
		d, err := h.Delta[i].Float64()
		if err != nil {
			t.Fatalf("delta %q: %v", h.Delta[i], err)
		}
		c, tg := h.Causer[i], h.Target[i]
		if c >= 0 && d < 0 && c != tg {
			got[c].damage -= d
		}
		if c >= 0 && d > 0 {
			got[c].healing += d
		}
		if tg >= 0 && d < 0 {
			got[tg].taken -= d
		}
	}
	for i, name := range h.Names {
		p := byName(m)[name.Name]
		if int64(math.Round(got[i].damage)) != p.Damage || int64(math.Round(got[i].healing)) != p.Healing ||
			int64(math.Round(got[i].taken)) != p.DamageTaken {
			t.Errorf("%s: hits give %+v, totals %+v", name.Name, got[i], p)
		}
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
	if hitCount(m) != 7 {
		t.Errorf("hits = %d, want 7", hitCount(m))
	}
	checkHitsMatchTotals(t, m)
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

// The grouped changes say the health after each one: it goes with the hits, and
// what a heal gave back comes from it.
func TestHealthUpdatesKeepHealth(t *testing.T) {
	m := run([]protocol.Message{
		join(1, "Eu", "G"), character(2, "Outro", "H"),
		{Kind: protocol.Event, Code: evHealthUpdates, Params: map[byte]any{
			0: int64(2), 1: []int32{10, 11, 12}, 2: []float32{-300, 200, -900}, 3: []float32{700, 800, 0},
			4: []byte{1, 2, 3}, 5: []byte{3, 2, 2}, 6: []int16{1, 2, 1}, 7: []int16{5, 6, 7},
		}},
	})
	h := m.Hits
	if h == nil || len(h.HP) != 3 {
		t.Fatalf("hits = %+v, want 3 with health", h)
	}
	if h.HP[0] != 700 || h.HP[1] != 800 || h.HP[2] != 0 {
		t.Errorf("hp = %v, want [700 800 0]", h.HP)
	}
	if h.Eff[1].String() != "100" {
		t.Errorf("eff = %v, want 100 for the heal", h.Eff[1])
	}
}

// Another reader in the same map sees other objectIds for the same players
// but must send the same hit (same names, time, spell and value), so the app
// counts it once (ADR 0148 §2).
func TestHitSameAcrossReaders(t *testing.T) {
	key := func(m *api.Meter) string {
		h := m.Hits
		if h == nil || len(h.At) != 1 {
			t.Fatalf("hits = %+v, want 1", h)
		}
		return fmt.Sprintf("%s|%s|%d|%d|%s", h.Names[h.Target[0]].Name, h.Names[h.Causer[0]].Name, h.At[0], h.Spell[0], h.Delta[0])
	}
	a := run([]protocol.Message{join(1, "Eu", "G"), character(2, "Outro", "H"), hit(2, 1, -100, 1000)})
	b := run([]protocol.Message{join(7, "Outro", "H"), character(8, "Eu", "G"), hit(7, 8, -100, 1000)})
	if ka, kb := key(a), key(b); ka != kb {
		t.Fatalf("hits differ: %s vs %s", ka, kb)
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

var t0 = time.Date(2026, 12, 10, 20, 27, 1, 0, time.UTC)

func at(m protocol.Message, ts time.Time) protocol.Message {
	m.Time = ts
	return m
}

// The opJoin response comes in fragments, so the evNewCharacter of the
// players already in the new map are decoded a few ms before it: their
// names stay. A name from the old map (older than that) goes.
func TestNamesJustBeforeJoinStay(t *testing.T) {
	m := run([]protocol.Message{
		at(character(2, "Antigo", "H"), t0.Add(-time.Minute)),
		at(character(3, "Novo", "G"), t0.Add(-2*time.Millisecond)),
		at(join(1, "Eu", "G"), t0),
		hit(4, 3, -100, 1000),
		hit(4, 2, -50, 1001),
	})
	got := byName(m)
	if got["Novo"].Damage != 100 || got["Novo"].GuildName != "G" {
		t.Errorf("Novo = %+v, want damage 100", got["Novo"])
	}
	if _, ok := got["Antigo"]; ok {
		t.Errorf("Antigo counted after the map change: %+v", got["Antigo"])
	}
}

// A player already on screen when the reading started has no name until an
// evNewCharacter in the same map; what was counted before goes to the name,
// with the hashes. A mob (evNewMob) never counts.
func TestNamedLaterInTheSameMap(t *testing.T) {
	m := run([]protocol.Message{
		join(1, "Eu", "G"),
		{Kind: protocol.Event, Code: evNewMob, Params: map[byte]any{0: int64(9)}},
		hit(1, 5, -40, 1000), // 5 not named yet
		hit(5, 9, -30, 1001), // mob hits 5
		hit(9, 5, -20, 1002), // 5 hits the mob
		character(5, "Tarde", "G"),
		hit(1, 5, -10, 1003),
	})
	got := byName(m)
	if p := got["Tarde"]; p.Damage != 70 || p.DamageTaken != 30 {
		t.Errorf("Tarde = %+v, want damage 70, taken 30", p)
	}
	if p := got["Eu"]; p.DamageTaken != 50 {
		t.Errorf("Eu = %+v, want taken 50", p)
	}
	if hitCount(m) != 4 {
		t.Errorf("hits = %d, want 4", hitCount(m))
	}
	checkHitsMatchTotals(t, m)
	if len(m.Players) != 2 {
		t.Errorf("players = %+v, want 2", m.Players)
	}
}

// Reading started in the middle of a map: the own objectId comes from
// evUpdateMoney, and what it did goes to the own name at the next opJoin.
func TestOwnPlayerBeforeFirstJoin(t *testing.T) {
	m := run([]protocol.Message{
		{Kind: protocol.Event, Code: evUpdateMoney, Params: map[byte]any{0: int64(7), 1: int64(123)}},
		hit(50, 7, -25, 1000),
		hit(7, 7, 15, 1001),
		hit(50, 8, -99, 1002), // someone never named: dropped at the opJoin
		join(1, "Eu", "G"),
	})
	got := byName(m)
	if p := got["Eu"]; p.Damage != 25 || p.Healing != 15 {
		t.Errorf("Eu = %+v, want damage 25, healing 15", p)
	}
	if len(m.Players) != 1 || hitCount(m) != 2 {
		t.Errorf("players = %+v, hits = %d; want 1 player, 2 hits", m.Players, hitCount(m))
	}
}
