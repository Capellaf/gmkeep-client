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

	inst, err := Install(src, dir, "0.3.2", reg)
	if err != nil {
		t.Fatal(err)
	}
	target := inst.Path
	if inst.Updated || inst.Older != "" {
		t.Fatalf("first install = %+v", inst)
	}
	if target != filepath.Join(dir, ExeName) {
		t.Fatalf("target = %s", target)
	}
	if b, _ := os.ReadFile(target); string(b) != "MZ v1" {
		t.Fatalf("copied = %q", b)
	}
	want := fakeRegistry{
		`Software\Classes\gmkeep|`:                             "URL:GMKeep",
		`Software\Classes\gmkeep|URL Protocol`:                 "",
		`Software\Classes\gmkeep\DefaultIcon|`:                 `"` + target + `",0`,
		`Software\Classes\gmkeep\shell\open\command|`:          `"` + target + `" "%1"`,
		`Software\Microsoft\Windows\CurrentVersion\Run|GMKeep`: `"` + target + `" gmkeep://tray`,
	}
	if !reflect.DeepEqual(reg, want) {
		t.Fatalf("registry = %v", reg)
	}

	// A newer download replaces the installed copy.
	os.WriteFile(src, []byte("MZ v2"), 0o755)
	inst, err = Install(src, dir, "0.3.3", reg)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(target); string(b) != "MZ v2" {
		t.Fatalf("updated = %q", b)
	}
	if !inst.Updated || inst.Previous != "0.3.2" {
		t.Fatalf("update = %+v", inst)
	}

	// Running from the installed copy only registers again.
	if _, err := Install(target, dir, "0.3.3", fakeRegistry{}); err != nil {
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
	if _, err := Install(src, t.TempDir(), "0.3.3", failingRegistry{}); err == nil {
		t.Fatal("registry error swallowed")
	}
}

func TestInstallNeverDowngrades(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "GMKeep")
	newer := filepath.Join(t.TempDir(), "gmkeep-client-v0.3.3.exe")
	os.WriteFile(newer, []byte("MZ new"), 0o755)
	if _, err := Install(newer, dir, "0.3.3", fakeRegistry{}); err != nil {
		t.Fatal(err)
	}
	older := filepath.Join(t.TempDir(), "gmkeep-client-v0.3.2.exe")
	os.WriteFile(older, []byte("MZ old"), 0o755)
	reg := fakeRegistry{}
	inst, err := Install(older, dir, "0.3.2", reg)
	if err != nil {
		t.Fatal(err)
	}
	if inst.Older != "0.3.3" || inst.Updated {
		t.Fatalf("downgrade = %+v", inst)
	}
	if b, _ := os.ReadFile(inst.Path); string(b) != "MZ new" {
		t.Fatalf("installed = %q", b)
	}
	if got := reg[`Software\Classes\gmkeep\shell\open\command|`]; got != `"`+inst.Path+`" "%1"` {
		t.Fatalf("link points at %s", got)
	}
}

func TestSetupTexts(t *testing.T) {
	if strings.Contains(pairPrompt(), "Ferramentas") || !strings.Contains(pairPrompt(), "Meus PCs") {
		t.Fatalf("pair prompt = %q", pairPrompt())
	}
	got := updatedText("0.3.4", Installed{Previous: "0.3.1"})
	want := "Cliente atualizado para a 0.3.4. A versão antiga (0.3.1) foi substituída e o arquivo baixado pode ser apagado. Este PC continua conectado."
	if got != want {
		t.Fatalf("updated = %q", got)
	}
	if !strings.Contains(olderText("0.3.2", "0.3.3"), "mais antiga que a 0.3.3") {
		t.Fatal(olderText("0.3.2", "0.3.3"))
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

func TestCleanLeftovers(t *testing.T) {
	dir := t.TempDir()
	up := filepath.Join(dir, UpdateDir)
	os.MkdirAll(up, 0o700)
	running := filepath.Join(up, "gmkeep-client-v0.7.0.exe")
	stale := filepath.Join(up, "gmkeep-client-v0.6.9.exe")
	old := filepath.Join(dir, ExeName) + ".old"
	for _, p := range []string{running, stale, old} {
		os.WriteFile(p, []byte("MZ"), 0o755)
	}
	CleanLeftovers(dir, running)
	if _, err := os.Stat(running); err != nil {
		t.Fatal("removed the running exe")
	}
	for _, p := range []string{stale, old} {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s left behind", p)
		}
	}
}

func TestParseTrayLink(t *testing.T) {
	l, err := ParseLink("gmkeep://tray")
	if err != nil || l.Action != "tray" {
		t.Fatalf("link = %+v, err = %v", l, err)
	}
}
