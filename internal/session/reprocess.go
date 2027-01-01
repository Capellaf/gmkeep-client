package session

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/readers/meter"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

// MeterFixedIn is the first version whose meter is complete: it keeps the
// players already on screen across a map change (0.7.1, ADR 0148 §8) and
// sends the control and debuffs (0.9.0, ADR 0154 §7); 0.9.1 sends them once
// more so the app counts them with its new spell table (ADR 0155); 0.9.2 once
// more so the app works out the control and pierce that turned into kills
// (GMKeep v0.26.0, ADR 0156 §2), which it can only do with the hits; 0.9.3
// once more so the app works them out again with the server clock lined up
// and each player's own coverage (GMKeep v0.26.1, ADR 0157); 0.10.0 once
// more with the presence spans, the effective healing and the reader's own
// weapon (GMKeep v0.27.0, ADR 0158); 0.11.0 once more with the health after
// each hit, the maximum health and the casts (GMKeep v0.40.0, ADR 0218); 0.11.1 once more so
// the app works out the minutes in action, pulls and walls (GMKeep v0.41.0,
// ADR 0220), which it can only do with the hits; 0.18.0 once more with who
// was in the reader's party, for the engages (GMKeep ADR 0328). Sessions
// sent, or sent again, by an older client get their meter rebuilt from the raw
// capture and sent again.
const MeterFixedIn = "0.18.0"

// ReprocessOld rebuilds the meter of the sent sessions whose meter came from a
// client older than MeterFixedIn and sends it again, one at a time. A session
// is marked once the app took it or refused it for good; a network error or an
// app without the route leaves it for the next start. It returns all errors joined.
func (r *Runner) ReprocessOld(ctx context.Context) error {
	r.defaults()
	all, err := r.Sessions.List()
	if err != nil {
		return err
	}
	var errs []error
	for _, m := range all {
		if ctx.Err() != nil {
			break
		}
		if !r.needsReprocess(m) {
			continue
		}
		if err := r.reprocess(ctx, m); err != nil {
			errs = append(errs, fmt.Errorf("session %s: %w", m.ID, err))
			var up *api.UpgradeError
			if errors.As(err, &up) || api.HasCode(err, api.CodeInvalidToken) {
				break
			}
		}
	}
	return errors.Join(errs...)
}

func (r *Runner) needsReprocess(m *store.Meta) bool {
	if m.Pending() || !slices.Contains(m.Modes, api.ModeZvZ) {
		return false
	}
	if len(m.Only) > 0 && !slices.Contains(m.Only, api.PartMeter) {
		return false
	}
	if _, err := os.Stat(r.Sessions.RawPath(m.ID)); err != nil {
		return false
	}
	b, err := r.Sessions.LoadBatch(m.ID)
	if err != nil {
		return false
	}
	// The meter the app has is from the last resend, else from the batch.
	sentBy := b.ClientVersion
	if m.ReprocessedBy != "" {
		sentBy = m.ReprocessedBy
	}
	return olderThan(sentBy, MeterFixedIn) && !olderThan(r.Version, MeterFixedIn)
}

func (r *Runner) reprocess(ctx context.Context, m *store.Meta) error {
	rd := meter.New()
	rd.ItemName = itemName
	if err := protocol.Replay(r.Sessions.RawPath(m.ID), rd.Handle); err != nil {
		return fmt.Errorf("read raw capture: %w", err)
	}
	b := api.NewBatch(m.ID, r.Version, m.Modes, m.StartedAt, m.StoppedAt)
	rd.Contribute(b)
	c, cancel := context.WithTimeout(ctx, 2*time.Minute)
	res, err := r.API.Reprocess(c, m.ID, b.Meter)
	cancel()
	var apiErr *api.Error
	switch {
	case err == nil:
		r.Log.Info("meter sent again", "session", m.ID, "players", res.Players, "duplicate", res.Duplicate)
	case errors.As(err, &apiErr) && apiErr.Code != "" && !apiErr.Retryable() && apiErr.Status != 426:
		// Refused for good (another PC, not imported, no meter...): not sent again.
		r.Log.Warn("meter resend refused", "session", m.ID, "err", err)
	default:
		return err
	}
	m.ReprocessedBy = r.Version
	return r.Sessions.Save(m)
}

// olderThan reports whether version a is below b ("x.y.z", a "v" prefix and a
// "-suffix" are ignored). A version that does not parse counts as older.
func olderThan(a, b string) bool {
	pa, okA := parseVersion(a)
	pb, okB := parseVersion(b)
	if !okB {
		return false
	}
	if !okA {
		return true
	}
	for i := range 3 {
		if pa[i] != pb[i] {
			return pa[i] < pb[i]
		}
	}
	return false
}

func parseVersion(v string) ([3]int, bool) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexAny(v, "-+"); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
