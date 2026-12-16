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
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// TestForeignAccountNotAssignedDirectly (ROLE-014 Rev 3, F-RC4-1): an
// account the server admin could not see before is not assigned by
// CreateAssignment; the account stays hidden from him.
func TestForeignAccountNotAssignedDirectly(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	if _, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"}); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"})
	if !errors.Is(err, errInviteInstead) {
		t.Errorf("an account the server admin could not see: %v, want an invitation instead", err)
	}
	if n := f.count(`SELECT count(*) FROM assignments WHERE user_id = ? AND zone_id = 'zz'`, f.ids["u1"]); n != 0 {
		t.Errorf("%d assignments of the foreign account in the zone, want 0", n)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("GET of the foreign account: %v, want ErrNotFound", err)
	}
}

// foreignUnassigned makes u1 an account without assignment whose last zone
// is zy of the area of zb: za cannot see it.
func foreignUnassigned(t *testing.T, f *zoneFixture) {
	t.Helper()
	a, err := f.svc.CreateAssignment(context.Background(), f.as("admin"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteAssignment(context.Background(), f.as("admin"), a.ID); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND last_zone_id = 'zy' AND unassigned_since IS NOT NULL`, f.ids["u1"]) != 1 {
		t.Fatal("u1 has not zy as last zone")
	}
}

// lastZoneZY reports whether u1 still has zy as last zone.
func lastZoneZY(f *zoneFixture) bool {
	return f.count(`SELECT count(*) FROM users WHERE id = ? AND last_zone_id = 'zy'`, f.ids["u1"]) == 1
}

// TestBoundInviteInsteadOfAssignment (ROLE-014 Rev 3, ROLE-016, ROLE-017,
// F-RC4-1): za assigns an account he could not see; it gets an invitation
// bound to it, no assignment; za sees only its username until the accept;
// the accept creates the assignment, which keeps the last zone when it is
// removed. The audit marks the invitation bound and holds no token.
func TestBoundInviteInsteadOfAssignment(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	foreignUnassigned(t, f)

	in := AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}
	a, inv, err := iv.AssignOrInvite(ctx, f.as("za"), in)
	if err != nil || inv == nil || a.ID != "" {
		t.Fatalf("assign a foreign account = %+v, %+v, %v", a, inv, err)
	}
	if inv.Status != InviteClaimed || inv.ClaimedBy != f.ids["u1"] || inv.ClaimedPseudonym != "u1" || !inv.KeepLastZone ||
		len(inv.ZoneIDs) != 1 || inv.ZoneIDs[0] != "zz" || inv.Role != perm.Moderator || inv.CommandListID != "lp" {
		t.Fatalf("invitation = %+v", inv)
	}
	if n := f.count(`SELECT count(*) FROM assignments WHERE user_id = ?`, f.ids["u1"]); n != 0 {
		t.Fatalf("%d assignments before the accept", n)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("GET before the accept: %v", err)
	}
	list, err := iv.ListZoneInvites(ctx, f.as("za"))
	if err != nil || len(list) != 1 || list[0].ClaimedPseudonym != "u1" {
		t.Fatalf("invitations of za = %+v, %v", list, err)
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE action = 'invite.create' AND target_id = ? AND payload LIKE '%"bound":true%'`, inv.ID) != 1 {
		t.Error("the audit does not mark the invitation bound")
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE action = 'invite.create' AND payload LIKE '%token%'`) != 0 {
		t.Error("a token in the audit")
	}
	own, err := f.svc.OwnAssignments(ctx, f.as("u1"))
	if err != nil || len(own.Invites) != 1 || own.Invites[0].ID != inv.ID {
		t.Fatalf("own invitations = %+v, %v", own.Invites, err)
	}

	if err := iv.Accept(ctx, f.as("u1"), inv.ID); err != nil {
		t.Fatal(err)
	}
	own, _ = f.svc.OwnAssignments(ctx, f.as("u1"))
	if len(own.Assignments) != 1 || !own.Assignments[0].KeepLastZone || own.Assignments[0].AssignedBy != f.ids["za"] {
		t.Fatalf("assignments after the accept = %+v", own.Assignments)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NULL`, f.ids["u1"]) != 1 {
		t.Fatal("the accept did not end the countdown")
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); err != nil {
		t.Fatalf("GET after the accept: %v", err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("za"), own.Assignments[0].ID); err != nil {
		t.Fatal(err)
	}
	if !lastZoneZY(f) || f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NOT NULL`, f.ids["u1"]) != 1 {
		t.Error("the removal did not start the countdown with the last zone kept")
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("GET after the removal: %v", err)
	}
}

// TestBoundInviteAbuse (F-RC4-1): no second open invitation and no direct
// assignment beside one (409 already_assigned); an expired one blocks
// nothing and cannot be accepted; another account cannot accept; after the
// withdrawal nobody can; decline keeps the last zone; the RCON admin and
// the emergency admin are 404; a moderator binds no invitation (403); a
// visible account gets an invitation that does not keep the last zone.
func TestBoundInviteAbuse(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	now := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	iv.now = func() time.Time { return now }
	foreignUnassigned(t, f)
	em := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "em", Role: "rcon_admin", Emergency: true})
	bound := func(as, user string) (Invite, error) {
		inv, token, err := iv.CreateInZones(ctx, f.as(as), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz"}, CommandListID: "lp", UserID: user})
		if token != "" {
			t.Errorf("a bound invitation returned a token")
		}
		return inv, err
	}

	inv, err := bound("za", f.ids["u1"])
	if err != nil || !inv.KeepLastZone {
		t.Fatalf("bound invitation = %+v, %v", inv, err)
	}
	if _, err := bound("za", f.ids["u1"]); reasonOf(err) != "already_assigned" {
		t.Errorf("second open invitation: %v", err)
	}
	if err := iv.Accept(ctx, f.as("u2"), inv.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("accept by another account: %v", err)
	}
	if err := iv.Decline(ctx, f.as("u1"), inv.ID); err != nil {
		t.Fatal(err)
	}
	if !lastZoneZY(f) {
		t.Error("the decline changed the last zone")
	}

	inv, err = bound("za", f.ids["u1"])
	if err != nil {
		t.Fatalf("invitation after the decline: %v", err)
	}
	now = now.Add(DefaultInviteLifetime + time.Minute)
	if err := iv.Accept(ctx, f.as("u1"), inv.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("accept after the expiry: %v", err)
	}
	if !lastZoneZY(f) {
		t.Error("the expiry changed the last zone")
	}
	inv, err = bound("za", f.ids["u1"])
	if err != nil {
		t.Fatalf("invitation after the expiry of the last: %v", err)
	}
	if err := iv.Delete(ctx, f.as("za"), inv.ID); err != nil {
		t.Fatal(err)
	}
	own, _ := f.svc.OwnAssignments(ctx, f.as("u1"))
	for _, o := range own.Invites {
		if o.ID == inv.ID {
			t.Errorf("the account sees the withdrawn invitation")
		}
	}
	if err := iv.Accept(ctx, f.as("u1"), inv.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("accept after the withdrawal: %v", err)
	}

	for name, id := range map[string]string{"RCON admin": f.ids["admin"], "emergency admin": em, "unknown": "nope"} {
		for _, as := range []string{"za", "admin"} {
			if _, err := bound(as, id); !errors.Is(err, ErrNotFound) {
				t.Errorf("invitation of %s to the %s: %v", as, name, err)
			}
		}
	}
	if _, err := bound("za", f.ids["za"]); reasonOf(err) != "server_admin_of_area" {
		t.Errorf("invitation of the server admin of the area: %v", err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("zm"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp", UserID: f.ids["u2"]}); !errors.Is(err, ErrForbidden) {
		t.Errorf("bound invitation by a moderator: %v", err)
	}

	// u2 has no role and no last zone: za could see it before, the
	// invitation keeps nothing, and no direct assignment goes beside it.
	inv, err = bound("za", f.ids["u2"])
	if err != nil || inv.KeepLastZone {
		t.Fatalf("invitation of a visible account = %+v, %v", inv, err)
	}
	if _, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); reasonOf(err) != "already_assigned" {
		t.Errorf("assignment beside an open invitation: %v", err)
	}
	if _, err := bound("za", f.ids["zm"]); reasonOf(err) != "already_assigned" {
		t.Errorf("invitation of an account assigned in the zone: %v", err)
	}
}

// TestParallelBoundInvites (F-RC4-1): the same foreign account into the
// same zone from several requests at once gives exactly one invitation;
// every other is 409 already_assigned.
func TestParallelBoundInvites(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	foreignUnassigned(t, f)
	in := AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}
	invs := make([]*Invite, 8)
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, invs[i], errs[i] = iv.AssignOrInvite(ctx, f.as("za"), in) })
	}
	wg.Wait()
	ok := 0
	for i, err := range errs {
		switch {
		case err == nil && invs[i] != nil:
			ok++
		case reasonOf(err) != "already_assigned":
			t.Errorf("parallel invitation: %v", err)
		}
	}
	if ok != 1 || f.count(`SELECT count(*) FROM invites WHERE claimed_by = ?`, f.ids["u1"]) != 1 {
		t.Fatalf("%d invitations created, want 1", ok)
	}
}

// TestCandidateInvite (ROLE-016 Rev 3, F-RC4-1): a candidate is marked
// invite when the caller could not see it before; never for the RCON
// admin.
func TestCandidateInvite(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	foreignUnassigned(t, f)
	want := map[string]map[string]bool{
		"za":    {"u1": true, "u2": false, "zm": false, "zb": true},
		"admin": {"u1": false, "u2": false, "zm": false, "zb": false, "za": false},
	}
	for as, hits := range want {
		got := map[string]bool{}
		for _, q := range []string{"u1", "u2", "zm", "zb", "za"} {
			list, err := f.svc.AssignmentCandidates(ctx, f.as(as), q, nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, c := range list {
				got[c.Pseudonym] = c.Invite
			}
		}
		for name, inv := range hits {
			if g, ok := got[name]; !ok || g != inv {
				t.Errorf("%s searches %s: listed %v, invite %v, want invite %v", as, name, ok, g, inv)
			}
		}
	}
}
