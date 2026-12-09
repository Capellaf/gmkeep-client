// Package roster reads who of the guild is online in the game, for the guild
// watch (ADR 0135 do GMKeep).
//
// At login the game sends evGuildUpdate (103) with every member: [2] names and
// [3] online. After that, evGuildPlayerUpdated (104) comes for each member who
// logs in ([2] = true) or out ([2] missing), with [1] the name. The whole list
// does not come again on a zone change, so before a login seen by the reader
// the list is partial. Formats: docs/leituras.md.
package roster

import (
	"sort"
	"strings"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// Game codes this reader uses.
const (
	evGuildUpdate        = 103
	evGuildPlayerUpdated = 104
)

// Reader keeps the online state of the guild members it saw.
type Reader struct {
	complete bool
	// online maps a lower-case name to the name as the game writes it, for
	// members online now.
	online map[string]string
}

// New returns an empty roster reader.
func New() *Reader { return &Reader{online: map[string]string{}} }

// Handle receives one decoded message; it reports whether the list changed.
func (r *Reader) Handle(m protocol.Message) bool {
	if m.Kind != protocol.Event {
		return false
	}
	switch m.Code {
	case evGuildUpdate:
		names, ok := m.Params[2].([]string)
		online, ok2 := m.Params[3].([]bool)
		// The small evGuildUpdate (fame, silver, crest) has no members.
		if !ok || !ok2 || len(names) != len(online) {
			return false
		}
		next := map[string]string{}
		for i, n := range names {
			if online[i] && n != "" {
				next[strings.ToLower(n)] = n
			}
		}
		changed := !r.complete || !same(r.online, next)
		r.complete, r.online = true, next
		return changed
	case evGuildPlayerUpdated:
		name, _ := m.Params[1].(string)
		if name == "" {
			return false
		}
		key := strings.ToLower(name)
		on, _ := m.Params[2].(bool)
		_, was := r.online[key]
		if on {
			r.online[key] = name
		} else {
			delete(r.online, key)
		}
		return on != was
	}
	return false
}

// Roster returns the online list, sorted.
func (r *Reader) Roster() api.Roster {
	out := api.Roster{Complete: r.complete, Online: make([]string, 0, len(r.online))}
	for _, n := range r.online {
		out.Online = append(out.Online, n)
	}
	sort.Strings(out.Online)
	return out
}

func same(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k := range a {
		if _, ok := b[k]; !ok {
			return false
		}
	}
	return true
}
