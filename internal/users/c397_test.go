// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// TestC397ServerAdminDeletes (D-106, D-141): a server admin no longer
// deletes accounts (403); when the RCON admin deletes a moderator, the
// supporters of his zone keep their sessions: their assignments are their
// own (D-129).
func TestC397ServerAdminDeletes(t *testing.T) {
	f := newFixture(t)
	if err := f.svc.Delete(context.Background(), f.as("sa"), f.ids["m"]); !errors.Is(err, ErrForbidden) {
		t.Fatalf("server admin deletes his moderator: %v", err)
	}
	if err := f.svc.Delete(context.Background(), f.as("admin"), f.ids["m"]); err != nil {
		t.Fatalf("RCON admin deletes the moderator: %v", err)
	}
	if slices.Contains(f.revoked, f.ids["sup"]) {
		t.Errorf("a supporter of the zone lost the session: revoked %v", f.revoked)
	}
	if f.count(`SELECT count(*) FROM assignments WHERE user_id = ?`, f.ids["sup"]) != 1 {
		t.Error("the supporter's assignment went with the moderator")
	}
}

// TestC397ParallelDeletes (D-106): users deleted at the same time, as the
// interface does for a selection, all go, each with its own audit entry.
func TestC397ParallelDeletes(t *testing.T) {
	f := newFixture(t)
	ids := []string{f.ids["m"], f.ids["m2"], f.ids["sup"]}
	var wg sync.WaitGroup
	errs := make([]error, len(ids))
	for i, id := range ids {
		wg.Go(func() { errs[i] = f.svc.Delete(context.Background(), f.as("admin"), id) })
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("delete %d = %v", i, err)
		}
	}
	for _, id := range ids {
		if n := f.count(`SELECT count(*) FROM audit_log WHERE action = 'user.delete' AND target_id = ?`, id); n != 1 {
			t.Errorf("%d audit entries for %s, want 1", n, id)
		}
		if n := f.count(`SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NOT NULL`, id); n != 1 {
			t.Errorf("%s not deleted", id)
		}
	}
}

// TestC397SameUserTwice (D-106): one user deleted twice at the same time
// is deleted once: one call succeeds, the other is 404, and there is one
// audit entry.
func TestC397SameUserTwice(t *testing.T) {
	for range 10 {
		f := newFixture(t)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Go(func() { errs[i] = f.svc.Delete(context.Background(), f.as("admin"), f.ids["m2"]) })
		}
		wg.Wait()
		ok := 0
		for _, err := range errs {
			switch {
			case err == nil:
				ok++
			case !errors.Is(err, ErrNotFound):
				t.Fatalf("second delete = %v, want 404", err)
			}
		}
		if n := f.count(`SELECT count(*) FROM audit_log WHERE action = 'user.delete' AND result = 'ok' AND target_id = ?`, f.ids["m2"]); ok != 1 || n != 1 {
			t.Fatalf("%d deletes succeeded, %d audit entries, want 1 and 1", ok, n)
		}
	}
}

// TestC397SoftDeleteOnce (D-106): the delete of a user touches him only
// once; a second delete finds no row, which Delete answers with 404.
func TestC397SoftDeleteOnce(t *testing.T) {
	f := newFixture(t)
	q := sqlitedb.New(f.st.DB)
	p := sqlitedb.SoftDeleteUserParams{DeletedAt: sql.NullString{String: "t1", Valid: true}, UpdatedAt: "t1", ID: f.ids["m2"]}
	if n, err := q.SoftDeleteUser(context.Background(), p); err != nil || n != 1 {
		t.Fatalf("first delete = %d, %v", n, err)
	}
	p.DeletedAt.String = "t2"
	if n, err := q.SoftDeleteUser(context.Background(), p); err != nil || n != 0 {
		t.Errorf("second delete = %d, %v, want no row", n, err)
	}
	if n := f.count(`SELECT count(*) FROM users WHERE id = ? AND deleted_at = 't1'`, f.ids["m2"]); n != 1 {
		t.Error("the time of the first delete was overwritten")
	}
}
