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
	evCastHit       = 21
	evCastHits      = 22
	evLeave         = 1
	evNewCharacter  = 29
	evEquipment     = 90 // evCharacterEquipmentChanged
	evUpdateMoney   = 81
	evUpdateFame    = 82
	evNewMob        = 123
	evCastStart     = 14
	evCastCancel    = 16
	evCastSpell     = 19
	evRegenHealth   = 91 // evRegenerationHealthChanged
)

// Cast kinds sent in meter.casts (0.11.0, ADR 0218 §7).
const (
	castStart  = 0
	castDone   = 1
	castCancel = 2
)

type player struct {
	name, guild, alliance string
	at                    time.Time // when the name came (evNewCharacter, opJoin)
}

// joinGrace: the opJoin response is large and comes in fragments, so the
// evNewCharacter of the players already in the new map are decoded a few ms
// before it. A name seen this close before the opJoin belongs to the new map
// and stays.
const joinGrace = 3 * time.Second

type totals struct {
	name, guild, alliance        string
	damage, healing, damageTaken float64
	healingEff                   float64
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
// causer and target are nil when that side is absent or a mob. eff is the
// part of a heal that raised the target's health (the rest is overheal, ADR
// 0158 §2.1); for damage, and when the health before is unknown, it is delta.
type hitRec struct {
	at, spell      int64
	delta, eff     float64
	causer, target *totals
	// hp is the target's health after the hit (evHealthUpdate [3]); 0 when
	// unknown (evHealthUpdates, 0.11.0, ADR 0218 §7).
	hp float64
}

// castRec is one cast of a player (0.11.0, ADR 0218 §7): start, done or
// cancelled, with where it went (x, y; zero when unknown).
type castRec struct {
	at, spell int64
	kind      int
	x, y      float64
	caster    *totals
}

// span is a stretch of time a player was in this reader's range, in PC time
// (ADR 0158 §2.1): from evNewCharacter (or the opJoin of the own player) to
// evLeave or the next map.
type span struct {
	name     string
	from, to int64 // estimated server time, ms
}

// Reader is the meter reader.
type Reader struct {
	// ItemName turns a game item index into its unique name
	// ("T8_2H_HOLYSTAFF@1"). Without it, no weapon is sent.
	ItemName func(index int) (string, bool)

	// weapons is the main weapon last seen per player name (evNewCharacter
	// [40][0], the mainhand slot of the equipment).
	weapons map[string]string
	// used counts, per player name, the actions (damage, heals, effects,
	// casts) done with each weapon held at the time. The weapon sent is the
	// most used one, not the last seen: a player who swaps weapons after the
	// fight, in front of a reader still reading, keeps the fight's weapon.
	used map[string]map[string]int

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

	// health is the last known health of each objectId of the current map
	// (evHealthUpdate [3]), to tell the effective part of a heal.
	health map[int64]float64
	// inRange holds, per objectId of the current map, the PC time it came into
	// range; spans are the closed stretches.
	inRange map[int64]time.Time
	spans   []span
	last    time.Time

	// effects are the spell effects one player put on another (evCastHit,
	// evCastHits), for control and debuffs (ADR 0154 §1).
	effects []effectRec
	// casts are the casts of players (evCastStart, evCastSpell, evCastCancel).
	casts []castRec
	// maxHP is the largest maximum health seen per objectId of the current map
	// (evNewCharacter [23], evRegenerationHealthChanged [3]); maxByName keeps
	// it by name once named (0.11.0).
	maxHP     map[int64]float64
	maxByName map[string]float64
	// The hit events have no server time: it is the last server time of a
	// health change plus the PC time since then, so readers in the same map
	// agree within a few tens of ms.
	clockServer int64
	clockLocal  time.Time
	clockOK     bool
}

// effectRec is one effect hit: at is the estimated server time in ms.
type effectRec struct {
	at, spell      int64
	caster, target *totals
}

var _ protocol.Reader = (*Reader)(nil)

// New returns a meter reader.
func New() *Reader {
	return &Reader{
		players:   map[int64]player{},
		pending:   map[int64]*totals{},
		mobs:      map[int64]bool{},
		weapons:   map[string]string{},
		used:      map[string]map[string]int{},
		seen:      map[string]struct{}{},
		totals:    map[string]*totals{},
		health:    map[int64]float64{},
		inRange:   map[int64]time.Time{},
		maxHP:     map[int64]float64{},
		maxByName: map[string]float64{},
	}
}

// Mode returns the session mode that turns this reader on.
func (*Reader) Mode() string { return api.ModeZvZ }

// Part says this is the meter part of the ZvZ (link "only=meter").
func (*Reader) Part() string { return api.PartMeter }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
	p := m.Params
	if m.Time.After(r.last) {
		r.last = m.Time
	}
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
		// Who was in range in the old map leaves it; those named just before
		// the opJoin are already in the new one.
		for id := range r.inRange {
			if _, stays := kept[id]; !stays {
				r.leave(id, m.Time)
			}
		}
		r.players = kept
		r.pending = map[int64]*totals{}
		r.mobs = map[int64]bool{}
		r.health = map[int64]float64{}
		r.maxHP = map[int64]float64{}
		r.selfKnown = false
		if id, ok := intParam(p, 0); ok {
			r.self, r.selfKnown = id, true
			r.name(id, strParam(p, 2), strParam(p, 58), strParam(p, 79), m.Time)
			r.enter(id, m.Time)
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
			r.name(id, strParam(p, 1), strParam(p, 8), strParam(p, 51), m.Time)
			r.enter(id, m.Time)
			if mx, ok := floatParam(p, 23); ok {
				r.maxHealth(id, mx)
			}
		}
		r.weapon(strParam(p, 1), listParam(p, 40))
	case m.Code == evLeave:
		if id, ok := intParam(p, 0); ok && !(r.selfKnown && id == r.self) {
			r.leave(id, m.Time)
		}
	case m.Code == evEquipment:
		// [0] objectId, [2] equipment (mainhand first): the only weapon the
		// reader gets of the own player (ADR 0158 §2.1).
		if id, ok := intParam(p, 0); ok {
			if pl, named := r.players[id]; named {
				r.weapon(pl.name, listParam(p, 2))
			}
		}
	case m.Code == evHealthUpdate:
		target, ok := intParam(p, 0)
		if !ok {
			return
		}
		at, _ := intParam(p, 1)
		r.tick(at, m.Time)
		delta, _ := floatParam(p, 2)
		health, hasHealth := floatParam(p, 3)
		eff := r.effective(target, delta, health, hasHealth)
		causer, hasCauser := intParam(p, 6)
		spell, _ := intParam(p, 7)
		hp := 0.0
		if hasHealth && health > 0 {
			hp = health
			r.maxHealth(target, health)
		}
		r.change(target, at, delta, eff, causer, hasCauser, spell, hp)
	case m.Code == evHealthUpdates:
		// Several changes on the same target; [1], [2], [6] and [7] are parallel lists.
		target, ok := intParam(p, 0)
		if !ok {
			return
		}
		at, deltas, causers, spells := listParam(p, 1), listParam(p, 2), listParam(p, 6), listParam(p, 7)
		if len(at) > 0 {
			r.tick(int64(at[len(at)-1]), m.Time)
		}
		// [3] comes as zeros here: the health after each change is unknown.
		for i, d := range deltas {
			eff := r.effective(target, d, 0, false)
			r.change(target, int64(at.at(i)), d, eff, int64(causers.at(i)), i < len(causers), int64(spells.at(i)), 0)
		}
	case m.Code == evRegenHealth:
		// [0] objectId, [2] health, [3] maximum health.
		if id, ok := intParam(p, 0); ok {
			if mx, ok := floatParam(p, 3); ok {
				r.maxHealth(id, mx)
			}
		}
	case m.Code == evCastStart:
		// [0] caster, [2] position, [5] spell index.
		if id, ok := intParam(p, 0); ok {
			spell, _ := intParam(p, 5)
			r.cast(m.Time, id, spell, castStart, listParam(p, 2))
		}
	case m.Code == evCastSpell:
		// [0] caster, [2] position, [3] spell index.
		if id, ok := intParam(p, 0); ok {
			spell, _ := intParam(p, 3)
			r.cast(m.Time, id, spell, castDone, listParam(p, 2))
		}
	case m.Code == evCastCancel:
		// [0] caster; the spell is not sent.
		if id, ok := intParam(p, 0); ok {
			r.cast(m.Time, id, -1, castCancel, nil)
		}
	case m.Code == evCastHit:
		// [0] target, [1] caster, [2] spell index (docs/eventos-meter.md).
		target, okT := intParam(p, 0)
		caster, okC := intParam(p, 1)
		spell, okS := intParam(p, 2)
		if okT && okC && okS {
			r.effect(m.Time, target, caster, spell)
		}
	case m.Code == evCastHits:
		// One target, parallel lists of casters and spells.
		target, ok := intParam(p, 0)
		if !ok {
			return
		}
		casters, spells := listParam(p, 1), listParam(p, 2)
		for i, c := range casters {
			if i < len(spells) {
				r.effect(m.Time, target, int64(c), int64(spells[i]))
			}
		}
	}
}

