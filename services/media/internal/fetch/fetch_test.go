package fetch

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"testing"
)

func TestAllowlist(t *testing.T) {
	p := DefaultPolicy()
	allowed := []string{
		"https://scontent.xx.fbcdn.net/v/t1/abc.jpg?oh=1",
		"https://SCONTENT-SIN6-1.XX.FBCDN.NET/a.mp4",
		"https://lookaside.fbsbx.com/lookaside/crawler/media/?media_id=1",
		"https://cdn.fbsbx.com/v/file.pdf",
		"https://api.telegram.org/file/bot123:abc/photos/file_1.jpg",
		"https://api.telegram.org:443/file/bot1/x",
	}
	for _, raw := range allowed {
		if _, err := p.Parse(raw); err != nil {
			t.Errorf("allowed URL refused: %s", raw)
		}
	}
	refused := []string{
		"http://scontent.xx.fbcdn.net/a.jpg",      // not https
		"https://fbcdn.net/a.jpg",                 // wildcard needs a subdomain
		"https://evilfbcdn.net/a.jpg",             // suffix without a dot boundary
		"https://fbcdn.net.evil.com/a.jpg",        // allowed name as a prefix
		"https://user:pw@api.telegram.org/file/x", // credentials
		"https://api.telegram.org:8443/file/x",    // other port
		"https://127.0.0.1/a.jpg",                 // literal address
		"file:///etc/passwd",                      // scheme
		"https://telegram.org/file/x",             // other host
		"ftp://api.telegram.org/x",                // scheme
		"https://" + strings.Repeat("a", 5000),    // oversized
		"://bad",                                  // unparsable
	}
	for _, raw := range refused {
		if _, err := p.Parse(raw); !errors.Is(err, ErrHostNotAllowed) {
			t.Errorf("refused URL allowed: %s", raw)
		}
	}
}

func TestPublicAddr(t *testing.T) {
	blocked := []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "0.0.0.0",
		"::1", "fe80::1", "fc00::1", "fd12::1", "::ffff:127.0.0.1", "::ffff:10.0.0.1", "224.0.0.1", "255.255.255.255", "64:ff9b::7f00:1", "198.18.0.1"}
	for _, s := range blocked {
		if PublicAddr(netip.MustParseAddr(s)) {
			t.Errorf("%s must be blocked", s)
		}
		if DialControl("tcp", netip.AddrPortFrom(netip.MustParseAddr(s), 443).String(), nil) == nil {
			t.Errorf("dial to %s must be refused", s)
		}
	}
	for _, s := range []string{"157.240.1.1", "149.154.167.220", "2a03:2880:f12f:83:face:b00c::25de"} {
		if !PublicAddr(netip.MustParseAddr(s)) || DialControl("tcp", netip.AddrPortFrom(netip.MustParseAddr(s), 443).String(), nil) != nil {
			t.Errorf("%s must be allowed", s)
		}
	}
	if DialControl("tcp", "not-an-address", nil) == nil {
		t.Fatal("unparsable dial address")
	}
}

// testPolicy allows the httptest server; the transport is injected because httptest is plain http on loopback.
func testPolicy() Policy { return Policy{Hosts: []string{"127.0.0.1"}, AllowHTTP: true} }

func TestHardenedTransportRefusesLoopbackAfterResolution(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("secret")) }))
	defer srv.Close()
	f := New(testPolicy()) // allowlisted and http allowed, but the dialer still refuses loopback
	var buf bytes.Buffer
	_, err := f.Fetch(context.Background(), srv.URL+"/x?token=abc", 100, &buf)
	if !errors.Is(err, ErrBlockedAddress) || buf.Len() != 0 {
		t.Fatal("loopback dial must be refused", err)
	}
	if strings.Contains(err.Error(), "token") || strings.Contains(err.Error(), "127.0.0.1") {
		t.Fatal("error leaks the URL")
	}
}

