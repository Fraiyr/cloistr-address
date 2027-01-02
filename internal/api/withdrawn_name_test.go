package api

import (
	"context"
	"database/sql"
	"os"
	"testing"
)

// A withdrawn name stays taken, and is offered to nobody: a buyer would pay and
// not get it.
func TestWithdrawnName_IsNotOffered(t *testing.T) {
	h, db := pgHandler(t)
	ctx := context.Background()
	a := addressWithWallet(t, h, db)
	revoke(t, h, a.username)

	if free, err := h.store.IsUsernameAvailable(ctx, a.username); err != nil || free {
		t.Errorf("withdrawn name offered: %v, %v", free, err)
	}
	other := randHex(t, 32)
	mustExec(t, db, `INSERT INTO users (pubkey) VALUES ($1)`, other)
	if got, err := h.store.AtomicRegisterAddress(ctx, a.username, "cloistr.xyz", other, false); err != nil || got != nil {
		t.Errorf("registering it = %v, %v, want \"taken\"", got, err)
	}
}

func TestWithdrawnName_ItsWalletIsForgotten(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	other := addressWithWallet(t, h, db)
	revoke(t, h, a.username)
	wantSettings(t, db, a.id, 0)
	wantSettings(t, db, other.id, 2)
}

// wantSettings counts what an address keeps of its owner's: wallet and relay.
func wantSettings(t *testing.T, db *sql.DB, id int64, want int) {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT (SELECT COUNT(*) FROM address_lightning WHERE address_id = $1)
		+ (SELECT COUNT(*) FROM address_relays WHERE address_id = $1)`, id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != want {
		t.Errorf("address %d keeps %d settings, want %d", id, n, want)
	}
}

// Somebody whose only address was withdrawn can have another one.
func TestWithdrawnName_ItsFormerOwnerCanHaveAnother(t *testing.T) {
	for how, next := range map[string]func(h *Handler, owner string) error{
		"chosen": func(h *Handler, owner string) error {
			_, err := h.store.AtomicRegisterAddress(context.Background(), "n"+owner[:12], "cloistr.xyz", owner, false)
			return err
		},
		"automatic": func(h *Handler, owner string) error {
			_, err := h.store.EnsureAutoAddress(context.Background(), owner, "cloistr.xyz")
			return err
		},
	} {
		t.Run(how, func(t *testing.T) {
			h, db := pgHandler(t)
			a := addressWithWallet(t, h, db)
			revoke(t, h, a.username)
			if err := next(h, a.owner); err != nil {
				t.Fatal(err)
			}
			wantPrimary(t, h, a.owner, a.username)
		})
	}
}

// Withdrawing the main one of several makes another the main one.
func TestWithdrawnName_AnotherBecomesTheMainOne(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	if got, err := h.store.AtomicRegisterAddress(context.Background(), "s"+a.owner[:12], "cloistr.xyz", a.owner, false); err != nil || got == nil {
		t.Fatalf("second name: %v, %v", got, err)
	}
	revoke(t, h, a.username)
	wantPrimary(t, h, a.owner, a.username)
}

// Rows withdrawn before Me cleared the marks are put right by migration 018.
func TestWithdrawnName_TheMigrationPutsOldRowsRight(t *testing.T) {
	h, db := pgHandler(t)
	a := addressWithWallet(t, h, db)
	other := addressWithWallet(t, h, db)
	mustExec(t, db, `UPDATE addresses SET active = FALSE WHERE id = $1`, a.id)
	migration, err := os.ReadFile("../../db/migrations/018_up.sql")
	if err != nil {
		t.Fatal(err)
	}
	mustExec(t, db, string(migration))
	wantSettings(t, db, a.id, 0)
	wantSettings(t, db, other.id, 2)
	if _, err := h.store.EnsureAutoAddress(context.Background(), a.owner, "cloistr.xyz"); err != nil {
		t.Fatal(err)
	}
	wantPrimary(t, h, a.owner, a.username)
}

func revoke(t *testing.T, h *Handler, name string) {
	t.Helper()
	if err := h.store.AdminRevokeAddress(context.Background(), randHex(t, 32), "test", name, "cloistr.xyz", "test"); err != nil {
		t.Fatalf("revoke: %v", err)
	}
}

// wantPrimary checks that owner has a working main address, and not the withdrawn one.
func wantPrimary(t *testing.T, h *Handler, owner, withdrawn string) {
	t.Helper()
	got, err := h.store.GetPrimaryAddressByPubkey(context.Background(), owner)
	if err != nil || got == nil || got.Username == withdrawn || !got.IsPrimary || !got.NIP05Active {
		t.Errorf("main address = %+v, %v, want another one", got, err)
	}
}
