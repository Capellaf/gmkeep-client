package session

import (
	"compress/gzip"
	"context"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Capellaf/gmkeep-client/internal/api"
	"github.com/Capellaf/gmkeep-client/internal/capture"
	"github.com/Capellaf/gmkeep-client/internal/protocol"
	"github.com/Capellaf/gmkeep-client/internal/store"
)

// fakeServer is a GMKeep client API that keeps imports by import_hash, like
// the real one, and can fail the first imports.
type fakeServer struct {
	mu           sync.Mutex
	failImports  int
	importStatus int
	stopOnBeat   bool
	cancelOnBeat bool
	importCode   string
	beats        int
	stops        int
	importCalls  int
	imports      map[string]api.Batch
	next         *api.Next
	counters     []*api.Counters
	lives        []map[string]any
	failLives    int
}

func newFakeServer(t *testing.T) (*fakeServer, *api.Client) {
	t.Helper()
	f := &fakeServer{imports: map[string]api.Batch{}, importStatus: http.StatusServiceUnavailable}
	srv := httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(srv.Close)
	return f, api.NewClient(srv.URL, "tok", "1.2.3")
}

func (f *fakeServer) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.Header.Get("Authorization") != "Bearer tok" || r.Header.Get(api.VersionHeader) != "1.2.3" {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":"invalid_token"}`)
		return
	}
	switch {
	case strings.HasSuffix(r.URL.Path, "/heartbeat"):
		f.beats++
		var body struct {
			Counters *api.Counters `json:"counters"`
		}
		json.NewDecoder(r.Body).Decode(&body)
		f.counters = append(f.counters, body.Counters)
		json.NewEncoder(w).Encode(map[string]bool{"stop": f.stopOnBeat || f.cancelOnBeat, "cancel": f.cancelOnBeat})
	case strings.HasSuffix(r.URL.Path, "/live"):
		if f.failLives > 0 {
			f.failLives--
			w.WriteHeader(http.StatusBadGateway)
			return
		}
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		f.lives = append(f.lives, body)
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.URL.Path, "/stop"):
		f.stops++
		w.WriteHeader(http.StatusNoContent)
	case strings.HasSuffix(r.URL.Path, "/import"):
		f.importCalls++
		if f.failImports > 0 {
			f.failImports--
			w.WriteHeader(f.importStatus)
			if f.importCode != "" {
				io.WriteString(w, `{"error":"`+f.importCode+`"}`)
			}
			return
		}
		if r.Header.Get("Content-Encoding") != "gzip" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		zr, err := gzip.NewReader(r.Body)
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		var b api.Batch
		if err := json.NewDecoder(zr).Decode(&b); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		if _, seen := f.imports[b.ImportHash]; !seen {
			f.imports[b.ImportHash] = b
		}
		json.NewEncoder(w).Encode(api.ImportResponse{Status: "imported", Next: f.next})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func newRunner(t *testing.T, client API) (*Runner, *[]time.Duration) {
	t.Helper()
	var waits []time.Duration
	r := &Runner{
		Sessions:       store.NewSessions(t.TempDir()),
		API:            client,
		Version:        "1.2.3",
		Log:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		HeartbeatEvery: 10 * time.Millisecond,
		FlushEvery:     5 * time.Millisecond,
		MaxAttempts:    4,
		FirstBackoff:   time.Second,
		MaxBackoff:     3 * time.Second,
		Sleep: func(_ context.Context, d time.Duration) error {
			waits = append(waits, d)
			return nil
		},
	}
	return r, &waits
}

// countingReader checks that the session feeds the decoded messages to the readers.
type countingReader struct {
	mode string
	n    int
}

func (c *countingReader) Mode() string            { return c.mode }
func (c *countingReader) Handle(protocol.Message) { c.n++ }
func (c *countingReader) Contribute(b *api.Batch) {
	b.Chests = append(b.Chests, api.ChestSnapshot{TabName: "seen", TotalValue: int64(c.n)})
}

