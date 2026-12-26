// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package perm

import (
	"bytes"
	"context"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/logtest"
	"github.com/NightDragon1/rconductor/internal/store"
)

// world holds a test installation and its checker; newWorld14 builds it.
type world struct {
	t   *testing.T
	st  *store.Store
	c   *Checker
	log *bytes.Buffer
	ids map[string]string
}

func (w *world) exec(q string, args ...any) {
	w.t.Helper()
	if _, err := w.st.DB.ExecContext(context.Background(), q, args...); err != nil {
		w.t.Fatalf("%s: %v", q, err)
	}
}

// change applies a modification and invalidates the cache, as every
// administration endpoint does after commit.
func (w *world) change(q string, args ...any) {
	w.t.Helper()
	w.exec(q, args...)
	w.c.Invalidate()
}

func (w *world) rights(user string) *Rights {
	w.t.Helper()
	r, err := w.c.For(context.Background(), w.ids[user])
	if err != nil {
		w.t.Fatal(err)
	}
	return r
}

func (w *world) commands(user, server string) []string {
	w.t.Helper()
	s, ok := w.rights(user).Server(server)
	if !ok {
		return nil
	}
	return s.Commands
}

func TestFourRoles(t *testing.T) {
	if len(Roles) != 4 {
		t.Fatalf("roles = %v", Roles)
	}
	for _, r := range Roles {
		if !r.Valid() {
			t.Errorf("%s not valid", r)
		}
	}
	for _, r := range []Role{"", "player", "RCON_ADMIN"} {
		if r.Valid() {
			t.Errorf("%q valid", r)
		}
	}
	if !RCONAdmin.Above(ServerAdmin) || !ServerAdmin.Above(Moderator) || !Moderator.Above(Supporter) {
		t.Error("order of roles")
	}
	if Moderator.Above(Moderator) || Supporter.Above(Moderator) || Role("x").Above(Supporter) {
		t.Error("Above must be strict and reject invalid roles")
	}
}

func TestInactiveUsersHaveNoRights(t *testing.T) {
	w := newWorld14(t)
	w.change(`UPDATE users SET disabled_at = 't' WHERE id = ?`, w.ids["a"])
	w.change(`UPDATE users SET deleted_at = 't' WHERE id = ?`, w.ids["m"])
	for _, u := range []string{"a", "m"} {
		if got := w.rights(u).ServerIDs(); len(got) != 0 {
			t.Errorf("%s has rights: %v", u, got)
		}
	}
	r, err := w.c.For(context.Background(), "no-such-user")
	if err != nil || len(r.ServerIDs()) != 0 || r.Role.Valid() {
		t.Errorf("unknown user = %+v, %v", r, err)
	}
}

// TestDeletedListsGrantNothing: a deleted list gives its assignments no
// commands any more.
func TestDeletedListsGrantNothing(t *testing.T) {
	w := newWorld14(t)
	if got := w.commands("m", "s1"); !slices.Equal(got, []string{"ban", "kick"}) {
		t.Fatalf("setup: %v", got)
	}
	w.change(`UPDATE command_lists SET deleted_at = 't' WHERE id = 'l1'`)
	if got := w.commands("m", "s1"); len(got) != 0 {
		t.Errorf("deleted list still grants: %v", got)
	}
}

func TestCacheAndInvalidate(t *testing.T) {
	w := newWorld14(t)
	w.rights("m")
	w.rights("m")
	if n := logtest.WaitCount(t, w.log, `"event":"perm.recomputed"`, 1); n != 1 {
		t.Errorf("perm.recomputed = %d after two lookups, want 1", n)
	}
	// A change without Invalidate is not seen (cached) ...
	w.exec(`DELETE FROM assignments WHERE user_id = ? AND zone_id = 'z1'`, w.ids["m"])
	if len(w.commands("m", "s1")) != 2 {
		t.Error("cache not used")
	}
	// ... and seen right after Invalidate.
	w.c.Invalidate()
	if _, ok := w.rights("m").Server("s1"); ok {
		t.Error("after invalidate: m still has s1")
	}
}
