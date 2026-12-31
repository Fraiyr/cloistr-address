package outbound

import (
	"context"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestIsPublic(t *testing.T) {
	for _, s := range []string{"1.1.1.1", "8.8.8.8", "172.32.0.1", "2606:4700:4700::1111", "::ffff:1.1.1.1"} {
		if !IsPublic(netip.MustParseAddr(s)) {
			t.Errorf("%s refused, want allowed", s)
		}
	}
	for _, s := range []string{
		"127.0.0.1", "10.0.0.1", "10.96.0.1", "172.16.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1",
		"0.0.0.0", "224.0.0.1", "255.255.255.255", "198.18.0.1",
		"::", "::1", "fe80::1", "fe80::1%eth0", "fd00::1", "ff02::1", "::ffff:10.0.0.1", "::10.0.0.1",
		"64:ff9b::a00:1", "2002:a00:1::1",
	} {
		if IsPublic(netip.MustParseAddr(s)) {
			t.Errorf("%s allowed, want refused", s)
		}
	}
}

// server answers over TLS on this machine, and client trusts it.
func server(t *testing.T, h http.HandlerFunc) (*httptest.Server, *http.Client) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return srv, NewTestClient(func(netip.AddrPort) bool { return true }, trust(srv))
}

func trust(srv *httptest.Server) *x509.CertPool {
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	return roots
}

func TestClient_ConnectsOnlyToPublicAddresses(t *testing.T) {
	srv, _ := server(t, func(http.ResponseWriter, *http.Request) { t.Error("the server was reached") })
	port := srv.URL[strings.LastIndex(srv.URL, ":"):]
	// By address, and by a name that leads to one.
	for _, host := range []string{"127.0.0.1", "localhost", "[::1]"} {
		if _, err := Get(context.Background(), NewClient(), "https://"+host+port); !errors.Is(err, ErrNotPublic) {
			t.Errorf("%s: %v, want ErrNotPublic", host, err)
		}
	}
}

func TestClient_ChecksTheAddressOfARedirectToo(t *testing.T) {
	second := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the second server was reached") }))
	defer second.Close()
	srv, _ := server(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, second.URL, http.StatusFound) })
	asked := 0
	client := NewTestClient(func(netip.AddrPort) bool { asked++; return asked == 1 }, trust(srv))
	if _, err := Get(context.Background(), client, srv.URL); !errors.Is(err, ErrNotPublic) {
		t.Errorf("%v, want ErrNotPublic", err)
	}
}

func TestClient_HTTPSOnlyAlsoOnRedirect(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("the plain server was reached") }))
	defer plain.Close()
	srv, client := server(t, func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) })
	for _, u := range []string{plain.URL, srv.URL} {
		if _, err := Get(context.Background(), client, u); !errors.Is(err, ErrNotHTTPS) {
			t.Errorf("%s: %v, want ErrNotHTTPS", u, err)
		}
	}
}

func TestClient_FollowsTwoRedirectsNotThree(t *testing.T) {
	srv, client := server(t, func(w http.ResponseWriter, r *http.Request) {
		var n int
		_, _ = fmt.Sscanf(r.URL.Path, "/%d", &n)
		if n == 0 {
			_, _ = w.Write([]byte("here"))
			return
		}
		http.Redirect(w, r, fmt.Sprintf("/%d", n-1), http.StatusFound)
	})
	if b, err := Get(context.Background(), client, srv.URL+"/2"); err != nil || string(b) != "here" {
		t.Errorf("two redirects: %q, %v", b, err)
	}
	if _, err := Get(context.Background(), client, srv.URL+"/3"); !errors.Is(err, ErrRedirects) {
		t.Errorf("three redirects: %v, want ErrRedirects", err)
	}
}

func TestGet_StopsAtTheSizeLimit(t *testing.T) {
	srv, client := server(t, func(w http.ResponseWriter, r *http.Request) {
		size := MaxBody
		if r.URL.Path == "/over" {
			size++
		}
		_, _ = w.Write(make([]byte, size))
	})
	if b, err := Get(context.Background(), client, srv.URL); err != nil || len(b) != MaxBody {
		t.Errorf("at the limit: %d bytes, %v", len(b), err)
	}
	if _, err := Get(context.Background(), client, srv.URL+"/over"); !errors.Is(err, ErrTooLarge) {
		t.Errorf("over it: %v, want ErrTooLarge", err)
	}
}

func TestGet_EndsAnAnswerThatNeverDoes(t *testing.T) {
	srv, client := server(t, func(w http.ResponseWriter, r *http.Request) {
		for r.Context().Err() == nil {
			_, _ = w.Write([]byte("."))
			w.(http.Flusher).Flush()
			time.Sleep(20 * time.Millisecond)
		}
	})
	if client.Timeout != Timeout {
		t.Fatalf("limit %v, want %v", client.Timeout, Timeout)
	}
	client.Timeout = 300 * time.Millisecond
	start := time.Now()
	if _, err := Get(context.Background(), client, srv.URL); err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("ended after %v with %v", time.Since(start), err)
	}
}

