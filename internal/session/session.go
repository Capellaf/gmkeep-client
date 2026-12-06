// Package session runs one reading: it records the game traffic to the
// session folder, sends a heartbeat every minute, and when the reading stops
// it runs the readers, builds the batch and sends it, retrying with a growing
// wait. A batch that could not be sent goes on the next start.
package session

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/capture"
	"github.com/Capellaf/gmkeep-client/internal/items"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/readers/chest"
	"github.com/Capellaf/gmkeep-client/internal/readers/loot"
	"github.com/Capellaf/gmkeep-client/internal/readers/meter"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

// API is the part of the GMKeep API a session uses.
type API interface {
	Heartbeat(ctx context.Context, sessionID string) (*api.HeartbeatResponse, error)
	Stop(ctx context.Context, sessionID string) error
	Import(ctx context.Context, b *api.Batch) error
}

// StartCapture starts the passive capture, calling handle for every game
// packet, and returns once it is running.
type StartCapture func(handle capture.Handler) error

// StopReason says why a recording ended.
type StopReason string

const (
	StoppedByUser   StopReason = "user"   // tray "Parar leitura"
	StoppedByApp    StopReason = "app"    // heartbeat answered stop
	StoppedByServer StopReason = "server" // token revoked or session closed
	StoppedByExit   StopReason = "exit"   // the context ended (program closing)
)

// Runner runs sessions. Zero values of the optional fields get defaults.
type Runner struct {
	Sessions *store.Sessions
	API      API
	Version  string
	Log      *slog.Logger

	HeartbeatEvery time.Duration // default 60 s
	FlushEvery     time.Duration // default 15 s
	MaxAttempts    int           // sends per start; default 6
	FirstBackoff   time.Duration // default 2 s, doubles each try
	MaxBackoff     time.Duration // default 2 min
	Now            func() time.Time
	Sleep          func(ctx context.Context, d time.Duration) error
	// Readers returns the readers for the session modes; default ReadersFor.
	Readers func(modes []string) []protocol.Reader
}

func (r *Runner) defaults() {
	if r.Log == nil {
		r.Log = slog.New(slog.NewTextHandler(os.Stderr, nil))
	}
	if r.HeartbeatEvery <= 0 {
		r.HeartbeatEvery = 60 * time.Second
	}
	if r.FlushEvery <= 0 {
		r.FlushEvery = 15 * time.Second
	}
	if r.MaxAttempts <= 0 {
		r.MaxAttempts = 6
	}
	if r.FirstBackoff <= 0 {
		r.FirstBackoff = 2 * time.Second
	}
	if r.MaxBackoff <= 0 {
		r.MaxBackoff = 2 * time.Minute
	}
	if r.Now == nil {
		r.Now = time.Now
	}
	if r.Sleep == nil {
		r.Sleep = sleepCtx
	}
	if r.Readers == nil {
		r.Readers = ReadersFor
	}
}

// ReadersFor returns the readers turned on by the session modes.
func ReadersFor(modes []string) []protocol.Reader {
	lr := loot.New()
	lr.ItemName = itemName
	all := []protocol.Reader{chest.New(), lr, meter.New()}
	var out []protocol.Reader
	for _, rd := range all {
		for _, m := range modes {
			if rd.Mode() == m {
				out = append(out, rd)
				break
			}
		}
	}
	return out
}

// itemName gives the unique item name with the enchantment suffix
// ("T6_2H_LONGBOW@2") for a game item index.
func itemName(index int) (string, bool) {
	id, enchant, ok := items.Lookup(index)
	if !ok {
		return "", false
	}
	if enchant > 0 {
		id += "@" + strconv.Itoa(enchant)
	}
	return id, true
}

// Record captures the game traffic of a session until stop is closed, the
// app answers stop to a heartbeat, the server refuses the session, or ctx
// ends. The raw capture is closed before it returns.
func (r *Runner) Record(ctx context.Context, meta *store.Meta, start StartCapture, stop <-chan struct{}) (StopReason, error) {
	r.defaults()
	if meta.StartedAt.IsZero() {
		meta.StartedAt = r.Now().UTC()
	}
	meta, err := r.Sessions.Create(meta)
	if err != nil {
		return "", err
	}
	if !meta.StoppedAt.IsZero() {
		return "", fmt.Errorf("session %s already stopped", meta.ID)
	}
	raw, err := protocol.CreateRaw(r.Sessions.RawPath(meta.ID))
	if err != nil {
		return "", err
	}
	defer raw.Close()
	if err := start(func(ts time.Time, from string, payload []byte) {
		_ = raw.Write(ts, from, payload)
	}); err != nil {
		return "", fmt.Errorf("start capture: %w", err)
	}
	r.Log.Info("session recording", "session", meta.ID, "modes", meta.Modes)

	reason := r.waitStop(ctx, meta.ID, raw, stop)
	if err := raw.Close(); err != nil {
		r.Log.Warn("close raw capture", "session", meta.ID, "err", err)
	}
	meta.StoppedAt = r.Now().UTC()
	r.Log.Info("session stopped", "session", meta.ID, "reason", reason, "packets", raw.Packets())
	return reason, r.Sessions.Save(meta)
}

