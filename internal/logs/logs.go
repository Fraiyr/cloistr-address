// Package logs is how this service writes its log: through the shared logsafe,
// which leaves out or shortens whatever says something about a person. The
// service, the migrations and the tests all use this one setup.
package logs

import (
	"io"
	"log/slog"
	"os"

	"git.aegis-hq.xyz/coldforge/cloistr-common/logsafe"
)

// New is the handler. Order numbers (ord_...) stay whole: support needs them,
// and they open nothing and name nobody.
func New(w io.Writer, level slog.Leveler) slog.Handler {
	return logsafe.KeepIDs(logsafe.New(w, level), "ord")
}

// Setup makes it the default logger, at LOG_LEVEL.
func Setup() {
	level, err := logsafe.Level(os.Getenv("LOG_LEVEL"))
	slog.SetDefault(slog.New(New(os.Stdout, level)))
	if err != nil {
		slog.Warn("log level not understood", "error", err)
	}
}
