// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"testing"
)

// twoZoneInvite adds the zone z3 with the server s6 to the area of z1, the
// invitation i1 into both zones and i2 into z3 alone.
func (f *fixture) twoZoneInvite() {
	f.t.Helper()
	f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z3', ?, 'Creative', 0, 't')`, f.id["ab"])
	f.exec(`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES ('s6', 's6', 'z3', 't', 't')`)
	for _, u := range []string{"a", "b"} {
		f.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES ('s6', ?, ?, 't')`, f.id[u], f.id["root"])
	}
	f.invite("i1", "z1", "l1", "open")
	f.exec(`INSERT INTO invite_zones (invite_id, zone_id) VALUES ('i1', 'z3')`)
	f.invite("i2", "z3", "l1", "claimed")
}

// withdrawn is the number of invitations a preview names as withdrawn.
func withdrawn(p Preview) int {
	n := 0
	for _, e := range p.Effects {
		if e.Kind == "invites_withdrawn" {
			c, _ := e.Params["count"].(int)
			n += c
		}
	}
	return n
}

// TestPreviewNamesWithdrawnInvites covers M-4: an invitation whose zones go
// to different admins is named before anything is written, by number only.
func TestPreviewNamesWithdrawnInvites(t *testing.T) {
	f := newFixture(t)
	f.twoZoneInvite()
	p, err := f.svc.PreviewAdmins(context.Background(), f.actor("root"), []AdminSet{f.set("s6", "a")})
	if err != nil {
		t.Fatal(err)
	}
	if n := withdrawn(p); n != 1 {
		t.Errorf("the preview names %d withdrawn invitations, want 1: %+v", n, p.Effects)
	}
	if !f.inviteExists("i1") || f.withdrawAudits("i1") != 0 || f.zoneOf("s6").AreaKey != f.id["ab"] {
		t.Error("the preview wrote something")
	}
}
