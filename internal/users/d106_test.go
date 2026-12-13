// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// TestD106DeleteUserRemovesAssignments (D-106, M-9): deleting a user in
// one transaction takes his assignments, his server admin roles and his
// unused invitations, those he made and those he claimed; the lists stay,
// they belong to the area, not to the person who made them; the people of
// his zones keep their rights and sessions, and the audit entry of the
// delete names the invitations.
func TestD106DeleteUserRemovesAssignments(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()
	invite := func() (Invite, string) {
		t.Helper()
		inv, token, err := iv.CreateInZones(ctx, f.as("sa"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{f.ids["z1"]}, CommandListID: "l1"})
		if err != nil {
			t.Fatal(err)
		}
		return inv, token
	}
	claimed, token := invite()
	if _, err := iv.Claim(ctx, f.as("m2"), token); err != nil {
		t.Fatal(err)
	}
	open, _ := invite()
	if err := f.svc.Delete(ctx, f.as("admin"), f.ids["m2"]); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM invites WHERE id = ?`, claimed.ID); n != 0 {
		t.Error("the invitation claimed by the deleted user is left")
	}
	if n := f.count(`SELECT count(*) FROM invites WHERE id = ?`, open.ID); n != 1 {
		t.Error("an invitation of another user went too")
	}

	if err := f.svc.Delete(ctx, f.as("admin"), f.ids["sa"]); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM invites WHERE created_by = ? AND used_at IS NULL`, f.ids["sa"]); n != 0 {
		t.Errorf("%d open invitations of the deleted user left", n)
	}
	if n := f.count(`SELECT count(*) FROM audit_log WHERE action = 'user.delete' AND target_id = ? AND payload LIKE ?`, f.ids["sa"], "%"+open.ID+"%"); n != 1 {
		t.Error("the audit entry does not name the invitation")
	}
	if n := f.count(`SELECT count(*) FROM assignments WHERE user_id IN (?, ?)`, f.ids["sa"], f.ids["m2"]); n != 0 {
		t.Errorf("%d assignments of deleted users left", n)
	}
	if n := f.count(`SELECT count(*) FROM command_lists WHERE id IN ('l1', 'ls') AND deleted_at IS NULL`); n != 2 {
		t.Error("a list of the area went with the user who made it")
	}
	if n := f.count(`SELECT count(*) FROM server_admins WHERE user_id = ?`, f.ids["sa"]); n != 0 {
		t.Errorf("%d server admin roles of the deleted user left", n)
	}
	r, _ := f.checker.For(ctx, f.ids["m"])
	if r.RoleOn("s1") != perm.Moderator {
		t.Errorf("moderator m lost his zone with the admin: role %q", r.RoleOn("s1"))
	}
	if slices.Contains(f.revoked, f.ids["m"]) {
		t.Errorf("the moderator's session ended: revoked %v", f.revoked)
	}
	if n := f.count(`SELECT count(*) FROM audit_log WHERE action = 'user.delete' AND target_id = ? AND result = 'ok'`, f.ids["sa"]); n != 1 {
		t.Errorf("user.delete audited %d times, want once", n)
	}
}
