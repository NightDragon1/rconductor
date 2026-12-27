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

// NFR-007, D-339: after 00032 and 00033 an existing account has no language
// and an existing message no code; both keep the rest, and a new language
// leaves the version of the user alone. The way back works too.
func TestNFR007LanguageMigration(t *testing.T) {
	s := openStore(t, filepath.Join(t.TempDir(), "data"))
	ctx := context.Background()
	p, err := goose.NewProvider(goose.DialectSQLite3, s.DB, migrations.SQLite(), goose.WithGoMigrations(migrations.SQLiteGo()...))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 31); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO users (id, pseudonym, role, password_hash, created_at, updated_at)
		VALUES ('u', 'kim', 'member', 'x', 't', 't');
		INSERT INTO messages (id, sender_pseudonym, audience, text, created_at) VALUES ('m', 'RCONductor', 'users', 'old text', 't')`); err != nil {
		t.Fatal(err)
	}
	if _, err := p.UpTo(ctx, 33); err != nil {
		t.Fatal(err)
	}
	var lang, code, params sql.NullString
	var before, after int64
	var text string
	if err := s.DB.QueryRowContext(ctx, `SELECT language, version FROM users WHERE id = 'u'`).Scan(&lang, &before); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT text, code, params FROM messages WHERE id = 'm'`).Scan(&text, &code, &params); err != nil {
		t.Fatal(err)
	}
	if lang.Valid || code.Valid || params.Valid || text != "old text" {
		t.Errorf("language %v, code %v, params %v, text %q; want none and the old text", lang, code, params, text)
	}
	if _, err := s.DB.ExecContext(ctx, `UPDATE users SET language = 'de' WHERE id = 'u'`); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT version FROM users WHERE id = 'u'`).Scan(&after); err != nil {
		t.Fatal(err)
	}
	if after != before {
		t.Errorf("version of the user %d after a change of the language, want %d", after, before)
	}
	if _, err := p.DownTo(ctx, 31); err != nil {
		t.Fatal(err)
	}
	if err := s.DB.QueryRowContext(ctx, `SELECT text FROM messages WHERE id = 'm'`).Scan(&text); err != nil || text != "old text" {
		t.Errorf("message after the way back: %q, %v", text, err)
	}
}
