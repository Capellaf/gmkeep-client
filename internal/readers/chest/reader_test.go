package chest

import (
	"bufio"
	"bytes"
	"encoding/hex"
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/codes"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// sample is one line of testdata/*.jsonl (see testdata/README.md).
type sample struct {
	T      time.Time                  `json:"t"`
	Kind   string                     `json:"kind"`
	Code   uint16                     `json:"code"`
	Name   string                     `json:"name"`
	Params map[string]json.RawMessage `json:"params"`
	Types  map[string]string          `json:"types"`
}

// message rebuilds the message the way the reader receives it, with the Go
// type of each parameter taken from "types".
func (s sample) message(t *testing.T) protocol.Message {
	t.Helper()
	kind := map[string]protocol.Kind{"event": protocol.Event, "request": protocol.Request, "response": protocol.Response}[s.Kind]
	m := protocol.Message{Time: s.T, Kind: kind, Code: s.Code, Params: map[byte]any{}}
	for k, raw := range s.Params {
		key, err := strconv.Atoi(k)
		if err != nil {
			t.Fatalf("param key %q", k)
		}
		m.Params[byte(key)] = decode(t, raw, s.Types[k])
	}
	return m
}

func decode(t *testing.T, raw json.RawMessage, typ string) any {
	t.Helper()
	var err error
	var v any
	switch typ {
	case "string":
		var s string
		err = json.Unmarshal(raw, &s)
		v = s
	case "bool":
		var x bool
		err = json.Unmarshal(raw, &x)
		v = x
	case "int16":
		var x int16
		err = json.Unmarshal(raw, &x)
		v = x
	case "int32":
		var x int32
		err = json.Unmarshal(raw, &x)
		v = x
	case "int64":
		var x int64
		err = json.Unmarshal(raw, &x)
		v = x
	case "uint8":
		var x uint8
		err = json.Unmarshal(raw, &x)
		v = x
	case "[]uint8":
		var s string
		if err = json.Unmarshal(raw, &s); err == nil {
			v, err = hex.DecodeString(strings.TrimPrefix(s, "hex:"))
		}
	case "[]string":
		var x []string
		err = json.Unmarshal(raw, &x)
		v = x
	case "[]int16":
		var x []int16
		err = json.Unmarshal(raw, &x)
		v = x
	case "[]int32":
		var x []int32
		err = json.Unmarshal(raw, &x)
		v = x
	case "[]int64":
		var x []int64
		err = json.Unmarshal(raw, &x)
		v = x
	default:
		return nil // types the chest reader does not read
	}
	if err != nil {
		t.Fatalf("decode %s: %v", typ, err)
	}
	return v
}

func readSamples(t *testing.T, path string) []protocol.Message {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var out []protocol.Message
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<24)
	for sc.Scan() {
		var s sample
		if err := json.Unmarshal(sc.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s.message(t))
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func run(t *testing.T, msgs []protocol.Message) []api.ChestSnapshot {
	t.Helper()
	r := New()
	for _, m := range msgs {
		r.Handle(m)
	}
	b := api.NewBatch("s", "v", []string{api.ModeChests}, time.Now(), time.Now())
	r.Contribute(b)
	return b.Chests
}

func TestPersonalBankIsDiscarded(t *testing.T) {
	got := run(t, readSamples(t, "../../../testdata/chest/banco-pessoal.jsonl"))
	if len(got) != 0 {
		t.Fatalf("personal bank produced %d snapshots: %+v", len(got), got)
	}
}

func TestGuildIslandChest(t *testing.T) {
	got := run(t, readSamples(t, "../../../testdata/chest/ilha-guild-e-banco.jsonl"))
	if len(got) != 3 {
		t.Fatalf("want 3 guild tabs (personal tab dropped), got %d: %+v", len(got), got)
	}
	byName := map[string]api.ChestSnapshot{}
	for _, s := range got {
		byName[s.TabName] = s
		if !strings.Contains(s.Location, "@@ISLAND@") {
			t.Errorf("location %q", s.Location)
		}
		if len(s.GameTabID) != 36 {
			t.Errorf("game tab id %q", s.GameTabID)
		}
	}

	for _, name := range []string{"TAB 1", "VENDA"} {
		s, ok := byName[name]
		if !ok {
			t.Fatalf("tab %q missing", name)
		}
		if len(s.Items) != 0 || s.TotalValue != 0 {
			t.Errorf("empty tab %q: %+v", name, s)
		}
	}

	s, ok := byName["LEVAR PARA  HO"]
	if !ok {
		t.Fatal("tab LEVAR PARA  HO missing")
	}
	if len(s.Items) != 1 {
		t.Fatalf("items: %+v", s.Items)
	}
	it := s.Items[0]
	if it.Slot != 0 || it.ItemID != "T6_MAIN_ARCANESTAFF_UNDEAD" || it.Enchant != 3 || it.Qty != 1 {
		t.Errorf("item: %+v", it)
	}
	if it.Quality == nil || *it.Quality != 2 {
		t.Errorf("quality: %v", it.Quality)
	}
	if it.EstValue == nil || *it.EstValue != 1_484_463 {
		t.Errorf("est value: %v", it.EstValue)
	}
	if s.TotalValue != 1_484_463 {
		t.Errorf("total: %d", s.TotalValue)
	}
}

// guildMsgs builds a small guild chest by hand: one tab, items given by the caller.
func guid(b byte) []byte { return bytes.Repeat([]byte{b}, 16) }

func ev(name string, sec int, p map[byte]any) protocol.Message {
	return protocol.Message{Time: time.Unix(1_700_000_000+int64(sec), 0), Kind: protocol.Event, Params: p, Code: codeOf(name)}
}

func codeOf(name string) uint16 {
	for c := uint16(0); c < 1000; c++ {
		if codes.EventName(c) == name {
			return c
		}
	}
	panic("unknown event " + name)
}

func TestTotalsQuantityQualityAndMissingValue(t *testing.T) {
	msgs := []protocol.Message{
		ev("evGuildVaultInfo", 0, map[byte]any{0: int64(1), 1: "loc", 2: append(guid(1), guid(2)...), 3: []string{"A", "B"}}),
		// 2 x 95371 (x10^4) = 19,0742 -> est 19; index 772 = T7_MEAL_PIE
		ev("evNewSimpleItem", 1, map[byte]any{0: int64(10), 1: int16(772), 2: int16(2), 4: int64(95371)}),
		// equipment with quality 4, index 6463 = T6_2H_LONGBOW_UNDEAD@2
		ev("evNewEquipmentItem", 1, map[byte]any{0: int64(11), 1: int16(6463), 2: int16(1), 4: int64(4924506164), 6: "Jogador1", 7: uint8(4)}),
		// token without market value
		ev("evNewSimpleItem", 1, map[byte]any{0: int64(12), 1: int16(772), 2: int16(3)}),
		ev("evAttachItemContainer", 2, map[byte]any{0: int64(1), 2: guid(2), 3: []int16{10, 0, 11, 12, 99}}),
	}
	got := run(t, msgs)
	if len(got) != 1 {
		t.Fatalf("snapshots: %+v", got)
	}
	s := got[0]
	if s.TabName != "B" || s.Location != "loc" {
		t.Errorf("tab: %+v", s)
	}
	// slot 4 points to an object with no item event: skipped
	if len(s.Items) != 3 {
		t.Fatalf("items: %+v", s.Items)
	}
	if s.Items[0].Slot != 0 || s.Items[1].Slot != 2 || s.Items[2].Slot != 3 {
		t.Errorf("slots: %+v", s.Items)
	}
	if v := s.Items[0].EstValue; v == nil || *v != 19 {
		t.Errorf("slot 0 est: %v", v)
	}
	if s.Items[0].Quality != nil {
		t.Errorf("simple item has no quality")
	}
	if q := s.Items[1].Quality; q == nil || *q != 4 || s.Items[1].Enchant != 2 {
		t.Errorf("equipment: %+v", s.Items[1])
	}
	if s.Items[2].EstValue != nil {
		t.Errorf("item without [4] must have no value: %+v", s.Items[2])
	}
	// total sums x10^4 first: (2*95371 + 4924506164) / 10^4 = 492.469,2…
	if want := int64((2*95371 + 4924506164) / 10_000); s.TotalValue != want {
		t.Errorf("total %d, want %d", s.TotalValue, want)
	}
}

func TestLastOpeningOfATabWins(t *testing.T) {
	head := ev("evGuildVaultInfo", 0, map[byte]any{0: int64(1), 1: "loc", 2: guid(1), 3: []string{"A"}})
	msgs := []protocol.Message{
		head,
		ev("evNewSimpleItem", 1, map[byte]any{0: int64(10), 1: int16(772), 2: int16(1), 4: int64(10_000)}),
		ev("evAttachItemContainer", 2, map[byte]any{0: int64(1), 2: guid(1), 3: []int16{10}}),
		ev("evAttachItemContainer", 9, map[byte]any{0: int64(1), 2: guid(1), 3: []byte{0, 0, 0, 0}}),
	}
	got := run(t, msgs)
	if len(got) != 1 || len(got[0].Items) != 0 || !got[0].ReadAt.Equal(time.Unix(1_700_000_009, 0)) {
		t.Fatalf("want one empty snapshot from the last opening, got %+v", got)
	}
}

func TestSameTabGUIDInTwoLocationsStaysApart(t *testing.T) {
	// The personal tab GUID repeats between places; for the guild the key is location + GUID.
	msgs := []protocol.Message{
		ev("evGuildVaultInfo", 0, map[byte]any{0: int64(1), 1: "locA", 2: guid(1), 3: []string{"A"}}),
		ev("evAttachItemContainer", 1, map[byte]any{0: int64(1), 2: guid(1), 3: []byte{0, 0}}),
		ev("evGuildVaultInfo", 2, map[byte]any{0: int64(2), 1: "locB", 2: guid(1), 3: []string{"A"}}),
		ev("evAttachItemContainer", 3, map[byte]any{0: int64(2), 2: guid(1), 3: []byte{0, 0}}),
	}
	if got := run(t, msgs); len(got) != 2 || got[0].Location != "locA" || got[1].Location != "locB" {
		t.Fatalf("got %+v", got)
	}
}

func TestIgnoresUnknownTabsAndNonEvents(t *testing.T) {
	msgs := []protocol.Message{
		ev("evBankVaultInfo", 0, map[byte]any{0: int64(1), 1: "bank", 2: guid(7), 3: []string{"@BUILDINGS_T1_BANK"}}),
		ev("evAttachItemContainer", 1, map[byte]any{0: int64(1), 2: guid(7), 3: []int16{1}}),
		{Kind: protocol.Request, Code: codeOf("evAttachItemContainer"), Params: map[byte]any{2: guid(7)}},
	}
	if got := run(t, msgs); len(got) != 0 {
		t.Fatalf("got %+v", got)
	}
}

func TestHooksGetGuildHeaderAndTabsOnly(t *testing.T) {
	var vaults []api.Vault
	var tabs []api.ChestSnapshot
	r := New()
	r.OnVault = func(v api.Vault) { vaults = append(vaults, v) }
	r.OnTab = func(s api.ChestSnapshot) { tabs = append(tabs, s) }
	for _, m := range readSamples(t, "../../../testdata/chest/banco-pessoal.jsonl") {
		r.Handle(m)
	}
	if len(vaults) != 0 || len(tabs) != 0 {
		t.Fatalf("personal bank sent: vaults=%+v tabs=%+v", vaults, tabs)
	}
	for _, m := range readSamples(t, "../../../testdata/chest/ilha-guild-e-banco.jsonl") {
		r.Handle(m)
	}
	if len(vaults) != 1 || len(vaults[0].Tabs) != 4 || !strings.Contains(vaults[0].Location, "@@ISLAND@") {
		t.Fatalf("vaults = %+v", vaults)
	}
	if v := vaults[0].Tabs[0]; v.Name != "LEVAR PARA  HO" || len(v.GameTabID) != 36 {
		t.Fatalf("first tab = %+v", v)
	}
	if len(tabs) != 3 {
		t.Fatalf("want 3 guild tabs, got %d", len(tabs))
	}
}

// openTabMsgs opens tab "A" (container guid(9)) with object 10 (3 pies) in slot 0 and object 11 (1 pie) in slot 1.
func openTabMsgs() []protocol.Message {
	return []protocol.Message{
		ev("evGuildVaultInfo", 0, map[byte]any{0: int64(1), 1: "loc", 2: guid(1), 3: []string{"A"}}),
		ev("evNewSimpleItem", 1, map[byte]any{0: int64(10), 1: int16(772), 2: int16(3), 4: int64(10_000)}),
		ev("evNewSimpleItem", 1, map[byte]any{0: int64(11), 1: int16(772), 2: int16(1), 4: int64(10_000)}),
		ev("evAttachItemContainer", 2, map[byte]any{0: int64(1), 1: guid(9), 2: guid(1), 3: []int64{10, 11, 0, 0}}),
	}
}

func units(s api.ChestSnapshot) int {
	n := 0
	for _, i := range s.Items {
		n += i.Qty
	}
	return n
}

func hooked(msgs []protocol.Message) []api.ChestSnapshot {
	var tabs []api.ChestSnapshot
	r := New()
	r.OnTab = func(s api.ChestSnapshot) { tabs = append(tabs, s) }
	for _, m := range msgs {
		r.Handle(m)
	}
	return tabs
}

func TestOpenTabFollowsWithdrawSplitAndDeposit(t *testing.T) {
	msgs := append(openTabMsgs(),
		// object 11 goes to the inventory (another container)
		ev("evInventoryPutItem", 3, map[byte]any{0: int64(11), 2: guid(8), 3: int16(2)}),
		// split: object 10 now holds 2, the new object 12 (1) goes to the inventory
		ev("evNewSimpleItem", 4, map[byte]any{0: int64(12), 1: int16(772), 2: int16(1), 4: int64(10_000)}),
		ev("evInventoryPutItem", 4, map[byte]any{0: int64(12), 1: int16(1), 2: guid(8), 3: int16(3)}),
		ev("evNewSimpleItem", 4, map[byte]any{0: int64(10), 1: int16(772), 2: int16(2), 4: int64(10_000)}),
		ev("evInventoryPutItem", 4, map[byte]any{0: int64(10), 2: guid(9), 3: int16(4)}),
		// deposit: object 13 (5) into slot 3
		ev("evNewSimpleItem", 5, map[byte]any{0: int64(13), 1: int16(772), 2: int16(5), 4: int64(10_000)}),
		ev("evInventoryPutItem", 5, map[byte]any{0: int64(13), 1: int16(3), 2: guid(9), 3: int16(5)}),
		ev("evDetachItemContainer", 6, map[byte]any{0: guid(9)}),
	)
	got := hooked(msgs)
	if len(got) != 2 {
		t.Fatalf("want the opening and the closing, got %d", len(got))
	}
	if units(got[0]) != 4 || units(got[1]) != 7 || len(got[1].Items) != 2 {
		t.Fatalf("opening %d units, closing %+v", units(got[0]), got[1].Items)
	}
	if !got[1].ReadAt.Equal(time.Unix(1_700_000_005, 0)) {
		t.Errorf("closing read at %v, want the last change", got[1].ReadAt)
	}
	if s := run(t, msgs); len(s) != 1 || units(s[0]) != 7 {
		t.Errorf("batch keeps the last reading: %+v", s)
	}
}

func TestOpenTabIsReadAgainAfterAQuietMoment(t *testing.T) {
	msgs := append(openTabMsgs(),
		ev("evInventoryPutItem", 10, map[byte]any{0: int64(11), 2: guid(8)}),
		ev("evInventoryDeleteItem", 11, map[byte]any{0: int64(10)}),
		ev("evMove", 13, map[byte]any{}), // 2 s after the last change: still waiting
	)
	if got := hooked(msgs); len(got) != 1 {
		t.Fatalf("read before the quiet moment: %d", len(got))
	}
	msgs = append(msgs, ev("evMove", 14, map[byte]any{}), ev("evDetachItemContainer", 15, map[byte]any{0: guid(9)}))
	got := hooked(msgs)
	if len(got) != 2 || len(got[1].Items) != 0 {
		t.Fatalf("want one more reading, empty, got %+v", got)
	}
}

func TestInventoryStateReplacesTheOpenTab(t *testing.T) {
	msgs := append(openTabMsgs(),
		ev("evInventoryState", 3, map[byte]any{0: []int64{0, 0, 11, 0}, 2: guid(9)}),
		ev("evInventoryState", 3, map[byte]any{0: []int64{10}, 2: guid(7)}), // another container
		ev("evDetachItemContainer", 4, map[byte]any{0: guid(9)}),
	)
	got := hooked(msgs)
	if len(got) != 2 || len(got[1].Items) != 1 || got[1].Items[0].Slot != 2 {
		t.Fatalf("got %+v", got)
	}
}

func TestClosedTabWithoutChangesIsNotSentAgain(t *testing.T) {
	msgs := append(openTabMsgs(), ev("evDetachItemContainer", 9, map[byte]any{0: guid(9)}),
		ev("evInventoryPutItem", 10, map[byte]any{0: int64(11), 2: guid(8)}))
	if got := hooked(msgs); len(got) != 1 {
		t.Fatalf("got %d readings", len(got))
	}
}