// effective returns the part of a heal that raised the target's health (the
// rest is overheal), from the health before and after it (evHealthUpdate [3]),
// and keeps the health for the next change. Damage, and a heal whose health
// before or after is unknown, count whole.
func (r *Reader) effective(target int64, delta, health float64, hasHealth bool) float64 {
	before, known := r.health[target]
	if hasHealth && health > 0 {
		r.health[target] = health
	} else {
		delete(r.health, target)
		known = false
	}
	if delta <= 0 || !known {
		return delta
	}
	return math.Max(0, math.Min(delta, health-before))
}

// enter notes that objectId id came into range at local (presence, ADR 0158 §2.1).
func (r *Reader) enter(id int64, local time.Time) {
	if _, in := r.inRange[id]; !in {
		r.inRange[id] = local
	}
}

// leave closes the stretch of objectId id in range, on the server clock. A
// stretch before the first server time of the session is dropped.
func (r *Reader) leave(id int64, local time.Time) {
	from, in := r.inRange[id]
	if !in {
		return
	}
	delete(r.inRange, id)
	pl, named := r.players[id]
	if !named || !r.clockOK {
		return
	}
	r.spans = append(r.spans, span{name: pl.name, from: r.server(from), to: r.server(local)})
}

func (r *Reader) server(local time.Time) int64 {
	return r.clockServer + local.Sub(r.clockLocal).Milliseconds()
}

