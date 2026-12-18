package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
)

type fakePassive struct {
	accounts []api.Account
	seasons  []api.Season
	tabs     [][]api.ChestSnapshot
}

func (f *fakePassive) SendAccount(_ context.Context, a api.Account) error {
	f.accounts = append(f.accounts, a)
	return nil
}

func (f *fakePassive) SendSeason(_ context.Context, s api.Season) error {
	f.seasons = append(f.seasons, s)
	return nil
}

func (f *fakePassive) SendWatchChests(_ context.Context, _ string, t []api.ChestSnapshot) error {
	f.tabs = append(f.tabs, t)
	return nil
}

func TestPassiveSendsWhatTheGameShowed(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	t0 := time.Date(2026, 12, 18, 10, 0, 0, 0, time.UTC)
	p := newPassive("0.13.0")
	board := func(level byte) protocol.Message {
		return protocol.Message{Time: t0, Kind: protocol.Event, Code: 150, Params: map[byte]any{
			1: []int16{1}, 2: []int16{2}, 3: []byte{level},
		}}
	}
	p.Handle(board(40))
	p.Handle(protocol.Message{Time: t0, Kind: protocol.Response, Code: 447, Params: map[byte]any{
		0: int32(36), 3: int64(100), 4: []string{"ChallengeLevelUp"}, 5: []int16{100},
	}})
	f := &fakePassive{}
	p.flush(context.Background(), log, f, t0)
	if len(f.accounts) != 1 || len(f.seasons) != 1 || f.seasons[0].Points != 100 {
		t.Fatalf("first flush: %d accounts, %+v", len(f.accounts), f.seasons)
	}
	// A new board right after: waits for the account gap.
	p.Handle(board(41))
	p.flush(context.Background(), log, f, t0.Add(time.Minute))
	if len(f.accounts) != 1 || len(f.seasons) != 1 {
		t.Fatalf("sent again too soon: %d accounts, %d seasons", len(f.accounts), len(f.seasons))
	}
	p.flush(context.Background(), log, f, t0.Add(accountGap+time.Minute))
	if len(f.accounts) != 2 || f.accounts[1].Board.Levels[0] != 41 {
		t.Fatalf("board after the gap: %+v", f.accounts)
	}
}

func TestPassiveDropsMarketWhenOff(t *testing.T) {
	p := newPassive("0.13.0")
	p.noteFrom("5.188.125.10")
	m := protocol.Message{Kind: protocol.Response, Code: 81, Params: map[byte]any{
		0: []string{`{"Id":1,"ItemTypeId":"T4_BAG","LocationId":"3008"}`},
	}}
	p.Handle(m)
	if len(p.market) != 0 {
		t.Fatal("market queued while off")
	}
	p.marketOn.Store(true)
	p.Handle(m)
	if b := <-p.market; b.server != 1 || len(b.orders) != 1 {
		t.Fatalf("batch = %+v", b)
	}
}
