package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Capellaf/gmkeep-client/internal/api"
)

type fakeRegistry map[string]string

func (f fakeRegistry) SetString(key, name, value string) error {
	f[key+"|"+name] = value
	return nil
}

func TestInstallCopiesExeAndRegistersLink(t *testing.T) {
	src := filepath.Join(t.TempDir(), "Downloads", "gmkeep-client (1).exe")
	os.MkdirAll(filepath.Dir(src), 0o700)
	if err := os.WriteFile(src, []byte("MZ v1"), 0o755); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "GMKeep")
	reg := fakeRegistry{}

	target, err := Install(src, dir, reg)
	if err != nil {
		t.Fatal(err)
	}
	if target != filepath.Join(dir, ExeName) {
		t.Fatalf("target = %s", target)
	}
	if b, _ := os.ReadFile(target); string(b) != "MZ v1" {
		t.Fatalf("copied = %q", b)
	}
	want := fakeRegistry{
		`Software\Classes\gmkeep|`:                    "URL:GMKeep",
		`Software\Classes\gmkeep|URL Protocol`:        "",
		`Software\Classes\gmkeep\DefaultIcon|`:        `"` + target + `",0`,
		`Software\Classes\gmkeep\shell\open\command|`: `"` + target + `" "%1"`,
	}
	if !reflect.DeepEqual(reg, want) {
		t.Fatalf("registry = %v", reg)
	}

	// A newer download replaces the installed copy.
	os.WriteFile(src, []byte("MZ v2"), 0o755)
	if _, err := Install(src, dir, reg); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "MZ v2" {
		t.Fatalf("updated = %q", b)
	}

	// Running from the installed copy only registers again.
	if _, err := Install(target, dir, fakeRegistry{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(target + ".new"); !os.IsNotExist(err) {
		t.Fatal("temporary copy left behind")
	}
}

type failingRegistry struct{}

func (failingRegistry) SetString(string, string, string) error { return errors.New("denied") }

func TestInstallReportsRegistryError(t *testing.T) {
	src := filepath.Join(t.TempDir(), "c.exe")
	os.WriteFile(src, []byte("MZ"), 0o755)
	if _, err := Install(src, t.TempDir(), failingRegistry{}); err == nil {
		t.Fatal("registry error swallowed")
	}
}

func TestParseLink(t *testing.T) {
	ok := map[string][]string{
		"gmkeep://start?session=0f8c1d2e-3b4a-4c5d-8e9f-0a1b2c3d4e5f": {api.ModeChests, api.ModeZvZ},
		"gmkeep://start/?session=abc&modes=chests":                    {api.ModeChests},
		"GMKEEP://START?session=abc&modes=zvz,chests,zvz":             {api.ModeZvZ, api.ModeChests},
		"  gmkeep://start?session=abc&modes=%20zvz%20 ":               {api.ModeZvZ},
	}
	for raw, modes := range ok {
		l, err := ParseLink(raw)
		if err != nil {
			t.Errorf("%s: %v", raw, err)
			continue
		}
		if l.Action != "start" || !reflect.DeepEqual(l.Modes, modes) {
			t.Errorf("%s: %+v", raw, l)
		}
	}
	bad := []string{
		"",
		"https://start?session=abc",
		"gmkeep://stop?session=abc",
		"gmkeep://start",
		"gmkeep://start?session=../../Windows",
		"gmkeep://start?session=a%5Cb",
		"gmkeep://start/x?session=abc",
		"gmkeep://start?session=abc&modes=market",
	}
	for _, raw := range bad {
		if l, err := ParseLink(raw); err == nil {
			t.Errorf("%q accepted: %+v", raw, l)
		}
	}
}

func TestParseLinkOnlyAndLive(t *testing.T) {
	l, err := ParseLink("gmkeep://start?session=abc&modes=zvz&only=loot%2Cmeter,loot")
	if err != nil || !reflect.DeepEqual(l.Modes, []string{api.ModeZvZ}) ||
		!reflect.DeepEqual(l.Only, []string{api.PartLoot, api.PartMeter}) {
		t.Fatalf("only link: %+v %v", l, err)
	}
	l, err = ParseLink("gmkeep://start?session=abc&modes=zvz")
	if err != nil || l.Only != nil {
		t.Fatalf("no only: %+v %v", l, err)
	}
	l, err = ParseLink("gmkeep://live?session=abc")
	if err != nil || l.Action != "live" || l.SessionID != "abc" {
		t.Fatalf("live link: %+v %v", l, err)
	}
	for _, raw := range []string{
		"gmkeep://start?session=abc&only=chests",
		"gmkeep://live",
		"gmkeep://live?session=../x",
	} {
		if l, err := ParseLink(raw); err == nil {
			t.Errorf("%q accepted: %+v", raw, l)
		}
	}
}

func TestDigitsOnlyAndMessages(t *testing.T) {
	if got := digitsOnly(" 123 456 "); got != "123456" {
		t.Fatalf("digits = %q", got)
	}
	msg := userMessage(&api.UpgradeError{DownloadURL: "https://example.test/dl"})
	if !strings.Contains(msg, "https://example.test/dl") {
		t.Fatalf("upgrade message = %q", msg)
	}
	if msg := userMessage(&api.Error{Status: 401, Code: api.CodeInvalidToken}); !strings.Contains(msg, "desconectado") {
		t.Fatalf("token message = %q", msg)
	}
}

func TestParsePairLink(t *testing.T) {
	l, err := ParseLink("gmkeep://pair?code=123456")
	if err != nil || l.Action != "pair" || l.Code != "123456" {
		t.Fatalf("pair link: %+v %v", l, err)
	}
	for _, raw := range []string{"gmkeep://pair", "gmkeep://pair?code=12345", "gmkeep://pair?code=12a456", "gmkeep://pair?code=1234567"} {
		if l, err := ParseLink(raw); err == nil {
			t.Errorf("%q accepted: %+v", raw, l)
		}
	}
}
