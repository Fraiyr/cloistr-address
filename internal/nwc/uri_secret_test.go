package nwc

import (
	"errors"
	"strings"
	"testing"

	"github.com/nbd-wtf/go-nostr"
)

// A secret that no key can be is refused when the wallet is saved, and the error
// does not repeat it.
func TestParseConnectionURI_TheSecretMustBeAKey(t *testing.T) {
	uri := func(secret string) string {
		return "nostr+walletconnect://" + strings.Repeat("a", 64) + "?relay=wss://relay.example.com&secret=" + secret
	}
	if _, err := ParseConnectionURI(uri(nostr.GeneratePrivateKey())); err != nil {
		t.Fatal(err)
	}
	for what, secret := range map[string]string{"not hex": strings.Repeat("z", 64), "zero": strings.Repeat("0", 64), "too large": strings.Repeat("f", 64), "short": "01"} {
		if _, err := ParseConnectionURI(uri(secret)); !errors.Is(err, ErrInvalidURI) || strings.Contains(err.Error(), secret) {
			t.Errorf("%s: %v, want ErrInvalidURI without the secret", what, err)
		}
	}
}
