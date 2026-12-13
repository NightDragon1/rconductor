// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import "testing"

func (f *fixture) inviteExists(id string) bool {
	f.t.Helper()
	var n int
	if err := f.st.DB.QueryRow(`SELECT count(*) FROM invites WHERE id = ?`, id).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n == 1
}

// withdrawAudits counts the audit entries that withdraw an invitation.
func (f *fixture) withdrawAudits(id string) int {
	f.t.Helper()
	var n int
	if err := f.st.DB.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'invite.delete' AND target_type = 'invite'
		AND target_id = ? AND result = 'ok'`, id).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}

// M-6 dissolve: the open invitations into the dissolved zone are withdrawn
// in the same transaction, each with an audit entry; settled ones stay.
func TestF173DissolveWithdrawsInvites(t *testing.T) {
	for _, status := range []string{"open", "claimed", "pending_approval"} {
		t.Run(status, func(t *testing.T) {
			f := newFixture(t)
			f.invite("i1", "z1", "l1", status)
			f.invite("i2", "z1", "l1", "accepted")
			f.invite("i3", "z2", "l1", status)
			f.apply(map[string]string{"z1": ChoiceDissolve}, f.set("s1"))
			if _, err := f.svc.ZoneByID(t.Context(), "z1"); err == nil {
				t.Fatal("zone z1 not dissolved")
			}
			if f.inviteExists("i1") || f.withdrawAudits("i1") != 1 {
				t.Errorf("invitation into the dissolved zone: exists %v, audits %d; want withdrawn with one entry",
					f.inviteExists("i1"), f.withdrawAudits("i1"))
			}
			if !f.inviteExists("i2") || !f.inviteExists("i3") || f.withdrawAudits("i3") != 0 {
				t.Error("a settled invitation or one into another zone was withdrawn")
			}
		})
	}
}

// M-2: one of two zones of an invitation goes to other admins; the
// invitation would span two areas and is withdrawn, with an audit entry.
// An invitation into the moved zone alone moves with it.
func TestF176SplitInviteWithdrawn(t *testing.T) {
	f := newFixture(t)
	ab := f.id["ab"]
	f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z3', ?, 'Creative', 0, 't')`, ab)
	f.exec(`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES ('s6', 's6', 'z3', 't', 't')`)
	for _, u := range []string{"a", "b"} {
		f.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES ('s6', ?, ?, 't')`, f.id[u], f.id["root"])
	}
	f.invite("i1", "z1", "l1", "open")
	f.exec(`INSERT INTO invite_zones (invite_id, zone_id) VALUES ('i1', 'z3')`)
	f.invite("i2", "z3", "l1", "claimed")
	f.apply(nil, f.set("s6", "a"))
	if z := f.zoneOf("s6"); z.ID != "z3" || z.AreaKey != f.id["a"] {
		t.Fatalf("zone after the move %+v", z)
	}
	if f.inviteExists("i1") || f.withdrawAudits("i1") != 1 {
		t.Errorf("invitation over two areas: exists %v, audits %d; want withdrawn with one entry",
			f.inviteExists("i1"), f.withdrawAudits("i1"))
	}
	if !f.inviteExists("i2") || f.listArea(f.inviteList("i2")) != f.id["a"] {
		t.Error("the invitation into the moved zone alone must stay and follow it")
	}
}

// M-3: a split zone keeps its invitations; they still name one area.
func TestF176PartialKeepsInvites(t *testing.T) {
	for _, c := range []string{ChoiceCopy, ChoiceUnassigned} {
		t.Run(c, func(t *testing.T) {
			f := newFixture(t)
			f.exec(`UPDATE servers SET zone_id = 'z1' WHERE id = 's2'`)
			f.invite("i1", "z1", "l1", "open")
			f.apply(map[string]string{"z1": c}, f.set("s2", "a"))
			if !f.inviteExists("i1") || f.withdrawAudits("i1") != 0 {
				t.Error("an invitation into one zone was withdrawn by a split")
			}
		})
	}
}
