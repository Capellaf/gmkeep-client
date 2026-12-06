// Package loot reads loot pick-ups and deaths seen during a ZvZ (ADR 0098 §9).
//
// The loot log is items only: silver (evOtherGrabbedLoot with [3]=true) and
// items taken from mob chests stay out. Formats: docs/eventos-loot.md.
package loot

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// Game codes this reader uses (internal/codes keeps the names unexported).
const (
	opJoin                = 2
	evInventoryPutItem    = 26
	evNewCharacter        = 29
	evNewEquipmentItem    = 30
	evNewSimpleItem       = 32
	evNewLoot             = 98
	evAttachItemContainer = 99
	evDied                = 164
	evOtherGrabbedLoot    = 278
)

// sameLootWindow is how close an own pick-up seen in the inventory and the
// evOtherGrabbedLoot of the same pick-up can be to count as one loot.
const sameLootWindow = 2 * time.Second

type item struct {
	index, qty int
	quality    *int
}

type corpseItem struct{ owner, container string }

type seen struct {
	ev  api.LootEvent
	idx int
	own bool // from the own inventory, not from evOtherGrabbedLoot
}

// Reader is the loot reader.
type Reader struct {
	// ItemName turns a game item index into its unique name ("T6_2H_LONGBOW@2").
	// Without it, or for an unknown index, the item goes as "#<index>".
	ItemName func(index int) (string, bool)

	self, selfGuild string
	guilds          map[string]string // player name → guild
	deadNames       map[string]bool

	// Valid only in the current map; cleared on opJoin.
	corpses    map[int64]string // corpse objectId (evNewLoot) → dead player
	items      map[int64]item
	fromCorpse map[int64]corpseItem // item objectId → corpse it lies in

	loot     []seen
	deaths   []api.Death
	deathKey map[string]bool
}

var _ protocol.Reader = (*Reader)(nil)

// New returns a loot reader.
func New() *Reader {
	r := &Reader{guilds: map[string]string{}, deadNames: map[string]bool{}, deathKey: map[string]bool{}}
	r.resetMap()
	return r
}

func (r *Reader) resetMap() {
	r.corpses = map[int64]string{}
	r.items = map[int64]item{}
	r.fromCorpse = map[int64]corpseItem{}
}

// Mode returns the session mode that turns this reader on.
func (*Reader) Mode() string { return api.ModeZvZ }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
	p := m.Params
	if m.Kind == protocol.Response && m.Code == opJoin {
		r.resetMap()
		r.self, r.selfGuild = strParam(p, 2), strParam(p, 58)
		if r.self != "" {
			r.guilds[r.self] = r.selfGuild
		}
		return
	}
	if m.Kind != protocol.Event {
		return
	}
	switch m.Code {
	case evNewCharacter:
		if name := strParam(p, 1); name != "" {
			r.guilds[name] = strParam(p, 8)
		}
	case evNewEquipmentItem, evNewSimpleItem:
		id, ok := intParam(p, 0)
		if !ok {
			return
		}
		it := item{index: int(intOr(p, 1, 0)), qty: int(intOr(p, 2, 1))}
		if m.Code == evNewEquipmentItem {
			if q, ok := intParam(p, 7); ok {
				qi := int(q)
				it.quality = &qi
			}
		}
		r.items[id] = it
	case evNewLoot:
		if id, ok := intParam(p, 0); ok {
			owner := strParam(p, 3)
			r.corpses[id] = owner
			r.deadNames[owner] = true
		}
	case evAttachItemContainer:
		// Only a corpse counts; a container of anything else (a mob chest,
		// a bank tab) is not loot.
		id, _ := intParam(p, 0)
		owner, ok := r.corpses[id]
		if !ok {
			return
		}
		container := bytesParam(p, 1)
		for _, it := range listParam(p, 3) {
			if it == 0 { // empty slot
				continue
			}
			r.fromCorpse[it] = corpseItem{owner: owner, container: container}
		}
	case evInventoryPutItem:
		id, _ := intParam(p, 0)
		src, ok := r.fromCorpse[id]
		if !ok || bytesParam(p, 2) == src.container || r.self == "" {
			return
		}
		delete(r.fromCorpse, id)
		it, ok := r.items[id]
		if !ok {
			return
		}
		r.add(m.Time, r.self, src.owner, it.index, it.qty, it.quality, true)
	case evOtherGrabbedLoot:
		if silver, _ := p[3].(bool); silver {
			return
		}
		index, ok := intParam(p, 4)
		if !ok {
			return
		}
		r.add(m.Time, strParam(p, 2), strParam(p, 1), int(index), int(intOr(p, 5, 1)), nil, false)
	case evDied:
		r.died(m.Time, p)
	}
}

