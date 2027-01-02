package api

import (
	"crypto/x509"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/btcpay"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/crypto"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/nwc"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/outbound"
)

// A wallet that never answers, or a relay that never does: the payer gets Me's
// own answer before the gateway gives up, and the failure is recorded.
func TestNWC_ASilentWalletGetsThePayerAnAnswer(t *testing.T) {
	h, db := pgHandler(t)
	enc, err := crypto.NewEncryptor(randHex(t, 32))
	if err != nil {
		t.Fatal(err)
	}
	h.nwcEncryptor = enc

	asked := make(chan struct{}, 2) // the wallet was sent a request
	relay := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/mute" { // takes the connection, never opens the WebSocket
			<-r.Context().Done()
			return
		}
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
			var ev nostr.Event
			if json.Unmarshal(data, &msg) != nil || len(msg) < 2 || string(msg[0]) != `"EVENT"` || json.Unmarshal(msg[1], &ev) != nil {
				continue
			}
			asked <- struct{}{}
			b, _ := json.Marshal([]any{"OK", ev.ID, true, ""})
			_ = ws.Write(r.Context(), websocket.MessageText, b)
		}
	}))
	t.Cleanup(relay.Close)
	roots := x509.NewCertPool()
	roots.AddCert(relay.Certificate())
	was := nwc.RelayHTTP
	nwc.RelayHTTP = outbound.NewTestWebSocketClient(func(netip.AddrPort) bool { return true }, roots)
	t.Cleanup(func() { nwc.RelayHTTP = was })

	me := httptest.NewUnstartedServer(h.Router())
	me.Config.WriteTimeout = btcpay.PurchaseCallBudget + 2*time.Second // as cmd/address
	me.Start()
	t.Cleanup(me.Close)

	for path, want := range map[string]struct{ reason, recorded string }{
		"/silent": {"Failed to generate invoice from wallet", nwc.ErrTimeout.Error()},
		"/mute":   {"Failed to connect to wallet relay", "relay"},
	} {
		t.Run(strings.TrimPrefix(path, "/"), func(t *testing.T) {
			t.Parallel()
			a := addressWithWallet(t, h, db)
			secret, err := enc.Encrypt(nostr.GeneratePrivateKey())
			if err != nil {
				t.Fatal(err)
			}
			walletPK, _ := nostr.GetPublicKey(nostr.GeneratePrivateKey())
			mustExec(t, db, `UPDATE address_lightning SET mode = 'nwc', proxy_address = NULL,
				nwc_relay_url = $2, nwc_wallet_pubkey = $3, nwc_secret_encrypted = $4 WHERE address_id = $1`,
				a.id, "ws"+strings.TrimPrefix(relay.URL, "http")+path, walletPK, secret)

			began := time.Now()
			client := &http.Client{Timeout: btcpay.RouteTimeout}
			resp, err := client.Get(me.URL + "/.well-known/lnurlp/" + a.username + "/callback?amount=1000000")
			if err != nil {
				t.Fatalf("no answer after %v: %v", time.Since(began), err)
			}
			defer func() { _ = resp.Body.Close() }()
			var got LNURLErrorResponse
			if err := json.NewDecoder(resp.Body).Decode(&got); err != nil || got.Status != "ERROR" || got.Reason != want.reason {
				t.Errorf("%d %+v %v, want the reason %q", resp.StatusCode, got, err, want.reason)
			}
			if took := time.Since(began); took > walletTime+2*time.Second {
				t.Errorf("took %v, want about %v", took, walletTime)
			}
			var recorded string
			var count int
			if err := db.QueryRow(`SELECT COALESCE(nwc_last_error, ''), COALESCE(nwc_error_count, 0) FROM address_lightning WHERE address_id = $1`,
				a.id).Scan(&recorded, &count); err != nil {
				t.Fatal(err)
			}
			if count != 1 || !strings.Contains(recorded, want.recorded) {
				t.Errorf("recorded %d times, %q, want once with %q", count, recorded, want.recorded)
			}
			if path == "/silent" && len(asked) != 1 {
				t.Errorf("the wallet was asked %d times, want once", len(asked))
			}
		})
	}
}
