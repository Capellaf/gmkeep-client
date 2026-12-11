// Package session runs one reading: it records the game traffic to the
// session folder, sends a heartbeat with what the ZvZ readers have counted
// (every minute, or at the app's next_in with what is new while the app takes
// live sends, ADR 0122), and when the reading stops it runs the readers, builds the
// batch and sends it, retrying with a growing wait. A batch that could not be
// sent goes on the next start. After a ZvZ reading the app may hand over a
// chest_live session, run by ChestLive.
package session

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"math/rand/v2"
	"os"
	"strconv"
	"sync"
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
	Heartbeat(ctx context.Context, sessionID string, counters *api.Counters, delta *api.LiveDelta) (*api.HeartbeatResponse, error)
	Stop(ctx context.Context, sessionID string) error
	Import(ctx context.Context, b *api.Batch) (*api.ImportResponse, error)
	LiveVault(ctx context.Context, sessionID string, v api.Vault) error
	LiveTab(ctx context.Context, sessionID string, s api.ChestSnapshot) error
	Reprocess(ctx context.Context, sessionID string, m *api.Meter) (*api.ReprocessResponse, error)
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
	StoppedByIdle   StopReason = "idle"   // chest_live: no new tab for LiveIdle
	StoppedByCancel StopReason = "cancel" // heartbeat answered cancel: nothing is sent
	StoppedByYield  StopReason = "yield"  // chest_live: a later start asked for the PC (CheckNow)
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
	LiveBeatEvery  time.Duration // chest_live heartbeat; default 5 s
	LiveIdle       time.Duration // chest_live ends with no new tab; default 30 min
	Now            func() time.Time
	Sleep          func(ctx context.Context, d time.Duration) error
	// Readers returns the readers for the session modes; default ReadersFor.
	Readers func(modes []string) []protocol.Reader
	// CheckNow makes a recording send its heartbeat at once (a later start asks, ADR 0115 §4) and ends a chest_live
	// phase, which only sends what it already read, so the new reading gets the PC; nil = never.
	CheckNow <-chan struct{}
	// LiveFirstBeat is the first heartbeat of a loot/meter reading, which asks the app whether it takes live
	// sends (ADR 0122); default 15 s.
	LiveFirstBeat time.Duration
	// Jitter spreads the live sends of the readers of a guild; default 0 to 3 s at random.
	Jitter func() time.Duration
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
	if r.LiveBeatEvery <= 0 {
		r.LiveBeatEvery = 5 * time.Second
	}
	if r.LiveIdle <= 0 {
		r.LiveIdle = 30 * time.Minute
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
	if r.LiveFirstBeat <= 0 {
		r.LiveFirstBeat = 15 * time.Second
	}
	if r.Jitter == nil {
		r.Jitter = func() time.Duration { return time.Duration(rand.Int64N(int64(3 * time.Second))) }
	}
}

// A ZvZ reader that is one part of the ZvZ (loot or meter) says which; with
// "only" in the link, the other parts stay off (ADR 0114 §3).
type partReader interface{ Part() string }

// ReaderModes is what turns the readers of a session on: its modes and, when
// the link narrowed the ZvZ to some parts, those parts in place of "zvz".
func ReaderModes(meta *store.Meta) []string {
	if len(meta.Only) == 0 {
		return meta.Modes
	}
	var out []string
	for _, m := range meta.Modes {
		if m != api.ModeZvZ {
			out = append(out, m)
		}
	}
	return append(out, meta.Only...)
}

