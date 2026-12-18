// Package season reads the guild season window (GMKeep ADR 0235 §5): the
// points by source (opGetGvgSeasonContributionByActivity) and the rank
// (opGetGvgSeasonRank), both answers the game sends when the window opens.
package season

import (
	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/readers/account"
)

// Reader keeps the latest season read until Take.
type Reader struct {
	cur   *api.Season
	rank  *int
	dirty bool
}

// New returns a season reader.
func New() *Reader { return &Reader{} }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
	if m.Kind != protocol.Response {
		return
	}
	switch m.OperationName() {
	case "opGetGvgSeasonContributionByActivity":
		r.contribution(m)
	case "opGetGvgSeasonRank":
		// [0] rank, [1] points.
		if v, ok := asInt(m.Params[0]); ok && v > 0 {
			rank := v
			r.rank = &rank
			if r.cur != nil {
				r.cur.Rank, r.dirty = r.rank, true
			}
		}
	}
}

// contribution: [0] season, [3] total, [4] source names, [5] points per source.
func (r *Reader) contribution(m protocol.Message) {
	season, ok1 := asInt(m.Params[0])
	total, ok2 := asInt(m.Params[3])
	names, _ := m.Params[4].([]string)
	points, ok3 := account.Ints(m.Params[5])
	if !ok1 || !ok2 || !ok3 || len(names) != len(points) || season <= 0 {
		return
	}
	by := make(map[string]int, len(names))
	for i, n := range names {
		by[n] += points[i]
	}
	r.cur = &api.Season{Season: season, Points: total, Rank: r.rank, BySource: by, ReadAt: m.Time.UTC()}
	r.dirty = true
}

// Take returns the read to send, once per change.
func (r *Reader) Take() (api.Season, bool) {
	if !r.dirty || r.cur == nil {
		return api.Season{}, false
	}
	return *r.cur, true
}

// Done marks the read as sent.
func (r *Reader) Done() { r.dirty = false }

func asInt(v any) (int, bool) {
	switch x := v.(type) {
	case int16:
		return int(x), true
	case int32:
		return int(x), true
	case int64:
		return int(x), true
	case byte:
		return int(x), true
	}
	return 0, false
}