func TestWithoutOwnHosts_AlsoOnRedirect(t *testing.T) {
	srv, client := server(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://ME.own.example/x", http.StatusFound)
	})
	ctx := WithoutOwnHosts(context.Background(), "own.example")
	for _, u := range []string{"https://own.example/", "https://a.b.own.example./", srv.URL} {
		if _, err := Get(ctx, client, u); !errors.Is(err, ErrOwnHost) {
			t.Errorf("%s: %v, want ErrOwnHost", u, err)
		}
	}
	if IsWithin("notown.example", "own.example") || IsWithin("own.example", "") {
		t.Error("another domain counts as ours")
	}
}

func TestLimitedConn_EndsAtItsLimit(t *testing.T) {
	ours, theirs := net.Pipe()
	defer func() { _ = ours.Close() }()
	go func() { _, _ = theirs.Write(make([]byte, 100)) }()
	b, err := io.ReadAll(&limitedConn{ours, 60})
	if len(b) != 60 || !errors.Is(err, ErrTooLarge) {
		t.Errorf("%d bytes, %v; want 60 and ErrTooLarge", len(b), err)
	}
}

func TestRules_PortsAndOurOwnAddresses(t *testing.T) {
	t.Cleanup(func() { denied = nil })
	if err := SetDenied([]string{"72.0.0.7", " 73.0.0.0/24", "::ffff:74.0.0.1", "2a00:1::/32"}); err != nil {
		t.Fatal(err)
	}
	for addr, want := range map[string][2]bool{ // web, relay
		"1.1.1.1:443":           {true, true},
		"1.1.1.1:8443":          {false, true},
		"1.1.1.1:22":            {false, true},
		"10.0.0.1:443":          {false, false},
		"72.0.0.7:443":          {false, false},
		"[::ffff:72.0.0.7]:443": {false, false},
		"72.0.0.8:443":          {true, true},
		"73.0.0.200:443":        {false, false},
		"74.0.0.1:443":          {false, false},
		"[2a00:1::5]:443":       {false, false},
	} {
		ap := netip.MustParseAddrPort(addr)
		if got := [2]bool{webAllowed(ap), relayAllowed(ap)}; got != want {
			t.Errorf("%s: web, relay = %v, want %v", addr, got, want)
		}
	}
	for _, bad := range []string{"", "cloistr.xyz", "1.2.3.4/33", "::ffff:1.2.3.0/120", "fe80::1%eth0"} {
		if SetDenied([]string{bad}) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if len(denied) != 4 {
		t.Error("a refused setting replaced the one before")
	}
}

// refused tells our refusal from any other failure to connect: whether
// something listens on this machine's port 443 is not known here.
func refused(client *http.Client, url string) bool {
	res, err := client.Get(url)
	if err == nil {
		_ = res.Body.Close()
	}
	return errors.Is(err, ErrNotPublic)
}

func TestOwnRelays_ExactNameForWalletsOnly(t *testing.T) {
	t.Cleanup(func() { ownRelays = nil })
	ownRelays = map[string]bool{"localhost": true} // stands in for our relay
	wallet := NewWebSocketClient()
	for _, u := range []string{"https://localhost/", "https://LOCALHOST./", "https://localhost:443/"} {
		if refused(wallet, u) {
			t.Errorf("%s refused, want allowed", u)
		}
	}
	// The same address by another name, another port, and another client.
	for _, u := range []string{"https://127.0.0.1/", "https://[::1]/", "https://localhost:8443/"} {
		if !refused(wallet, u) {
			t.Errorf("%s allowed, want refused", u)
		}
	}
	if !refused(NewClient(), "https://localhost/") {
		t.Error("the client for payment providers opened it")
	}
	if _, err := wallet.Get("http://localhost/"); !errors.Is(err, ErrNotHTTPS) {
		t.Errorf("without TLS: %v, want ErrNotHTTPS", err)
	}
}

func TestOwnRelays_NotThroughARedirect(t *testing.T) {
	t.Cleanup(func() { ownRelays = nil })
	ownRelays = map[string]bool{"localhost": true}
	srv, _ := server(t, func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "https://localhost/", http.StatusFound)
	})
	client := NewTestWebSocketClient(func(ap netip.AddrPort) bool { return ap.Port() != 443 }, trust(srv))
	if !refused(client, srv.URL) {
		t.Error("a redirect reached our own relay")
	}
}

func TestSetOwnRelays_ExactHostNamesOnly(t *testing.T) {
	t.Cleanup(func() { ownRelays = nil })
	if err := SetOwnRelays([]string{" Relay.Own.example. "}); err != nil || !ownRelays["relay.own.example"] {
		t.Fatalf("%v, %v", err, ownRelays)
	}
	for _, bad := range []string{"", "*.own.example", "wss://relay.own.example", "relay.own.example:443", "72.0.0.7", "::1", "relay"} {
		if SetOwnRelays([]string{bad}) == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}
