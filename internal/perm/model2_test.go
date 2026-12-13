// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package perm

import (
	"bytes"
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// world14 is a small installation of the model 1.4 (Design 9.3):
//
//	area "a": s1, s2 in zone z1; s5 (deleted) in z1
//	area "a,b": s3 in zone z2; s4 without zone
//	lists l1 {kick passable, ban}, l2 {say passable}
//	m: moderator in z1 (l1, may manage supporters) and z2 (l2)
//	b: server admin of s3, moderator in z1 (l2)
//	a: server admin of s1, s2, s3 and moderator in z2 (R1: admin wins)
//	sp: supporter in z1 (l1); pend: pending moderator in z1
type world14 struct{ *world }

func newWorld14(t *testing.T) *world14 {
	t.Helper()
	st := storetest.New(t)
	if err := EnsureDefaults(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	w := &world14{&world{t: t, st: st, log: logs, ids: map[string]string{},
		c: NewChecker(st, logging.New(logs, "panel", config.Log{Format: "json"}).Module("perm"))}}
	model14(w.c)
	w.ids["admin"] = storetest.CreateUser(t, st, storetest.User{Pseudonym: "admin", Role: "rcon_admin"})
	// New accounts of the model 1.4 carry the placeholder role (D-147).
	for _, p := range []string{"a", "b", "m", "sp", "pend", "none"} {
		w.ids[p] = storetest.CreateUser(t, st, storetest.User{Pseudonym: p, Role: "supporter"})
	}
	w.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('z1', ?, 'z1', 't'), ('z2', ?, 'z2', 't')`,
		w.ids["a"], strings.Join(sortedIDs(w.ids["a"], w.ids["b"]), ","))
	for _, s := range [][2]any{{"s1", "z1"}, {"s2", "z1"}, {"s3", "z2"}, {"s4", nil}, {"s5", "z1"}} {
		w.exec(`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES (?, ?, ?, 't', 't')`, s[0], s[0], s[1])
	}
	w.exec(`UPDATE servers SET deleted_at = 't' WHERE id = 's5'`)
	for _, sa := range [][2]string{{"s1", "a"}, {"s2", "a"}, {"s3", "a"}, {"s3", "b"}, {"s5", "a"}} {
		w.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES (?, ?, ?, 't')`, sa[0], w.ids[sa[1]], w.ids["admin"])
	}
	for l, entries := range map[string][][2]any{"l1": {{"kick", 1}, {"ban", 0}}, "l2": {{"say", 1}}} {
		w.exec(`INSERT INTO command_lists (id, name, owner_id, created_at, updated_at) VALUES (?, ?, ?, 't', 't')`, l, l, w.ids["a"])
		for i, e := range entries {
			w.exec(`INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES (?, ?, ?, ?)`, l+string(rune('a'+i)), l, e[0], e[1])
		}
	}
	for i, as := range [][5]any{
		{"m", "z1", "moderator", "l1", 1}, {"m", "z2", "moderator", "l2", 0}, {"b", "z1", "moderator", "l2", 0},
		{"a", "z2", "moderator", "l2", 0}, {"sp", "z1", "supporter", "l1", 0}, {"pend", "z1", "moderator", "l1", 0},
	} {
		w.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, may_manage_supporters, assigned_by, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, 't')`, "as"+string(rune('0'+i)), w.ids[as[0].(string)], as[1], as[2], as[3], as[4], w.ids["admin"])
	}
	w.exec(`UPDATE assignments SET status = 'pending_approval' WHERE user_id = ?`, w.ids["pend"])
	return w
}

// model14 switches the model 1.4 on; without the flag (stage 3 of 1.4) it
// is the only model and this does nothing.
func model14(c *Checker) { c.UseModelV2() }

func sortedIDs(ids ...string) []string {
	s := slices.Clone(ids)
	slices.Sort(s)
	return s
}

func (w *world14) supporters(on bool) {
	w.t.Helper()
	v := "false"
	if on {
		v = "true"
	}
	w.change(`UPDATE settings SET value = ? WHERE key = ?`, v, SettingSupportersEnabled)
}

func TestModel14RightsPerServer(t *testing.T) {
	w := newWorld14(t)
	w.supporters(true)
	type want struct {
		role     Role
		all      bool
		commands []string
		passable []string
	}
	for user, servers := range map[string]map[string]want{
		"admin": {"s1": {RCONAdmin, true, nil, nil}, "s2": {RCONAdmin, true, nil, nil}, "s3": {RCONAdmin, true, nil, nil}, "s4": {RCONAdmin, true, nil, nil}},
		"a":     {"s1": {ServerAdmin, true, nil, nil}, "s2": {ServerAdmin, true, nil, nil}, "s3": {ServerAdmin, true, nil, nil}},
		"b":     {"s1": {Moderator, false, []string{"say"}, []string{"say"}}, "s2": {Moderator, false, []string{"say"}, []string{"say"}}, "s3": {ServerAdmin, true, nil, nil}},
		"m": {"s1": {Moderator, false, []string{"ban", "kick"}, []string{"kick"}}, "s2": {Moderator, false, []string{"ban", "kick"}, []string{"kick"}},
			"s3": {Moderator, false, []string{"say"}, []string{"say"}}},
		"sp":   {"s1": {Supporter, false, []string{"kick"}, nil}, "s2": {Supporter, false, []string{"kick"}, nil}},
		"pend": {},
		"none": {},
	} {
		r := w.rights(user)
		ids := []string{}
		for id := range servers {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		if !slices.Equal(r.ServerIDs(), ids) {
			t.Errorf("%s: servers %v, want %v", user, r.ServerIDs(), ids)
		}
		for id, wt := range servers {
			sr, _ := r.Server(id)
			if r.RoleOn(id) != wt.role || sr.AllCommands != wt.all || sr.Agent != wt.all ||
				!slices.Equal(sr.Commands, wt.commands) && len(wt.commands)+len(sr.Commands) > 0 ||
				!slices.Equal(sr.Passable, wt.passable) && len(wt.passable)+len(sr.Passable) > 0 {
				t.Errorf("%s on %s: role %q %+v, want %+v", user, id, r.RoleOn(id), sr, wt)
			}
		}
		if r.RoleOn("s4") != "" && user != "admin" {
			t.Errorf("%s has a role on s4", user)
		}
	}
	if w.rights("b").Role != ServerAdmin || w.rights("m").Role != Moderator || w.rights("none").Role != "" {
		t.Error("highest role over the servers is wrong")
	}
	if got := w.rights("b").ServersWithRole(ServerAdmin); !slices.Equal(got, []string{"s3"}) {
		t.Errorf("b is server admin on %v", got)
	}
	// Supporters off: the supporter has nothing (ROLE-006).
	w.supporters(false)
	if ids := w.rights("sp").ServerIDs(); len(ids) != 0 {
		t.Errorf("supporter while off: %v", ids)
	}
}

// A removed assignment or admin takes the rights with the next read after
// Invalidate, without any session change (D-129).
func TestModel14Live(t *testing.T) {
	w := newWorld14(t)
	if _, ok := w.rights("m").Server("s1"); !ok {
		t.Fatal("moderator without s1")
	}
	w.change(`DELETE FROM assignments WHERE user_id = ? AND zone_id = 'z1'`, w.ids["m"])
	if _, ok := w.rights("m").Server("s1"); ok {
		t.Error("moderator keeps s1 after the assignment is gone")
	}
	w.change(`DELETE FROM server_admins WHERE user_id = ? AND server_id = 's3'`, w.ids["b"])
	if w.rights("b").RoleOn("s3") != "" {
		t.Error("b keeps s3 after leaving as admin")
	}
	// A server moved out of the zone takes the assignment's rights along.
	w.change(`UPDATE servers SET zone_id = 'z2' WHERE id = 's2'`)
	if sr, _ := w.rights("m").Server("s2"); !slices.Equal(sr.Commands, []string{"say"}) {
		t.Errorf("m on s2 after the move: %v", sr.Commands)
	}
	w.change(`UPDATE users SET disabled_at = 't' WHERE id = ?`, w.ids["a"])
	if ids := w.rights("a").ServerIDs(); len(ids) != 0 {
		t.Errorf("disabled admin keeps %v", ids)
	}
}

// TestD147PlaceholderRoleGrantsNothing: accounts of the model 1.4 store the
// placeholder role supporter until migration 00027 (D-147); rights come
// only from server_admins and assignments. Neither the placeholder nor
// any record of the old model (supporter grants, groups, admin scopes)
// grants anything, also with supporters enabled.
func TestD147PlaceholderRoleGrantsNothing(t *testing.T) {
	t.Run("model.v2", d147OldRecords)
	t.Run("without the flag", d147NewRecords)
}

// d147NewRecords: accounts created under the model 1.4 (placeholder role,
// server admins and assignments only) get nothing through the old path
// either, should the old model read them while the flag is off.
func d147NewRecords(t *testing.T) {
	w := newWorld14(t)
	w.supporters(true)
	w.c = NewChecker(w.st, logging.New(w.log, "panel", config.Log{Format: "json"}).Module("perm"))
	if w.c.ModelV2() {
		t.Skip("the model 1.4 is the only model; covered by the subtest model.v2")
	}
	for _, u := range []string{"a", "b", "m", "sp", "pend", "none"} {
		if ids := w.rights(u).ServerIDs(); len(ids) != 0 {
			t.Errorf("%s: servers %v through the old path, want none", u, ids)
		}
	}
}

func d147OldRecords(t *testing.T) {
	w := newWorld(t) // old model: sup, m, sa have rights through old records
	w.change(`UPDATE settings SET value = 'true' WHERE key = ?`, SettingSupportersEnabled)
	w.exec(`UPDATE users SET supporters_allowed = 1 WHERE id = ?`, w.ids["m"])
	if ids := w.rights("sup").ServerIDs(); len(ids) == 0 {
		t.Fatal("the old records give the supporter nothing; the test would prove nothing")
	}
	model14(w.c)
	w.c.Invalidate()
	for _, u := range []string{"sup", "m", "m2", "sa", "sa2"} {
		r := w.rights(u)
		if ids := r.ServerIDs(); len(ids) != 0 || r.Role != "" {
			t.Errorf("%s: role %q, servers %v under the model 1.4, want none", u, r.Role, ids)
		}
	}
	if ok, err := w.c.MayManageUsers(context.Background(), Actor{ID: w.ids["m"], Role: Moderator}); err != nil || ok {
		t.Errorf("moderator of the old model manages users: %v %v", ok, err)
	}
	if m, err := w.c.Managed(context.Background(), Actor{ID: w.ids["sa"], Role: ServerAdmin}); err != nil || len(m) != 0 {
		t.Errorf("server admin of the old model manages %v %v", m, err)
	}
	if ids := w.rights("admin").ServerIDs(); len(ids) != 4 {
		t.Errorf("RCON admin has %v", ids)
	}
}

func TestModel14RoleHolders(t *testing.T) {
	w := newWorld14(t)
	ctx := context.Background()
	q := w.st.Queries
	ids := func(names ...string) []string {
		var out []string
		for _, n := range names {
			out = append(out, w.ids[n])
		}
		return sortedIDs(out...)
	}
	check := func(name string, got []string, err error, want []string) {
		t.Helper()
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("%s = %v, %v; want %v", name, got, err, want)
		}
	}
	got, err := w.c.RoleHolders(ctx, q, nil, ServerAdmin)
	check("admins", got, err, ids("a", "b"))
	got, err = w.c.RoleHolders(ctx, q, nil, Moderator)
	check("moderators", got, err, ids("b", "m")) // a is admin on s3 (R1); pend is pending
	got, err = w.c.RoleHolders(ctx, q, []string{"s3"}, Moderator, Supporter)
	check("scope s3", got, err, ids("m"))
	got, err = w.c.RoleHolders(ctx, q, []string{"s1"}, Moderator, Supporter)
	check("scope s1, supporters off", got, err, ids("b", "m"))
	w.supporters(true)
	got, err = w.c.RoleHolders(ctx, q, []string{"s1"}, Moderator, Supporter)
	check("scope s1", got, err, ids("b", "m", "sp"))
}

func TestModel14Managed(t *testing.T) {
	w := newWorld14(t)
	ctx := context.Background()
	managed := func(user string) []string {
		t.Helper()
		m, err := w.c.Managed(ctx, Actor{ID: w.ids[user], Role: Supporter})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for id := range m {
			out = append(out, id)
		}
		return sortedIDs(out...)
	}
	names := func(n ...string) []string {
		var out []string
		for _, x := range n {
			out = append(out, w.ids[x])
		}
		return sortedIDs(out...)
	}
	// a administers z1 (area a) and z2 (area a,b); b only z2.
	if got := managed("a"); !slices.Equal(got, names("b", "m", "sp", "pend")) {
		t.Errorf("a manages %v", got)
	}
	if got := managed("b"); !slices.Equal(got, names("a", "m")) {
		t.Errorf("b manages %v", got)
	}
	if got := managed("m"); len(got) != 0 {
		t.Errorf("m manages %v while supporters are off", got)
	}
	w.supporters(true)
	if got := managed("m"); !slices.Equal(got, names("sp")) {
		t.Errorf("m manages %v", got)
	}
	if ok, _ := w.c.MayManageUsers(ctx, Actor{ID: w.ids["m"], Role: Supporter}); !ok {
		t.Error("moderator with the supporter right may not manage users")
	}
	for _, u := range []string{"sp", "none", "pend"} {
		if ok, _ := w.c.MayManageUsers(ctx, Actor{ID: w.ids[u], Role: Supporter}); ok {
			t.Errorf("%s may manage users", u)
		}
	}
	if got, _ := w.c.Managed(ctx, Actor{ID: w.ids["admin"], Role: RCONAdmin}); len(got) != 6 {
		t.Errorf("RCON admin manages %d", len(got))
	}
}

// TopRole: the account role in the old model; in the model 1.4 the RCON
// admin or the highest role on any server, whatever users.role says.
func TestModel14TopRole(t *testing.T) {
	w := newWorld14(t)
	ctx := context.Background()
	for user, want := range map[string]Role{"admin": RCONAdmin, "a": ServerAdmin, "b": ServerAdmin, "m": Moderator, "sp": "", "none": ""} {
		role := Supporter // the placeholder role of the account (D-147)
		if user == "admin" {
			role = RCONAdmin
		}
		if got, err := w.c.TopRole(ctx, Actor{ID: w.ids[user], Role: role}); err != nil || got != want {
			t.Errorf("TopRole(%s) = %q, %v; want %q", user, got, err, want)
		}
	}
	if !IsAdmin(ServerAdmin) || !IsAdmin(RCONAdmin) || IsAdmin(Moderator) || IsAdmin("") {
		t.Error("IsAdmin")
	}
}
