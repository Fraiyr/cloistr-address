package api

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// cloistr-pr on !71 (73e64dc): when a create FAILED, its order stayed open
// with no invoice and for 32 s counted as a request still in progress, so a
// buyer told "please try again" who pressed at once waited about 25 s and got
// 503 again, in exactly the Lightning stalls this is about.

// From cloistr-pr's reproduction: an immediate retry after a failed create
// gets an invoice, promptly.
func TestInvoice_RetryRightAfterAFailedCreateGetsAnInvoicePromptly(t *testing.T) {
	s := newShop(t)
	s.pay.fail = true
	if code := s.order(context.Background()); code == http.StatusCreated {
		t.Fatalf("first order = %d, want a failure", code)
	}
	s.pay.mu.Lock()
	s.pay.fail = false
	s.pay.last = "inv-" + randHex(t, 8)
	s.pay.mu.Unlock()
	start := time.Now()
	code := s.order(context.Background())
	if took := time.Since(start); code != http.StatusCreated || took > 5*time.Second {
		t.Errorf("retry = %d after %s, want 201 promptly", code, took.Round(100*time.Millisecond))
	}
	s.wantBalance("after the retry", 0) // the new order holds the credit once
}

// Two presses: the first one's create is slow and then fails while the second
// is waiting for it. The second stops waiting and gets an invoice of its own.
func TestInvoice_SecondPressGetsAnInvoiceWhenTheFirstCreateFails(t *testing.T) {
	s := newShop(t)
	s.pay.fail = true
	s.pay.onCreate = func() { // runs inside the fake, under its lock
		time.Sleep(600 * time.Millisecond)
		s.pay.onCreate = func() { s.pay.fail = false; s.pay.last = "inv-second" }
	}
	first := make(chan int, 1)
	go func() { first <- s.order(context.Background()) }()
	time.Sleep(200 * time.Millisecond) // the first is now creating its invoice
	start := time.Now()
	code, body := s.orderBody()
	took := time.Since(start)
	if c := <-first; c == http.StatusCreated {
		t.Fatalf("first press = %d, want a failure", c)
	}
	if code != http.StatusCreated || body["invoice_id"] != "inv-second" || took > 5*time.Second {
		t.Errorf("second press = %d %v after %s, want 201 with its own invoice, promptly", code, body["invoice_id"], took.Round(100*time.Millisecond))
	}
}
