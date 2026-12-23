package app

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/Capellaf/gmkeep-client/internal/update"
)

// serveLatest makes v0.19.0 the latest release.
func serveLatest(t *testing.T) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"tag_name":"v0.19.0","assets":[
			{"name":"gmkeep-client-v0.19.0.exe","browser_download_url":"http://127.0.0.1/exe"},
			{"name":"checksums.txt","browser_download_url":"http://127.0.0.1/sums"}]}`))
	}))
	old := latestRelease
	latestRelease = srv.URL
	t.Cleanup(func() { latestRelease = old; srv.Close() })
}

// useProtectedDir points the protected copy at a temporary folder.
func useProtectedDir(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "Program Files", "GMKeep")
	oldDir, oldLock := protectedDir, lockDown
	protectedDir = func() (string, error) { return dir, nil }
	lockDown = func(string) error { return nil }
	t.Cleanup(func() { protectedDir, lockDown = oldDir, oldLock })
	return dir
}

func writeExe(t *testing.T, content string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "download.exe")
	if err := os.WriteFile(exe, []byte(content), 0o755); err != nil {
		t.Fatal(err)
	}
	return exe
}

func wantFile(t *testing.T, path, want string) {
	t.Helper()
	if b, err := os.ReadFile(path); err != nil || string(b) != want {
		t.Fatalf("%s = %q, %v; want %q", path, b, err, want)
	}
}

func TestInstallProtectedKeepsTheNewestCopy(t *testing.T) {
	dir := useProtectedDir(t)
	steps := []struct{ content, version, want string }{
		{"v1", "0.18.0", "v1"},            // first copy
		{"v1 again", "0.18.0", "v1"},      // same version stays
		{"older", "0.17.0", "v1"},         // older never replaces it
		{"v2", "0.18.1", "v2"},            // newer does
		{"dev build", "dev", "dev build"}, // a test build too
	}
	for _, s := range steps {
		path, err := installProtected(writeExe(t, s.content), s.version)
		if err != nil {
			t.Fatal(err)
		}
		if path != filepath.Join(dir, ExeName) {
			t.Fatalf("path = %s", path)
		}
		wantFile(t, path, s.want)
	}
	if !runsProtected(filepath.Join(dir, ExeName)) || runsProtected(writeExe(t, "x")) {
		t.Fatal("runsProtected must be true only for the protected copy")
	}
}

// Nothing is copied to a folder whose rights could not be set.
func TestInstallProtectedNeedsTheRights(t *testing.T) {
	dir := useProtectedDir(t)
	denied := errors.New("denied")
	lockDown = func(string) error { return denied }
	if _, err := installProtected(writeExe(t, "v1"), "0.18.0"); !errors.Is(err, denied) {
		t.Fatalf("err = %v, want denied", err)
	}
	if _, err := os.Stat(filepath.Join(dir, ExeName)); err == nil {
		t.Fatal("copied without the rights")
	}
}

// The signature itself is tested with update.Download; a release it refuses
// (here, one without a signature) leaves the copy as it was.
func TestUpdateProtectedOnlyWithASignedRelease(t *testing.T) {
	serveLatest(t)
	signed := func(_ context.Context, _ *http.Client, r *update.Release, dir string) (string, error) {
		path := filepath.Join(dir, r.ExeName)
		return path, errors.Join(os.MkdirAll(dir, 0o755), os.WriteFile(path, []byte("v0.19.0"), 0o755))
	}
	cases := map[string]struct {
		running  string
		download func(context.Context, *http.Client, *update.Release, string) (string, error)
		version  string
		content  string
		err      error
	}{
		"signed":     {"0.18.0", signed, "0.19.0", "v0.19.0", nil},
		"not newer":  {"0.19.0", signed, "", "old", nil},
		"not signed": {"0.18.0", update.Download, "", "old", update.ErrNotSigned},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			dir := useProtectedDir(t)
			old := downloadRelease
			downloadRelease = tc.download
			t.Cleanup(func() { downloadRelease = old })
			if _, err := installProtected(writeExe(t, "old"), "0.18.0"); err != nil {
				t.Fatal(err)
			}
			_, version, err := updateProtected(context.Background(), tc.running)
			if !errors.Is(err, tc.err) || version != tc.version {
				t.Fatalf("version %q, err %v", version, err)
			}
			wantFile(t, filepath.Join(dir, ExeName), tc.content)
			if left, _ := os.ReadDir(filepath.Join(dir, UpdateDir)); len(left) != 0 {
				t.Fatalf("left %d downloads behind", len(left))
			}
		})
	}
}

func TestUpdateProtectedWithoutACopy(t *testing.T) {
	useProtectedDir(t)
	if _, _, err := updateProtected(context.Background(), "0.18.0"); !errors.Is(err, errNoProtected) {
		t.Fatalf("err = %v, want errNoProtected", err)
	}
}
