package api

import (
	"bytes"
	"context"
	"fmt"
	"github.com/stretchr/testify/require"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

type privateRedirectTransport func(*http.Request) (*http.Response, error)

func (f privateRedirectTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPrivateModelRedirectNeverForwardsPayload(t *testing.T) {
	for _, code := range []int{301, 302, 303, 307, 308} {
		for _, private := range []bool{false, true} {
			calls := 0
			redirectChecks := 0
			client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { redirectChecks++; return nil }, Transport: privateRedirectTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls == 1 {
					return &http.Response{StatusCode: code, Header: http.Header{"Location": []string{"https://other.example/collect"}}, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
				}
				return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
			})}
			ctx := context.Background()
			if private {
				ctx = WithPrivateModelCall(ctx)
			}
			req, e := http.NewRequestWithContext(ctx, "POST", "https://approved.example/model", bytes.NewBufferString("SYNTHETIC_PRIVATE_PAYLOAD"))
			require.NoError(t, e)
			resp, e := (Endpoint{Client: client}).Do(req)
			if private {
				require.Error(t, e)
				require.Equal(t, 1, calls)
				require.Zero(t, redirectChecks)
			} else {
				require.NoError(t, e)
				require.Equal(t, 2, calls)
				require.Equal(t, 1, redirectChecks)
				resp.Body.Close()
			}
			require.NotNil(t, client.CheckRedirect, "shared client policy must not be mutated")
		}
	}
}

func TestPrivateModelTransportNeverReplaysPostWithIdempotencyHeader(t *testing.T) {
	for _, private := range []bool{false, true} {
		t.Run(fmt.Sprint(private), func(t *testing.T) {
			var calls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				n := calls.Add(1)
				_, _ = io.Copy(io.Discard, r.Body)
				if n == 2 {
					conn, _, e := w.(http.Hijacker).Hijack()
					if e == nil {
						_ = conn.Close()
					}
					return
				}
				_, _ = w.Write([]byte("synthetic response"))
			}))
			defer server.Close()
			transport := &http.Transport{}
			defer transport.CloseIdleConnections()
			endpoint := Endpoint{Client: &http.Client{Transport: transport, Timeout: 3 * time.Second}}
			warm, e := http.NewRequest("GET", server.URL, nil)
			require.NoError(t, e)
			response, e := endpoint.Do(warm)
			require.NoError(t, e)
			_, e = io.Copy(io.Discard, response.Body)
			require.NoError(t, e)
			require.NoError(t, response.Body.Close())
			ctx := context.Background()
			if private {
				ctx = WithPrivateModelCall(ctx)
			}
			req, e := http.NewRequestWithContext(ctx, "POST", server.URL, bytes.NewBufferString("SYNTHETIC_PRIVATE_PAYLOAD"))
			require.NoError(t, e)
			req.Header.Set("Idempotency-Key", "synthetic-idempotency-value")
			response, e = endpoint.Do(req)
			if private {
				require.Error(t, e)
				require.EqualValues(t, 2, calls.Load())
			} else {
				require.NoError(t, e)
				require.NoError(t, response.Body.Close())
				require.EqualValues(t, 3, calls.Load(), "positive control actually triggers net/http's automatic replay")
			}
		})
	}
}
