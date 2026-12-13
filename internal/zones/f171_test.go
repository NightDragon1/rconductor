// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"errors"
	"testing"
)

// between runs f once, after the checks of a change and before its
// transaction.
func (f *fixture) between(fn func()) {
	f.svc.beforeWrite = func() {
		f.svc.beforeWrite = nil
		fn()
	}
}

// Design 9.1: a change of the admins between the check of a move and its
// transaction never puts a server into a zone of another area.
func TestF171MoveChecksInTransaction(t *testing.T) {
	for _, c := range []struct {
		name   string
		admins []string
		want   error
	}{
		{"admin keeps the server", []string{"a", "b"}, ErrConflict},
		{"admin loses the server", []string{"b"}, ErrNotFound},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := newFixture(t)
			ctx := context.Background()
			f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z3', ?, 'Creative', 0, 't')`, f.id["a"])
			f.between(func() { f.apply(nil, f.set("s3", c.admins...)) })
			if _, err := f.svc.Move(ctx, f.actor("a"), "z3", []string{"s3"}, false); !errors.Is(err, c.want) {
				t.Errorf("move = %v, want %v", err, c.want)
			}
			if z := f.zoneOf("s3"); z.ID != "z2" || z.AreaKey != AreaKey(f.ids(c.admins...)) {
				t.Errorf("s3 in %+v", z)
			}
		})
	}
}

// A zone is never added to an area that lost its servers between the check
// and the transaction.
func TestF171CreateChecksInTransaction(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.between(func() { f.apply(nil, f.set("s3", "b")) })
	if _, err := f.svc.Create(ctx, f.actor("a"), f.id["a"], "New"); !errors.Is(err, ErrNotFound) {
		t.Errorf("create = %v, want not found", err)
	}
	var n int
	_ = f.st.DB.QueryRow(`SELECT count(*) FROM zones WHERE name = 'New'`).Scan(&n)
	if n != 0 {
		t.Error("the zone was added to an area without servers")
	}
}

// A zone that went to other admins between the check and the transaction
// is not deleted by the former admin.
func TestF171DeleteChecksInTransaction(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z3', ?, 'Creative', 0, 't')`, f.id["a"])
	f.between(func() { f.exec(`UPDATE zones SET area_key = ? WHERE id = 'z3'`, f.id["b"]) })
	if err := f.svc.Delete(ctx, f.actor("a"), "z3"); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete = %v, want not found", err)
	}
	if _, err := f.svc.ZoneByID(ctx, "z3"); err != nil {
		t.Errorf("zone z3 after the refused delete: %v", err)
	}
}

func (f *fixture) ids(names ...string) []string {
	var out []string
	for _, n := range names {
		out = append(out, f.id[n])
	}
	return out
}
