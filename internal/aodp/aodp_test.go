package aodp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func bits(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		fmt.Fprintf(&b, "%08b", s[i])
	}
	return b.String()
}

func TestSolveMatchesTheReferenceBits(t *testing.T) {
	p := Pow{Key: "k1", Wanted: "0110011"}
	sol, err := Solve(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("aod^" + sol + "^" + p.Key))
	if !strings.HasPrefix(bits(hex.EncodeToString(sum[:])), p.Wanted) {
		t.Fatalf("solution %s does not match", sol)
	}
	if _, err := Solve(context.Background(), Pow{Wanted: "2"}); err == nil {
		t.Fatal("bad challenge accepted")
	}
}

func TestOrdersKeepsThePublicFieldsAndTheZone(t *testing.T) {
	raw := []string{
		`{"Id":15636530720,"UnitPriceSilver":4999930000,"Amount":1,"AuctionType":"offer","ItemTypeId":"T4_BAG","ItemGroupTypeId":"T4_BAG","LocationId":null,"QualityLevel":1,"EnchantmentLevel":0,"Expires":"2027-01-01T00:00:00","SellerName":"Cartman10z"}`,
		`{"Id":2,"ItemTypeId":"T5_BAG","LocationId":"3005-Auction2"}`,
		`not json`,
	}
	got := Orders(raw, "3008")
	if len(got) != 2 || got[0].LocationID != "3008" || got[0].Price != 4999930000 || got[1].LocationID != "3005-Auction2" {
		t.Fatalf("orders = %+v", got)
	}
	if len(Orders(raw[:1], "@ISLAND@x")) != 0 {
		t.Fatal("order outside a market kept")
	}
}

func TestSendOrdersPostsWithTheProof(t *testing.T) {
	var form url.Values
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			_, _ = io.WriteString(w, `{"key":"abc","wanted":"01"}`)
			return
		}
		_ = r.ParseForm()
		form = r.PostForm
		if r.URL.Path != "/pow/marketorders.ingest" || !strings.HasPrefix(r.UserAgent(), "gmkeep-client/") {
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	defer srv.Close()
	u := New("0.13.0")
	err := u.SendOrders(context.Background(), srv.URL, 1, []Order{{ID: 1, ItemID: "T4_BAG", LocationID: "3008"}})
	if err != nil {
		t.Fatal(err)
	}
	if form.Get("key") != "abc" || form.Get("serverid") != "1" || !strings.Contains(form.Get("natsmsg"), `"Orders"`) {
		t.Fatalf("form = %v", form)
	}
	if strings.Contains(form.Get("natsmsg"), "SellerName") {
		t.Fatal("seller name sent")
	}
}

func TestRegionNamesTheRealm(t *testing.T) {
	for ip, want := range map[string]string{
		"5.188.125.10":   "americas",
		"5.45.187.20":    "asia",
		"193.169.238.30": "europe",
		"10.0.0.1":       "",
	} {
		if got := Region(ip); got != want {
			t.Errorf("Region(%s) = %q, want %q", ip, got, want)
		}
	}
}