func TestFetchStreamsWithSizeCap(t *testing.T) {
	body := bytes.Repeat([]byte("a"), 1000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/ok":
			w.Write(body)
		case "/declared":
			w.Header().Set("Content-Length", "5000")
			w.Write(bytes.Repeat([]byte("b"), 5000))
		case "/chunked":
			w.(http.Flusher).Flush() // no Content-Length: the stream itself must be capped
			w.Write(bytes.Repeat([]byte("c"), 5000))
		case "/gone":
			w.WriteHeader(http.StatusNotFound)
		case "/busy":
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer srv.Close()
	f := NewWithTransport(testPolicy(), srv.Client().Transport)
	var buf bytes.Buffer
	if n, err := f.Fetch(context.Background(), srv.URL+"/ok", 1000, &buf); err != nil || n != 1000 || !bytes.Equal(buf.Bytes(), body) {
		t.Fatal("exact limit", n, err)
	}
	for _, path := range []string{"/declared", "/chunked"} {
		buf.Reset()
		if _, err := f.Fetch(context.Background(), srv.URL+path, 1000, &buf); !errors.Is(err, ErrTooLarge) || buf.Len() > 1001 {
			t.Fatal(path, err, buf.Len())
		}
	}
	var fe *Error
	if _, err := f.Fetch(context.Background(), srv.URL+"/gone", 1000, io.Discard); !errors.As(err, &fe) || fe.Retry {
		t.Fatal("404 is permanent", err)
	}
	if _, err := f.Fetch(context.Background(), srv.URL+"/busy", 1000, io.Discard); !errors.As(err, &fe) || !fe.Retry {
		t.Fatal("503 is retryable", err)
	}
}

func TestRedirectsOnlyToAllowedHosts(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("ok")) }))
	defer target.Close()
	targetURL, _ := url.Parse(target.URL)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/same":
			http.Redirect(w, r, target.URL+"/x", http.StatusFound)
		case "/evil":
			http.Redirect(w, r, "http://localhost:"+targetURL.Port()+"/x", http.StatusFound)
		case "/https-downgrade":
			http.Redirect(w, r, "gopher://127.0.0.1/x", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		}
	}))
	defer srv.Close()
	f := NewWithTransport(testPolicy(), http.DefaultTransport)
	var buf bytes.Buffer
	if _, err := f.Fetch(context.Background(), srv.URL+"/same", 100, &buf); err != nil || buf.String() != "ok" {
		t.Fatal("allowed redirect", err)
	}
	for _, path := range []string{"/evil", "/https-downgrade", "/loop"} {
		if _, err := f.Fetch(context.Background(), srv.URL+path, 100, io.Discard); !errors.Is(err, ErrHostNotAllowed) {
			t.Fatal(path, err)
		}
	}
	// Production policy: https only, so an http redirect from an allowed host is refused.
	p := DefaultPolicy()
	if p.AllowedURL(&url.URL{Scheme: "http", Host: "api.telegram.org"}) {
		t.Fatal("http redirect target allowed")
	}
}

func TestLocalTransportReachesOnlyConfiguredLocalHosts(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("mock-media")) }))
	defer srv.Close()
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	p := Policy{Hosts: DefaultHosts, Local: []string{"127.0.0.1"}}
	f := NewWithTransport(p, LocalTransport(p, roots))
	var buf bytes.Buffer
	if _, err := f.Fetch(context.Background(), srv.URL+"/media/photo.jpg", 100, &buf); err != nil || buf.String() != "mock-media" {
		t.Fatal("local host over https on a private address and custom port", err, buf.String())
	}
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "https://"))
	if _, err := f.Fetch(context.Background(), "https://localhost:"+port+"/x", 100, &buf); !errors.Is(err, ErrHostNotAllowed) {
		t.Fatal("a non-local host must stay on the allowlist", err)
	}
	if !p.AllowedURL(mustURL(t, "http://127.0.0.1:8090/file")) || p.AllowedURL(mustURL(t, "ftp://127.0.0.1/x")) || DefaultPolicy().AllowedURL(mustURL(t, "http://127.0.0.1:8090/file")) {
		t.Fatal("local policy scope")
	}
	// The hardened dial check still applies to allowlisted hosts that resolve to private addresses.
	q := Policy{Hosts: []string{"localhost"}, Local: []string{"127.0.0.1"}}
	g := NewWithTransport(q, LocalTransport(q, roots))
	if _, err := g.Fetch(context.Background(), "https://localhost/x", 100, &buf); !errors.Is(err, ErrBlockedAddress) {
		t.Fatal("non-local names keep the address check", err)
	}
}

func mustURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}
