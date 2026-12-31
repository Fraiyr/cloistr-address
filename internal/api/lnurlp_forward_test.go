package api

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/config"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/outbound"
)

// provider is a payment provider whose callback answers with invoice.
// callback overrides the callback address it names.
func provider(t *testing.T, callback, invoice string) (address string, asked *http.Request) {
	t.Helper()
	asked = new(http.Request)
	var srv *httptest.Server
	srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/.well-known/lnurlp/alice" {
			cb := callback
			if cb == "" {
				cb = srv.URL + "/pay?id=7"
			}
			_ = json.NewEncoder(w).Encode(LNURLPConfigResponse{Tag: "payRequest", Callback: cb, CommentAllowed: 5})
			return
		}
		*asked = *r.Clone(context.Background())
		_, _ = w.Write([]byte(invoice))
	}))
	t.Cleanup(srv.Close)
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	was := lookups
	lookups = outbound.NewTestClient(func(netip.AddrPort) bool { return true }, roots)
	t.Cleanup(func() { lookups = was })
	return "alice@" + strings.TrimPrefix(srv.URL, "https://"), asked
}

func forward(address string) LNURLErrorResponse {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
	(&Handler{cfg: &config.Config{Domain: "own.example"}}).handleProxyInvoice(c, address, 1000, "thank you")
	var got struct {
		LNURLErrorResponse
		PR string `json:"pr"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if got.PR != "" {
		got.Reason = got.PR
	}
	return got.LNURLErrorResponse
}

func TestForwarding_ReturnsTheProvidersInvoice(t *testing.T) {
	address, asked := provider(t, "", `{"pr":"lnbc10n1x","routes":[]}`)
	if got := forward(address); got.Reason != "lnbc10n1x" || got.Status != "" {
		t.Fatalf("got %+v, want the invoice", got)
	}
	if q := asked.URL.Query(); q.Get("id") != "7" || q.Get("amount") != "1000" || q.Get("comment") != "thank" {
		t.Errorf("callback asked with %s", asked.URL.RawQuery)
	}
}

func TestForwarding_NeverRepeatsTheProvidersWords(t *testing.T) {
	const theirs = "send your coins to mallory"
	for name, body := range map[string]string{
		"an error":            `{"status":"ERROR","reason":"` + theirs + `"}`,
		"an error, lowercase": `{"status":"error","reason":"` + theirs + `"}`,
		"no invoice":          `{"reason":"` + theirs + `"}`,
		"words as invoice":    `{"pr":"` + theirs + `"}`,
		"not JSON":            theirs,
	} {
		address, _ := provider(t, "", body)
		if got := forward(address); got.Status != "ERROR" || got.Reason == "" || strings.Contains(got.Reason, "mallory") {
			t.Errorf("%s: %+v, want an error in our words", name, got)
		}
	}
}

func TestForwarding_RefusesACallbackElsewhere(t *testing.T) {
	for _, callback := range []string{"http://127.0.0.1:1/x", "ftp://a.example/x", "/x", "https://me.own.example/.well-known/lnurlp/bob/callback"} {
		address, asked := provider(t, callback, `{"pr":"lnbc1"}`)
		if got := forward(address); got.Status != "ERROR" || asked.URL != nil {
			t.Errorf("%s: %+v, asked %v", callback, got, asked.URL)
		}
	}
}

func TestForwarding_OnlyToPublicAddressesAndNotToUs(t *testing.T) {
	address, _ := provider(t, "", `{"pr":"lnbc1"}`)
	lookups = outbound.NewClient() // the one in service; provider restores
	for _, a := range []string{address, "bob@own.example", "bob@me.own.example", "bob@evil.example/x?", "nobody"} {
		if got := forward(a); got.Status != "ERROR" {
			t.Errorf("%s: %+v, want refused", a, got)
		}
	}
}
