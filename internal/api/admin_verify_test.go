package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

func TestAdminVerifyAudit_Answers(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	if code, body := adminPost(t, h.adminSetUserEnabled, `{"pubkey":"`+a.owner+`","enabled":false,"reason":"x"}`); code != http.StatusOK {
		t.Fatalf("%d %s", code, body)
	}
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/admin/v1/audit/verify", nil)
	h.adminVerifyAudit(c)
	var got storage.AuditReport
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || !got.OK || got.Entries < 1 || got.LastHash == "" {
		t.Errorf("%d %s (%v)", w.Code, w.Body, err)
	}
}
