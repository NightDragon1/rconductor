// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// TestF168AssignmentNeedsAVisibleUser (ROLE-016, D-125): an assignment
// names only a user the caller sees or an account without any role; a
// user of a foreign area, the RCON admin and the emergency account are
// 404 with an audit entry, as at GET /users/{id}. Since ROLE-014 Rev 3
// (D-264) a server admin assigns in his own zones any active account but
// those (TestCandidatesAcrossAreas); this holds for a moderator.
func TestF168AssignmentNeedsAVisibleUser(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	// u1 only in area B.
	if _, err := f.svc.CreateAssignment(ctx, f.as("zb"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("precondition: za reads u1: %v", err)
	}
	em := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "em", Role: "rcon_admin", Emergency: true})
	before := len(f.auditOf("assignment.create"))
	for _, c := range []struct {
		name string
		as   string
		in   AssignmentInput
	}{
		{"moderator, supporter of a foreign area", "zm", AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}},
		{"server admin, RCON admin", "za", AssignmentInput{UserID: f.ids["admin"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}},
		{"moderator, RCON admin", "zm", AssignmentInput{UserID: f.ids["admin"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}},
		{"server admin, emergency account", "za", AssignmentInput{UserID: em, ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}},
	} {
		if _, err := f.svc.CreateAssignment(ctx, f.as(c.as), c.in); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: %v, want not found", c.name, err)
		}
	}
	denied := 0
	for _, e := range f.auditOf("assignment.create")[before:] {
		if e.Result == "denied" && e.Reason == "not_found" && e.TargetType == "user" {
			denied++
		}
	}
	if denied != 4 {
		t.Fatalf("%d audit entries of a refused user, want 4", denied)
	}
	if f.count(`SELECT count(*) FROM assignments WHERE user_id = ? AND zone_id = 'zz'`, f.ids["u1"]) != 0 {
		t.Fatal("an assignment of an invisible user was stored")
	}

	// The RCON admin sees everyone: the RCON admin as target stays 422.
	var inv *InvalidError
	if _, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{UserID: f.ids["admin"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}); !errors.As(err, &inv) {
		t.Fatalf("RCON admin assigns the RCON admin: %v, want invalid", err)
	}
	// An account whose last zone is of a foreign area is not seen; one
	// whose last zone is his own is.
	f.exec(`UPDATE users SET unassigned_since = 't', last_zone_id = 'zy' WHERE id = ?`, f.ids["u2"])
	u2 := AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}
	if _, err := f.svc.CreateAssignment(ctx, f.as("zm"), u2); !errors.Is(err, ErrNotFound) {
		t.Fatalf("last zone of a foreign area: %v", err)
	}
	f.exec(`UPDATE users SET last_zone_id = 'zz' WHERE id = ?`, f.ids["u2"])
	if _, err := f.svc.CreateAssignment(ctx, f.as("zm"), u2); err != nil {
		t.Fatalf("last zone of the own area: %v", err)
	}
}

// TestF169UpdateAssignmentKeepsApproval (ROLE-014, R2): a moderator who
// moves a supporter into a zone of an area with the switch, or changes
// the list of a supporter there, leaves it waiting for approval; the
// change of an admin does not.
func TestF169UpdateAssignmentKeepsApproval(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('ly2', 'ly2', ?1, ?1, 't', 't')`, f.ids["zb"])
	f.exec(`INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES ('e5', 'ly2', 'say', 1)`)
	if _, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{
		UserID: f.ids["zm"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly", MayManageSupporters: true,
	}); err != nil {
		t.Fatal(err)
	}
	s, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"})
	if err != nil || s.Status != StatusActive {
		t.Fatalf("supporter in area A = %+v, %v", s, err)
	}
	other, err := f.svc.CreateAssignment(ctx, f.as("zb"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zy", Role: perm.Supporter, CommandListID: "ly"})
	if err != nil || other.Status != StatusActive {
		t.Fatalf("supporter in area B = %+v, %v", other, err)
	}
	f.exec(`UPDATE users SET approve_supporter_invites = 1 WHERE id = ?`, f.ids["zb"])

	zy, ly := "zy", "ly"
	moved, err := f.svc.UpdateAssignment(ctx, f.as("zm"), s.ID, AssignmentChange{ZoneID: &zy, CommandListID: &ly, Version: &s.Version})
	if err != nil || moved.Status != StatusPending {
		t.Fatalf("moved into area B = %+v, %v, want %s", moved, err, StatusPending)
	}
	ly2 := "ly2"
	changed, err := f.svc.UpdateAssignment(ctx, f.as("zm"), other.ID, AssignmentChange{CommandListID: &ly2, Version: &other.Version})
	if err != nil || changed.Status != StatusPending {
		t.Fatalf("list changed in area B = %+v, %v, want %s", changed, err, StatusPending)
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE action = 'assignment.update' AND result = 'ok' AND payload LIKE '%pending_approval%'`) != 2 {
		t.Fatal("the audit does not name the status")
	}
	// The admin's change needs no approval and keeps the status.
	if got, err := f.svc.UpdateAssignment(ctx, f.as("zb"), other.ID, AssignmentChange{CommandListID: &ly, Version: &changed.Version}); err != nil || got.Status != StatusPending {
		t.Fatalf("admin's change = %+v, %v", got, err)
	}
	if got, err := f.svc.ApproveAssignment(ctx, f.as("zb"), s.ID); err != nil || got.Status != StatusActive {
		t.Fatalf("approve = %+v, %v", got, err)
	}
}

