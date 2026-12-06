package protocol

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// eventPacket builds a minimal Photon packet with one reliable event whose
// game code (param 252) is code.
func eventPacket(code byte) []byte {
	body := []byte{0, 4, 1, 1, 252, 11, code} // signal, msgEvent, photon code, 1 param: 252 = int1(code)
	cmd := make([]byte, 12)
	cmd[0] = 6 // send reliable
	binary.BigEndian.PutUint32(cmd[4:], uint32(12+len(body)))
	pkt := []byte{0, 1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0}
	pkt = append(pkt, cmd...)
	return append(pkt, body...)
}

func TestRawWriterAndReplayDecodeInOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raw.jsonl.gz")
	w, err := CreateRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 6, 20, 0, 0, 0, time.UTC)
	for i, code := range []byte{98, 29, 7} {
		if err := w.Write(t0.Add(time.Duration(i)*time.Second), "1.2.3.4", eventPacket(code)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Write(t0, "1.2.3.4", []byte{0xff, 0x01}); err != nil { // garbage is skipped
		t.Fatal(err)
	}
	if w.Packets() != 4 {
		t.Fatalf("packets = %d", w.Packets())
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal("second close:", err)
	}

	var got []Message
	if err := Replay(path, func(m Message) { got = append(got, m) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("got %d messages, want 3", len(got))
	}
	for i, want := range []uint16{98, 29, 7} {
		if got[i].Kind != Event || got[i].Code != want {
			t.Fatalf("message %d = %+v, want event %d", i, got[i], want)
		}
	}
	if !got[2].Time.Equal(t0.Add(2 * time.Second)) {
		t.Fatalf("time = %v", got[2].Time)
	}
}

func TestReplayToleratesTruncatedFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "raw.jsonl.gz")
	w, err := CreateRaw(path)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 50; i++ {
		_ = w.Write(time.Now(), "a", eventPacket(98))
	}
	if err := w.Flush(); err != nil {
		t.Fatal(err)
	}
	// Simulate a crash: copy the flushed bytes without the gzip footer.
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	cut := filepath.Join(t.TempDir(), "cut.jsonl.gz")
	if err := os.WriteFile(cut, data, 0o600); err != nil {
		t.Fatal(err)
	}
	n := 0
	if err := Replay(cut, func(Message) { n++ }); err != nil {
		t.Fatal(err)
	}
	if n != 50 {
		t.Fatalf("got %d messages, want 50", n)
	}
	w.Close()
}

func TestFeedSurvivesMalformedPacket(t *testing.T) {
	d := NewDecoder(func(Message) {})
	// A command length pointing past the end must not panic out of Feed.
	pkt := eventPacket(1)
	binary.BigEndian.PutUint32(pkt[16:], 0xffffffff)
	d.Feed(time.Now(), pkt)
}