func eventPacket(code byte) []byte {
	body := []byte{0, 4, 1, 1, 252, 11, code}
	cmd := make([]byte, 12)
	cmd[0] = 6
	binary.BigEndian.PutUint32(cmd[4:], uint32(12+len(body)))
	pkt := []byte{0, 1, 0, 1, 0, 0, 0, 0, 0, 0, 0, 0}
	return append(append(pkt, cmd...), body...)
}

// fakeCapture sends n packets as soon as the capture starts.
func fakeCapture(n int) StartCapture {
	return func(h capture.Handler) error {
		for i := 0; i < n; i++ {
			h(time.Now(), "10.0.0.1", eventPacket(98))
		}
		return nil
	}
}

func TestRecordStopsWhenAppAnswersStopAndSendsBatch(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.stopOnBeat = true
	r, _ := newRunner(t, client)
	reader := &countingReader{mode: api.ModeChests}
	r.Readers = func(modes []string) []protocol.Reader { return []protocol.Reader{reader} }

	reason, err := r.Record(context.Background(), &store.Meta{ID: "s1", Modes: []string{api.ModeChests}}, fakeCapture(3), nil)
	if err != nil || reason != StoppedByApp {
		t.Fatalf("record = %s, %v", reason, err)
	}
	if _, err := r.Finish(context.Background(), "s1"); err != nil {
		t.Fatal(err)
	}
	if srv.stops != 1 || len(srv.imports) != 1 {
		t.Fatalf("stops=%d imports=%d", srv.stops, len(srv.imports))
	}
	for _, b := range srv.imports {
		if b.SessionID != "s1" || len(b.Chests) != 1 || b.Chests[0].TotalValue != 3 {
			t.Fatalf("batch = %+v", b)
		}
		if b.Loot == nil || b.SchemaVersion != api.SchemaVersion || b.ClientVersion != "1.2.3" {
			t.Fatalf("batch header = %+v", b)
		}
	}
	m, _ := r.Sessions.Load("s1")
	if m.Pending() || m.StoppedAt.IsZero() || m.BuiltAt.IsZero() {
		t.Fatalf("meta = %+v", m)
	}
	// Finishing again sends nothing.
	if _, err := r.Finish(context.Background(), "s1"); err != nil || srv.importCalls != 1 {
		t.Fatalf("second finish: calls=%d err=%v", srv.importCalls, err)
	}
}

func TestRecordStopsFromTray(t *testing.T) {
	_, client := newFakeServer(t)
	r, _ := newRunner(t, client)
	r.HeartbeatEvery = time.Hour
	stop := make(chan struct{})
	close(stop)
	reason, err := r.Record(context.Background(), &store.Meta{ID: "s1", Modes: []string{api.ModeZvZ}}, fakeCapture(1), stop)
	if err != nil || reason != StoppedByUser {
		t.Fatalf("record = %s, %v", reason, err)
	}
	if _, err := r.Record(context.Background(), &store.Meta{ID: "s1"}, fakeCapture(0), stop); err == nil {
		t.Fatal("a stopped session was recorded again")
	}
}

