package storage

import (
	"context"
	"errors"
	"testing"
	"time"
)

// An entry does not wait for ever for the one before it, and the action is not
// done without it. On a database of its own: the lock would hold up other tests.
func TestAuditBusy_TheActionIsGivenUp(t *testing.T) {
	s, exec := mixedChain(t)
	exec(`CREATE TABLE users (pubkey CHAR(64) PRIMARY KEY, enabled BOOLEAN DEFAULT TRUE, is_platform_admin BOOLEAN DEFAULT FALSE, updated_at TIMESTAMPTZ)`)
	pk := randPubkey(t)
	suspend := func() error {
		return s.SetUserEnabled(context.Background(), randPubkey(t), "sig", pk, false, "x")
	}
	holder, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Rollback() }()
	if _, err := holder.Exec(`INSERT INTO audit_log (table_name, action) VALUES ('t', 'slow')`); err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	err = suspend()
	if took := time.Since(began); !errors.Is(err, ErrAuditBusy) || !errors.Is(err, ErrAudit) || took < 4*time.Second || took > 15*time.Second {
		t.Errorf("%v after %s, want ErrAuditBusy after 5 s", err, took)
	}
	var n int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n); err != nil || n != 0 {
		t.Errorf("%d rows (%v): something was done without an entry", n, err)
	}
	if err := holder.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := suspend(); err != nil {
		t.Errorf("afterwards: %v", err)
	}
	if r, problems := verify(t, s); !r.OK {
		t.Error(problems)
	}
}
