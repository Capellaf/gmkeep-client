package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// DefaultBaseURL is the GMKeep app the client talks to unless a flag says otherwise.
const DefaultBaseURL = "https://app.gmkeep.com"

// VersionHeader carries the client version on every request.
const VersionHeader = "X-GMKeep-Client-Version"

// Stable error codes returned by the API.
const (
	CodeInvalidToken       = "invalid_token"
	CodeInvalidCode        = "invalid_code"
	CodeSessionClosed      = "session_closed"
	CodeInvalidBody        = "invalid_body"
	CodeModeMismatch       = "mode_mismatch"
	CodeSessionNotFound    = "session_not_found"
	CodeSessionOtherDevice = "session_other_device"
	CodeTooLarge           = "too_large"
	// CodeWrongServer: the reading came from another Albion server than the
	// guild's or the player's (GMKeep ADR 0262 §3); sending it again never helps.
	CodeWrongServer = "wrong_server"
)

// ServerHeader carries the Albion server the game is connected to.
const ServerHeader = "X-Albion-Server"

var albionServer atomic.Value // string: the realm of the last game packet

// SetAlbionServer remembers the Albion server of the game (americas, asia or
// europe), sent on every call to GMKeep; "" is ignored.
func SetAlbionServer(server string) {
	if server != "" && server != AlbionServer() {
		albionServer.Store(server)
	}
}

// AlbionServer is the last server seen by the capture; "" before any packet.
func AlbionServer() string {
	s, _ := albionServer.Load().(string)
	return s
}

// refusedCodes are answers to an import that sending the same batch again
// will never change: the server refused this reading for good.
var refusedCodes = map[string]bool{
	CodeInvalidBody:        true,
	CodeModeMismatch:       true,
	CodeSessionClosed:      true,
	CodeSessionNotFound:    true,
	CodeSessionOtherDevice: true,
	CodeWrongServer:        true,
}

// Error is a non-2xx answer from the API.
type Error struct {
	Status  int
	Code    string
	Message string
}

func (e *Error) Error() string {
	if e.Code != "" {
		return fmt.Sprintf("gmkeep api: %d %s: %s", e.Status, e.Code, e.Message)
	}
	return fmt.Sprintf("gmkeep api: %d", e.Status)
}

// Retryable reports whether sending the same request later may succeed.
func (e *Error) Retryable() bool {
	return e.Status >= 500 || e.Status == http.StatusTooManyRequests || e.Status == http.StatusRequestTimeout
}

// UpgradeError means this client version is below the minimum (HTTP 426).
type UpgradeError struct {
	DownloadURL string
}

func (e *UpgradeError) Error() string {
	return "gmkeep api: client update required: " + e.DownloadURL
}

// IsRetryable reports whether err is worth retrying: network failures and
// retryable API errors are; invalid tokens, closed sessions and 426 are not.
func IsRetryable(err error) bool {
	if err == nil {
		return false
	}
	var up *UpgradeError
	if errors.As(err, &up) || errors.Is(err, ErrInsecureURL) {
		return false
	}
	var apiErr *Error
	if errors.As(err, &apiErr) {
		return apiErr.Retryable()
	}
	return !errors.Is(err, context.Canceled)
}

// IsRefused reports whether the server refused a reading for good (a 4xx with
// one of the refusal codes): the client stops resending it.
func IsRefused(err error) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Status >= 400 && apiErr.Status < 500 && refusedCodes[apiErr.Code]
}

// HasCode reports whether err is an API error with the given code.
func HasCode(err error, code string) bool {
	var apiErr *Error
	return errors.As(err, &apiErr) && apiErr.Code == code
}

// Client calls the GMKeep client API.
type Client struct {
	BaseURL       string
	Token         string
	ClientVersion string
	// Lang, when set, goes as Accept-Language (the notes of /version).
	Lang string
	HTTP *http.Client
}

