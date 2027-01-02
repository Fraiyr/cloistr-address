package api

import (
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A service that grants credit is on record by name, and one without a name is refused.
func TestServiceCredit_IsOnRecord(t *testing.T) {
	h, db := pgHandler(t)
	h.cfg.InternalAPI.Secret = "s3cret"
	r := h.Router()
	pk := randHex(t, 32)
	grant := func(service string) (int, string) {
		req := httptest.NewRequest("POST", "/internal/v1/credits/grant",
			strings.NewReader(`{"pubkey":"`+pk+`","amount_sats":5,"reason":"relay_bundle","reference_id":"r1"`+service+`}`))
		req.Header.Set("Authorization", "Bearer s3cret")
		req.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code, w.Body.String()
	}
	for _, s := range []string{``, `,"service":""`, `,"service":"A b"`} {
		if code, body := grant(s); code != http.StatusBadRequest || !strings.Contains(body, "service is required") {
			t.Errorf("%q: %d %s, want 400", s, code, body)
		}
	}
	if code, body := grant(`,"service":"cloistr-relay"`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	var balance, entries int
	var actor, signature sql.NullString
	var kind, service, reason string
	if err := db.QueryRow(`SELECT balance_sats FROM pubkey_credits WHERE pubkey = $1`, pk).Scan(&balance); err != nil || balance != 5 {
		t.Errorf("balance %d (%v), want 5", balance, err)
	}
	if err := db.QueryRow(`SELECT COUNT(*) OVER (), actor_pubkey, signature, actor_type, (metadata->>'service') || ' proven ' || (metadata->>'service_proven'), new_values->>'reason'
		FROM audit_log WHERE subject_pubkey = $1 AND action = 'credits.grant'`, pk).Scan(&entries, &actor, &signature, &kind, &service, &reason); err != nil {
		t.Fatal(err)
	}
	if entries != 1 || actor.Valid || signature.Valid || kind != "service" || service != "cloistr-relay proven false" || reason != "relay_bundle" {
		t.Errorf("on record: %d, actor %v, signature %v, %s %s %s", entries, actor, signature, kind, service, reason)
	}
}
