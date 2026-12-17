package meter

import (
	"testing"

	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

func TestHealthMaxAndCasts(t *testing.T) {
	ev := func(code uint16, p map[byte]any) protocol.Message {
		return protocol.Message{Kind: protocol.Event, Code: code, Params: p}
	}
	msgs := []protocol.Message{
		join(1, "Eu", "G"),
		ev(evNewCharacter, map[byte]any{0: int64(2), 1: "Outro", 8: "H", 22: float32(3000), 23: float32(3200)}),
		ev(evHealthUpdate, map[byte]any{0: int64(2), 1: int32(1000), 2: float32(-500), 3: float32(2700), 6: int64(1), 7: int16(10)}),
		ev(evRegenHealth, map[byte]any{0: int64(1), 2: float32(2500), 3: float32(2900)}),
		ev(evCastStart, map[byte]any{0: int64(2), 2: []float32{10.4, -20.6}, 5: int16(77)}),
		ev(evCastCancel, map[byte]any{0: int64(2)}),
		ev(evCastSpell, map[byte]any{0: int64(1), 2: []float32{1, 2}, 3: int16(88)}),
		ev(evCastSpell, map[byte]any{0: int64(99), 2: []float32{1, 2}, 3: int16(88)}), // never named: left out
	}
	m := run(msgs)
	if m.Hits == nil || len(m.Hits.HP) != 1 || m.Hits.HP[0] != 2700 {
		t.Fatalf("hp after the hit: %+v", m.Hits)
	}
	max := map[string]int64{}
	for _, n := range m.Hits.Names {
		max[n.Name] = n.MaxHP
	}
	if max["Outro"] != 3200 || max["Eu"] != 2900 {
		t.Errorf("max health %v", max)
	}
	c := m.Casts
	if c == nil || len(c.At) != 3 {
		t.Fatalf("casts %+v", c)
	}
	if c.Kind[0] != castStart || c.Spell[0] != 77 || c.X[0] != 10 || c.Y[0] != -21 {
		t.Errorf("start %+v", c)
	}
	if c.Kind[1] != castCancel || c.Spell[1] != -1 || c.Kind[2] != castDone || c.Spell[2] != 88 {
		t.Errorf("cancel and done %+v", c)
	}
	if m.Players[c.Who[2]].Name != "Eu" {
		t.Errorf("who %v", c.Who)
	}
}