// NewClient returns a client for baseURL (DefaultBaseURL when empty).
func NewClient(baseURL, token, version string) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	return &Client{
		BaseURL:       strings.TrimRight(baseURL, "/"),
		Token:         token,
		ClientVersion: version,
		HTTP:          &http.Client{Timeout: 60 * time.Second},
	}
}

// PairResponse is the answer to Pair.
type PairResponse struct {
	Token    string `json:"token"`
	DeviceID string `json:"device_id,omitempty"`
}

// Pair trades the 6-digit code shown in the app for a device token.
func (c *Client) Pair(ctx context.Context, code, deviceName string) (*PairResponse, error) {
	var out PairResponse
	body := map[string]string{"code": code, "name": deviceName}
	if err := c.do(ctx, http.MethodPost, "/pair", body, nil, &out); err != nil {
		return nil, err
	}
	if out.Token == "" {
		return nil, errors.New("gmkeep api: pair returned no token")
	}
	return &out, nil
}

// HeartbeatResponse is the answer to Heartbeat. Stop is true when the user
// stopped the reading in the app; Cancel too when they cancelled it, and the
// client then drops what it read instead of sending it. From app 0.18.0 on
// (ADR 0122) NextIn says in how many seconds to beat again (0 = an older app)
// and Live whether this reading may send what it saw (the guild's 10 live
// slots).
type HeartbeatResponse struct {
	Stop   bool `json:"stop"`
	Cancel bool `json:"cancel,omitempty"`
	NextIn int  `json:"next_in,omitempty"`
	Live   bool `json:"live,omitempty"`
}

// LiveDelta is what a live reading saw since its last acknowledged send
// (ADR 0122 §1): the new loots and deaths and the meter as it is now (a
// snapshot, so sending it again never adds up). Seq grows with every send; the
// app keeps each seq once. Chests never go in a delta.
type LiveDelta struct {
	Seq    int         `json:"seq"`
	Meter  *Meter      `json:"meter,omitempty"`
	Loot   []LootEvent `json:"loot"`
	Deaths []Death     `json:"deaths"`
}

// Counters say how much a ZvZ reading has seen so far; the app shows them
// while the data stays on the PC.
type Counters struct {
	LootSeen     int `json:"loot_seen"`
	DeathsSeen   int `json:"deaths_seen"`
	MeterPlayers int `json:"meter_players"`
}

// Heartbeat tells the app the session is still reading. counters is nil when
// the session has nothing to count; delta is nil when there is nothing new to
// send or the app did not ask for it.
func (c *Client) Heartbeat(ctx context.Context, sessionID string, counters *Counters, delta *LiveDelta) (*HeartbeatResponse, error) {
	var out HeartbeatResponse
	body := struct {
		Counters *Counters  `json:"counters,omitempty"`
		Delta    *LiveDelta `json:"delta,omitempty"`
	}{counters, delta}
	if err := c.do(ctx, http.MethodPost, sessionPath(sessionID, "heartbeat"), body, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Stop tells the app the reading ended; the import follows.
func (c *Client) Stop(ctx context.Context, sessionID string) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "stop"), struct{}{}, nil, nil)
}

// PhaseChestLive is the phase of a chests session started by the app after a
// ZvZ reading: the guild chest goes to the app as soon as it is seen.
const PhaseChestLive = "chest_live"

// Next is a session the client should start right after an import.
type Next struct {
	SessionID string `json:"session_id"`
	Phase     string `json:"phase"`
}

// ImportResponse is the answer to Import.
type ImportResponse struct {
	Status string `json:"status"`
	Next   *Next  `json:"next,omitempty"`
}

