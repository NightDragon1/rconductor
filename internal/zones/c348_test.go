// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// TestC348ServerDeleteAndAssignment: a server deleted around the
// assignment of a server admin never keeps an admin: the delete first
// refuses the assignment, the assignment first is taken away by the
// delete (ROLE-012). 100 runs, both orders.
func TestC348ServerDeleteAndAssignment(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	accepted, refused := 0, 0
	for i := range 100 {
		id := fmt.Sprintf("race-%d", i)
		f.exec(`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES (?, ?, 'u0', 't', 't')`, id, id)
		assign := func() error {
			v, _, err := f.svc.Admins(ctx, f.actor("root"))
			if err != nil {
				return err
			}
			_, _, err = f.svc.ApplyAdmins(ctx, f.actor("root"), []AdminSet{f.set(id, "a")}, nil, &v)
			return err
		}
		var err, delErr error
		if i%2 == 0 {
			delErr = deleteServer(ctx, f, id)
			err = assign()
		} else {
			err = assign()
			delErr = deleteServer(ctx, f, id)
		}
		if delErr != nil {
			t.Fatal(delErr)
		}
		switch {
		case err == nil:
			accepted++
		case errors.Is(err, ErrNotFound):
			refused++
		default:
			t.Fatalf("run %d: %v", i, err)
		}
		var n int
		if err := f.st.DB.QueryRowContext(ctx, `SELECT count(*) FROM server_admins WHERE server_id = ?`, id).Scan(&n); err != nil || n != 0 {
			t.Fatalf("run %d: an admin on a deleted server (%d, %v)", i, n, err)
		}
	}
	if accepted != 50 || refused != 50 {
		t.Errorf("accepted %d, refused %d, want 50 each", accepted, refused)
	}
}

// deleteServer deletes a server as the server service does: the row and
// its admins in one transaction.
func deleteServer(ctx context.Context, f *fixture, id string) error {
	tx, err := f.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	now := store.Now()
	if err := q.SoftDeleteServer(ctx, sqlitedb.SoftDeleteServerParams{DeletedAt: sql.NullString{String: now, Valid: true}, UpdatedAt: now, ID: id}); err != nil {
		return err
	}
	if _, err := q.DeleteServerAdminsOfServer(ctx, id); err != nil {
		return err
	}
	return tx.Commit()
}
