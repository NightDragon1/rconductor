// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import "testing"

// TestCopyKeepsLastZoneMark: the copy of a zone (M-3) carries the mark of
// an assignment from an invitation to an account the admin could not see
// before, so its end keeps the account's last zone there too (ROLE-014
// Rev 3, D-282).
func TestCopyKeepsLastZoneMark(t *testing.T) {
	f := newFixture(t)
	f.exec(`UPDATE servers SET zone_id = 'z1' WHERE id = 's2'`)
	f.exec(`UPDATE assignments SET keep_last_zone = 1 WHERE zone_id = 'z1'`)
	change := f.set("s1", "a")
	f.apply(map[string]string{"z1": ChoiceCopy}, change)
	copied := f.zoneOf("s1").ID
	if copied == "z1" {
		t.Fatal("no copy of z1")
	}
	var all, kept int
	_ = f.st.DB.QueryRow(`SELECT count(*), coalesce(sum(keep_last_zone), 0) FROM assignments WHERE zone_id = ?`, copied).Scan(&all, &kept)
	if all == 0 || kept != all {
		t.Errorf("copied assignments %d, with the mark %d; want all", all, kept)
	}
}
