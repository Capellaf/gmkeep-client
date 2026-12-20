// Package loot reads loot pick-ups and deaths seen during a ZvZ.
//
// The loot log is items only: silver (evOtherGrabbedLoot with [3]=true) stays
// out. Items come from corpses and, since 0.3.0, from loot chests: castle,
// outpost and the world's loot chests (ADR 0114 §6). A guild vault, a bank or
// a house chest is no loot chest and never counts. Formats:
// docs/eventos-loot.md.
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
	opTreasureChestUse    = 251 // opTreasureChestUsingStart
	opUseLootChest        = 253
	evInventoryPutItem    = 26
	evNewCharacter        = 29
	evNewEquipmentItem    = 30
	evEquipmentChanged    = 90 // evCharacterEquipmentChanged
	evNewSimpleItem       = 32
	evNewLoot             = 98
	evAttachItemContainer = 99
	evNewTreasureChest    = 117
	evNewMatchLootChest   = 135 // evNewMatchLootChestObject
	evDied                = 164
	evOtherGrabbedLoot    = 278
	evNewLootChest        = 392
)

// sameLootWindow is how close an own pick-up seen in the inventory and the
// evOtherGrabbedLoot of the same pick-up can be to count as one loot.
const sameLootWindow = 2 * time.Second

type item struct {
	index, qty int
	quality    *int
}

// corpseItem is an item lying in a corpse or a loot chest: owner is the dead
// player or the chest label ("Baú de castelo").
type corpseItem struct {
	owner, container string
	chest            bool
}

// Labels of a loot chest by its internal name (ADR 0114 §6).
const (
	chestCastle  = "Baú de castelo"
	chestOutpost = "Baú de outpost"
	chestOther   = "Baú"
)

// chestLabel names a loot chest from the strings of its spawn event
// (internal names such as "LOOTCHEST_REGULAR_01"): castle, outpost or other.
func chestLabel(p map[byte]any) string {
	label := chestOther
	for _, v := range p {
		s, ok := v.(string)
		if !ok {
			continue
		}
		u := strings.ToUpper(s)
		switch {
		case strings.Contains(u, "CASTLE"):
			return chestCastle
		case strings.Contains(u, "OUTPOST"):
			label = chestOutpost
		}
	}
	return label
}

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
	// spells are the active spells each player had on last sight (Q W E R D F,
	// evNewCharacter [43], evCharacterEquipmentChanged [7]); objNames maps the
	// objectId of the change event back to the name. The game never sends the
	// passives of other players.
	spells     map[string][]int
	objNames   map[int64]string
	deadNames  map[string]bool
	chestNames map[string]string // internal name of a chest seen → label

	// Valid only in the current map; cleared on opJoin, except what came
	// just before it (joinGrace).
	born       map[int64]time.Time // when each objectId below was seen
	corpses    map[int64]string    // corpse objectId (evNewLoot) → dead player
	chests     map[int64]string    // loot chest objectId → label
	items      map[int64]item
	fromCorpse map[int64]corpseItem // item objectId → corpse or chest it lies in

	loot     []seen
	deaths   []api.Death
	deathKey map[string]bool
}

var _ protocol.Reader = (*Reader)(nil)

// New returns a loot reader.
func New() *Reader {
	r := &Reader{
		guilds:     map[string]string{},
		spells:     map[string][]int{},
		objNames:   map[int64]string{},
		deadNames:  map[string]bool{},
		chestNames: map[string]string{},
		deathKey:   map[string]bool{},
	}
	r.resetMap()
	return r
}

func (r *Reader) resetMap() {
	r.born = map[int64]time.Time{}
	r.corpses = map[int64]string{}
	r.chests = map[int64]string{}
	r.items = map[int64]item{}
	r.fromCorpse = map[int64]corpseItem{}
}

// joinGrace: the opJoin response is large and comes in fragments, so the
// objects of the new map (evNewCharacter, evNewEquipmentItem, evNewLoot...)
// are decoded a few ms before it. What was seen this close before the opJoin
// belongs to the new map and stays.
const joinGrace = 3 * time.Second

// newMap starts the map of an opJoin seen at t, keeping what came just before it.
func (r *Reader) newMap(t time.Time) {
	born, corpses, chests, items, from := r.born, r.corpses, r.chests, r.items, r.fromCorpse
	r.resetMap()
	for id, at := range born {
		if at.IsZero() || t.Sub(at) > joinGrace {
			continue
		}
		r.born[id] = at
		if v, ok := corpses[id]; ok {
			r.corpses[id] = v
		}
		if v, ok := chests[id]; ok {
			r.chests[id] = v
		}
		if v, ok := items[id]; ok {
			r.items[id] = v
		}
		if v, ok := from[id]; ok {
			r.fromCorpse[id] = v
		}
	}
}

