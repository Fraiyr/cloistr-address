package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// A price tier that is switched off is not for sale: not shown as available, not
// quoted, not sold. The database's own price function would answer 1000 sats.
func TestOff_ATierIsNotForSale(t *testing.T) {
	h, db := pgHandler(t)
	buyer := randHex(t, 32)
	mustExec(t, db, `INSERT INTO users (pubkey) VALUES ($1)`, buyer)
	mustExec(t, db, `INSERT INTO pubkey_credits (pubkey, balance_sats) VALUES ($1, 100000)`, buyer)
	name := "z" + randHex(t, 1)

	switchOff(t, db, `UPDATE username_tiers SET enabled = $1 WHERE tier_name = 'premium'`)
	wantNotSold(t, h, buyer, name)
	if got := credit(t, db, buyer); got != 100000 {
		t.Errorf("credit = %d, want it untouched", got)
	}

	mustExec(t, db, `UPDATE username_tiers SET enabled = TRUE WHERE tier_name = 'premium'`)
	w := as(buyer, h.createPurchaseInvoice, `{"username":"`+name+`","use_credits":true}`)
	if got := credit(t, db, buyer); w.Code != http.StatusCreated || got != 90000 {
		t.Errorf("switched on again: %d %s, credit %d, want it sold for 10000", w.Code, w.Body, got)
	}
}

// The same for the sale of further names, once the free one is used.
func TestOff_FurtherNamesAreNotForSale(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	mustExec(t, db, `INSERT INTO pubkey_credits (pubkey, balance_sats) VALUES ($1, 100000)`, a.owner)
	switchOff(t, db, `UPDATE products SET enabled = $1 WHERE id = '`+AdditionalAddressProductID+`'`)
	wantNotSold(t, h, a.owner, "further"+randHex(t, 4))

	// A first name is still free.
	first := randHex(t, 32)
	mustExec(t, db, `INSERT INTO users (pubkey) VALUES ($1)`, first)
	if w := as(first, h.createPurchaseInvoice, `{"username":"first`+randHex(t, 4)+`"}`); w.Code != http.StatusCreated {
		t.Errorf("first name: %d %s", w.Code, w.Body)
	}
}

// switchOff runs the update with false, and with true after the test.
func switchOff(t *testing.T, db *sql.DB, update string) {
	t.Helper()
	mustExec(t, db, update, false)
	t.Cleanup(func() { _, _ = db.Exec(update, true) })
}

func credit(t *testing.T, db *sql.DB, pubkey string) (sats int64) {
	t.Helper()
	if err := db.QueryRow(`SELECT balance_sats FROM pubkey_credits WHERE pubkey = $1`, pubkey).Scan(&sats); err != nil {
		t.Fatal(err)
	}
	return sats
}

// wantNotSold asks for name every way there is.
func wantNotSold(t *testing.T, h *Handler, buyer, name string) {
	t.Helper()
	check := as(buyer, func(c *gin.Context) {
		c.Params = gin.Params{{Key: "username", Value: name}}
		h.checkUsernameAvailability(c)
	}, "")
	var seen UsernameAvailabilityResponse
	if err := json.Unmarshal(check.Body.Bytes(), &seen); err != nil || seen.Available || seen.Reason != notForSale || seen.PriceSats != 0 {
		t.Errorf("availability: %d %s, want not for sale", check.Code, check.Body)
	}
	quote := as(buyer, h.getPurchaseQuote, `{"username":"`+name+`"}`)
	var quoted PurchaseQuoteResponse
	if err := json.Unmarshal(quote.Body.Bytes(), &quoted); err != nil || quoted.Available || quoted.PriceSats != 0 {
		t.Errorf("quote: %d %s, want not available", quote.Code, quote.Body)
	}
	for _, credits := range []string{"true", "false"} {
		w := as(buyer, h.createPurchaseInvoice, `{"username":"`+name+`","use_credits":`+credits+`}`)
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), notForSale) {
			t.Errorf("purchase, credits %s: %d %s, want 409", credits, w.Code, w.Body)
		}
	}
	if got, err := h.store.GetAddressByUsername(context.Background(), name, "cloistr.xyz"); err != nil || got != nil {
		t.Errorf("sold all the same: %+v, %v", got, err)
	}
}
