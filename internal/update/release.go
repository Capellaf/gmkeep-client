package update

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Self-update (GMKeep v0.23.6): the client downloads the new .exe of the
// public release itself, checks it against the checksums.txt of the same
// release and the release signature (sign.go) and installs it. Only files inside the client's own folder are
// written or removed (ADR 0120 of GMKeep).

// LatestReleaseURL is the GitHub API answer for the newest public release.
const LatestReleaseURL = "https://api.github.com/repos/Capellaf/gmkeep-client/releases/latest"

// maxExeBytes caps the download: the client is a few MB.
const maxExeBytes = 64 << 20

// Release is the newest public release and where its .exe is.
type Release struct {
	Version      string // "X.Y.Z", without the v
	ExeName      string
	ExeURL       string
	ChecksumsURL string
	SigURL       string // "" while the release is not signed
}

// ErrNoAsset means the release has no .exe or no checksums.txt for its version.
var ErrNoAsset = errors.New("release without the client exe or its checksums")

type ghRelease struct {
	TagName string `json:"tag_name"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

// Latest reads the newest public release from url (LatestReleaseURL).
func Latest(ctx context.Context, hc *http.Client, url string) (*Release, error) {
	body, err := get(ctx, hc, url, 1<<20)
	if err != nil {
		return nil, err
	}
	var gh ghRelease
	if err := json.Unmarshal(body, &gh); err != nil {
		return nil, fmt.Errorf("release answer: %w", err)
	}
	version := strings.TrimPrefix(strings.TrimSpace(gh.TagName), "v")
	if _, ok := parse(version); !ok {
		return nil, fmt.Errorf("release tag %q is not a version", gh.TagName)
	}
	r := &Release{Version: version, ExeName: "gmkeep-client-v" + version + ".exe"}
	for _, a := range gh.Assets {
		switch a.Name {
		case r.ExeName:
			r.ExeURL = a.URL
		case "checksums.txt":
			r.ChecksumsURL = a.URL
		case r.ExeName + SigSuffix:
			r.SigURL = a.URL
		}
	}
	if r.ExeURL == "" || r.ChecksumsURL == "" {
		return nil, ErrNoAsset
	}
	return r, nil
}

// Download saves the release .exe in dir and returns its path. The file is
// kept only when its SHA-256 matches the release's checksums.txt and an
// accepted key signed it as this version.
func Download(ctx context.Context, hc *http.Client, r *Release, dir string) (string, error) {
	if r.SigURL == "" {
		return "", ErrNotSigned
	}
	sig, err := get(ctx, hc, r.SigURL, 1<<10)
	if err != nil {
		return "", err
	}
	sums, err := get(ctx, hc, r.ChecksumsURL, 64<<10)
	if err != nil {
		return "", err
	}
	want, err := checksumOf(sums, r.ExeName)
	if err != nil {
		return "", err
	}
	exe, err := get(ctx, hc, r.ExeURL, maxExeBytes)
	if err != nil {
		return "", err
	}
	got := sha256.Sum256(exe)
	if hex.EncodeToString(got[:]) != want {
		return "", fmt.Errorf("checksum mismatch for %s", r.ExeName)
	}
	if err := Verify(r.Version, exe, sig); err != nil {
		return "", fmt.Errorf("%s: %w", r.ExeName, err)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, r.ExeName)
	tmp := path + ".part"
	if err := os.WriteFile(tmp, exe, 0o755); err != nil {
		return "", err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return "", err
	}
	return path, nil
}

// checksumOf finds "<sha256>  <name>" in a checksums.txt.
func checksumOf(sums []byte, name string) (string, error) {
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == name && len(f[0]) == 64 {
			return strings.ToLower(f[0]), nil
		}
	}
	return "", fmt.Errorf("checksums.txt has no line for %s", name)
}

func get(ctx context.Context, hc *http.Client, url string, limit int64) ([]byte, error) {
	if hc == nil {
		hc = &http.Client{Timeout: 2 * time.Minute}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gmkeep-client")
	resp, err := hc.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, fmt.Errorf("GET %s: answer too large", url)
	}
	return b, nil
}
