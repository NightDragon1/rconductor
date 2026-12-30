// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"syscall"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/ops/backup"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// NFR-022: every failure of a manual backup has the status and code of the
// contract and stands in the audit log.
func TestNFR022BackupFailures(t *testing.T) {
	st := storetest.New(t)
	adminID := storetest.CreateUser(t, st, storetest.User{Pseudonym: "Boss", Role: "rcon_admin"})
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	b := backup.New(st.DB, t.TempDir(), log)
	s := &apiServer{store: st, backups: b, log: log}
	ctx := context.WithValue(context.Background(), principalKey{}, auth.Principal{UserID: adminID, Role: "rcon_admin", Pseudonym: "Boss", SessionHash: "0123456789abcdef"})
	create := func() *problem {
		t.Helper()
		_, err := s.CreateBackup(ctx, api.CreateBackupRequestObject{})
		var p *problem
		if !errors.As(err, &p) {
			t.Fatalf("create = %v, want a problem", err)
		}
		return p
	}
	expect := func(what string, p *problem, status int, code string) {
		t.Helper()
		if p.status != status || p.code != code {
			t.Errorf("%s: %d %s, want %d %s", what, p.status, p.code, status, code)
		}
		var n int
		if err := st.DB.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'backup.create' AND result = 'error' AND reason_code = ?`, code).Scan(&n); err != nil || n != 1 {
			t.Errorf("%s: %d audit entries (%v), want 1", what, n, err)
		}
	}
	b.Snapshot = func(context.Context, string) error { return errors.New("secret /path") }
	p := create()
	expect("failed", p, http.StatusInternalServerError, "backup.failed")
	if p.detail != "the backup failed" {
		t.Errorf("detail %q names more than the failure", p.detail)
	}
	b.Snapshot = func(_ context.Context, path string) error {
		return &os.PathError{Op: "write", Path: path, Err: syscall.ENOSPC}
	}
	expect("full disk", create(), http.StatusInsufficientStorage, "backup.no_space")
	started, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	b.Snapshot = func(context.Context, string) error { close(started); <-release; return errors.New("over") }
	go func() { _, _ = b.Manual(context.Background()); close(done) }()
	<-started
	expect("running", create(), http.StatusConflict, "backup.running")
	close(release)
	<-done
}

// NFR-022: writing and downloading a backup may take 10 minutes, every
// other call keeps the deadline of the server.
func TestNFR022WriteDeadline(t *testing.T) {
	h := withBodyLimit(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	for _, c := range []struct {
		method, path string
		long         bool
	}{
		{http.MethodPost, "/api/v1/backups", true},
		{http.MethodGet, "/api/v1/backups/a.db/file", true},
		{http.MethodGet, "/api/v1/backups", false},
		{http.MethodDelete, "/api/v1/backups/a.db", false},
		{http.MethodGet, "/api/v1/servers", false},
	} {
		w := &deadlineWriter{ResponseWriter: httptest.NewRecorder()}
		before := time.Now()
		h.ServeHTTP(w, httptest.NewRequestWithContext(context.Background(), c.method, c.path, nil))
		if long := !w.deadline.Before(before.Add(10 * time.Minute)); long != c.long {
			t.Errorf("%s %s: deadline %v, long %v", c.method, c.path, w.deadline, c.long)
		}
	}
}
