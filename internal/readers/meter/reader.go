// Package meter reads damage, healing and damage taken during a ZvZ.
//
// It sums evHealthUpdate and evHealthUpdates per named player and keeps one
// hash per game event, so a retransmitted event counts once here and the
// server can count it once across readers. Formats: docs/eventos-meter.md.
package meter

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"sort"
	"strconv"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// Game codes this reader uses (internal/codes keeps the names unexported).
const (
	opJoin          = 2
	evHealthUpdate  = 6
	evHealthUpdates = 7
	evNewCharacter  = 29
	evUpdateMoney   = 81
	evUpdateFame    = 82
	evNewMob        = 123
)

type player struct {
	name, guild string
	at          time.Time // when the name came (evNewCharacter, opJoin)
}

// joinGrace: the opJoin response is large and comes in fragments, so the
// evNewCharacter of the players already in the new map are decoded a few ms
// before it. A name seen this close before the opJoin belongs to the new map
// and stays.
const joinGrace = 3 * time.Second

type totals struct {
	name, guild                  string
	damage, healing, damageTaken float64
	// alias is the named totals pending ones moved to once the objectId got a
	// name: the hits recorded before that go with that name.
	alias *totals
}

// final follows the aliases to the totals that hold the name, if any.
func (t *totals) final() *totals {
	for t.alias != nil {
		t = t.alias
	}
	return t
}

// hitRec is one counted health change, sent golpe por golpe (ADR 0148 §1).
// causer and target are nil when that side is absent or a mob.
type hitRec struct {
	at, spell      int64
	delta          float64
	causer, target *totals
}

// Reader is the meter reader.
type Reader struct {
	// ItemName turns a game item index into its unique name
	// ("T8_2H_HOLYSTAFF@1"). Without it, no weapon is sent.
	ItemName func(index int) (string, bool)

	// weapons is the main weapon last seen per player name (evNewCharacter
	// [40][0], the mainhand slot of the equipment).
	weapons map[string]string

	// players maps the objectIds of the current map to players. The game
	// reuses objectIds per map, so it is cleared on every opJoin, except the
	// names that came just before it (joinGrace).
	players map[int64]player

	// pending keeps the totals of objectIds of the current map that have no
	// name yet: players already on screen when the reading started (their
	// evNewCharacter came before it) and mobs. They move to the name when an
	// evNewCharacter names the objectId later in the same map; what is left
	// is dropped on opJoin (mobs, players never named).
	pending map[int64]*totals
	// mobs are the objectIds of mobs in the current map (evNewMob): never a
	// player, so never pending.
	mobs map[int64]bool
	// self is the reader's own objectId: from opJoin, or, when the reading
	// started in the middle of a map, from evUpdateMoney/evUpdateFame [0],
	// which only the own player gets. Its pending totals go to the name of
	// the next opJoin (same character, new map).
	self      int64
	selfKnown bool

	seen   map[string]struct{}
	hits   []hitRec
	totals map[string]*totals
}

var _ protocol.Reader = (*Reader)(nil)

// New returns a meter reader.
func New() *Reader {
	return &Reader{
		players: map[int64]player{},
		pending: map[int64]*totals{},
		mobs:    map[int64]bool{},
		weapons: map[string]string{},
		seen:    map[string]struct{}{},
		totals:  map[string]*totals{},
	}
}

// Mode returns the session mode that turns this reader on.
func (*Reader) Mode() string { return api.ModeZvZ }

// Part says this is the meter part of the ZvZ (link "only=meter").
func (*Reader) Part() string { return api.PartMeter }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
	p := m.Params
	switch {
	case m.Kind == protocol.Response && m.Code == opJoin:
		var mine *totals
		if r.selfKnown {
			mine = r.pending[r.self]
		}
		kept := map[int64]player{}
		for id, pl := range r.players {
			if !pl.at.IsZero() && m.Time.Sub(pl.at) <= joinGrace && !(r.selfKnown && id == r.self) {
				kept[id] = pl
			}
		}
		r.players = kept
		r.pending = map[int64]*totals{}
		r.mobs = map[int64]bool{}
		r.selfKnown = false
		if id, ok := intParam(p, 0); ok {
			r.self, r.selfKnown = id, true
			r.name(id, strParam(p, 2), strParam(p, 58), m.Time)
			if me, named := r.players[id]; named && mine != nil {
				r.addPending(r.player(me), mine)
			}
		}
	case m.Kind != protocol.Event:
	case m.Code == evNewMob:
		if id, ok := intParam(p, 0); ok {
			r.mobs[id] = true
		}
	case m.Code == evUpdateMoney || m.Code == evUpdateFame:
		if id, ok := intParam(p, 0); ok && !r.selfKnown {
			r.self, r.selfKnown = id, true
		}
	case m.Code == evNewCharacter:
		if id, ok := intParam(p, 0); ok {
			r.name(id, strParam(p, 1), strParam(p, 8), m.Time)
		}
		r.weapon(strParam(p, 1), listParam(p, 40))
	case m.Code == evHealthUpdate:
		target, ok := intParam(p, 0)
		if !ok {
			return
		}
		at, _ := intParam(p, 1)
		delta, _ := floatParam(p, 2)
		causer, hasCauser := intParam(p, 6)
		spell, _ := intParam(p, 7)
		r.change(target, at, delta, causer, hasCauser, spell)
	case m.Code == evHealthUpdates:
		// Several changes on the same target; [1], [2], [6] and [7] are parallel lists.
		target, ok := intParam(p, 0)
		if !ok {
			return
		}
		at, deltas, causers, spells := listParam(p, 1), listParam(p, 2), listParam(p, 6), listParam(p, 7)
		for i, d := range deltas {
			r.change(target, int64(at.at(i)), d, int64(causers.at(i)), i < len(causers), int64(spells.at(i)))
		}
	}
}

