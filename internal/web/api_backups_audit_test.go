// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/ops/backup"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// TestF182BackupNeedsAudit covers NFR-022: a backup is only written, given
// out and deleted together with its audit entry.
func TestF182BackupNeedsAudit(t *testing.T) {
	st := storetest.New(t)
	admin := storetest.CreateUser(t, st, storetest.User{Pseudonym: "Boss", Role: "rcon_admin"})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	dir := t.TempDir()
	s := &apiServer{store: st, backups: backup.New(st.DB, dir, log), log: log}
	ctx := context.WithValue(context.Background(), principalKey{}, auth.Principal{UserID: admin, Role: "rcon_admin", Pseudonym: "Boss", SessionHash: "0123456789abcdef"})
	exec := func(q string) {
		t.Helper()
		if _, err := st.DB.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	entries := func(action, result string) (n int) {
		t.Helper()
		if err := st.DB.QueryRow(`SELECT count(*) FROM audit_log WHERE action = ? AND result = ?`, action, result).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	files := func() []string {
		t.Helper()
		got, err := filepath.Glob(filepath.Join(dir, "*"))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	create := func(ctx context.Context) (string, error) {
		r, err := s.CreateBackup(ctx, api.CreateBackupRequestObject{})
		made, _ := r.(api.CreateBackup201JSONResponse)
		return made.Name, err
	}
	name, err := create(ctx)
	if err != nil || len(files()) != 1 {
		t.Fatalf("create = %v, files %v", err, files())
	}

	exec(`CREATE TRIGGER no_audit BEFORE INSERT ON audit_log BEGIN SELECT RAISE(ABORT, 'no audit'); END`)
	if r, err := s.DownloadBackup(ctx, api.DownloadBackupRequestObject{Name: name}); err == nil {
		t.Error("download without an audit entry")
		_ = r.(api.DownloadBackup200ApplicationoctetStreamResponse).Body.(io.Closer).Close()
	}
	fds, err := filepath.Glob("/proc/self/fd/*")
	if err != nil {
		t.Fatal(err)
	}
	for _, fd := range fds {
		if to, err := os.Readlink(fd); err == nil && to == filepath.Join(dir, name) {
			t.Error("the refused download left the file open")
		}
	}
	if _, err := s.DeleteBackup(ctx, api.DeleteBackupRequestObject{Name: name}); err == nil {
		t.Error("deleted without an audit entry")
	}
	if got := files(); len(got) != 1 || filepath.Base(got[0]) != name {
		t.Errorf("after the refused delete: %v, want %s", got, name)
	}
	before := len(files())
	if _, err := create(ctx); err == nil {
		t.Error("created without an audit entry")
	}
	if got := files(); len(got) != before {
		t.Errorf("a backup without an audit entry stays: %v", got)
	}
	exec(`DROP TRIGGER no_audit`)

	// The caller went away while the backup was written: it is kept, with
	// its entry.
	before = len(files())
	gone, leave := context.WithCancel(ctx)
	snapshot := s.backups.Snapshot
	s.backups.Snapshot = func(ctx context.Context, path string) error { leave(); return snapshot(ctx, path) }
	_, err = create(gone)
	if err != nil || len(files()) != before+1 || entries("backup.create", "ok") != 2 {
		t.Errorf("caller gone: %v, files %v, %d entries, want 2", err, files(), entries("backup.create", "ok"))
	}

	// The entry stands before the effect; a delete that fails then has one more.
	if err := os.WriteFile(filepath.Join(dir, name), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o500); err != nil { //nolint:gosec // a directory, made read-only
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) //nolint:gosec // for the clean-up of the test
	_, err = s.DeleteBackup(ctx, api.DeleteBackupRequestObject{Name: name})
	if p := (*problem)(nil); !errors.As(err, &p) || p.status != http.StatusInternalServerError || p.code != "backup.failed" {
		t.Errorf("delete that fails = %v", err)
	}
	if ok, failed := entries("backup.delete", "ok"), entries("backup.delete", "error"); ok != 1 || failed != 1 {
		t.Errorf("entries of the failed delete: ok %d, error %d, want 1 and 1", ok, failed)
	}
}