// ReadersFor returns the readers turned on by the session modes (or parts).
func ReadersFor(modes []string) []protocol.Reader {
	lr := loot.New()
	lr.ItemName = itemName
	mr := meter.New()
	mr.ItemName = itemName
	all := []protocol.Reader{chest.New(), lr, mr}
	var out []protocol.Reader
	for _, rd := range all {
		part := ""
		if p, ok := rd.(partReader); ok {
			part = p.Part()
		}
		for _, m := range modes {
			if rd.Mode() == m || (part != "" && part == m) {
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
	count := r.newCounter(ReaderModes(meta))
	if err := start(func(ts time.Time, from string, payload []byte) {
		_ = raw.Write(ts, from, payload)
		count.feed(ts, payload)
	}); err != nil {
		return "", fmt.Errorf("start capture: %w", err)
	}
	r.Log.Info("session recording", "session", meta.ID, "modes", meta.Modes, "only", meta.Only)

	reason := r.waitStop(ctx, meta.ID, raw, count, stop)
	if err := raw.Close(); err != nil {
		r.Log.Warn("close raw capture", "session", meta.ID, "err", err)
	}
	meta.StoppedAt = r.Now().UTC()
	r.Log.Info("session stopped", "session", meta.ID, "reason", reason, "packets", raw.Packets())
	if reason == StoppedByCancel {
		// Cancelled in the app: what was read is dropped, never sent.
		return reason, r.Sessions.Remove(meta.ID)
	}
	return reason, r.Sessions.Save(meta)
}

func (r *Runner) waitStop(ctx context.Context, id string, raw *protocol.RawWriter, count *counter, stop <-chan struct{}) StopReason {
	// A loot/meter reading beats early once to learn whether the app takes live sends (ADR 0122); after that the
	// app says when (next_in). An older app answers no next_in: every HeartbeatEvery, nothing but the counters.
	wait := r.HeartbeatEvery
	if count != nil && r.LiveFirstBeat < wait {
		wait = r.LiveFirstBeat
	}
	beat := time.NewTimer(wait)
	defer beat.Stop()
	flush := time.NewTicker(r.FlushEvery)
	defer flush.Stop()
	live := &liveSender{}
	// The last next_in the app gave: a failed beat tries again at the same pace.
	nextIn := 0
	next := func(res *api.HeartbeatResponse) {
		if res != nil {
			nextIn = res.NextIn
		}
		d := r.HeartbeatEvery
		if nextIn > 0 {
			d = time.Duration(nextIn)*time.Second + r.Jitter()
		}
		beat.Reset(d)
	}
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
			res, reason, done := r.beat(ctx, id, count, live)
			if done {
				return reason
			}
			next(res)
		case <-r.CheckNow:
			r.Log.Info("checking the session now", "session", id)
			res, reason, done := r.beat(ctx, id, count, live)
			if done {
				return reason
			}
			if !beat.Stop() {
				select {
				case <-beat.C:
				default:
				}
			}
			next(res)
		}
	}
}

// beat sends one heartbeat, with what is new when the app takes live sends; done is true when the answer ends the
// recording.
func (r *Runner) beat(ctx context.Context, id string, count *counter, live *liveSender) (*api.HeartbeatResponse, StopReason, bool) {
	var delta *api.LiveDelta
	var counters *api.Counters
	if count != nil {
		from := -1
		if live.on {
			from = live.effects
		}
		snap := count.snapshot(from)
		counters = countersOf(snap)
		if live.on {
			delta = live.next(snap)
		}
	}
	hctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	res, err := r.API.Heartbeat(hctx, id, counters, delta)
	cancel()
	switch {
	case err == nil && res.Cancel:
		return res, StoppedByCancel, true
	case err == nil && res.Stop:
		return res, StoppedByApp, true
	case api.HasCode(err, api.CodeInvalidToken), api.HasCode(err, api.CodeSessionClosed):
		r.Log.Warn("server refused the session", "session", id, "err", err)
		return nil, StoppedByServer, true
	case err != nil && delta != nil && (api.HasCode(err, api.CodeInvalidBody) || api.HasCode(err, api.CodeTooLarge)):
		// The app will never take this delta: drop it (the batch at the end still carries everything).
		r.Log.Warn("live send refused, dropped", "session", id, "seq", delta.Seq, "err", err)
		live.ack()
	case err != nil:
		// Kept: what was not acknowledged goes again in the next send.
		r.Log.Warn("heartbeat failed", "session", id, "err", err)
	default:
		if delta != nil {
			live.ack()
		}
		live.on = res.Live && res.NextIn > 0
	}
	return res, "", false
}

// Most loots and deaths one live send carries; the rest goes in the next one (the app takes up to 256 KB).
const liveMaxRows = 500

// liveSender keeps what a live reading already sent (ADR 0122 §1): the loots by event hash, the deaths by time and
// names, the meter by its content and how many effect hits (ADR 0154 §8). A send counts only once the app answered it.
type liveSender struct {
	on      bool
	seq     int
	loot    map[string]bool
	deaths  map[string]bool
	meter   string
	effects int
	pending struct {
		loot, deaths []string
		meter        string
		effects      int
	}
}

func deathKey(d api.Death) string {
	return d.TS.UTC().Format(time.RFC3339Nano) + "|" + d.VictimName + "|" + d.KillerName
}

func lootKey(l api.LootEvent) string {
	if l.EventHash != "" {
		return l.EventHash
	}
	return l.TS.UTC().Format(time.RFC3339Nano) + "|" + l.LooterName + "|" + l.ItemID + "|" + strconv.Itoa(l.Qty)
}

// next returns what is new since the last acknowledged send, or nil when nothing is.
func (l *liveSender) next(b *api.Batch) *api.LiveDelta {
	if l.loot == nil {
		l.loot, l.deaths = map[string]bool{}, map[string]bool{}
	}
	d := &api.LiveDelta{Loot: []api.LootEvent{}, Deaths: []api.Death{}}
	l.pending.loot, l.pending.deaths, l.pending.meter, l.pending.effects = nil, nil, "", l.effects
	for _, e := range b.Loot {
		if k := lootKey(e); !l.loot[k] && len(d.Loot) < liveMaxRows {
			d.Loot = append(d.Loot, e)
			l.pending.loot = append(l.pending.loot, k)
		}
	}
	for _, e := range b.Deaths {
		if k := deathKey(e); !l.deaths[k] && len(d.Deaths) < liveMaxRows {
			d.Deaths = append(d.Deaths, e)
			l.pending.deaths = append(l.pending.deaths, k)
		}
	}
	if b.Meter != nil && len(b.Meter.Players) > 0 {
		if raw, err := json.Marshal(b.Meter.Players); err == nil && (string(raw) != l.meter || b.Meter.Effects != nil) {
			// New effect hits go with the players they index (the totals again, which never add up).
			d.Meter = &api.Meter{Players: b.Meter.Players, Effects: b.Meter.Effects}
			l.pending.meter = string(raw)
		}
		if b.Meter.Effects != nil {
			l.pending.effects = b.EffectsUpTo
		}
	}
	if len(d.Loot) == 0 && len(d.Deaths) == 0 && d.Meter == nil {
		return nil
	}
	// A new number every send: a lost answer never hides what a later send adds.
	l.seq++
	d.Seq = l.seq
	return d
}

// ack marks the last delta as sent.
func (l *liveSender) ack() {
	for _, k := range l.pending.loot {
		l.loot[k] = true
	}
	for _, k := range l.pending.deaths {
		l.deaths[k] = true
	}
	if l.pending.meter != "" {
		l.meter = l.pending.meter
	}
	if l.pending.effects > l.effects {
		l.effects = l.pending.effects
	}
	l.pending.loot, l.pending.deaths, l.pending.meter, l.pending.effects = nil, nil, "", l.effects
}

// counter decodes the traffic of a ZvZ reading as it comes and counts what
// its readers saw, for the heartbeat. The data itself stays on the PC.
type counter struct {
	mu      sync.Mutex
	dec     *protocol.Decoder
	readers []protocol.Reader
}

// newCounter returns a counter for the ZvZ readers of modes, or nil when the
// session has none.
func (r *Runner) newCounter(modes []string) *counter {
	c := &counter{}
	for _, rd := range r.Readers(modes) {
		if rd.Mode() == api.ModeZvZ {
			c.readers = append(c.readers, rd)
		}
	}
	if len(c.readers) == 0 {
		return nil
	}
	c.dec = protocol.NewDecoder(func(m protocol.Message) {
		for _, rd := range c.readers {
			rd.Handle(m)
		}
	})
	return c
}

func (c *counter) feed(ts time.Time, payload []byte) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.dec.Feed(ts, payload)
	c.mu.Unlock()
}

