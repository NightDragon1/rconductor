// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"errors"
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
	p, err := f.svc.PreviewAdmins(context.Background(), f.actor("root"), []AdminSet{f.set("s6", "a")}, nil)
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

// TestPreviewInvitesAsApplied covers M-4, M-3 and M-6: with the same
// decisions the preview names as many invitations as apply withdraws.
func TestPreviewInvitesAsApplied(t *testing.T) {
	last := func(f *fixture) []AdminSet {
		f.invite("i3", "z1", "l1", "pending_approval")
		f.invite("i4", "z1", "l1", "accepted")
		return []AdminSet{f.set("s1")}
	}
	partial := func(f *fixture) []AdminSet {
		f.twoZoneInvite()
		f.exec(`UPDATE servers SET zone_id = 'z1' WHERE id = 's2'`)
		return []AdminSet{f.set("s2", "a")}
	}
	for _, c := range []struct {
		name, choice string // no choice: no decision given
		setup        func(*fixture) []AdminSet
		want         int
	}{
		{"last admin", "", last, 0}, {"last admin", ChoiceKeep, last, 0}, {"last admin", ChoiceDissolve, last, 1},
		{"partial", "", partial, 0}, {"partial", ChoiceCopy, partial, 0},
		{"partial", ChoiceUnassigned, partial, 0}, {"partial", ChoiceAssignAll, partial, 1},
	} {
		t.Run(c.name+" "+c.choice, func(t *testing.T) {
			f := newFixture(t)
			sets := c.setup(f)
			var dec []Decision
			if c.choice != "" {
				dec = []Decision{{ZoneID: "z1", Choice: c.choice}}
			}
			ctx, root := context.Background(), f.actor("root")
			count := func() (n int) {
				if err := f.st.DB.QueryRow(`SELECT count(*) FROM invites`).Scan(&n); err != nil {
					t.Fatal(err)
				}
				return n
			}
			before := count()
			p, err := f.svc.PreviewAdmins(ctx, root, sets, dec)
			if err != nil {
				t.Fatal(err)
			}
			if n := withdrawn(p); n != c.want || count() != before {
				t.Errorf("the preview names %d, want %d; %d of %d invitations left", n, c.want, count(), before)
			}
			if len(p.Decisions) != 1 || p.Decisions[0].ZoneID != "z1" {
				t.Fatalf("decisions %+v, want the one of z1", p.Decisions)
			}
			if c.choice == "" {
				dec = []Decision{{ZoneID: "z1", Choice: p.Decisions[0].Default}}
			}
			if _, _, err := f.svc.ApplyAdmins(ctx, root, sets, dec, v(p.BaseVersion)); err != nil {
				t.Fatal(err)
			}
			if gone := before - count(); gone != c.want {
				t.Errorf("apply withdrew %d, want %d as in the preview", gone, c.want)
			}
		})
	}
	f := newFixture(t)
	if _, err := f.svc.PreviewAdmins(context.Background(), f.actor("root"), last(f), []Decision{{ZoneID: "z1", Choice: ChoiceCopy}}); !errors.Is(err, ErrDecisionRequired) {
		t.Errorf("a choice the decision does not offer: %v", err)
	}
}
