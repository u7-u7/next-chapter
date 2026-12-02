package careerparser

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const syntheticServiceToken = "synthetic-test-service-key-not-a-real-secret"

func TestCareerPrivateFactoryConfig(t *testing.T) {
	for _, key := range []string{"CAREER_PRIVATE_DOCREADER_ADDR", "CAREER_PRIVATE_DOCREADER_TOKEN", "CAREER_PRIVATE_DOCREADER_TRANSPORT", "CAREER_PRIVATE_DOCREADER_OCR"} {
		t.Setenv(key, "")
	}
	p, e := NewFromEnv()
	if e != nil || p.Configured() || !errors.Is(p.Ready(), ErrUnavailable) {
		t.Fatal("default must be disabled")
	}
	for _, tc := range []struct{ address, token string }{
		{"http://localhost:9000", syntheticServiceToken}, {"http://example.invalid", syntheticServiceToken}, {"http://127.0.0.1/path", syntheticServiceToken}, {"https://user:pass@example.invalid", syntheticServiceToken}, {"https://example.invalid?token=x", syntheticServiceToken}, {"https://example.invalid#fragment", syntheticServiceToken}, {"file:///private", syntheticServiceToken}, {"http://127.0.0.1", "short"}, {"http://127.0.0.1", syntheticServiceToken + "字"}, {"http://127.0.0.1", syntheticServiceToken + "\r\n"},
	} {
		if _, e = newPrivateHTTP(tc.address, tc.token, privateProtocolVersion); !errors.Is(e, ErrInvalidConfig) {
			t.Fatalf("accepted invalid config %q", tc.address)
		}
	}
	if _, e = newPrivateHTTP("https://example.invalid", syntheticServiceToken, privateProtocolVersion); e != nil {
		t.Fatal(e)
	}
	if _, e = newPrivateHTTP("http://[::1]:50052", syntheticServiceToken, privateProtocolVersion); e != nil {
		t.Fatal(e)
	}
	t.Setenv("CAREER_PRIVATE_DOCREADER_TOKEN", syntheticServiceToken)
	if _, e = NewFromEnv(); !errors.Is(e, ErrInvalidConfig) {
		t.Fatal("partial config accepted")
	}
}

func TestCareerPrivateOCRRequiresMatchingServiceAndPageEvidence(t *testing.T) {
	meta := `"scanned_page_count":"1","ocr_page_count":"1","coverage":"text_with_local_ocr","page_count":"2"`
	for _, tc := range []struct {
		name, wireVersion, locator string
		want                       error
	}{
		{"matching", LocalOCRVersion, `"page":2,"partial":true`, nil},
		{"missing limitation", LocalOCRVersion, `"page":2`, ErrParserFailure},
		{"wrong page", LocalOCRVersion, `"page":3,"partial":true`, ErrParserFailure},
		{"downgrade after health", privateProtocolVersion, `"page":2,"partial":true`, ErrUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					fmt.Fprintf(w, `{"service":%q,"ready":true}`, LocalOCRVersion)
					return
				}
				fmt.Fprintf(w, `{"MarkdownContent":"练习","Metadata":{"parser_version":%q,%s},"SourceBlocks":[{"Start":0,"End":2,"Locator":{"type":"pdf",%s}}]}`, tc.wireVersion, meta, tc.locator)
			}))
			defer server.Close()
			t.Setenv("CAREER_PRIVATE_DOCREADER_ADDR", server.URL)
			t.Setenv("CAREER_PRIVATE_DOCREADER_TOKEN", syntheticServiceToken)
			t.Setenv("CAREER_PRIVATE_DOCREADER_TRANSPORT", "httpv1")
			t.Setenv("CAREER_PRIVATE_DOCREADER_OCR", "true")
			p, err := NewFromEnv()
			if err != nil || p.Version() != LocalOCRVersion || p.Ready() != nil {
				t.Fatal("explicit OCR version is not ready")
			}
			out, err := p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf")
			if !errors.Is(err, tc.want) {
				t.Fatalf("got %v, want %v", err, tc.want)
			}
			if tc.want == nil && (out.Metadata["coverage"] != LocalOCRCoverage || !out.SourceBlocks[0].Locator.Partial) {
				t.Fatal("accepted OCR response lost its provenance")
			}
		})
	}
}

