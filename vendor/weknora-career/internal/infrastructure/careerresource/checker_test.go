package careerresource

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/utils"
	"github.com/stretchr/testify/require"
)

func networkPolicy(t *testing.T, only, whitelist string) {
	t.Helper()
	t.Setenv("SSRF_DNS_WHITELIST_ONLY", only)
	t.Setenv("SSRF_WHITELIST", whitelist)
	t.Setenv("SSRF_WHITELIST_EXTRA", "")
	utils.ResetSSRFWhitelistForTest()
	t.Cleanup(utils.ResetSSRFWhitelistForTest)
}
func tlsChecker(t *testing.T, handler http.HandlerFunc) (*checker, *atomic.Int32, *atomic.Int32) {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	dns, dials := &atomic.Int32{}, &atomic.Int32{}
	c := &checker{roots: roots, resolve: func(ctx context.Context, host string) ([]net.IP, error) {
		dns.Add(1)
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}, dial: func(ctx context.Context, network, address string) (net.Conn, error) {
		dials.Add(1)
		if address != "93.184.216.34:443" {
			t.Errorf("unchecked dial target: %s", address)
		}
		return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
	}}
	return c, dns, dials
}
func TestResourceCheckerStrictURLsDNSAndWhitelistCannotWaivePrivateIP(t *testing.T) {
	networkPolicy(t, "false", "metadata.invalid,127.0.0.1")
	var dns, dials atomic.Int32
	c := &checker{resolve: func(ctx context.Context, host string) ([]net.IP, error) {
		dns.Add(1)
		return []net.IP{net.ParseIP("93.184.216.34"), net.ParseIP("127.0.0.1")}, nil
	}, dial: func(context.Context, string, string) (net.Conn, error) {
		dials.Add(1)
		return nil, errors.New("must not dial")
	}}
	for _, address := range []string{"http://public.example/path", "https://127.0.0.1/path", "https://169.254.169.254/latest", "https://[::1]/", "https://example.com:8443/", "https://user:secret@example.com/", "https://example.com/?access_token=secret", "https://mixed.invalid/path", "https://metadata.invalid/"} {
		p := c.Check(context.Background(), address)
		require.Equal(t, "blocked", p.Status)
		require.Equal(t, "none", p.Method)
		require.Zero(t, p.HTTPStatus)
		require.Zero(t, p.RedirectCount)
		require.Empty(t, p.FinalOrigin)
	}
	require.Zero(t, dials.Load())
	require.EqualValues(t, 2, dns.Load(), "only names that survive URL shape may be resolved")
	networkPolicy(t, "true", "allowed.example")
	before := dns.Load()
	p := c.Check(context.Background(), "https://outside.example/path")
	require.Equal(t, "blocked", p.Status)
	p = c.Check(context.Background(), "https://93.184.216.34/path")
	require.Equal(t, "blocked", p.Status)
	require.Equal(t, before, dns.Load(), "whitelist-only URL rejection precedes DNS")
}
func TestResourceCheckerPinnedTLSHeadAndSafeHeadersWithoutProxyOrCookies(t *testing.T) {
	networkPolicy(t, "false", "")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	var requests atomic.Int32
	c, dns, dials := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		require.Equal(t, "HEAD", r.Method)
		require.Equal(t, "example.com", r.Host)
		require.Equal(t, "/start?lang=zh", r.URL.RequestURI())
		require.Equal(t, "WeKnora-Career-ResourceCheck/1.0", r.Header.Get("User-Agent"))
		for _, header := range []string{"Cookie", "Referer", "Authorization", "Proxy-Authorization", "Accept-Encoding"} {
			require.Empty(t, r.Header.Get(header))
		}
		w.Header().Set("Set-Cookie", "SYNTHETIC_PRIVATE_COOKIE=canary")
		w.WriteHeader(204)
	})
	p := c.Check(context.Background(), "https://example.com/start?lang=zh#private-fragment")
	require.Equal(t, "reachable", p.Status)
	require.Equal(t, "HEAD", p.Method)
	require.Equal(t, 204, p.HTTPStatus)
	require.Equal(t, "https://example.com", p.FinalOrigin)
	require.Zero(t, p.RedirectCount)
	require.EqualValues(t, 1, dns.Load())
	require.EqualValues(t, 1, dials.Load())
	require.EqualValues(t, 1, requests.Load())
	wire, e := json.Marshal(p)
	require.NoError(t, e)
	require.NotContains(t, string(wire), "SYNTHETIC_PRIVATE")
	require.NotContains(t, string(wire), "lang=zh")
	require.NotContains(t, string(wire), "private-fragment")
}
func TestResourceCheckerFallbackReusesPinAndClosesWithoutReadingBody(t *testing.T) {
	networkPolicy(t, "false", "")
	for _, headStatus := range []int{405, 501} {
		t.Run(http.StatusText(headStatus), func(t *testing.T) {
			var requests atomic.Int32
			closed := make(chan struct{}, 1)
			c, dns, dials := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				require.Empty(t, r.Header.Get("Cookie"))
				require.Empty(t, r.Header.Get("Referer"))
				require.Empty(t, r.Header.Get("Authorization"))
				if r.Method == "HEAD" {
					require.Empty(t, r.Header.Get("Range"))
					w.Header().Set("Set-Cookie", "SYNTHETIC_PRIVATE_COOKIE=canary")
					w.WriteHeader(headStatus)
					return
				}
				require.Equal(t, "GET", r.Method)
				require.Equal(t, "bytes=0-0", r.Header.Get("Range"))
				w.Header().Set("Content-Length", "1000000000")
				w.WriteHeader(206)
				w.(http.Flusher).Flush()
				// No body is supplied: reading even one body byte would block here.
				select {
				case <-r.Context().Done():
					closed <- struct{}{}
				case <-time.After(2 * time.Second):
					t.Error("GET fallback body was not immediately closed")
				}
			})
			c.resolve = func(context.Context, string) ([]net.IP, error) {
				if dns.Add(1) > 1 {
					return []net.IP{net.ParseIP("127.0.0.1")}, nil
				}
				return []net.IP{net.ParseIP("93.184.216.34")}, nil
			}
			started := time.Now()
			p := c.Check(context.Background(), "https://example.com/large")
			require.Equal(t, "reachable", p.Status)
			require.Equal(t, "GET", p.Method)
			require.Equal(t, 206, p.HTTPStatus)
			require.Less(t, time.Since(started), time.Second)
			require.EqualValues(t, 1, dns.Load(), "fallback never resolves a second, rebound answer")
			require.EqualValues(t, 2, dials.Load())
			require.EqualValues(t, 2, requests.Load())
			select {
			case <-closed:
			case <-time.After(time.Second):
				t.Fatal("fallback connection remained open")
			}
		})
	}
}
func TestResourceCheckerRedirectsRevalidateEveryHopAndBoundCount(t *testing.T) {
	networkPolicy(t, "false", "")
	for _, location := range []string{"https://127.0.0.1/internal", "http://example.com/downgrade", "https://user:secret@example.com/private", "https://example.com/?api_key=secret", "https://internal.example/private"} {
		t.Run(location, func(t *testing.T) {
			c, dns, dials := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) { w.Header().Set("Location", location); w.WriteHeader(302) })
			c.resolve = func(_ context.Context, host string) ([]net.IP, error) {
				dns.Add(1)
				if host == "internal.example" {
					return []net.IP{net.ParseIP("10.0.0.1")}, nil
				}
				return []net.IP{net.ParseIP("93.184.216.34")}, nil
			}
			p := c.Check(context.Background(), "https://example.com/start")
			require.Equal(t, "blocked", p.Status)
			require.Equal(t, "HEAD", p.Method)
			require.Equal(t, 302, p.HTTPStatus)
			require.Zero(t, p.RedirectCount)
			require.Equal(t, "https://example.com", p.FinalOrigin)
			require.EqualValues(t, 1, dials.Load())
		})
	}
	var requests atomic.Int32
	c, dns, dials := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		require.Empty(t, r.Header.Get("Cookie"))
		require.Empty(t, r.Header.Get("Referer"))
		w.Header().Set("Location", "/again")
		w.Header().Set("Set-Cookie", "SYNTHETIC_PRIVATE_COOKIE=canary")
		w.WriteHeader(302)
	})
	p := c.Check(context.Background(), "https://example.com/start")
	require.Equal(t, "redirect_limit", p.Status)
	require.Equal(t, 3, p.RedirectCount)
	require.Equal(t, 302, p.HTTPStatus)
	require.EqualValues(t, 4, requests.Load())
	require.EqualValues(t, 4, dns.Load())
	require.EqualValues(t, 4, dials.Load())
}
func TestResourceCheckerResponseClassificationHeadersAndTLS(t *testing.T) {
	networkPolicy(t, "false", "")
	for _, tc := range []struct {
		code   int
		status string
	}{{200, "reachable"}, {404, "not_found"}, {410, "not_found"}, {401, "access_restricted"}, {403, "access_restricted"}, {407, "access_restricted"}, {451, "access_restricted"}, {429, "rate_limited"}, {503, "server_error"}, {418, "http_error"}, {304, "http_error"}} {
		t.Run(http.StatusText(tc.code), func(t *testing.T) {
			c, _, dials := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.code) })
			p := c.Check(context.Background(), "https://example.com/status")
			require.Equal(t, tc.status, p.Status)
			require.Equal(t, tc.code, p.HTTPStatus)
			require.Equal(t, "HEAD", p.Method)
			require.EqualValues(t, 1, dials.Load(), "no HTTP retries or fallback except 405/501")
		})
	}
	malformed, _, _ := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(999) })
	malformedProbe := malformed.Check(context.Background(), "https://example.com/invalid-status")
	require.Equal(t, "network_error", malformedProbe.Status)
	require.Zero(t, malformedProbe.HTTPStatus)
	c, _, _ := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Large", strings.Repeat("x", maxHeaders+128))
		w.WriteHeader(200)
	})
	p := c.Check(context.Background(), "https://example.com/large-headers")
	require.Equal(t, "network_error", p.Status)
	require.Zero(t, p.HTTPStatus)
	c, _, _ = tlsChecker(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("certificate refusal must happen before HTTP request")
	})
	c.roots = nil
	p = c.Check(context.Background(), "https://example.com/untrusted")
	require.Equal(t, "tls_error", p.Status)
	require.Zero(t, p.HTTPStatus)
	c, _, _ = tlsChecker(t, func(w http.ResponseWriter, r *http.Request) {
		t.Error("hostname mismatch must happen before HTTP request")
	})
	p = c.Check(context.Background(), "https://wrong.example/mismatch")
	require.Equal(t, "tls_error", p.Status)
	require.Zero(t, p.HTTPStatus)
}
func TestResourceCheckerCancellationTimeoutAndSafeNetworkErrors(t *testing.T) {
	networkPolicy(t, "false", "")
	c := &checker{resolve: func(ctx context.Context, _ string) ([]net.IP, error) { <-ctx.Done(); return nil, ctx.Err() }}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	p := c.Check(ctx, "https://example.com/")
	require.Equal(t, "cancelled", p.Status)
	require.Equal(t, "none", p.Method)
	ctx, stop := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer stop()
	p = c.Check(ctx, "https://example.com/")
	require.Equal(t, "timeout", p.Status)
	require.Equal(t, "none", p.Method)
	c.resolve = func(context.Context, string) ([]net.IP, error) {
		return nil, errors.New("SYNTHETIC_PRIVATE DNS detail")
	}
	p = c.Check(context.Background(), "https://example.com/")
	require.Equal(t, "network_error", p.Status)
	require.Empty(t, p.FinalOrigin)
	c, dns, dials := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	ctx, stop = context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer stop()
	p = c.Check(ctx, "https://example.com/slow")
	require.Equal(t, "timeout", p.Status)
	require.Equal(t, "HEAD", p.Method)
	require.Zero(t, p.HTTPStatus)
	require.EqualValues(t, 1, dns.Load())
	require.EqualValues(t, 1, dials.Load())
}

func TestResourceCheckerOriginCanonicalizesHostAndDefaultPort(t *testing.T) {
	networkPolicy(t, "false", "")
	for _, address := range []string{"https://EXAMPLE.com:443/path", "https://example.com/path"} {
		c, _, _ := tlsChecker(t, func(w http.ResponseWriter, r *http.Request) {
			require.Equal(t, "example.com", r.Host)
			w.WriteHeader(204)
		})
		p := c.Check(context.Background(), address)
		require.Equal(t, "reachable", p.Status)
		require.Equal(t, "https://example.com", p.FinalOrigin)
	}
	c := &checker{resolve: func(_ context.Context, host string) ([]net.IP, error) {
		require.Equal(t, "xn--bcher-kva.example", host)
		return []net.IP{net.ParseIP("93.184.216.34")}, nil
	}}
	target, status := c.target(context.Background(), "https://BÜCHER.example:443/path")
	require.Empty(t, status)
	require.Equal(t, "https://xn--bcher-kva.example/path", target.url.String())
	target, status = c.target(context.Background(), "https://[2001:4860:4860:0:0:0:0:8888]:443/path")
	require.Empty(t, status)
	require.Equal(t, "https://[2001:4860:4860::8888]/path", target.url.String())
}
