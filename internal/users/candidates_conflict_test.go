// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// reasonOf is the reason code of a refusal, or the error as text.
func reasonOf(err error) string {
	var r interface{ Reason() string }
	if errors.As(err, &r) {
		return r.Reason()
	}
	return fmt.Sprint(err)
}

// coAdminZone adds zone "zx" of the area of za and u2 with the list "lx".
func coAdminZone(f *zoneFixture) {
	area := zones.AreaKey([]string{f.ids["za"], f.ids["u2"]})
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('zx', ?, 'X', 't')`, area)
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('lx', 'lx', ?, ?, 't', 't')`, f.ids["za"], area)
	f.exec(`INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES ('e5', 'lx', 'say', 1)`)
}

// TestNoDoubleAssignment (ROLE-014 Rev 3): one assignment per user and
// zone (409 already_assigned); a server admin of the zone's area is never
// moderator or supporter there (409 server_admin_of_area), also for the
// RCON admin as caller, a co-admin, a move and the accept of an invitation.
func TestNoDoubleAssignment(t *testing.T) {
	f := newZoneFixture(t)
	coAdminZone(f)
	ctx := context.Background()
	if _, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); err != nil {
		t.Errorf("the same user in another zone: %v", err)
	}
	for _, c := range []struct {
		name, as string
		in       AssignmentInput
		want     string
	}{
		{"same zone by the admin of the area", "za", AssignmentInput{UserID: f.ids["zm"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}, "already_assigned"},
		{"same zone by the RCON admin", "admin", AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}, "already_assigned"},
		{"server admin of the area as moderator", "admin", AssignmentInput{UserID: f.ids["za"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}, "server_admin_of_area"},
		{"server admin of the area as supporter", "admin", AssignmentInput{UserID: f.ids["za"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}, "server_admin_of_area"},
		{"the caller himself", "za", AssignmentInput{UserID: f.ids["za"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}, "server_admin_of_area"},
		{"co-admin of the area", "za", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zx", Role: perm.Moderator, CommandListID: "lx"}, "server_admin_of_area"},
	} {
		_, err := f.svc.CreateAssignment(ctx, f.as(c.as), c.in)
		if got := reasonOf(err); got != c.want || !errors.Is(err, ErrConflict) {
			t.Errorf("%s: %v (%s), want %s", c.name, err, got, c.want)
		}
	}
	// A server admin of another area may be moderator here (za could not
	// see him: the RCON admin assigns; F-RC4-1).
	if _, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{UserID: f.ids["zb"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); err != nil {
		t.Errorf("server admin of another area: %v", err)
	}

	// A move into a zone where the user is, or whose area he administers.
	u2y, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"})
	if err != nil {
		t.Fatal(err)
	}
	zx, lx := "zx", "lx"
	if _, err := f.svc.UpdateAssignment(ctx, f.as("admin"), u2y.ID, AssignmentChange{ZoneID: &zx, CommandListID: &lx, Version: &u2y.Version}); reasonOf(err) != "server_admin_of_area" {
		t.Errorf("move into the area he administers: %v", err)
	}
	list, err := f.svc.ListAssignments(ctx, f.as("admin"), AssignmentFilter{UserID: f.ids["u1"], ZoneID: "zy"})
	if err != nil || len(list) != 1 {
		t.Fatalf("assignment of u1 in Y = %+v, %v", list, err)
	}
	zz, lp := "zz", "lp"
	if _, err := f.svc.UpdateAssignment(ctx, f.as("admin"), list[0].ID, AssignmentChange{ZoneID: &zz, CommandListID: &lp, Version: &list[0].Version}); reasonOf(err) != "already_assigned" {
		t.Errorf("move into a zone where he is: %v", err)
	}

	// The accept of an invitation into his own area.
	iv := newInvites(t, f.fixture)
	inv, token, err := iv.CreateInZones(ctx, f.as("admin"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := iv.Claim(ctx, f.as("za"), token); err != nil {
		t.Fatal(err)
	}
	if err := iv.Accept(ctx, f.as("za"), inv.ID); reasonOf(err) != "server_admin_of_area" {
		t.Errorf("accept into his own area: %v", err)
	}
}

// TestParallelAssignSameZone: the same user into the same zone from
// several requests at once gives exactly one assignment; every other is
// 409 already_assigned.
func TestParallelAssignSameZone(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	in := AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}
	errs := make([]error, 8)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = f.svc.CreateAssignment(ctx, f.as("za"), in) })
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case reasonOf(err) != "already_assigned":
			t.Errorf("parallel assignment: %v", err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d assignments created, want 1", ok)
	}
}
