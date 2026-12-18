package app

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/aodp"
	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/readers/account"
	"github.com/Capellaf/gmkeep-client/internal/readers/chest"
	"github.com/Capellaf/gmkeep-client/internal/readers/season"
)

// Passive reads of the guild watch (GMKeep ADR 0235): with the client in the
// tray, what the player opens in the game goes to GMKeep on its own, with no
// reading started: the player's Destiny Board and banks, the guild chest tabs
// (the app keeps only those linked to an asset), the guild season window, and
// the market orders, which go to the Albion Data Project when the app turns it
// on. Only what the game already sent to this PC; nothing is ever sent to the
// game.
var (
	// passiveEvery: how often what was read is looked at and sent.
	passiveEvery = 10 * time.Second
	// accountGap: the account goes at most this often (the board comes at every zone change).
	accountGap = 10 * time.Minute
	// chestQuiet: tabs go once no new tab was opened for this long.
	chestQuiet = 5 * time.Second
	// marketQueue: market answers waiting for the AODP; more are dropped.
	marketQueue = 8
)

type passiveSender interface {
	SendAccount(ctx context.Context, a api.Account) error
	SendSeason(ctx context.Context, s api.Season) error
	SendWatchChests(ctx context.Context, clientVersion string, tabs []api.ChestSnapshot) error
}

type marketBatch struct {
	server int
	base   string
	orders []aodp.Order
}

type passive struct {
	mu       sync.Mutex
	version  string
	acct     *account.Reader
	season   *season.Reader
	chest    *chest.Reader
	tabs     map[string]api.ChestSnapshot
	lastTab  time.Time
	sentAcct time.Time
	location string
	server   int
	base     string

	marketOn atomic.Bool
	market   chan marketBatch
}

func newPassive(version string) *passive {
	p := &passive{
		version: version,
		acct:    account.New(),
		season:  season.New(),
		tabs:    map[string]api.ChestSnapshot{},
		market:  make(chan marketBatch, marketQueue),
	}
	p.newChest()
	return p
}

// newChest starts a fresh chest reader: on a zone change the item objects of
// the old zone are gone, so the reader does not grow for hours.
func (p *passive) newChest() {
	p.chest = chest.New()
	p.chest.OnTab = func(s api.ChestSnapshot) {
		p.tabs[s.GameTabID] = s
		p.lastTab = s.ReadAt
	}
}

// noteFrom remembers the realm of the game server a packet came from.
func (p *passive) noteFrom(ip string) {
	if id, base := aodp.Server(ip); id != 0 {
		p.mu.Lock()
		p.server, p.base = id, base
		p.mu.Unlock()
	}
}

// Handle receives every decoded message of the watch.
func (p *passive) Handle(m protocol.Message) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if m.Kind == protocol.Response && m.OperationName() == "opJoin" {
		if loc, ok := m.Params[8].(string); ok {
			p.location = loc
		}
		p.newChest()
	}
	p.acct.Handle(m)
	p.season.Handle(m)
	p.chest.Handle(m)
	if m.Kind == protocol.Response && p.marketOn.Load() {
		switch m.OperationName() {
		case "opAuctionGetOffers", "opAuctionGetRequests":
			raw, _ := m.Params[0].([]string)
			orders := aodp.Orders(raw, p.location)
			if len(orders) > 0 && p.server != 0 {
				select {
				case p.market <- marketBatch{p.server, p.base, orders}:
				default: // the AODP is slow: this answer is dropped
				}
			}
		}
	}
}

// flush sends what is due. A failed send stays for the next round.
func (p *passive) flush(ctx context.Context, log *slog.Logger, send passiveSender, now time.Time) {
	p.mu.Lock()
	acct, acctOK := p.acct.Take()
	if acctOK && !p.sentAcct.IsZero() && now.Sub(p.sentAcct) < accountGap {
		acctOK = false
	}
	seasonRead, seasonOK := p.season.Take()
	var tabs []api.ChestSnapshot
	if len(p.tabs) > 0 && now.Sub(p.lastTab) >= chestQuiet {
		for _, t := range p.tabs {
			tabs = append(tabs, t)
		}
		p.tabs = map[string]api.ChestSnapshot{}
	}
	p.mu.Unlock()

	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if acctOK {
		if err := send.SendAccount(c, acct); err != nil {
			log.Warn("account not sent", "err", err)
		} else {
			p.mu.Lock()
			p.acct.Done(acct)
			p.sentAcct = now
			p.mu.Unlock()
			log.Info("account sent", "board", acct.Board != nil, "assets", acct.Assets != nil)
		}
	}
	if seasonOK {
		if err := send.SendSeason(c, seasonRead); err != nil {
			log.Warn("season not sent", "err", err)
		} else {
			p.mu.Lock()
			p.season.Done()
			p.mu.Unlock()
			log.Info("season sent", "season", seasonRead.Season, "points", seasonRead.Points)
		}
	}
	if len(tabs) > 0 {
		if err := send.SendWatchChests(c, p.version, tabs); err != nil {
			// Not kept: the tab goes again the next time someone opens it.
			log.Warn("chest tabs not sent", "err", err, "tabs", len(tabs))
		} else {
			log.Info("chest tabs sent", "tabs", len(tabs))
		}
	}
}

// run sends what is due every passiveEvery until ctx ends or stop closes.
func (p *passive) run(ctx context.Context, log *slog.Logger, send passiveSender, stop <-chan struct{}) {
	tick := time.NewTicker(passiveEvery)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case <-tick.C:
		}
		p.flush(ctx, log, send, time.Now())
	}
}

// uploadMarket sends the queued market answers to the AODP, one at a time.
func (p *passive) uploadMarket(ctx context.Context, log *slog.Logger, up *aodp.Uploader, stop <-chan struct{}) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case b := <-p.market:
			if !p.marketOn.Load() {
				continue
			}
			c, cancel := context.WithTimeout(ctx, time.Minute)
			err := up.SendOrders(c, b.base, b.server, b.orders)
			cancel()
			if err != nil {
				log.Warn("market not sent to the AODP", "err", err)
				continue
			}
			log.Info("market sent to the AODP", "orders", len(b.orders))
		}
	}
}
