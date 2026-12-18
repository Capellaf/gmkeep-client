package app

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/aodp"
	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/capture"
	"github.com/Capellaf/gmkeep-client/internal/i18n"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/readers/roster"
	"github.com/Capellaf/gmkeep-client/internal/update"
)

// Guild watch (ADR 0135 do GMKeep): gmkeep://watch, from "Vigiar a guild" on
// the page and from the logon task, keeps the client in the tray reading only
// who of the guild is online. It sends the list when it changes (at most every
// watchGap) and every watchKeep while the game sends traffic; with the game
// closed it sends nothing.
var (
	watchGap  = 10 * time.Second
	watchKeep = 5 * time.Minute
	// watchRelogAfter: game traffic for this long without the login's list
	// means the game was already open; the player is asked once to relog.
	watchRelogAfter = 30 * time.Second
	// watchVersionEvery: how often a running watch looks at the installed
	// version. The tray updates the installed copy, but the watch, started
	// elevated at logon, would keep running the old code until the next logon
	// (GMKeep v0.27.1): it restarts itself on the new one instead.
	watchVersionEvery = 10 * time.Minute
)

// newerInstalled is the installed version when it is newer than running.
func newerInstalled(dir, running string) (string, bool) {
	v := readVersion(dir)
	if v == "" || !update.Newer(v, running) {
		return "", false
	}
	return v, true
}

type rosterSender interface {
	SendRoster(ctx context.Context, r api.Roster) error
}

// watchLoop reads the roster from subscribe and sends it until stop or ctx ends.
// relog is called once when the game was already logged in (no full list).
func watchLoop(ctx context.Context, log *slog.Logger, subscribe func(handle func(protocol.Message)) error, send rosterSender, stop <-chan struct{}, now func() time.Time, relog func()) error {
	var mu sync.Mutex
	rd := roster.New()
	dirty := false
	var lastMsg, firstMsg time.Time
	asked := false
	if err := subscribe(func(m protocol.Message) {
		mu.Lock()
		defer mu.Unlock()
		lastMsg = now()
		if firstMsg.IsZero() {
			firstMsg = lastMsg
		}
		if rd.Handle(m) {
			dirty = true
		}
	}); err != nil {
		return err
	}
	log.Info("guild watch started")
	tick := time.NewTicker(watchGap)
	defer tick.Stop()
	var lastSent time.Time
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-stop:
			return nil
		case <-tick.C:
		}
		mu.Lock()
		t := now()
		due := dirty || (!lastSent.IsZero() && t.Sub(lastSent) >= watchKeep && t.Sub(lastMsg) < watchKeep)
		r := rd.Roster()
		askRelog := !asked && !r.Complete && !firstMsg.IsZero() && t.Sub(firstMsg) >= watchRelogAfter
		if askRelog {
			asked = true
		}
		mu.Unlock()
		if askRelog && relog != nil {
			log.Info("guild watch: game already logged in, asking to relog")
			relog()
		}
		if !due {
			continue
		}
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := send.SendRoster(c, r)
		cancel()
		if err != nil {
			// Kept dirty: the next tick tries again.
			log.Warn("roster not sent", "err", err)
			if watchRefused(err) {
				return err
			}
			continue
		}
		mu.Lock()
		dirty = false
		mu.Unlock()
		lastSent = t
		log.Info("roster sent", "online", len(r.Online), "complete", r.Complete)
	}
}

// watchRefused reports whether the app will never take the watch's sends.
func watchRefused(err error) bool {
	var up *api.UpgradeError
	return api.HasCode(err, api.CodeInvalidToken) || errors.As(err, &up)
}

// watch turns the guild watch on: it makes the logon task (the process is
// already elevated) and stays in the tray until "Parar vigia", which also
// removes the task.
func (a *App) watch(ctx context.Context, client *api.Client) error {
	held, ok := acquireWatch()
	if !ok {
		a.log.Info("guild watch already running")
		return nil
	}
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(held) }
	defer release()
	if exe, err := installedExe(a.dir); err != nil {
		a.log.Warn("guild watch: no installed client", "err", err)
	} else if err := enableWatchTask(exe); err != nil {
		a.log.Warn("guild watch: logon task not created", "err", err)
	}
	stop, stopOnce := stopChan()
	var stopped atomic.Bool
	tray, err := a.opts.UI.StartTray(i18n.T("trayWatch"), func() { stopped.Store(true); stopOnce() })
	if err != nil {
		a.log.Warn("tray", "err", err)
	} else {
		tray.Notify("GMKeep", i18n.T("notifyWatch"))
		defer tray.Close()
	}
	capture.OnError = func(err error) { a.log.Warn("capture", "err", err) }
	start := sharedCapture()
	pas := newPassive(a.opts.Version)
	subscribe := func(handle func(protocol.Message)) error {
		var mu sync.Mutex
		dec := protocol.NewDecoder(func(m protocol.Message) {
			handle(m)
			pas.Handle(m)
		})
		return start(func(ts time.Time, from string, payload []byte) {
			pas.noteFrom(from)
			mu.Lock()
			dec.Feed(ts, payload)
			mu.Unlock()
		})
	}
	go pas.run(ctx, a.log, client, stop)
	go pas.uploadMarket(ctx, a.log, aodp.New(a.opts.Version), stop)
	go a.watchFeatures(ctx, client, pas, stop)
	relog := func() {
		if tray != nil {
			tray.Notify("GMKeep", i18n.T("notifyRelog"))
		}
	}
	var restartTo atomic.Value // the newer installed version, once seen
	go func() {
		tick := time.NewTicker(watchVersionEvery)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-stop:
				return
			case <-tick.C:
			}
			if v, newer := newerInstalled(a.dir, a.opts.Version); newer {
				restartTo.Store(v)
				stopOnce()
				return
			}
		}
	}()
	err = watchLoop(ctx, a.log, subscribe, client, stop, time.Now, relog)
	if v, _ := restartTo.Load().(string); v != "" && !stopped.Load() {
		a.log.Info("guild watch restarting on the updated client", "from", a.opts.Version, "to", v)
		if tray != nil {
			tray.Notify(i18n.T("updateDoneTitle"), i18n.T("updateDoneBody", v))
			time.Sleep(notifyLinger)
		}
		release()
		exe, ierr := installedExe(a.dir)
		if ierr == nil {
			ierr = startDetached(exe, Scheme+"://watch/")
		}
		if ierr != nil {
			a.log.Warn("guild watch: not restarted", "err", ierr)
		}
		return nil
	}
	if stopped.Load() {
		// "Parar vigia": off until "Vigiar a guild" on the page again.
		if derr := disableWatchTask(); derr != nil {
			a.log.Warn("guild watch: logon task not removed", "err", derr)
		}
		a.log.Info("guild watch turned off")
	}
	return a.handleAuth(err)
}

// featuresEvery: how often the watch asks the app which passive sends are on.
var featuresEvery = time.Hour

// watchFeatures turns the market upload to the AODP on or off as the app says
// (GMKeep ADR 0235 §4); it stays off while the app does not answer.
func (a *App) watchFeatures(ctx context.Context, client *api.Client, p *passive, stop <-chan struct{}) {
	for {
		c, cancel := context.WithTimeout(ctx, 30*time.Second)
		info, err := client.Version(c)
		cancel()
		if err == nil {
			if on := info.Features.AODPUpload; on != p.marketOn.Load() {
				p.marketOn.Store(on)
				a.log.Info("market upload to the AODP", "on", on)
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-stop:
			return
		case <-time.After(featuresEvery):
		}
	}
}
