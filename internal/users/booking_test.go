// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// linkInvite makes an open invitation into zz by za and returns its token.
func linkInvite(t *testing.T, f *zoneFixture, iv *Invites) string {
	t.Helper()
	_, token, err := iv.CreateInZones(context.Background(), f.as("za"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil || token == "" {
		t.Fatalf("link invitation: %q, %v", token, err)
	}
	return token
}

// TestEndedAssignmentRecordsLastZoneBesideOthers (ROLE-014, ROLE-017,
// F-RC4-1, FB-20): u1 is moderator in zy of zb without a last zone and
// accepts a bound invitation of za into zz. When zb removes him from zy,
// zy becomes his last zone although he keeps the assignment in zz; when za
// removes that one, zy stays: za still cannot assign or read him.
func TestEndedAssignmentRecordsLastZoneBesideOthers(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	ay, err := f.svc.CreateAssignment(ctx, f.as("zb"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"})
	if err != nil {
		t.Fatal(err)
	}
	_, inv, err := iv.AssignOrInvite(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"})
	if err != nil || inv == nil || !inv.KeepLastZone {
		t.Fatalf("bound invitation = %+v, %v", inv, err)
	}
	if err := iv.Accept(ctx, f.as("u1"), inv.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("zb"), ay.ID); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND last_zone_id = 'zy' AND unassigned_since IS NULL`, f.ids["u1"]) != 1 {
		t.Error("the removal from zy beside the assignment in zz did not record zy as last zone")
	}
	own, err := f.svc.OwnAssignments(ctx, f.as("u1"))
	if err != nil || len(own.Assignments) != 1 {
		t.Fatalf("assignments of u1 = %+v, %v", own.Assignments, err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("za"), own.Assignments[0].ID); err != nil {
		t.Fatal(err)
	}
	if !lastZoneZY(f) || f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NOT NULL`, f.ids["u1"]) != 1 {
		t.Error("the removal of the bound assignment did not keep zy as last zone")
	}
	if _, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); !errors.Is(err, errInviteInstead) {
		t.Errorf("za assigns u1 again: %v, want an invitation instead", err)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("GET of u1 by za: %v, want ErrNotFound", err)
	}
}

// TestClaimCountsBookings (ROLE-014, F-RC4-1, FB-20): an account with an
// open invitation or an assignment in a zone cannot claim a link into
// that zone (409 already_assigned); the link stays open.
func TestClaimCountsBookings(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	foreignUnassigned(t, f)
	if _, inv, err := iv.AssignOrInvite(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); err != nil || inv == nil {
		t.Fatalf("bound invitation = %+v, %v", inv, err)
	}
	token := linkInvite(t, f, iv)
	if _, err := iv.Claim(ctx, f.as("u1"), token); reasonOf(err) != "already_assigned" {
		t.Errorf("claim beside an open invitation in the zone: %v", err)
	}
	if _, err := iv.Claim(ctx, f.as("zm"), token); reasonOf(err) != "already_assigned" {
		t.Errorf("claim beside an assignment in the zone: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM invites WHERE claimed_by = ?`, f.ids["u1"]); n != 1 {
		t.Errorf("%d invitations claimed by u1, want 1", n)
	}
	if _, err := iv.Claim(ctx, f.as("u2"), token); err != nil {
		t.Errorf("claim by an account free in the zone: %v", err)
	}
}

// TestParallelClaimAndAssign (ROLE-014, F-RC4-1, FB-20): links and a
// direct assignment of the same account into the same zone at once: one
// of them succeeds, every other is 409 already_assigned.
func TestParallelClaimAndAssign(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	tokens := make([]string, 4)
	for i := range tokens {
		tokens[i] = linkInvite(t, f, iv)
	}
	in := AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}
	errs := make([]error, 2*len(tokens))
	var wg sync.WaitGroup
	for i, tok := range tokens {
		wg.Go(func() { _, errs[i] = iv.Claim(ctx, f.as("u2"), tok) })
		wg.Go(func() { _, errs[len(tokens)+i] = f.svc.CreateAssignment(ctx, f.as("za"), in) })
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case reasonOf(err) != "already_assigned":
			t.Errorf("parallel claim or assignment: %v", err)
		}
	}
	if ok != 1 {
		t.Errorf("%d claims and assignments succeeded, want 1", ok)
	}
}

// TestZoneChangeCountsBookings (ROLE-014, ROLE-019, F-RC4-1, FB-20): an
// assignment does not move into a zone where its account has an open
// invitation (409 already_assigned); it stays where it was.
func TestZoneChangeCountsBookings(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('zx', ?, 'X', 't')`, f.ids["za"])
	a, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zx"}, CommandListID: "lp", UserID: f.ids["u2"]}); err != nil {
		t.Fatal(err)
	}
	zx := "zx"
	if _, err := f.svc.UpdateAssignment(ctx, f.as("za"), a.ID, AssignmentChange{ZoneID: &zx, Version: &a.Version}); reasonOf(err) != "already_assigned" {
		t.Errorf("move beside an open invitation in the zone: %v", err)
	}
	if f.count(`SELECT count(*) FROM assignments WHERE id = ? AND zone_id = 'zz'`, a.ID) != 1 {
		t.Error("the assignment left its zone")
	}
}

// TestOwnInvitesHideExpired (ROLE-015, UI-027, F-RC4-1, FB-20): an expired
// invitation is no longer listed as open for its account.
func TestOwnInvitesHideExpired(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	now := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	iv.now = clock
	f.svc.SetClock(clock)
	foreignUnassigned(t, f)
	_, inv, err := iv.AssignOrInvite(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"})
	if err != nil || inv == nil {
		t.Fatalf("bound invitation = %+v, %v", inv, err)
	}
	own, err := f.svc.OwnAssignments(ctx, f.as("u1"))
	if err != nil || len(own.Invites) != 1 {
		t.Fatalf("own invitations = %+v, %v", own.Invites, err)
	}
	now = now.Add(DefaultInviteLifetime + time.Minute)
	own, err = f.svc.OwnAssignments(ctx, f.as("u1"))
	if err != nil || len(own.Invites) != 0 {
		t.Errorf("own invitations after the expiry = %+v, %v", own.Invites, err)
	}
}
