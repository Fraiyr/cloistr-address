package migrate

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"
)

// Ruling 2026-12-29 (card #618, spec R9.1): session pooling is a written
// requirement for the cloistr database, because the migration lock is a
// session advisory lock. If the database is ever reached through
// transaction pooling, the runner must refuse loudly instead of racing:
// through a test PgBouncer in transaction mode, two starters applied files
// at once and a held lock did not make a starter wait.
//
// TEST_PGBOUNCER_TXN_URL points at a PgBouncer in pool_mode=transaction with
// server_round_robin=1 in front of TEST_DATABASE_URL's database.
func TestRun_RefusesWhenTheLockIsNotHeldByOneSession(t *testing.T) {
	bouncer := os.Getenv("TEST_PGBOUNCER_TXN_URL")
	if bouncer == "" {
		t.Skip("TEST_PGBOUNCER_TXN_URL not set; skipping the transaction-pooling test")
	}
	f := newFixture(t, 2)
	db, err := sql.Open("postgres", bouncer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })

	// Open several server connections behind the bouncer at once, so that in
	// round robin the runner's statements land on different ones.
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, err := db.Begin()
			if err != nil {
				return
			}
			_, _ = tx.Exec(`SELECT pg_sleep(0.3)`)
			_ = tx.Commit()
		}()
	}
	wg.Wait()

	r := &Runner{DB: db, Dir: f.dir, Table: f.table, LockKey: f.lockKey, Apply: PSQL(f.url)}
	_, err = r.Run(context.Background())
	if !errors.Is(err, ErrLockNotPinned) {
		t.Fatalf("err = %v, want ErrLockNotPinned", err)
	}
	if !strings.Contains(err.Error(), "session") {
		t.Errorf("error %q does not say what is wrong", err)
	}
	if got := f.runs(); len(got) != 0 {
		t.Errorf("applied %v through a pooled lock", got)
	}
}
