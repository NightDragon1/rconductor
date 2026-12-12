// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package perm

import (
	"context"
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// The rights fixture of the model change in 1.4 (ROLE-018, Design 9.2): a
// database with the old model and the golden file of the effective rights
// the old checker computes on it. The migration test of 1.4 migrates the
// same database and compares the new checker with the golden file.
//
//	go test ./internal/perm -run TestModel14Fixture -update-model14
//
// writes both files anew; without the flag the test checks that the old
// checker still gives the golden file on the stored database.
var updateModel14 = flag.Bool("update-model14", false, "write the model 1.4 rights fixture and its golden file")

const model14Dir = "../store/testdata/model14"

// EffectiveRight is one line of the golden file: what a user may do on a
// server, by pseudonym and server name, so that the file does not depend
// on IDs.
type EffectiveRight struct {
	User        string   `json:"user"`
	Server      string   `json:"server"`
	Role        Role     `json:"role"`
	AllCommands bool     `json:"all_commands"`
	Agent       bool     `json:"agent"`
	Commands    []string `json:"commands"`
}

// model14World extends the world of perm_test.go by what the migration
// must carry over: a second server admin on the same group (a shared
// area), a single-server grant beside a group grant with another list, a
// moderator with two lists on one server, supporter grants on a subset of
// a group, a say prefix conflict between two groups whose servers share a
// pattern, a settings row with scope server_group, an unused list, a
// moderator without any grant and a general user group.
func model14World(t *testing.T) *world {
	t.Helper()
	w := newWorld(t)
	w.exec(`INSERT INTO settings (id, key, value, updated_at) VALUES ('set-sup', 'supporters.enabled', 'true', 't')
		ON CONFLICT (key, scope_type, scope_id) DO UPDATE SET value = 'true'`)
	w.exec(`UPDATE users SET supporters_allowed = 1 WHERE id = ?`, w.ids["m"])

	w.ids["sa3"] = storetest.CreateUser(t, w.st, storetest.User{Pseudonym: "sa3", Role: "server_admin"})
	w.exec(`INSERT INTO admin_scopes (id, user_id, server_group_id, assigned_by, created_at) VALUES ('as4', ?, 'mc', ?, 't')`, w.ids["sa3"], w.ids["admin"])
	w.ids["m3"] = storetest.CreateUser(t, w.st, storetest.User{Pseudonym: "m3", Role: "moderator"})
	w.ids["m4"] = storetest.CreateUser(t, w.st, storetest.User{Pseudonym: "m4", Role: "moderator"})
	w.ids["sup2"] = storetest.CreateUser(t, w.st, storetest.User{Pseudonym: "sup2", Role: "supporter"})
	w.ids["idle"] = storetest.CreateUser(t, w.st, storetest.User{Pseudonym: "idle", Role: "moderator"})
	w.ids["nobody"] = storetest.CreateUser(t, w.st, storetest.User{Pseudonym: "nobody", Role: "supporter"})

	// s6, s7 in group pvp of sa; s6 also in mc2 with another prefix.
	for _, s := range []string{"s6", "s7"} {
		w.exec(`INSERT INTO servers (id, name, created_at, updated_at) VALUES (?, ?, 't', 't')`, s, s)
	}
	w.exec(`INSERT INTO server_groups (id, name, created_at, updated_at) VALUES ('pvp', 'PvP', 't', 't'), ('mc2', 'mc2', 't', 't')`)
	w.exec(`INSERT INTO server_group_members VALUES ('pvp', 's6'), ('pvp', 's7'), ('mc2', 's6')`)
	w.exec(`INSERT INTO admin_scopes (id, user_id, server_group_id, assigned_by, created_at) VALUES ('as5', ?, 'pvp', ?, 't')`, w.ids["sa"], w.ids["admin"])
	w.exec(`INSERT INTO settings (id, key, value, scope_type, scope_id, updated_at) VALUES
		('set-p1', 'say_prefix', '"[MC]"', 'server_group', 'mc', 't'),
		('set-p2', 'say_prefix', '"[PvP]"', 'server_group', 'pvp', 't'),
		('set-p3', 'say_prefix', '"[MC2]"', 'server_group', 'mc2', 't')`)

	// l4 (owner sa): a second list of m3 on s6 beside l1 by a single grant;
	// l5 (owner sa) unused.
	for l, entries := range map[string][][2]any{"l4": {{"ban", 0}, {"say", 1}}, "l5": {{"stop", 0}}} {
		w.exec(`INSERT INTO command_lists (id, name, owner_id, created_at, updated_at) VALUES (?, ?, ?, 't', 't')`, l, l, w.ids["sa"])
		for i, e := range entries {
			w.exec(`INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES (?, ?, ?, ?)`, l+string(rune('a'+i)), l, e[0], e[1])
		}
	}
	w.exec(`INSERT INTO user_groups (id, name, kind, owner_id, command_list_id, created_at, updated_at) VALUES
		('mg4', 'mg4', 'moderator', ?, 'l4', 't', 't'), ('gen', 'friends', 'general', ?, NULL, 't', 't')`, w.ids["sa"], w.ids["sa"])
	for _, m := range [][2]string{{"mg1", "m3"}, {"mg4", "m3"}, {"mg1", "m4"}, {"gen", "m4"}, {"mg1", "idle"}} {
		w.exec(`INSERT INTO user_group_members (user_group_id, user_id, added_by, created_at) VALUES (?, ?, ?, 't')`, m[0], w.ids[m[1]], w.ids["sa"])
	}
	w.exec(`INSERT INTO grants (id, user_group_id, user_id, server_group_id, granted_by, created_at) VALUES ('g6', 'mg1', ?, 'pvp', ?, 't')`, w.ids["m3"], w.ids["sa"])
	w.exec(`INSERT INTO grants (id, user_group_id, user_id, server_id, granted_by, created_at) VALUES ('g7', 'mg4', ?, 's6', ?, 't')`, w.ids["m3"], w.ids["sa"])
	w.exec(`INSERT INTO grants (id, user_group_id, user_id, server_id, granted_by, created_at) VALUES ('g8', 'mg1', ?, 's7', ?, 't')`, w.ids["m4"], w.ids["sa"])
	w.exec(`UPDATE users SET supporters_allowed = 1 WHERE id = ?`, w.ids["m3"])
	w.exec(`INSERT INTO supporter_grants (id, supporter_id, moderator_id, server_id, granted_by, created_at) VALUES ('sg-s6', ?, ?, 's6', ?, 't')`,
		w.ids["sup2"], w.ids["m3"], w.ids["m3"])
	w.c.Invalidate()
	return w
}

// effectiveRights lists the rights of every active user on every server
// that is not deleted, ordered by user and server.
func effectiveRights(t *testing.T, ctx context.Context, st *store.Store, c *Checker) []EffectiveRight {
	t.Helper()
	type user struct{ id, name string }
	var users []user
	for _, p := range pairs(t, ctx, st, `SELECT id, pseudonym FROM users WHERE deleted_at IS NULL ORDER BY pseudonym`) {
		users = append(users, user{p[0], p[1]})
	}
	names := map[string]string{}
	for _, p := range pairs(t, ctx, st, `SELECT id, name FROM servers WHERE deleted_at IS NULL`) {
		names[p[0]] = p[1]
	}
	var out []EffectiveRight
	for _, u := range users {
		r, err := c.For(ctx, u.id)
		if err != nil {
			t.Fatal(err)
		}
		for _, sid := range r.ServerIDs() {
			name, ok := names[sid]
			if !ok {
				continue
			}
			s, _ := r.Server(sid)
			cmds := append([]string{}, s.Commands...)
			slices.Sort(cmds)
			out = append(out, EffectiveRight{User: u.name, Server: name, Role: r.Role, AllCommands: s.AllCommands, Agent: s.Agent, Commands: cmds})
		}
	}
	slices.SortFunc(out, func(a, b EffectiveRight) int {
		if a.User != b.User {
			if a.User < b.User {
				return -1
			}
			return 1
		}
		if a.Server < b.Server {
			return -1
		}
		if a.Server > b.Server {
			return 1
		}
		return 0
	})
	return out
}

// pairs reads a query of two text columns.
func pairs(t *testing.T, ctx context.Context, st *store.Store, q string) [][2]string {
	t.Helper()
	rows, err := st.DB.QueryContext(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out [][2]string
	for rows.Next() {
		var p [2]string
		if err := rows.Scan(&p[0], &p[1]); err != nil {
			t.Fatal(err)
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestModel14Fixture(t *testing.T) {
	ctx := context.Background()
	dbFile := filepath.Join(model14Dir, "fixture.db")
	golden := filepath.Join(model14Dir, "golden.json")
	if *updateModel14 {
		w := model14World(t)
		if err := os.MkdirAll(model14Dir, 0o755); err != nil {
			t.Fatal(err)
		}
		_ = os.Remove(dbFile)
		if _, err := w.st.DB.ExecContext(ctx, `VACUUM INTO ?`, dbFile); err != nil {
			t.Fatal(err)
		}
		b, err := json.MarshalIndent(effectiveRights(t, ctx, w.st, w.c), "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	// The stored database, opened from a copy: the old checker gives the
	// golden file.
	dir := t.TempDir()
	raw, err := os.ReadFile(dbFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "rconductor.db"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	c := NewChecker(st, logging.New(os.Stderr, "panel", config.Log{Format: "json"}).Module("perm"))
	got, err := json.MarshalIndent(effectiveRights(t, ctx, st, c), "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(append(got, '\n')) != string(want) {
		t.Fatalf("effective rights on the fixture differ from %s:\n%s", golden, got)
	}
}
