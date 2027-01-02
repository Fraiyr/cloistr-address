package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// Ruling 2026-12-29 (card #618, spec R1.3): every active address a person
// owns or bought keeps answering in nostr.json. nip05_active only marks the
// main one, for display and defaults; a paid-for name that stopped verifying
// would be a broken product. A revoked address does not answer.

func nip05Lookup(t *testing.T, h *Handler, name string) map[string]string {
	t.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodGet, "/.well-known/nostr.json?name="+name, nil)
	h.handleNIP05(c)
	if w.Code != http.StatusOK {
		t.Fatalf("nostr.json?name=%s = %d", name, w.Code)
	}
	var body struct {
		Names map[string]string `json:"names"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Names
}

func TestNIP05_EveryActiveAddressOfABuyerAnswers(t *testing.T) {
	h, db := pgHandler(t)
	ctx := context.Background()
	buyer := randHex(t, 32)
	mustExec(t, db, `INSERT INTO users (pubkey) VALUES ($1)`, buyer)
	first, second := "first"+randHex(t, 6), "second"+randHex(t, 6)
	for _, n := range []string{first, second} {
		if a, err := h.store.AtomicRegisterAddress(ctx, n, "cloistr.xyz", buyer, false); err != nil || a == nil {
			t.Fatalf("register %s: %v %v", n, a, err)
		}
	}
	var mainFlag, secondFlag bool
	if err := db.QueryRow(`SELECT nip05_active FROM addresses WHERE username = $1`, first).Scan(&mainFlag); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT nip05_active FROM addresses WHERE username = $1`, second).Scan(&secondFlag); err != nil {
		t.Fatal(err)
	}
	t.Logf("nip05_active: main %v, second %v", mainFlag, secondFlag)
	for _, n := range []string{first, second} {
		if got := nip05Lookup(t, h, n)[n]; got != buyer {
			t.Errorf("nostr.json for %s = %q, want the buyer's key", n, got)
		}
	}
}

func TestNIP05_ARevokedAddressDoesNotAnswer(t *testing.T) {
	h, db := pgHandler(t)
	ctx := context.Background()
	buyer := randHex(t, 32)
	mustExec(t, db, `INSERT INTO users (pubkey) VALUES ($1)`, buyer)
	name := "revoked" + randHex(t, 6)
	if a, err := h.store.AtomicRegisterAddress(ctx, name, "cloistr.xyz", buyer, false); err != nil || a == nil {
		t.Fatalf("register: %v %v", a, err)
	}
	if err := h.store.AdminRevokeAddress(ctx, randHex(t, 32), "test", name, "cloistr.xyz", "test"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
	if got, ok := nip05Lookup(t, h, name)[name]; ok {
		t.Errorf("revoked %s still answers with %q", name, got)
	}
}
