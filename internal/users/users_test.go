// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/logtest"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
	"github.com/NightDragon1/rconductor/internal/zones"
)

type fixture struct {
	t       *testing.T
	st      *store.Store
	svc     *Service
	checker *perm.Checker
	logs    *bytes.Buffer
	ids     map[string]string
	revoked []string
	mu      sync.Mutex // guards revoked for parallel calls
}

// newFixture: admin (rcon_admin); sa, admin of s1, and sa2, admin of s2
// (Design 9.3); m moderator in zone z1 of s1 with list l1, who manages
// supporters; m2 moderator in zone z2 of s2, invited by sa2; sup
// supporter in z1 with the passable list ls, invited by m. Supporters are
// off.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	st := storetest.New(t)
	ctx := context.Background()
	if err := perm.EnsureDefaults(ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := EnsureModelV2Defaults(ctx, st); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	log := logging.New(logs, "panel", config.Log{Format: "json"}).Module("users")
	f := &fixture{t: t, st: st, logs: logs, ids: map[string]string{}, checker: perm.NewChecker(st, log)}
	f.svc = NewService(st, f.checker, log, func(_ context.Context, id, _, _ string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.revoked = append(f.revoked, id)
		return nil
	})
	f.svc.UseStructure(zones.New(st, f.checker, log))
	add := func(name, role, by string) {
		f.ids[name] = storetest.CreateUser(t, st, storetest.User{Pseudonym: name, Role: role, CreatedBy: f.ids[by]})
	}
	add("admin", "rcon_admin", "")
	add("sa", "member", "admin")
	add("sa2", "member", "admin")
	add("m", "member", "")
	add("m2", "member", "sa2")
	add("sup", "member", "m")
	storetest.CreateServer(t, st, "s1", "s1")
	storetest.CreateServer(t, st, "s2", "s2")
	storetest.ServerAdmin(t, st, f.ids["sa"], "s1")
	storetest.ServerAdmin(t, st, f.ids["sa2"], "s2")
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('l1', 'l1', ?, ?, 't', 't')`, f.ids["sa"], f.ids["sa"])
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('ls', 'ls', ?, ?, 't', 't')`, f.ids["sa"], f.ids["sa"])
	f.exec(`INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES ('l1a', 'l1', 'say', 1), ('l1b', 'l1', 'kick', 0), ('lsa', 'ls', 'say', 1)`)
	z1, _ := storetest.Assign(t, st, storetest.Assignment{User: f.ids["m"], List: "l1", Servers: []string{"s1"}, MayManageSupporters: true})
	storetest.Assign(t, st, storetest.Assignment{User: f.ids["m2"], Servers: []string{"s2"}})
	storetest.Assign(t, st, storetest.Assignment{User: f.ids["sup"], Role: "supporter", List: "ls", Zone: z1})
	f.ids["z1"] = z1
	return f
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.st.DB.ExecContext(context.Background(), q, args...); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

