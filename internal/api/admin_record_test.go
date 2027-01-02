package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// An admin's action is on record, or it is not done, and the admin is told so.
func TestAdminRecord_NoActionWithoutIt(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	owner, name := randHex(t, 32), "rec"+randHex(t, 6)
	tenant := "rec-" + owner[:8]
	tier := "rec-" + owner[:8]
	mustExec(t, db, `INSERT INTO username_tiers (tier_name, min_length, max_length, price_sats, enabled) VALUES ($1, 90, 90, 1, TRUE)`, tier)
	t.Cleanup(func() { _, _ = db.Exec(`DELETE FROM username_tiers WHERE tier_name = $1`, tier) })

	// handle, its body, what is on record, and what the database then holds.
	for _, c := range []struct {
		what   string
		handle gin.HandlerFunc
		body   string
		action string
		state  string
	}{
		{"credit", h.adminGrantCredits, `{"pubkey":"` + a.owner + `","amount_sats":500,"reason":"test"}`, "credits.grant",
			`SELECT COALESCE((SELECT balance_sats FROM pubkey_credits WHERE pubkey = '` + a.owner + `'), 0) || ' ' || (SELECT COUNT(*) FROM credit_history WHERE pubkey = '` + a.owner + `')`},
		{"payment settings", h.adminSetLightning, `{"username":"` + a.username + `","mode":"disabled"}`, "lightning.set",
			fmt.Sprintf(`SELECT mode || enabled FROM address_lightning WHERE address_id = %d`, a.id)},
		{"a new tenant", h.adminCreateTenant, `{"id":"` + tenant + `","owner_pubkey":"` + owner + `"}`, "tenant.create",
			`SELECT COUNT(*)::text FROM tenants WHERE id = '` + tenant + `'`},
		{"a tenant's limit", h.adminSetTenantQuota, `{"tenant_id":"` + tenant + `","quota_type":"storage_bytes","limit":7}`, "tenant.quota.set",
			`SELECT COUNT(*)::text FROM tenant_quotas WHERE tenant_id = '` + tenant + `'`},
		{"a person's limit", h.adminSetQuota, `{"pubkey":"` + a.owner + `","quota_type_id":"storage_bytes","limit":7}`, "quota.set",
			`SELECT COUNT(*)::text FROM user_quotas WHERE pubkey = '` + a.owner + `'`},
		{"a price tier", h.adminUpdateTier, `{"tier_name":"` + tier + `","price_sats":1,"enabled":false}`, "tier.update",
			`SELECT enabled::text FROM username_tiers WHERE tier_name = '` + tier + `'`},
		{"a new name", h.adminGrantAddress, `{"username":"` + name + `","pubkey":"` + owner + `"}`, "address.grant",
			`SELECT COUNT(*)::text FROM addresses WHERE username = '` + name + `'`},
		{"a suspension", h.adminSetUserEnabled, `{"pubkey":"` + a.owner + `","enabled":false,"reason":"x"}`, "account.suspend",
			`SELECT enabled::text FROM users WHERE pubkey = '` + a.owner + `'`},
	} {
		state := func() (s string) {
			if err := db.QueryRow(c.state).Scan(&s); err != nil {
				t.Fatalf("%s: %v", c.what, err)
			}
			return s
		}
		as := func(actor string) (int, string) {
			w := httptest.NewRecorder()
			g, _ := gin.CreateTestContext(w)
			g.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(c.body))
			g.Set(adminPubkeyKey, actor)
			c.handle(g)
			return w.Code, w.Body.String()
		}
		before := state()
		// An actor that is no key does not fit the record, so the entry fails.
		if code, body := as(strings.Repeat("f", 65)); code != http.StatusServiceUnavailable || !strings.Contains(body, "Nothing was changed") {
			t.Errorf("%s, no record possible: %d %s, want 503 in words", c.what, code, body)
		}
		if now := state(); now != before {
			t.Errorf("%s was done without a record: %q, was %q", c.what, now, before)
		}
		actor := randHex(t, 32)
		if code, body := as(actor); code >= 300 {
			t.Errorf("%s: %d %s", c.what, code, body)
		}
		if state() == before {
			t.Errorf("%s was not done: still %q", c.what, before)
		}
		var n int
		if err := db.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE actor_pubkey = $1 AND action = $2`, actor, c.action).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: %d entries on record (%v), want 1", c.what, n, err)
		}
	}
}
