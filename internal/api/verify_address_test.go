package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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

// With the database away nobody knows: "cannot tell" is never answered as "no".
func TestVerifyAddress_DatabaseAway(t *testing.T) {
	s := newShop(t)
	s.h.cfg.InternalAPI.Secret = "s3cret"
	r := s.h.Router()
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // every query fails
	req := httptest.NewRequest("GET", "/internal/v1/addresses/verify?username="+s.name+"&pubkey="+s.buyer, nil).WithContext(ctx)
	req.Header.Set("Authorization", "Bearer s3cret")
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || strings.Contains(w.Body.String(), "valid") || w.Header().Get("Retry-After") != "30" {
		t.Errorf("%d %s, want 503, no verdict and a Retry-After", w.Code, w.Body)
	}
}

// A suspended account may not send; its name goes on verifying, and may send
// again once the account is switched on.
func TestVerifyAddress_SuspendedAccount(t *testing.T) {
	s := newShop(t)
	s.h.cfg.InternalAPI.Secret = "s3cret"
	r := s.h.Router()
	s.register(s.name, s.buyer)
	get := func(path string) string {
		req := httptest.NewRequest("GET", path, nil)
		req.Header.Set("Authorization", "Bearer s3cret")
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
		return w.Body.String()
	}
	for _, on := range []bool{true, false, true} {
		mustExec(t, s.db, `UPDATE users SET enabled = $2 WHERE pubkey = $1`, s.buyer, on)
		var got VerifyAddressResponse
		if err := json.Unmarshal([]byte(get("/internal/v1/addresses/verify?username="+s.name+"&pubkey="+s.buyer)), &got); err != nil || got.Valid != on {
			t.Errorf("enabled %v: may send = %v (%v)", on, got.Valid, err)
		}
		if body := get("/.well-known/nostr.json?name=" + s.name); !strings.Contains(body, s.buyer) {
			t.Errorf("enabled %v: the name no longer verifies: %s", on, body)
		}
	}
}