// Mode returns the session mode that turns this reader on.
func (*Reader) Mode() string { return api.ModeZvZ }

// Part says this is the loot part of the ZvZ (link "only=loot").
func (*Reader) Part() string { return api.PartLoot }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
	p := m.Params
	if m.Kind == protocol.Response && m.Code == opJoin {
		r.newMap(m.Time)
		r.self, r.selfGuild = strParam(p, 2), strParam(p, 58)
		if r.self != "" {
			r.guilds[r.self] = r.selfGuild
		}
		return
	}
	if m.Kind == protocol.Request && m.Code == opUseLootChest {
		// The own player opening a loot chest ([1] its objectId), also when its
		// spawn event came before the capture started.
		if id, ok := intParam(p, 1); ok {
			if _, known := r.chests[id]; !known {
				r.chests[id] = chestOther
				r.born[id] = m.Time
			}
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
			if id, ok := intParam(p, 0); ok {
				r.objNames[id] = name
			}
			r.keepSpells(name, p[43])
		}
	case evEquipmentChanged:
		if id, ok := intParam(p, 0); ok && r.objNames[id] != "" {
			r.keepSpells(r.objNames[id], p[7])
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
		r.born[id] = m.Time
	case evNewLoot:
		if id, ok := intParam(p, 0); ok {
			owner := strParam(p, 3)
			r.corpses[id] = owner
			r.born[id] = m.Time
			r.deadNames[owner] = true
		}
	case evNewLootChest, evNewTreasureChest, evNewMatchLootChest:
		if id, ok := intParam(p, 0); ok {
			label := chestLabel(p)
			r.chests[id] = label
			r.born[id] = m.Time
			for _, v := range p {
				if s, ok := v.(string); ok && s != "" {
					r.chestNames[s] = label
				}
			}
		}
	case evAttachItemContainer:
		// A corpse or a loot chest counts; any other container (a guild vault,
		// a bank tab, a house chest) is not loot.
		id, _ := intParam(p, 0)
		owner, isCorpse := r.corpses[id]
		label, isChest := r.chests[id]
		if !isCorpse && !isChest {
			return
		}
		if isChest && !isCorpse {
			owner = label
		}
		container := bytesParam(p, 1)
		for _, it := range listParam(p, 3) {
			if it == 0 { // empty slot
				continue
			}
			r.fromCorpse[it] = corpseItem{owner: owner, container: container, chest: !isCorpse}
			r.born[it] = m.Time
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
		kind := ""
		if src.chest {
			kind = api.LootFromChest
		}
		r.add(m.Time, r.self, src.owner, kind, it.index, it.qty, it.quality, true)
	case evOtherGrabbedLoot:
		if silver, _ := p[3].(bool); silver {
			return
		}
		index, ok := intParam(p, 4)
		if !ok {
			return
		}
		from, kind := strParam(p, 1), ""
		if label, ok := r.chestNames[from]; ok {
			// Taken from a loot chest seen in the map: the label stands for
			// its internal name, as in the own pick-up of the same item.
			from, kind = label, api.LootFromChest
		}
		r.add(m.Time, strParam(p, 2), from, kind, int(index), int(intOr(p, 5, 1)), nil, false)
	case evDied:
		r.died(m.Time, p)
	}
}

// add keeps one loot; kind "" derives it from the source name.
func (r *Reader) add(ts time.Time, looter, from, kind string, index, qty int, quality *int, own bool) {
	if looter == "" {
		return
	}
	id, enchant := r.itemID(index)
	if kind == "" {
		kind = r.sourceKind(from)
	}
	ev := api.LootEvent{
		EventHash:   lootHash(looter, id, qty, from, ts),
		TS:          ts.UTC(),
		LooterName:  looter,
		LooterGuild: r.guilds[looter],
		SourceKind:  kind,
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
	d := api.Death{TS: ts.UTC(), VictimName: victim, VictimSpells: r.spells[victim]}
	// A killer equal to the victim is a death with no player killer (a mob).
	if killer, kid, vid := strParam(p, 10), intOr(p, 9, -1), intOr(p, 1, -2); killer != "" && kid != vid {
		d.KillerName = killer
	}
	r.deaths = append(r.deaths, d)
}

// activeSpells is how many entries of the spell list are the gear's active
// spells: Q, W and E of the weapon, R of the armor, D of the head, F of the
// shoes. The rest are swap slots, the potion and the food.
const activeSpells = 6

// keepSpells keeps the active spells of a player from a spell list of the
// game ([]int16, -1 = none); a list without any is ignored.
func (r *Reader) keepSpells(name string, v any) {
	list, ok := v.([]int16)
	if !ok || len(list) < activeSpells {
		return
	}
	out := make([]int, activeSpells)
	has := false
	for i := range out {
		out[i] = int(list[i])
		has = has || list[i] >= 0
	}
	if has {
		r.spells[name] = out
	}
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
