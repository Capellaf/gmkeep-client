package meter

import (
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

func castHit(target, caster int64, spell int16) protocol.Message {
	return protocol.Message{Kind: protocol.Event, Code: evCastHit, Params: map[byte]any{0: target, 1: caster, 2: spell, 3: byte(1), 4: byte(0)}}
}

func castHits(target int64, casters []int32, spells []byte) protocol.Message {
	return protocol.Message{Kind: protocol.Event, Code: evCastHits, Params: map[byte]any{0: target, 1: casters, 2: spells}}
}

func allied(id int64, name, guild, alliance string) protocol.Message {
	m := character(id, name, guild)
	m.Params[51] = alliance
	return m
}

// Effect hits get the server time of the last health change plus the PC
// time since then, both sides named; self, mobs and hits before any server
// time are left out (ADR 0154 §1).
func TestEffectsWithServerTime(t *testing.T) {
	mob := protocol.Message{Kind: protocol.Event, Code: evNewMob, Params: map[byte]any{0: int64(9)}}
	m := run([]protocol.Message{
		at(allied(1, "Ana", "Nossa", "NS"), t0),
		at(allied(2, "Rex", "Outra", "OT"), t0),
		at(mob, t0),
		at(castHit(2, 1, 2873), t0), // before any server time: dropped
		at(hit(2, 1, -100, 50_000), t0.Add(time.Second)),
		at(castHit(2, 1, 2873), t0.Add(1250*time.Millisecond)),
		at(castHits(2, []int32{1, 1}, []byte{81, 207}), t0.Add(3*time.Second)),
		at(castHit(1, 1, 5), t0.Add(4*time.Second)), // self
		at(castHit(9, 1, 5), t0.Add(4*time.Second)), // mob
	})
	e := m.Effects
	if e == nil {
		t.Fatal("no effects")
	}
	if len(e.At) != 3 {
		t.Fatalf("effects = %d, want 3", len(e.At))
	}
	if e.At[0] != 50_250 || e.At[1] != 1_750 || e.At[2] != 0 {
		t.Errorf("at = %v, want [50250 1750 0]", e.At)
	}
	if e.Spell[0] != 2873 || e.Spell[1] != 81 || e.Spell[2] != 207 {
		t.Errorf("spell = %v", e.Spell)
	}
	ana, rex := e.Names[e.Caster[0]], e.Names[e.Target[0]]
	if ana.Name != "Ana" || ana.AllianceTag != "NS" || rex.Name != "Rex" || rex.GuildName != "Outra" {
		t.Errorf("names = %+v %+v", ana, rex)
	}
}

func TestEmptyReadingHasNoEffects(t *testing.T) {
	if run(nil).Effects != nil {
		t.Error("an empty reading has effects")
	}
}