// TestF170InviteListOfTheCurrentArea (ROLE-015, M-9): an invitation whose
// zone is in another area now cannot be used with the list of the old
// one: 422, no assignment, the invitation stays as it was.
func TestF170InviteListOfTheCurrentArea(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	_, redeem, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	claimed, accept, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := iv.Claim(ctx, f.as("u2"), accept); err != nil {
		t.Fatal(err)
	}
	f.exec(`UPDATE zones SET area_key = ? WHERE id = 'zz'`, f.ids["zb"])

	var inv *InvalidError
	if _, err := iv.Redeem(ctx, redeem, "Newbie", goodPassword, "req", nil); !errors.As(err, &inv) {
		t.Fatalf("redeem: %v, want invalid", err)
	}
	if f.count(`SELECT count(*) FROM users WHERE pseudonym = 'Newbie'`) != 0 || f.count(`SELECT count(*) FROM invites WHERE used_at IS NOT NULL`) != 0 {
		t.Fatal("a refused redeem stored the account or used the invitation")
	}
	if err := iv.Accept(ctx, f.as("u2"), claimed.ID); !errors.As(err, &inv) {
		t.Fatalf("accept: %v, want invalid", err)
	}
	if f.count(`SELECT count(*) FROM assignments WHERE user_id = ?`, f.ids["u2"]) != 0 ||
		f.count(`SELECT count(*) FROM invites WHERE id = ? AND status = 'claimed'`, claimed.ID) != 1 {
		t.Fatal("a refused accept stored an assignment or changed the invitation")
	}
}

// hookZones runs after once, after the at-th call of the method on (one
// of zone, supporters, areas): a change between the check and the write.
type hookZones struct {
	fakeZones
	on    string
	at, n int
	after func()
}

func (h *hookZones) hit(method string) {
	if method != h.on {
		return
	}
	if h.n++; h.n == h.at {
		h.after()
	}
}

func (h *hookZones) CanManageZoneIn(ctx context.Context, q *sqlitedb.Queries, a zones.Actor, id string) (bool, error) {
	ok, err := h.fakeZones.CanManageZoneIn(ctx, q, a, id)
	h.hit("zone")
	return ok, err
}

func (h *hookZones) CanManageSupportersIn(ctx context.Context, q *sqlitedb.Queries, a zones.Actor, id string) (bool, error) {
	ok, err := h.fakeZones.CanManageSupportersIn(ctx, q, a, id)
	h.hit("supporters")
	return ok, err
}

func (h *hookZones) ActorAreasIn(ctx context.Context, q *sqlitedb.Queries, a zones.Actor) ([]string, error) {
	out, err := h.fakeZones.ActorAreasIn(ctx, q, a)
	h.hit("areas")
	return out, err
}

