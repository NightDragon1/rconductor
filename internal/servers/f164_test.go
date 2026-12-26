// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package servers

import (
	"context"
	"testing"
)

// TestF164DeletedServerLeavesNoServerAdmin (ROLE-012, ROLE-007): a deleted
// server keeps no server admin record, so his admins do not count as
// admins of it and the area of the other server stays theirs.
func TestF164DeletedServerLeavesNoServerAdmin(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b := f.create("a"), f.create("b")
	f.o1Assignments(a.ID, b.ID)
	if err := f.svc.Delete(ctx, f.as("admin"), a.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM server_admins sa JOIN servers s ON s.id = sa.server_id WHERE s.deleted_at IS NOT NULL`); n != 0 {
		t.Fatalf("%d server admin records of deleted servers", n)
	}
	if n := f.count(`SELECT count(*) FROM server_admins WHERE server_id = ?`, b.ID); n != 1 {
		t.Fatalf("admins of the other server: %d, want 1", n)
	}
}
