package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

func adminPost(t *testing.T, handle gin.HandlerFunc, body string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(body))
	handle(c)
	return w.Code, w.Body.String()
}

// quotaOf is the storage limit as the console is told it.
func quotaOf(t *testing.T, h *Handler, pubkey, quotaType string) storage.QuotaView {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin/v1/quotas?pubkey="+pubkey, nil)
	h.adminGetQuotas(c)
	var got struct{ Quotas []storage.QuotaView }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("%d %s (%v)", w.Code, w.Body, err)
	}
	for _, q := range got.Quotas {
		if q.QuotaTypeID == quotaType {
			return q
		}
	}
	t.Fatalf("no %s in %s", quotaType, w.Body)
	return storage.QuotaView{}
}

// The console is told in words whose limit applies, and a person's own limit is
// refused where their tenant's replaces it.
func TestQuota_SaysWhoseLimitItIs(t *testing.T) {
	h, db := pgHandler(t)
	ctx := context.Background()
	pk, owner := randHex(t, 32), randHex(t, 32)
	tenant := "quota-" + owner[:8]
	set := func(limit string) (int, string) {
		return adminPost(t, h.adminSetQuota, `{"pubkey":"`+pk+`","quota_type_id":"storage_bytes","limit":`+limit+`}`)
	}
	want := func(source string, limit int64, unlimited bool, tenantID string) {
		t.Helper()
		q := quotaOf(t, h, pk, "storage_bytes")
		if q.Source != source || q.QuotaLimit != limit || q.Unlimited != unlimited || q.TenantID != tenantID || !q.Enforced {
			t.Errorf("got %+v, want %s, %d, unlimited %v, tenant %q", q, source, limit, unlimited, tenantID)
		}
	}

	want("default", 104857600, false, "")
	if code, body := set("5"); code != http.StatusOK {
		t.Fatalf("set 5: %d %s", code, body)
	}
	want("own", 5, false, "")
	if code, body := set("0"); code != http.StatusOK {
		t.Fatalf("set 0: %d %s", code, body)
	}
	want("own", 0, true, "")

	if _, err := h.store.CreateTenant(ctx, tenant, owner); err != nil {
		t.Fatal(err)
	}
	if err := h.store.AddTenantMember(ctx, tenant, pk); err != nil {
		t.Fatal(err)
	}
	want("own", 0, true, "") // a tenant without a limit changes nothing
	if code, body := adminPost(t, h.adminSetTenantQuota, `{"tenant_id":"`+tenant+`","quota_type":"storage_bytes","limit":7}`); code != http.StatusOK {
		t.Fatalf("tenant: %d %s", code, body)
	}
	want("tenant", 7, false, tenant)
	if code, body := set("9"); code != http.StatusConflict || !strings.Contains(body, tenant) {
		t.Errorf("own limit under a tenant's: %d %s, want 409 naming %s", code, body, tenant)
	}
	var own int64
	if err := db.QueryRow(`SELECT quota_limit FROM user_quotas WHERE pubkey = $1`, pk).Scan(&own); err != nil || own != 0 {
		t.Errorf("own limit is now %d (%v), want it untouched", own, err)
	}
}

// A limit no service asks, or one that is none, is refused and not stored.
func TestQuota_RefusesALimitThatDoesNothing(t *testing.T) {
	h, db := pgHandler(t)
	mustExec(t, db, `INSERT INTO quota_types (id, display_name, unit, default_limit, default_limit_free)
		VALUES ('signing_requests_daily', 'Daily Signing Requests', 'requests', 1000, 100) ON CONFLICT DO NOTHING`)
	pk, owner := randHex(t, 32), randHex(t, 32)
	tenant := "idle-" + owner[:8]
	if _, err := h.store.CreateTenant(context.Background(), tenant, owner); err != nil {
		t.Fatal(err)
	}
	for what, c := range map[string]struct {
		handle gin.HandlerFunc
		body   string
	}{
		"a person's":        {h.adminSetQuota, `{"pubkey":"` + pk + `","quota_type_id":"signing_requests_daily","limit":5}`},
		"an unknown one":    {h.adminSetQuota, `{"pubkey":"` + pk + `","quota_type_id":"nonsense","limit":5}`},
		"a tenant's":        {h.adminSetTenantQuota, `{"tenant_id":"` + tenant + `","quota_type":"signing_requests_daily","limit":5}`},
		"a tenant's of 0":   {h.adminSetTenantQuota, `{"tenant_id":"` + tenant + `","quota_type":"storage_bytes","limit":0}`},
		"a tenant's, below": {h.adminSetTenantQuota, `{"tenant_id":"` + tenant + `","quota_type":"storage_bytes","limit":-1}`},
	} {
		if code, body := adminPost(t, c.handle, c.body); code != http.StatusBadRequest {
			t.Errorf("%s: %d %s, want 400", what, code, body)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM user_quotas WHERE pubkey = $1)
		+ (SELECT COUNT(*) FROM tenant_quotas WHERE tenant_id = $2)`, pk, tenant).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d limits stored (%v), want none", n, err)
	}
	if q := quotaOf(t, h, pk, "signing_requests_daily"); q.Enforced {
		t.Errorf("%+v is shown as enforced", q)
	}
}
