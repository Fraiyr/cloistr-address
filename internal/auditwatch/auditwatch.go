// Package auditwatch checks the admin record from time to time and notes its
// newest entry in the service log: kept elsewhere, it shows when entries were
// taken off the end, which the record itself cannot.
//
// The note a process holds ends with it: after a restart a record cut at its end
// reads as whole again, and its last id rises with the next entry. The proof is to
// compare with the lines kept outside: an id noted there must still be in the
// record, with that hash.
package auditwatch

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/metrics"
	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

type record interface {
	VerifyAudit(ctx context.Context, noted ...storage.AuditTip) (*storage.AuditReport, error)
}

// Watch remembers the newest entry it has seen.
type Watch struct {
	record   record
	noted    []storage.AuditTip // none or one
	register sync.Once
}

func New(r record) *Watch { return &Watch{record: r} }

// Check checks the record once. Once it has failed it keeps the last good note, so
// that it goes on failing until somebody has looked.
func (w *Watch) Check(ctx context.Context) {
	// One read, without the lock that writers wait for; never long.
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	r, err := w.record.VerifyAudit(ctx, w.noted...)
	if errors.Is(err, storage.ErrNoAuditVerify) {
		slog.Info("audit chain: not checked, the database has no function for it yet")
		return
	}
	if err != nil {
		slog.Warn("audit chain: could not be checked", "error", err)
		return
	}
	w.register.Do(func() {
		prometheus.MustRegister(metrics.AuditChainOK, metrics.AuditLastID, metrics.AuditChecked)
	})
	metrics.AuditLastID.Set(float64(r.LastID))
	metrics.AuditChecked.SetToCurrentTime()
	note := []any{"entries", r.Entries, "last_id", r.LastID, "last_hash", r.LastHash}
	if !r.OK {
		metrics.AuditChainOK.Set(0)
		slog.Error("audit chain: NOT as it was written", append(note, "problems", r.Problems)...)
		return
	}
	metrics.AuditChainOK.Set(1)
	slog.Info("audit chain: ok", note...)
	if r.LastHash != "" {
		w.noted = []storage.AuditTip{{ID: r.LastID, Hash: r.LastHash}}
	}
}
