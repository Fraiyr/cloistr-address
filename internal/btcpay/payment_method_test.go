package btcpay

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/config"
)

// The exact shape BTCPay 2.4.3 returned on 2026-12-29 for an invoice that
// Cloistr answered with an empty payment request. The BOLT11 was there all
// along, listed under "paymentMethodId": "BTC-LN".
const btcpay2xPaymentMethods = `[{"activated":true,"destination":"lnbc10u1ptestbolt11","paymentLink":"lightning:lnbc10u1ptestbolt11","rate":"100000000","due":"0.00001","amount":"0.00001","paymentMethodId":"BTC-LN"}]`

const btcpay1xPaymentMethods = `[{"paymentMethod":"BTC","destination":"bc1qonchain"},{"paymentMethod":"BTC-LightningNetwork","destination":"lnbc1legacy"}]`

func decode(t *testing.T, raw string) []InvoicePaymentMethod {
	t.Helper()
	var m []InvoicePaymentMethod
	if err := json.Unmarshal([]byte(raw), &m); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return m
}

func TestLightningPaymentRequest(t *testing.T) {
	cases := []struct {
		name, raw, want string
	}{
		{"btcpay 2.x BTC-LN", btcpay2xPaymentMethods, "lnbc10u1ptestbolt11"},
		{"btcpay 1.x BTC-LightningNetwork, on-chain listed first", btcpay1xPaymentMethods, "lnbc1legacy"},
		{"on-chain only", `[{"paymentMethodId":"BTC-CHAIN","destination":"bc1q"}]`, ""},
		{"lightning listed but not yet activated (empty destination)", `[{"paymentMethodId":"BTC-LN","destination":"","activated":false}]`, ""},
		{"no methods", `[]`, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := LightningPaymentRequest(decode(t, tc.raw)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// PaidSats names the method it could not read, under BTCPay 2.x's id too;
// it printed a blank name there.
func TestPaidSats_NamesTheMethodOnBTCPay2x(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasSuffix(r.URL.Path, "/payment-methods") {
			_, _ = w.Write([]byte(`{"id":"inv1","amount":"1000","currency":"SATS"}`))
			return
		}
		_, _ = w.Write([]byte(`[{"paymentMethodId":"BTC-LN","totalPaid":"not-a-number","rate":"100000000"}]`))
	}))
	defer srv.Close()
	c := NewClient(config.BTCPayConfig{URL: srv.URL, APIKey: "k", StoreID: "s"})
	_, err := c.PaidSats(context.Background(), "inv1")
	if err == nil || !strings.Contains(err.Error(), "payment method BTC-LN:") {
		t.Fatalf("err = %v, want it to name BTC-LN", err)
	}
}
