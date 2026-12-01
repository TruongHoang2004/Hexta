// Package fetch downloads remote media with SSRF hardening: https only, a host allowlist checked on every redirect,
// non-public addresses refused at connect time (after DNS resolution, so rebinding cannot bypass it), a 30s idle
// timeout within a longer transfer budget, and a streamed size cap. Errors never contain the URL, which may carry a
// provider token.
package fetch

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

const (
	// IdleTimeout fails a download that makes no progress (no response, no body bytes) for this long.
	IdleTimeout = 30 * time.Second
	// TransferTimeout bounds a whole download, so a 100 MB video on a slow but steady link can still finish.
	TransferTimeout = 5 * time.Minute
)

const maxRedirects = 5

// Error is a classified download failure. Retry is false for failures a later attempt cannot fix.
type Error struct {
	Code  string
	Retry bool
}

func (e *Error) Error() string { return "download failed: " + e.Code }

var (
	ErrHostNotAllowed = &Error{Code: "host_not_allowed"}
	ErrTooLarge       = &Error{Code: "too_large"}
	ErrBlockedAddress = &Error{Code: "blocked_address"}
)

// Policy is the URL allowlist. Hosts entries are exact names or "*.domain" (any subdomain, not the domain itself).
type Policy struct {
	Hosts []string
	// AllowHTTP permits plain http; tests only.
	AllowHTTP bool
	// Local lists exact host names a local or test stack serves itself (a provider mock). They may use http, any
	// port and private addresses. Production leaves it empty; the bootstrap refuses it outside MEDIA_ENV local/test.
	Local []string
}

// IsLocal reports whether host (without port) is one of the configured local hosts.
func (p Policy) IsLocal(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	for _, h := range p.Local {
		if host != "" && host == strings.ToLower(h) {
			return true
		}
	}
	return false
}

// DefaultHosts is the production allowlist (design section 5): Facebook CDN and Telegram file downloads.
var DefaultHosts = []string{"*.fbcdn.net", "*.fbsbx.com", "lookaside.fbsbx.com", "api.telegram.org"}

func DefaultPolicy() Policy { return Policy{Hosts: DefaultHosts} }

// AllowedHost reports whether host (without port) matches the allowlist.
func (p Policy) AllowedHost(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if host == "" {
		return false
	}
	for _, h := range p.Hosts {
		h = strings.ToLower(h)
		if suffix, ok := strings.CutPrefix(h, "*."); ok {
			if strings.HasSuffix(host, "."+suffix) {
				return true
			}
		} else if host == h {
			return true
		}
	}
	return false
}

// AllowedURL checks scheme, credentials, port and host.
func (p Policy) AllowedURL(u *url.URL) bool {
	if u == nil || u.User != nil || u.Host == "" {
		return false
	}
	if p.IsLocal(u.Hostname()) {
		return u.Scheme == "http" || u.Scheme == "https"
	}
	switch u.Scheme {
	case "https":
		if port := u.Port(); port != "" && port != "443" {
			return false
		}
	case "http":
		if !p.AllowHTTP {
			return false
		}
	default:
		return false
	}
	return p.AllowedHost(u.Hostname())
}

// Parse validates a raw URL against the policy.
func (p Policy) Parse(raw string) (*url.URL, error) {
	if len(raw) > 4096 {
		return nil, ErrHostNotAllowed
	}
	u, err := url.Parse(raw)
	if err != nil || !p.AllowedURL(u) {
		return nil, ErrHostNotAllowed
	}
	return u, nil
}

// PublicAddr reports whether a connection to ip may leave the host: loopback, private, link-local, CGNAT,
// multicast, unspecified, benchmark, documentation and reserved ranges are refused.
func PublicAddr(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsUnspecified() || ip.IsMulticast() ||
		ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsInterfaceLocalMulticast() {
		return false
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}

var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, s := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "198.18.0.0/15", "198.51.100.0/24",
		"203.0.113.0/24", "240.0.0.0/4", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001:db8::/32", "fc00::/7",
	} {
		out = append(out, netip.MustParsePrefix(s))
	}
	return out
}()

// DialControl runs after DNS resolution with the exact address being dialed and refuses non-public addresses.
func DialControl(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil || !PublicAddr(ap.Addr()) {
		return ErrBlockedAddress
	}
	return nil
}

