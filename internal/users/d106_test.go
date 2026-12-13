// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// TestD106DeleteUserWithGroupsAndLists (D-106, M-9): deleting a user in
// one transaction takes his assignments and his server admin roles; the
// lists stay, they belong to the area, not to the person who made them;
// the people of his zones keep their rights and sessions, and the audit
// entry of the delete is written.
func TestD106DeleteUserWithGroupsAndLists(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.svc.Delete(ctx, f.as("admin"), f.ids["sa"]); err != nil {
		t.Fatal(err)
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
