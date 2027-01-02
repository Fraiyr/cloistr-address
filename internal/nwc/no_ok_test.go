package nwc

import (
	"encoding/json"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"
)

// A relay that passes the request on but never says OK: the wallet's answer is
// what counts.
func TestMakeInvoice_TheWalletsAnswerNeedsNoOK(t *testing.T) {
	c := walletClientOK(t, false, nip04Reply(t, `{"result_type":"make_invoice","result":{"invoice":"lnbc1","payment_hash":"h"}}`))
	began := time.Now()
	resp, err := makeInvoice(c, 5*time.Second)
	if err != nil || resp.Invoice != "lnbc1" {
		t.Fatalf("%v, %v, want the wallet's invoice", resp, err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("took %v: waited for the OK", took)
	}
}

// A connection lost after the request went out: nobody can answer on it any
// more, so the payer hears it now, and the request is not built a second time.
func TestMakeInvoice_ALostConnectionIsSaidAtOnce(t *testing.T) {
	var requests atomic.Int32
	c := strangeRelay(t, func(w http.ResponseWriter, r *http.Request) {
		ws, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = ws.CloseNow() }()
		for {
			_, data, err := ws.Read(r.Context())
			if err != nil {
				return
			}
			var msg []json.RawMessage
			if json.Unmarshal(data, &msg) == nil && len(msg) > 1 && string(msg[0]) == `"EVENT"` {
				requests.Add(1)
				return
			}
		}
	})
	if err := c.Connect(t.Context()); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	_, err := makeInvoice(c, 10*time.Second)
	if !errors.Is(err, nostr.ErrNoOK) {
		t.Errorf("%v, want ErrNoOK", err)
	}
	if took := time.Since(began); took > 3*time.Second {
		t.Errorf("took %v", took)
	}
	if n := requests.Load(); n != 1 {
		t.Errorf("%d requests, want 1", n)
	}
}

// An answer that came together with the error, or was still being read then,
// counts. Without one the error stays.
func TestOrLateResponse(t *testing.T) {
	want, lost := &NWCResponse{ResultType: "make_invoice"}, errors.New("connection lost")
	for name, early := range map[string]bool{"already there": true, "still being read": false} {
		respChan := make(chan *NWCResponse, 1)
		if early {
			respChan <- want
		}
		got, err := orLateResponse(respChan, lost, func() {
			if !early {
				respChan <- want
			}
		})
		if got != want || err != nil {
			t.Errorf("%s: %v, %v, want the response", name, got, err)
		}
	}
	if got, err := orLateResponse(make(chan *NWCResponse, 1), lost, func() {}); got != nil || err != lost {
		t.Errorf("no answer: %v, %v, want the error", got, err)
	}
}
