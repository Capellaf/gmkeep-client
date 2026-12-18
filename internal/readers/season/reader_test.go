package season

import (
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// The window of 17/12 (LUPICAL): 33 660 points, #103; the sources add up to the total.
func TestReadsTheSeasonWindow(t *testing.T) {
	r := New()
	at := time.Date(2026, 12, 17, 22, 35, 0, 0, time.UTC)
	r.Handle(protocol.Message{Time: at, Kind: protocol.Response, Code: 447, Params: map[byte]any{
		0: int32(36), 3: int64(33660),
		4: []string{"AllianceShareGain", "AllianceShareLoss", "MightCategoryLevelUp@PVE"},
		5: []int32{1555, -2149, 34254},
	}})
	r.Handle(protocol.Message{Time: at, Kind: protocol.Response, Code: 152, Params: map[byte]any{0: int32(103), 1: int64(33660)}})
	s, ok := r.Take()
	if !ok || s.Season != 36 || s.Points != 33660 || s.Rank == nil || *s.Rank != 103 {
		t.Fatalf("take = %+v %v", s, ok)
	}
	if s.BySource["AllianceShareLoss"] != -2149 {
		t.Fatalf("sources = %v", s.BySource)
	}
	r.Done()
	if _, ok := r.Take(); ok {
		t.Fatal("taken twice")
	}
}
