// Package careerresource checks only bounded HTTP transport facts. It neither
// reads resource bodies nor establishes accuracy, safety or learning quality.
package careerresource

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"golang.org/x/net/idna"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/careerroadmap"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/Tencent/WeKnora/internal/utils"
)

const totalTimeout = 8 * time.Second
const maxRedirects = 3
const maxHeaders = 16 << 10

var errTLS = errors.New("resource TLS failed")

type checker struct {
	resolve func(context.Context, string) ([]net.IP, error)
	dial    func(context.Context, string, string) (net.Conn, error)
	roots   *x509.CertPool // Nil uses the normal system roots; private test injection only.
}

// New has no internal-network exception, proxy or configurable production dialer.
func New() interfaces.CareerRoadmapResourceChecker {
	resolver := net.DefaultResolver
	dialer := &net.Dialer{}
	return &checker{resolve: func(ctx context.Context, host string) ([]net.IP, error) {
		answers, e := resolver.LookupIPAddr(ctx, host)
		if e != nil {
			return nil, e
		}
		ips := make([]net.IP, 0, len(answers))
		for _, answer := range answers {
			ips = append(ips, answer.IP)
		}
		return ips, nil
	}, dial: dialer.DialContext}
}

type target struct {
	url *url.URL
	ip  net.IP
}

