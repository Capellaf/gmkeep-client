// Package chest reads snapshots of the guild chest tabs.
//
// It follows evGuildVaultInfo (the tabs of a guild chest) and
// evAttachItemContainer (the content of the tab being opened), with the items
// coming from evNewEquipmentItem / evNewSimpleItem, linked by object id. While
// a tab stays open, evInventoryPutItem / evInventoryDeleteItem /
// evInventoryState and a new item event for an object already there (a split
// stack) change it; the tab is read again after a quiet moment and when it
// closes (evDetachItemContainer). The personal bank (evBankVaultInfo) is
// ignored. Event codes change with every
// patch, so messages are matched by name (docs/eventos-bau.md).
package chest

import (
	"bytes"
	"sort"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/items"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

const guidLen = 16

// valueScale is the factor of the estimated value the game sends (x10^4).
const valueScale = 10_000

// quiet is how long an open tab must go without changes before it is read
// again, so moving a stack item by item sends one reading, not one per move.
const quiet = 3 * time.Second

// tabInfo is a tab announced by evGuildVaultInfo.
type tabInfo struct {
	location string
	name     string
}

// item is what an item event says about one object id.
type item struct {
	index   int
	qty     int
	value   int64 // estimated value per unit, x10^4; valid when hasValue
	quality int   // 0 when the item has none
	hasVal  bool
}

// openTab is a guild tab attached right now, as the game shows it.
type openTab struct {
	guid      []byte
	tab       tabInfo
	slots     []int64   // object id per slot, 0 = empty
	dirty     bool      // changed since the last reading
	changedAt time.Time // time of the last change
}

// Reader is the chests reader.
type Reader struct {
	tabs      map[string]tabInfo  // guild tab GUID -> where it is
	items     map[int64]item      // item object id -> item
	open      map[string]*openTab // container GUID -> open guild tab
	snapshots map[string]api.ChestSnapshot

	// OnVault, when set, gets every guild chest header as soon as it is read.
	OnVault func(api.Vault)
	// OnTab, when set, gets every guild tab as soon as it is opened.
	OnTab func(api.ChestSnapshot)
}

var _ protocol.Reader = (*Reader)(nil)

// New returns a chests reader.
func New() *Reader {
	return &Reader{
		tabs:      map[string]tabInfo{},
		items:     map[int64]item{},
		open:      map[string]*openTab{},
		snapshots: map[string]api.ChestSnapshot{},
	}
}

// Mode returns the session mode that turns this reader on.
func (*Reader) Mode() string { return api.ModeChests }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
	r.flushQuiet(m.Time)
	if m.Kind != protocol.Event {
		return
	}
	switch m.EventName() {
	case "evGuildVaultInfo":
		r.guildVaultInfo(m)
	case "evNewEquipmentItem", "evNewSimpleItem":
		r.newItem(m)
	case "evAttachItemContainer":
		r.attach(m)
	case "evDetachItemContainer":
		r.detach(m)
	case "evInventoryPutItem":
		r.putItem(m)
	case "evInventoryDeleteItem":
		r.deleteItem(m)
	case "evInventoryState":
		r.state(m)
	}
}

// flushQuiet reads again the open tabs that changed and then stayed quiet.
// The game sends messages all the time, so no timer is needed.
func (r *Reader) flushQuiet(now time.Time) {
	for _, o := range r.open {
		if o.dirty && now.Sub(o.changedAt) >= quiet {
			r.emit(o, o.changedAt)
		}
	}
}

// changed marks an open tab as changed at t.
func (o *openTab) changed(t time.Time) {
	o.dirty = true
	o.changedAt = t
}

// detach closes a tab ([0] container GUID): a change not read yet is read now.
func (r *Reader) detach(m protocol.Message) {
	c, _ := m.Params[0].([]byte)
	o, ok := r.open[string(c)]
	if !ok {
		return
	}
	if o.dirty {
		r.emit(o, o.changedAt)
	}
	delete(r.open, string(c))
}

