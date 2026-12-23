package app

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Capellaf/gmkeep-client/internal/update"
)

// Protected copy (GMKeep ADR 0279). The logon task of the guild watch runs as
// administrator without a UAC prompt, so it must not open a file the user can
// write: any program of the user could swap the installed .exe and get
// administrator at the next logon. The task opens a copy in Program Files,
// which only administrators write, and that copy updates itself only with a
// signed release downloaded there: it never copies or opens anything from
// %LOCALAPPDATA%\GMKeep.

// Variables so tests can use a temporary folder and a fake release.
var (
	protectedDir    = programFilesDir
	lockDown        = adminOnly
	downloadRelease = update.Download // checks the signature
)

// runsProtected reports whether exe is the protected copy.
func runsProtected(exe string) bool {
	dir, err := protectedDir()
	return err == nil && samePath(exe, filepath.Join(dir, ExeName))
}

// installProtected puts the running exe in the protected folder and returns
// the path of the copy. A copy of the same version or newer stays. Needs
// administrator: the user has just accepted the UAC prompt of "Ligar leitura
// automática", or this is the task of a client up to 0.17.0, being replaced.
func installProtected(exe, version string) (string, error) {
	dir, err := protectedDir()
	if err != nil {
		return "", err
	}
	target := filepath.Join(dir, ExeName)
	if samePath(exe, target) {
		return target, nil
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	// Before anything is written: the folder's rights pass to its files.
	if err := lockDown(dir); err != nil {
		return "", fmt.Errorf("protect %s: %w", dir, err)
	}
	have := readVersion(dir)
	if _, err := os.Stat(target); err == nil && (have == version || update.Newer(have, version)) {
		return target, nil
	}
	return target, replaceProtected(exe, dir, version)
}

// replaceProtected copies exe over the protected copy. The version is written
// last, so a copy that failed halfway is made again.
func replaceProtected(exe, dir, version string) error {
	target := filepath.Join(dir, ExeName)
	if err := copyFile(exe, target); err != nil {
		return fmt.Errorf("copy client to %s: %w", dir, err)
	}
	return os.WriteFile(filepath.Join(dir, versionFile), []byte(version), 0o644)
}

// errNoProtected means there is no protected copy to update.
var errNoProtected = errors.New("no protected copy of the client")

// updateProtected brings the protected copy to the newest signed release and
// returns its path and version; version is "" when there is nothing newer than
// running. The download goes straight to the protected folder and the
// signature is checked in memory before it is written.
func updateProtected(ctx context.Context, running string) (exe, version string, err error) {
	dir, err := protectedDir()
	if err != nil {
		return "", "", err
	}
	target := filepath.Join(dir, ExeName)
	if _, err := os.Stat(target); err != nil {
		return "", "", errNoProtected
	}
	r, err := update.Latest(ctx, nil, latestRelease)
	if err != nil {
		return "", "", err
	}
	if !update.Newer(r.Version, running) {
		return target, "", nil
	}
	path, err := downloadRelease(ctx, nil, r, filepath.Join(dir, UpdateDir))
	if err != nil {
		return "", "", err
	}
	defer os.Remove(path)
	if err := replaceProtected(path, dir, r.Version); err != nil {
		return "", "", err
	}
	return target, r.Version, nil
}