// HardenedTransport ignores proxy settings and refuses non-public addresses at connect time.
func HardenedTransport() *http.Transport {
	dialer := &net.Dialer{Timeout: 10 * time.Second, Control: DialControl}
	return &http.Transport{
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		TLSHandshakeTimeout:    10 * time.Second,
		ResponseHeaderTimeout:  20 * time.Second,
		MaxResponseHeaderBytes: 64 << 10,
		MaxIdleConns:           4,
		IdleConnTimeout:        30 * time.Second,
	}
}

type Fetcher struct {
	Policy Policy
	// Idle and Transfer override IdleTimeout and TransferTimeout (tests).
	Idle     time.Duration
	Transfer time.Duration
	client   *http.Client
}

// New returns a Fetcher on the hardened transport.
func New(p Policy) *Fetcher { return NewWithTransport(p, HardenedTransport()) }

// LocalTransport is HardenedTransport except that connections to the policy's local hosts skip the address check,
// and roots (optional) is trusted for TLS in addition to the system pool. Only local and test stacks use it.
func LocalTransport(p Policy, roots *x509.CertPool) *http.Transport {
	t := HardenedTransport()
	hardened := t.DialContext
	open := (&net.Dialer{Timeout: 10 * time.Second}).DialContext
	t.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, _, err := net.SplitHostPort(address)
		if err == nil && p.IsLocal(host) {
			return open(ctx, network, address)
		}
		return hardened(ctx, network, address)
	}
	if roots != nil {
		t.TLSClientConfig = &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}
	}
	return t
}

// NewWithTransport lets tests reach an httptest server; production uses New.
func NewWithTransport(p Policy, rt http.RoundTripper) *Fetcher {
	f := &Fetcher{Policy: p}
	f.client = &http.Client{
		Transport: rt,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirects || !p.AllowedURL(req.URL) {
				return ErrHostNotAllowed
			}
			return nil
		},
	}
	return f
}

// Fetch streams the body of raw into dst and returns the byte count. It fails with ErrTooLarge as soon as the body
// (or its declared length) exceeds max.
func (f *Fetcher) Fetch(ctx context.Context, raw string, max int64, dst io.Writer) (int64, error) {
	u, err := f.Policy.Parse(raw)
	if err != nil {
		return 0, err
	}
	idleFor, transfer := f.Idle, f.Transfer
	if idleFor <= 0 {
		idleFor = IdleTimeout
	}
	if transfer <= 0 {
		transfer = TransferTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, transfer)
	defer cancel()
	// The idle timer cancels the request when neither the response nor body bytes arrive in time; every read that
	// makes progress resets it.
	var idled atomic.Bool
	idle := time.AfterFunc(idleFor, func() { idled.Store(true); cancel() })
	defer idle.Stop()
	fail := func(n int64, err error) (int64, error) {
		if idled.Load() {
			return n, &Error{Code: "idle_timeout", Retry: true}
		}
		return n, classify(err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return 0, ErrHostNotAllowed
	}
	req.Header.Set("User-Agent", "hexta-media/1")
	resp, err := f.client.Do(req)
	if err != nil {
		return fail(0, err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusOK:
	case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode == http.StatusRequestTimeout || resp.StatusCode >= 500:
		return 0, &Error{Code: "http_status", Retry: true}
	default:
		// Expired CDN links and missing files do not recover.
		return 0, &Error{Code: "http_status"}
	}
	if resp.ContentLength > max {
		return 0, ErrTooLarge
	}
	idle.Reset(idleFor)
	n, err := io.Copy(dst, &progressReader{r: io.LimitReader(resp.Body, max+1), idle: idle, after: idleFor})
	if err != nil {
		return fail(n, err)
	}
	if n > max {
		return n, ErrTooLarge
	}
	return n, nil
}

// progressReader resets the idle timer whenever bytes arrive.
type progressReader struct {
	r     io.Reader
	idle  *time.Timer
	after time.Duration
}

func (p *progressReader) Read(b []byte) (int, error) {
	n, err := p.r.Read(b)
	if n > 0 {
		p.idle.Reset(p.after)
	}
	return n, err
}

// classify maps client errors to codes without keeping the error text (url.Error embeds the URL).
func classify(err error) error {
	var fe *Error
	if errors.As(err, &fe) {
		return fe
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return &Error{Code: "timeout", Retry: true}
	}
	return &Error{Code: "download_failed", Retry: true}
}
