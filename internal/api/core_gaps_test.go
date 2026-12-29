package api

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/config"
)

// The me-core spec's server requirements that nothing checked (card #618):
// R1.1, R1.2, R1.4, R5.1 and R8.4.

// getJSON sends a GET through the real router, as a visitor's client would.
func getJSON(t *testing.T, h *Handler, path string) map[string]any {
	t.Helper()
	r := gin.New()
	r.GET("/.well-known/nostr.json", h.handleNIP05)
	r.GET("/.well-known/lnurlp/:username", h.handleLNURLPConfig)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://cloistr.xyz"+path, nil))
	if w.Code != http.StatusOK {
		t.Fatalf("GET %s = %d %s", path, w.Code, w.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: %v in %s", path, err, w.Body)
	}
	return body
}

func relaysOf(t *testing.T, body map[string]any, pubkey string) []any {
	t.Helper()
	relays, _ := body["relays"].(map[string]any)
	list, _ := relays[pubkey].([]any)
	return list
}

func TestNIP05_AnswersWithTheKeyAndRelays(t *testing.T) {
	h, db := pgHandler(t)
	h.cfg.Relays = []string{"wss://default.example"}
	a := addressWithWallet(t, h, db)

	mustExec(t, db, `DELETE FROM address_relays WHERE address_id = $1`, a.id)
	body := getJSON(t, h, "/.well-known/nostr.json?name="+a.username)
	if got := body["names"].(map[string]any)[a.username]; got != a.owner {
		t.Errorf("key = %v, want %s", got, a.owner)
	}
	if got := relaysOf(t, body, a.owner); len(got) != 1 || got[0] != "wss://default.example" {
		t.Errorf("no relays set: got %v, want the default", got)
	}

	mustExec(t, db, `INSERT INTO address_relays (address_id, relay_url) VALUES ($1, 'wss://own.example')`, a.id)
	body = getJSON(t, h, "/.well-known/nostr.json?name="+a.username)
	if got := relaysOf(t, body, a.owner); len(got) != 1 || got[0] != "wss://own.example" {
		t.Errorf("own relay set: got %v, want only it", got)
	}
}

func TestNIP05_UnknownOrEmptyNameGivesNoNames(t *testing.T) {
	h, _ := pgHandler(t)
	for _, q := range []string{"?name=nobody" + randHex(t, 6), "?name=", ""} {
		body := getJSON(t, h, "/.well-known/nostr.json"+q)
		names, ok := body["names"].(map[string]any)
		if !ok || len(names) != 0 || len(body) != 1 {
			t.Errorf("nostr.json%s = %v, want {\"names\":{}}", q, body)
		}
	}
}

func TestLNURLP_PayRequestWhenOnAndWordsWhenNot(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)

	body := getJSON(t, h, "/.well-known/lnurlp/"+a.username)
	if body["tag"] != "payRequest" || body["callback"] != "https://cloistr.xyz/.well-known/lnurlp/"+a.username+"/callback" {
		t.Errorf("Lightning on: %v, want a payRequest with its callback", body)
	}

	if w := as(a.owner, h.updateLightningConfig, `{"mode":"disabled"}`); w.Code != http.StatusOK {
		t.Fatalf("turn Lightning off: %d %s", w.Code, w.Body)
	}
	for name, path := range map[string]string{"off": a.username, "unknown": "nobody" + randHex(t, 6)} {
		body := getJSON(t, h, "/.well-known/lnurlp/"+path)
		if reason, _ := body["reason"].(string); body["status"] != "ERROR" || reason == "" {
			t.Errorf("Lightning %s: %v, want status ERROR with a reason", name, body)
		}
	}
}

func TestWebhook_BadSignatureIsRefused(t *testing.T) {
	body := []byte(`{"type":"InvoiceCreated","invoiceId":"INV1"}`)
	sign := func(secret string, b []byte) string {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(b)
		return "sha256=" + hex.EncodeToString(mac.Sum(nil))
	}
	for _, tc := range []struct {
		name, secret, sig string
		want              int
	}{
		{"right signature", webhookSecret, sign(webhookSecret, body), http.StatusOK},
		{"none", webhookSecret, "", http.StatusUnauthorized},
		{"wrong secret", webhookSecret, sign("other", body), http.StatusUnauthorized},
		{"another body", webhookSecret, sign(webhookSecret, []byte(`{}`)), http.StatusUnauthorized},
		{"no secret configured", "", sign("", body), http.StatusUnauthorized},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := &Handler{cfg: &config.Config{}, btcpay: btcpay.NewClient(config.BTCPayConfig{WebhookSecret: tc.secret})}
			w := httptest.NewRecorder()
			c, _ := gin.CreateTestContext(w)
			c.Request = httptest.NewRequest(http.MethodPost, "/api/v1/webhook/payment", bytes.NewReader(body))
			c.Request.Header.Set("BTCPay-Sig", tc.sig)
			h.handleBTCPayWebhook(c)
			if w.Code != tc.want {
				t.Errorf("%d %s, want %d", w.Code, w.Body, tc.want)
			}
		})
	}
}

func TestTransfer_WaitsSevenDaysAfterTheLastOne(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	second, third := randHex(t, 32), randHex(t, 32)

	if w := as(a.owner, h.transferAddress, `{"new_pubkey":"`+second+`"}`); w.Code != http.StatusOK {
		t.Fatalf("first transfer: %d %s", w.Code, w.Body)
	}
	w := as(second, h.transferAddress, `{"new_pubkey":"`+third+`"}`)
	if w.Code != http.StatusTooEarly {
		t.Fatalf("a second transfer at once: %d %s, want 425", w.Code, w.Body)
	}
	var body struct {
		Ends string `json:"cooldown_ends"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	ends, err := time.Parse(time.RFC3339, body.Ends)
	if err != nil {
		t.Fatalf("cooldown_ends %q: %v", body.Ends, err)
	}
	if d := time.Until(ends); d < 7*24*time.Hour-time.Minute || d > 7*24*time.Hour+time.Minute {
		t.Errorf("cooldown ends in %v, want about 7 days", d)
	}

	mustExec(t, db, `UPDATE addresses SET last_transfer_at = NOW() - INTERVAL '8 days' WHERE id = $1`, a.id)
	if w := as(second, h.transferAddress, `{"new_pubkey":"`+third+`"}`); w.Code != http.StatusOK {
		t.Errorf("after 8 days: %d %s, want 200", w.Code, w.Body)
	}
}
