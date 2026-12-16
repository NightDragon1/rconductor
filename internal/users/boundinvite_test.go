// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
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
	if err == nil {
		t.Error("an account the server admin could not see was assigned directly")
	}
	if n := f.count(`SELECT count(*) FROM assignments WHERE user_id = ? AND zone_id = 'zz'`, f.ids["u1"]); n != 0 {
		t.Errorf("%d assignments of the foreign account in the zone, want 0", n)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("GET of the foreign account: %v, want ErrNotFound", err)
	}
}
