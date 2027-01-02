package api

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

// An entry that waited too long for another is a "try again", not a fault.
func TestAdminRecord_BusyIsSaidInWords(t *testing.T) {
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	abortStore(c, fmt.Errorf("x: %w", storage.ErrAuditBusy), "Failed")
	if w.Code != http.StatusServiceUnavailable || w.Header().Get("Retry-After") == "" || !strings.Contains(w.Body.String(), "Nothing was changed: another admin action is being recorded") {
		t.Errorf("%d %s", w.Code, w.Body)
	}
}
