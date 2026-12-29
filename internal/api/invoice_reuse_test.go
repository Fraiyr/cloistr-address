package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/auth"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
)

// cloistr-pr on me-ui !125, ruling 2026-12-29 (card #618): one purchase must
// never leave two payable invoices. A repeat purchase of the same name while
// the buyer's invoice still awaits payment gets that invoice back; no second
// order, no second invoice.

func (s *shop) orderBody() (int, map[string]any) {
	s.Helper()
	w := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(w)
	c.Request = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"username":"`+s.name+`","use_credits":true}`))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set(auth.PubkeyContextKey, s.buyer)
	s.h.createPurchaseInvoice(c)
	var body map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &body)
	return w.Code, body
}

func (s *shop) openOrders() int {
	s.Helper()
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM address_orders WHERE pubkey = $1 AND username = $2 AND outcome = 'open'`, s.buyer, s.name).Scan(&n); err != nil {
		s.Fatal(err)
	}
	return n
}

func TestInvoice_RepeatPurchaseReturnsTheAwaitingInvoice(t *testing.T) {
	s := newShop(t).ordered()
	first := s.pay.last
	code, body := s.orderBody()
	if code != http.StatusCreated {
		t.Fatalf("repeat = %d %v", code, body)
	}
	if body["invoice_id"] != first || body["payment_request"] != "lnbc1fake" {
		t.Errorf("repeat answered %v, want invoice %s with its payment request", body, first)
	}
	if s.pay.creates != 1 {
		t.Errorf("BTCPay invoices created = %d, want 1", s.pay.creates)
	}
	if n := s.openOrders(); n != 1 {
		t.Errorf("open orders = %d, want 1", n)
	}
	s.wantBalance("after the repeat", 0) // the credit is held once, by the one order
}

func TestInvoice_RepeatPurchaseAfterExpiryMakesANewInvoice(t *testing.T) {
	s := newShop(t).ordered()
	s.pay.mu.Lock()
	s.pay.invoices[s.pay.last].status = btcpay.StatusExpired
	s.pay.mu.Unlock()
	s.mustDeliver(btcpay.EventInvoiceExpired) // the held credit goes back
	if code, body := s.orderBody(); code != http.StatusCreated {
		t.Fatalf("repeat = %d %v", code, body)
	}
	if s.pay.creates != 2 {
		t.Errorf("BTCPay invoices created = %d, want 2", s.pay.creates)
	}
}

// Another name is another purchase.
func TestInvoice_ADifferentNameIsANewPurchase(t *testing.T) {
	s := newShop(t).ordered()
	s.name = "third" + randHex(t, 6)
	if code, body := s.orderBody(); code != http.StatusCreated {
		t.Fatalf("other name = %d %v", code, body)
	}
	if s.pay.creates != 2 {
		t.Errorf("BTCPay invoices created = %d, want 2", s.pay.creates)
	}
}

var _ = context.Background
