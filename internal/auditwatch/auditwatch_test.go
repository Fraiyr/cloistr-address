package auditwatch

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"git.aegis-hq.xyz/coldforge/cloistr-me/internal/storage"
)

type fake struct {
	report *storage.AuditReport
	err    error
	asked  []storage.AuditTip
}

func (f *fake) VerifyAudit(_ context.Context, noted ...storage.AuditTip) (*storage.AuditReport, error) {
	f.asked = noted
	return f.report, f.err
}

// figures reads the gauges by name; absent ones are left out.
func figures(t *testing.T) map[string]float64 {
	t.Helper()
	all, err := prometheus.DefaultGatherer.Gather()
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, f := range all {
		if name, ok := strings.CutPrefix(f.GetName(), "cloistr_address_audit_"); ok {
			got[name] = f.GetMetric()[0].GetGauge().GetValue()
		}
	}
	return got
}

func TestCheck(t *testing.T) {
	var log bytes.Buffer
	before := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(before) })
	f := &fake{}
	w := New(f)
	check := func(r *storage.AuditReport, err error, line string) {
		t.Helper()
		log.Reset()
		f.report, f.err = r, err
		w.Check(t.Context())
		if !strings.Contains(log.String(), line) || strings.Count(log.String(), "\n") != 1 {
			t.Errorf("log %q, want one line with %q", log.String(), line)
		}
	}

	check(nil, storage.ErrNoAuditVerify, "level=INFO")
	check(nil, errors.New("away"), "level=WARN")
	if got := figures(t); len(got) != 0 {
		t.Errorf("figures before any check: %v; they would look like a broken record", got)
	}
	check(&storage.AuditReport{OK: true, Entries: 3, LastID: 7, LastHash: "aa"}, nil, `"audit chain: ok" entries=3 last_id=7 last_hash=aa`)
	if got := figures(t); got["chain_ok"] != 1 || got["last_id"] != 7 || got["checked_timestamp_seconds"] == 0 {
		t.Errorf("%v", got)
	}
	tip := []storage.AuditTip{{ID: 7, Hash: "aa"}}
	for range 2 { // and it goes on failing: the good note is kept
		check(&storage.AuditReport{LastID: 5, LastHash: "bb", Problems: []storage.AuditProblem{{ID: 7, Problem: "gone"}}}, nil, "level=ERROR")
		if got := figures(t); !slices.Equal(f.asked, tip) || got["chain_ok"] != 0 || got["last_id"] != 5 {
			t.Errorf("asked %v, figures %v", f.asked, got)
		}
	}
}
