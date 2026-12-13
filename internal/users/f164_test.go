// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// TestF164DeletedUserLeavesNoServerAdmin (D-106, M-6 a): a deleted server
// admin keeps no server admin record; his only server goes to the area
// without admin, which the RCON admin holds, and the moderator of the zone
// keeps his role there.
func TestF164DeletedUserLeavesNoServerAdmin(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.svc.Delete(ctx, f.as("admin"), f.ids["sa"]); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM server_admins sa JOIN users u ON u.id = sa.user_id WHERE u.deleted_at IS NOT NULL`); n != 0 {
		t.Fatalf("%d server admin records of deleted users", n)
	}
	if n := f.count(`SELECT count(*) FROM servers s JOIN zones z ON z.id = s.zone_id WHERE s.id = 's1' AND z.area_key = ''`); n != 1 {
		t.Fatal("the server of the deleted admin is not in the area without admin")
	}
	f.checker.Invalidate()
	r, err := f.checker.For(ctx, f.ids["m"])
	if err != nil || r.RoleOn("s1") != perm.Moderator {
		t.Fatalf("moderator of the zone: role %q, %v", r.RoleOn("s1"), err)
	}
}
