package app

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/i18n"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

// plainProtector stands in for DPAPI on any OS.
type plainProtector struct{}

func (plainProtector) Protect(p []byte) ([]byte, error)   { return p, nil }
func (plainProtector) Unprotect(b []byte) ([]byte, error) { return b, nil }

func testApp(t *testing.T, version string) *App {
	t.Helper()
	return &App{opts: Options{Version: version}, dir: t.TempDir(), log: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestAnnounceUpdateOncePerVersion(t *testing.T) {
	a := testApp(t, "0.7.0")
	if a.announceUpdate() {
		t.Fatal("announced on the first tray start")
	}
	if a.announceUpdate() {
		t.Fatal("announced the same version twice")
	}
	a.opts.Version = "0.7.1"
	if !a.announceUpdate() {
		t.Fatal("did not announce the new version")
	}
}

func TestSelfUpdateSkipsDevBuilds(t *testing.T) {
	old := latestRelease
	latestRelease = "http://127.0.0.1:1/never-called"
	defer func() { latestRelease = old }()
	started, err := testApp(t, "dev").selfUpdate(context.Background(), "", nil)
	if started || err != nil {
		t.Fatalf("dev build: started=%v err=%v", started, err)
	}
}

func TestReportVersionSendsTokenAndVersion(t *testing.T) {
	var auth, version, path string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, version, path = r.Header.Get("Authorization"), r.Header.Get("X-GMKeep-Client-Version"), r.URL.Path
		_, _ = w.Write([]byte(`{"api":"v1","min_version":"0.1.0"}`))
	}))
	defer srv.Close()
	a := testApp(t, "0.9.2")
	a.opts.BaseURL = srv.URL
	a.tokens = &store.TokenStore{Path: filepath.Join(t.TempDir(), "device.token"), Protector: plainProtector{}}
	a.reportVersion(context.Background()) // not paired: no call
	if path != "" {
		t.Fatalf("called /version without a token: %s", path)
	}
	if err := a.tokens.Save("tok"); err != nil {
		t.Fatal(err)
	}
	a.reportVersion(context.Background())
	if path != "/api/client/v1/version" || auth != "Bearer tok" || version != "0.9.2" {
		t.Fatalf("got path=%q auth=%q version=%q", path, auth, version)
	}
}

// GMKeep ADR 0225 §5: after an update the balloon shows two notes of that
// version and opens all of them on the site.
func TestUpdateBalloon(t *testing.T) {
	i18n.Set(i18n.PT)
	info := &api.VersionInfo{
		LatestVersion: "0.12.0",
		Notes:         []string{"Novidade um.", "Novidade dois.", "Novidade três."},
		NotesURL:      "https://gmkeep.test/cliente?novidades=0.12.0",
	}
	body, link := updateBalloon("0.12.0", info)
	if !strings.Contains(body, "• Novidade dois.") || strings.Contains(body, "três") {
		t.Fatalf("body = %q", body)
	}
	if !strings.HasSuffix(body, i18n.T("updateDoneMore")) || link != info.NotesURL {
		t.Fatalf("body = %q, link = %q", body, link)
	}
	// Notes of another version and an old GMKeep without notes: just the version line.
	if body, link := updateBalloon("0.11.2", info); body != i18n.T("updateDoneBody", "0.11.2") || link != "" {
		t.Fatalf("other version: %q %q", body, link)
	}
	if body, _ := updateBalloon("0.12.0", nil); body != i18n.T("updateDoneBody", "0.12.0") {
		t.Fatalf("nil info: %q", body)
	}
	long := &api.VersionInfo{LatestVersion: "0.12.0", Notes: []string{strings.Repeat("a", 400)}}
	if body, _ := updateBalloon("0.12.0", long); len([]rune(body)) > balloonMax {
		t.Fatalf("too long: %d", len([]rune(body)))
	}
}
