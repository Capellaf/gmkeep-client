// Package meter reads damage, healing and damage taken during a ZvZ.
//
// It sums evHealthUpdate and evHealthUpdates per named player and keeps one
// hash per game event, so a retransmitted event counts once here and the
// server can count it once across readers. Formats: docs/eventos-meter.md.
package meter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"sort"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// Game codes this reader uses (internal/codes keeps the names unexported).
const (
	opJoin          = 2
	evHealthUpdate  = 6
	evHealthUpdates = 7
	evNewCharacter  = 29
)

type player struct{ name, guild string }

type totals struct {
	guild, weapon                string
	damage, healing, damageTaken float64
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
	// reuses objectIds per map, so it is cleared on every opJoin.
	players map[int64]player
	seen    map[string]struct{}
	hashes  []string
	totals  map[string]*totals
}

var _ protocol.Reader = (*Reader)(nil)

// New returns a meter reader.
func New() *Reader {
	return &Reader{
		players: map[int64]player{},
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
		r.players = map[int64]player{}
		if id, ok := intParam(p, 0); ok {
			r.name(id, strParam(p, 2), strParam(p, 58))
		}
	case m.Kind != protocol.Event:
	case m.Code == evNewCharacter:
		if id, ok := intParam(p, 0); ok {
			r.name(id, strParam(p, 1), strParam(p, 8))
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

func (r *Reader) name(id int64, name, guild string) {
	if name != "" {
		r.players[id] = player{name: name, guild: guild}
	}
}

// change applies one health change: delta < 0 is damage, > 0 is healing.
// at is the server time in ms, the same for every reader in the map, so it
// tells a retransmission (same at) from a new hit with the same value.
func (r *Reader) change(target, at int64, delta float64, causer int64, hasCauser bool, spell int64) {
	if delta == 0 {
		return
	}
	tp, targetKnown := r.players[target]
	var cp player
	causerKnown := false
	if hasCauser {
		cp, causerKnown = r.players[causer]
	}
	dealt := causerKnown && delta < 0 && causer != target
	healed := causerKnown && delta > 0
	taken := targetKnown && delta < 0
	if !dealt && !healed && !taken {
		return
	}

	// Names stand for objectIds so another reader gets the same hash.
	key := fmt.Sprintf("%s|%s|%d|%g|%d", label(target, tp, true), label(causer, cp, hasCauser), spell, delta, at)
	sum := sha256.Sum256([]byte(key))
	h := hex.EncodeToString(sum[:])
	if _, dup := r.seen[h]; dup {
		return
	}
	r.seen[h] = struct{}{}
	r.hashes = append(r.hashes, h)

	if dealt {
		r.player(cp).damage -= delta
	}
	if healed {
		r.player(cp).healing += delta
	}
	if taken {
		r.player(tp).damageTaken -= delta
	}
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
		t = &totals{}
		r.totals[p.name] = t
	}
	if p.guild != "" {
		t.guild = p.guild
	}
	return t
}

// Contribute adds the meter part to the batch.
func (r *Reader) Contribute(b *api.Batch) {
	m := &api.Meter{Players: []api.MeterPlayer{}, EventsHashes: append([]string{}, r.hashes...)}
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
	sort.Strings(m.EventsHashes)
	b.Meter = m
}
