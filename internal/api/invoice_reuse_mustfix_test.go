package api

import (
	"context"
	"net/http"
	"sync"
	"testing"
)

// cloistr-pr's must-fix on !71 (card #618): the first invoice came back with
// no Lightning payment request (503, "try again"). Lightning is back: the
// retry must get something payable, not the same unpayable invoice for an hour.
// From cloistr-pr's reproduction.
func TestInvoice_RetryAfterAnInvoiceWithoutLightningGetsANewOne(t *testing.T) {
	s := newShop(t)
	s.pay.noLightning = true
	if code := s.order(context.Background()); code != http.StatusServiceUnavailable {
		t.Fatalf("first order = %d, want 503", code)
	}
	s.pay.mu.Lock()
	s.pay.noLightning = false
	s.pay.invoices[s.pay.last].paidBTC = "0" // that invoice never gets a BOLT11
	s.pay.last = "inv-" + randHex(t, 8)
	s.pay.mu.Unlock()
	if code := s.order(context.Background()); code != http.StatusCreated {
		t.Fatalf("retry with Lightning back = %d, want 201", code)
	}
}

// Two first requests at the same moment (a double press, two tabs) make one
// order and one invoice; both get it.
func TestInvoice_TwoFirstRequestsAtOnceMakeOneInvoice(t *testing.T) {
	s := newShop(t)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	ids := make([]any, 2)
	for i := range codes {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			code, body := s.orderBody()
			codes[i], ids[i] = code, body["invoice_id"]
		}(i)
	}
	wg.Wait()
	if codes[0] != http.StatusCreated || codes[1] != http.StatusCreated || ids[0] != ids[1] {
		t.Errorf("answers = %v %v, want two 201s with the same invoice", codes, ids)
	}
	if s.pay.creates != 1 {
		t.Errorf("BTCPay invoices created = %d, want 1", s.pay.creates)
	}
	if n := s.openOrders(); n != 1 {
		t.Errorf("open orders = %d, want 1", n)
	}
}

// The repeat answer says how much credit the order holds, like the first.
func TestInvoice_RepeatAnswerCarriesTheCreditApplied(t *testing.T) {
	s := newShop(t).ordered()
	code, body := s.orderBody()
	if code != http.StatusCreated || body["credits_applied"] != float64(partCredit) {
		t.Errorf("repeat = %d %v, want credits_applied %d", code, body, partCredit)
	}
}
