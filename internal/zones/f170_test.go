// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import "testing"

// invite adds an invitation into a zone with a list and a status.
func (f *fixture) invite(id, zone, list, status string) {
	f.t.Helper()
	f.exec(`INSERT INTO invites (id, token_hash, created_by, role, created_at, expires_at, status, command_list_id)
		VALUES (?, ?, ?, 'moderator', 't', '9999', ?, ?)`, id, "h-"+id, f.id["a"], status, list)
	f.exec(`INSERT INTO invite_zones (invite_id, zone_id) VALUES (?, ?)`, id, zone)
}

func (f *fixture) listArea(id string) string {
	f.t.Helper()
	var area string
	if err := f.st.DB.QueryRow(`SELECT area_key FROM command_lists WHERE id = ?`, id).Scan(&area); err != nil {
		f.t.Fatalf("list %s: %v", id, err)
	}
	return area
}

func (f *fixture) inviteList(id string) string {
	f.t.Helper()
	var list string
	if err := f.st.DB.QueryRow(`SELECT command_list_id FROM invites WHERE id = ?`, id).Scan(&list); err != nil {
		f.t.Fatalf("invite %s: %v", id, err)
	}
	return list
}

// M-8, M-9: the list of an invitation that is not settled follows its zone
// into the new area, like the list of an assignment; a settled one stays.
func TestF170InviteListFollowsZone(t *testing.T) {
	for _, status := range []string{"open", "claimed", "pending_approval"} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t)
			a := f.id["a"]
			f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('la', 'la', ?, ?, 't', 't'), ('lx', 'lx', ?, ?, 't', 't')`, a, a, a, a)
			f.invite("i1", "z2", "la", status)
			f.invite("i2", "z2", "lx", "accepted")
			f.apply(nil, f.set("s3", "b"))
			if z := f.zoneOf("s3"); z.ID != "z2" || z.AreaKey != f.id["b"] {
				t.Fatalf("zone after the move %+v", z)
			}
			if got := f.listArea(f.inviteList("i1")); got != f.id["b"] {
				t.Errorf("list of the invitation in area %q, want the zone's area %q", got, f.id["b"])
			}
			if got := f.listArea("lx"); got != a {
				t.Errorf("list of a settled invitation moved to %q", got)
			}
		})
	}
}

// A list used in the old area too stays there; the invitation gets a copy
// in the new area (M-9).
func TestF170InviteListCopied(t *testing.T) {
	f := newFixture(t)
	a := f.id["a"]
	f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z3', ?, 'Creative', 0, 't')`, a)
	f.exec(`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES ('s6', 's6', 'z3', 't', 't')`)
	f.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES ('s6', ?, ?, 't')`, a, f.id["root"])
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('la', 'la', ?, ?, 't', 't')`, a, a)
	f.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('as3', ?, 'z3', 'moderator', 'la', ?, 't')`,
		f.id["n"], a)
	f.invite("i1", "z2", "la", "open")
	f.apply(nil, f.set("s3", "b"))
	if got := f.listArea("la"); got != a {
		t.Errorf("list la in %q, want it to stay in %q", got, a)
	}
	cp := f.inviteList("i1")
	if cp == "la" || f.listArea(cp) != f.id["b"] {
		t.Errorf("invitation uses list %s in %q, want a copy in %q", cp, f.listArea(cp), f.id["b"])
	}
}
