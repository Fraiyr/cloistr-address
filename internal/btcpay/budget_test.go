package btcpay

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// Measured 2026-12-29 (card #618, coldforge-orch): during a storage stall
// LND missed BTCPay's 5 s limit and BTCPay answered 400 "Payment method
// unavailable"; the slowest purchase that still succeeded took 14.3 s, and
// a healthy create takes 1.2-7.7 s. The budgets below must fit that.

// On the unavailable 400 the create is retried exactly once.
func TestBudget_RetriesTheUnavailable400ExactlyOnce(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = fmt.Fprint(w, realLNTimeoutBody)
	}))
	defer srv.Close()
	c := testClient(t, srv.URL)
	c.budget = 5 * time.Second
	c.retryWait = time.Millisecond
	if _, err := c.CreateInvoice(context.Background(), 1000, nil); !errors.Is(err, ErrPaymentMethodUnavailable) {
		t.Fatalf("err = %v, want ErrPaymentMethodUnavailable", err)
	}
	if n := atomic.LoadInt32(&calls); n != 2 {
		t.Errorf("attempts = %d, want 2 (one retry)", n)
	}
}

func TestBudget_FitsTheMeasuredSlowPurchase(t *testing.T) {
	const lndLimit = 5 * time.Second // BTCPay's own wait for LND
	const slowestSuccess = 14300 * time.Millisecond
	// A single attempt may take as long as the slowest success after a 400.
	if perAttemptTimeout < slowestSuccess-lndLimit {
		t.Errorf("perAttemptTimeout %s cannot fit a %s success after a %s 400", perAttemptTimeout, slowestSuccess, lndLimit)
	}
	// A slow 400 (a whole attempt) then a whole retry fit the create budget.
	if need := 2*perAttemptTimeout + transientRetryWait; invoiceBudget < need {
		t.Errorf("invoiceBudget %s < %s: a retry after a slow 400 would not be started", invoiceBudget, need)
	}
	// The whole purchase call stays inside the cluster route's 30 s, with room
	// for the handler's database steps, so the buyer gets Me's own answer
	// rather than a gateway error.
	if PurchaseCallBudget > RouteTimeout-2*time.Second {
		t.Errorf("PurchaseCallBudget %s leaves under 2 s inside the %s route", PurchaseCallBudget, RouteTimeout)
	}
	if PurchaseCallBudget != invoiceBudget+paymentMethodsTimeout {
		t.Errorf("PurchaseCallBudget %s != create %s + methods %s", PurchaseCallBudget, invoiceBudget, paymentMethodsTimeout)
	}
}

// !71 looks up a buyer's awaiting invoice before a new purchase; that lookup
// is part of the purchase's time with BTCPay (cloistr-pr on !71).
func TestBudget_CountsTheAwaitingInvoiceLookup(t *testing.T) {
	if PurchaseCallBudget != AwaitingInvoiceTimeout+invoiceBudget+paymentMethodsTimeout {
		t.Errorf("PurchaseCallBudget %s != awaiting lookup %s + create %s + methods %s",
			PurchaseCallBudget, AwaitingInvoiceTimeout, invoiceBudget, paymentMethodsTimeout)
	}
	if PurchaseCallBudget > RouteTimeout-2*time.Second {
		t.Errorf("PurchaseCallBudget %s leaves under 2 s inside the %s route", PurchaseCallBudget, RouteTimeout)
	}
}