// putItem moves an object ([0]) to slot [1] (0 when absent) of container [2]:
// into an open tab, or out of it when the container is another one.
func (r *Reader) putItem(m protocol.Message) {
	id, ok := asInt(m.Params[0])
	if !ok {
		return
	}
	c, _ := m.Params[2].([]byte)
	slot, _ := asInt(m.Params[1])
	for key, o := range r.open {
		if key == string(c) {
			continue
		}
		if o.remove(id) {
			o.changed(m.Time)
		}
	}
	o, ok := r.open[string(c)]
	if !ok || slot < 0 || slot >= int64(len(o.slots)) {
		return
	}
	o.remove(id)
	o.slots[slot] = id
	o.changed(m.Time)
}

// deleteItem takes an object ([0]) out of the open tabs: a stack merged into
// another or an item that no longer exists.
func (r *Reader) deleteItem(m protocol.Message) {
	id, ok := asInt(m.Params[0])
	if !ok {
		return
	}
	for _, o := range r.open {
		if o.remove(id) {
			o.changed(m.Time)
		}
	}
}

// state replaces every slot of an open container: [0] slots, [2] container GUID.
func (r *Reader) state(m protocol.Message) {
	c, _ := m.Params[2].([]byte)
	o, ok := r.open[string(c)]
	if !ok {
		return
	}
	slots, ok := slotIDs(m.Params[0])
	if !ok {
		return
	}
	if slots == nil {
		slots = make([]int64, len(o.slots))
	}
	o.slots = slots
	o.changed(m.Time)
}

// remove empties the slot of an object; false when the tab does not have it.
func (o *openTab) remove(id int64) bool {
	found := false
	for i, v := range o.slots {
		if v == id {
			o.slots[i] = 0
			found = true
		}
	}
	return found
}

// guildVaultInfo remembers the tabs of a guild chest: [1] location, [2] tab
// GUIDs (16 bytes each, concatenated), [3] tab names.
func (r *Reader) guildVaultInfo(m protocol.Message) {
	location, _ := m.Params[1].(string)
	guids, _ := m.Params[2].([]byte)
	names, _ := m.Params[3].([]string)
	vault := api.Vault{Location: location, Tabs: []api.VaultTab{}}
	for i := 0; (i+1)*guidLen <= len(guids); i++ {
		t := tabInfo{location: location}
		if i < len(names) {
			t.name = names[i]
		}
		guid := guids[i*guidLen : (i+1)*guidLen]
		r.tabs[string(guid)] = t
		vault.Tabs = append(vault.Tabs, api.VaultTab{GameTabID: guidString(guid), Name: t.name})
	}
	if r.OnVault != nil && len(vault.Tabs) > 0 {
		r.OnVault(vault)
	}
}

// newItem remembers an item event: [0] object id, [1] item index, [2] quantity,
// [4] estimated value per unit (x10^4), [7] quality (equipment only).
func (r *Reader) newItem(m protocol.Message) {
	id, ok := asInt(m.Params[0])
	if !ok {
		return
	}
	idx, ok := asInt(m.Params[1])
	if !ok {
		return
	}
	if idx < 0 { // the game sends the index as int16
		idx += 1 << 16
	}
	qty, ok := asInt(m.Params[2])
	if !ok || qty <= 0 {
		qty = 1
	}
	it := item{index: int(idx), qty: int(qty)}
	if v, ok := asInt(m.Params[4]); ok {
		it.value, it.hasVal = v, true
	}
	if q, ok := asInt(m.Params[7]); ok && q >= 1 && q <= 5 {
		it.quality = int(q)
	}
	if old, ok := r.items[id]; ok && old != it {
		for _, o := range r.open {
			for _, v := range o.slots {
				if v == id {
					o.changed(m.Time)
					break
				}
			}
		}
	}
	r.items[id] = it
}

