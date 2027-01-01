package meter

import (
	"sort"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// guid is the 16-byte character id the party events use.
type guid [16]byte

// partySpan is a stretch of time a character was in the reader's party, in PC
// time; a zero to means still in it.
type partySpan struct {
	who      guid
	from, to time.Time
}

// party follows who is in the reader's party (docs/eventos-meter.md). The game
// never sends the whole list: on each map it lists the members already there,
// and the others show up as they get a role flag. A member first seen that way
// was in the party since it began, or since the reading did.
type party struct {
	names map[guid]string
	self  guid
	start time.Time
	open  map[guid]int // index in spans
	spans []partySpan
}

func newParty() party {
	return party{names: map[guid]string{}, open: map[guid]int{}}
}

func (pt *party) handle(m protocol.Message) {
	p := m.Params
	if pt.start.IsZero() {
		pt.start = m.Time
	}
	switch {
	case m.Kind == protocol.Response && m.Code == opJoin:
		if g, ok := guidParam(p, 1); ok {
			pt.self = g
			pt.named(g, strParam(p, 2))
		}
	case m.Kind != protocol.Event:
	case m.Code == evNewCharacter:
		if g, ok := guidParam(p, 7); ok {
			pt.named(g, strParam(p, 1))
		}
	case m.Code == evPartyJoined, m.Code == evPartyDisbanded:
		pt.end(m.Time)
	case m.Code == evPartyPlayerJoined:
		if g, ok := guidParam(p, 1); ok {
			pt.named(g, strParam(p, 2))
			pt.in(g, m.Time)
		}
	case m.Code == evPartyPlayerLeft:
		g, ok := guidParam(p, 1)
		if !ok {
			return
		}
		if g == pt.self {
			pt.end(m.Time)
			return
		}
		pt.out(g, m.Time)
	case m.Code == evPartyInCluster:
		b, _ := p[0].([]byte)
		for ; len(b) >= 16; b = b[16:] {
			pt.in(guid(b[:16]), pt.start)
		}
	case m.Code == evPartySetRoleFlag:
		if g, ok := guidParam(p, 1); ok {
			pt.in(g, pt.start)
		}
	}
}

func (pt *party) named(g guid, name string) {
	if name != "" {
		pt.names[g] = name
	}
}

// in opens the stretch of g, never before the end of an earlier one.
func (pt *party) in(g guid, from time.Time) {
	if _, ok := pt.open[g]; ok {
		return
	}
	for _, s := range pt.spans {
		if s.who == g && s.to.After(from) {
			from = s.to
		}
	}
	pt.open[g] = len(pt.spans)
	pt.spans = append(pt.spans, partySpan{who: g, from: from})
}

func (pt *party) out(g guid, at time.Time) {
	if i, ok := pt.open[g]; ok {
		pt.spans[i].to = at
		delete(pt.open, g)
	}
}

// end closes the party: the reader left it, it was disbanded or another began.
func (pt *party) end(at time.Time) {
	for g := range pt.open {
		pt.out(g, at)
	}
	pt.start = at
}

func guidParam(p map[byte]any, k byte) (guid, bool) {
	b, _ := p[k].([]byte)
	if len(b) != 16 {
		return guid{}, false
	}
	return guid(b), true
}

// partyColumns lays out who was in the reader's party and when, in the same
// columns as the presence. Members the reading never named are left out. Nil
// when the reader had no party, so an old app sees nothing new.
func (r *Reader) partyColumns(players []api.MeterPlayer) *api.MeterPresence {
	if !r.clockOK {
		return nil
	}
	index := map[string]int{}
	for i, p := range players {
		index[p.Name] = i
	}
	type row struct {
		who      int
		from, to int64
	}
	var rows []row
	for _, s := range r.party.spans {
		i, ok := index[r.party.names[s.who]]
		if !ok {
			continue
		}
		to := s.to
		if to.IsZero() {
			to = r.last
		}
		rows = append(rows, row{who: i, from: r.server(s.from), to: r.server(to)})
	}
	if len(rows) == 0 {
		return nil
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].from != rows[j].from {
			return rows[i].from < rows[j].from
		}
		return rows[i].who < rows[j].who
	})
	out := &api.MeterPresence{Who: []int{}, From: []int64{}, Len: []int64{}}
	prev := int64(0)
	for _, s := range rows {
		out.Who = append(out.Who, s.who)
		out.From = append(out.From, s.from-prev)
		prev = s.from
		out.Len = append(out.Len, s.to-s.from)
	}
	return out
}
