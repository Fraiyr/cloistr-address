package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
)

// Operator-approved 2026-12-29 (card #618): a paid order used to be settled
// only by BTCPay's webhook. If the webhook was lost, the buyer had paid and
// had neither the name nor their credit, and the page said "processing"
// forever. The reconcile pass asks BTCPay about open orders and settles them
// through the same once-only storage path.

// The test database is shared, and earlier tests leave open orders whose
// fake BTCPay is gone; each test reconciles only orders opened since it began.
var testStarted = map[*testing.T]time.Time{}

func window(t *testing.T) time.Duration { return time.Since(testStarted[t]) + 200*time.Millisecond }

func newReconcileShop(t *testing.T) *shop {
	testStarted[t] = time.Now()
	return newShop(t)
}

func (s *shop) reconcile() ReconcileCounts {
	s.Helper()
	got, err := s.h.ReconcileOrders(context.Background(), 0, window(s.T))
	if err != nil {
		s.Fatalf("reconcile: %v", err)
	}
	return got
}

func (s *shop) invoiceStatus(status, additional string) *shop {
	s.pay.mu.Lock()
	defer s.pay.mu.Unlock()
	inv := s.pay.invoices[s.pay.last]
	inv.status, inv.additionalStatus = status, additional
	return s
}

func TestReconcile_SettlesAPaidOrderWhoseWebhookWasLost(t *testing.T) {
	s := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	got := s.reconcile()
	s.wantOwner(s.buyer)
	s.wantBalance("after reconcile", 0)
	if got.Registered != 1 || got.Checked != 1 {
		t.Errorf("counts = %+v, want 1 checked, 1 registered", got)
	}
	// Settled orders are not open any more: the next pass has nothing to do.
	if again := s.reconcile(); again != (ReconcileCounts{}) {
		t.Errorf("second pass = %+v, want nothing", again)
	}
	// A webhook arriving late changes nothing.
	s.mustDeliver(btcpay.EventInvoiceSettled)
	s.wantOwner(s.buyer)
	s.wantBalance("after the late webhook", 0)
}

func TestReconcile_AndTheWebhookRacingSettleOnce(t *testing.T) {
	s := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(2)
		go func() { defer wg.Done(); s.deliver(btcpay.EventInvoiceSettled) }()
		go func() { defer wg.Done(); _, _ = s.h.ReconcileOrders(context.Background(), 0, window(t)) }()
	}
	wg.Wait()
	s.wantOwner(s.buyer)
	s.wantBalance("after the race", 0)
	var outcome string
	if err := s.db.QueryRow(`SELECT outcome FROM address_orders WHERE invoice_id = $1`, s.pay.last).Scan(&outcome); err != nil {
		t.Fatal(err)
	}
	if outcome != "registered" {
		t.Errorf("order outcome %q, want registered", outcome)
	}
}

func TestReconcile_ExpiredPartPaymentIsCreditedNotRegistered(t *testing.T) {
	s := newReconcileShop(t).ordered().partlyPaid("0.000003")
	got := s.reconcile()
	s.wantOwner("")
	s.wantBalance("after reconcile", partCredit+300)
	if got.PartPaid != 1 || got.Registered != 0 {
		t.Errorf("counts = %+v, want 1 part paid, 0 registered", got)
	}
	s.reconcile()
	s.mustDeliver(btcpay.EventInvoiceExpired)
	s.wantBalance("after repeats and the webhook", partCredit+300)
}

func TestReconcile_ExpiredUnpaidReturnsTheCreditOnce(t *testing.T) {
	s := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusExpired, "")
	got := s.reconcile()
	s.wantBalance("after reconcile", partCredit)
	if got.CreditReturned != 1 {
		t.Errorf("counts = %+v, want 1 credit returned", got)
	}
	s.reconcile()
	s.mustDeliver(btcpay.EventInvoiceExpired)
	s.wantBalance("after repeats and the webhook", partCredit)
	s.wantOwner("")
}

func TestReconcile_LeavesAnInvoiceStillAwaitingPayment(t *testing.T) {
	s := newReconcileShop(t).ordered() // status New
	got := s.reconcile()
	s.wantOwner("")
	s.wantBalance("while unpaid", 0) // the credit is still held by the order
	if got.Checked != 1 || got.Registered+got.Credited+got.CreditReturned+got.PartPaid != 0 {
		t.Errorf("counts = %+v, want 1 checked and nothing done", got)
	}
}

func TestReconcile_LeavesOrdersYoungerThanMinAge(t *testing.T) {
	s := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	got, err := s.h.ReconcileOrders(context.Background(), time.Hour, window(t))
	if err != nil {
		t.Fatal(err)
	}
	if got.Checked != 0 {
		t.Errorf("counts = %+v, want the young order left to its webhook", got)
	}
	s.wantOwner("")
}

func TestReconcile_LogsCountsNotPubkeys(t *testing.T) {
	s := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	buf := captureReconcileLogs(t)
	s.reconcile()
	if strings.Contains(buf.String(), s.buyer) || strings.Contains(buf.String(), s.name) {
		t.Errorf("reconcile logged a pubkey or name:\n%s", buf)
	}
	line := reconcileLogLine(t, buf, "reconciled open orders with BTCPay")
	if line["registered"] != float64(1) {
		t.Errorf("log line = %v, want registered=1", line)
	}
}

func captureReconcileLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

func reconcileLogLine(t *testing.T, buf *bytes.Buffer, msg string) map[string]any {
	t.Helper()
	for _, l := range strings.Split(buf.String(), "\n") {
		var m map[string]any
		if json.Unmarshal([]byte(l), &m) == nil && m["msg"] == msg {
			return m
		}
	}
	t.Fatalf("no %q log line in:\n%s", msg, buf)
	return nil
}