func TestCareerPrivateTransportAuthProtocolAndRedirect(t *testing.T) {
	var received atomic.Int32
	destination := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { received.Add(1) }))
	defer destination.Close()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+syntheticServiceToken {
			t.Error("missing service auth")
		}
		if r.URL.Path == "/health" {
			io.WriteString(w, `{"service":"wrong-version","ready":true}`)
			return
		}
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer server.Close()
	p, e := newPrivateHTTP(server.URL, syntheticServiceToken, privateProtocolVersion)
	if e != nil {
		t.Fatal(e)
	}
	if !errors.Is(p.Ready(), ErrUnavailable) {
		t.Fatal("wrong protocol health accepted")
	}
	_, e = p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf")
	if e == nil || received.Load() != 0 {
		t.Fatal("redirect leaked source or auth")
	}
}

func TestCareerPrivateTransportResponseBoundAndSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		body   string
		status int
		want   error
	}{
		{strings.Repeat("x", maxPrivateResponse+1), 200, ErrResourceLimit},
		{`{"code":"needs_ocr","detail":"SECRET MUST NOT ESCAPE"}`, 422, ErrNeedsOCR},
		{`{"code":"unknown","detail":"SECRET MUST NOT ESCAPE"}`, 500, ErrParserFailure},
		{`{"code":"unavailable"}`, 401, ErrUnavailable},
		{`{"code":"timeout"}`, 504, context.DeadlineExceeded},
	} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.status); io.WriteString(w, tc.body) }))
		p, e := newPrivateHTTP(server.URL, syntheticServiceToken, privateProtocolVersion)
		if e != nil {
			t.Fatal(e)
		}
		_, e = p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf")
		server.Close()
		if !errors.Is(e, tc.want) || strings.Contains(e.Error(), "SECRET") {
			t.Fatalf("unsafe/error mapping: %v", e)
		}
	}
}

func TestCareerPrivateTransportCancellationSendsAuthenticatedFence(t *testing.T) {
	started := make(chan string, 1)
	cancelled := make(chan string, 1)
	release := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+syntheticServiceToken {
			t.Error("missing cancel authentication")
		}
		switch r.Method {
		case http.MethodPost:
			io.Copy(io.Discard, r.Body)
			started <- r.URL.Path
			select {
			case <-r.Context().Done():
			case <-release:
			}
		case http.MethodDelete:
			cancelled <- r.URL.Path
			close(release)
			io.WriteString(w, `{"code":"cancelled"}`)
		}
	}))
	defer server.Close()
	p, _ := newPrivateHTTP(server.URL, syntheticServiceToken, privateProtocolVersion)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, e := p.Parse(ctx, []byte("%PDF-1.4"), "pdf"); done <- e }()
	var id string
	select {
	case id = <-started:
	case <-time.After(time.Second):
		t.Fatal("request not started")
	}
	cancel()
	select {
	case got := <-cancelled:
		if got != id {
			t.Fatal("cancel did not target same opaque ID")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancel request missing")
	}
	if e := <-done; !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
}

func TestCareerPrivateTransportRejectsLegacyVersionAndResponseDowngrade(t *testing.T) {
	for _, version := range []string{"career-private-docreader/v1", "unknown", ""} {
		t.Run("health "+version, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprintf(w, `{"service":%q,"ready":true}`, version) }))
			defer server.Close()
			p, e := newPrivateHTTP(server.URL, syntheticServiceToken, privateProtocolVersion)
			if e != nil {
				t.Fatal(e)
			}
			if !errors.Is(p.Ready(), ErrUnavailable) {
				t.Fatal("legacy health was accepted as partial-preserving")
			}
		})
		t.Run("response "+version, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/health" {
					fmt.Fprintf(w, `{"service":%q,"ready":true}`, privateProtocolVersion)
					return
				}
				fmt.Fprintf(w, `{"MarkdownContent":"SYNTHETIC","Metadata":{"parser_version":%q}}`, version)
			}))
			defer server.Close()
			p, e := newPrivateHTTP(server.URL, syntheticServiceToken, privateProtocolVersion)
			if e != nil {
				t.Fatal(e)
			}
			if e = p.Ready(); e != nil {
				t.Fatal(e)
			}
			if p.Version() != privateProtocolVersion {
				t.Fatal("constructor version is not pinned")
			}
			if _, e = p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf"); !errors.Is(e, ErrUnavailable) {
				t.Fatal("post-health version downgrade accepted")
			}
		})
	}
}