// snapshot returns what the readers saw so far, with the effect hits from
// index from on (none when below zero).
func (c *counter) snapshot(from int) *api.Batch {
	c.mu.Lock()
	defer c.mu.Unlock()
	b := api.NewBatch("", "", nil, time.Time{}, time.Time{})
	b.Preview = true
	b.EffectsFrom = from
	for _, rd := range c.readers {
		rd.Contribute(b)
	}
	return b
}

// countersOf counts what the readers saw so far.
func countersOf(b *api.Batch) *api.Counters {
	out := &api.Counters{LootSeen: len(b.Loot), DeathsSeen: len(b.Deaths)}
	if b.Meter != nil {
		out.MeterPlayers = len(b.Meter.Players)
	}
	return out
}

// Finish tells the app the reading stopped, builds the batch if needed and
// sends it. The batch stays pending when sending fails. It returns the
// session the app asks to start next, if any.
func (r *Runner) Finish(ctx context.Context, id string) (*api.Next, error) {
	r.defaults()
	meta, err := r.Sessions.Load(id)
	if err != nil {
		return nil, err
	}
	if !meta.Pending() {
		return nil, nil
	}
	if meta.StoppedAt.IsZero() {
		// The program ended while recording: stop at the last packet written.
		meta.StoppedAt = r.Now().UTC()
		if st, err := os.Stat(r.Sessions.RawPath(id)); err == nil {
			meta.StoppedAt = st.ModTime().UTC()
		}
		if err := r.Sessions.Save(meta); err != nil {
			return nil, err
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
		return nil, err
	}
	return r.send(ctx, meta, b)
}

// Build runs the session readers over the raw capture and keeps the sealed batch.
func (r *Runner) Build(meta *store.Meta) (*api.Batch, error) {
	r.defaults()
	readers := r.Readers(ReaderModes(meta))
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

func (r *Runner) send(ctx context.Context, meta *store.Meta, b *api.Batch) (*api.Next, error) {
	var res *api.ImportResponse
	err := r.retry(ctx, "import", func(c context.Context) error {
		meta.Attempts++
		var err error
		res, err = r.API.Import(c, b)
		return err
	})
	if err != nil {
		meta.LastError = err.Error()
		if api.IsRefused(err) {
			// Refused for good: not resent by this version (the app shows why).
			meta.RefusedAt = r.Now().UTC()
			meta.RefusedBy = r.Version
			r.Log.Warn("batch refused; not sending it again", "session", meta.ID, "err", err)
		}
		_ = r.Sessions.Save(meta)
		return nil, err
	}
	meta.SentAt = r.Now().UTC()
	meta.LastError = ""
	r.Log.Info("batch sent", "session", meta.ID, "import_hash", b.ImportHash)
	var next *api.Next
	if res != nil {
		next = res.Next
	}
	return next, r.Sessions.Save(meta)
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
		if m.ID == skip || m.Refused(r.Version) {
			continue
		}
		if _, err := r.Finish(ctx, m.ID); err != nil {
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