func (c *checker) target(ctx context.Context, address string) (*target, string) {
	if !careerroadmap.ResourceURLValid(address) {
		return nil, "blocked"
	}
	u, e := url.Parse(address)
	if e != nil || u.Hostname() == "" || (u.Port() != "" && u.Port() != "443") {
		return nil, "blocked"
	}
	host := u.Hostname()
	if ip := net.ParseIP(host); ip != nil {
		// An IPv4-mapped literal has different URL canonical forms across runtimes;
		// refuse that unusual authority instead of publishing an ambiguous origin.
		if strings.Contains(host, ":") && ip.To4() != nil {
			return nil, "blocked"
		}
		host = ip.String()
	} else {
		host, e = idna.Lookup.ToASCII(host)
		if e != nil || host == "" {
			return nil, "blocked"
		}
		host = strings.ToLower(host)
	}
	// Canonical public origin: lower-case ASCII hostname, no default port, and
	// standard IPv6 brackets. The original path/query retain their exact bytes.
	if strings.Contains(host, ":") {
		u.Host = "[" + host + "]"
	} else {
		u.Host = host
	}
	if e = utils.CheckSSRFWhitelistOnly(host); e != nil {
		return nil, "blocked"
	}
	ips := []net.IP{}
	if ip := net.ParseIP(host); ip != nil {
		ips = append(ips, ip)
	} else {
		ips, e = c.resolve(ctx, host)
		if e != nil {
			return nil, errorStatus(ctx, e)
		}
	}
	if len(ips) == 0 {
		return nil, "network_error"
	}
	// Every returned answer must be public, not just the address chosen for dialing.
	// Whitelist admission can restrict names but never waive this IP classification.
	for _, ip := range ips {
		if ip == nil || ip.To16() == nil || !utils.IsPublicIP(ip) {
			return nil, "blocked"
		}
	}
	u.Fragment, u.RawFragment = "", ""
	return &target{url: u, ip: append(net.IP(nil), ips[0]...)}, ""
}
func (c *checker) transport(t *target) *http.Transport {
	return &http.Transport{Proxy: nil, DisableCompression: true, DisableKeepAlives: true, ForceAttemptHTTP2: false, MaxResponseHeaderBytes: maxHeaders, ResponseHeaderTimeout: totalTimeout, TLSHandshakeTimeout: totalTimeout,
		DialTLSContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
			// Dial the checked bytes directly: this never invokes DNS a second time.
			connection, e := c.dial(ctx, network, net.JoinHostPort(t.ip.String(), "443"))
			if e != nil {
				return nil, e
			}
			secure := tls.Client(connection, &tls.Config{MinVersion: tls.VersionTLS12, ServerName: t.url.Hostname(), RootCAs: c.roots, NextProtos: []string{"http/1.1"}})
			if e = secure.HandshakeContext(ctx); e != nil {
				_ = connection.Close()
				return nil, errTLS
			}
			return secure, nil
		},
	}
}
func errorStatus(ctx context.Context, e error) string {
	if errors.Is(ctx.Err(), context.Canceled) || errors.Is(e, context.Canceled) {
		return "cancelled"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(e, context.DeadlineExceeded) {
		return "timeout"
	}
	var timed net.Error
	if errors.As(e, &timed) && timed.Timeout() {
		return "timeout"
	}
	if errors.Is(e, errTLS) {
		return "tls_error"
	}
	return "network_error"
}
func statusCode(code int) string {
	switch {
	case code >= 200 && code < 300:
		return "reachable"
	case code == 404 || code == 410:
		return "not_found"
	case code == 401 || code == 403 || code == 407 || code == 451:
		return "access_restricted"
	case code == 429:
		return "rate_limited"
	case code >= 500 && code < 600:
		return "server_error"
	default:
		return "http_error"
	}
}
func redirect(code int) bool {
	return code == 301 || code == 302 || code == 303 || code == 307 || code == 308
}
func request(ctx context.Context, tr *http.Transport, t *target, method string) (*http.Response, error) {
	req, e := http.NewRequestWithContext(ctx, method, t.url.String(), nil)
	if e != nil {
		return nil, e
	}
	req.Header.Set("User-Agent", "WeKnora-Career-ResourceCheck/1.0")
	req.Header.Set("Cache-Control", "no-store")
	if method == http.MethodGet {
		req.Header.Set("Range", "bytes=0-0")
	}
	return tr.RoundTrip(req)
}

// probe never calls Response.Body.Read. Closing immediately also prevents a
// server's large GET fallback body from becoming application data or a cache.
func (c *checker) probe(ctx context.Context, t *target, p *types.CareerRoadmapResourceProbe) (*http.Response, string) {
	tr := c.transport(t)
	defer tr.CloseIdleConnections()
	method := http.MethodHead
	for {
		p.Method, p.HTTPStatus = method, 0
		response, e := request(ctx, tr, t, method)
		if e != nil {
			return nil, errorStatus(ctx, e)
		}
		_ = response.Body.Close()
		if response.StatusCode < 100 || response.StatusCode > 599 {
			return nil, "network_error"
		}
		p.HTTPStatus = response.StatusCode
		if method == http.MethodHead && (response.StatusCode == 405 || response.StatusCode == 501) {
			method = http.MethodGet
			continue
		}
		return response, ""
	}
}
func (c *checker) Check(ctx context.Context, address string) types.CareerRoadmapResourceProbe {
	result := types.CareerRoadmapResourceProbe{Status: "blocked", Method: "none"}
	if ctx == nil {
		result.Status = "cancelled"
		return result
	}
	bounded, cancel := context.WithTimeout(ctx, totalTimeout)
	defer cancel()
	if bounded.Err() != nil {
		result.Status = errorStatus(bounded, bounded.Err())
		return result
	}
	current, status := c.target(bounded, address)
	if status != "" {
		result.Status = status
		return result
	}
	for {
		result.FinalOrigin = current.url.Scheme + "://" + current.url.Host
		response, status := c.probe(bounded, current, &result)
		if status != "" {
			result.Status = status
			return result
		}
		if !redirect(response.StatusCode) {
			result.Status = statusCode(response.StatusCode)
			return result
		}
		if result.RedirectCount >= maxRedirects {
			result.Status = "redirect_limit"
			return result
		}
		location, e := response.Location()
		if e != nil {
			result.Status = "http_error"
			return result
		}
		next, status := c.target(bounded, location.String())
		if status != "" {
			result.Status = status
			return result
		}
		result.RedirectCount++
		current = next
	}
}
