package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// DefaultBaseURL is the GMKeep app the client talks to unless a flag says otherwise.
const DefaultBaseURL = "https://app.gmkeep.com"

// VersionHeader carries the client version on every request.
const VersionHeader = "X-GMKeep-Client-Version"

// Stable error codes returned by the API.
const (
	CodeInvalidToken  = "invalid_token"
	CodeInvalidCode   = "invalid_code"
	CodeSessionClosed = "session_closed"
)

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
	if errors.As(err, &up) {
		return false
	}
	var apiErr *Error
	if errors.As(err, &apiErr) {
		return apiErr.Retryable()
	}
	return !errors.Is(err, context.Canceled)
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
	HTTP          *http.Client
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
	body := map[string]string{"code": code, "device_name": deviceName}
	if err := c.do(ctx, http.MethodPost, "/pair", body, nil, &out); err != nil {
		return nil, err
	}
	if out.Token == "" {
		return nil, errors.New("gmkeep api: pair returned no token")
	}
	return &out, nil
}

// HeartbeatResponse is the answer to Heartbeat. Stop is true when the user
// stopped the reading in the app.
type HeartbeatResponse struct {
	Stop bool `json:"stop"`
}

// Heartbeat tells the app the session is still reading.
func (c *Client) Heartbeat(ctx context.Context, sessionID string) (*HeartbeatResponse, error) {
	var out HeartbeatResponse
	if err := c.do(ctx, http.MethodPost, sessionPath(sessionID, "heartbeat"), struct{}{}, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Stop tells the app the reading ended; the import follows.
func (c *Client) Stop(ctx context.Context, sessionID string) error {
	return c.do(ctx, http.MethodPost, sessionPath(sessionID, "stop"), struct{}{}, nil, nil)
}

// Import sends the sealed batch, gzip-compressed. The server ignores a batch
// whose import_hash it already has, so resending is safe.
func (c *Client) Import(ctx context.Context, b *Batch) error {
	if b.ImportHash == "" {
		return errors.New("gmkeep api: batch not sealed")
	}
	raw, err := json.Marshal(b)
	if err != nil {
		return err
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(raw); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, sessionPath(b.SessionID, "import"), gz.Bytes(), map[string]string{"Content-Encoding": "gzip"}, nil)
}

// VersionInfo is the answer to Version.
type VersionInfo struct {
	MinVersion    string `json:"min_version"`
	LatestVersion string `json:"latest_version"`
	DownloadURL   string `json:"download_url"`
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
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set(VersionHeader, c.ClientVersion)
	req.Header.Set("User-Agent", "gmkeep-client/"+c.ClientVersion)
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
	res, err := httpClient.Do(req)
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
