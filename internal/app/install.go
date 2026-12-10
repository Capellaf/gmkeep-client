package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/Capellaf/gmkeep-client/internal/update"
)

// ExeName is the file name of the installed client.
const ExeName = "gmkeep-client.exe"

// Registry writes string values under HKEY_CURRENT_USER.
type Registry interface {
	SetString(key, name, value string) error
}

// protocolKey is where the gmkeep:// handler lives (per user, no admin needed).
const protocolKey = `Software\Classes\` + Scheme

// runKey starts the installed client at logon, in the tray (v0.23.6). Per
// user, no admin; Windows lists it in Settings › Apps › Startup, where the
// user turns it off.
const (
	runKey   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValue = "GMKeep"
)

// UpdateDir is where the self-update saves the downloaded .exe, inside the
// client's own folder.
const UpdateDir = "update"

// DataDir returns %LOCALAPPDATA%\GMKeep.
func DataDir() (string, error) {
	base := os.Getenv("LOCALAPPDATA")
	if base == "" {
		var err error
		if base, err = os.UserCacheDir(); err != nil {
			return "", err
		}
	}
	return filepath.Join(base, "GMKeep"), nil
}

// versionFile keeps the version of the installed copy, so an older download
// never replaces a newer client (ADR 0119).
const versionFile = "version"

// Installed is what Install did.
type Installed struct {
	Path string
	// Previous is the version that was installed before this one ("" when
	// unknown); set only when this run replaced it.
	Previous string
	// Updated is true when an existing installed copy was replaced.
	Updated bool
	// Older is the installed version when the running exe is older than it:
	// nothing was copied and gmkeep:// keeps pointing at the installed copy.
	Older string
}

// Install copies the running exe to dir (unless it already runs from there or
// is older than the installed copy) and registers gmkeep:// for the current
// user. It never deletes files outside dir: deleting the older downloads
// (0.3.3) made Windows Defender flag the client (ADR 0120).
func Install(exe, dir, version string, reg Registry) (Installed, error) {
	target := filepath.Join(dir, ExeName)
	res := Installed{Path: target}
	if samePath(exe, target) {
		return res, register(reg, target)
	}
	installed := readVersion(dir)
	if update.Newer(installed, version) {
		res.Older = installed
		return res, RegisterProtocol(reg, target)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return res, err
	}
	_, statErr := os.Stat(target)
	existed := statErr == nil
	if err := copyFile(exe, target); err != nil {
		return res, fmt.Errorf("copy client to %s: %w", dir, err)
	}
	if err := os.WriteFile(filepath.Join(dir, versionFile), []byte(version), 0o600); err != nil {
		return res, fmt.Errorf("save installed version: %w", err)
	}
	res.Updated = existed && installed != version
	if res.Updated {
		res.Previous = installed
	}
	return res, register(reg, target)
}

// register points gmkeep:// links and the start with Windows at exe.
func register(reg Registry, exe string) error {
	return errors.Join(RegisterProtocol(reg, exe), reg.SetString(runKey, runValue, `"`+exe+`" `+Scheme+`://tray`))
}

// CleanLeftovers removes what an update left in dir: the copy set aside while
// it was running and the downloads already installed. Never the running exe,
// and nothing outside dir (ADR 0120).
func CleanLeftovers(dir, running string) {
	os.Remove(filepath.Join(dir, ExeName) + ".old")
	entries, _ := os.ReadDir(filepath.Join(dir, UpdateDir))
	for _, e := range entries {
		path := filepath.Join(dir, UpdateDir, e.Name())
		if !samePath(path, running) {
			os.Remove(path)
		}
	}
}

func readVersion(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, versionFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// RegisterProtocol points gmkeep:// links at exe.
func RegisterProtocol(reg Registry, exe string) error {
	return errors.Join(
		reg.SetString(protocolKey, "", "URL:GMKeep"),
		reg.SetString(protocolKey, "URL Protocol", ""),
		reg.SetString(protocolKey+`\DefaultIcon`, "", `"`+exe+`",0`),
		reg.SetString(protocolKey+`\shell\open\command`, "", `"`+exe+`" "%1"`),
	)
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if strings.EqualFold(ca, cb) {
		return true
	}
	sa, errA := os.Stat(ca)
	sb, errB := os.Stat(cb)
	return errA == nil && errB == nil && os.SameFile(sa, sb)
}

// copyFile writes src to a temporary file next to dst and renames it over dst.
func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	tmp := dst + ".new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		os.Remove(tmp)
		return err
	}
	if err := out.Close(); err != nil {
		os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, dst); err != nil {
		// Windows does not replace a running exe (the tray of the start with
		// Windows, a reading), but it renames it: set it aside, the next start
		// removes it (CleanLeftovers).
		old := dst + ".old"
		os.Remove(old)
		if rerr := os.Rename(dst, old); rerr != nil {
			os.Remove(tmp)
			return err
		}
		if err := os.Rename(tmp, dst); err != nil {
			os.Rename(old, dst)
			os.Remove(tmp)
			return err
		}
	}
	return nil
}
