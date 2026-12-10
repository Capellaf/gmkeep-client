package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
)

// RawRetention is how long the raw capture stays on the PC after the batch was sent.
const RawRetention = 7 * 24 * time.Hour

const (
	metaFile  = "session.json"
	batchFile = "batch.json"
	rawFile   = "raw.jsonl.gz"
)

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// ValidSessionID reports whether id is safe to use as a folder name.
func ValidSessionID(id string) bool { return sessionIDPattern.MatchString(id) }

// Meta is what the client remembers about one session (session.json).
type Meta struct {
	ID    string   `json:"id"`
	Modes []string `json:"modes"`
	// Only narrows the ZvZ readers to these parts (api.PartLoot,
	// api.PartMeter); empty runs all of them. The batch keeps Modes.
	Only      []string  `json:"only,omitempty"`
	BaseURL   string    `json:"base_url,omitempty"`
	StartedAt time.Time `json:"started_at"`
	StoppedAt time.Time `json:"stopped_at,omitzero"`
	BuiltAt   time.Time `json:"built_at,omitzero"`
	SentAt    time.Time `json:"sent_at,omitzero"`
	Attempts  int       `json:"attempts,omitempty"`
	LastError string    `json:"last_error,omitempty"`
	// RefusedAt is when the server refused the batch for good; it is not sent
	// again by this client version (RefusedBy).
	RefusedAt time.Time `json:"refused_at,omitzero"`
	RefusedBy string    `json:"refused_by,omitempty"`
	// ReprocessedBy is the client version that sent the meter again, rebuilt
	// from the raw capture (ADR 0148 §8); it is not sent again after that.
	ReprocessedBy string `json:"reprocessed_by,omitempty"`
}

// Pending reports whether the session still has a batch to build or send.
func (m *Meta) Pending() bool { return m.SentAt.IsZero() }

// Refused reports whether version must not send the batch again. A newer
// client tries once more: it may build or send what the older one could not.
func (m *Meta) Refused(version string) bool { return !m.RefusedAt.IsZero() && m.RefusedBy == version }

// Sessions keeps one folder per session: <Dir>\<id>\{session.json, raw.jsonl.gz, batch.json}.
type Sessions struct {
	Dir string
}

// NewSessions returns the session store in dir.
func NewSessions(dir string) *Sessions { return &Sessions{Dir: dir} }

func (s *Sessions) path(id string, name string) string { return filepath.Join(s.Dir, id, name) }

// RawPath returns the raw capture file of a session.
func (s *Sessions) RawPath(id string) string { return s.path(id, rawFile) }

// Create makes the session folder and writes its first meta. An existing
// session keeps its meta and is returned as is.
func (s *Sessions) Create(m *Meta) (*Meta, error) {
	if !ValidSessionID(m.ID) {
		return nil, fmt.Errorf("invalid session id %q", m.ID)
	}
	if old, err := s.Load(m.ID); err == nil {
		return old, nil
	}
	if err := os.MkdirAll(filepath.Join(s.Dir, m.ID), 0o700); err != nil {
		return nil, err
	}
	return m, s.Save(m)
}

// Save writes the meta atomically.
func (s *Sessions) Save(m *Meta) error {
	if !ValidSessionID(m.ID) {
		return fmt.Errorf("invalid session id %q", m.ID)
	}
	return writeJSON(s.path(m.ID, metaFile), m)
}

// Load reads the meta of a session.
func (s *Sessions) Load(id string) (*Meta, error) {
	if !ValidSessionID(id) {
		return nil, fmt.Errorf("invalid session id %q", id)
	}
	var m Meta
	if err := readJSON(s.path(id, metaFile), &m); err != nil {
		return nil, err
	}
	return &m, nil
}

// SaveBatch keeps the built batch, so a failed send goes again unchanged.
func (s *Sessions) SaveBatch(b *api.Batch) error {
	if !ValidSessionID(b.SessionID) {
		return fmt.Errorf("invalid session id %q", b.SessionID)
	}
	return writeJSON(s.path(b.SessionID, batchFile), b)
}

// LoadBatch returns the batch built for a session, or fs.ErrNotExist.
func (s *Sessions) LoadBatch(id string) (*api.Batch, error) {
	var b api.Batch
	if err := readJSON(s.path(id, batchFile), &b); err != nil {
		return nil, err
	}
	return &b, nil
}

// List returns every session with a readable meta, oldest first.
func (s *Sessions) List() ([]*Meta, error) {
	entries, err := os.ReadDir(s.Dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*Meta
	for _, e := range entries {
		if !e.IsDir() || !ValidSessionID(e.Name()) {
			continue
		}
		if m, err := s.Load(e.Name()); err == nil {
			out = append(out, m)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].StartedAt.Before(out[j].StartedAt) })
	return out, nil
}

// Pending returns the sessions whose batch was not sent yet, oldest first.
func (s *Sessions) Pending() ([]*Meta, error) {
	all, err := s.List()
	if err != nil {
		return nil, err
	}
	var out []*Meta
	for _, m := range all {
		if m.Pending() {
			out = append(out, m)
		}
	}
	return out, nil
}

// Remove deletes the folder of a session (a reading cancelled in the app).
func (s *Sessions) Remove(id string) error {
	if !ValidSessionID(id) {
		return fmt.Errorf("invalid session id %q", id)
	}
	return os.RemoveAll(filepath.Join(s.Dir, id))
}

// Cleanup removes the folders of sessions sent, or refused, more than
// RawRetention ago.
func (s *Sessions) Cleanup(now time.Time) (removed []string, err error) {
	all, err := s.List()
	if err != nil {
		return nil, err
	}
	for _, m := range all {
		done := m.SentAt
		if m.Pending() {
			done = m.RefusedAt
		}
		if done.IsZero() || now.Sub(done) < RawRetention {
			continue
		}
		if rmErr := os.RemoveAll(filepath.Join(s.Dir, m.ID)); rmErr != nil {
			err = errors.Join(err, rmErr)
			continue
		}
		removed = append(removed, m.ID)
	}
	return removed, err
}

func writeJSON(path string, v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func readJSON(path string, v any) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}
