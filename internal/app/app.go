package app

import (
	"context"
	"errors"
	"fmt"
	"github.com/Capellaf/gmkeep-client/internal/i18n"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/aodp"
	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/capture"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/session"
	"github.com/Capellaf/gmkeep-client/internal/store"
	"github.com/Capellaf/gmkeep-client/internal/update"
)

// UI is what the client shows to the user: a code prompt, messages and the tray icon.
type UI interface {
	// AskPairCode shows a small window asking for the 6-digit code, with a
	// button that opens helpURL ("Meus PCs"); ok is false when the user closes it.
	AskPairCode(prompt, helpURL string) (code string, ok bool)
	Info(msg string)
	Error(msg string)
	// StartTray shows the tray icon; onStop runs when the user picks "Parar leitura".
	StartTray(tip string, onStop func()) (Tray, error)
	// StartIdleTray shows the tray icon of the start with Windows; onExit runs on "Sair".
	StartIdleTray(tip string, onExit func()) (Tray, error)
}

// Tray is the tray icon of a running reading.
type Tray interface {
	SetTip(tip string)
	// Notify shows a short Windows notification from the tray icon.
	Notify(title, msg string)
	Close()
}

// notifyLinger keeps the tray icon after the last notification, so Windows
// shows it before the icon goes away.
var notifyLinger = 6 * time.Second

// Options configure one run of the client.
type Options struct {
	Args    []string // non-flag arguments: the gmkeep:// link, if any
	BaseURL string
	Version string
	UI      UI
}

// App holds the client's services for one run.
type App struct {
	opts     Options
	dir      string
	log      *slog.Logger
	tokens   *store.TokenStore
	sessions *store.Sessions
	client   *api.Client
}

var errCanceled = errors.New("canceled by the user")

