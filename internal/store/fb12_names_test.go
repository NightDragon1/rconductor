// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package store

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/NightDragon1/rconductor/migrations"
)

// TestFB12NamesMigration: 00030 moves the stored name into the first name
// and leaves the last name empty, for a set, an empty and a missing name.
func TestFB12NamesMigration(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "data"))
	ctx := context.Background()
	p, err := goose.NewProvider(goose.DialectSQLite3, s.DB, migrations.SQLite(), goose.WithGoMigrations(migrations.SQLiteGo()...))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 29); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO users (id, pseudonym, role, password_hash, real_name, created_at, updated_at)
		VALUES ('set', 'set', 'member', 'x', 'Kim Ng', 't', 't'), ('empty', 'empty', 'member', 'x', '', 't', 't'),
		('none', 'none', 'member', 'x', NULL, 't', 't')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 30); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"set": "Kim Ng", "empty": "", "none": ""} {
		var first, last sql.NullString
		if err := s.DB.QueryRowContext(ctx, `SELECT first_name, last_name FROM users WHERE id = ?`, id).Scan(&first, &last); err != nil {
			t.Fatal(err)
		}
		if first.String != want || last.String != "" {
			t.Errorf("%s: first %q last %q, want %q and empty", id, first.String, last.String, want)
		}
	}
}
