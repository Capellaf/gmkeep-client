package loot

import (
	"slices"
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

func TestMobChestCounts(t *testing.T) {
	// Since 0.3.0 a loot chest counts (ADR 0114 §6). The sample starts after
	// the chest spawned: opUseLootChest marks it, with the generic label.
	msgs := append([]protocol.Message{join(1, "Jogador1", "Guilda1")}, loadSample(t, samples+"bau-de-mob.jsonl")...)
	b := run(New(), msgs)
	if len(b.Loot) != 9 {
		t.Fatalf("loot = %d, want the 9 items taken", len(b.Loot))
	}
	for _, l := range b.Loot {
		if l.SourceKind != api.LootFromChest || l.SourceName != "Baú" || l.LooterName != "Jogador1" {
			t.Errorf("loot = %+v", l)
		}
	}
}

func TestOutpostAndCastleChests(t *testing.T) {
	chestGUID, bagGUID, vaultGUID := []byte{1, 1}, []byte{9, 9}, []byte{7, 7}
	r := New()
	r.ItemName = names
	msgs := []protocol.Message{
		join(1, "Eu", "MinhaGuilda"),
		event(t0, evNewLootChest, map[byte]any{0: int64(500), 3: "OUTPOST_CHEST_T6", 4: "LOOTCHEST_OUTPOST"}),
		event(t0, evNewTreasureChest, map[byte]any{0: int64(501), 2: "CASTLE_TREASURE_01"}),
		event(t0, evNewEquipmentItem, map[byte]any{0: int64(801), 1: int16(6463), 2: int16(1), 7: byte(3)}),
		event(t0, evNewSimpleItem, map[byte]any{0: int64(802), 1: int16(772), 2: int16(4)}),
		event(t0, evNewSimpleItem, map[byte]any{0: int64(803), 1: int16(772), 2: int16(2)}),
		event(t0, evAttachItemContainer, map[byte]any{0: int64(500), 1: chestGUID, 3: []int16{801}}),
		event(t0, evInventoryPutItem, map[byte]any{0: int64(801), 2: bagGUID}),
		event(t0, evAttachItemContainer, map[byte]any{0: int64(501), 1: []byte{2, 2}, 3: []int16{802}}),
		event(t0, evInventoryPutItem, map[byte]any{0: int64(802), 2: bagGUID}),
		// A container of an object that is no corpse nor loot chest (a vault): out.
		event(t0, evAttachItemContainer, map[byte]any{0: int64(999), 1: vaultGUID, 3: []int16{803}}),
		event(t0, evInventoryPutItem, map[byte]any{0: int64(803), 2: bagGUID}),
		// Someone else taking from the outpost chest, by its internal name.
		event(t0.Add(time.Second), evOtherGrabbedLoot,
			map[byte]any{0: int64(2), 1: "OUTPOST_CHEST_T6", 2: "Outro", 3: false, 4: int16(772), 5: int32(3)}),
	}
	b := run(r, msgs)
	if len(b.Loot) != 3 {
		t.Fatalf("loot = %+v, want 3", b.Loot)
	}
	want := []struct{ looter, source, item string }{
		{"Eu", "Baú de outpost", "T6_2H_LONGBOW_UNDEAD@2"},
		{"Eu", "Baú de castelo", "T7_MEAL_PIE"},
		{"Outro", "Baú de outpost", "T7_MEAL_PIE"},
	}
	for i, w := range want {
		l := b.Loot[i]
		if l.SourceKind != api.LootFromChest || l.LooterName != w.looter || l.SourceName != w.source || l.ItemID != w.item {
			t.Errorf("loot %d = %+v, want %+v", i, l, w)
		}
	}
}

func TestChestLabel(t *testing.T) {
	cases := map[string]string{
		"LOOTCHEST_REGULAR_01":   "Baú",
		"OUTPOST_CHEST":          "Baú de outpost",
		"castle_chest_t8":        "Baú de castelo",
		"AVALON_SMALL_SOLO_BASE": "Baú",
	}
	for name, want := range cases {
		if got := chestLabel(map[byte]any{3: name, 0: int64(1)}); got != want {
			t.Errorf("chestLabel(%q) = %q, want %q", name, got, want)
		}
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

// The victim's active spells go with the death: from evNewCharacter, then the
// last evCharacterEquipmentChanged; swap, potion and food are left out.
func TestDeathSpells(t *testing.T) {
	spells := func(v ...int16) []int16 { return append(v, -1, -1, -1, -1, -1, -1, 4467, 4336) }
	b := run(New(), []protocol.Message{
		event(t0, evNewCharacter, map[byte]any{0: int64(10), 1: "Morto", 43: spells(3297, 3311, 3337, 3963, 4068, 4118)}),
		event(t0, evEquipmentChanged, map[byte]any{0: int64(10), 7: spells(3297, 3305, 3337, 3963, 4068, -1)}),
		event(t0, evNewCharacter, map[byte]any{0: int64(11), 1: "Outro", 43: spells(-1, -1, -1, -1, -1, -1)}),
		event(t0, evDied, map[byte]any{1: int64(10), 2: "Morto", 9: int64(20), 10: "Matador"}),
		event(t0.Add(time.Second), evDied, map[byte]any{1: int64(11), 2: "Outro", 9: int64(20), 10: "Matador"}),
	})
	if len(b.Deaths) != 2 {
		t.Fatalf("deaths = %+v", b.Deaths)
	}
	want := []int{3297, 3305, 3337, 3963, 4068, -1}
	if got := b.Deaths[0].VictimSpells; !slices.Equal(got, want) {
		t.Errorf("spells = %v, want %v", got, want)
	}
	if b.Deaths[1].VictimSpells != nil {
		t.Errorf("no spell seen must go empty, got %v", b.Deaths[1].VictimSpells)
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

// The objects of the new map are decoded a few ms before the opJoin (its
// response comes in fragments): they stay; what is older is dropped.
func TestObjectsJustBeforeJoinStay(t *testing.T) {
	corpseGUID := []byte{1}
	joinAt := func(ts time.Time) protocol.Message {
		m := join(1, "Eu", "")
		m.Time = ts
		return m
	}
	for _, tc := range []struct {
		name   string
		before time.Duration
		want   int
	}{{"just before", 3 * time.Millisecond, 1}, {"old map", time.Minute, 0}} {
		b := run(New(), []protocol.Message{
			event(t0.Add(-tc.before), evNewLoot, map[byte]any{0: int64(700), 3: "Morto"}),
			event(t0.Add(-tc.before), evNewEquipmentItem, map[byte]any{0: int64(801), 1: int16(6463), 2: int16(1), 7: byte(4)}),
			joinAt(t0),
			event(t0.Add(time.Second), evAttachItemContainer, map[byte]any{0: int64(700), 1: corpseGUID, 3: []int16{801}}),
			event(t0.Add(time.Second), evInventoryPutItem, map[byte]any{0: int64(801), 2: []byte{2}}),
		})
		if len(b.Loot) != tc.want {
			t.Errorf("%s: loot = %+v, want %d", tc.name, b.Loot, tc.want)
		}
	}
}