// Run executes the client and returns the process exit code.
func Run(ctx context.Context, opts Options) int {
	dir, err := DataDir()
	if err != nil {
		opts.UI.Error(i18n.T("dataDirMissing", err.Error()))
		return 1
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		opts.UI.Error(i18n.T("mkdirFailed", dir, err.Error()))
		return 1
	}
	logFile, err := os.OpenFile(filepath.Join(dir, "gmkeep-client.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		opts.UI.Error(i18n.T("logFailed", err.Error()))
		return 1
	}
	defer logFile.Close()
	a := &App{
		opts:     opts,
		dir:      dir,
		log:      slog.New(slog.NewTextHandler(logFile, nil)),
		tokens:   store.NewTokenStore(dir),
		sessions: store.NewSessions(filepath.Join(dir, "sessions")),
	}
	if err := a.run(ctx); err != nil {
		if errors.Is(err, errCanceled) {
			return 0
		}
		a.log.Error("run failed", "err", err)
		a.opts.UI.Error(userMessage(err))
		return 1
	}
	return 0
}

func (a *App) run(ctx context.Context) error {
	a.log.Info("client start", "version", a.opts.Version, "args", a.opts.Args, "admin", capture.IsAdmin())
	var inst Installed
	if exe, err := os.Executable(); err != nil {
		a.log.Warn("executable path", "err", err)
	} else if runsProtected(exe) {
		// The guild watch's copy, as administrator: it writes no program to the user's folder (ADR 0279).
		a.log.Info("protected copy", "path", exe)
	} else if inst, err = Install(exe, a.dir, a.opts.Version, UserRegistry{}); err != nil {
		a.log.Warn("install", "err", err)
	} else {
		a.log.Info("installed", "path", inst.Path, "updated", inst.Updated, "older_than", inst.Older)
		CleanLeftovers(a.dir, exe)
	}

	var link *Link
	if len(a.opts.Args) > 0 {
		l, err := ParseLink(a.opts.Args[0])
		if err != nil {
			return fmt.Errorf("link: %w", err)
		}
		link = l
	}

	if link == nil && inst.Older != "" {
		// An old download opened by hand: the newer installed copy stays (ADR 0119).
		a.opts.UI.Info(olderText(a.opts.Version, inst.Older))
		return nil
	}

	if link != nil && link.Action == "tray" {
		// The start with Windows: no pairing prompt and no admin at logon.
		return a.tray(ctx, inst)
	}

	if link != nil && link.Action == "pair" {
		// "Conectar este PC" opened the client with the code: pair (again) without typing.
		if _, err := a.pair(ctx, link.Code); err != nil {
			return err
		}
		a.opts.UI.Info(pairedText())
		return nil
	}

	_, loadErr := a.tokens.Load()
	paired := loadErr == nil
	token, err := a.ensureToken(ctx)
	if err != nil {
		return err
	}
	client := api.NewClient(a.opts.BaseURL, token, a.opts.Version)
	a.client = client
	runner := &session.Runner{Sessions: a.sessions, API: client, Version: a.opts.Version, Log: a.log}

	if link == nil {
		err := a.handleAuth(runner.SendPending(ctx, ""))
		if err != nil {
			a.log.Warn("pending batches not sent", "err", err)
		}
		// Readings sent before the meter fix get it rebuilt from the capture (ADR 0148 §8).
		if err := runner.ReprocessOld(ctx); err != nil {
			a.log.Warn("old meters not sent again", "err", err)
		}
		msg := pairedText()
		if paired {
			msg = connectedText()
		}
		if inst.Updated {
			msg = updatedText(a.opts.Version, inst) + "\n\n" + msg
		}
		// Opened by hand with a newer release out: the new version installs
		// itself and shows this window instead (v0.23.6).
		if started, err := a.selfUpdate(ctx, "", nil); err != nil {
			a.log.Warn("self-update", "err", err)
		} else if started {
			return nil
		}
		if n := a.checkUpdate(ctx, client); n != nil {
			msg += "\n\n" + n.Text()
		}
		a.opts.UI.Info(msg)
		return nil
	}

	if !capture.IsAdmin() {
		// The native socket needs administrator: ask through UAC and let the
		// elevated copy do the reading.
		if err := capture.RelaunchElevated(); err != nil {
			return fmt.Errorf("%w: %v", errNeedAdmin, err)
		}
		return nil
	}
	if link.Action == "watch" {
		// The guild watch has its own lock: it runs beside the readings.
		return a.watch(ctx, client)
	}
	release, ok := a.waitInstance()
	if !ok {
		return errAlreadyReading
	}
	defer release()
	if link.Action == "live" {
		return a.live(ctx, runner, link)
	}
	return a.read(ctx, runner, link)
}

// live runs the chest phase the app opened after a reading ("Comparar com baú
// › Ler o baú agora", ADR 0114 §5): no ZvZ, only the guild chest, sent live
// until "Concluir" on the page, "Parar leitura" in the tray or 30 min idle.
func (a *App) live(ctx context.Context, runner *session.Runner, link *Link) error {
	stop, stopOnce := stopChan()
	tray, err := a.opts.UI.StartTray(i18n.T("trayChest"), stopOnce)
	if err != nil {
		a.log.Warn("tray", "err", err)
		tray = nil
	} else {
		tray.Notify("GMKeep", i18n.T("notifyChest"))
		defer tray.Close()
	}
	// A later start (a new reading, or this chest opened again) takes the PC at once instead of failing after
	// instanceWait while this phase waits for "Concluir" or 30 min idle.
	check, stopCheck := listenCheck()
	defer stopCheck()
	runner.CheckNow = check

	capture.OnError = func(err error) { a.log.Warn("capture", "err", err) }
	reason, err := runner.ChestLive(ctx, link.SessionID, sharedCapture(), stop)
	if err != nil {
		return a.handleAuth(err)
	}
	a.log.Info("chest live ended", "session", link.SessionID, "reason", reason)
	return nil
}

// instanceWait is how long a start waits for the reading already running to end, after asking it to check with
// GMKeep (ADR 0115 §4): a reading cancelled on the page ends within a second or two, plus the last notification.
var (
	instanceWait = 20 * time.Second
	instancePoll = 500 * time.Millisecond
)

// waitInstance takes the one-reading-per-PC lock. When another reading holds it, it asks that reading to check with
// GMKeep now and waits up to instanceWait: one cancelled or stopped on the page ends and this one starts.
func (a *App) waitInstance() (release func(), ok bool) {
	if release, ok = acquireInstance(); ok {
		return release, true
	}
	a.log.Info("another reading is running; asking it to check with GMKeep")
	signalCheck()
	for deadline := time.Now().Add(instanceWait); time.Now().Before(deadline); {
		time.Sleep(instancePoll)
		if release, ok = acquireInstance(); ok {
			a.log.Info("the other reading ended; starting this one")
			return release, true
		}
	}
	return func() {}, false
}

var (
	errNeedAdmin      = errors.New("administrator rights refused")
	errAlreadyReading = errors.New("another reading is running")
)

func (a *App) read(ctx context.Context, runner *session.Runner, link *Link) error {
	// Batches left from earlier runs go in the background while this one reads.
	go func() {
		if err := a.handleAuth(runner.SendPending(ctx, link.SessionID)); err != nil {
			a.log.Warn("pending batches not sent", "err", err)
		}
	}()

	stop, stopOnce := stopChan()
	tray, err := a.opts.UI.StartTray(i18n.T("trayReading"), stopOnce)
	if err != nil {
		a.log.Warn("tray", "err", err)
		tray = nil
	} else {
		go func() {
			if n := a.checkUpdate(ctx, a.client); n != nil {
				tray.SetTip(i18n.T("trayUpdate", n.Latest))
				tray.Notify(i18n.T("updateTitle"), i18n.T("updateBody", n.Latest))
			}
		}()
	}
	defer func() {
		if tray != nil {
			tray.Close()
		}
	}()

	// A later start asks this reading to check with GMKeep now, so a reading cancelled on the page frees the PC at
	// once instead of at the next heartbeat (ADR 0115 §4).
	check, stopCheck := listenCheck()
	defer stopCheck()
	runner.CheckNow = check

	capture.OnError = func(err error) { a.log.Warn("capture", "err", err) }
	start := sharedCapture()
	meta := &store.Meta{
		ID:        link.SessionID,
		Modes:     link.Modes,
		Only:      link.Only,
		BaseURL:   a.opts.BaseURL,
		StartedAt: time.Now().UTC(),
	}
	reason, err := runner.Record(ctx, meta, start, stop)
	if err != nil {
		return err
	}
	if tray != nil {
		tray.SetTip(i18n.T("traySending"))
	}
	if reason == session.StoppedByExit {
		return nil // sent on the next start
	}
	if reason == session.StoppedByCancel {
		a.notifyAndLinger(tray, i18n.T("cancelledTitle"), i18n.T("cancelledBody"))
		return nil
	}
	next, err := runner.Finish(context.WithoutCancel(ctx), link.SessionID)
	if api.HasCode(err, api.CodeSessionClosed) || api.HasCode(err, api.CodeSessionNotFound) {
		// Cancelled or closed on the page between the last heartbeat and the stop: nothing to show as an error.
		a.log.Info("reading closed in GMKeep; nothing sent", "session", link.SessionID)
		a.notifyAndLinger(tray, i18n.T("closedTitle"), i18n.T("closedBody"))
		return nil
	}
	if err != nil {
		return a.handleAuth(err)
	}
	if next == nil || next.Phase != api.PhaseChestLive || next.SessionID == "" {
		a.notifyAndLinger(tray, i18n.T("sentTitle"), i18n.T("sentBody"))
		return nil
	}

	// The app asks to compare the loot with the guild chest: keep reading in
	// the same elevated process, with a new tray whose "Parar leitura" ends it.
	if tray != nil {
		tray.Close()
		tray = nil
	}
	liveStop, liveStopOnce := stopChan()
	if t, err := a.opts.UI.StartTray(i18n.T("trayChest"), liveStopOnce); err != nil {
		a.log.Warn("tray", "err", err)
	} else {
		tray = t
		tray.Notify(i18n.T("sentTitle"), i18n.T("sentChestBody"))
	}
	reason, err = runner.ChestLive(ctx, next.SessionID, start, liveStop)
	if err != nil {
		return err
	}
	a.log.Info("chest live ended", "session", next.SessionID, "reason", reason)
	return nil
}

// notifyAndLinger shows the last notification of a reading and keeps the tray
// icon a few seconds, so Windows shows it before the program ends.
func (a *App) notifyAndLinger(tray Tray, title, msg string) {
	if tray == nil {
		return
	}
	tray.Notify(title, msg)
	time.Sleep(notifyLinger)
}

// stopChan returns a channel and a function that closes it once.
func stopChan() (<-chan struct{}, func()) {
	stop := make(chan struct{})
	var once sync.Once
	return stop, func() { once.Do(func() { close(stop) }) }
}

// sharedCapture opens the game capture on the first start and only switches
// the handler on later ones, so the chest_live phase reads the same capture
// as the reading before it.
func sharedCapture() session.StartCapture {
	var current atomic.Pointer[capture.Handler]
	var mu sync.Mutex
	opened := false
	return func(h capture.Handler) error {
		current.Store(&h)
		mu.Lock()
		defer mu.Unlock()
		if opened {
			return nil
		}
		_, err := capture.OpenRawSocket(protocol.GamePort, func() capture.Handler {
			return func(ts time.Time, from string, payload []byte) {
				api.SetAlbionServer(aodp.Region(from))
				if h := current.Load(); h != nil {
					(*h)(ts, from, payload)
				}
			}
		})
		opened = err == nil
		return err
	}
}

// checkUpdate looks for a newer client version; failures are only logged.
func (a *App) checkUpdate(ctx context.Context, src update.VersionSource) *update.Notice {
	n, err := update.Check(ctx, src, a.opts.Version)
	if err != nil {
		a.log.Warn("version check", "err", err)
		return nil
	}
	if n != nil {
		a.log.Info("newer version available", "latest", n.Latest, "url", n.DownloadURL)
	}
	return n
}

// ensureToken returns the saved device token or pairs this PC with a code.
func (a *App) ensureToken(ctx context.Context) (string, error) {
	tok, err := a.tokens.Load()
	if err == nil {
		return tok, nil
	}
	if !errors.Is(err, store.ErrNoToken) {
		a.log.Warn("saved token unreadable; pairing again", "err", err)
	}
	return a.pair(ctx, "")
}

// pair trades a code for a device token and saves it. A code from the link is
// tried first; without one, or when it is refused, the user types one.
func (a *App) pair(ctx context.Context, code string) (string, error) {
	client := api.NewClient(a.opts.BaseURL, "", a.opts.Version)
	name, _ := os.Hostname()
	prompt := pairPrompt()
	helpURL := strings.TrimRight(a.opts.BaseURL, "/") + "/cliente"
	for {
		if code == "" {
			typed, ok := a.opts.UI.AskPairCode(prompt, helpURL)
			if !ok {
				return "", errCanceled
			}
			code = digitsOnly(typed)
			if len(code) != 6 {
				prompt = i18n.T("codeLength") + "\n" + i18n.T("pairSteps")
				code = ""
				continue
			}
		}
		res, err := client.Pair(ctx, code, name)
		if api.HasCode(err, api.CodeInvalidCode) {
			prompt = i18n.T("codeInvalid") + "\n" + i18n.T("pairSteps")
			code = ""
			continue
		}
		if err != nil {
			return "", fmt.Errorf("pair: %w", err)
		}
		if err := a.tokens.Save(res.Token); err != nil {
			return "", fmt.Errorf("save token: %w", err)
		}
		a.log.Info("paired", "device", res.DeviceID)
		return res.Token, nil
	}
}

// Texts of the setup windows (ADR 0119): what to do with the code and that
// the client opens by itself from GMKeep. In the Windows language (i18n).
func pairPrompt() string    { return i18n.T("pairIntro") + "\n" + i18n.T("pairSteps") }
func pairedText() string    { return i18n.T("paired", i18n.T("howToRead")) }
func connectedText() string { return i18n.T("connected", i18n.T("howToRead")) }

func updatedText(version string, inst Installed) string {
	msg := i18n.T("updated", version)
	if inst.Previous != "" {
		msg += i18n.T("updatedFrom", inst.Previous)
	} else {
		msg += i18n.T("updatedPlain")
	}
	return msg + i18n.T("stillConnected")
}

func olderText(version, installed string) string {
	return i18n.T("older", version, installed)
}

// handleAuth forgets a revoked token, so the next start asks for a new code.
func (a *App) handleAuth(err error) error {
	if api.HasCode(err, api.CodeInvalidToken) {
		if derr := a.tokens.Delete(); derr != nil {
			a.log.Warn("delete token", "err", derr)
		}
	}
	return err
}

func digitsOnly(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// userMessage turns an error into the text shown to the user.
func userMessage(err error) string {
	var up *api.UpgradeError
	switch {
	case errors.As(err, &up):
		return i18n.T("errUpgrade", up.DownloadURL)
	case api.HasCode(err, api.CodeInvalidToken):
		return i18n.T("errToken")
	case api.HasCode(err, api.CodeSessionClosed):
		return i18n.T("errClosed")
	case api.HasCode(err, api.CodeWrongServer):
		return i18n.T("errWrongServer")
	case api.IsRefused(err):
		return i18n.T("errRefused")
	case errors.Is(err, errNeedAdmin):
		return i18n.T("errAdmin")
	case errors.Is(err, errAlreadyReading):
		return i18n.T("errAlready")
	}
	return i18n.T("errGeneric", err.Error())
}