func (r *Reader) add(ts time.Time, looter, from string, index, qty int, quality *int, own bool) {
	if looter == "" {
		return
	}
	id, enchant := r.itemID(index)
	ev := api.LootEvent{
		EventHash:   lootHash(looter, id, qty, from, ts),
		TS:          ts.UTC(),
		LooterName:  looter,
		LooterGuild: r.guilds[looter],
		SourceKind:  r.sourceKind(from),
		SourceName:  from,
		ItemID:      id,
		Enchant:     enchant,
		Quality:     quality,
		Qty:         qty,
	}
	r.loot = append(r.loot, seen{ev: ev, idx: index, own: own})
}

func (r *Reader) sourceKind(from string) string {
	if from == "" {
		return api.LootFromGround
	}
	if _, player := r.guilds[from]; player || r.deadNames[from] {
		return api.LootFromPlayer
	}
	return api.LootFromMob
}

func (r *Reader) itemID(index int) (string, int) {
	if r.ItemName != nil {
		if name, ok := r.ItemName(index); ok {
			enchant := 0
			if at := strings.LastIndexByte(name, '@'); at >= 0 {
				enchant, _ = strconv.Atoi(name[at+1:])
			}
			return name, enchant
		}
	}
	return "#" + strconv.Itoa(index), 0
}

// lootHash identifies a pick-up across readers: who, what, how many, from
// whom and when (to the second).
func lootHash(looter, item string, qty int, from string, ts time.Time) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s|%s|%d|%s|%d", looter, item, qty, from, ts.Unix()))
	return hex.EncodeToString(sum[:])
}

func (r *Reader) died(ts time.Time, p map[byte]any) {
	victim := strParam(p, 2)
	if victim == "" {
		return
	}
	key := victim + "|" + strconv.FormatInt(ts.Unix(), 10)
	if r.deathKey[key] {
		return
	}
	r.deathKey[key] = true
	r.deadNames[victim] = true
	d := api.Death{TS: ts.UTC(), VictimName: victim}
	// A killer equal to the victim is a death with no player killer (a mob).
	if killer, kid, vid := strParam(p, 10), intOr(p, 9, -1), intOr(p, 1, -2); killer != "" && kid != vid {
		d.KillerName = killer
	}
	r.deaths = append(r.deaths, d)
}

// Contribute adds the loot and the deaths to the batch.
func (r *Reader) Contribute(b *api.Batch) {
	hashes := map[string]bool{}
	for _, l := range r.loot {
		if hashes[l.ev.EventHash] || (l.own && r.reported(l)) {
			continue
		}
		hashes[l.ev.EventHash] = true
		b.Loot = append(b.Loot, l.ev)
	}
	b.Deaths = append(b.Deaths, r.deaths...)
}

// reported says whether an own pick-up also came as evOtherGrabbedLoot, so
// it is sent once even when the two fall in different seconds.
func (r *Reader) reported(own seen) bool {
	for _, o := range r.loot {
		if o.own || o.ev.LooterName != own.ev.LooterName || o.idx != own.idx || o.ev.Qty != own.ev.Qty ||
			o.ev.SourceName != own.ev.SourceName {
			continue
		}
		if d := o.ev.TS.Sub(own.ev.TS); d <= sameLootWindow && d >= -sameLootWindow {
			return true
		}
	}
	return false
}
