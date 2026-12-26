// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package servers

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
	"github.com/NightDragon1/rconductor/internal/users"
)

func (f *fixture) count(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.st.DB.QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
	return n
}

// removedEntries returns the payloads of the assignment.remove entries,
// keyed by the removed row, with actor and holder.
type removedEntry struct {
	actor, targetType, target, server string
	payload                           map[string]any
}

func (f *fixture) removedEntries() map[string]removedEntry {
	f.t.Helper()
	rows, err := f.st.DB.QueryContext(context.Background(), `SELECT coalesce(actor_id, ''), coalesce(target_type, ''), coalesce(target_id, ''),
		coalesce(server_id, ''), payload FROM audit_log WHERE action = 'assignment.remove' AND result = 'ok' AND kind = 'admin'`)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	out := map[string]removedEntry{}
	for rows.Next() {
		var e removedEntry
		var p string
		if err := rows.Scan(&e.actor, &e.targetType, &e.target, &e.server, &p); err != nil {
			f.t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(p), &e.payload); err != nil {
			f.t.Fatal(err)
		}
		id, _ := e.payload["id"].(string)
		if _, dup := out[id]; dup {
			f.t.Errorf("assignment %s audited twice", id)
		}
		out[id] = e
	}
	if err := rows.Err(); err != nil {
		f.t.Fatal(err)
	}
	return out
}

// o1Assignments makes sa and sa2 admins of server a and sa alone of
// server b, and gives the zones of both servers a moderator and the zone
// of a a supporter; it returns the zones of a and b.
func (f *fixture) o1Assignments(a, b string) (zoneA, zoneB string) {
	f.t.Helper()
	f.ids["sa2"] = storetest.CreateUser(f.t, f.st, storetest.User{Pseudonym: "sa2"})
	f.ids["sup"] = storetest.CreateUser(f.t, f.st, storetest.User{Pseudonym: "sup"})
	storetest.ServerAdmin(f.t, f.st, f.ids["sa"], a, b)
	storetest.ServerAdmin(f.t, f.st, f.ids["sa2"], a)
	zoneA, _ = storetest.Assign(f.t, f.st, storetest.Assignment{User: f.ids["m"], Servers: []string{a}, MayManageSupporters: true})
	storetest.Assign(f.t, f.st, storetest.Assignment{User: f.ids["sup"], Role: "supporter", Zone: zoneA})
	zoneB, _ = storetest.Assign(f.t, f.st, storetest.Assignment{User: f.ids["m"], Servers: []string{b}})
	f.c.Invalidate()
	return zoneA, zoneB
}

func (f *fixture) left(table string) []string {
	f.t.Helper()
	rows, err := f.st.DB.QueryContext(context.Background(), "SELECT id FROM "+table+" ORDER BY id")
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, id)
	}
	return out
}

func sameIDs(t *testing.T, what string, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s left = %v, want %v", what, got, want)
		return
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s left = %v, want %v", what, got, want)
			return
		}
	}
}

// TestO1DeleteServerEndsAssignments covers ROLE-007 and ROLE-012 in the
// model 1.4: deleting a server removes its server admins in the same
// transaction, with one audit entry each, and takes it out of its zone;
// the admins of other servers and the assignments of the zones stay, as
// assignments belong to a zone, not to a server (Design 9.3). Parallel
// deletes of the same server audit every admin once.
func TestO1DeleteServerEndsAssignments(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b := f.create("a"), f.create("b")
	zoneA, zoneB := f.o1Assignments(a.ID, b.ID)
	assignments := f.left("assignments")

	var wg sync.WaitGroup
	errs := make([]error, 4)
	admin := f.as("admin")
	for i := range errs {
		wg.Go(func() { errs[i] = f.svc.Delete(ctx, admin, a.ID) })
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, users.ErrNotFound):
			t.Errorf("parallel delete: %v", err)
		}
	}
	if ok == 0 {
		t.Fatal("no delete went through")
	}

	if n := f.count(`SELECT count(*) FROM server_admins WHERE server_id = ?`, a.ID); n != 0 {
		t.Errorf("%d admins of the deleted server left", n)
	}
	if n := f.count(`SELECT count(*) FROM server_admins WHERE server_id = ? AND user_id = ?`, b.ID, f.ids["sa"]); n != 1 {
		t.Errorf("admin of the other server: %d rows, want 1", n)
	}
	sameIDs(t, "assignments", f.left("assignments"), assignments...)
	if n := f.count(`SELECT count(*) FROM servers WHERE id = ? AND zone_id = ?`, a.ID, zoneA); n != 0 {
		t.Error("the deleted server is still in its zone")
	}
	if n := f.count(`SELECT count(*) FROM servers WHERE id = ? AND zone_id = ?`, b.ID, zoneB); n != 1 {
		t.Error("the other server left its zone")
	}

	got := f.removedEntries()
	want := map[string]string{a.ID + ":" + f.ids["sa"]: f.ids["sa"], a.ID + ":" + f.ids["sa2"]: f.ids["sa2"]}
	if len(got) != len(want) {
		t.Errorf("audit entries for %d removed assignments, want %d: %v", len(got), len(want), got)
	}
	for id, user := range want {
		e, found := got[id]
		if !found {
			t.Errorf("no audit entry for %s", id)
			continue
		}
		if e.actor != f.ids["admin"] || e.targetType != "user" || e.target != user || e.server != a.ID ||
			e.payload["section"] != "server_admins" || e.payload["cause"] != "server.delete" || !sameEntry(e.payload["entry"], map[string]any{"server_id": a.ID}) {
			t.Errorf("audit entry for %s = %+v", id, e)
		}
	}

	// What the user dialog reads holds no trace of the deleted server.
	for _, u := range []string{"sa", "sa2", "m", "sup"} {
		r, _ := f.c.For(ctx, f.ids[u])
		if _, in := r.Server(a.ID); in {
			t.Errorf("the deleted server is still in the scope of %s", u)
		}
	}
	if r, _ := f.c.For(ctx, f.ids["m"]); r.RoleOn(b.ID) != "moderator" {
		t.Errorf("moderator on the other server: %q", r.RoleOn(b.ID))
	}
}

func sameEntry(got any, want map[string]any) bool {
	m, ok := got.(map[string]any)
	if !ok || len(m) != len(want) {
		return false
	}
	for k, v := range want {
		if m[k] != v {
			return false
		}
	}
	return true
}
