// Package i18n holds the texts the client shows (windows, tray, notifications) in Portuguese, English and Spanish
// (ADR 0131 of the GMKeep repository). The language is the Windows display language: Portuguese and Spanish when
// Windows is in them, English otherwise.
package i18n

import (
	"fmt"
	"strings"
)

// Lang is a language of the client texts.
type Lang int

const (
	PT Lang = iota
	EN
	ES
)

var current = detect()

// Set changes the language (tests, or a future setting).
func Set(l Lang) { current = l }

// Current is the language in use.
func Current() Lang { return current }

// Tag is the BCP 47 tag of the language in use, sent to the GMKeep for the
// release notes (GMKeep ADR 0225 §5).
func Tag() string {
	switch current {
	case PT:
		return "pt-BR"
	case ES:
		return "es"
	}
	return "en"
}

// FromTag maps a BCP 47 tag or a POSIX locale ("pt_BR.UTF-8", "es-419") to a language: pt → PT, es → ES, else EN.
func FromTag(tag string) Lang {
	t := strings.ToLower(strings.TrimSpace(tag))
	switch {
	case strings.HasPrefix(t, "pt"):
		return PT
	case strings.HasPrefix(t, "es"):
		return ES
	}
	return EN
}

// T returns the text of key in the current language, formatted with args; Portuguese when a key is missing.
func T(key string, args ...any) string {
	text, ok := texts[current][key]
	if !ok {
		text = texts[PT][key]
	}
	if len(args) == 0 {
		return text
	}
	return fmt.Sprintf(text, args...)
}
