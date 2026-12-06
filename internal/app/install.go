package app

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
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

// Install copies the running exe to dir (unless it already runs from there)
// and registers gmkeep:// for the current user. It returns the installed path.
func Install(exe, dir string, reg Registry) (string, error) {
	target := filepath.Join(dir, ExeName)
	if !samePath(exe, target) {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return "", err
		}
		if err := copyFile(exe, target); err != nil {
			return "", fmt.Errorf("copy client to %s: %w", dir, err)
		}
	}
	return target, RegisterProtocol(reg, target)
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
