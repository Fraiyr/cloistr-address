package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

// The audit list answers whichever filters are set, also for entries without
// old values, new values or metadata.
func TestAdminAudit_ListsWithAnyFilter(t *testing.T) {
	h, _ := pgHandler(t)
	ctx := context.Background()
	actor, holder, stranger := randHex(t, 32), randHex(t, 32), randHex(t, 32)
	name := "au" + randHex(t, 8)
	if _, err := h.store.AdminGrantAddress(ctx, actor, "sig", name, "cloistr.xyz", holder, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.store.LogAdminAudit(ctx, storage.AuditEntry{TableName: "t", Action: "empty", ActorPubkey: actor, SubjectPubkey: stranger}); err != nil {
		t.Fatal(err)
	}

	hour := func(d int) string { return time.Now().Add(time.Duration(d) * time.Hour).UTC().Format(time.RFC3339) }
	both, grant, none := []string{"empty", "address.grant"}, []string{"address.grant"}, []string{}
	for what, tc := range map[string]struct {
		q    url.Values
		want []string
	}{
		"actor only":       {url.Values{}, both},
		"action":           {url.Values{"action": {"empty"}}, []string{"empty"}},
		"subject":          {url.Values{"subject": {holder}}, grant},
		"name":             {url.Values{"name": {name}}, grant},
		"name elsewhere":   {url.Values{"name": {name}, "domain": {"other.example"}}, none},
		"subject or name":  {url.Values{"name": {name}, "subject": {stranger}}, both},
		"from an hour ago": {url.Values{"start": {hour(-1)}, "end": {hour(1)}}, both},
		"from tomorrow":    {url.Values{"start": {hour(24)}}, none},
		"one":              {url.Values{"limit": {"1"}}, []string{"empty"}},
		"the next one":     {url.Values{"limit": {"1"}, "offset": {"1"}}, grant},
	} {
		tc.q.Set("actor", actor)
		code, got := auditList(t, h, tc.q)
		if code != http.StatusOK || !slices.Equal(got, tc.want) {
			t.Errorf("%s: %d %q, want %q", what, code, got, tc.want)
		}
	}
	// As the console opens it: no filter at all.
	if code, got := auditList(t, h, nil); code != http.StatusOK || len(got) < 2 {
		t.Errorf("no filter: %d, %d entries", code, len(got))
	}
}

// auditList is the actions listed, newest first; nil if entries is no list.
func auditList(t *testing.T, h *Handler, q url.Values) (int, []string) {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin/v1/audit?"+q.Encode(), nil)
	h.adminListAudit(c)
	var got struct{ Entries []storage.AuditRow }
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatalf("%v: %s", err, w.Body)
	}
	if got.Entries == nil {
		return w.Code, nil
	}
	actions := []string{}
	for _, e := range got.Entries {
		actions = append(actions, e.Action)
	}
	return w.Code, actions
}
