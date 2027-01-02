package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestInvoiceMsats(t *testing.T) {
	for pr, want := range map[string]int64{
		"lnbc10n1x": 1000, "LNBC10N1X": 1000, "lnbc10u1xyz": 1_000_000, "lnbc2500u1pvjluez": 250_000_000,
		"lnbc20m1pvjluez": 2_000_000_000, "lnbc11": 100_000_000_000, "lnbc21x": 200_000_000_000,
		"lnbc9678785340p1pwmna7l": 967_878_534, "lnbc10p1x": 1,
	} {
		got, ok := invoiceMsats(pr)
		if !ok || got != want {
			t.Errorf("%s = %d, %v; want %d", pr, got, ok, want)
		}
	}
	for _, pr := range []string{"", "1", "lnbc", "lnbc1pvjluez", "lnbc9678785341p1x", "lnbc010n1x", "lnbc-10n1x", "lntb10n1x", "lnbcrt10n1x", "lnbc99999999999999999999m1x", "lnbc99999999999m1x", "words"} {
		if got, ok := invoiceMsats(pr); ok {
			t.Errorf("%q = %d, want refused", pr, got)
		}
	}
}

func TestForwarding_RefusesAnInvoiceForAnotherAmount(t *testing.T) {
	for _, pr := range []string{"lnbc20n1x", "lnbc10u1x", "lnbc1x", "lntb10n1x"} { // asked: 1000 msat
		address, _ := provider(t, "", `{"pr":"`+pr+`"}`)
		if got := forward(address); got.Status != "ERROR" {
			t.Errorf("%s: %+v, want refused", pr, got)
		}
	}
}

func TestSlots_LimitsPerCallerPerAddressAndInAll(t *testing.T) {
	var s slots
	var done []func()
	for i := 0; i < maxForwardings; i++ {
		address := fmt.Sprint(i / maxForwardingsPerAddress)
		caller := fmt.Sprint("caller ", i%maxForwardingsPerAddress/maxForwardingsPerCaller)
		d, ok := s.take(address, caller)
		if !ok {
			t.Fatalf("number %d refused", i)
		}
		done = append(done, d)
		if i == maxForwardingsPerCaller-1 {
			if _, ok := s.take(address, caller); ok {
				t.Error("one too many for one caller")
			}
		}
		if (i+1)%maxForwardingsPerAddress == 0 {
			if _, ok := s.take(address, "somebody else"); ok {
				t.Fatalf("one too many for address %s", address)
			}
		}
	}
	if _, ok := s.take("another", "somebody else"); ok {
		t.Error("one too many in all")
	}
	for _, d := range done {
		d()
	}
	if s.all != 0 || len(s.per) != 0 {
		t.Errorf("left over: %d in all, %d keys", s.all, len(s.per))
	}
}

// Through the real callback: a full address answers in words, at once, without
// asking the provider, and works again afterwards.
func TestLNURLPCallback_BusyAddress(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	proxy, _ := provider(t, "", `{"pr":"lnbc10u1x"}`)
	mustExec(t, db, `UPDATE address_lightning SET mode='proxy', enabled=true, proxy_address=$2 WHERE address_id=$1`, a.id, proxy)
	r := gin.New()
	r.GET("/.well-known/lnurlp/:username/callback", h.handleLNURLPCallback)
	r.TrustedPlatform = "X-Real-IP" // as newEngine
	ask := func(caller string) (got struct{ PR, Status, Reason string }) {
		w := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/.well-known/lnurlp/"+a.username+"/callback?amount=1000000", nil)
		req.Header.Set("X-Real-IP", caller)
		r.ServeHTTP(w, req)
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("%v in %s", err, w.Body)
		}
		return got
	}
	const stranger, payer = "198.51.100.1", "198.51.100.2"
	var done []func()
	for i := 0; i < maxForwardingsPerCaller; i++ {
		d, ok := h.forwardings.take(fmt.Sprint(a.id), stranger)
		if !ok {
			t.Fatal("no place at the start")
		}
		done = append(done, d)
	}
	if got := ask(stranger); got.Status != "ERROR" || !strings.Contains(got.Reason, "try again") {
		t.Errorf("busy: %+v", got)
	}
	if got := ask(payer); got.PR != "lnbc10u1x" {
		t.Errorf("another payer meanwhile: %+v, want the invoice", got)
	}
	for _, d := range done {
		d()
	}
	for i := 0; i < maxForwardingsPerAddress+1; i++ { // each one gives its place back
		if got := ask(stranger); got.PR != "lnbc10u1x" {
			t.Fatalf("payment %d afterwards: %+v, want the invoice", i+1, got)
		}
	}
}
