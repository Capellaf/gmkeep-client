// Package account reads the player's own account as the game sends it
// (GMKeep ADR 0235 §2): the Destiny Board at every login and zone change
// (evFullAchievementInfo) and the banks of "Visão geral de bens"
// (opAssetOverview). Messages are matched by name: codes change with patches.
package account

import (
	"crypto/sha256"
	"encoding/json"
	"strings"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

// valueScale is the factor of the silver values the game sends (x10^4).
const valueScale = 10_000

// Reader keeps the latest board and banks and what changed since Take.
type Reader struct {
	board, assets         *api.Account
	boardHash, assetsHash [32]byte
	sentBoard, sentAssets [32]byte
}

// New returns an account reader.
func New() *Reader { return &Reader{} }

// Handle receives one decoded message.
func (r *Reader) Handle(m protocol.Message) {
	switch {
	case m.Kind == protocol.Event && m.EventName() == "evFullAchievementInfo":
		r.achievements(m)
	case m.Kind == protocol.Response && m.OperationName() == "opAssetOverview":
		r.assetOverview(m)
	}
}

// achievements: [1] completed node indices, [2] nodes in progress, [3] their
// levels (aligned with [2]).
func (r *Reader) achievements(m protocol.Message) {
	done, ok1 := Ints(m.Params[1])
	prog, ok2 := Ints(m.Params[2])
	levels, ok3 := Ints(m.Params[3])
	if !ok1 || !ok2 || !ok3 || len(prog) != len(levels) {
		return
	}
	b := &api.AccountBoard{Completed: done, InProgress: prog, Levels: levels}
	h := hash(b)
	if h == r.boardHash {
		return
	}
	b.ReadAt = m.Time.UTC()
	r.board, r.boardHash = &api.Account{Board: b}, h
}

// assetOverview: [2] cluster ids, [4] item count, [5] estimated value
// (x10^4) and [8] bank names, one entry per bank.
func (r *Reader) assetOverview(m protocol.Message) {
	clusters, _ := m.Params[2].([]string)
	counts, ok1 := Ints(m.Params[4])
	values, ok2 := Int64s(m.Params[5])
	names, _ := m.Params[8].([]string)
	if !ok1 || !ok2 || len(clusters) == 0 || len(counts) != len(clusters) || len(values) != len(clusters) {
		return
	}
	banks := make([]api.AccountBank, 0, len(clusters))
	for i, c := range clusters {
		b := api.AccountBank{Cluster: c, Items: counts[i], Value: values[i] / valueScale}
		if i < len(names) {
			b.Name = strings.TrimSpace(names[i])
		}
		banks = append(banks, b)
	}
	a := &api.AccountAssets{Banks: banks}
	h := hash(a)
	if h == r.assetsHash {
		return
	}
	a.ReadAt = m.Time.UTC()
	r.assets, r.assetsHash = &api.Account{Assets: a}, h
}

// Take returns what changed since the last Done, and false when nothing did.
func (r *Reader) Take() (api.Account, bool) {
	var out api.Account
	if r.board != nil && r.boardHash != r.sentBoard {
		out.Board = r.board.Board
	}
	if r.assets != nil && r.assetsHash != r.sentAssets {
		out.Assets = r.assets.Assets
	}
	return out, out.Board != nil || out.Assets != nil
}

// Done marks what Take returned as sent.
func (r *Reader) Done(a api.Account) {
	if a.Board != nil {
		r.sentBoard = r.boardHash
	}
	if a.Assets != nil {
		r.sentAssets = r.assetsHash
	}
}

func hash(v any) [32]byte {
	raw, _ := json.Marshal(v)
	return sha256.Sum256(raw)
}

// Ints reads a Photon numeric array as ints.
func Ints(v any) ([]int, bool) {
	switch a := v.(type) {
	case []byte:
		out := make([]int, len(a))
		for i, x := range a {
			out[i] = int(x)
		}
		return out, true
	case []int16:
		out := make([]int, len(a))
		for i, x := range a {
			out[i] = int(x)
		}
		return out, true
	case []int32:
		out := make([]int, len(a))
		for i, x := range a {
			out[i] = int(x)
		}
		return out, true
	case []int64:
		out := make([]int, len(a))
		for i, x := range a {
			out[i] = int(x)
		}
		return out, true
	}
	return nil, false
}

// Int64s reads a Photon numeric array as int64.
func Int64s(v any) ([]int64, bool) {
	if a, ok := v.([]int64); ok {
		return a, true
	}
	ints, ok := Ints(v)
	out := make([]int64, len(ints))
	for i, x := range ints {
		out[i] = int64(x)
	}
	return out, ok
}
