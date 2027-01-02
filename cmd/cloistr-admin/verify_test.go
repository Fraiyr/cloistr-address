package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A record that does not verify ends the command with an error, for a script to see.
func TestAuditVerify_SaysItWithItsExit(t *testing.T) {
	for answer, ok := range map[string]bool{`{"ok":true,"last_id":5}`: true, `{"ok":false,"last_id":5}`: false, `{}`: false, `nonsense`: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/admin/v1/audit/verify" {
				t.Errorf("asked %s %s", r.Method, r.URL.Path)
			}
			_, _ = w.Write([]byte(answer))
		}))
		out, _, err := runCLI(t, map[string]string{"CLOISTR_ADMIN_API": srv.URL, "CLOISTR_ADMIN_NSEC": strings.Repeat("1", 64)}, "audit", "verify")
		srv.Close()
		if (err == nil) != ok {
			t.Errorf("%s: err = %v, want success %v", answer, err, ok)
		}
		if ok && !strings.Contains(out, "last_id") {
			t.Errorf("the report is not shown: %q", out)
		}
	}
}
