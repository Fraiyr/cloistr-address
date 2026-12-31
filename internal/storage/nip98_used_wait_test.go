package storage

import (
	"context"
	"testing"
	"time"
)

// Every signed request records its event, so waiting for the disk there adds
// that wait to all of them (production 2026-12-31: 250 ms at the median, up to
// 3 s, where reads took 6 ms). A trigger sees how the commit will be made.
func TestMarkNIP98EventUsed_DoesNotWaitForTheDisk(t *testing.T) {
	s, done := testStore(t)
	defer done()
	db := s.db
	ctx := context.Background()
	for _, q := range []string{
		`CREATE TABLE IF NOT EXISTS test_commit_mode (event_id text, mode text)`,
		`CREATE OR REPLACE FUNCTION test_note_commit_mode() RETURNS trigger LANGUAGE plpgsql AS $$
		 BEGIN INSERT INTO test_commit_mode VALUES (NEW.event_id, current_setting('synchronous_commit')); RETURN NULL; END $$`,
		`DROP TRIGGER IF EXISTS test_commit_mode ON nip98_used_events`,
		// Deferred: it runs at the commit, after the statement itself.
		`CREATE CONSTRAINT TRIGGER test_commit_mode AFTER INSERT ON nip98_used_events
		 DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION test_note_commit_mode()`,
	} {
		if _, err := db.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		_, _ = db.Exec(`DROP TRIGGER IF EXISTS test_commit_mode ON nip98_used_events; DROP FUNCTION IF EXISTS test_note_commit_mode(); DROP TABLE IF EXISTS test_commit_mode`)
	}()
	db.SetMaxOpenConns(1) // so that a setting left behind would be seen below

	id := randomEventID(t)
	if fresh, err := s.MarkNIP98EventUsed(ctx, id, time.Now().Add(time.Minute)); err != nil || !fresh {
		t.Fatalf("first use: %v, %v", fresh, err)
	}
	if fresh, err := s.MarkNIP98EventUsed(ctx, id, time.Now().Add(time.Minute)); err != nil || fresh {
		t.Errorf("second use: %v, %v; want refused", fresh, err)
	}
	var mode, after string
	if err := db.QueryRowContext(ctx, `SELECT mode FROM test_commit_mode WHERE event_id = $1`, id).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "off" {
		t.Errorf("the commit used synchronous_commit=%s, want off", mode)
	}
	if err := db.QueryRowContext(ctx, `SHOW synchronous_commit`).Scan(&after); err != nil || after == "off" {
		t.Errorf("afterwards the connection has synchronous_commit=%s (%v): money would be written with it", after, err)
	}
}
