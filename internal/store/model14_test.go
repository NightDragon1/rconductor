// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package store_test

// ROLE-018: the migration of the rights model (00027, 00028) on the
// fixture testdata/model14/fixture.db (schema 00026, written by
// internal/perm TestModel14Fixture). Equivalence: the effective rights of
// every user on every server equal testdata/model14/golden.json, which
// the old checker computed. Abort: an error in the middle of 00027 leaves
// schema 00026, the data and the triggers as they were.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/migrations"
)

func openFixture(t *testing.T) *store.Store {
	t.Helper()
	raw, err := os.ReadFile("testdata/model14/fixture.db")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "rconductor.db"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	return st
}

func schemaVersion(t *testing.T, db *sql.DB) int64 {
	t.Helper()
	var v int64
	if err := db.QueryRowContext(context.Background(), `SELECT max(version_id) FROM goose_db_version WHERE is_applied = 1`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

// snapshot is the schema (tables, indexes, triggers) and a hash of every
// table's rows.
func snapshot(t *testing.T, db *sql.DB) string {
	t.Helper()
	ctx := context.Background()
	rows, err := db.QueryContext(ctx, `SELECT type, name, coalesce(sql, '') FROM sqlite_master WHERE name NOT LIKE 'sqlite_%' ORDER BY type, name`)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	var tables []string
	func() {
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var typ, name, q string
			if err := rows.Scan(&typ, &name, &q); err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&out, "%s %s %s\n", typ, name, q)
			if typ == "table" {
				tables = append(tables, name)
			}
		}
	}()
	for _, tb := range tables {
		fmt.Fprintf(&out, "rows %s %s\n", tb, tableHash(t, db, tb))
	}
	return out.String()
}

// tableHash is a hash of every row of a table.
func tableHash(t *testing.T, db *sql.DB, table string) string {
	t.Helper()
	r, err := db.QueryContext(context.Background(), `SELECT * FROM "`+table+`" ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	cols, _ := r.Columns()
	h := sha256.New()
	for r.Next() {
		vals := make([]any, len(cols))
		ptrs := make([]any, len(cols))
		for i := range vals {
			ptrs[i] = &vals[i]
		}
		if err := r.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		_, _ = fmt.Fprintf(h, "%v\n", vals)
	}
	return hex.EncodeToString(h.Sum(nil))
}

type effectiveRight struct {
	User        string   `json:"user"`
	Server      string   `json:"server"`
	Role        string   `json:"role"`
	AllCommands bool     `json:"all_commands"`
	Agent       bool     `json:"agent"`
	Commands    []string `json:"commands"`
}

func TestROLE018Equivalence(t *testing.T) {
	ctx := context.Background()
	st := openFixture(t)
	if v := schemaVersion(t, st.DB); v != 26 {
		t.Fatalf("fixture at schema %d, want 26", v)
	}
	// A command of 1.0, stored without the author's role (D-067).
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO audit_log (id, ts, kind, actor_id, server_id, action, result)
		SELECT 'cmd-10', 't', 'command', id, 's1', 'cmd.sent', 'ok' FROM users WHERE pseudonym = 'm'`); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log := logging.New(&logs, "panel", config.Log{Format: "json"})
	if _, err := st.Migrate(ctx, log.Root(), store.MigrateOptions{}); err != nil {
		t.Fatalf("migrate: %v\n%s", err, logs.String())
	}
	var role string
	if err := st.DB.QueryRowContext(ctx, `SELECT coalesce(actor_role, '') FROM audit_log WHERE id = 'cmd-10'`).Scan(&role); err != nil || role != "moderator" {
		t.Errorf("command of 1.0 after the migration: role %q, %v; want moderator (D-067)", role, err)
	}
	c := perm.NewChecker(st, log.Module("perm"))

	names := map[string]string{}
	for _, p := range pairs(t, st.DB, `SELECT id, name FROM servers WHERE deleted_at IS NULL`) {
		names[p[0]] = p[1]
	}
	type user struct{ id, name string }
	var users []user
	for _, p := range pairs(t, st.DB, `SELECT id, pseudonym FROM users WHERE deleted_at IS NULL ORDER BY pseudonym`) {
		users = append(users, user{p[0], p[1]})
	}

	var got []effectiveRight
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
			got = append(got, effectiveRight{User: u.name, Server: name, Role: string(r.RoleOn(sid)), AllCommands: s.AllCommands, Agent: s.Agent, Commands: cmds})
		}
	}
	slices.SortFunc(got, func(a, b effectiveRight) int {
		if a.User != b.User {
			return cmpStr(a.User, b.User)
		}
		return cmpStr(a.Server, b.Server)
	})
	b, _ := json.MarshalIndent(got, "", "  ")
	want, err := os.ReadFile("testdata/model14/golden.json")
	if err != nil {
		t.Fatal(err)
	}
	if string(append(b, '\n')) != string(want) {
		t.Fatalf("effective rights after the migration differ from the golden file:\n%s\nlog:\n%s", b, logs.String())
	}
	// The report (D-105): the dropped groups and the prefix conflict.
	for _, ev := range []string{"db.migrate.rights_model_report"} {
		if !bytes.Contains(logs.Bytes(), []byte(ev)) {
			t.Errorf("no log event %s", ev)
		}
	}
}

func pairs(t *testing.T, db *sql.DB, q string) [][2]string {
	t.Helper()
	rows, err := db.QueryContext(context.Background(), q)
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
	return out
}

func cmpStr(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

func TestROLE018AbortLeavesSchema26(t *testing.T) {
	ctx := context.Background()
	st := openFixture(t)
	before := snapshot(t, st.DB)
	restore := migrations.InjectModel14Fault(func(step string) error {
		if step == "assignments" {
			return errors.New("injected fault")
		}
		return nil
	})
	defer restore()
	var logs bytes.Buffer
	log := logging.New(&logs, "panel", config.Log{Format: "json"})
	if _, err := st.Migrate(ctx, log.Root(), store.MigrateOptions{}); err == nil {
		t.Fatal("migration with a fault in 00027 succeeded")
	}
	if v := schemaVersion(t, st.DB); v != 26 {
		t.Fatalf("schema %d after the abort, want 26", v)
	}
	if after := snapshot(t, st.DB); after != before {
		t.Fatalf("schema, data or triggers changed by the aborted migration:\nbefore:\n%s\nafter:\n%s", before, after)
	}
}
