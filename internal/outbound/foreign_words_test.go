package outbound

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"strings"
	"testing"
)

// net/http quotes what it cannot read, and a stranger wrote that.
func TestGet_AnErrorHoldsNothingOfTheAnswer(t *testing.T) {
	for what, raw := range map[string]string{
		"not HTTP":       "anna lives here\r\n\r\n",
		"a bad header":   "HTTP/1.1 200 OK\r\nanna lives here\r\n\r\n",
		"a bad length":   "HTTP/1.1 200 OK\r\nContent-Length: anna\r\n\r\n",
		"a bad redirect": "HTTP/1.1 302 Found\r\nLocation: https://x.example/%zzanna\r\nContent-Length: 0\r\n\r\n",
	} {
		srv, client := server(t, func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte(raw))
			_ = conn.Close()
		})
		if _, err := Get(context.Background(), client, srv.URL); !errors.Is(err, ErrUnreadable) || strings.Contains(err.Error(), "anna") {
			t.Errorf("%s: %v, want ErrUnreadable and nothing of the answer", what, err)
		}
	}
}

func TestGet_ACertificateWeDoNotTrustIsSaidSo(t *testing.T) {
	srv, _ := server(t, func(http.ResponseWriter, *http.Request) {})
	client := NewTestClient(func(netip.AddrPort) bool { return true }, nil)
	if _, err := Get(context.Background(), client, srv.URL); !errors.Is(err, ErrCertificate) {
		t.Errorf("%v, want ErrCertificate", err)
	}
}
