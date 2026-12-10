package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func releaseServer(t *testing.T, exe []byte, sum string) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v0.7.0","assets":[
			{"name":"gmkeep-client-v0.7.0.exe","browser_download_url":"%[1]s/exe"},
			{"name":"checksums.txt","browser_download_url":"%[1]s/sums"}]}`, srv.URL)
	})
	mux.HandleFunc("/exe", func(w http.ResponseWriter, _ *http.Request) { w.Write(exe) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%s  gmkeep-client-v0.7.0.exe\n", sum)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLatestAndDownload(t *testing.T) {
	exe := []byte("MZ new client")
	h := sha256.Sum256(exe)
	srv := releaseServer(t, exe, hex.EncodeToString(h[:]))
	ctx := context.Background()

	r, err := Latest(ctx, srv.Client(), srv.URL+"/latest")
	if err != nil {
		t.Fatal(err)
	}
	if r.Version != "0.7.0" || r.ExeName != "gmkeep-client-v0.7.0.exe" {
		t.Fatalf("release = %+v", r)
	}
	dir := t.TempDir()
	path, err := Download(ctx, srv.Client(), r, dir)
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, "gmkeep-client-v0.7.0.exe") {
		t.Fatalf("path = %s", path)
	}
	if b, _ := os.ReadFile(path); string(b) != string(exe) {
		t.Fatalf("saved %q", b)
	}
}

func TestDownloadRefusesWrongChecksum(t *testing.T) {
	srv := releaseServer(t, []byte("MZ tampered"), fmt.Sprintf("%064d", 0))
	ctx := context.Background()
	r, err := Latest(ctx, srv.Client(), srv.URL+"/latest")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := Download(ctx, srv.Client(), r, dir); err == nil {
		t.Fatal("downloaded a file with the wrong checksum")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("left %d files behind", len(entries))
	}
}

func TestLatestWithoutAsset(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte(`{"tag_name":"v0.7.0","assets":[]}`))
	}))
	defer srv.Close()
	if _, err := Latest(context.Background(), srv.Client(), srv.URL); !errors.Is(err, ErrNoAsset) {
		t.Fatalf("err = %v, want ErrNoAsset", err)
	}
}
