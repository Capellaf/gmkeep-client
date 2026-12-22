package update

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// testKey makes a new key the only accepted one for this test.
func testKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(nil)
	if err != nil {
		t.Fatal(err)
	}
	old := releaseKeys
	releaseKeys = []string{base64.StdEncoding.EncodeToString(pub)}
	t.Cleanup(func() { releaseKeys = old })
	return priv
}

func sumOf(exe []byte) string {
	h := sha256.Sum256(exe)
	return hex.EncodeToString(h[:])
}

// releaseServer serves v0.7.0; a nil sig leaves the release unsigned.
func releaseServer(t *testing.T, exe []byte, sum string, sig []byte) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	var srv *httptest.Server
	mux.HandleFunc("/latest", func(w http.ResponseWriter, _ *http.Request) {
		sigAsset := ""
		if sig != nil {
			sigAsset = fmt.Sprintf(`{"name":"gmkeep-client-v0.7.0.exe.sig","browser_download_url":"%s/sig"},`, srv.URL)
		}
		fmt.Fprintf(w, `{"tag_name":"v0.7.0","assets":[%[2]s
			{"name":"gmkeep-client-v0.7.0.exe","browser_download_url":"%[1]s/exe"},
			{"name":"checksums.txt","browser_download_url":"%[1]s/sums"}]}`, srv.URL, sigAsset)
	})
	mux.HandleFunc("/exe", func(w http.ResponseWriter, _ *http.Request) { w.Write(exe) })
	mux.HandleFunc("/sig", func(w http.ResponseWriter, _ *http.Request) { w.Write(sig) })
	mux.HandleFunc("/sums", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, "%s  gmkeep-client-v0.7.0.exe\n", sum)
	})
	srv = httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestLatestAndDownload(t *testing.T) {
	exe := []byte("MZ new client")
	srv := releaseServer(t, exe, sumOf(exe), Sign(testKey(t), "0.7.0", exe))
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
	exe := []byte("MZ tampered")
	srv := releaseServer(t, exe, fmt.Sprintf("%064d", 0), Sign(testKey(t), "0.7.0", exe))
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

// The checksum always matches here: whoever controls the release writes it.
func TestDownloadRefusesBadSignature(t *testing.T) {
	exe := []byte("MZ new client")
	key := testKey(t)
	_, other, _ := ed25519.GenerateKey(nil)
	cases := map[string]struct {
		sig  []byte
		want error
	}{
		"unsigned release":      {nil, ErrNotSigned},
		"another key":           {Sign(other, "0.7.0", exe), ErrBadSignature},
		"another exe":           {Sign(key, "0.7.0", []byte("MZ old")), ErrBadSignature},
		"old version relabeled": {Sign(key, "0.6.0", exe), ErrBadSignature},
		"garbage":               {[]byte("not base64!"), ErrBadSignature},
		"empty":                 {[]byte{}, ErrBadSignature},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			srv := releaseServer(t, exe, sumOf(exe), tc.sig)
			r, err := Latest(context.Background(), srv.Client(), srv.URL+"/latest")
			if err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			if _, err := Download(context.Background(), srv.Client(), r, dir); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Fatalf("left %d files behind", len(entries))
			}
		})
	}
}

func TestNoKeyAcceptsNothing(t *testing.T) {
	exe := []byte("MZ")
	sig := Sign(testKey(t), "0.7.0", exe)
	releaseKeys = nil
	if err := Verify("0.7.0", exe, sig); !errors.Is(err, ErrBadSignature) {
		t.Fatalf("err = %v, want ErrBadSignature", err)
	}
}

func TestReleaseKeysAreValid(t *testing.T) {
	if _, err := Keys(); err != nil {
		t.Fatal(err)
	}
}
