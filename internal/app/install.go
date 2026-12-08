package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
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
	// Removed lists the older downloads deleted next to the running exe.
	Removed []string
}

// Install copies the running exe to dir (unless it already runs from there or
// is older than the installed copy) and registers gmkeep:// for the current
// user. After replacing the installed copy with a release version, it deletes
// the older gmkeep-client-vX.Y.Z.exe downloads in the folder exe runs from.
func Install(exe, dir, version string, reg Registry) (Installed, error) {
	target := filepath.Join(dir, ExeName)
	res := Installed{Path: target}
	if samePath(exe, target) {
		return res, RegisterProtocol(reg, target)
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
	res.Removed = RemoveOldDownloads(filepath.Dir(exe), version, exe)
	return res, RegisterProtocol(reg, target)
}

func readVersion(dir string) string {
	b, err := os.ReadFile(filepath.Join(dir, versionFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// downloadName matches the release asset as browsers save it:
// gmkeep-client-v0.3.2.exe, also "gmkeep-client-v0.3.2 (1).exe".
var downloadName = regexp.MustCompile(`(?i)^gmkeep-client-v(\d+\.\d+\.\d+)(?: \(\d+\))?\.exe$`)

// RemoveOldDownloads deletes, in folder, the release downloads older than
// version, never keep (the running exe) and never any other file. It returns
// the names it deleted; a file that cannot be deleted is left alone.
func RemoveOldDownloads(folder, version, keep string) []string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil
	}
	var removed []string
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		m := downloadName.FindStringSubmatch(e.Name())
		if m == nil || !update.Newer(version, m[1]) {
			continue
		}
		path := filepath.Join(folder, e.Name())
		if samePath(path, keep) {
			continue
		}
		if os.Remove(path) == nil {
			removed = append(removed, e.Name())
		}
	}
	return removed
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
		os.Remove(tmp)
		return err
	}
	return nil
}