func (f *fixture) count(q string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.st.DB.QueryRowContext(context.Background(), q, args...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *fixture) as(name string) Request {
	f.t.Helper()
	r, err := f.checker.For(context.Background(), f.ids[name])
	if err != nil {
		f.t.Fatal(err)
	}
	return Request{Actor: perm.Actor{ID: f.ids[name], Role: r.Role}, Pseudonym: name, RequestID: "req-" + name}
}

func names(us []User) []string {
	out := []string{}
	for _, u := range us {
		out = append(out, u.Pseudonym)
	}
	return out
}

func TestListAndFilter(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	got, err := f.svc.List(ctx, f.as("sa"), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	// The people of his area and its admins (Design 9.3, M-11).
	if !slices.Equal(names(got), []string{"m", "sa", "sup"}) {
		t.Errorf("sa lists %v", names(got))
	}
	// Accounts are rcon_admin or member (D-147).
	got, _ = f.svc.List(ctx, f.as("admin"), Filter{Role: RoleMember})
	if !slices.Equal(names(got), []string{"m", "m2", "sa", "sa2", "sup"}) {
		t.Errorf("admin lists members %v", names(got))
	}
	got, _ = f.svc.List(ctx, f.as("admin"), Filter{Query: "SA2"})
	if !slices.Equal(names(got), []string{"sa2"}) {
		t.Errorf("search: %v", names(got))
	}
	// Whoever manages nobody sees only himself (Design 9.3).
	if got, _ := f.svc.List(ctx, f.as("sup"), Filter{}); !slices.Equal(names(got), []string{"sup"}) {
		t.Errorf("supporter lists %v", names(got))
	}
}

// TestRightsFlowDownwards covers ROLE-008 under the model 1.4 (D-141,
// ROLE-016): only the RCON admin changes accounts, and only to member; a
// server admin gets 403 at a user he sees and 404 at one he does not; every
// refusal is logged and audited.
func TestRightsFlowDownwards(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sa := perm.ServerAdmin
	member := RoleMember
	admin := perm.RCONAdmin

	attempts := []struct {
		name, actor, target string
		update              Update
		want                error
	}{
		{"server admin changes the RCON admin", "sa", "admin", Update{Role: &member}, ErrNotFound},
		{"server admin changes another server admin", "sa", "sa2", Update{Role: &member}, ErrNotFound},
		{"server admin promotes his moderator to his level", "sa", "m", Update{Role: &sa}, ErrForbidden},
		{"server admin locks his moderator", "sa", "m", Update{Disabled: new(true)}, ErrForbidden},
		{"server admin touches a moderator outside his area", "sa", "m2", Update{Role: &member}, ErrNotFound},
		{"moderator changes himself", "m", "m", Update{Role: &member}, ErrForbidden},
		{"supporter locks his moderator", "sup", "m", Update{Disabled: new(true)}, ErrNotFound},
	}
	for _, a := range attempts {
		a.update.Version = f.version("users", f.ids[a.target])
		if _, err := f.svc.Update(ctx, f.as(a.actor), f.ids[a.target], a.update); !errors.Is(err, a.want) {
			t.Errorf("%s: %v, want %v", a.name, err, a.want)
		}
	}
	if err := f.svc.Delete(ctx, f.as("sa"), f.ids["m"]); !errors.Is(err, ErrForbidden) {
		t.Errorf("server admin deletes his moderator: %v", err)
	}
	n := len(attempts) + 1
	if got := logtest.WaitCount(t, f.logs, `"event":"perm.denied"`, n); got != n {
		t.Errorf("perm.denied = %d, want %d", got, n)
	}
	if got := f.count(`SELECT count(*) FROM audit_log WHERE kind = 'admin' AND result = 'denied'`); got != n {
		t.Errorf("denied audit entries = %d, want %d", got, n)
	}
	// There is no promotion to RCON admin: the role is member only.
	var inv *InvalidError
	if _, err := f.svc.Update(ctx, f.as("admin"), f.ids["sa"], Update{Version: f.version("users", f.ids["sa"]), Role: &admin}); !errors.As(err, &inv) {
		t.Errorf("RCON admin promotes to RCON admin: %v, want invalid", err)
	}
	if f.count(`SELECT count(*) FROM users WHERE role = 'rcon_admin'`) != 1 || len(f.revoked) != 0 {
		t.Error("a refused attempt changed something")
	}
}

// TestRoleChangeDropsAssignments is gone with the account roles of the old
// model: the only role change is an RCON admin to member (D-147), see
// TestUpdateVersionAndAccountFields.

// TestDisableAndDelete: the RCON admin locks and deletes (D-141); a lock
// ends the sessions and takes the rights, a delete too, and the deleted
// server admin leaves his servers (M-6 a).
func TestDisableAndDelete(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	u, err := f.svc.Update(ctx, f.as("admin"), f.ids["sa"], Update{Version: f.version("users", f.ids["sa"]), Disabled: new(true)})
	if err != nil || !u.Disabled {
		t.Fatalf("disable: %+v %v", u, err)
	}
	if !slices.Contains(f.revoked, f.ids["sa"]) {
		t.Error("sessions of the locked user not ended")
	}
	if r, _ := f.checker.For(ctx, f.ids["sa"]); len(r.ServerIDs()) != 0 {
		t.Error("locked user keeps rights")
	}
	if u, err = f.svc.Update(ctx, f.as("admin"), f.ids["sa"], Update{Version: f.version("users", f.ids["sa"]), Disabled: new(false)}); err != nil || u.Disabled {
		t.Errorf("unlock: %+v %v", u, err)
	}

	if err := f.svc.Delete(ctx, f.as("admin"), f.ids["m"]); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(f.revoked, f.ids["m"]) {
		t.Error("sessions of the deleted user not ended")
	}
	if f.count(`SELECT count(*) FROM assignments WHERE user_id = ?`, f.ids["m"]) != 0 {
		t.Error("assignments of the deleted user kept")
	}
	if _, err := f.svc.Get(ctx, f.as("sa"), f.ids["m"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted user still visible: %v", err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NOT NULL`, f.ids["m"]) != 1 {
		t.Error("user not soft-deleted")
	}
	// The pseudonym is free again.
	storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "m"})

	if err := f.svc.Delete(ctx, f.as("admin"), f.ids["sa"]); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM server_admins WHERE user_id = ?`, f.ids["sa"]) != 0 {
		t.Error("the deleted server admin is still admin of his servers")
	}
	if r, _ := f.checker.For(ctx, f.ids["sup"]); r.RoleOn("s1") != "" {
		t.Errorf("supporter keeps role %q on s1 with supporters off", r.RoleOn("s1"))
	}
}

func storeUser(t *testing.T, f *fixture, name, role, by string) string {
	t.Helper()
	return storetest.CreateUser(t, f.st, storetest.User{Pseudonym: name, Role: role, CreatedBy: f.ids[by]})
}

// version reads the stored version of an object for a versioned write
// (revision 2.4 candidate 24); table "settings" means the settings.
func (f *fixture) version(table, id string) *int64 {
	f.t.Helper()
	var v int64
	q := "SELECT version FROM " + table + " WHERE id = ?"
	args := []any{id}
	if table == "settings" {
		q, args = "SELECT version FROM settings_version WHERE id = 1", nil
	}
	if err := f.st.DB.QueryRowContext(context.Background(), q, args...).Scan(&v); err != nil {
		f.t.Fatal(err)
	}
	return &v
}

// TestChangePasswordLimit covers #161: a session cannot guess its own
// password without limit, a right one starts the count over, the window ends.
func TestChangePasswordLimit(t *testing.T) {
	var p passwordTries
	now := time.Now()
	for i := range 5 {
		if !p.take("u", 5, time.Minute, now) {
			t.Fatalf("refused after %d", i)
		}
	}
	if p.take("u", 5, time.Minute, now) {
		t.Error("over the limit")
	}
	if !p.take("other", 5, time.Minute, now) {
		t.Error("the count of another user counted")
	}
	if !p.take("u", 5, time.Minute, now.Add(time.Minute)) {
		t.Error("no new window")
	}
	p.reset("u")
	for range 5 {
		if !p.take("u", 5, time.Minute, now) {
			t.Fatal("the reset did not count")
		}
	}
}

// TestB3ConnectionTestLimitStored: the setting has a row, so that a change
// lasts and the settings page shows it.
func TestB3ConnectionTestLimitStored(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := EnsureAuditDefaults(ctx, f.st); err != nil {
		t.Fatal(err)
	}
	in := map[string]json.RawMessage{SettingConnectionTests: json.RawMessage(`1`)}
	out, err := f.svc.UpdateSettings(ctx, f.as("admin"), in, f.version("settings", ""))
	if err != nil {
		t.Fatal(err)
	}
	var v int
	if err := f.st.GlobalSetting(ctx, SettingConnectionTests, &v); err != nil || v != 1 {
		t.Errorf("stored %d, %v", v, err)
	}
	if out[SettingConnectionTests] == nil {
		t.Error("not in the answer")
	}
}
