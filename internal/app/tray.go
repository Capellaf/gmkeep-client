package app

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/i18n"
	"github.com/Capellaf/gmkeep-client/internal/update"
)

// Start with Windows and self-update (GMKeep v0.23.6). The installed client
// runs at logon as gmkeep://tray (runKey): a tray icon with "Sair", no admin
// and no pairing prompt. It looks for a newer public release a minute after
// logon and then every hour; a new one is downloaded into the client's
// folder, checked against the release's checksums.txt and signature and opened, and it
// installs itself over the old copy (Install) and carries on in the tray.
// The tray tells the player both steps (GMKeep v0.27.1): "atualizando para X"
// before it switches, and "atualizado para X" once the new one is up.
var (
	trayFirstCheck = time.Minute
	trayCheckEvery = time.Hour
	// notifyDelay lets Windows show the tray icon before its first balloon;
	// a balloon sent while the icon is being added can be dropped.
	notifyDelay = 3 * time.Second
	// trayWait is how long a tray waits for the one it replaces to exit.
	trayWait = 20 * time.Second
	// latestRelease is a variable so tests can point it at a fake server.
	latestRelease = update.LatestReleaseURL
)

// notifiedFile keeps the version the tray last announced, so "GMKeep
// atualizado" shows once per update.
const notifiedFile = "notified"

func (a *App) tray(ctx context.Context, inst Installed) error {
	exe, err := os.Executable()
	if err == nil && inst.Older == "" && inst.Path != "" && !samePath(exe, inst.Path) {
		// A downloaded update (or a download opened as gmkeep://tray) just
		// installed itself: the installed copy carries on in the tray.
		return startDetached(inst.Path, Scheme+"://tray")
	}
	release, ok := acquireTray()
	for deadline := time.Now().Add(trayWait); !ok && time.Now().Before(deadline); {
		time.Sleep(instancePoll)
		release, ok = acquireTray()
	}
	if !ok {
		return nil // another tray is running
	}
	defer release()

	stop, stopOnce := stopChan()
	tray, err := a.opts.UI.StartIdleTray(i18n.T("trayIdle", a.opts.Version), stopOnce)
	if err != nil {
		return err
	}
	defer tray.Close()
	// Tell the app which version runs now, so its "baixe a X" warning goes
	// away right after an update (GMKeep v0.26.0, ADR 0156 §1). After an
	// update, the answer also brings the version's notes for the balloon
	// (GMKeep v0.43.0, ADR 0225 §5); clicking it opens them all on the site.
	announce := a.announceUpdate()
	go func() {
		info := a.reportVersion(ctx)
		if !announce {
			return
		}
		time.Sleep(notifyDelay)
		body, link := updateBalloon(a.opts.Version, info)
		if ln, ok := tray.(linkNotifier); ok && link != "" {
			ln.NotifyLink(i18n.T("updateDoneTitle"), body, link)
		} else {
			tray.Notify(i18n.T("updateDoneTitle"), body)
		}
		a.log.Info("update announced", "version", a.opts.Version)
	}()

	timer := time.NewTimer(trayFirstCheck)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-stop:
			a.log.Info("tray closed by the user")
			return nil
		case <-timer.C:
		}
		a.reportVersion(ctx)
		started, err := a.selfUpdate(ctx, Scheme+"://tray", func(v string) {
			tray.Notify(i18n.T("updatingTitle"), i18n.T("updatingBody", v))
			a.log.Info("update notified", "to", v)
			// The balloon belongs to this tray: it must show before the process ends.
			time.Sleep(notifyLinger)
		})
		if err != nil {
			a.log.Warn("self-update", "err", err)
		}
		if started {
			return nil
		}
		timer.Reset(trayCheckEvery)
	}
}

// announceUpdate reports whether this version is new since the last tray
// start (not on the first one) and records it.
func (a *App) announceUpdate() bool {
	path := filepath.Join(a.dir, notifiedFile)
	b, err := os.ReadFile(path)
	last := strings.TrimSpace(string(b))
	if last == a.opts.Version {
		return false
	}
	if werr := os.WriteFile(path, []byte(a.opts.Version), 0o600); werr != nil {
		a.log.Warn("save notified version", "err", werr)
	}
	return err == nil && last != ""
}

// reportVersion calls the app's /version with the device token, which
// records the version this PC runs. Only on a paired PC; the tray never pairs.
func (a *App) reportVersion(ctx context.Context) *api.VersionInfo {
	if a.tokens == nil {
		return nil
	}
	tok, err := a.tokens.Load()
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	c := api.NewClient(a.opts.BaseURL, tok, a.opts.Version)
	c.Lang = i18n.Tag()
	info, err := c.Version(ctx)
	if err != nil {
		a.log.Warn("report version", "err", err)
		return nil
	}
	return info
}

// linkNotifier is a tray whose balloon opens a link when clicked (Windows).
type linkNotifier interface {
	NotifyLink(title, msg, url string)
}

// balloonMax keeps the balloon text under the 256 characters Windows shows.
const balloonMax = 250

// updateBalloon is the "GMKeep atualizado" text: the version line plus the
// first two notes of that version, when the GMKeep sent them, and the link to
// all of them. Notes of another version (the site already has a newer one)
// are left out.
func updateBalloon(version string, info *api.VersionInfo) (string, string) {
	body := i18n.T("updateDoneBody", version)
	if info == nil || strings.TrimPrefix(info.LatestVersion, "v") != strings.TrimPrefix(version, "v") {
		return body, ""
	}
	for i, n := range info.Notes {
		if i == 2 {
			break
		}
		line := "\n• " + strings.TrimSpace(n)
		if r := []rune(body + line); len(r) > balloonMax {
			body = string(r[:balloonMax-1]) + "…"
			break
		}
		body += line
	}
	if len(info.Notes) > 0 && info.NotesURL != "" {
		if r := []rune(body + "\n" + i18n.T("updateDoneMore")); len(r) <= balloonMax+5 {
			body += "\n" + i18n.T("updateDoneMore")
		}
	}
	return body, info.NotesURL
}

// selfUpdate downloads a newer public release and opens it with args; true
// when it did, and this process should end. Development builds never update.
// notify, when set, is told the new version once it is downloaded, before it
// opens.
func (a *App) selfUpdate(ctx context.Context, args string, notify func(version string)) (bool, error) {
	if !update.Newer("999.0.0", a.opts.Version) {
		return false, nil // "dev" and other non-release builds
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	r, err := update.Latest(ctx, nil, latestRelease)
	if err != nil {
		return false, err
	}
	if !update.Newer(r.Version, a.opts.Version) {
		return false, nil
	}
	path, err := update.Download(ctx, nil, r, filepath.Join(a.dir, UpdateDir))
	if err != nil {
		return false, err
	}
	if notify != nil {
		notify(r.Version)
	}
	var argv []string
	if args != "" {
		argv = append(argv, args)
	}
	if err := startDetached(path, argv...); err != nil {
		return false, err
	}
	a.log.Info("self-update opened", "from", a.opts.Version, "to", r.Version)
	return true, nil
}

// startDetached opens exe without waiting for it.
func startDetached(exe string, args ...string) error {
	cmd := exec.Command(exe, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