func TestSendQueueRetriesWithGrowingWaitAndIsIdempotent(t *testing.T) {
	srv, client := newFakeServer(t)
	r, waits := newRunner(t, client)
	r.HeartbeatEvery = time.Hour
	stop := make(chan struct{})
	close(stop)
	if _, err := r.Record(context.Background(), &store.Meta{ID: "s1", Modes: []string{api.ModeChests}}, fakeCapture(2), stop); err != nil {
		t.Fatal(err)
	}

	// The server is down for longer than one start: the batch stays pending.
	srv.failImports = 10
	if _, err := r.Finish(context.Background(), "s1"); err == nil {
		t.Fatal("finish succeeded with the server down")
	}
	if got := *waits; len(got) != 3 || got[0] != time.Second || got[1] != 2*time.Second || got[2] != 3*time.Second {
		t.Fatalf("waits = %v", got)
	}
	m, _ := r.Sessions.Load("s1")
	if !m.Pending() || m.LastError == "" || m.Attempts != 4 {
		t.Fatalf("meta after failure = %+v", m)
	}
	first, _ := r.Sessions.LoadBatch("s1")

	// Next start: the server is back after one more failure.
	srv.failImports = 1
	if err := r.SendPending(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
	m, _ = r.Sessions.Load("s1")
	if m.Pending() {
		t.Fatal("still pending after the server came back")
	}
	if len(srv.imports) != 1 {
		t.Fatalf("imports = %d", len(srv.imports))
	}
	if _, ok := srv.imports[first.ImportHash]; !ok {
		t.Fatal("the resent batch changed its import_hash")
	}

	// Sending the same batch again (for example, after a lost answer) does not duplicate it.
	if _, err := client.Import(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	if len(srv.imports) != 1 {
		t.Fatalf("repeated import duplicated: %d", len(srv.imports))
	}
	if err := r.SendPending(context.Background(), ""); err != nil {
		t.Fatal(err)
	}
}

func TestFinishDoesNotRetryRefusedImport(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.failImports = 1
	srv.importStatus = http.StatusBadRequest
	r, waits := newRunner(t, client)
	if _, err := r.Sessions.Create(&store.Meta{ID: "s1", StoppedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Finish(context.Background(), "s1"); err == nil {
		t.Fatal("expected error")
	}
	if srv.importCalls != 1 || len(*waits) != 0 {
		t.Fatalf("calls=%d waits=%v", srv.importCalls, *waits)
	}
}

func TestSendPendingFinishesInterruptedSession(t *testing.T) {
	srv, client := newFakeServer(t)
	r, _ := newRunner(t, client)
	// A session cut off while recording: meta without stopped_at and a raw file.
	if _, err := r.Sessions.Create(&store.Meta{ID: "s9", Modes: []string{api.ModeZvZ}, StartedAt: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	w, err := protocol.CreateRaw(r.Sessions.RawPath("s9"))
	if err != nil {
		t.Fatal(err)
	}
	w.Write(time.Now(), "a", eventPacket(1))
	w.Close()

	// The session being recorded now is left alone.
	if _, err := r.Sessions.Create(&store.Meta{ID: "live", StartedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}

	if err := r.SendPending(context.Background(), "live"); err != nil {
		t.Fatal(err)
	}
	if live, _ := r.Sessions.Load("live"); !live.StoppedAt.IsZero() || !live.Pending() {
		t.Fatalf("live session touched: %+v", live)
	}
	m, _ := r.Sessions.Load("s9")
	if m.Pending() || m.StoppedAt.IsZero() || srv.stops != 1 || len(srv.imports) != 1 {
		t.Fatalf("meta=%+v stops=%d imports=%d", m, srv.stops, len(srv.imports))
	}
}

func TestSendPendingStopsOnRevokedToken(t *testing.T) {
	srv, good := newFakeServer(t)
	bad := api.NewClient(good.BaseURL, "revoked", "1.2.3")
	r, _ := newRunner(t, bad)
	for _, id := range []string{"a", "b"} {
		r.Sessions.Create(&store.Meta{ID: id, StoppedAt: time.Now()})
	}
	err := r.SendPending(context.Background(), "")
	if !api.HasCode(err, api.CodeInvalidToken) {
		t.Fatalf("err = %v", err)
	}
	if srv.importCalls != 0 {
		t.Fatalf("import calls = %d", srv.importCalls)
	}
}

func TestReadersForModes(t *testing.T) {
	if got := ReadersFor([]string{api.ModeChests}); len(got) != 1 || got[0].Mode() != api.ModeChests {
		t.Fatalf("chests = %v", got)
	}
	if got := ReadersFor([]string{api.ModeZvZ}); len(got) != 2 {
		t.Fatalf("zvz = %d readers", len(got))
	}
	if got := ReadersFor([]string{api.ModeChests, api.ModeZvZ}); len(got) != 3 {
		t.Fatalf("both = %d readers", len(got))
	}
}

func TestReadersForParts(t *testing.T) {
	meta := &store.Meta{Modes: []string{api.ModeZvZ}, Only: []string{api.PartMeter}}
	got := ReadersFor(ReaderModes(meta))
	if len(got) != 1 {
		t.Fatalf("only meter = %d readers", len(got))
	}
	if p, ok := got[0].(partReader); !ok || p.Part() != api.PartMeter {
		t.Fatalf("only meter = %T", got[0])
	}
	meta.Only = []string{api.PartLoot, api.PartMeter}
	if got := ReadersFor(ReaderModes(meta)); len(got) != 2 {
		t.Fatalf("loot and meter = %d readers", len(got))
	}
	meta.Only = nil
	if got := ReaderModes(meta); len(got) != 1 || got[0] != api.ModeZvZ {
		t.Fatalf("no only = %v", got)
	}
}

func TestItemNameAddsEnchantment(t *testing.T) {
	if got, ok := itemName(7470); !ok || got != "T6_MAIN_ARCANESTAFF_UNDEAD@3" {
		t.Fatalf("itemName(7470) = %q, %v", got, ok)
	}
	if _, ok := itemName(-1); ok {
		t.Fatal("unknown index must not resolve")
	}
}

func TestRecordDropsACancelledReading(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.cancelOnBeat = true
	r, _ := newRunner(t, client)
	reason, err := r.Record(context.Background(), &store.Meta{ID: "s1", Modes: []string{api.ModeZvZ}}, fakeCapture(1), nil)
	if err != nil || reason != StoppedByCancel {
		t.Fatalf("record = %s, %v", reason, err)
	}
	if _, err := r.Sessions.Load("s1"); err == nil {
		t.Fatal("cancelled session still on disk")
	}
	if pending, _ := r.Sessions.Pending(); len(pending) != 0 {
		t.Fatalf("pending = %+v", pending)
	}
}

func TestRefusedBatchIsNotResentByTheSameVersion(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.failImports = 1
	srv.importStatus = http.StatusUnprocessableEntity
	srv.importCode = api.CodeModeMismatch
	r, _ := newRunner(t, client)
	if _, err := r.Sessions.Create(&store.Meta{ID: "s1", StoppedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := r.SendPending(context.Background(), ""); !api.IsRefused(err) {
		t.Fatalf("err = %v", err)
	}
	m, _ := r.Sessions.Load("s1")
	if m.RefusedAt.IsZero() || m.RefusedBy != "1.2.3" || !m.Refused("1.2.3") {
		t.Fatalf("meta = %+v", m)
	}
	// The same version skips it; a newer one tries once more (and here it gets in).
	if err := r.SendPending(context.Background(), ""); err != nil || srv.importCalls != 1 {
		t.Fatalf("resent: calls=%d err=%v", srv.importCalls, err)
	}
	r.Version = "1.2.4"
	if err := r.SendPending(context.Background(), ""); err != nil || srv.importCalls != 2 || len(srv.imports) != 1 {
		t.Fatalf("newer version: calls=%d imports=%d err=%v", srv.importCalls, len(srv.imports), err)
	}
}

func TestCheckNowEndsACancelledReadingBeforeTheNextBeat(t *testing.T) {
	srv, client := newFakeServer(t)
	srv.cancelOnBeat = true
	r, _ := newRunner(t, client)
	r.HeartbeatEvery = time.Hour // only CheckNow can send the heartbeat
	check := make(chan struct{}, 1)
	check <- struct{}{}
	r.CheckNow = check
	done := make(chan StopReason, 1)
	go func() {
		reason, _ := r.Record(context.Background(), &store.Meta{ID: "s1", Modes: []string{api.ModeZvZ}}, fakeCapture(1), nil)
		done <- reason
	}()
	select {
	case reason := <-done:
		if reason != StoppedByCancel {
			t.Fatalf("reason = %s", reason)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("CheckNow did not send the heartbeat")
	}
}
