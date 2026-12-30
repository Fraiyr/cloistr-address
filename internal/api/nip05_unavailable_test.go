package api

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/DATA-DOG/go-sqlmock"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/config"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

// Ruling 2026-12-29 (spec R1.7): when the database fails, a name we could not
// check is "try again later", never "unknown": clients would show a paid name
// as unverified.
func TestNIP05_DatabaseFailureIsUnavailableNotUnknown(t *testing.T) {
	db, mock, err := sqlmock.New()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	mock.ExpectQuery("FROM addresses").WillReturnError(errors.New("connection refused"))
	h := NewHandler(&config.Config{Domain: "cloistr.xyz"}, storage.NewWithDB(db))

	w := httptest.NewRecorder()
	h.Router().ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/.well-known/nostr.json?name=alice", nil))

	if w.Code != http.StatusServiceUnavailable {
		t.Errorf("status %d %s, want 503", w.Code, w.Body)
	}
	if strings.Contains(w.Body.String(), `"names"`) {
		t.Errorf("body %s answers for a name that was not checked", w.Body)
	}
	for k, want := range map[string]string{"Retry-After": "30", "Cache-Control": "no-store", "Access-Control-Allow-Origin": "*"} {
		if got := w.Header().Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
}
