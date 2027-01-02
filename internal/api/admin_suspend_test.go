package api

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// auditOf lists the actions on record for an account, oldest first, with the reason.
func auditOf(t *testing.T, db *sql.DB, pubkey string) string {
	t.Helper()
	rows, err := db.Query(`SELECT action || ':' || (old_values->>'enabled') || '>' || (new_values->>'enabled') || ':' || (metadata->>'reason')
		FROM audit_log WHERE table_name = 'users' AND record_id = $1 ORDER BY id`, pubkey)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var all []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		all = append(all, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return strings.Join(all, " ")
}

// An account is suspended and restored, each on record once; only that account.
func TestAdminSuspend_AndRestore(t *testing.T) {
	h, db := pgHandler(t)
	a, other := addressWithWallet(t, h, db), addressWithWallet(t, h, db)
	set := func(body string) (int, string) {
		return adminPost(t, h.adminSetUserEnabled, `{"pubkey":"`+a.owner+`",`+body+`}`)
	}
	want := func(enabled bool) {
		t.Helper()
		for pk, on := range map[string]bool{a.owner: enabled, other.owner: true} {
			if got, err := h.store.UserEnabled(t.Context(), pk); err != nil || got != on {
				t.Errorf("enabled = %v (%v), want %v", got, err, on)
			}
		}
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/admin/v1/users/lookup?name="+a.username, nil)
		h.adminLookupUser(c)
		var got map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		if got["enabled"] != enabled && got["Enabled"] != enabled {
			t.Errorf("the lookup says %s, want enabled %v", w.Body, enabled)
		}
	}

	want(true)
	for range 2 { // the second changes nothing, and is not recorded again
		if code, body := set(`"enabled":false,"reason":"spam"`); code != http.StatusOK {
			t.Fatalf("suspend: %d %s", code, body)
		}
		want(false)
	}
	if code, body := set(`"enabled":true`); code != http.StatusOK {
		t.Fatalf("restore: %d %s", code, body)
	}
	want(true)
	if got := auditOf(t, db, a.owner); got != "account.suspend:true>false:spam account.restore:false>true:" {
		t.Errorf("on record: %q", got)
	}
}

// Somebody who has never used Me is kept out from the start.
func TestAdminSuspend_BeforeTheFirstVisit(t *testing.T) {
	h, db := pgHandler(t)
	pk := randHex(t, 32)
	if code, body := adminPost(t, h.adminSetUserEnabled, `{"pubkey":"`+pk+`","enabled":false,"reason":"spam"}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	if err := h.store.EnsureUser(t.Context(), pk); err != nil { // what a first visit does
		t.Fatal(err)
	}
	if on, err := h.store.UserEnabled(t.Context(), pk); err != nil || on {
		t.Errorf("enabled = %v (%v)", on, err)
	}
	if got := auditOf(t, db, pk); got != "account.suspend:true>false:spam" {
		t.Errorf("on record: %q", got)
	}
}

func TestAdminSuspend_Refuses(t *testing.T) {
	h, db := pgHandler(t)
	a, admin := addressWithWallet(t, h, db), addressWithWallet(t, h, db)
	mustExec(t, db, `UPDATE users SET is_platform_admin = TRUE WHERE pubkey = $1`, admin.owner)
	for what, c := range map[string]struct {
		body string
		code int
	}{
		"without a reason":     {`{"pubkey":"` + a.owner + `","enabled":false,"reason":" "}`, http.StatusBadRequest},
		"without saying which": {`{"pubkey":"` + a.owner + `","reason":"x"}`, http.StatusBadRequest},
		"no key":               {`{"pubkey":"abc","enabled":false,"reason":"x"}`, http.StatusBadRequest},
		"lifting for nobody":   {`{"pubkey":"` + randHex(t, 32) + `","enabled":true}`, http.StatusNotFound},
		"a platform admin":     {`{"pubkey":"` + admin.owner + `","enabled":false,"reason":"x"}`, http.StatusConflict},
	} {
		if code, body := adminPost(t, h.adminSetUserEnabled, c.body); code != c.code {
			t.Errorf("%s: %d %s, want %d", what, code, body, c.code)
		}
	}
	for _, pk := range []string{a.owner, admin.owner} {
		if on, err := h.store.UserEnabled(t.Context(), pk); err != nil || !on || auditOf(t, db, pk) != "" {
			t.Errorf("a refused request changed something: %v %v %q", on, err, auditOf(t, db, pk))
		}
	}
}
