package btcpay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/config"
)

// An amount is sats only when BTCPay says so. A 10 dollar invoice read as
// sats would credit 10 sats for 10 dollars.
func TestInvoiceSats_OnlyWhenTheInvoiceIsInSats(t *testing.T) {
	if n, err := (&Invoice{ID: "a", Amount: 5000, Currency: "SATS"}).Sats(); err != nil || n != 5000 {
		t.Fatalf("SATS invoice: got %d, %v; want 5000", n, err)
	}
	for _, currency := range []string{"USD", "BTC", "sats", ""} {
		if n, err := (&Invoice{ID: "a", Amount: 10, Currency: currency}).Sats(); !errors.Is(err, ErrNotInSats) || n != 0 {
			t.Errorf("currency %q: got %d, %v; want 0 and ErrNotInSats", currency, n, err)
		}
	}
}

// The rates of a USD invoice turn a payment into dollars, so PaidSats must
// refuse it rather than call dollars sats.
func TestPaidSats_RefusesAnInvoiceNotInSats(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/payment-methods") {
			_, _ = w.Write([]byte(`[{"paymentMethodId":"BTC-LN","totalPaid":"0.0001","rate":"100000"}]`))
			return
		}
		_, _ = w.Write([]byte(`{"id":"inv1","amount":"20.00","currency":"USD"}`))
	}))
	defer srv.Close()
	c := NewClient(config.BTCPayConfig{URL: srv.URL, APIKey: "k", StoreID: "s"})
	if n, err := c.PaidSats(context.Background(), "inv1"); !errors.Is(err, ErrNotInSats) || n != 0 {
		t.Fatalf("got %d, %v; want 0 and ErrNotInSats", n, err)
	}
}