func (r *Runner) waitStop(ctx context.Context, id string, raw *protocol.RawWriter, stop <-chan struct{}) StopReason {
	beat := time.NewTicker(r.HeartbeatEvery)
	defer beat.Stop()
	flush := time.NewTicker(r.FlushEvery)
	defer flush.Stop()
	for {
		select {
		case <-ctx.Done():
			return StoppedByExit
		case <-stop:
			return StoppedByUser
		case <-flush.C:
			if err := raw.Flush(); err != nil {
				r.Log.Warn("flush raw capture", "session", id, "err", err)
			}
		case <-beat.C:
			hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			res, err := r.API.Heartbeat(hctx, id)
			cancel()
			switch {
			case err == nil && res.Stop:
				return StoppedByApp
			case api.HasCode(err, api.CodeInvalidToken), api.HasCode(err, api.CodeSessionClosed):
				r.Log.Warn("server refused the session", "session", id, "err", err)
				return StoppedByServer
			case err != nil:
				r.Log.Warn("heartbeat failed", "session", id, "err", err)
			}
		}
	}
}

// Finish tells the app the reading stopped, builds the batch if needed and
// sends it. The batch stays pending when sending fails.
func (r *Runner) Finish(ctx context.Context, id string) error {
	r.defaults()
	meta, err := r.Sessions.Load(id)
	if err != nil {
		return err
	}
	if !meta.Pending() {
		return nil
	}
	if meta.StoppedAt.IsZero() {
		// The program ended while recording: stop at the last packet written.
		meta.StoppedAt = r.Now().UTC()
		if st, err := os.Stat(r.Sessions.RawPath(id)); err == nil {
			meta.StoppedAt = st.ModTime().UTC()
		}
		if err := r.Sessions.Save(meta); err != nil {
			return err
		}
	}
	if err := r.retry(ctx, "stop", func(c context.Context) error { return r.API.Stop(c, id) }); err != nil {
		r.Log.Warn("stop not confirmed; sending the batch anyway", "session", id, "err", err)
	}
	b, err := r.Sessions.LoadBatch(id)
	if errors.Is(err, fs.ErrNotExist) {
		b, err = r.Build(meta)
	}
	if err != nil {
		return err
	}
	return r.send(ctx, meta, b)
}

// Build runs the session readers over the raw capture and keeps the sealed batch.
func (r *Runner) Build(meta *store.Meta) (*api.Batch, error) {
	r.defaults()
	readers := r.Readers(meta.Modes)
	err := protocol.Replay(r.Sessions.RawPath(meta.ID), func(m protocol.Message) {
		for _, rd := range readers {
			rd.Handle(m)
		}
	})
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("read raw capture: %w", err)
	}
	b := api.NewBatch(meta.ID, r.Version, meta.Modes, meta.StartedAt, meta.StoppedAt)
	for _, rd := range readers {
		rd.Contribute(b)
	}
	if err := b.Seal(); err != nil {
		return nil, err
	}
	if err := r.Sessions.SaveBatch(b); err != nil {
		return nil, err
	}
	meta.BuiltAt = r.Now().UTC()
	return b, r.Sessions.Save(meta)
}

func (r *Runner) send(ctx context.Context, meta *store.Meta, b *api.Batch) error {
	err := r.retry(ctx, "import", func(c context.Context) error {
		meta.Attempts++
		return r.API.Import(c, b)
	})
	if err != nil {
		meta.LastError = err.Error()
		_ = r.Sessions.Save(meta)
		return err
	}
	meta.SentAt = r.Now().UTC()
	meta.LastError = ""
	r.Log.Info("batch sent", "session", meta.ID, "import_hash", b.ImportHash)
	return r.Sessions.Save(meta)
}

// retry calls fn until it succeeds, fails for good, or MaxAttempts is reached,
// waiting FirstBackoff, then twice as long each time, up to MaxBackoff.
func (r *Runner) retry(ctx context.Context, what string, fn func(context.Context) error) error {
	wait := r.FirstBackoff
	var err error
	for attempt := 1; attempt <= r.MaxAttempts; attempt++ {
		c, cancel := context.WithTimeout(ctx, 2*time.Minute)
		err = fn(c)
		cancel()
		if err == nil || !api.IsRetryable(err) {
			return err
		}
		if attempt == r.MaxAttempts {
			break
		}
		r.Log.Warn(what+" failed; retrying", "attempt", attempt, "wait", wait, "err", err)
		if serr := r.Sleep(ctx, wait); serr != nil {
			return errors.Join(err, serr)
		}
		wait = min(wait*2, r.MaxBackoff)
	}
	return err
}

// SendPending finishes every session left from earlier runs (stopped but not
// sent, or cut off while recording), except the session being recorded now
// (skip), then removes old raw captures. It goes on after a failed session and
// returns all errors joined.
func (r *Runner) SendPending(ctx context.Context, skip string) error {
	r.defaults()
	pending, err := r.Sessions.Pending()
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range pending {
		if m.ID == skip {
			continue
		}
		if err := r.Finish(ctx, m.ID); err != nil {
			errs = append(errs, fmt.Errorf("session %s: %w", m.ID, err))
			var up *api.UpgradeError
			if errors.As(err, &up) || api.HasCode(err, api.CodeInvalidToken) || ctx.Err() != nil {
				break
			}
		}
	}
	if removed, err := r.Sessions.Cleanup(r.Now()); err != nil {
		errs = append(errs, err)
	} else if len(removed) > 0 {
		r.Log.Info("removed old sessions", "sessions", removed)
	}
	return errors.Join(errs...)
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}
