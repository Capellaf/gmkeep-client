package protocol

import (
	"bufio"
	"compress/gzip"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"time"
)

// rawLine is one captured packet in the raw file (same shape as the spike's .raw.jsonl).
type rawLine struct {
	T    time.Time `json:"t"`
	From string    `json:"from"`
	B64  string    `json:"b64"`
}

// RawWriter appends captured packets to a gzip JSONL file. It is safe for
// concurrent use by several capture sources.
type RawWriter struct {
	mu      sync.Mutex
	f       *os.File
	zw      *gzip.Writer
	bw      *bufio.Writer
	packets int64
	closed  bool
}

// CreateRaw opens the raw capture file at path for appending. Resuming a
// session adds a new gzip member, which Replay reads as one stream.
func CreateRaw(path string) (*RawWriter, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, err
	}
	zw := gzip.NewWriter(f)
	return &RawWriter{f: f, zw: zw, bw: bufio.NewWriterSize(zw, 1<<20)}, nil
}

// Write records one packet. Writes after Close are dropped.
func (w *RawWriter) Write(ts time.Time, from string, payload []byte) error {
	b, err := json.Marshal(rawLine{T: ts.UTC(), From: from, B64: base64.StdEncoding.EncodeToString(payload)})
	if err != nil {
		return err
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.packets++
	if _, err := w.bw.Write(b); err != nil {
		return err
	}
	return w.bw.WriteByte('\n')
}

// Packets returns how many packets were recorded.
func (w *RawWriter) Packets() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.packets
}

// Flush pushes buffered packets to the file, so a crash loses little.
func (w *RawWriter) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	if err := w.bw.Flush(); err != nil {
		return err
	}
	return w.zw.Flush()
}

// Close flushes and closes the file. Calling it twice is safe.
func (w *RawWriter) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	err := errors.Join(w.bw.Flush(), w.zw.Close())
	return errors.Join(err, w.f.Close())
}

// Replay reads a raw capture file and decodes it in order, calling emit for
// each message. A file cut short (for example, by a crash) is read up to the
// last complete packet without error.
func Replay(path string, emit func(Message)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	zr, err := gzip.NewReader(f)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil
		}
		return err
	}
	defer zr.Close()
	// One parser per source address, as in the live capture.
	decoders := map[string]*Decoder{}
	sc := bufio.NewScanner(zr)
	sc.Buffer(make([]byte, 64*1024), 1<<20)
	for sc.Scan() {
		var l rawLine
		if json.Unmarshal(sc.Bytes(), &l) != nil {
			continue
		}
		payload, err := base64.StdEncoding.DecodeString(l.B64)
		if err != nil {
			continue
		}
		d := decoders[l.From]
		if d == nil {
			d = NewDecoder(emit)
			decoders[l.From] = d
		}
		d.Feed(l.T, payload)
	}
	if err := sc.Err(); err != nil && !errors.Is(err, io.ErrUnexpectedEOF) {
		return err
	}
	return nil
}
