// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"testing"
)

// TestLeaveAreaKeepsLastZone (ROLE-014, ROLE-017, F-RC4-1, FB-20): a
// server admin whose last zone is recorded from an earlier assignment
// leaves his area and has no role left; the countdown starts and the last
// zone stays, so he does not fall back into the pool every admin may
// assign directly.
func TestLeaveAreaKeepsLastZone(t *testing.T) {
	f := newZoneFixture(t)
	f.exec(`UPDATE users SET last_zone_id = 'zy' WHERE id = ?`, f.ids["za"])
	if err := f.svc.LeaveAssignment(context.Background(), f.as("za"), "area:"+f.ids["za"], f.notices); err != nil {
		t.Fatalf("leave: %v", err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NOT NULL`, f.ids["za"]) != 1 {
		t.Fatal("no countdown after the last role")
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND last_zone_id = 'zy'`, f.ids["za"]) != 1 {
		t.Error("leaving the area cleared the recorded last zone")
	}
}
