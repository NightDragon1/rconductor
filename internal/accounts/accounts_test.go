// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package accounts

import (
	"bytes"
	"context"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
	"github.com/NightDragon1/rconductor/internal/users"
)

type mails struct {
	mu   sync.Mutex
	sent map[string]int
}

func (m *mails) SendDeletionNotice(_ context.Context, to string, _ time.Time) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent[to]++
	return ""
}

func (m *mails) count(to string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.sent[to]
}

type fixture struct {
	t       *testing.T
	st      *store.Store
	job     *Job
	now     time.Time
	mails   *mails
	revoked []string
	mu      sync.Mutex
}

var t0 = time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)

const day = 24 * time.Hour

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st := storetest.New(t)
	log := logging.New(&bytes.Buffer{}, "panel", config.Log{Format: "json"}).Module("users")
	checker := perm.NewChecker(st, log)
	checker.UseModelV2()
	f := &fixture{t: t, st: st, now: t0, mails: &mails{sent: map[string]int{}}}
	u := users.NewService(st, checker, log, func(_ context.Context, id, _, _ string) error {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.revoked = append(f.revoked, id)
		return nil
	})
	u.SetClock(func() time.Time {
		f.mu.Lock()
		defer f.mu.Unlock()
		return f.now
	})
	if err := users.EnsureModelV2Defaults(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	f.job = New(st, u, f.mails, log)
	return f
}

func (f *fixture) at(d time.Duration) {
	f.t.Helper()
	f.mu.Lock()
	f.now = t0.Add(d)
	f.mu.Unlock()
	if err := f.job.Run(context.Background()); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.st.DB.ExecContext(context.Background(), q, args...); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

func (f *fixture) member(name, email string) string {
	f.t.Helper()
	id := storetest.CreateUser(f.t, f.st, storetest.User{Pseudonym: name, Role: "supporter"})
	f.exec(`UPDATE users SET email = ? WHERE id = ?`, email, id)
	return id
}

func (f *fixture) deleted(id string) bool {
	f.t.Helper()
	var n int
	if err := f.st.DB.QueryRow(`SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NOT NULL`, id).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n == 1
}

// TestCountdownMailsAndDeletion (ROLE-017): the first run starts the
// countdown, the notices go 14, 7 and 2 days ahead, each once, and the
// account goes at the end with its sessions. The RCON admin, the
// emergency admin, a server admin and an account with an active
// assignment stay; an assignment waiting for approval does not count.
func TestCountdownMailsAndDeletion(t *testing.T) {
	f := newFixture(t)
	lonely := f.member("lonely", "lonely@example.org")
	noMail := f.member("nomail", "")
	rcon := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "root", Role: "rcon_admin"})
	admin := f.member("admin", "admin@example.org")
	mod := f.member("mod", "mod@example.org")
	waiting := f.member("waiting", "waiting@example.org")
	f.exec(`INSERT INTO servers (id, name, created_at, updated_at) VALUES ('s1', 's1', 't', 't')`)
	f.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES ('s1', ?, ?, 't')`, admin, rcon)
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('z1', ?, 'Z', 't')`, admin)
	f.exec(`INSERT INTO command_lists (id, name, owner_id, created_at, updated_at) VALUES ('l1', 'l1', ?, 't', 't')`, admin)
	f.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('a1', ?, 'z1', 'moderator', 'l1', ?, 't')`, mod, admin)
	f.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, status, assigned_by, created_at) VALUES ('a2', ?, 'z1', 'supporter', 'l1', 'pending_approval', ?, 't')`, waiting, admin)

	for _, c := range []struct {
		at    time.Duration
		mails int
	}{{0, 0}, {75 * day, 0}, {76 * day, 1}, {76*day + time.Hour, 1}, {83 * day, 2}, {88 * day, 3}, {89 * day, 3}} {
		f.at(c.at)
		if got := f.mails.count("lonely@example.org"); got != c.mails {
			t.Fatalf("after %v: %d mails, want %d", c.at, got, c.mails)
		}
	}
	if f.deleted(lonely) {
		t.Fatal("deleted before the end of the countdown")
	}
	f.at(90 * day)
	for _, id := range []string{lonely, noMail, waiting} {
		if !f.deleted(id) {
			t.Errorf("%s not deleted at the end of the countdown", id)
		}
	}
	for _, id := range []string{rcon, admin, mod} {
		if f.deleted(id) {
			t.Errorf("%s deleted", id)
		}
	}
	if f.mails.count("admin@example.org")+f.mails.count("mod@example.org") != 0 {
		t.Error("a mail to an account with a role")
	}
	if f.mails.count("waiting@example.org") != 3 {
		t.Errorf("waiting got %d mails, want 3", f.mails.count("waiting@example.org"))
	}
	var n int
	if err := f.st.DB.QueryRow(`SELECT count(*) FROM assignments WHERE user_id = ?`, waiting).Scan(&n); err != nil || n != 0 {
		t.Fatalf("assignments of the deleted account: %d, %v", n, err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.revoked) != 3 {
		t.Fatalf("sessions ended for %v, want the 3 deleted accounts", f.revoked)
	}
}

// TestCountdownShortRetention (D-139): with 8 days the notices 14 and 7
// days ahead fall with the start; only the one 2 days ahead goes.
func TestCountdownShortRetention(t *testing.T) {
	f := newFixture(t)
	f.exec(`UPDATE settings SET value = '"192h0m0s"' WHERE key = ?`, users.SettingUnassignedRetention)
	f.member("short", "short@example.org")
	for h := 0; h <= 7*24; h += 6 {
		f.at(time.Duration(h) * time.Hour)
	}
	if got := f.mails.count("short@example.org"); got != 1 {
		t.Fatalf("%d mails, want 1", got)
	}
}

// TestAssignmentResetsCountdown (D-124): an active assignment ends the
// countdown and its mails; losing it later starts a new full one.
func TestAssignmentResetsCountdown(t *testing.T) {
	f := newFixture(t)
	id := f.member("back", "back@example.org")
	f.at(0)
	f.at(80 * day)
	if f.mails.count("back@example.org") != 1 {
		t.Fatal("no notice 14 days ahead")
	}
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('z1', '', 'Z', 't')`)
	f.exec(`INSERT INTO command_lists (id, name, owner_id, created_at, updated_at) VALUES ('l1', 'l1', ?, 't', 't')`, id)
	f.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('a1', ?, 'z1', 'moderator', 'l1', ?, 't')`, id, id)
	f.at(81 * day)
	f.at(95 * day)
	if f.deleted(id) {
		t.Fatal("deleted with an active assignment")
	}
	f.exec(`DELETE FROM assignments`)
	f.at(100 * day)
	for _, d := range []time.Duration{76, 83, 88, 89} {
		f.at(100*day + d*day)
	}
	if f.deleted(id) {
		t.Fatal("the new countdown did not start at the loss of the assignment")
	}
	if got := f.mails.count("back@example.org"); got != 4 {
		t.Fatalf("%d mails, want 1 + 3 of the new countdown", got)
	}
	f.at(100*day + 90*day)
	if !f.deleted(id) {
		t.Fatal("not deleted at the end of the new countdown")
	}
}

// TestParallelRuns: the schedule and a test hook at the same time send
// every notice once.
func TestParallelRuns(t *testing.T) {
	f := newFixture(t)
	f.member("twice", "twice@example.org")
	f.at(0)
	f.mu.Lock()
	f.now = t0.Add(76 * day)
	f.mu.Unlock()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if err := f.job.Run(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if got := f.mails.count("twice@example.org"); got != 1 {
		t.Fatalf("%d mails, want 1", got)
	}
}
