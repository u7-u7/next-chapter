package careerparser

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
)

const maxPrivateResponse = 4 << 20

// v2 preserves conservative native partial-evidence limitations.
const privateProtocolVersion = "career-private-docreader/v2"

// LocalOCRVersion binds a run to the separately enabled, offline PDF reader.
const LocalOCRVersion = "career-private-docreader/v3"

var ErrInvalidConfig = errors.New("private native parser configuration is invalid")

type privateHTTPReader struct {
	address, token string
	version        string
	client         *http.Client
}

// NewFromEnv enables only the explicitly configured private service. It never
// inherits tenant parser overrides, cloud credentials, HTTP proxies or the
// general DOCREADER_ADDR. HTTPS uses normal certificate/hostname verification.
func NewFromEnv() (*Parser, error) {
	address := os.Getenv("CAREER_PRIVATE_DOCREADER_ADDR")
	transport := os.Getenv("CAREER_PRIVATE_DOCREADER_TRANSPORT")
	token := os.Getenv("CAREER_PRIVATE_DOCREADER_TOKEN")
	ocrMode := os.Getenv("CAREER_PRIVATE_DOCREADER_OCR")
	if ocrMode != "" && ocrMode != "false" && ocrMode != "true" {
		return nil, ErrInvalidConfig
	}
	if address == "" {
		if transport != "" || token != "" || ocrMode == "true" {
			return nil, ErrInvalidConfig
		}
		return New(nil), nil
	}
	if transport != "" && transport != "httpv1" {
		return nil, ErrInvalidConfig
	}
	version := privateProtocolVersion
	if ocrMode == "true" {
		version = LocalOCRVersion
	}
	return newPrivateHTTP(address, token, version)
}

func newPrivateHTTP(address, token, version string) (*Parser, error) {
	u, err := url.Parse(address)
	if err != nil || u.User != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Opaque != "" || strings.ContainsFunc(address, unicode.IsControl) || len(token) < 32 || len(token) > 512 || strings.IndexFunc(token, func(r rune) bool { return r < 33 || r > 126 }) >= 0 {
		return nil, ErrInvalidConfig
	}
	switch u.Scheme {
	case "https":
	case "http":
		ip := net.ParseIP(u.Hostname())
		if ip == nil || !ip.IsLoopback() {
			return nil, ErrInvalidConfig
		}
	default:
		return nil, ErrInvalidConfig
	}
	transport := &http.Transport{Proxy: nil, DialContext: (&net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}).DialContext, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, ResponseHeaderTimeout: 28 * time.Second, MaxResponseHeaderBytes: 16 << 10, MaxIdleConnsPerHost: 2}
	client := &http.Client{Transport: transport, Timeout: 29 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return New(&privateHTTPReader{address: strings.TrimSuffix(address, "/"), token: token, version: version, client: client}), nil
}

// Configured is configuration state, not a successful network/engine probe.
func (p *Parser) Configured() bool { return p != nil && p.reader != nil }

// CheckReady probes the dedicated service with auth. No bytes are uploaded.
func (p *Parser) CheckReady(ctx context.Context) error {
	if !p.Configured() {
		return ErrUnavailable
	}
	r, ok := p.reader.(interface{ checkReady(context.Context) error })
	if !ok {
		return ErrUnavailable
	}
	return r.checkReady(ctx)
}

func (r *privateHTTPReader) request(ctx context.Context, method, path string, body io.Reader) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, method, r.address+path, body)
	if err != nil {
		return nil, ErrUnavailable
	}
	req.Header.Set("Authorization", "Bearer "+r.token)
	req.Header.Set("Cache-Control", "no-store")
	return req, nil
}
func (r *privateHTTPReader) checkReady(ctx context.Context) error {
	probe, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	req, _ := r.request(probe, http.MethodGet, "/health", nil)
	resp, err := r.client.Do(req)
	if err != nil {
		return ErrUnavailable
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return ErrUnavailable
	}
	var out struct {
		Service string `json:"service"`
		Ready   bool   `json:"ready"`
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 4097))
	if err != nil || len(data) > 4096 || json.Unmarshal(data, &out) != nil || out.Service != r.version || !out.Ready {
		return ErrUnavailable
	}
	return nil
}
func (r *privateHTTPReader) Read(ctx context.Context, in *types.ReadRequest) (*types.ReadResult, error) {
	if in == nil || in.URL != "" || len(in.ParserEngineOverrides) != 0 || in.ParserEngine != "builtin" {
		return nil, ErrInvalidFile
	}
	if err := Validate(in.FileContent, in.FileType); err != nil {
		return nil, err
	}
	var random [16]byte
	if _, err := rand.Read(random[:]); err != nil {
		return nil, ErrUnavailable
	}
	id := hex.EncodeToString(random[:])
	req, _ := r.request(ctx, http.MethodPost, "/parse/"+id, bytes.NewReader(in.FileContent))
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("X-Career-File-Type", in.FileType)
	resp, err := r.client.Do(req)
	if err != nil {
		// Cancellation acknowledgement is best-effort. The private service also
		// has a hard worker deadline; a cancelled client alone is not purge proof.
		if ctx.Err() != nil {
			r.cancel(id)
			return nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			r.cancel(id)
			return nil, context.DeadlineExceeded
		}
		return nil, ErrUnavailable
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPrivateResponse+1))
	if err != nil {
		if ctx.Err() != nil {
			r.cancel(id)
			return nil, ctx.Err()
		}
		if errors.Is(err, context.DeadlineExceeded) {
			r.cancel(id)
			return nil, context.DeadlineExceeded
		}
		return nil, ErrUnavailable
	}
	if len(data) > maxPrivateResponse {
		return nil, ErrResourceLimit
	}
	if resp.StatusCode != http.StatusOK {
		var failure struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(data, &failure)
		switch failure.Code {
		case "invalid_file":
			return nil, ErrInvalidFile
		case "resource_limit":
			return nil, ErrResourceLimit
		case "needs_ocr":
			return nil, ErrNeedsOCR
		case "ocr_unreadable":
			return nil, ErrOCRUnreadable
		case "empty_document":
			return nil, ErrEmptyDocument
		case "timeout":
			return nil, context.DeadlineExceeded
		case "cancelled":
			return nil, context.Canceled
		case "unavailable", "busy":
			return nil, ErrUnavailable
		default:
			return nil, ErrParserFailure
		}
	}
	var out types.ReadResult
	if err = json.Unmarshal(data, &out); err != nil {
		return nil, ErrParserFailure
	}
	// Health can race a service restart/load-balanced old instance. A successful
	// parse must independently attest the exact protocol, never silently inherit
	// the local constructor's version for a legacy response.
	if out.Metadata["parser_version"] != r.version {
		return nil, ErrUnavailable
	}
	return &out, nil
}
func (r *privateHTTPReader) cancel(id string) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := r.request(ctx, http.MethodDelete, "/parse/"+id, nil)
	resp, err := r.client.Do(req)
	if err == nil {
		_ = resp.Body.Close()
	}
}

// Ready implements the extraction worker's readiness contract. It performs a
// bounded authenticated service probe; it never sends a document or model call.
func (p *Parser) Ready() error { return p.CheckReady(context.Background()) }
func (p *Parser) Version() string {
	if r, ok := p.reader.(*privateHTTPReader); ok {
		return r.version
	}
	return privateProtocolVersion
}
