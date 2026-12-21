// Package aodp sends the market orders the player sees in the game to the
// Albion Online Data Project (GMKeep ADR 0235 §4), the way albiondata-client
// (MIT, github.com/ao-data/albiondata-client) does: the game's order JSON
// trimmed to the public fields, posted with a proof of work to the server of
// the game's realm. Off unless the GMKeep app turns it on.
package aodp

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Topics of the AODP ingest.
const (
	TopicOffers = "marketorders.ingest"
)

// Order is one market order with the fields the AODP keeps (lib.MarketOrder).
type Order struct {
	ID               int64  `json:"Id"`
	ItemID           string `json:"ItemTypeId"`
	GroupTypeID      string `json:"ItemGroupTypeId"`
	LocationID       string `json:"LocationId"`
	QualityLevel     int    `json:"QualityLevel"`
	EnchantmentLevel int    `json:"EnchantmentLevel"`
	Price            int64  `json:"UnitPriceSilver"`
	Amount           int    `json:"Amount"`
	AuctionType      string `json:"AuctionType"`
	Expires          string `json:"Expires"`
}

var digits = regexp.MustCompile(`^[0-9]+$`)

// ValidLocation mirrors albionState.IsValidLocation: a market zone id.
func ValidLocation(id string) bool {
	return digits.MatchString(id) || strings.HasPrefix(id, "BLACKBANK-") ||
		strings.HasSuffix(id, "-HellDen") || strings.HasSuffix(id, "-Auction2")
}

// Orders parses the order strings of an opAuctionGetOffers or
// opAuctionGetRequests answer. An order without a location (royal cities)
// takes the zone the player is in. Bad entries are skipped.
func Orders(raw []string, location string) []Order {
	out := make([]Order, 0, len(raw))
	for _, s := range raw {
		var o Order
		if json.Unmarshal([]byte(s), &o) != nil || o.ID == 0 || o.ItemID == "" {
			continue
		}
		if o.LocationID == "" {
			o.LocationID = location
		}
		if !ValidLocation(o.LocationID) {
			continue
		}
		out = append(out, o)
	}
	return out
}

// Server returns the AODP server id and ingest URL of a game server IP; 0
// when the IP is not one of the Albion realms.
func Server(ip string) (int, string) {
	switch {
	case strings.HasPrefix(ip, "5.188.125."):
		return 1, "https://pow.west.albion-online-data.com"
	case strings.HasPrefix(ip, "5.45.187."):
		return 2, "https://pow.east.albion-online-data.com"
	case strings.HasPrefix(ip, "193.169.238."):
		return 3, "https://pow.europe.albion-online-data.com"
	}
	return 0, ""
}

// Region returns the GMKeep name of the realm of a game server IP (the
// X-Albion-Server header, GMKeep ADR 0262): americas, asia or europe; "" when
// the IP is not one of the Albion realms.
func Region(ip string) string {
	switch id, _ := Server(ip); id {
	case 1:
		return "americas"
	case 2:
		return "asia"
	case 3:
		return "europe"
	}
	return ""
}

// Pow is the challenge of the ingest server.
type Pow struct {
	Key    string `json:"key"`
	Wanted string `json:"wanted"`
}

// Solve finds a random hex whose sha256("aod^"+hex+"^"+key), as the bits of
// its hex text, starts with Wanted. Stops when ctx ends.
func Solve(ctx context.Context, p Pow) (string, error) {
	if len(p.Wanted) > 512 || strings.Trim(p.Wanted, "01") != "" {
		return "", errors.New("aodp: bad challenge")
	}
	var hexBuf [64]byte
	for i := 0; ; i++ {
		if i%4096 == 0 && ctx.Err() != nil {
			return "", ctx.Err()
		}
		var b [16]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		sol := hex.EncodeToString(b[:])
		sum := sha256.Sum256([]byte("aod^" + sol + "^" + p.Key))
		hex.Encode(hexBuf[:], sum[:])
		if bitsPrefix(hexBuf[:], p.Wanted) {
			return sol, nil
		}
	}
}

func bitsPrefix(text []byte, wanted string) bool {
	for i := 0; i < len(wanted); i++ {
		bit := (text[i/8] >> (7 - uint(i%8))) & 1
		if (bit == 1) != (wanted[i] == '1') {
			return false
		}
	}
	return true
}

// Uploader posts to the AODP ingest.
type Uploader struct {
	HTTP      *http.Client
	UserAgent string
}

// New returns an uploader that identifies itself as gmkeep-client/<version>.
func New(version string) *Uploader {
	return &Uploader{HTTP: &http.Client{Timeout: 30 * time.Second}, UserAgent: "gmkeep-client/" + version}
}

// SendOrders uploads the orders to the server of serverID at base.
func (u *Uploader) SendOrders(ctx context.Context, base string, serverID int, orders []Order) error {
	if len(orders) == 0 {
		return nil
	}
	body, err := json.Marshal(struct {
		Orders []Order `json:"Orders"`
	}{orders})
	if err != nil {
		return err
	}
	var p Pow
	if err := u.get(ctx, base+"/pow", &p); err != nil {
		return err
	}
	sol, err := Solve(ctx, p)
	if err != nil {
		return err
	}
	var id [16]byte
	_, _ = rand.Read(id[:])
	form := url.Values{
		"key":        {p.Key},
		"solution":   {sol},
		"serverid":   {strconv.Itoa(serverID)},
		"natsmsg":    {string(body)},
		"identifier": {hex.EncodeToString(id[:])},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/pow/"+TopicOffers, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", u.UserAgent)
	res, err := u.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("aodp: ingest answered %d", res.StatusCode)
	}
	return nil
}

func (u *Uploader) get(ctx context.Context, url string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", u.UserAgent)
	res, err := u.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("aodp: pow answered %d", res.StatusCode)
	}
	return json.NewDecoder(res.Body).Decode(out)
}
