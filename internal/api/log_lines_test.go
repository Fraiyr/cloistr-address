package api

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"syscall"
	"testing"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/logsafe"
)

// logInto sends every line, at every level, through the service's own handler
// into a buffer.
func logInto(t *testing.T) *bytes.Buffer {
	t.Helper()
	buf := new(bytes.Buffer)
	prev := slog.Default()
	slog.SetDefault(slog.New(logsafe.New(buf, slog.LevelDebug)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return buf
}

// The proof of the log rule: the main flows, and what goes wrong in them, leave
// no name, address, key, comment, cookie or secret in any line.
func TestLogLines_HoldNothingAboutPeople(t *testing.T) {
	log := logInto(t)
	s := newShop(t)
	r := s.h.Router()
	const visitor, cookie, internalSecret = "203.0.113.77", "eyJhbGciOiJI.eyJzdWIiOiIx.c2lnbmF0dXJl", "internal-s3cret-value"
	s.h.cfg.InternalAPI.Secret = internalSecret
	call := func(method, path, body, authorization string) int {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Real-IP", visitor)
		req.Header.Set("X-Forwarded-For", visitor)
		req.Header.Set("User-Agent", "SomeBrowser/99")
		req.Header.Set("Cookie", "auth_token="+cookie)
		if authorization != "" {
			req.Header.Set("Authorization", authorization)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}

	// Looking names up, and paying one whose provider then fails.
	first, err := s.h.store.GetPrimaryAddressByPubkey(context.Background(), s.buyer)
	if err != nil || first == nil {
		t.Fatalf("the buyer's first name: %v, %v", first, err)
	}
	forwardTo, _ := provider(t, "", `<html>no such customer: anna@bank.example</html>`)
	mustExec(t, s.db, `INSERT INTO address_lightning (address_id, mode, proxy_address, enabled) VALUES ($1, 'proxy', $2, TRUE)
		ON CONFLICT (address_id) DO UPDATE SET mode = 'proxy', proxy_address = $2, enabled = TRUE`, first.ID, forwardTo)
	call("GET", "/.well-known/nostr.json?name="+first.Username, "", "")
	call("GET", "/api/v1/addresses/check/"+s.name, "", "")
	call("GET", "/.well-known/lnurlp/"+first.Username, "", "")
	call("GET", "/.well-known/lnurlp/"+first.Username+"/callback?amount=5000&comment=for-the-divorce-lawyer", "", "")
	call("GET", "/no/such/page/"+first.Username, "", "")

	// Buying, settling, a forged webhook, and a name somebody else got first.
	s.ordered().mustDeliver(btcpay.EventInvoiceSettled)
	call("POST", "/api/v1/webhook/payment", `{"type":"InvoiceSettled"}`, "")
	lost := newShop(t).ordered()
	lost.register(lost.name, s.buyer)
	lost.mustDeliver(btcpay.EventInvoiceSettled)

	// Handing a name on, signed requests that are refused, services asking.
	other := randHex(t, 32)
	mustExec(t, s.db, `INSERT INTO users (pubkey) VALUES ($1)`, other)
	if w := as(s.buyer, s.h.transferAddress, `{"username":"`+first.Username+`","new_pubkey":"`+other+`"}`); w.Code != http.StatusOK {
		t.Logf("transfer = %d %s", w.Code, w.Body)
	}
	call("GET", "/api/v1/addresses/me", "", "Nostr "+strings.Repeat("QUJD", 30))
	call("GET", "/internal/v1/addresses/verify?username="+s.name+"&pubkey="+s.buyer, "", "Bearer "+internalSecret)
	call("GET", "/internal/v1/addresses/verify?username="+s.name+"&pubkey="+other, "", "Bearer "+internalSecret)
	call("GET", "/internal/v1/addresses/verify", "", "Bearer a-wrong-but-secret-value")
	call("POST", "/internal/v1/credits/grant", `{"pubkey":"`+other+`","amount_sats":5,"reason":"gift to `+first.Username+`@cloistr.xyz","reference_id":"`+other+`"}`, "Bearer "+internalSecret)

	// The database refuses.
	_ = s.db.Close()
	call("GET", "/.well-known/nostr.json?name="+first.Username, "", "")
	call("GET", "/.well-known/lnurlp/"+first.Username, "", "")

	got := log.String()
	if strings.Count(got, "\n") < 15 {
		t.Fatalf("only these lines were written, too few to prove anything:\n%s", got)
	}
	for what, never := range map[string]string{
		"the bought name": s.name, "the first name": first.Username, "a lost name": lost.name,
		"the buyer's key": s.buyer, "the new owner's key": other, "the other buyer's key": lost.buyer,
		"the visitor's address": visitor, "the browser": "SomeBrowser", "the cookie": "eyJ", "the internal secret": internalSecret,
		"a wrong secret": "a-wrong-but-secret-value", "the payer's comment": "divorce", "the forwarding address": forwardTo,
		"a foreign server's words": "anna@bank", "a signed header": "QUJDQUJD", "the webhook secret": webhookSecret,
	} {
		for _, l := range strings.Split(got, "\n") {
			if strings.Contains(l, never) {
				t.Errorf("%s is in a line: %s", what, l)
				break
			}
		}
	}
	for _, kept := range []string{`"route":"/.well-known/lnurlp/:username"`, `"route":"unmatched"`, `"client_net":"203.0.113.0/24"`, s.buyer[:8] + "..."} {
		if !strings.Contains(got, kept) {
			t.Errorf("no line holds %s, which is needed to run the service", kept)
		}
	}
}

// A handler that dies must never print the request: it carries the cookie.
// Gin's own recovery prints it when the connection was lost.
func TestLogLines_APanicDoesNotPrintTheRequest(t *testing.T) {
	log := logInto(t)
	errOut := new(bytes.Buffer)
	prev := gin.DefaultErrorWriter
	gin.DefaultErrorWriter = errOut
	defer func() { gin.DefaultErrorWriter = prev }()

	r := newEngine()
	r.Use(recovery())
	r.GET("/lost/:name", func(*gin.Context) { panic(error(syscall.EPIPE)) })
	r.GET("/bug/:name", func(*gin.Context) { panic("bad state of alice@cloistr.xyz") })
	for _, path := range []string{"/lost/alice", "/bug/alice"} {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Cookie", "auth_token=the-cookie")
		r.ServeHTTP(httptest.NewRecorder(), req)
	}
	if got := log.String() + errOut.String(); strings.Contains(got, "the-cookie") || strings.Contains(got, "alice") {
		t.Errorf("the request was printed: %s", got)
	}
	if got := log.String(); !strings.Contains(got, `"route":"/bug/:name"`) || !strings.Contains(got, "TestLogLines") {
		t.Errorf("no line says where it broke: %s", got)
	}
}
