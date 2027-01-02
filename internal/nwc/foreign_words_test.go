package nwc

import (
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/nbd-wtf/go-nostr"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/outbound"
)

// A wallet and its relay belong to strangers, and what they write can name a
// person: of a refusal only the codes the protocol defines reach an error.
func TestMakeInvoice_KeepsOnlyTheWalletsCode(t *testing.T) {
	for code, want := range map[string]string{"QUOTA_EXCEEDED": "QUOTA_EXCEEDED", "ANNA_MUELLER": "unknown code"} {
		c := walletClient(t, nip04Reply(t, `{"error":{"code":"`+code+`","message":"anna mueller is out of money"}}`))
		_, err := makeInvoice(c, 5*time.Second)
		if !errors.Is(err, ErrWalletError) || !strings.Contains(err.Error(), want) || strings.Contains(strings.ToLower(err.Error()), "anna") {
			t.Errorf("%s: %v, want ErrWalletError with %q only", code, err, want)
		}
	}
}

// strangeRelay is a client, not yet connected, whose relay is h.
func strangeRelay(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	pk, _ := nostr.GetPublicKey(nostr.GeneratePrivateKey())
	c, err := NewClient(ConnectionConfig{WalletPubkey: pk, RelayURL: "ws" + strings.TrimPrefix(srv.URL, "http"), Secret: nostr.GeneratePrivateKey()})
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	c.http = outbound.NewTestWebSocketClient(func(netip.AddrPort) bool { return true }, roots)
	t.Cleanup(c.Close)
	return c
}

func TestRelay_ItsWordsReachNoErrorAndNoLine(t *testing.T) {
	var lines bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&lines, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(prev) })

	for reason, want := range map[string]string{"blocked: anna may not write": "blocked", "anna: go away": "no known reason"} {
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
				var ev nostr.Event
				if json.Unmarshal(data, &msg) != nil || len(msg) < 2 || string(msg[0]) != `"EVENT"` || json.Unmarshal(msg[1], &ev) != nil {
					continue
				}
				for _, answer := range [][]any{{"NOTICE", "anna was here"}, {"OK", ev.ID, false, reason}} {
					b, _ := json.Marshal(answer)
					_ = ws.Write(r.Context(), websocket.MessageText, b)
				}
			}
		})
		if err := c.Connect(context.Background()); err != nil {
			t.Fatal(err)
		}
		_, err := makeInvoice(c, 5*time.Second)
		if err == nil || !strings.Contains(err.Error(), want) || strings.Contains(err.Error(), "anna") {
			t.Errorf("%q: %v, want a refusal with %q only", reason, err, want)
		}
		c.Close()
	}
	if strings.Contains(lines.String(), "anna") {
		t.Errorf("the relay's words are in a line: %s", lines.String())
	}
}

func TestConnect_KeepsNothingOfABadHandshake(t *testing.T) {
	for what, c := range map[string]struct {
		h    http.HandlerFunc
		want string
	}{
		"strange header": {func(w http.ResponseWriter, _ *http.Request) {
			conn, _, err := w.(http.Hijacker).Hijack()
			if err != nil {
				return
			}
			_, _ = conn.Write([]byte("HTTP/1.1 101 Switching Protocols\r\nConnection: Upgrade\r\nUpgrade: anna\r\n\r\n"))
			_ = conn.Close()
		}, "did not open a WebSocket"},
		"no such page": {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "anna", http.StatusNotFound) }, "404"},
	} {
		err := strangeRelay(t, c.h).Connect(context.Background())
		if err == nil || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "anna") {
			t.Errorf("%s: %v, want %q and nothing of the answer", what, err, c.want)
		}
	}
}
