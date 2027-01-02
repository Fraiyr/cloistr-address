package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

// What Mail asks before somebody may send as a name. A name nobody has is "no",
// not a crash: Mail takes a failed answer for "cannot be checked" and goes on.
func TestVerifyAddress(t *testing.T) {
	s := newShop(t)
	s.h.cfg.InternalAPI.Secret = "s3cret"
	r := s.h.Router()
	s.register(s.name, s.buyer)
	for what, c := range map[string]struct {
		name, key string
		valid     bool
	}{
		"the owner":            {s.name, s.buyer, true},
		"somebody else":        {s.name, randHex(t, 32), false},
		"a name nobody has":    {"nobody" + randHex(t, 6), s.buyer, false},
		"no name one can have": {"a%20b", s.buyer, false},
	} {
		req := httptest.NewRequest("GET", "/internal/v1/addresses/verify?username="+c.name+"&pubkey="+c.key, nil)
		req.Header.Set("Authorization", "Bearer s3cret")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var got VerifyAddressResponse
		if err := json.Unmarshal(w.Body.Bytes(), &got); w.Code != http.StatusOK || err != nil || got.Valid != c.valid {
			t.Errorf("%s: %d %s, want 200 and valid %v", what, w.Code, w.Body, c.valid)
		}
	}
}
