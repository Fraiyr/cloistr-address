package btcpay

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// BTCPay's complaints quote the order, and an order names a person: an error
// keeps the status and BTCPay's own code, never the text.
func TestErrors_KeepStatusAndCodeOnly(t *testing.T) {
	for body, want := range map[string]string{
		`{"code":"invoice-not-found","message":"no order of anna"}`: "status 422, code invoice-not-found",
		`[{"path":"metadata","message":"anna is not valid"}]`:       "status 422, no code",
		`{"code":"Anna Mueller","message":"x"}`:                     "status 422, no code",
		`<html>anna</html>`:                                         "status 422, no code",
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(body))
		}))
		c, ctx := testClient(t, srv.URL), context.Background()
		_, create := c.CreateInvoice(ctx, 1000, nil)
		_, get := c.GetInvoice(ctx, "inv")
		_, methods := c.GetInvoicePaymentMethods(ctx, "inv")
		for call, err := range map[string]error{"create": create, "get": get, "methods": methods} {
			if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(strings.ToLower(err.Error()), "anna") {
				t.Errorf("%s, %s: %v, want %q only", call, body, err, want)
			}
		}
		srv.Close()
	}
}

func TestErrors_LightningAwayKeepsTheCodeOnly(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(realLNTimeoutBody))
	}))
	defer srv.Close()
	_, err := testClient(t, srv.URL).CreateInvoice(context.Background(), 1000, nil)
	if !errors.Is(err, ErrPaymentMethodUnavailable) || !strings.Contains(err.Error(), "code generic-error") || strings.Contains(err.Error(), "NodeInfo") {
		t.Errorf("%v, want ErrPaymentMethodUnavailable, its code and no text", err)
	}
}
