// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"testing"
)

// UI-021: an area names its server admins only to them and to the RCON
// admin; for a moderator the area stays, without the names, also for one
// who is server admin elsewhere.
func TestUI021AreasNameAdminsToAdmins(t *testing.T) {
	f := newFixture(t)
	f.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES ('s4', ?, ?, 't')`, f.id["n"], f.id["root"])
	for who, want := range map[string]int{"root": 2, "a": 2, "b": 2, "m": 0, "n": 0} {
		areas, err := f.svc.Areas(context.Background(), f.actor(who))
		if err != nil {
			t.Fatal(err)
		}
		found := false
		for _, a := range areas {
			if a.Key == f.id["ab"] {
				found = true
				if len(a.Admins) != want || len(a.ServerIDs) != 2 {
					t.Errorf("%s sees %d admins and %d servers, want %d and 2", who, len(a.Admins), len(a.ServerIDs), want)
				}
			}
		}
		if !found {
			t.Errorf("%s misses the area", who)
		}
	}
}
