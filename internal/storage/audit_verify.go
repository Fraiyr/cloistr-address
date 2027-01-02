package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"github.com/lib/pq"
)

// ErrNoAuditVerify: the database has not got audit_log_hash() yet. It belongs to
// postgres and comes with the base schema, not with Me's migrations.
var ErrNoAuditVerify = errors.New("audit_log_hash is missing")

// AuditReport is what a walk along the audit chain found.
type AuditReport struct {
	OK       bool           `json:"ok"`
	Entries  int64          `json:"entries"`
	Before   int64          `json:"before_chain"` // written before there was a chain: not protected
	Version1 int64          `json:"version_1"`    // the hash leaves out subject, metadata, IP and browser
	Forks    int64          `json:"forks"`        // version 1 only: two written at once, no sign of a change
	LastID   int64          `json:"last_id"`      // to compare with later: entries taken off the end leave no other trace
	LastHash string         `json:"last_hash"`
	Problems []AuditProblem `json:"problems"` // the first 50
}

// AuditProblem is an entry that is not as it was written.
type AuditProblem struct {
	ID      int64  `json:"id"`
	Problem string `json:"problem"`
}

// AuditTip is the newest entry at some time.
type AuditTip struct {
	ID   int64
	Hash string
}

// VerifyAudit walks the whole chain. An entry noted earlier must still be there:
// entries taken off the end break no link.
func (s *Storage) VerifyAudit(ctx context.Context, noted ...AuditTip) (*AuditReport, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, fmt.Errorf("verify audit: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	// Services may create functions and operators in public. Only PostgreSQL's own
	// are used here: a planted lag() could hide entries that were taken out.
	if _, err := tx.ExecContext(ctx, `SET LOCAL search_path = pg_catalog, pg_temp`); err != nil {
		return nil, fmt.Errorf("verify audit: %w", err)
	}
	rows, err := tx.QueryContext(ctx, `
		SELECT a.id, a.hash_version IS NULL, a.entry_hash, public.audit_log_hash(a) IS NOT DISTINCT FROM a.entry_hash,
		       a.prev_hash IS NOT DISTINCT FROM lag(a.entry_hash) OVER (ORDER BY a.id),
		       EXISTS (SELECT 1 FROM public.audit_log p WHERE p.entry_hash = a.prev_hash)
		FROM public.audit_log a ORDER BY a.id`)
	var pe *pq.Error
	if errors.As(err, &pe) && (pe.Code == "42883" || pe.Code == "42703") { // no such function, no such column
		return nil, fmt.Errorf("%w: %w", ErrNoAuditVerify, err)
	}
	if err != nil {
		return nil, fmt.Errorf("verify audit: %w", err)
	}
	defer func() { _ = rows.Close() }()

	r := &AuditReport{Problems: []AuditProblem{}}
	bad, newer := 0, false
	missing := map[AuditTip]bool{}
	for _, tip := range noted {
		missing[tip] = true
	}
	for rows.Next() {
		var id int64
		var old, unchanged, follows, known bool
		var hash sql.NullString
		if err := rows.Scan(&id, &old, &hash, &unchanged, &follows, &known); err != nil {
			return nil, err
		}
		r.Entries++
		problem := ""
		switch {
		case !hash.Valid && r.LastHash == "":
			r.Before++
			continue
		case !hash.Valid:
			problem = "has no hash, though earlier ones do"
		case !unchanged:
			problem = "was changed after it was written"
		case old && newer:
			problem = "claims the old hash version after entries with the new one"
		case !follows && old && known:
			r.Forks++
		case !follows:
			problem = "does not follow the one before it: entries were taken out or put in"
		}
		if old {
			r.Version1++
		} else {
			newer = true
		}
		if problem != "" {
			if bad++; bad <= 50 {
				r.Problems = append(r.Problems, AuditProblem{ID: id, Problem: problem})
			}
		}
		if hash.Valid {
			r.LastID, r.LastHash = id, hash.String
			delete(missing, AuditTip{id, hash.String})
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("verify audit: %w", err)
	}
	for tip := range missing {
		bad++
		r.Problems = append(r.Problems, AuditProblem{ID: tip.ID, Problem: "was the newest entry at an earlier check and is gone, or is another one now"})
	}
	r.OK = bad == 0
	return r, nil
}