// Import sends the sealed batch, gzip-compressed. The server ignores a batch
// whose import_hash it already has, so resending is safe.
func (c *Client) Import(ctx context.Context, b *Batch) (*ImportResponse, error) {
	if b.ImportHash == "" {
		return nil, errors.New("gmkeep api: batch not sealed")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return nil, err
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	var out ImportResponse
	if err := c.do(ctx, http.MethodPost, sessionPath(b.SessionID, "import"), gz.Bytes(), map[string]string{"Content-Encoding": "gzip"}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ReprocessResponse answers Reprocess: duplicate when this version already sent it.
type ReprocessResponse struct {
	SessionID string `json:"session_id"`
	Duplicate bool   `json:"duplicate"`
	Players   int    `json:"players"`
}

// Reprocess sends the meter of an imported session again, rebuilt from the raw
// capture by this client version (ADR 0148 §8). The app keeps the larger
// number per player, once per session and version.
func (c *Client) Reprocess(ctx context.Context, sessionID string, m *Meter) (*ReprocessResponse, error) {
	body := struct {
		SessionID     string `json:"session_id"`
		ClientVersion string `json:"client_version"`
		Meter         *Meter `json:"meter"`
	}{SessionID: sessionID, ClientVersion: c.ClientVersion, Meter: m}
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(raw); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	var out ReprocessResponse
	if err := c.do(ctx, http.MethodPost, sessionPath(sessionID, "reprocess"), gz.Bytes(), map[string]string{"Content-Encoding": "gzip"}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Vault is the header of a guild chest: where it is and its tabs.
type Vault struct {
	Location string     `json:"location"`
	Tabs     []VaultTab `json:"tabs"`
}

// VaultTab is one tab of a guild chest header.
type VaultTab struct {
	GameTabID string `json:"game_tab_id"`
	Name      string `json:"name"`
}

// LiveVault sends a guild chest header seen in the chest_live phase.
func (c *Client) LiveVault(ctx context.Context, sessionID string, v Vault) error {
	body := struct {
		Kind string `json:"kind"`
		Vault
	}{"vault", v}
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "live"), body, nil, nil)
}

// LiveTab sends a guild tab opened in the chest_live phase, in the same shape
// as a tab of the import.
func (c *Client) LiveTab(ctx context.Context, sessionID string, s ChestSnapshot) error {
	body := struct {
		Kind string `json:"kind"`
		ChestSnapshot
	}{"tab", s}
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "live"), body, nil, nil)
}

// Roster is who of the guild is online in the game, as the guild watch sees it
// (ADR 0135 do GMKeep): Complete once the whole list of the game login was seen.
type Roster struct {
	Complete bool     `json:"complete"`
	Online   []string `json:"online"`
}

// SendRoster sends the guild watch's online list.
func (c *Client) SendRoster(ctx context.Context, r Roster) error {
	if r.Online == nil {
		r.Online = []string{}
	}
	return c.do(ctx, http.MethodPost, "/roster", r, nil, nil)
}

// AccountBoard is the Destiny Board as the game sends it (evFullAchievementInfo):
// node indices in achievements.xml order; Completed are at level 100.
type AccountBoard struct {
	Completed  []int     `json:"completed"`
	InProgress []int     `json:"in_progress"`
	Levels     []int     `json:"levels"`
	ReadAt     time.Time `json:"read_at"`
}

// AccountBank is one bank of "Visão geral de bens" (opAssetOverview).
type AccountBank struct {
	Name    string `json:"name"`
	Cluster string `json:"cluster"`
	Items   int    `json:"items"`
	Value   int64  `json:"value"`
}

// AccountAssets are the banks of the player's account.
type AccountAssets struct {
	Banks  []AccountBank `json:"banks"`
	ReadAt time.Time     `json:"read_at"`
}

// Account is what the watch read from the player's own account (GMKeep ADR 0235 §2).
type Account struct {
	Board  *AccountBoard  `json:"board,omitempty"`
	Assets *AccountAssets `json:"assets,omitempty"`
}

// SendAccount sends the player's Destiny Board and banks.
func (c *Client) SendAccount(ctx context.Context, a Account) error {
	return c.do(ctx, http.MethodPost, "/account", a, nil, nil)
}

// Season is the guild season window (op 447 + op 152, GMKeep ADR 0235 §5).
type Season struct {
	Season   int            `json:"season"`
	Points   int            `json:"points"`
	Rank     *int           `json:"rank"`
	BySource map[string]int `json:"bySource"`
	ReadAt   time.Time      `json:"readAt"`
}

// SendSeason sends the guild season read.
func (c *Client) SendSeason(ctx context.Context, s Season) error {
	return c.do(ctx, http.MethodPost, "/season", s, nil, nil)
}

// VersionInfo is the answer to Version.
type VersionInfo struct {
	MinVersion    string `json:"min_version"`
	LatestVersion string `json:"latest_version"`
	DownloadURL   string `json:"download_url"`
	// Notes are up to 5 lines of the latest version's notes, in the
	// Accept-Language; NotesURL opens them all on the site (GMKeep ADR 0225 §5).
	// Both are empty on a GMKeep before v0.43.0.
	Notes    []string `json:"notes"`
	NotesURL string   `json:"notes_url"`
	// Features turned on by the app (GMKeep ADR 0235 §4).
	Features struct {
		AODPUpload bool `json:"aodp_upload"`
	} `json:"features"`
}

// Version returns the minimum and latest client versions.
func (c *Client) Version(ctx context.Context) (*VersionInfo, error) {
	var out VersionInfo
	if err := c.do(ctx, http.MethodGet, "/version", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func sessionPath(id, action string) string {
	return "/sessions/" + url.PathEscape(id) + "/" + action
}

// ErrInsecureURL means the GMKeep address is not https: the device token would
// travel in the clear.
var ErrInsecureURL = errors.New("the GMKeep address must use https")

// secureURL accepts https anywhere and http only on this same PC (development).
func secureURL(u *url.URL) error {
	if u.Scheme == "https" {
		return nil
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); u.Scheme == "http" && (host == "localhost" || ip != nil && ip.IsLoopback()) {
		return nil
	}
	return fmt.Errorf("%w: %s://%s", ErrInsecureURL, u.Scheme, u.Host)
}

// do sends one request. body is JSON-encoded unless it is already []byte.
func (c *Client) do(ctx context.Context, method, path string, body any, headers map[string]string, out any) error {
	var rd io.Reader
	if body != nil {
		if raw, ok := body.([]byte); ok {
			rd = bytes.NewReader(raw)
		} else {
			raw, err := json.Marshal(body)
			if err != nil {
				return err
			}
			rd = bytes.NewReader(raw)
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+"/api/client/v1"+path, rd)
	if err != nil {
		return err
	}
	if err := secureURL(req.URL); err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(VersionHeader, c.ClientVersion)
	req.Header.Set("User-Agent", "gmkeep-client/"+c.ClientVersion)
	if c.Lang != "" {
		req.Header.Set("Accept-Language", c.Lang)
	}
	if s := AlbionServer(); s != "" {
		req.Header.Set(ServerHeader, s)
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	// Go keeps the token on a redirect to the same host, even from https to http.
	guarded := *httpClient
	guarded.CheckRedirect = func(next *http.Request, via []*http.Request) error {
		if err := secureURL(next.URL); err != nil {
			return err
		}
		if httpClient.CheckRedirect != nil {
			return httpClient.CheckRedirect(next, via)
		}
		if len(via) >= 10 {
			return errors.New("stopped after 10 redirects")
		}
		return nil
	}
	res, err := guarded.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return err
	}
	if res.StatusCode == http.StatusUpgradeRequired {
		var up struct {
			DownloadURL string `json:"download_url"`
		}
		_ = json.Unmarshal(data, &up)
		return &UpgradeError{DownloadURL: up.DownloadURL}
	}
	if res.StatusCode < 200 || res.StatusCode > 299 {
		e := &Error{Status: res.StatusCode}
		var payload struct {
			Error   string `json:"error"`
			Message string `json:"message"`
		}
		if json.Unmarshal(data, &payload) == nil {
			e.Code, e.Message = payload.Error, payload.Message
		}
		return e
	}
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("gmkeep api: decode %s: %w", path, err)
		}
	}
	return nil
}
