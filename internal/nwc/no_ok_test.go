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

// A connection lost after the request went out, before the relay's OK or after
// it: nobody can answer on it any more, so the payer hears it now, and the
// request is not built a second time.
func TestMakeInvoice_ALostConnectionIsSaidAtOnce(t *testing.T) {
	for name, saysOK := range map[string]bool{"before the OK": false, "after the OK": true} {
		t.Run(name, func(t *testing.T) {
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
					if json.Unmarshal(data, &msg) != nil || len(msg) < 2 || string(msg[0]) != `"EVENT"` {
						continue
					}
					requests.Add(1)
					if saysOK {
						var req nostr.Event
						_ = json.Unmarshal(msg[1], &req)
						b, _ := json.Marshal([]any{"OK", req.ID, true, ""})
						_ = ws.Write(r.Context(), websocket.MessageText, b)
						time.Sleep(100 * time.Millisecond) // the OK is taken first
					}
					return
				}
			})
			if err := c.Connect(t.Context()); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			_, err := makeInvoice(c, 10*time.Second)
			if !errors.Is(err, ErrNoResponse) {
				t.Errorf("%v, want ErrNoResponse", err)
			}
			if took := time.Since(began); took > 3*time.Second {
				t.Errorf("took %v", took)
			}
			if n := requests.Load(); n != 1 {
				t.Errorf("%d requests, want 1", n)
			}
		})
	}
}

// The relay hangs up right behind the wallet's answer and never says OK, so
// Publish fails with ErrNoOK: the invoice came, and counts.
func TestMakeInvoice_AnAnswerBeforeTheHangUpCounts(t *testing.T) {
	const tries = 200
	reply := nip04Reply(t, `{"result_type":"make_invoice","result":{"invoice":"lnbc1","payment_hash":"h"}}`)
	lost := 0
	for range tries {
		walletSK := nostr.GeneratePrivateKey()
		c := strangeRelay(t, func(w http.ResponseWriter, r *http.Request) {
			ws, err := websocket.Accept(w, r, nil)
			if err != nil {
				return
			}
			defer func() { _ = ws.CloseNow() }()
			var subID string
			for {
				_, data, err := ws.Read(r.Context())
				if err != nil {
					return
				}
				var msg []json.RawMessage
				if json.Unmarshal(data, &msg) != nil || len(msg) < 2 {
					continue
				}
				switch string(msg[0]) {
				case `"REQ"`:
					_ = json.Unmarshal(msg[1], &subID)
				case `"EVENT"`:
					var req nostr.Event
					_ = json.Unmarshal(msg[1], &req)
					resp := nostr.Event{
						Kind: KindNWCResponse, CreatedAt: nostr.Now(), Content: reply(walletSK, req.PubKey),
						Tags: nostr.Tags{{"p", req.PubKey}, {"e", req.ID}},
					}
					_ = resp.Sign(walletSK)
					b, _ := json.Marshal([]any{"EVENT", subID, resp})
					_ = ws.Write(r.Context(), websocket.MessageText, b)
					return
				}
			}
		})
		c.config.WalletPubkey, _ = nostr.GetPublicKey(walletSK)
		if err := c.Connect(t.Context()); err != nil {
			t.Fatal(err)
		}
		resp, err := makeInvoice(c, 10*time.Second)
		switch {
		case errors.Is(err, ErrNoResponse):
			lost++
		case err != nil || resp.Invoice != "lnbc1":
			t.Fatalf("%v, %v, want the wallet's invoice", resp, err)
		}
		c.Close()
	}
	if lost > 0 {
		t.Errorf("%d of %d invoices that came were reported as failed", lost, tries)
	}
}
