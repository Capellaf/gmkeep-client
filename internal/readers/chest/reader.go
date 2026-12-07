// Package chest reads snapshots of the guild chest tabs.
//
// It follows evGuildVaultInfo (the tabs of a guild chest) and
// evAttachItemContainer (the content of the tab being opened), with the items
// coming from evNewEquipmentItem / evNewSimpleItem, linked by object id. The
// personal bank (evBankVaultInfo) is ignored. Event codes change with every
// patch, so messages are matched by name (docs/eventos-bau.md).
package chest

import (
	"bytes"
	"sort"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/items"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

const guidLen = 16

// valueScale is the factor of the estimated value the game sends (x10^4).
const valueScale = 10_000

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

// Reader is the chests reader.
type Reader struct {
	tabs      map[string]tabInfo // guild tab GUID -> where it is
	items     map[int64]item     // item object id -> item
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
		snapshots: map[string]api.ChestSnapshot{},
	}
}

// Mode returns the session mode that turns this reader on.
func (*Reader) Mode() string { return api.ModeChests }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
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
	}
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
	r.items[id] = it
}

// attach turns the opening of a guild tab into a snapshot: [0] chest object
// id, [2] tab GUID, [3] slots (object id per slot, 0 = empty). Opening the
// same tab again replaces the earlier snapshot.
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

	snap := api.ChestSnapshot{
		ReadAt:    m.Time.UTC(),
		Location:  tab.location,
		TabName:   tab.name,
		GameTabID: guidString(guid),
		Items:     []api.ChestItem{},
	}
	var total int64 // x10^4, divided once at the end
	for slot, objID := range slots {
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
	r.snapshots[tab.location+"|"+snap.GameTabID] = snap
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
