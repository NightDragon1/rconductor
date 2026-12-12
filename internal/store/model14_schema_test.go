// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/NightDragon1/rconductor/migrations"
)

// TestModel14Schema checks the constraints of 00025 and 00026 the model
// 1.4 relies on (Design 9.1), and that down and up again keep the
// invitations of the old model.
func TestModel14Schema(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	exec := func(q string, args ...any) error {
		_, err := s.DB.ExecContext(ctx, q, args...)
		return err
	}
	must := func(q string, args ...any) {
		t.Helper()
		if err := exec(q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	must(`INSERT INTO users (id, pseudonym, role, password_hash, created_at, updated_at) VALUES ('u1', 'u1', 'rcon_admin', 'x', 't', 't'), ('u2', 'u2', 'moderator', 'x', 't', 't')`)
	must(`INSERT INTO servers (id, name, created_at, updated_at) VALUES ('s1', 's1', 't', 't')`)
	must(`INSERT INTO command_lists (id, name, owner_id, created_at, updated_at) VALUES ('l1', 'l1', 'u1', 't', 't')`)
	must(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z1', 'u1', 'Z', 0, 't'), ('zu', 'u1', 'Unassigned', 1, 't')`)

	for _, c := range []struct{ what, q string }{
		{"same zone name in an area", `INSERT INTO zones (id, area_key, name, created_at) VALUES ('z2', 'u1', 'z', 't')`},
		{"second Unassigned zone", `INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z3', 'u1', 'Other', 1, 't')`},
		{"supporter with the supporter right", `INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, may_manage_supporters, assigned_by, created_at) VALUES ('a0', 'u2', 'z1', 'supporter', 'l1', 1, 'u1', 't')`},
		{"unknown status", `INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, status, assigned_by, created_at) VALUES ('a0', 'u2', 'z1', 'moderator', 'l1', 'x', 'u1', 't')`},
		{"second email change of a user", `INSERT INTO email_changes (user_id, new_email, token_hash, created_at, expires_at) VALUES ('u2', 'a@b', 'h1', 't', 't'), ('u2', 'c@d', 'h2', 't', 't')`},
	} {
		if err := exec(c.q); err == nil {
			t.Errorf("%s: stored", c.what)
		}
	}
	must(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('z4', 'u2', 'Z', 't')`)
	must(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('a1', 'u2', 'z1', 'moderator', 'l1', 'u1', 't')`)
	if err := exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('a2', 'u2', 'z1', 'supporter', 'l1', 'u1', 't')`); err == nil {
		t.Error("second assignment of a user in a zone stored (R1)")
	}

	version := func(q string) int64 {
		t.Helper()
		var v int64
		if err := s.DB.QueryRowContext(ctx, q).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	before := version(`SELECT version FROM server_admins_version`)
	must(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES ('s1', 'u2', 'u1', 't')`)
	must(`DELETE FROM server_admins`)
	if got := version(`SELECT version FROM server_admins_version`); got != before+2 {
		t.Errorf("server_admins_version %d → %d, want +2", before, got)
	}
	uv := version(`SELECT version FROM users WHERE id = 'u2'`)
	must(`UPDATE users SET last_login_at = 't2' WHERE id = 'u2'`)
	if got := version(`SELECT version FROM users WHERE id = 'u2'`); got != uv {
		t.Error("a login raised the version of the user")
	}
	must(`UPDATE users SET disabled_at = 't2' WHERE id = 'u2'`)
	if got := version(`SELECT version FROM users WHERE id = 'u2'`); got != uv+1 {
		t.Errorf("lock: version %d, want %d", got, uv+1)
	}
	must(`UPDATE assignments SET command_list_id = 'l1' WHERE id = 'a1'`)
	if got := version(`SELECT version FROM assignments WHERE id = 'a1'`); got != 2 {
		t.Errorf("assignment version %d after a change, want 2", got)
	}

	must(`INSERT INTO invites (id, token_hash, created_by, role, created_at, expires_at) VALUES ('i1', 'h', 'u1', 'moderator', 't', 't'), ('i2', 'h2', 'u1', 'member', 't', 't')`)
	must(`INSERT INTO invite_zones (invite_id, zone_id) VALUES ('i1', 'z1')`)
	p, err := goose.NewProvider(goose.DialectSQLite3, s.DB, migrations.SQLite(), goose.WithGoMigrations(migrations.SQLiteGo()...))
	if err != nil {
		t.Fatal(err)
	}
	must(`DELETE FROM assignments`)
	if _, err := p.DownTo(ctx, 24); err != nil {
		t.Fatal(err)
	}
	if n := version(`SELECT count(*) FROM invites`); n != 1 {
		t.Errorf("%d invitations after down, want the moderator one", n)
	}
	if _, err := p.Up(ctx); err != nil {
		t.Fatal(err)
	}
}
