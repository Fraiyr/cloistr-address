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
	"net/url"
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
	// These two stand in for errors that quote the other server.
	ErrUnreadable  = errors.New("unreadable answer")
	ErrCertificate = errors.New("certificate not accepted")
)

// NewClient returns an http.Client with every limit but the size of the
// answer, which Get applies.
func NewClient() *http.Client { return newClient(rules{allow: webAllowed}) }

// NewWebSocketClient returns an http.Client for opening WebSockets, each
// ended once it has sent us MaxWebSocket bytes.
func NewWebSocketClient() *http.Client {
	return newClient(rules{allow: relayAllowed, ownRelays: true, maxRead: MaxWebSocket})
}

// rules are what differs between clients.
type rules struct {
	allow     func(netip.AddrPort) bool // may this address be opened
	ownRelays bool                      // open ownRelays too
	maxRead   int64                     // of one connection in all; 0: no limit
	roots     *x509.CertPool            // tests only
}

// ownRelays are hosts of this deployment that a wallet may use as its relay,
// although their address is in denied.
var ownRelays map[string]bool

// SetOwnRelays names them, each as the exact host name: a name below it, or
// another name for the same address, is not meant. Call it once, at startup.
func SetOwnRelays(hosts []string) error {
	out := map[string]bool{}
	for _, h := range hosts {
		h = cleanHost(h)
		if _, err := netip.ParseAddr(h); err == nil || !strings.Contains(h, ".") || strings.ContainsAny(h, "*/:@ ") {
			return fmt.Errorf("%q is not a host name", h)
		}
		out[h] = true
	}
	ownRelays = out
	return nil
}

func cleanHost(h string) string {
	return strings.TrimSuffix(strings.ToLower(strings.TrimSpace(h)), ".")
}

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
	return newClient(rules{allow: allow, roots: roots})
}

// NewTestWebSocketClient is NewWebSocketClient for a test server.
func NewTestWebSocketClient(allow func(netip.AddrPort) bool, roots *x509.CertPool) *http.Client {
	return newClient(rules{allow: allow, ownRelays: true, maxRead: MaxWebSocket, roots: roots})
}

type ownDomainKey struct{}

// WithoutOwnHosts refuses requests under ctx to domain and the names below it,
// also when redirected there: such a request could lead back here and repeat.
func WithoutOwnHosts(ctx context.Context, domain string) context.Context {
	return context.WithValue(ctx, ownDomainKey{}, domain)
}

// IsWithin reports whether host is domain or a name below it.
func IsWithin(host, domain string) bool {
	host = cleanHost(host)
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

func newClient(r rules) *http.Client {
	dialer := &net.Dialer{
		Timeout: Timeout,
		// Runs on the address about to be connected to, after the name was
		// looked up, for each address tried and each redirect: a name cannot
		// pass the check and then lead somewhere else.
		Control: func(_, address string, _ syscall.RawConn) error {
			ap, err := netip.ParseAddrPort(address)
			if err != nil || !r.allow(ap) {
				return ErrNotPublic
			}
			return nil
		},
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		d := *dialer
		if host, port, err := net.SplitHostPort(address); err == nil && r.ownRelays && port == "443" && ownRelays[cleanHost(host)] {
			d.Control = nil // guard has checked that nobody redirected here
		}
		conn, err := d.DialContext(ctx, network, address)
		if err != nil || r.maxRead == 0 {
			return conn, err
		}
		return &limitedConn{conn, r.maxRead}, nil
	}
	return &http.Client{
		Timeout: Timeout,
		Transport: guard{rules: r, next: &http.Transport{
			Proxy:                  nil, // a proxy would connect for us, unchecked
			DialContext:            dial,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: r.roots},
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

// guard refuses any scheme but https, the hosts named by WithoutOwnHosts, and a
// redirect to one of ownRelays: that exception is for the user's own choice.
type guard struct {
	rules
	next http.RoundTripper
}

func (t guard) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme != "https" {
		return nil, ErrNotHTTPS
	}
	if own, _ := r.Context().Value(ownDomainKey{}).(string); IsWithin(r.URL.Hostname(), own) {
		return nil, ErrOwnHost
	}
	redirected := r.Response != nil
	if redirected && t.ownRelays && ownRelays[cleanHost(r.URL.Hostname())] {
		return nil, ErrNotPublic
	}
	resp, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, withoutTheirWords(err)
	}
	// http.Client would quote a redirect it cannot read.
	if _, err := url.Parse(resp.Header.Get("Location")); err != nil && resp.StatusCode/100 == 3 {
		_ = resp.Body.Close()
		return nil, ErrUnreadable
	}
	return resp, nil
}

// withoutTheirWords replaces an error that quotes the other server: what a
// stranger writes can name a person, and errors end up in the log.
func withoutTheirWords(err error) error {
	var cert *tls.CertificateVerificationError
	switch msg := err.Error(); {
	case errors.As(err, &cert):
		return ErrCertificate
	case strings.Contains(msg, `"`), strings.Contains(msg, "malformed"):
		return ErrUnreadable
	}
	return err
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
