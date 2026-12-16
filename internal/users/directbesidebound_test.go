// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// TestDirectAssignBesideBoundKeepsLastZone (ROLE-014 Rev 3, ROLE-017,
// F-RC4-1, FB-20): u1 with zy as last zone accepts a bound invitation of
// za into zz. za now sees u1 and assigns him directly into zw as well;
// that assignment keeps the last zone too, so when za removes both, zy
// stays and za can neither assign nor read u1 again.
func TestDirectAssignBesideBoundKeepsLastZone(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('zw', ?, 'W', 't')`, f.ids["za"])
	foreignUnassigned(t, f)
	_, inv, err := iv.AssignOrInvite(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"})
	if err != nil || inv == nil {
		t.Fatalf("bound invitation = %+v, %v", inv, err)
	}
	if err := iv.Accept(ctx, f.as("u1"), inv.ID); err != nil {
		t.Fatal(err)
	}
	aw, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zw", Role: perm.Moderator, CommandListID: "lp"})
	if err != nil {
		t.Fatalf("direct assignment beside the bound one: %v", err)
	}
	if !aw.KeepLastZone {
		t.Error("the direct assignment of an account seen only through a bound one does not keep the last zone")
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("za"), aw.ID); err != nil {
		t.Fatal(err)
	}
	own, err := f.svc.OwnAssignments(ctx, f.as("u1"))
	if err != nil || len(own.Assignments) != 1 {
		t.Fatalf("assignments of u1 = %+v, %v", own.Assignments, err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("za"), own.Assignments[0].ID); err != nil {
		t.Fatal(err)
	}
	if !lastZoneZY(f) {
		t.Error("the removals by za overwrote zy as last zone")
	}
	if _, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); !errors.Is(err, errInviteInstead) {
		t.Errorf("za assigns u1 again: %v, want an invitation instead", err)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("GET of u1 by za: %v, want ErrNotFound", err)
	}
}

// TestDirectAssignOfSeenAccountRecordsLastZone (ROLE-017, D-294): an
// account za sees without a bound assignment gets a plain one, whose end
// records its zone as before.
func TestDirectAssignOfSeenAccountRecordsLastZone(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	f.exec(`UPDATE users SET unassigned_since = 't' WHERE id = ?`, f.ids["u2"])
	a, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"})
	if err != nil || a.KeepLastZone {
		t.Fatalf("assignment = %+v, %v; want one without the mark", a, err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("za"), a.ID); err != nil {
		t.Fatal(err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND last_zone_id = 'zz'`, f.ids["u2"]) != 1 {
		t.Error("the end of a plain assignment did not record its zone")
	}
}

// TestInviteBesideBoundKeepsLastZone (ROLE-014 Rev 3, ROLE-016, F-RC4-1,
// FB-20): the same through an invitation bound to u1 (POST /invites with
// user_id): it keeps the last zone, and so does the assignment its accept
// creates.
func TestInviteBesideBoundKeepsLastZone(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('zw', ?, 'W', 't')`, f.ids["za"])
	foreignUnassigned(t, f)
	_, first, err := iv.AssignOrInvite(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"})
	if err != nil || first == nil {
		t.Fatalf("bound invitation = %+v, %v", first, err)
	}
	if err := iv.Accept(ctx, f.as("u1"), first.ID); err != nil {
		t.Fatal(err)
	}
	inv, _, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zw"}, CommandListID: "lp", UserID: f.ids["u1"]})
	if err != nil {
		t.Fatalf("second bound invitation: %v", err)
	}
	if !inv.KeepLastZone {
		t.Error("the invitation to an account seen only through a bound assignment does not keep the last zone")
	}
	if err := iv.Accept(ctx, f.as("u1"), inv.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM assignments WHERE user_id = ? AND keep_last_zone = 0`, f.ids["u1"]); n != 0 {
		t.Errorf("%d assignments of u1 without the mark, want 0", n)
	}
}
