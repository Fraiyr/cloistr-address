package api

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
)

// captureLogs sends the default logger to a buffer for the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&buf, nil)))
	t.Cleanup(func() { slog.SetDefault(prev) })
	return &buf
}

// logLine returns the first JSON log line whose msg is msg.
func logLine(t *testing.T, buf *bytes.Buffer, msg string) map[string]any {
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

// A purchase's log line says how long each step took, so a slow one names
// itself (card #618: 10-13 s purchases with nothing logged).
func TestInvoice_LogsEachStepsTime(t *testing.T) {
	s := newShop(t)
	buf := captureLogs(t)
	if code := s.order(context.Background()); code != 201 {
		t.Fatalf("order = %d", code)
	}
	line := logLine(t, buf, "created BTCPay invoice")
	for _, k := range []string{"availability_ms", "price_ms", "credits_and_order_ms", "create_invoice_ms", "record_invoice_ms", "payment_methods_ms", "total_ms"} {
		if _, ok := line[k].(float64); !ok {
			t.Errorf("log line has no %s: %v", k, line)
		}
	}
}

// The failure lines carry the steps too: a timeout is when it matters most.
func TestInvoice_LogsStepsWhenThereIsNoPaymentRequest(t *testing.T) {
	s := newShop(t)
	s.pay.noLightning = true
	buf := captureLogs(t)
	s.order(context.Background())
	line := logLine(t, buf, "invoice has no Lightning payment request")
	for _, k := range []string{"create_invoice_ms", "payment_methods_ms", "total_ms"} {
		if _, ok := line[k].(float64); !ok {
			t.Errorf("log line has no %s: %v", k, line)
		}
	}
}

// A failed payment-methods lookup logs that failure and its error, not "no
// Lightning payment request" (cloistr-pr on !70).
func TestInvoice_LogsTheLookupErrorWhenPaymentMethodsFail(t *testing.T) {
	s := newShop(t)
	s.pay.methodsFail = true
	buf := captureLogs(t)
	s.order(context.Background())
	line := logLine(t, buf, "failed to get the invoice's payment methods")
	if e, _ := line["error"].(string); !strings.Contains(e, "500") {
		t.Errorf("log line error = %q, want the lookup's error", e)
	}
	if strings.Contains(buf.String(), "invoice has no Lightning payment request") {
		t.Errorf("a failed lookup was logged as a missing payment request:\n%s", buf)
	}
}
