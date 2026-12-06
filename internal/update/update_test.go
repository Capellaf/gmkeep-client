package update

import (
	"context"
	"errors"
	"testing"

	"github.com/Capellaf/gmkeep-client/internal/api"
)

type fakeSource struct {
	info *api.VersionInfo
	err  error
}

func (f fakeSource) Version(context.Context) (*api.VersionInfo, error) { return f.info, f.err }

func TestNewer(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.0.1", "1.0.0", true},
		{"v1.2.0", "1.1.9", true},
		{"1.10.0", "1.9.0", true},
		{"1.0.0", "1.0.0", false},
		{"1.0.0", "1.0.1", false},
		{"dev", "1.0.0", false},
		{"1.0", "1.0.0", false},
		{"1.0.0", "dev", false},
	}
	for _, c := range cases {
		if got := Newer(c.a, c.b); got != c.want {
			t.Errorf("Newer(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestCheck(t *testing.T) {
	ctx := context.Background()
	info := &api.VersionInfo{LatestVersion: "v1.2.0", DownloadURL: "https://example.test/dl"}

	n, err := Check(ctx, fakeSource{info: info}, "1.1.0")
	if err != nil || n == nil || n.Latest != "1.2.0" || n.DownloadURL != info.DownloadURL {
		t.Fatalf("newer: n=%+v err=%v", n, err)
	}
	if n, _ := Check(ctx, fakeSource{info: info}, "1.2.0"); n != nil {
		t.Fatalf("same version: %+v", n)
	}
	if n, _ := Check(ctx, fakeSource{info: info}, "dev"); n != nil {
		t.Fatalf("dev build: %+v", n)
	}
	if n, _ := Check(ctx, fakeSource{info: &api.VersionInfo{LatestVersion: "2.0.0"}}, "1.0.0"); n != nil {
		t.Fatalf("no download url: %+v", n)
	}
	boom := errors.New("offline")
	if _, err := Check(ctx, fakeSource{err: boom}, "1.0.0"); !errors.Is(err, boom) {
		t.Fatalf("err = %v", err)
	}
}