// TestF171RightsHoldUntilTheWrite (Design 9.1, D-130): the supporter
// right of a moderator, ended between the check and the write, stores
// nothing: create, change and invitation answer 409.
func TestF171RightsHoldUntilTheWrite(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	sup, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	off := func() { f.exec(`UPDATE settings SET value = 'false' WHERE key = 'supporters.enabled'`) }
	arm := func() {
		f.exec(`UPDATE settings SET value = 'true' WHERE key = 'supporters.enabled'`)
		f.svc.UseStructure(&hookZones{fakeZones: fakeZones{f.st}, on: "supporters", at: 1, after: off})
	}

	arm()
	if _, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}); !errors.Is(err, ErrConflict) {
		t.Errorf("create: %v, want conflict", err)
	}
	arm()
	lp := "lp"
	if _, err := f.svc.UpdateAssignment(ctx, f.as("zm"), sup.ID, AssignmentChange{CommandListID: &lp, Version: &sup.Version}); !errors.Is(err, ErrConflict) {
		t.Errorf("update: %v, want conflict", err)
	}
	arm()
	if _, _, err := iv.CreateInZones(ctx, f.as("zm"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp"}); !errors.Is(err, ErrConflict) {
		t.Errorf("invite: %v, want conflict", err)
	}
	if f.count(`SELECT count(*) FROM assignments WHERE user_id = ?`, f.ids["u2"]) != 0 ||
		f.count(`SELECT count(*) FROM assignments WHERE id = ? AND version = ?`, sup.ID, sup.Version) != 1 ||
		f.count(`SELECT count(*) FROM invites WHERE role = 'supporter'`) != 0 {
		t.Fatal("a write after the right ended was stored")
	}
}

// TestF171AdminRightsHoldUntilTheWrite (Design 9.1, R2, M-9): the zone of
// a server admin, moved into another area between the check and the
// write, stores nothing: delete and approval of an assignment, approval
// and withdrawal of an invitation, and a new list answer 409.
func TestF171AdminRightsHoldUntilTheWrite(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	f.exec(`UPDATE users SET approve_supporter_invites = 1 WHERE id = ?`, f.ids["za"])
	pending, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"})
	if err != nil || pending.Status != StatusPending {
		t.Fatalf("pending assignment = %+v, %v", pending, err)
	}
	waiting, _, err := iv.CreateInZones(ctx, f.as("zm"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil || waiting.Status != InvitePending {
		t.Fatalf("pending invitation = %+v, %v", waiting, err)
	}
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('unused', 'unused', ?1, ?1, 't', 't')`, f.ids["za"])
	moved := func() { f.exec(`UPDATE zones SET area_key = ? WHERE id IN ('zz', 'zu')`, f.ids["zb"]) }
	arm := func(on string, at int) {
		f.exec(`UPDATE zones SET area_key = ? WHERE id IN ('zz', 'zu')`, f.ids["za"])
		f.svc.UseStructure(&hookZones{fakeZones: fakeZones{f.st}, on: on, at: at, after: moved})
	}
	for _, c := range []struct {
		name string
		on   string
		at   int
		do   func() error
	}{
		{"delete an assignment", "zone", 1, func() error { return f.svc.DeleteAssignment(ctx, f.as("za"), f.modAs.ID) }},
		{"approve an assignment", "zone", 1, func() error { _, err := f.svc.ApproveAssignment(ctx, f.as("za"), pending.ID); return err }},
		{"approve an invitation", "zone", 1, func() error { _, err := iv.ApproveInvite(ctx, f.as("za"), waiting.ID); return err }},
		{"withdraw an invitation", "zone", 1, func() error { return iv.Delete(ctx, f.as("za"), waiting.ID) }},
		{"create a list", "areas", 2, func() error {
			_, err := f.svc.CreateCommandListIn(ctx, f.as("za"), "late", f.ids["za"], []Entry{{Path: "say", Passable: true}})
			return err
		}},
		{"change a list", "areas", 3, func() error {
			name := "renamed"
			_, err := f.svc.UpdateCommandList(ctx, f.as("za"), "lk", &name, nil, f.version("command_lists", "lk"))
			return err
		}},
		{"delete a list", "areas", 3, func() error { return f.svc.DeleteCommandList(ctx, f.as("za"), "unused") }},
	} {
		arm(c.on, c.at)
		if err := c.do(); !errors.Is(err, ErrConflict) {
			t.Errorf("%s: %v, want conflict", c.name, err)
		}
	}
	if f.count(`SELECT count(*) FROM assignments WHERE id = ?`, f.modAs.ID) != 1 ||
		f.count(`SELECT count(*) FROM assignments WHERE id = ? AND status = 'pending_approval'`, pending.ID) != 1 ||
		f.count(`SELECT count(*) FROM invites WHERE id = ? AND status = 'pending_approval'`, waiting.ID) != 1 ||
		f.count(`SELECT count(*) FROM command_lists WHERE name IN ('late', 'renamed')`) != 0 ||
		f.count(`SELECT count(*) FROM command_lists WHERE id = 'unused' AND deleted_at IS NULL`) != 1 {
		t.Fatal("a write after the zone moved was stored")
	}
}
