package i18n

import (
	"strings"
	"testing"
)

func TestEveryLanguageHasEveryKey(t *testing.T) {
	for _, lang := range []Lang{EN, ES} {
		for key, pt := range texts[PT] {
			text, ok := texts[lang][key]
			if !ok {
				t.Errorf("lang %d: missing %q", lang, key)
				continue
			}
			if strings.Count(text, "%s") != strings.Count(pt, "%s") {
				t.Errorf("lang %d: %q has a different number of %%s", lang, key)
			}
		}
		if len(texts[lang]) != len(texts[PT]) {
			t.Errorf("lang %d: %d keys, want %d", lang, len(texts[lang]), len(texts[PT]))
		}
	}
}

func TestFromTag(t *testing.T) {
	cases := map[string]Lang{"pt_BR.UTF-8": PT, "pt-PT": PT, "es-419": ES, "es_ES": ES, "en-US": EN, "fr": EN, "": EN}
	for tag, want := range cases {
		if got := FromTag(tag); got != want {
			t.Errorf("FromTag(%q) = %d, want %d", tag, got, want)
		}
	}
}

func TestT(t *testing.T) {
	defer Set(Current())
	Set(EN)
	if got := T("updated", "0.4.0"); got != "Client updated to 0.4.0." {
		t.Errorf("got %q", got)
	}
	Set(ES)
	if got := T("stopReading"); got != "Detener lectura" {
		t.Errorf("got %q", got)
	}
}
