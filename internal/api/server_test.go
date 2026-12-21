package api

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestServerHeaderAndWrongServer(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.Header.Get(ServerHeader))
		w.WriteHeader(http.StatusConflict)
		io.WriteString(w, `{"error":"wrong_server"}`)
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "t", "1.0.0")
	albionServer.Store("")
	_, err := c.Pair(context.Background(), "123456", "PC")
	SetAlbionServer("europe")
	SetAlbionServer("") // ignored
	_, err = c.Pair(context.Background(), "123456", "PC")
	if len(got) != 2 || got[0] != "" || got[1] != "europe" {
		t.Fatalf("headers = %q", got)
	}
	if !HasCode(err, CodeWrongServer) || !IsRefused(err) || IsRetryable(err) {
		t.Fatalf("wrong_server = %v (refused %v, retryable %v)", err, IsRefused(err), IsRetryable(err))
	}
	albionServer.Store("")
}
