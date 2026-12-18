package account

import (
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

var at = time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)

func board(levels []byte) protocol.Message {
	return protocol.Message{Time: at, Kind: protocol.Event, Code: 150, Params: map[byte]any{
		1: []int16{693, 601}, 2: []int16{6, 7}, 3: levels,
	}}
}

func TestReadsTheBoardOncePerChange(t *testing.T) {
	r := New()
	r.Handle(board([]byte{38, 2}))
	a, ok := r.Take()
	if !ok || a.Board == nil || a.Board.Levels[0] != 38 || a.Board.Completed[0] != 693 || a.Assets != nil {
		t.Fatalf("take = %+v %v", a, ok)
	}
	r.Done(a)
	// Same board at the next zone change: nothing to send.
	r.Handle(board([]byte{38, 2}))
	if _, ok := r.Take(); ok {
		t.Fatal("unchanged board taken again")
	}
	r.Handle(board([]byte{39, 2}))
	if a, ok := r.Take(); !ok || a.Board.Levels[0] != 39 {
		t.Fatalf("changed board = %+v %v", a, ok)
	}
}

func TestReadsTheBanks(t *testing.T) {
	r := New()
	r.Handle(protocol.Message{Time: at, Kind: protocol.Response, Code: 520, Params: map[byte]any{
		2: []string{"1001", "1339"},
		4: []int16{48, 306},
		5: []int64{70125639782, 198094805404},
		8: []string{" ", "BLACKBANK-1339"},
	}})
	a, ok := r.Take()
	if !ok || a.Assets == nil || len(a.Assets.Banks) != 2 {
		t.Fatalf("take = %+v %v", a, ok)
	}
	if b := a.Assets.Banks[1]; b.Name != "BLACKBANK-1339" || b.Items != 306 || b.Value != 19809480 {
		t.Fatalf("bank = %+v", b)
	}
	if a.Assets.Banks[0].Name != "" {
		t.Fatalf("blank name kept: %q", a.Assets.Banks[0].Name)
	}
}
