package api

import (
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// An account that is switched off can do nothing signed in, and can again once it
// is switched on.
func TestOff_AnAccountIsRefused(t *testing.T) {
	h, db := pgHandler(t)
	r := h.Router()
	sk := nostr.GeneratePrivateKey()
	pk, _ := nostr.GetPublicKey(sk)
	get := func(path string) (int, string) {
		ev := nostr.Event{Kind: 27235, CreatedAt: nostr.Now(), Tags: nostr.Tags{
			{"u", "https://me.cloistr.xyz" + path}, {"method", "GET"}, {"nonce", randHex(t, 8)}}}
		_ = ev.Sign(sk)
		raw, _ := json.Marshal(ev)
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Nostr "+base64.StdEncoding.EncodeToString(raw))
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	if code, body := get("/api/v1/credits"); code != http.StatusOK {
		t.Fatalf("enabled: %d %s", code, body)
	}
	mustExec(t, db, `UPDATE users SET enabled = FALSE WHERE pubkey = $1`, pk)
	for _, path := range []string{"/api/v1/credits", "/api/v1/addresses/me"} {
		if code, body := get(path); code != http.StatusForbidden || !strings.Contains(body, "suspended") {
			t.Errorf("%s: %d %s, want 403", path, code, body)
		}
	}
	mustExec(t, db, `UPDATE users SET enabled = TRUE WHERE pubkey = $1`, pk)
	if code, body := get("/api/v1/credits"); code != http.StatusOK {
		t.Errorf("enabled again: %d %s", code, body)
	}
}
