package storage

import (
	"context"
	"fmt"
	"time"
)

// MarkNIP98EventUsed records an accepted NIP-98 event id until expires
// (migration 017). It returns false when the id was already recorded; of
// concurrent calls for one id, exactly one gets true.
//
// The commit does not wait for the disk (synchronous_commit off, for this one
// statement): every signed request comes through here, and the wait was most
// of its time. Others see the record at once. What a crash of the database
// can lose is the last moment's records, less than a second of them; using
// one of those events again would need the header itself, within its 60 s.
//
// That is safe only while the action the header asks for commits the normal
// way in this same database: the log is written in order, so a crash can lose
// this record only together with the action. An action with an effect OUTSIDE
// (a payout, a publish) must first save something here the normal way.
func (s *Storage) MarkNIP98EventUsed(ctx context.Context, eventID string, expires time.Time) (bool, error) {
	res, err := s.db.ExecContext(ctx, `
		WITH nowait AS (SELECT set_config('synchronous_commit', 'off', true))
		INSERT INTO nip98_used_events (event_id, expires_at)
		SELECT $1, $2::timestamptz FROM nowait
		ON CONFLICT (event_id) DO NOTHING
	`, eventID, expires)
	if err != nil {
		return false, fmt.Errorf("record nip98 event: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, fmt.Errorf("record nip98 event: %w", err)
	}
	return n == 1, nil
}

// PruneNIP98Events deletes the records of events past their expiry; such an
// event fails the time check anyway.
func (s *Storage) PruneNIP98Events(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, `DELETE FROM nip98_used_events WHERE expires_at < NOW()`)
	if err != nil {
		return 0, fmt.Errorf("prune nip98 events: %w", err)
	}
	return res.RowsAffected()
}
