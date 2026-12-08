// Package update tells the user when GMKeep has a newer client version.
package update

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
)

// Notice describes a newer client version.
type Notice struct {
	Latest      string
	DownloadURL string
}

// Text is the message shown to the user.
func (n *Notice) Text() string {
	return "Versão nova disponível: " + n.Latest + ". Baixe em: " + n.DownloadURL +
		"\nAbra o arquivo baixado uma vez: ele substitui a versão antiga e o PC continua conectado."
}

// VersionSource is the part of the API client the check needs.
type VersionSource interface {
	Version(ctx context.Context) (*api.VersionInfo, error)
}

// Check asks GMKeep for the latest version. It returns nil when current is up
// to date, is a development build or the answer is unusable; errors are
// returned so the caller can log them, but they never block the client.
func Check(ctx context.Context, src VersionSource, current string) (*Notice, error) {
	if _, ok := parse(current); !ok {
		return nil, nil // "dev" and other non-release builds
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	info, err := src.Version(ctx)
	if err != nil {
		return nil, err
	}
	if info.DownloadURL == "" || !Newer(info.LatestVersion, current) {
		return nil, nil
	}
	return &Notice{Latest: strings.TrimPrefix(info.LatestVersion, "v"), DownloadURL: info.DownloadURL}, nil
}

// Newer reports whether version a is higher than b. Both are "X.Y.Z" with an
// optional "v" prefix; anything else is never newer.
func Newer(a, b string) bool {
	pa, okA := parse(a)
	pb, okB := parse(b)
	if !okA || !okB {
		return false
	}
	for i := range pa {
		if pa[i] != pb[i] {
			return pa[i] > pb[i]
		}
	}
	return false
}

func parse(v string) ([3]int, bool) {
	var out [3]int
	parts := strings.Split(strings.TrimPrefix(strings.TrimSpace(v), "v"), ".")
	if len(parts) != 3 {
		return out, false
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return out, false
		}
		out[i] = n
	}
	return out, true
}
