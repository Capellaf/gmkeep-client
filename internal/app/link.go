// Package app wires the client together: install and gmkeep:// registration,
// pairing, the reading session and the queue of batches to send.
package app

import (
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

// Scheme is the URL scheme the app opens the client with.
const Scheme = "gmkeep"

// Link is a parsed gmkeep:// link.
type Link struct {
	Action    string   // "start" or "pair"
	SessionID string   // start: client_session id created by the app
	Modes     []string // start: api.ModeChests and/or api.ModeZvZ
	Code      string   // pair: 6-digit code from "Conectar este PC"
}

// ParseLink reads gmkeep://start?session=<id>[&modes=chests,zvz] and
// gmkeep://pair?code=<6 digits>. Without modes the session reads everything;
// the readers off in the app send nothing.
func ParseLink(raw string) (*Link, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return nil, fmt.Errorf("invalid link: %w", err)
	}
	if !strings.EqualFold(u.Scheme, Scheme) {
		return nil, fmt.Errorf("invalid link scheme %q", u.Scheme)
	}
	action := strings.ToLower(u.Host)
	if action == "" { // gmkeep:start?… or gmkeep:///start
		action = strings.ToLower(strings.Trim(u.Opaque+u.Path, "/"))
	} else if p := strings.Trim(u.Path, "/"); p != "" {
		return nil, fmt.Errorf("invalid link path %q", u.Path)
	}
	q := u.Query()
	if action == "pair" {
		code := q.Get("code")
		if len(code) != 6 || digitsOnly(code) != code {
			return nil, errors.New("invalid or missing pair code")
		}
		return &Link{Action: action, Code: code}, nil
	}
	if action != "start" {
		return nil, fmt.Errorf("unknown link action %q", action)
	}
	id := q.Get("session")
	if !store.ValidSessionID(id) {
		return nil, errors.New("invalid or missing session id")
	}
	modes, err := parseModes(q.Get("modes"))
	if err != nil {
		return nil, err
	}
	return &Link{Action: action, SessionID: id, Modes: modes}, nil
}

func parseModes(s string) ([]string, error) {
	if strings.TrimSpace(s) == "" {
		return []string{api.ModeChests, api.ModeZvZ}, nil
	}
	seen := map[string]bool{}
	var out []string
	for _, m := range strings.Split(s, ",") {
		m = strings.ToLower(strings.TrimSpace(m))
		if m != api.ModeChests && m != api.ModeZvZ {
			return nil, fmt.Errorf("unknown mode %q", m)
		}
		if !seen[m] {
			seen[m] = true
			out = append(out, m)
		}
	}
	return out, nil
}
