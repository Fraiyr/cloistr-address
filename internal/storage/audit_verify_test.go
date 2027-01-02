package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

// The chain as it was before version 2, as production has it.
const chainOne = `
CREATE TABLE audit_log (id SERIAL PRIMARY KEY, table_name VARCHAR(50) NOT NULL, record_id TEXT, action VARCHAR(50) NOT NULL,
	actor_pubkey CHAR(64), actor_type VARCHAR(20) NOT NULL DEFAULT 'user', created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
	old_values JSONB, new_values JSONB, metadata JSONB, ip_address INET, user_agent TEXT, signature TEXT, subject_pubkey CHAR(64),
	prev_hash TEXT, entry_hash TEXT);
CREATE FUNCTION audit_log_chain() RETURNS TRIGGER AS $$
DECLARE tip TEXT; payload TEXT;
BEGIN
	PERFORM pg_advisory_xact_lock(hashtext('audit_log_chain'));
	SELECT entry_hash INTO tip FROM audit_log WHERE entry_hash IS NOT NULL ORDER BY id DESC LIMIT 1;
	NEW.prev_hash := tip;
	payload := coalesce(NEW.prev_hash, '') || '|' || coalesce(NEW.table_name, '') || '|' || coalesce(NEW.record_id, '')
		|| '|' || coalesce(NEW.action, '') || '|' || coalesce(NEW.actor_pubkey, '') || '|' || coalesce(NEW.actor_type, '')
		|| '|' || coalesce(NEW.old_values::text, '') || '|' || coalesce(NEW.new_values::text, '') || '|' || coalesce(NEW.signature, '')
		|| '|' || coalesce(to_char(NEW.created_at, 'YYYY-MM-DD"T"HH24:MI:SS.US"Z"'), '');
	NEW.entry_hash := encode(public.digest(payload, 'sha256'), 'hex');
	RETURN NEW;
END; $$ LANGUAGE plpgsql;
CREATE TRIGGER trg_audit_log_chain BEFORE INSERT ON audit_log FOR EACH ROW EXECUTE FUNCTION audit_log_chain();`

// ownChain is a store on a database of its own: these tests change and remove
// entries, which must not touch the chain the other tests write to.
func ownChain(t *testing.T) (*Storage, func(q string, args ...any)) {
	t.Helper()
	shared, done := testStore(t)
	t.Cleanup(done)
	name := "chain_" + randPubkey(t)[:12]
	if _, err := shared.db.Exec(`CREATE DATABASE ` + name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = shared.db.Exec(`DROP DATABASE ` + name) })
	u, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	db, err := sql.Open("postgres", u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Exec(q, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`CREATE EXTENSION pgcrypto`)
	exec(chainOne)
	return NewWithDB(db), exec
}

