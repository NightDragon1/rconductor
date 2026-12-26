// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

func candidateNames(cs []Candidate) []string {
	out := []string{}
	for _, c := range cs {
		out = append(out, c.Pseudonym)
	}
	return out
}

// TestCandidatesAcrossAreas (ROLE-014, ROLE-016 Rev 3): a server admin
// finds a moderator of a foreign area and invites him into his own zone,
// never in the zone of another server admin; he sees the picture of a
// candidate, not of anyone else.
func TestCandidatesAcrossAreas(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	if _, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"}); err != nil {
		t.Fatal(err)
	}
	got, err := f.svc.AssignmentCandidates(ctx, f.as("za"), "U1", []string{"zz"})
	if err != nil || !slices.Equal(candidateNames(got), []string{"u1"}) || got[0].ID != f.ids["u1"] || got[0].HasAvatar {
		t.Fatalf("search = %+v, %v", got, err)
	}
	// He could not see u1 before: u1 gets an invitation (F-RC4-1).
	if _, inv, err := newInvites(t, f.fixture).AssignOrInvite(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); err != nil || inv == nil {
		t.Fatalf("assign a moderator of a foreign area: %+v, %v", inv, err)
	}
	if _, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("zone of another server admin: %v", err)
	}
	// /users stays as it was: neither the invited moderator before his
	// accept nor u2.
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("an invited account through /users: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u2"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("a candidate through /users: %v", err)
	}

	// The picture: of a candidate yes; of the RCON admin, a locked
	// account or for a moderator not.
	p := NewProfiles(f.svc, nil, nil)
	f.exec(`UPDATE users SET avatar = x'89', avatar_type = 'image/png'`)
	if _, _, err := p.Avatar(ctx, f.as("za"), f.ids["u2"]); err != nil {
		t.Errorf("picture of a candidate: %v", err)
	}
	if _, _, err := p.Avatar(ctx, f.as("za"), f.ids["admin"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("picture of the RCON admin: %v", err)
	}
	if _, _, err := p.Avatar(ctx, f.as("zm"), f.ids["u2"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("picture for a moderator: %v", err)
	}
	f.exec(`UPDATE users SET disabled_at = 't' WHERE id = ?`, f.ids["u2"])
	if _, _, err := p.Avatar(ctx, f.as("za"), f.ids["u2"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("picture of a locked account: %v", err)
	}
	if got, err := f.svc.AssignmentCandidates(ctx, f.as("za"), "u2", nil); err != nil || len(got) != 0 {
		t.Errorf("a locked account is listed: %+v, %v", got, err)
	}
}

// TestCandidateExclusions (ROLE-016 Rev 3): never the caller, RCON
// admins, the emergency account, locked accounts, the server admins of
// the area of the given zones or users assigned in one of them; only the
// RCON admin and server admins search; a foreign zone is 404.
func TestCandidateExclusions(t *testing.T) {
	f := newZoneFixture(t)
	coAdminZone(f)
	ctx := context.Background()
	storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "zemergency", Role: "rcon_admin", Emergency: true})
	storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "zadmin2", Role: "rcon_admin"})
	storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "zlocked", Disabled: true})
	listed := func(as, name string, zones ...string) bool {
		t.Helper()
		got, err := f.svc.AssignmentCandidates(ctx, f.as(as), name, zones)
		if err != nil {
			t.Fatalf("search %s as %s: %v", name, as, err)
		}
		return slices.Contains(candidateNames(got), name)
	}
	for _, c := range []struct {
		what, as, name string
		zones          []string
		want           bool
	}{
		{"the caller", "za", "za", nil, false},
		{"the RCON admin", "za", "admin", nil, false},
		{"another RCON admin", "za", "zadmin2", nil, false},
		{"the emergency account", "za", "zemergency", nil, false},
		{"a locked account", "za", "zlocked", nil, false},
		{"a user assigned in the zone", "za", "zm", []string{"zz"}, false},
		{"a user assigned elsewhere", "za", "zm", nil, true},
		{"a co-admin of the area of the zone", "za", "u2", []string{"zx"}, false},
		{"a co-admin, another zone", "za", "u2", []string{"zz"}, true},
		{"a server admin of another area", "za", "zb", []string{"zz"}, true},
		{"the server admin of the area for the RCON admin", "admin", "za", []string{"zz"}, false},
		{"one of two zones", "admin", "zb", []string{"zz", "zy"}, false},
		{"a server admin for the RCON admin", "admin", "za", []string{"zy"}, true},
	} {
		if got := listed(c.as, c.name, c.zones...); got != c.want {
			t.Errorf("%s (%s as %s in %v): listed %v, want %v", c.what, c.name, c.as, c.zones, got, c.want)
		}
	}
	for _, c := range []struct {
		as, q string
		zones []string
		want  error
	}{
		{"zm", "u1", nil, ErrForbidden},
		{"u1", "zm", nil, ErrForbidden},
		{"za", "u1", []string{"zy"}, ErrNotFound},
		{"za", "u1", []string{"nope"}, ErrNotFound},
		{"admin", "u1", []string{"nope"}, ErrNotFound},
	} {
		if _, err := f.svc.AssignmentCandidates(ctx, f.as(c.as), c.q, c.zones); !errors.Is(err, c.want) {
			t.Errorf("%s searches %q in %v: %v, want %v", c.as, c.q, c.zones, err, c.want)
		}
	}
}

