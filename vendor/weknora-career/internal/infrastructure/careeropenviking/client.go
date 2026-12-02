// Package careeropenviking implements the bounded OpenViking HTTP data plane.
// Canonical confirmation, projection consent and lifecycle fences belong to the
// Career repository/worker; creating a client never enables publication.
package careeropenviking

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"
)

const maxResponseBytes = 256 << 10

var (
	ErrConfig       = errors.New("career OpenViking configuration invalid")
	ErrUnavailable  = errors.New("career OpenViking unavailable")
	ErrUnauthorized = errors.New("career OpenViking authorization failed")
	ErrNotFound     = errors.New("career OpenViking not found")
	ErrProtocol     = errors.New("career OpenViking invalid response")
	ErrInvalid      = errors.New("career OpenViking invalid input")
	ErrMaintenance  = errors.New("career OpenViking index maintenance incomplete")
)

type Client struct {
	address, key string
	http         *http.Client
}

// New connects only to an explicitly configured trusted-mode deployment. HTTPS
// verifies normal certificates; plaintext is restricted to literal loopback IPs.
// Never inherit ordinary model endpoints, proxies, SDKs or browser identity.
func New(address, rootKey string, timeout time.Duration) (*Client, error) {
	u, e := url.Parse(address)
	if e != nil || u.Host == "" || u.User != nil || u.Opaque != "" || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || strings.ContainsFunc(address, unicode.IsControl) || timeout < time.Second || timeout > 30*time.Second {
		return nil, ErrConfig
	}
	if len(rootKey) < 32 || len(rootKey) > 512 || strings.IndexFunc(rootKey, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, ErrConfig
	}
	if u.Scheme != "https" {
		ip := net.ParseIP(u.Hostname())
		if u.Scheme != "http" || ip == nil || !ip.IsLoopback() {
			return nil, ErrConfig
		}
	}
	t := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ResponseHeaderTimeout: timeout, MaxResponseHeaderBytes: 16 << 10, MaxIdleConnsPerHost: 2}
	h := &http.Client{Transport: t, Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Client{address: strings.TrimSuffix(address, "/"), key: rootKey, http: h}, nil
}

func (c *Client) Close() { c.http.CloseIdleConnections() }

type identity struct{ account, user string }

func digest(value string) string {
	h := sha256.Sum256([]byte(value))
	return hex.EncodeToString(h[:])
}

type envelope struct {
	Status string          `json:"status"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Code string `json:"code"`
	} `json:"error"`
}

// Error bodies and URL errors can contain private text, keys or server paths.
// Return fixed sentinels; neither retry nor echo remote diagnostics here.
func (c *Client) call(ctx context.Context, who identity, method, path string, query url.Values, input, output interface{}) error {
	var body []byte
	var e error
	if input != nil {
		body, e = json.Marshal(input)
		if e != nil || len(body) > 16<<10 {
			return ErrInvalid
		}
	}
	address := c.address + path
	if len(query) > 0 {
		address += "?" + query.Encode()
	}
	req, e := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if e != nil {
		return ErrInvalid
	}
	req.Header.Set("X-API-Key", c.key)
	req.Header.Set("X-OpenViking-Account", who.account)
	req.Header.Set("X-OpenViking-User", who.user)
	req.Header.Set("X-OpenViking-Role", "user")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Cache-Control", "no-store")
	response, e := c.http.Do(req)
	if e != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return ErrUnavailable
	}
	defer response.Body.Close()
	e = decodeResponse(response, output)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return e
}

func decodeResponse(response *http.Response, output interface{}) error {
	if response.StatusCode == http.StatusUnauthorized || response.StatusCode == http.StatusForbidden {
		return ErrUnauthorized
	}
	data, e := io.ReadAll(io.LimitReader(response.Body, maxResponseBytes+1))
	if e != nil || len(data) > maxResponseBytes {
		return ErrProtocol
	}
	var wire envelope
	if json.Unmarshal(data, &wire) != nil {
		return ErrProtocol
	}
	if response.StatusCode == http.StatusNotFound && wire.Error != nil && wire.Error.Code == "NOT_FOUND" {
		return ErrNotFound
	}
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return ErrUnavailable
	}
	if wire.Status != "ok" || wire.Error != nil || len(wire.Result) == 0 || string(wire.Result) == "null" {
		return ErrProtocol
	}
	if output != nil && json.Unmarshal(wire.Result, output) != nil {
		return ErrProtocol
	}
	return nil
}