// tick keeps the server time of the latest health change and when it came.
func (r *Reader) tick(server int64, local time.Time) {
	if server <= 0 {
		return
	}
	r.clockServer, r.clockLocal, r.clockOK = server, local, true
}

// effect records a spell effect one player put on another. The app decides
// what counts (control, debuffs, enemies only); here only self and mobs are
// left out, and hits before the first server time of the map.
func (r *Reader) effect(local time.Time, target, caster, spell int64) {
	if caster == target || r.mobs[caster] || r.mobs[target] || !r.clockOK {
		return
	}
	at := r.server(local)
	r.use(r.players[caster])
	r.effects = append(r.effects, effectRec{
		at:     at,
		spell:  spell,
		caster: r.of(caster, r.players[caster]),
		target: r.of(target, r.players[target]),
	})
}

// maxHealth keeps the largest maximum health seen for objectId id.
func (r *Reader) maxHealth(id int64, mx float64) {
	if mx <= 0 || r.mobs[id] {
		return
	}
	if mx > r.maxHP[id] {
		r.maxHP[id] = mx
	}
	if pl, named := r.players[id]; named && mx > r.maxByName[pl.name] {
		r.maxByName[pl.name] = mx
	}
}

// cast records one cast of a player (ADR 0218 §7); mobs, and casts before the
// first server time of the map, are left out.
func (r *Reader) cast(local time.Time, caster, spell int64, kind int, pos nums) {
	if r.mobs[caster] || !r.clockOK {
		return
	}
	r.use(r.players[caster])
	r.casts = append(r.casts, castRec{
		at:     r.server(local),
		spell:  spell,
		kind:   kind,
		x:      pos.at(0),
		y:      pos.at(1),
		caster: r.of(caster, r.players[caster]),
	})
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

// use counts one action of player p with the weapon they hold now.
func (r *Reader) use(p player) {
	w := r.weapons[p.name]
	if p.name == "" || w == "" {
		return
	}
	n := r.used[p.name]
	if n == nil {
		n = map[string]int{}
		r.used[p.name] = n
	}
	n[w]++
}

// mainWeapon is the weapon player name used the most in this reading; with
// no action under a known weapon, the last one seen. A tie keeps the last
// seen when it is one of the tied, otherwise the first by name.
func (r *Reader) mainWeapon(name string) string {
	last := r.weapons[name]
	best, most := last, r.used[name][last]
	for w, n := range r.used[name] {
		if n > most || (n == most && w < best && best != last) {
			best, most = w, n
		}
	}
	return best
}

func (r *Reader) name(id int64, name, guild, alliance string, at time.Time) {
	if name == "" {
		return
	}
	p := player{name: name, guild: guild, alliance: alliance, at: at}
	r.players[id] = p
	if mx := r.maxHP[id]; mx > r.maxByName[name] {
		r.maxByName[name] = mx
	}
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
	t.healingEff += o.healingEff
	o.alias = t
}

// change applies one health change: delta < 0 is damage, > 0 is healing.
// at is the server time in ms, the same for every reader in the map, so it
// tells a retransmission (same at) from a new hit with the same value.
func (r *Reader) change(target, at int64, delta, eff float64, causer int64, hasCauser bool, spell int64, hp float64) {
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

	h := hitRec{at: at, spell: spell, delta: delta, eff: eff, hp: hp}
	if causerOK {
		h.causer = r.of(causer, cp)
	}
	if dealt || healed {
		r.use(cp)
	}
	if !r.mobs[target] {
		h.target = r.of(target, tp)
	}
	if dealt {
		h.causer.damage -= delta
	}
	if healed {
		h.causer.healing += delta
		h.causer.healingEff += eff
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
	if p.alliance != "" {
		t.alliance = p.alliance
	}
	return t
}

// liveMaxEffects caps the effect hits of one live delta (the app takes up to
// 256 KB); the rest goes in the next one.
const liveMaxEffects = 5000

// Contribute adds the meter part to the batch: the totals and, except in a
// preview (the live heartbeat), every hit with a named side (ADR 0148 §1). A
// preview carries the effect hits from b.EffectsFrom on (ADR 0154 §8).
func (r *Reader) Contribute(b *api.Batch) {
	m := &api.Meter{Players: []api.MeterPlayer{}}
	for name, t := range r.totals {
		m.Players = append(m.Players, api.MeterPlayer{
			Name:         name,
			GuildName:    t.guild,
			WeaponItemID: r.mainWeapon(name),
			Damage:       int64(math.Round(t.damage)),
			Healing:      int64(math.Round(t.healing)),
			DamageTaken:  int64(math.Round(t.damageTaken)),
			HealingEff:   int64(math.Round(t.healingEff)),
		})
	}
	sort.Slice(m.Players, func(i, j int) bool { return m.Players[i].Name < m.Players[j].Name })
	if !b.Preview {
		m.Hits = r.hitColumns(m.Players)
		m.Effects, _ = r.effectColumns(m.Players, 0, -1)
		m.Presence = r.presenceColumns(m.Players)
		m.Casts = r.castColumns(m.Players)
	} else if b.EffectsFrom >= 0 {
		m.Effects, b.EffectsUpTo = r.effectColumns(m.Players, b.EffectsFrom, liveMaxEffects)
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
		out.Names = append(out.Names, api.MeterName{Name: p.Name, GuildName: p.GuildName, WeaponItemID: p.WeaponItemID, MaxHP: int64(math.Round(r.maxByName[p.Name]))})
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
		out.Eff = append(out.Eff, json.Number(strconv.FormatFloat(h.eff, 'g', -1, 32)))
		out.HP = append(out.HP, int64(math.Round(h.hp)))
	}
	return out
}

// castColumns lays the casts of named players out in columns, by server time
// (0.11.0, ADR 0218 §7): Who indexes the players, At is the server time in ms
// as the difference from the cast before, Kind is 0 start, 1 done, 2
// cancelled, X and Y the position rounded to the meter. Nil when there are
// none, so an old app sees nothing new.
func (r *Reader) castColumns(players []api.MeterPlayer) *api.MeterCasts {
	index := map[string]int{}
	for i, p := range players {
		index[p.Name] = i
	}
	casts := slices.Clone(r.casts)
	sort.SliceStable(casts, func(i, j int) bool { return casts[i].at < casts[j].at })
	out := &api.MeterCasts{Who: []int{}, At: []int64{}, Spell: []int64{}, Kind: []int{}, X: []int64{}, Y: []int64{}}
	prev := int64(0)
	for _, c := range casts {
		f := c.caster.final()
		i, ok := index[f.name]
		if !ok || f.name == "" {
			continue
		}
		out.Who = append(out.Who, i)
		out.At = append(out.At, c.at-prev)
		prev = c.at
		out.Spell = append(out.Spell, c.spell)
		out.Kind = append(out.Kind, c.kind)
		out.X = append(out.X, int64(math.Round(c.x)))
		out.Y = append(out.Y, int64(math.Round(c.y)))
	}
	if len(out.At) == 0 {
		return nil
	}
	return out
}

// presenceGap: two stretches of the same player this close are one (the
// app counts the time in range in 10 s blocks).
const presenceGap = 10_000

// presenceColumns lays out the stretches each named player spent in range
// (ADR 0158 §2.1), the open ones closed at the last message: Who indexes the
// players, From is the server time in ms as the difference from the one
// before, Len the length in ms. Nil when there are none, so an old app sees
// nothing new.
func (r *Reader) presenceColumns(players []api.MeterPlayer) *api.MeterPresence {
	index := map[string]int{}
	for i, p := range players {
		index[p.Name] = i
	}
	all := slices.Clone(r.spans)
	if r.clockOK {
		for id, from := range r.inRange {
			if pl, named := r.players[id]; named {
				all = append(all, span{name: pl.name, from: r.server(from), to: r.server(r.last)})
			}
		}
	}
	sort.Slice(all, func(i, j int) bool {
		if all[i].name != all[j].name {
			return all[i].name < all[j].name
		}
		return all[i].from < all[j].from
	})
	var merged []span
	for _, s := range all {
		if _, ok := index[s.name]; !ok || s.to < s.from {
			continue
		}
		if n := len(merged); n > 0 && merged[n-1].name == s.name && s.from <= merged[n-1].to+presenceGap {
			merged[n-1].to = max(merged[n-1].to, s.to)
			continue
		}
		merged = append(merged, s)
	}
	if len(merged) == 0 {
		return nil
	}
	sort.SliceStable(merged, func(i, j int) bool { return merged[i].from < merged[j].from })
	out := &api.MeterPresence{Who: []int{}, From: []int64{}, Len: []int64{}}
	prev := int64(0)
	for _, s := range merged {
		out.Who = append(out.Who, index[s.name])
		out.From = append(out.From, s.from-prev)
		prev = s.from
		out.Len = append(out.Len, s.to-s.from)
	}
	return out
}

// effectColumns lays the effect hits from index from on (at most max; all
// when max is below zero) out in columns, by time, with both sides named
// (ADR 0154 §1), and says where they ended. Nil when there are none, so
// an old app sees nothing new.
func (r *Reader) effectColumns(players []api.MeterPlayer, from, max int) (*api.MeterEffects, int) {
	end := len(r.effects)
	if from > end {
		from = end
	}
	if max >= 0 && end-from > max {
		end = from + max
	}
	if from == end {
		return nil, end
	}
	out := &api.MeterEffects{Names: []api.EffectName{}, At: []int64{}, Caster: []int{}, Target: []int{}, Spell: []int64{}}
	index := map[string]int{}
	for _, p := range players {
		index[p.Name] = len(out.Names)
		t := r.totals[p.Name]
		n := api.EffectName{Name: p.Name, GuildName: p.GuildName}
		if t != nil {
			n.AllianceTag = t.alliance
		}
		out.Names = append(out.Names, n)
	}
	side := func(t *totals) int {
		if f := t.final(); f.name != "" {
			if i, ok := index[f.name]; ok {
				return i
			}
		}
		return -1
	}
	effects := slices.Clone(r.effects[from:end])
	sort.SliceStable(effects, func(i, j int) bool { return effects[i].at < effects[j].at })
	prev := int64(0)
	for _, e := range effects {
		c, t := side(e.caster), side(e.target)
		if c < 0 || t < 0 || c == t {
			continue
		}
		out.At = append(out.At, e.at-prev)
		prev = e.at
		out.Caster = append(out.Caster, c)
		out.Target = append(out.Target, t)
		out.Spell = append(out.Spell, e.spell)
	}
	if len(out.At) == 0 {
		return nil, end
	}
	return out, end
}
