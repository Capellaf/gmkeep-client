package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestPairSendsCodeAndReturnsToken(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/client/v1/pair" || r.Method != http.MethodPost {
			t.Errorf("got %s %s", r.Method, r.URL.Path)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("pair sent a token")
		}
		var body map[string]string
		json.NewDecoder(r.Body).Decode(&body)
		if body["code"] != "123456" || body["name"] != "PC" {
			t.Errorf("body = %v", body)
		}
		io.WriteString(w, `{"token":"t1","device_id":"d1"}`)
	}))
	defer srv.Close()
	res, err := NewClient(srv.URL+"/", "", "1.0.0").Pair(context.Background(), "123456", "PC")
	if err != nil || res.Token != "t1" {
		t.Fatalf("pair = %+v, %v", res, err)
	}
}

func TestErrorsKeepStableCodes(t *testing.T) {
	status := http.StatusUnauthorized
	body := `{"error":"invalid_token","message":"revoked"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
		io.WriteString(w, body)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "x", "1.0.0")

	_, err := c.Heartbeat(context.Background(), "s1", nil, nil)
	if !HasCode(err, CodeInvalidToken) || IsRetryable(err) {
		t.Fatalf("401: %v (retryable %v)", err, IsRetryable(err))
	}

	status, body = http.StatusUpgradeRequired, `{"error":"upgrade_required","download_url":"https://example.test/dl"}`
	err = c.Stop(context.Background(), "s1")
	var up *UpgradeError
	if !errors.As(err, &up) || up.DownloadURL != "https://example.test/dl" || IsRetryable(err) {
		t.Fatalf("426: %v", err)
	}

	status, body = http.StatusBadGateway, "<html>"
	if err = c.Stop(context.Background(), "s1"); !IsRetryable(err) {
		t.Fatalf("502 not retryable: %v", err)
	}
}

func TestImportNeedsSealedBatch(t *testing.T) {
	b := NewBatch("s1", "1.0.0", []string{ModeZvZ}, time.Unix(0, 0), time.Unix(60, 0))
	if _, err := NewClient("http://127.0.0.1:1", "x", "1").Import(context.Background(), b); err == nil {
		t.Fatal("unsealed batch sent")
	}
	if err := b.Seal(); err != nil || len(b.ImportHash) != 64 {
		t.Fatalf("seal: %q %v", b.ImportHash, err)
	}
	h := b.ImportHash
	b.Loot = append(b.Loot, LootEvent{EventHash: "e1", ItemID: "T4_BAG", Qty: 1})
	b.Seal()
	if b.ImportHash == h {
		t.Fatal("hash did not change with the content")
	}
}

func TestSessionIDIsEscapedInPath(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.URL.EscapedPath()
		io.WriteString(w, `{"stop":false}`)
	}))
	defer srv.Close()
	NewClient(srv.URL, "x", "1").Heartbeat(context.Background(), "a/b", nil, nil)
	if got != "/api/client/v1/sessions/a%2Fb/heartbeat" {
		t.Fatalf("path = %s", got)
	}
}

func TestHeartbeatSendsCountersAndImportReadsNext(t *testing.T) {
	var beat map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/client/v1/sessions/s1/heartbeat":
			json.NewDecoder(r.Body).Decode(&beat)
			io.WriteString(w, `{"stop":false}`)
		case "/api/client/v1/sessions/s1/import":
			io.WriteString(w, `{"status":"imported","next":{"session_id":"s2","phase":"chest_live"}}`)
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "x", "1")
	if _, err := c.Heartbeat(context.Background(), "s1", &Counters{LootSeen: 3, DeathsSeen: 1, MeterPlayers: 7}, nil); err != nil {
		t.Fatal(err)
	}
	cs, _ := beat["counters"].(map[string]any)
	if cs["loot_seen"] != 3.0 || cs["deaths_seen"] != 1.0 || cs["meter_players"] != 7.0 {
		t.Fatalf("heartbeat body = %v", beat)
	}
	b := NewBatch("s1", "1", []string{ModeZvZ}, time.Unix(0, 0), time.Unix(60, 0))
	b.Seal()
	res, err := c.Import(context.Background(), b)
	if err != nil || res.Next == nil || res.Next.SessionID != "s2" || res.Next.Phase != PhaseChestLive {
		t.Fatalf("import = %+v, %v", res, err)
	}
}

func TestIsRefusedOnlyForRefusalCodes(t *testing.T) {
	for _, c := range []struct {
		err  error
		want bool
	}{
		{&Error{Status: 400, Code: CodeInvalidBody}, true},
		{&Error{Status: 422, Code: CodeModeMismatch}, true},
		{&Error{Status: 409, Code: CodeSessionClosed}, true},
		{&Error{Status: 403, Code: CodeSessionOtherDevice}, true},
		{&Error{Status: 401, Code: CodeInvalidToken}, false},
		{&Error{Status: 503, Code: "retry_later"}, false},
		{&Error{Status: 400}, false},
	} {
		if got := IsRefused(c.err); got != c.want {
			t.Errorf("IsRefused(%v) = %v", c.err, got)
		}
	}
}

// GMKeep ADR 0225 §5: /version answers the notes in the client's language.
func TestVersionSendsLanguageAndReadsNotes(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Accept-Language") != "es" {
			t.Errorf("Accept-Language = %q", r.Header.Get("Accept-Language"))
		}
		io.WriteString(w, `{"latest_version":"0.12.0","notes":["Uno"],"notes_url":"https://x.test/cliente"}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "tok", "0.12.0")
	c.Lang = "es"
	info, err := c.Version(context.Background())
	if err != nil || len(info.Notes) != 1 || info.Notes[0] != "Uno" || info.NotesURL != "https://x.test/cliente" {
		t.Fatalf("info = %+v, err = %v", info, err)
	}
}

func TestTokenOnlyGoesOverHTTPS(t *testing.T) {
	for _, base := range []string{"http://app.gmkeep.com", "http://localhost.evil.test", "ftp://app.gmkeep.com", "app.gmkeep.com"} {
		_, err := NewClient(base, "t1", "1.0.0").Version(context.Background())
		if !errors.Is(err, ErrInsecureURL) || IsRetryable(err) {
			t.Errorf("%s: err = %v (retryable %v)", base, err, IsRetryable(err))
		}
	}
}

func TestRedirectToHTTPIsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://app.gmkeep.com/", http.StatusFound)
	}))
	defer srv.Close()
	_, err := NewClient(srv.URL, "t1", "1.0.0").Version(context.Background())
	if !errors.Is(err, ErrInsecureURL) {
		t.Fatalf("err = %v, want ErrInsecureURL", err)
	}
}
