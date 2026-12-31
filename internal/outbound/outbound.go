// Package outbound makes requests to hosts that a user or another service
// names. It connects only to public addresses, over https, with limits on
// time, size and redirects.
package outbound

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	// Timeout bounds one request, from the name lookup to the last byte of
	// the answer. For a WebSocket it bounds the opening only.
	Timeout = 10 * time.Second
	// MaxBody is the largest answer Get reads.
	MaxBody = 64 << 10
	// MaxRedirects is how many redirects are followed.
	MaxRedirects = 2
	// MaxWebSocket is how much one WebSocket connection may send us in all.
	MaxWebSocket = 1 << 20
)

var (
	ErrNotPublic = errors.New("not a public address and port we may open")
	ErrNotHTTPS  = errors.New("not https")
	ErrTooLarge  = errors.New("answer too large")
	ErrRedirects = errors.New("too many redirects")
	ErrOwnHost   = errors.New("our own host")
)

// NewClient returns an http.Client with every limit but the size of the
// answer, which Get applies.
func NewClient() *http.Client { return newClient(webAllowed, nil, 0) }

// NewWebSocketClient returns an http.Client for opening WebSockets, each
// ended once it has sent us MaxWebSocket bytes.
func NewWebSocketClient() *http.Client { return newClient(relayAllowed, nil, MaxWebSocket) }

// denied are the deployment's own public addresses: a request from inside to
// one of them may be taken for a trusted one.
var denied []netip.Prefix

// SetDenied names those addresses, as addresses or ranges. Call it once, at
// startup, before any request.
func SetDenied(entries []string) error {
	var out []netip.Prefix
	for _, e := range entries {
		e = strings.TrimSpace(e)
		p, err := netip.ParsePrefix(e)
		if err != nil {
			a, addrErr := netip.ParseAddr(e)
			if addrErr != nil || a.Zone() != "" {
				return fmt.Errorf("%q is not an address or range", e)
			}
			a = a.Unmap()
			p = netip.PrefixFrom(a, a.BitLen())
		}
		if p.Addr().Is4In6() {
			return fmt.Errorf("%q: write it as an IPv4 range", e)
		}
		out = append(out, p.Masked())
	}
	denied = out
	return nil
}

// relayAllowed is the rule for wallet relays, which run on all kinds of ports.
func relayAllowed(ap netip.AddrPort) bool {
	return IsPublic(ap.Addr()) && !within(denied, ap.Addr())
}

// webAllowed is the rule for everything else.
func webAllowed(ap netip.AddrPort) bool { return ap.Port() == 443 && relayAllowed(ap) }

func within(list []netip.Prefix, a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	return slices.ContainsFunc(list, func(p netip.Prefix) bool { return p.Contains(a) })
}

// NewTestClient is NewClient for a test server: allow stands in for the rule
// on addresses and roots for the system's certificates.
func NewTestClient(allow func(netip.AddrPort) bool, roots *x509.CertPool) *http.Client {
	return newClient(allow, roots, 0)
}

// NewTestWebSocketClient is NewWebSocketClient for a test server.
func NewTestWebSocketClient(allow func(netip.AddrPort) bool, roots *x509.CertPool) *http.Client {
	return newClient(allow, roots, MaxWebSocket)
}

type ownDomainKey struct{}

// WithoutOwnHosts refuses requests under ctx to domain and the names below it,
// also when redirected there: such a request could lead back here and repeat.
func WithoutOwnHosts(ctx context.Context, domain string) context.Context {
	return context.WithValue(ctx, ownDomainKey{}, domain)
}

// IsWithin reports whether host is domain or a name below it.
func IsWithin(host, domain string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	domain = strings.ToLower(domain)
	return domain != "" && (host == domain || strings.HasSuffix(host, "."+domain))
}

// limitedConn ends after left bytes were read from it.
type limitedConn struct {
	net.Conn
	left int64
}

func (c *limitedConn) Read(b []byte) (int, error) {
	if c.left <= 0 {
		return 0, ErrTooLarge
	}
	if int64(len(b)) > c.left {
		b = b[:c.left]
	}
	n, err := c.Conn.Read(b)
	c.left -= int64(n)
	return n, err
}

// newClient's maxRead, when not 0, bounds what one connection may send us.
func newClient(allow func(netip.AddrPort) bool, roots *x509.CertPool, maxRead int64) *http.Client {
	dialer := &net.Dialer{
		Timeout: Timeout,
		// Runs on the address about to be connected to, after the name was
		// looked up, for each address tried and each redirect: a name cannot
		// pass the check and then lead somewhere else.
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !allow(ap) {
				return ErrNotPublic
			}
			return nil
		},
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := dialer.DialContext(ctx, network, address)
		if err != nil || maxRead == 0 {
			return conn, err
		}
		return &limitedConn{conn, maxRead}, nil
	}
	return &http.Client{
		Timeout: Timeout,
		Transport: httpsOnly{&http.Transport{
			Proxy:                  nil, // a proxy would connect for us, unchecked
			DialContext:            dial,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots},
			TLSHandshakeTimeout:    Timeout,
			MaxResponseHeaderBytes: MaxBody,
			MaxIdleConns:           20,
			IdleConnTimeout:        30 * time.Second,
		}},
		CheckRedirect: func(_ *http.Request, via []*http.Request) error {
			if len(via) > MaxRedirects {
				return ErrRedirects
			}
			return nil
		},
	}
}

// httpsOnly refuses any other scheme, and the hosts named by WithoutOwnHosts,
// on the first request and on redirects.
type httpsOnly struct{ next http.RoundTripper }

func (t httpsOnly) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		return nil, ErrNotHTTPS
	}
	if own, _ := r.Context().Value(ownDomainKey{}).(string); IsWithin(r.URL.Hostname(), own) {
		return nil, ErrOwnHost
	}
	return t.next.RoundTrip(r)
}

// Get returns the body of url, at most MaxBody bytes.
func Get(ctx context.Context, client *http.Client, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBody+1))
	if err != nil {
		return nil, fmt.Errorf("read answer: %w", err)
	}
	if len(body) > MaxBody {
		return nil, ErrTooLarge
	}
	return body, nil
}

// notPublic holds the ranges netip has no question for: carrier-grade NAT,
// documentation, benchmarking and reserved ranges, and the IPv6 ranges that
// carry an IPv4 address inside them.
var notPublic = func() (out []netip.Prefix) {
	for _, p := range []string{
		"0.0.0.0/8", "100.64.0.0/10", "192.0.0.0/24", "192.0.2.0/24", "192.88.99.0/24",
		"198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "240.0.0.0/4",
		"::/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32",
		"2002::/16", "3fff::/20", "fec0::/10",
	} {
		out = append(out, netip.MustParsePrefix(p))
	}
	return out
}()

// IsPublic reports whether a is an address on the public internet.
func IsPublic(a netip.Addr) bool {
	a = a.Unmap().WithZone("")
	if !a.IsGlobalUnicast() || a.IsPrivate() {
		return false // also loopback, link-local, multicast and unspecified
	}
	return !within(notPublic, a)
}
