package api

import (
	"context"
	"database/sql"
	"os"
	"sync"
	"testing"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

// A release rolls with the old and the new pod serving side by side (spec
// R9.2), so one paid invoice can reach both: BTCPay's webhook one pod, and the
// reconcile pass the other. It must settle once. Only the database is shared
// between pods, so each "pod" here has its own handler and connections.
//
// Both run the current code. A release whose settlement cannot share the
// database with the previous one must roll with Recreate.

// secondPod is the same shop seen from another pod.
func (s *shop) secondPod() *shop {
	s.Helper()
	db, err := sql.Open("postgres", os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		s.Fatal(err)
	}
	s.Cleanup(func() { _ = db.Close() })
	other := *s
	other.h = NewHandler(s.h.cfg, storage.NewWithDB(db))
	other.h.btcpay = s.h.btcpay
	other.db = db
	return &other
}

func TestTwoPods_WebhookAtOneThenReconcileAtTheOther(t *testing.T) {
	a := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	b := a.secondPod()
	a.mustDeliver(btcpay.EventInvoiceSettled)
	if got := b.reconcile(); got != (ReconcileCounts{}) {
		t.Errorf("reconcile at the other pod = %+v, want nothing left", got)
	}
	a.wantOwner(a.buyer)
	a.wantBalance("after both", 0)
}

func TestTwoPods_ReconcileAtOneThenWebhookAtTheOther(t *testing.T) {
	a := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	b := a.secondPod()
	if got := b.reconcile(); got.Registered != 1 {
		t.Errorf("reconcile = %+v, want 1 registered", got)
	}
	a.mustDeliver(btcpay.EventInvoiceSettled)
	b.mustDeliver(btcpay.EventInvoiceSettled) // BTCPay redelivers, to either pod
	a.wantOwner(a.buyer)
	a.wantBalance("after both", 0)
}

// race sends the webhook to one pod while the other reconciles, both ways round.
func race(t *testing.T, a, b *shop) {
	t.Helper()
	start := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		for _, f := range []func(){
			func() { a.deliver(btcpay.EventInvoiceSettled) },
			func() { b.deliver(btcpay.EventInvoiceSettled) },
			func() { _, _ = a.h.ReconcileOrders(context.Background(), 0, window(t)) },
			func() { _, _ = b.h.ReconcileOrders(context.Background(), 0, window(t)) },
		} {
			wg.Add(1)
			go func() { defer wg.Done(); <-start; f() }()
		}
	}
	close(start)
	wg.Wait()
}

func TestTwoPods_RacingSettleOnce(t *testing.T) {
	a := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	race(t, a, a.secondPod())
	a.wantOwner(a.buyer)
	a.wantBalance("after the race", 0)
}

// The dangerous half: the name is gone, so settling means giving money back.
func TestTwoPods_RacingANameTakenReturnsThePaymentOnce(t *testing.T) {
	a := newReconcileShop(t).ordered().invoiceStatus(btcpay.StatusSettled, "")
	other := randHex(t, 32)
	mustExec(t, a.db, `INSERT INTO users (pubkey) VALUES ($1)`, other)
	a.register(a.name, other)
	race(t, a, a.secondPod())
	a.wantOwner(other)
	a.wantBalance("after the race", 800+partCredit) // the 800 sats paid, and the credit the order held
}