// TestCandidateInput: at least 2 and at most 64 characters, at most 50
// zones; at most 20 hits.
func TestCandidateInput(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	for _, c := range []struct {
		name  string
		q     string
		zones []string
	}{
		{"one character", "u", nil},
		{"empty", "", nil},
		{"65 characters", strings.Repeat("u", 65), nil},
		{"51 zones", "u1", slices.Repeat([]string{"zz"}, 51)},
	} {
		var inv *InvalidError
		if _, err := f.svc.AssignmentCandidates(ctx, f.as("za"), c.q, c.zones); !errors.As(err, &inv) {
			t.Errorf("%s: %v, want invalid", c.name, err)
		}
	}
	if _, err := f.svc.AssignmentCandidates(ctx, f.as("za"), strings.Repeat("ü", 64), nil); err != nil {
		t.Errorf("64 characters: %v", err)
	}
	for i := range 21 {
		storetest.CreateUser(t, f.st, storetest.User{Pseudonym: fmt.Sprintf("many%02d", i)})
	}
	got, err := f.svc.AssignmentCandidates(ctx, f.as("za"), "MANY", nil)
	if err != nil || len(got) != MaxCandidates || got[0].Pseudonym != "many00" {
		t.Errorf("21 matching accounts: %d hits, %v", len(got), err)
	}
}

// TestCandidateRateLimit: at most users.candidates_per_minute searches
// per user and minute, then a refusal with the time left; another user
// keeps his own count, a new minute counts anew, parallel searches never
// pass the limit.
func TestCandidateRateLimit(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	now := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	f.svc.SetClock(func() time.Time { return now })
	if _, err := f.st.EnsureDefault(ctx, SettingCandidatesPerMinute, 3); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make([]error, 6)
	for i := range errs {
		wg.Go(func() { _, errs[i] = f.svc.AssignmentCandidates(ctx, f.as("za"), "u1", nil) })
	}
	wg.Wait()
	limited := 0
	for _, err := range errs {
		var rl *RateLimitedError
		switch {
		case errors.As(err, &rl):
			limited++
			if rl.RetryAfter != time.Minute {
				t.Errorf("retry after %v, want 1m", rl.RetryAfter)
			}
		case err != nil:
			t.Fatal(err)
		}
	}
	if limited != 3 {
		t.Fatalf("%d of 6 refused, want 3", limited)
	}
	if _, err := f.svc.AssignmentCandidates(ctx, f.as("admin"), "u1", nil); err != nil {
		t.Errorf("another user: %v", err)
	}
	now = now.Add(40 * time.Second)
	var rl *RateLimitedError
	if _, err := f.svc.AssignmentCandidates(ctx, f.as("za"), "u1", nil); !errors.As(err, &rl) || rl.RetryAfter != 20*time.Second {
		t.Errorf("after 40s: %v", err)
	}
	now = now.Add(20 * time.Second)
	if _, err := f.svc.AssignmentCandidates(ctx, f.as("za"), "u1", nil); err != nil {
		t.Errorf("a new minute: %v", err)
	}
	// A value below the minimum counts as the minimum.
	f.exec(`UPDATE settings SET value = '0' WHERE key = ?`, SettingCandidatesPerMinute)
	now = now.Add(time.Minute)
	if _, err := f.svc.AssignmentCandidates(ctx, f.as("za"), "u1", nil); err != nil {
		t.Errorf("first search with 0: %v", err)
	}
	if _, err := f.svc.AssignmentCandidates(ctx, f.as("za"), "u1", nil); !errors.As(err, &rl) {
		t.Errorf("second search with 0: %v", err)
	}
}