// chainTwo is the block that Atlas installs, read from the test schema.
func chainTwo(t *testing.T) string {
	t.Helper()
	b, err := os.ReadFile("../../db/test_schema.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, rest, ok := strings.Cut(string(b), "-- BEGIN audit chain")
	block, _, ok2 := strings.Cut(rest, "-- END audit chain")
	if !ok || !ok2 {
		t.Fatal("no audit chain block in db/test_schema.sql")
	}
	return "-- " + block
}

func record(t *testing.T, s *Storage, actions ...string) {
	t.Helper()
	for _, a := range actions {
		if err := s.LogAdminAudit(context.Background(), AuditEntry{TableName: "t", RecordID: "r|" + a, Action: a, ActorPubkey: randPubkey(t),
			SubjectPubkey: randPubkey(t), NewValues: map[string]any{"b": 1, "a": "ü|"}, Metadata: map[string]any{"reason": "why", "none": nil}, Signature: "sig"}); err != nil {
			t.Fatal(err)
		}
	}
}

func verify(t *testing.T, s *Storage) (*AuditReport, string) {
	t.Helper()
	r, err := s.VerifyAudit(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var p []string
	for _, x := range r.Problems {
		p = append(p, fmt.Sprintf("%d %s", x.ID, x.Problem))
	}
	return r, strings.Join(p, "; ")
}

// Entries 1 and 2 are written the old way, 3 to 5 the new one.
func mixedChain(t *testing.T) (*Storage, func(q string, args ...any)) {
	s, exec := ownChain(t)
	record(t, s, "one", "two")
	exec(chainTwo(t))
	exec(chainTwo(t)) // Atlas runs it on every deployment
	record(t, s, "three", "four", "five")
	return s, exec
}

func TestVerifyAudit_OldAndNewEntriesVerify(t *testing.T) {
	s, exec := mixedChain(t)
	r, problems := verify(t, s)
	if !r.OK || problems != "" || r.Entries != 5 || r.Version1 != 2 || r.Forks != 0 || r.LastID != 8 || len(r.LastHash) != 64 {
		t.Errorf("%+v", r)
	}
	// Neither another time zone nor a new column makes honest entries look changed.
	exec(`ALTER TABLE audit_log ADD COLUMN later TEXT`)
	s.db.SetMaxOpenConns(1) // the one that is in Tokyo
	exec(`SET timezone TO 'Asia/Tokyo'`)
	record(t, s, "six")
	if r, problems := verify(t, s); !r.OK || r.Entries != 6 {
		t.Errorf("after a new column, from Tokyo: %s", problems)
	}
}

// Every column of a new entry is covered: none can be changed unseen.
func TestVerifyAudit_FindsAChangeInEveryColumn(t *testing.T) {
	s, _ := mixedChain(t)
	rows, err := s.db.Query(`SELECT column_name, data_type FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = 'audit_log'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	columns := 0
	for rows.Next() {
		var name, kind string
		if err := rows.Scan(&name, &kind); err != nil {
			t.Fatal(err)
		}
		columns++
		value := map[string]string{"jsonb": `'{"x":1}'`, "inet": `'10.0.0.1'`, "timestamp with time zone": `created_at + interval '1 microsecond'`,
			"integer": `-1`, "smallint": `3`}[kind]
		if value == "" {
			value = `'other'`
		}
		tx, err := s.db.Begin()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(fmt.Sprintf(`UPDATE audit_log SET %s = %s WHERE id = 6`, name, value)); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		var bad int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM audit_log a WHERE audit_log_hash(a) IS DISTINCT FROM entry_hash`).Scan(&bad); err != nil || bad != 1 {
			t.Errorf("a changed %s: %d entries stand out (%v), want 1", name, bad, err)
		}
		_ = tx.Rollback()
	}
	if columns != 17 {
		t.Errorf("%d columns tried, want all 17", columns)
	}
}

func TestVerifyAudit_Finds(t *testing.T) {
	for what, c := range map[string]struct{ do, want string }{
		"another reason in a new entry":  {`UPDATE audit_log SET metadata = '{"reason":"other"}' WHERE id = 6`, "6 was changed after it was written"},
		"another action in an old entry": {`UPDATE audit_log SET action = 'other' WHERE id = 1`, "1 was changed after it was written"},
		"an entry taken out":             {`DELETE FROM audit_log WHERE id = 4`, "6 does not follow the one before it: entries were taken out or put in"},
		"the first taken out":            {`DELETE FROM audit_log WHERE id = 1`, "2 does not follow the one before it: entries were taken out or put in"},
		"a hash removed":                 {`UPDATE audit_log SET entry_hash = NULL WHERE id = 8`, "8 has no hash, though earlier ones do"},
		"a new one made an old one": {`UPDATE audit_log SET hash_version = NULL WHERE id = 8;
			UPDATE audit_log a SET entry_hash = audit_log_hash(a) WHERE id = 8`, "8 claims the old hash version after entries with the new one"},
		"a changed one hashed again": {`UPDATE audit_log SET action = 'other' WHERE id = 4;
			UPDATE audit_log a SET entry_hash = audit_log_hash(a) WHERE id = 4`, "6 does not follow the one before it: entries were taken out or put in"},
	} {
		t.Run(what, func(t *testing.T) {
			s, exec := mixedChain(t)
			exec(c.do)
			if r, got := verify(t, s); r.OK || got != c.want {
				t.Errorf("ok %v, %q; want %q", r.OK, got, c.want)
			}
		})
	}
}

// However somebody writes, the chain stays one line, or the write is refused.
func TestVerifyAudit_NoWriterCanBreakIt(t *testing.T) {
	const entry = `INSERT INTO public.audit_log (table_name, action) VALUES ('t', 'x');`
	for what, c := range map[string]struct {
		do      string
		refused bool
	}{
		"a chosen high id": {`INSERT INTO audit_log (id, table_name, action) VALUES (2000000000, 't', 'x');`, false},
		"a chosen low id":  {`INSERT INTO audit_log (id, table_name, action) VALUES (-5, 't', 'x');`, false},
		"chosen hashes":    {`INSERT INTO audit_log (table_name, action, prev_hash, entry_hash, hash_version) VALUES ('t', 'x', 'p', 'e', NULL);`, false},
		"three in one":     {`INSERT INTO audit_log (table_name, action) VALUES ('t', 'x'), ('t', 'y'), ('t', 'z');`, false},
		"a temporary table of that name": {`BEGIN; CREATE TEMPORARY TABLE audit_log (LIKE public.audit_log) ON COMMIT DROP;
			` + entry + ` COMMIT;`, false},
		"another schema first": {`CREATE SCHEMA email; CREATE TABLE email.audit_log (id UUID, action TEXT); BEGIN;
			SET LOCAL search_path = email, public; ` + entry + ` COMMIT;`, false},
		"a second successor": {`BEGIN; ALTER TABLE audit_log DISABLE TRIGGER ALL;
			INSERT INTO audit_log (table_name, action, prev_hash, entry_hash) SELECT 't', 'x', prev_hash, 'e' FROM audit_log WHERE action = 'five'; COMMIT;`, true},
		"a counter set back": {`SELECT setval('audit_log_id_seq', 1); ` + entry, true},
	} {
		t.Run(what, func(t *testing.T) {
			s, _ := mixedChain(t)
			before, _ := verify(t, s)
			s.db.SetMaxOpenConns(1)
			if _, err := s.db.Exec(c.do); (err != nil) != c.refused {
				t.Fatalf("err = %v, want refused %v", err, c.refused)
			}
			if c.refused {
				_, _ = s.db.Exec(`ROLLBACK`)
			} else {
				record(t, s, "after", "after that")
			}
			after, problems := verify(t, s)
			if !after.OK || after.Forks != 0 || after.Before != 0 || (after.Entries > before.Entries) == c.refused {
				t.Errorf("%d entries, %d forks: %s", after.Entries, after.Forks, problems)
			}
		})
	}
}

// A service may create functions in public. One named as PostgreSQL's own must not
// be used: it could give every entry the same hash, or choose the ids.
func TestVerifyAudit_PlantedFunctionsAreNotUsed(t *testing.T) {
	for what, plant := range map[string]string{
		"to_jsonb": `CREATE FUNCTION public.to_jsonb(public.audit_log) RETURNS jsonb LANGUAGE sql AS $$ SELECT '{"same":1}'::jsonb $$`,
		// Answers with what each entry says itself, so that no link looks broken.
		"lag": `CREATE FUNCTION public.lag_step(text, text) RETURNS text LANGUAGE sql AS $$ SELECT prev_hash FROM public.audit_log WHERE entry_hash = $2 $$;
			CREATE AGGREGATE public.lag(text) (SFUNC = public.lag_step, STYPE = text)`,
		"nextval": `CREATE FUNCTION public.nextval(text) RETURNS bigint LANGUAGE sql AS $$ SELECT 2000000000::bigint $$`,
	} {
		t.Run(what, func(t *testing.T) {
			s, exec := mixedChain(t)
			exec(plant)
			s.db.SetMaxIdleConns(0) // an open connection remembers the function it found before
			record(t, s, "six", "seven")
			if r, problems := verify(t, s); !r.OK || r.Entries != 7 || r.LastID > 100 {
				t.Errorf("last id %d: %s", r.LastID, problems)
			}
			exec(`UPDATE audit_log SET metadata = '{"reason":"other"}' WHERE action = 'six'`)
			if r, _ := verify(t, s); r.OK {
				t.Error("a changed entry is not found")
			}
			exec(`DELETE FROM audit_log WHERE action = 'six'`)
			if _, problems := verify(t, s); !strings.Contains(problems, "does not follow") {
				t.Errorf("an entry taken out is not found: %q", problems)
			}
		})
	}
}

// Many writers at once: one line, no fork.
func TestVerifyAudit_ManyAtOnce(t *testing.T) {
	s, _ := mixedChain(t)
	var wg sync.WaitGroup
	for range 12 {
		wg.Go(func() {
			for range 10 {
				if err := s.LogAdminAudit(context.Background(), AuditEntry{TableName: "t", Action: "x"}); err != nil {
					t.Error(err)
				}
			}
		})
	}
	wg.Wait()
	if r, problems := verify(t, s); !r.OK || r.Entries != 125 || r.Forks != 0 {
		t.Errorf("%d entries, %d forks: %.300s", r.Entries, r.Forks, problems)
	}
}

// A transaction that cannot see the newest entry may not write one.
func TestVerifyAudit_OnlyReadCommittedWrites(t *testing.T) {
	s, _ := mixedChain(t)
	for level, ok := range map[sql.IsolationLevel]bool{sql.LevelReadCommitted: true, sql.LevelRepeatableRead: false, sql.LevelSerializable: false} {
		tx, err := s.db.BeginTx(context.Background(), &sql.TxOptions{Isolation: level})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(`INSERT INTO audit_log (table_name, action) VALUES ('t', 'x')`); (err == nil) != ok {
			t.Errorf("%s: %v, want success %v", level, err, ok)
		}
		_ = tx.Rollback()
	}
}

func TestVerifyAudit_WithoutTheFunction(t *testing.T) {
	s, _ := ownChain(t)
	if _, err := s.VerifyAudit(context.Background()); !errors.Is(err, ErrNoAuditVerify) {
		t.Errorf("err = %v, want ErrNoAuditVerify", err)
	}
}

// Entries taken off the end break no link: only the newest entry, noted earlier,
// shows it.
func TestVerifyAudit_TheEndTakenOff(t *testing.T) {
	s, exec := mixedChain(t)
	r, _ := verify(t, s)
	tip := AuditTip{r.LastID, r.LastHash}
	record(t, s, "six")
	if r, err := s.VerifyAudit(context.Background(), tip); err != nil || !r.OK {
		t.Errorf("one more entry: %+v (%v)", r, err)
	}
	exec(`DELETE FROM audit_log WHERE action IN ('five', 'six')`)
	if r, _ := verify(t, s); !r.OK {
		t.Errorf("without a note this is not seen, and the test proves nothing: %+v", r)
	}
	record(t, s, "another five")
	if r, err := s.VerifyAudit(context.Background(), tip); err != nil || r.OK || len(r.Problems) != 1 || r.Problems[0].ID != tip.ID {
		t.Errorf("%+v (%v), want entry %d missed", r, err, tip.ID)
	}
}

// A check neither waits for a writer nor holds one up.
func TestVerifyAudit_TakesNoLock(t *testing.T) {
	s, _ := mixedChain(t)
	writer, err := s.db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = writer.Rollback() }()
	if _, err := writer.Exec(`INSERT INTO audit_log (table_name, action) VALUES ('t', 'open')`); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if r, err := s.VerifyAudit(ctx); err != nil || !r.OK || r.Entries != 5 {
		t.Errorf("while an entry is being written: %+v (%v), want the 5 before it", r, err)
	}
	var open int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM pg_stat_activity WHERE datname = current_database() AND state LIKE 'idle in transaction%'`).Scan(&open); err != nil || open != 1 {
		t.Errorf("%d transactions open (%v), want the writer's only", open, err)
	}
}
