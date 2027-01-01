// Package logsafe is the one door every log line of this service goes through.
//
// The rule (architecture/development-philosophy.md): a line never holds a
// secret, a person's name or address, a whole public key or a whole request.
// It is enforced here and not where lines are written, because one forgotten
// place is enough to break it, and because error texts come from libraries and
// foreign servers that know nothing of it.
package logsafe

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"regexp"
	"strings"
)

// maxText is how much of one text is kept. Foreign servers answer with pages.
const maxText = 1000

// dropped attributes are never written, whatever they hold: who somebody is,
// where they are, what they wrote, or what proves who they are.
var dropped = map[string]bool{
	"username": true, "name": true, "display_name": true, "subject": true, "recipient": true,
	"lightning_address": true, "proxy_address": true, "email": true, "address": true,
	"relay": true, "url": true, "path": true, "query": true, "body": true, "comment": true,
	"signature": true, "token": true, "cookie": true, "authorization": true, "password": true, "secret": true,
	"user_agent": true, "referer": true, "claimed_x_real_ip": true,
}

// addrs attributes hold an internet address, written as its network only.
var addrs = map[string]bool{"client_net": true, "peer_net": true}

var masks = []struct {
	find *regexp.Regexp
	with func(string) string
}{
	// Any address with a scheme: the host stays, since it says what failed.
	{regexp.MustCompile(`\b[a-zA-Z][a-zA-Z0-9+.-]*://[^\s"'<>]+`), maskURL},
	// Signed headers and sign-in tokens.
	{regexp.MustCompile(`(?i)\b(bearer|nostr|token|basic)\s+[A-Za-z0-9+/_=.-]{16,}`), func(s string) string { return s[:strings.IndexAny(s, " \t\n\f\r")] + " <secret>" }},
	{regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]+\.?[A-Za-z0-9_-]*`), fixed("<token>")},
	{regexp.MustCompile(`(?i)\b(password|passwd|secret|api_?key|cookie)(["']?\s*[=:]\s*["']?)[^\s"',;&]+`), func(s string) string { return s[:strings.IndexAny(s, "=:")+1] + "<secret>" }},
	// name@example.com, and bare Lightning invoices, npub, nsec and the like.
	{regexp.MustCompile(`[\p{L}\p{N}._%+-]+@[\p{L}\p{N}.-]+`), fixed("<address>")},
	{regexp.MustCompile(`(?i)\b(nsec|ncryptsec)1[a-z0-9]+`), fixed("<secret>")},
	{regexp.MustCompile(`(?i)\b(npub|nprofile|nevent|note|naddr|lnbc|lntb|lnurl)1?[a-z0-9]{12,}`), func(s string) string { return s[:8] + "..." }},
	// Keys, event ids, file hashes, signatures.
	{regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`), func(s string) string { return s[:8] + "..." }},
	// What a database quotes back: Key (username)=(alice).
	{regexp.MustCompile(`\)=\([^)]*\)`), fixed(")=(...)")},
	{regexp.MustCompile(`\b\d{1,3}(\.\d{1,3}){3}\b`), Network},
	{regexp.MustCompile(`\[?\b[0-9a-fA-F]{1,4}(:[0-9a-fA-F]{0,4}){3,7}\b\]?`), Network},
}

func fixed(to string) func(string) string { return func(string) string { return to } }

func maskURL(s string) string {
	scheme, rest, _ := strings.Cut(s, "://")
	switch strings.ToLower(scheme) {
	case "http", "https", "ws", "wss":
	default: // bunker, nostr+walletconnect, postgres: the host itself can be a key, and a secret follows
		return scheme + "://..."
	}
	host, _, more := strings.Cut(rest, "/")
	if i := strings.IndexAny(host, "?#"); i >= 0 {
		host, more = host[:i], true
	}
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = host[i+1:]
	}
	if more {
		host += "/..."
	}
	return scheme + "://" + host
}

// Network is the network an internet address belongs to (/24, or /48 for
// IPv6), which is all a line may hold. Anything else comes back as "".
func Network(s string) string {
	a, err := netip.ParseAddr(strings.Trim(s, "[]"))
	if err != nil {
		return ""
	}
	a = a.Unmap().WithZone("")
	bits := 48
	if a.Is4() {
		bits = 24
	}
	p, err := a.Prefix(bits)
	if err != nil {
		return ""
	}
	return p.String()
}

// unreadable stands for what made the cleaning itself fail: writing a line must
// never take the service down.
const unreadable = "(left out: could not be read)"

// Text is s as a line may hold it.
func Text(s string) (out string) {
	defer func() {
		if recover() != nil {
			out = unreadable
		}
	}()
	for _, m := range masks {
		s = m.find.ReplaceAllStringFunc(s, m.with)
	}
	if len(s) > maxText {
		s = strings.ToValidUTF8(s[:maxText], "") + "... (cut)"
	}
	return s
}

// New is the service's log handler: JSON lines at level and above, each of
// them cleaned.
func New(w io.Writer, level slog.Leveler) slog.Handler {
	return handler{slog.NewJSONHandler(w, &slog.HandlerOptions{Level: level})}
}

// Level reads LOG_LEVEL (debug, info, warn, error). Anything else is info.
func Level(s string) slog.Level {
	var l slog.Level
	if s == "" || l.UnmarshalText([]byte(s)) != nil {
		return slog.LevelInfo
	}
	return l
}

type handler struct{ next slog.Handler }

func (h handler) Enabled(ctx context.Context, l slog.Level) bool { return h.next.Enabled(ctx, l) }

func (h handler) Handle(ctx context.Context, r slog.Record) error {
	out := slog.NewRecord(r.Time, r.Level, Text(r.Message), r.PC)
	r.Attrs(func(a slog.Attr) bool {
		if a, ok := clean(a); ok {
			out.AddAttrs(a)
		}
		return true
	})
	return h.next.Handle(ctx, out)
}

func (h handler) WithAttrs(as []slog.Attr) slog.Handler {
	return handler{h.next.WithAttrs(cleanAll(as))}
}

func (h handler) WithGroup(name string) slog.Handler { return handler{h.next.WithGroup(name)} }

func cleanAll(as []slog.Attr) []slog.Attr {
	out := make([]slog.Attr, 0, len(as))
	for _, a := range as {
		if a, ok := clean(a); ok {
			out = append(out, a)
		}
	}
	return out
}

func clean(a slog.Attr) (out slog.Attr, ok bool) {
	if dropped[strings.ToLower(a.Key)] {
		return a, false
	}
	defer func() {
		if recover() != nil {
			out, ok = slog.String(a.Key, unreadable), true
		}
	}()
	v := a.Value.Resolve()
	switch v.Kind() {
	case slog.KindBool, slog.KindInt64, slog.KindUint64, slog.KindFloat64, slog.KindDuration, slog.KindTime:
		return slog.Attr{Key: a.Key, Value: v}, true
	case slog.KindGroup:
		return slog.Attr{Key: a.Key, Value: slog.GroupValue(cleanAll(v.Group())...)}, true
	case slog.KindString:
		if addrs[a.Key] {
			return slog.String(a.Key, Network(v.String())), true
		}
		return slog.String(a.Key, Text(v.String())), true
	}
	// Errors, pointers, maps and structs: as text, so that nothing inside them
	// escapes the masks.
	return slog.String(a.Key, Text(fmt.Sprint(v.Any()))), true
}
