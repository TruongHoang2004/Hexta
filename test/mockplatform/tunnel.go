package mockplatform

import (
	"errors"
	"net"
	"net/http"
	"net/netip"
	"syscall"
	"time"
)

// maxTunnelBots bounds the bots tunnelled requests may create (each one rewrites the state file).
const maxTunnelBots = 200

var errNonPublicAddress = errors.New("attachment URL address is not public")

// cgnat is the shared address space (RFC 6598), which netip does not classify as private.
var cgnat = netip.MustParsePrefix("100.64.0.0/10")

// publicAddress reports whether an address is public unicast.
func publicAddress(ip netip.Addr) bool {
	ip = ip.Unmap()
	return ip.IsValid() && !ip.IsLoopback() && !ip.IsPrivate() && !ip.IsLinkLocalUnicast() && !ip.IsLinkLocalMulticast() &&
		!ip.IsMulticast() && !ip.IsUnspecified() && !cgnat.Contains(ip) && !(ip.Is4() && ip.As4()[0] == 0)
}

// publicOnlyClient checks every dialed address (so DNS rebinding cannot reach this machine's network), uses no proxy
// and follows no redirect.
func publicOnlyClient() *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return errNonPublicAddress
		}
		ip, err := netip.ParseAddr(host)
		if err != nil || !publicAddress(ip) {
			return errNonPublicAddress
		}
		return nil
	}}
	return &http.Client{
		Timeout:       30 * time.Second,
		Transport:     &http.Transport{Proxy: nil, DialContext: dialer.DialContext, TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 15 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
}