// weapon keeps the mainhand of a player's equipment ([40]: mainhand, offhand,
// head, armor, shoes, bag, cape, mount, ...; 0 when empty).
func (r *Reader) weapon(name string, equipment nums) {
	if name == "" || r.ItemName == nil || len(equipment) == 0 || equipment[0] <= 0 {
		return
	}
	if id, ok := r.ItemName(int(equipment[0])); ok {
		r.weapons[name] = id
	}
}

func (r *Reader) name(id int64, name, guild string, at time.Time) {
	if name == "" {
		return
	}
	p := player{name: name, guild: guild, at: at}
	r.players[id] = p
	if t := r.pending[id]; t != nil {
		r.addPending(r.player(p), t)
		delete(r.pending, id)
	}
}

// addPending moves the pending totals o to the named t; the hits of o go with t's name.
func (r *Reader) addPending(t, o *totals) {
	t.damage += o.damage
	t.healing += o.healing
	t.damageTaken += o.damageTaken
	o.alias = t
}

// change applies one health change: delta < 0 is damage, > 0 is healing.
// at is the server time in ms, the same for every reader in the map, so it
// tells a retransmission (same at) from a new hit with the same value.
func (r *Reader) change(target, at int64, delta float64, causer int64, hasCauser bool, spell int64) {
	if delta == 0 {
		return
	}
	// An objectId with no name yet still counts, in pending, until a name comes.
	tp := r.players[target]
	var cp player
	if hasCauser {
		cp = r.players[causer]
	}
	causerOK := hasCauser && !r.mobs[causer]
	dealt := causerOK && delta < 0 && causer != target
	healed := causerOK && delta > 0
	taken := delta < 0 && !r.mobs[target]
	if !dealt && !healed && !taken {
		return
	}

	// A retransmission repeats the server time: counted once.
	key := fmt.Sprintf("%s|%s|%d|%g|%d", label(target, tp, true), label(causer, cp, hasCauser), spell, delta, at)
	if _, dup := r.seen[key]; dup {
		return
	}
	r.seen[key] = struct{}{}

	h := hitRec{at: at, spell: spell, delta: delta}
	if causerOK {
		h.causer = r.of(causer, cp)
	}
	if !r.mobs[target] {
		h.target = r.of(target, tp)
	}
	if dealt {
		h.causer.damage -= delta
	}
	if healed {
		h.causer.healing += delta
	}
	if taken {
		h.target.damageTaken -= delta
	}
	r.hits = append(r.hits, h)
}

// of returns the totals of objectId id: the player's when named, otherwise
// the pending ones of the objectId.
func (r *Reader) of(id int64, p player) *totals {
	if p.name != "" {
		return r.player(p)
	}
	t := r.pending[id]
	if t == nil {
		t = &totals{}
		r.pending[id] = t
	}
	return t
}

func label(id int64, p player, present bool) string {
	switch {
	case !present:
		return ""
	case p.name != "":
		return p.name
	}
	return fmt.Sprintf("#%d", id)
}

func (r *Reader) player(p player) *totals {
	t := r.totals[p.name]
	if t == nil {
		t = &totals{name: p.name}
		r.totals[p.name] = t
	}
	if p.guild != "" {
		t.guild = p.guild
	}
	return t
}

// Contribute adds the meter part to the batch: the totals and, except in a
// preview (the live heartbeat), every hit with a named side (ADR 0148 §1).
func (r *Reader) Contribute(b *api.Batch) {
	m := &api.Meter{Players: []api.MeterPlayer{}}
	for name, t := range r.totals {
		m.Players = append(m.Players, api.MeterPlayer{
			Name:         name,
			GuildName:    t.guild,
			WeaponItemID: r.weapons[name],
			Damage:       int64(math.Round(t.damage)),
			Healing:      int64(math.Round(t.healing)),
			DamageTaken:  int64(math.Round(t.damageTaken)),
		})
	}
	sort.Slice(m.Players, func(i, j int) bool { return m.Players[i].Name < m.Players[j].Name })
	if !b.Preview {
		m.Hits = r.hitColumns(m.Players)
	}
	b.Meter = m
}

// hitColumns lays the hits out in columns, by server time: names come from
// the players (index in Names), -1 for a side with no name.
func (r *Reader) hitColumns(players []api.MeterPlayer) *api.MeterHits {
	out := &api.MeterHits{Names: []api.MeterName{}, At: []int64{}, Causer: []int{}, Target: []int{}, Spell: []int64{}, Delta: []json.Number{}}
	index := map[string]int{}
	for _, p := range players {
		index[p.Name] = len(out.Names)
		out.Names = append(out.Names, api.MeterName{Name: p.Name, GuildName: p.GuildName, WeaponItemID: p.WeaponItemID})
	}
	side := func(t *totals) int {
		if t == nil {
			return -1
		}
		if i, ok := index[t.final().name]; ok && t.final().name != "" {
			return i
		}
		return -1
	}
	hits := slices.Clone(r.hits)
	sort.SliceStable(hits, func(i, j int) bool { return hits[i].at < hits[j].at })
	prev := int64(0)
	for _, h := range hits {
		c, t := side(h.causer), side(h.target)
		if c < 0 && t < 0 {
			continue
		}
		out.At = append(out.At, h.at-prev)
		prev = h.at
		out.Causer = append(out.Causer, c)
		out.Target = append(out.Target, t)
		out.Spell = append(out.Spell, h.spell)
		out.Delta = append(out.Delta, json.Number(strconv.FormatFloat(h.delta, 'g', -1, 32)))
	}
	return out
}
