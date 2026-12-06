package testplatform

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"
)

// ErrURLRefused means a test platform URL is malformed or names an address the connector must not call. It never
// carries the URL.
var ErrURLRefused = errors.New("test platform URL refused")

// MaxURLBytes bounds a test platform URL.
const MaxURLBytes = 512

// Client limits. The Bot API client also reads at most 1 MiB of a response body.
const (
	dialTimeout           = 5 * time.Second
	tlsHandshakeTimeout   = 5 * time.Second
	responseHeaderTimeout = 10 * time.Second
	requestTimeout        = 10 * time.Second
	maxResponseHeaders    = 16 << 10
)

// blockedPrefixes are non-public ranges the address predicates of netip do not already cover.
var blockedPrefixes = func() []netip.Prefix {
	var out []netip.Prefix
	for _, p := range []string{
		"0.0.0.0/8",        // "this network"
		"100.64.0.0/10",    // CGNAT (also Alibaba Cloud metadata 100.100.100.200)
		"192.0.0.0/24",     // IETF protocol assignments
		"192.0.2.0/24",     // documentation
		"198.18.0.0/15",    // benchmarking
		"198.51.100.0/24",  // documentation
		"203.0.113.0/24",   // documentation
		"240.0.0.0/4",      // reserved, including broadcast
		"168.63.129.16/32", // Azure platform endpoint (a public address that serves metadata)
		"::/96",            // IPv4-compatible IPv6
		"64:ff9b::/96",     // NAT64 well-known prefix: would reach any IPv4 address
		"64:ff9b:1::/48",   // local-use NAT64
		"100::/64",         // discard-only
		"2001::/32",        // Teredo: embeds an IPv4 address
		"2001:db8::/32",    // documentation
		"2002::/16",        // 6to4: embeds an IPv4 address
		"fec0::/10",        // deprecated site-local
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// Blocked reports whether an address is not a public unicast address: loopback, private (RFC 1918, ULA), link-local
// (including the 169.254.169.254 metadata service), CGNAT, multicast, unspecified, reserved or documentation ranges.
func Blocked(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsValid() || ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsInterfaceLocalMulticast() || ip.IsMulticast() || ip.IsUnspecified() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

// Guard decides which test platform URLs and addresses the connector may call. AllowLoopback is for local
// development only (TEST_PLATFORM_ALLOW_LOOPBACK): it accepts http or https URLs whose host is loopback, with any
// port, and lets the client dial loopback. Every other non-public address stays blocked.
type Guard struct {
	AllowLoopback bool
	// Resolver looks up host names before a connect check; nil uses net.DefaultResolver. The dial-time check is the
	// authority either way.
	Resolver interface {
		LookupNetIP(ctx context.Context, network, host string) ([]netip.Addr, error)
	}
}

func loopbackHost(host string) bool {
	if host == "localhost" || strings.HasSuffix(host, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.Unmap().IsLoopback()
}

// Normalize returns the origin of a test platform URL: https with the default port, or (AllowLoopback only) http
// or https to a loopback host with any port. User info, a path other than "/", a query or a fragment are refused,
// as is a literal blocked IP address. Host names are checked when dialed.
func (g Guard) Normalize(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > MaxURLBytes {
		return "", ErrURLRefused
	}
	u, err := url.Parse(raw)
	if err != nil || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Path != "" && u.Path != "/") || u.Hostname() == "" {
		return "", ErrURLRefused
	}
	host, port := strings.ToLower(u.Hostname()), u.Port()
	if strings.HasSuffix(host, ".") {
		return "", ErrURLRefused
	}
	if loopbackHost(host) {
		if !g.AllowLoopback || (u.Scheme != "http" && u.Scheme != "https") {
			return "", ErrURLRefused
		}
	} else {
		if u.Scheme != "https" || (port != "" && port != "443") {
			return "", ErrURLRefused
		}
		port = ""
		if ip, err := netip.ParseAddr(host); err == nil && Blocked(ip) {
			return "", ErrURLRefused
		}
	}
	hostport := host
	if strings.Contains(host, ":") {
		hostport = "[" + host + "]"
	}
	if port != "" {
		hostport += ":" + port
	}
	return u.Scheme + "://" + hostport, nil
}

// allowed reports whether the client may connect to an address.
func (g Guard) allowed(ip netip.Addr) bool {
	ip = ip.Unmap()
	if g.AllowLoopback && ip.IsLoopback() {
		return true
	}
	return !Blocked(ip)
}

// Check normalizes a URL and resolves its host, refusing it when any address is blocked. It gives a clear refusal
// before a request; the dial-time check still guards each connection (DNS rebinding).
func (g Guard) Check(ctx context.Context, raw string) (string, error) {
	origin, err := g.Normalize(raw)
	if err != nil {
		return "", err
	}
	u, _ := url.Parse(origin)
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		if !g.allowed(ip) {
			return "", ErrURLRefused
		}
		return origin, nil
	}
	resolver := g.Resolver
	if resolver == nil {
		resolver = net.DefaultResolver
	}
	lookup, cancel := context.WithTimeout(ctx, dialTimeout)
	defer cancel()
	addrs, err := resolver.LookupNetIP(lookup, "ip", host)
	if err != nil || len(addrs) == 0 {
		return "", ErrURLRefused
	}
	for _, ip := range addrs {
		if !g.allowed(ip) {
			return "", ErrURLRefused
		}
	}
	return origin, nil
}

// control runs after name resolution for every connection attempt, so it sees the address actually dialed.
func (g Guard) control(_, address string, _ syscall.RawConn) error {
	host, _, err := net.SplitHostPort(address)
	if err != nil {
		return ErrURLRefused
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || !g.allowed(ip) {
		return ErrURLRefused
	}
	return nil
}

// HTTPClient returns a client that dials only allowed addresses, never uses an environment proxy (a proxy would dial
// for it and bypass the check), follows no redirect and bounds every phase of a request.
func (g Guard) HTTPClient() *http.Client {
	dialer := &net.Dialer{Timeout: dialTimeout, KeepAlive: 30 * time.Second, Control: g.control}
	transport := &http.Transport{
		Proxy:                  nil,
		DialContext:            dialer.DialContext,
		ForceAttemptHTTP2:      true,
		TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12},
		TLSHandshakeTimeout:    tlsHandshakeTimeout,
		ResponseHeaderTimeout:  responseHeaderTimeout,
		MaxResponseHeaderBytes: maxResponseHeaders,
		MaxIdleConns:           32,
		MaxIdleConnsPerHost:    8,
		IdleConnTimeout:        60 * time.Second,
	}
	return &http.Client{Transport: transport, Timeout: requestTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}
