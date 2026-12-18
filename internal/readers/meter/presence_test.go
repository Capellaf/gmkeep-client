package meter

import (
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

func healthAt(m protocol.Message, health float32) protocol.Message {
	m.Params[3] = health
	return m
}

// A heal counts as effective only up to what it raised the target's health;
// the rest is overheal (ADR 0158 §2.1).
func TestEffectiveHealing(t *testing.T) {
	m := run([]protocol.Message{
		at(character(1, "Ana", "Nossa"), t0),
		at(character(2, "Bia", "Nossa"), t0),
		at(healthAt(hit(2, 3, -500, 1_000), 2_500), t0), // Bia at 2500 after damage
		at(healthAt(hit(2, 1, 300, 2_000), 2_800), t0),  // +300 effective
		at(healthAt(hit(2, 1, 400, 3_000), 3_000), t0),  // only 200 raised the health
		at(healthAt(hit(2, 1, 250, 4_000), 3_000), t0),  // full: all overheal
	})
	ana := byName(m)["Ana"]
	if ana.Healing != 950 || ana.HealingEff != 500 {
		t.Fatalf("Ana healing = %d, effective = %d, want 950 and 500", ana.Healing, ana.HealingEff)
	}
	if len(m.Hits.Eff) != len(m.Hits.At) {
		t.Fatalf("eff column has %d of %d hits", len(m.Hits.Eff), len(m.Hits.At))
	}
}

// Presence: from evNewCharacter to evLeave, on the server clock, stretches
// closer than 10 s merged, the open ones closed at the last message.
func TestPresence(t *testing.T) {
	leave := func(id int64) protocol.Message {
		return protocol.Message{Kind: protocol.Event, Code: evLeave, Params: map[byte]any{0: id}}
	}
	m := run([]protocol.Message{
		at(hit(2, 1, -10, 100_000), t0),
		at(character(1, "Ana", "Nossa"), t0),
		at(character(2, "Rex", "Outra"), t0.Add(time.Second)),
		at(leave(2), t0.Add(21*time.Second)),
		at(character(2, "Rex", "Outra"), t0.Add(25*time.Second)), // 4 s later: same stretch
		at(leave(2), t0.Add(31*time.Second)),
		at(character(2, "Rex", "Outra"), t0.Add(61*time.Second)),
		at(hit(2, 1, -10, 170_000), t0.Add(70*time.Second)),
	})
	p := m.Presence
	if p == nil {
		t.Fatal("no presence")
	}
	idx := map[string]int{}
	for i, pl := range m.Players {
		idx[pl.Name] = i
	}
	type st struct{ from, len int64 }
	got := map[string][]st{}
	from := int64(0)
	for i := range p.Who {
		from += p.From[i]
		name := m.Players[p.Who[i]].Name
		got[name] = append(got[name], st{from, p.Len[i]})
	}
	if len(got["Ana"]) != 1 || got["Ana"][0] != (st{100_000, 70_000}) {
		t.Errorf("Ana = %v", got["Ana"])
	}
	if len(got["Rex"]) != 2 || got["Rex"][0] != (st{101_000, 30_000}) || got["Rex"][1] != (st{161_000, 9_000}) {
		t.Errorf("Rex = %v", got["Rex"])
	}
}

// The own player's weapon comes from evCharacterEquipmentChanged ([2], mainhand first).
func TestOwnWeapon(t *testing.T) {
	r := New()
	r.ItemName = func(i int) (string, bool) { return map[int]string{8574: "T8_2H_AXE_AVALON@3"}[i], i == 8574 }
	join := protocol.Message{Kind: protocol.Response, Code: opJoin, Params: map[byte]any{0: int64(7), 2: "Eu"}, Time: t0}
	eq := protocol.Message{Kind: protocol.Event, Code: evEquipment, Params: map[byte]any{0: int64(7), 2: []int16{8574, 0, 3544}}, Time: t0}
	r.Handle(join)
	r.Handle(eq)
	if r.weapons["Eu"] != "T8_2H_AXE_AVALON@3" {
		t.Fatalf("weapon = %q", r.weapons["Eu"])
	}
}

// A player who swaps weapons after the fight, in front of a reader still
// reading, keeps the weapon used in the fight: the most used one is sent, not
// the last seen. With no action under any weapon, the last seen goes.
func TestWeaponMostUsed(t *testing.T) {
	r := New()
	items := map[int]string{8574: "T8_2H_AXE_AVALON@3", 6982: "T4_MAIN_FIRESTAFF@2"}
	r.ItemName = func(i int) (string, bool) { s, ok := items[i]; return s, ok }
	equip := func(id int64, item int16) protocol.Message {
		return protocol.Message{Kind: protocol.Event, Code: evEquipment, Params: map[byte]any{0: id, 2: []int16{item, 0}}, Time: t0}
	}
	msgs := []protocol.Message{
		join(1, "Eu", "G"),
		character(5, "Ana", "G"),
		character(6, "Rex", "G"),
		equip(5, 8574),
		hit(9, 5, -100, 1000),
		hit(9, 5, -100, 1001),
		{Kind: protocol.Event, Code: evCastHit, Params: map[byte]any{0: int64(9), 1: int64(5), 2: int64(77)}, Time: t0},
		equip(5, 6982), // swapped after the fight
		hit(9, 5, -10, 1002),
		equip(6, 6982), // Rex never acted
	}
	for _, m := range msgs {
		if m.Time.IsZero() {
			m.Time = t0
		}
		r.Handle(m)
	}
	b := api.NewBatch("s", "v", []string{api.ModeZvZ}, time.Time{}, time.Time{})
	r.Contribute(b)
	got := byName(b.Meter)
	if w := got["Ana"].WeaponItemID; w != "T8_2H_AXE_AVALON@3" {
		t.Errorf("Ana weapon = %q, want the axe used in the fight", w)
	}
	if w := r.mainWeapon("Rex"); w != "T4_MAIN_FIRESTAFF@2" {
		t.Errorf("Rex weapon = %q, want the last seen", w)
	}
	for _, n := range b.Meter.Hits.Names {
		if n.Name == "Ana" && n.WeaponItemID != "T8_2H_AXE_AVALON@3" {
			t.Errorf("Ana weapon in hits = %q", n.WeaponItemID)
		}
	}
}