// attach turns the opening of a guild tab into a snapshot: [0] chest object
// id, [1] container GUID, [2] tab GUID, [3] slots (object id per slot, 0 =
// empty). Opening the same tab again replaces the earlier snapshot. The tab
// stays open (and followed) until its container is detached.
func (r *Reader) attach(m protocol.Message) {
	guid, _ := m.Params[2].([]byte)
	tab, ok := r.tabs[string(guid)]
	if !ok {
		return // personal bank or a tab never announced as guild
	}
	slots, ok := slotIDs(m.Params[3])
	if !ok {
		return
	}
	o := &openTab{guid: guid, tab: tab, slots: append([]int64(nil), slots...)}
	if slots == nil { // an empty tab: its size comes as the length of the zeroed bytes
		b, _ := m.Params[3].([]byte)
		o.slots = make([]int64, len(b))
	}
	if c, ok := m.Params[1].([]byte); ok && len(c) > 0 {
		r.open[string(c)] = o
	}
	r.emit(o, m.Time)
}

// emit reads an open tab as it is now and sends it as read at t.
func (r *Reader) emit(o *openTab, t time.Time) {
	o.dirty = false
	snap := api.ChestSnapshot{
		ReadAt:    t.UTC(),
		Location:  o.tab.location,
		TabName:   o.tab.name,
		GameTabID: guidString(o.guid),
		Items:     []api.ChestItem{},
	}
	var total int64 // x10^4, divided once at the end
	for slot, objID := range o.slots {
		if objID == 0 {
			continue
		}
		it, ok := r.items[objID]
		if !ok {
			continue
		}
		id, enchant, ok := items.Lookup(it.index)
		if !ok {
			continue
		}
		ci := api.ChestItem{Slot: slot, ItemID: id, Enchant: enchant, Qty: it.qty}
		if it.quality > 0 {
			q := it.quality
			ci.Quality = &q
		}
		if it.hasVal {
			v := it.value * int64(it.qty)
			total += v
			ev := v / valueScale
			ci.EstValue = &ev
		}
		snap.Items = append(snap.Items, ci)
	}
	snap.TotalValue = total / valueScale
	r.snapshots[o.tab.location+"|"+snap.GameTabID] = snap
	if r.OnTab != nil {
		r.OnTab(snap)
	}
}

// Contribute adds the chests part to the batch: one snapshot per tab, the
// last opening of the session, oldest first.
func (r *Reader) Contribute(b *api.Batch) {
	out := make([]api.ChestSnapshot, 0, len(r.snapshots))
	for _, s := range r.snapshots {
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].ReadAt.Equal(out[j].ReadAt) {
			return out[i].ReadAt.Before(out[j].ReadAt)
		}
		if out[i].Location != out[j].Location {
			return out[i].Location < out[j].Location
		}
		return out[i].GameTabID < out[j].GameTabID
	})
	b.Chests = append(b.Chests, out...)
}

// slotIDs reads the slot list of an attach. A tab with nothing in it arrives
// as zeroed bytes instead of a list; any other byte content is not understood.
func slotIDs(v any) ([]int64, bool) {
	switch s := v.(type) {
	case []int64:
		return s, true
	case []int32:
		return widen(s), true
	case []int16:
		return widen(s), true
	case []byte:
		if bytes.Count(s, []byte{0}) == len(s) {
			return nil, true
		}
	}
	return nil, false
}

func widen[T int16 | int32](s []T) []int64 {
	out := make([]int64, len(s))
	for i, v := range s {
		out[i] = int64(v)
	}
	return out
}

// asInt reads a Photon integer of any width.
func asInt(v any) (int64, bool) {
	switch n := v.(type) {
	case int64:
		return n, true
	case int32:
		return int64(n), true
	case int16:
		return int64(n), true
	case int8:
		return int64(n), true
	case uint8:
		return int64(n), true
	case uint16:
		return int64(n), true
	case uint32:
		return int64(n), true
	case int:
		return int64(n), true
	}
	return 0, false
}

// guidString formats 16 bytes like the GUIDs the game writes in text.
func guidString(b []byte) string {
	const hexd = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, c := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hexd[c>>4], hexd[c&15])
	}
	return string(out)
}
