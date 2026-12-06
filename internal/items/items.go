// Package items maps the item index the game sends to the unique item name
// (e.g. 7470 -> T6_MAIN_ARCANESTAFF_UNDEAD, enchantment 3).
//
// The table is generated from ao-bin-dumps/formatted/items.txt and changes
// with every game patch: run `go generate ./internal/items` after each patch.
package items

import (
	"strconv"
	"strings"
)

//go:generate go run gen/main.go

// Lookup returns the item name without the enchantment suffix and the
// enchantment level for a game item index. ok is false for an unknown index.
func Lookup(index int) (id string, enchant int, ok bool) {
	if index <= 0 || index >= len(names) || names[index] == "" {
		return "", 0, false
	}
	id = names[index]
	if i := strings.LastIndexByte(id, '@'); i >= 0 {
		if n, err := strconv.Atoi(id[i+1:]); err == nil {
			return id[:i], n, true
		}
	}
	return id, 0, true
}
