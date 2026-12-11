package session

import (
	"context"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/readers/chest"
)

// liveEvent is one thing to send in the chest_live phase: a guild chest
// header or a guild tab.
type liveEvent struct {
	vault *api.Vault
	tab   *api.ChestSnapshot
}

// liveQueue is how many headers and tabs wait to be sent before new ones are dropped.
const liveQueue = 256

// ChestLive runs the chest_live phase of session id (ADR 0101 §5): it reads
// the game traffic and sends each guild chest header and each guild tab as
// soon as they are seen. The personal bank never leaves the PC. It sends a
// heartbeat every LiveBeatEvery and ends on the app's stop, on stop, when the
// server refuses the session, when ctx ends, after LiveIdle without a new
// tab, or when a later start asks for the PC (CheckNow): every tab was already
// sent, so a new reading never waits for this phase. Nothing is written to disk.
func (r *Runner) ChestLive(ctx context.Context, id string, start StartCapture, stop <-chan struct{}) (StopReason, error) {
	return r.chestLive(ctx, id, func(handle func(protocol.Message)) error {
		var mu sync.Mutex
		dec := protocol.NewDecoder(handle)
		return start(func(ts time.Time, _ string, payload []byte) {
			mu.Lock()
			dec.Feed(ts, payload)
			mu.Unlock()
		})
	}, stop)
}

// chestLive is ChestLive with the capture already decoded: subscribe starts
// calling handle with every game message.
func (r *Runner) chestLive(ctx context.Context, id string, subscribe func(handle func(protocol.Message)) error, stop <-chan struct{}) (StopReason, error) {
	r.defaults()
	events := make(chan liveEvent, liveQueue)
	var done atomic.Bool
	push := func(e liveEvent) {
		if done.Load() {
			return
		}
		select {
		case events <- e:
		default:
			r.Log.Warn("live queue full; dropped", "session", id)
		}
	}
	rd := chest.New()
	rd.OnVault = func(v api.Vault) { push(liveEvent{vault: &v}) }
	rd.OnTab = func(s api.ChestSnapshot) { push(liveEvent{tab: &s}) }
	defer done.Store(true)
	if err := subscribe(func(m protocol.Message) {
		if !done.Load() {
			rd.Handle(m)
		}
	}); err != nil {
		return "", err
	}
	r.Log.Info("chest live started", "session", id)

	beat := time.NewTicker(r.LiveBeatEvery)
	defer beat.Stop()
	idle := time.NewTimer(r.LiveIdle)
	defer idle.Stop()
	reason := func() StopReason {
		for {
			select {
			case <-ctx.Done():
				return StoppedByExit
			case <-stop:
				return StoppedByUser
			case <-idle.C:
				return StoppedByIdle
			case <-r.CheckNow:
				return StoppedByYield
			case <-beat.C:
				hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
				res, err := r.API.Heartbeat(hctx, id, nil, nil)
				cancel()
				switch {
				case err == nil && res.Stop:
					return StoppedByApp
				case refused(err):
					r.Log.Warn("server refused the session", "session", id, "err", err)
					return StoppedByServer
				case err != nil:
					r.Log.Warn("heartbeat failed", "session", id, "err", err)
				}
			case e := <-events:
				if e.tab != nil {
					idle.Reset(r.LiveIdle)
				}
				if err := r.sendLive(ctx, id, e); refused(err) {
					r.Log.Warn("server refused the session", "session", id, "err", err)
					return StoppedByServer
				}
			}
		}
	}()
	r.Log.Info("chest live stopped", "session", id, "reason", reason)
	return reason, nil
}

// sendLive sends one header or tab, trying once more after a network or
// server error; a second failure is logged and the reading goes on.
func (r *Runner) sendLive(ctx context.Context, id string, e liveEvent) error {
	send := func() error {
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		defer cancel()
		if e.vault != nil {
			return r.API.LiveVault(c, id, *e.vault)
		}
		return r.API.LiveTab(c, id, *e.tab)
	}
	err := send()
	if err != nil && api.IsRetryable(err) {
		r.Log.Warn("live send failed; retrying once", "session", id, "err", err)
		err = send()
	}
	if err != nil {
		r.Log.Warn("live send failed", "session", id, "err", err)
	}
	return err
}

// refused reports whether the server ended the session for good.
func refused(err error) bool {
	return api.HasCode(err, api.CodeInvalidToken) || api.HasCode(err, api.CodeSessionClosed)
}
