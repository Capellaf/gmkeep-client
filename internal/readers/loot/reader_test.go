package loot

import (
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

const samples = "../../../testdata/loot/"

func run(r *Reader, msgs []protocol.Message) *api.Batch {
	for _, m := range msgs {
		r.Handle(m)
	}
	b := api.NewBatch("s", "v", []string{api.ModeZvZ}, time.Time{}, time.Time{})
	r.Contribute(b)
	return b
}

func join(id int64, name, guild string) protocol.Message {
	return protocol.Message{Kind: protocol.Response, Code: opJoin, Params: map[byte]any{0: id, 2: name, 58: guild}}
}

func event(ts time.Time, code uint16, p map[byte]any) protocol.Message {
	return protocol.Message{Time: ts, Kind: protocol.Event, Code: code, Params: p}
}

func names(index int) (string, bool) {
	return map[int]string{6463: "T6_2H_LONGBOW_UNDEAD@2", 772: "T7_MEAL_PIE"}[index], index == 6463 || index == 772
}

var t0 = time.Date(2026, 12, 6, 16, 20, 42, 900_000_000, time.UTC)

func TestSilverIgnored(t *testing.T) {
	b := run(New(), loadSample(t, samples+"prata.jsonl"))
	if len(b.Loot) != 0 {
		t.Fatalf("loot = %+v, want none", b.Loot)
	}
}

func TestMobChestIgnored(t *testing.T) {
	// The sample starts mid-map; the join makes the own pick-ups count if
	// they were loot.
	msgs := append([]protocol.Message{join(1, "Jogador1", "Guilda1")}, loadSample(t, samples+"bau-de-mob.jsonl")...)
	b := run(New(), msgs)
	if len(b.Loot) != 0 {
		t.Fatalf("loot = %+v, want none", b.Loot)
	}
}

func TestDeathSample(t *testing.T) {
	b := run(New(), loadSample(t, samples+"morte-e-corpo.jsonl"))
	if len(b.Deaths) != 1 {
		t.Fatalf("deaths = %+v, want 1", b.Deaths)
	}
	d := b.Deaths[0]
	if d.VictimName != "Jogador485" || d.KillerName != "" || d.TS.IsZero() {
		t.Errorf("death = %+v (killer equal to the victim must go empty)", d)
	}
}

func TestPlayerKillerAndRepeatedDeath(t *testing.T) {
	died := event(t0, evDied, map[byte]any{1: int64(10), 2: "Morto", 9: int64(20), 10: "Matador"})
	b := run(New(), []protocol.Message{died, died})
	if len(b.Deaths) != 1 || b.Deaths[0].KillerName != "Matador" {
		t.Fatalf("deaths = %+v", b.Deaths)
	}
}

// Item loot by another player, in the format community loggers read
// (not seen in the spike captures: docs/eventos-loot.md, pendências).
func TestItemLootByOther(t *testing.T) {
	r := New()
	r.ItemName = names
	grab := event(t0, evOtherGrabbedLoot, map[byte]any{0: int64(50), 1: "Jogador485", 2: "Pegador", 3: false, 4: int16(6463), 5: int32(1)})
	msgs := append(loadSample(t, samples+"morte-e-corpo.jsonl"),
		event(t0, evNewCharacter, map[byte]any{0: int64(50), 1: "Pegador", 8: "GuildaX"}),
		grab, grab, // the same event twice counts once
		event(t0, evOtherGrabbedLoot, map[byte]any{1: "MOB_NAME", 2: "Pegador", 3: false, 4: int16(772), 5: int32(3)}),
	)
	b := run(r, msgs)
	if len(b.Loot) != 2 {
		t.Fatalf("loot = %+v, want 2", b.Loot)
	}
	l := b.Loot[0]
	if l.LooterName != "Pegador" || l.LooterGuild != "GuildaX" || l.SourceKind != api.LootFromPlayer ||
		l.SourceName != "Jogador485" || l.ItemID != "T6_2H_LONGBOW_UNDEAD@2" || l.Enchant != 2 || l.Qty != 1 ||
		l.Quality != nil || l.EventHash == "" {
		t.Errorf("loot = %+v", l)
	}
	if m := b.Loot[1]; m.SourceKind != api.LootFromMob || m.ItemID != "T7_MEAL_PIE" || m.Enchant != 0 || m.Qty != 3 {
		t.Errorf("mob loot = %+v", m)
	}
}

// The own player opens a player corpse and takes an item: it counts, with
// the quality, and the evOtherGrabbedLoot of the same pick-up a second later
// does not count it again.
func TestOwnLootFromCorpse(t *testing.T) {
	corpseGUID, bagGUID := []byte{1, 2, 3}, []byte{9, 9, 9}
	r := New()
	r.ItemName = names
	msgs := []protocol.Message{
		join(1, "Eu", "MinhaGuilda"),
		event(t0, evNewLoot, map[byte]any{0: int64(700), 2: int64(10), 3: "Morto"}),
		event(t0, evNewEquipmentItem, map[byte]any{0: int64(801), 1: int16(6463), 2: int16(1), 7: byte(4)}),
		event(t0, evNewSimpleItem, map[byte]any{0: int64(802), 1: int16(772), 2: int16(5)}),
		event(t0, evAttachItemContainer, map[byte]any{0: int64(700), 1: corpseGUID, 3: []int16{801, 0, 802}}),
		event(t0, evInventoryPutItem, map[byte]any{0: int64(802), 2: corpseGUID}), // moved inside the corpse
		event(t0, evInventoryPutItem, map[byte]any{0: int64(801), 2: bagGUID}),
		event(t0, evInventoryPutItem, map[byte]any{0: int64(801), 2: bagGUID}), // repeated put
		event(t0.Add(time.Second), evOtherGrabbedLoot,
			map[byte]any{0: int64(1), 1: "Morto", 2: "Eu", 3: false, 4: int16(6463), 5: int32(1)}),
	}
	b := run(r, msgs)
	if len(b.Loot) != 1 {
		t.Fatalf("loot = %+v, want 1", b.Loot)
	}
	l := b.Loot[0]
	if l.LooterName != "Eu" || l.LooterGuild != "MinhaGuilda" || l.SourceKind != api.LootFromPlayer ||
		l.SourceName != "Morto" || l.ItemID != "T6_2H_LONGBOW_UNDEAD@2" || l.Qty != 1 {
		t.Errorf("loot = %+v", l)
	}
}

func TestOwnLootQuality(t *testing.T) {
	corpseGUID := []byte{1}
	b := run(New(), []protocol.Message{
		join(1, "Eu", ""),
		event(t0, evNewLoot, map[byte]any{0: int64(700), 3: "Morto"}),
		event(t0, evNewEquipmentItem, map[byte]any{0: int64(801), 1: int16(6463), 2: int16(1), 7: byte(4)}),
		event(t0, evAttachItemContainer, map[byte]any{0: int64(700), 1: corpseGUID, 3: []int16{801}}),
		event(t0, evInventoryPutItem, map[byte]any{0: int64(801), 2: []byte{2}}),
	})
	if len(b.Loot) != 1 || b.Loot[0].Quality == nil || *b.Loot[0].Quality != 4 || b.Loot[0].ItemID != "#6463" {
		t.Fatalf("loot = %+v", b.Loot)
	}
}

func TestHashAcrossReaders(t *testing.T) {
	grab := func(ts time.Time) protocol.Message {
		return event(ts, evOtherGrabbedLoot, map[byte]any{1: "Morto", 2: "Pegador", 3: false, 4: int16(772), 5: int32(2)})
	}
	a := run(New(), []protocol.Message{grab(t0)})
	b := run(New(), []protocol.Message{grab(t0.Add(50 * time.Millisecond))})
	if a.Loot[0].EventHash != b.Loot[0].EventHash {
		t.Fatal("the same pick-up in the same second must give the same hash")
	}
}
