// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package acceptance

import (
	"net/http"
	"slices"
	"testing"
)

// D-106 (from 1.4): deleting a user (RCON admin only, D-141) removes his
// assignments, server admin roles and invitations. Zones and command lists
// of the area stay. Was he the last admin of an area, the area goes to the
// RCON admin as by Leave (M-6 a). Audit entry.
func TestD106DeleteUserRemovesAssignments(t *testing.T) {
	a := admin(t)

	// U is the only server admin of area A: a zone with a list and a
	// further moderator, and an open invitation into the zone.
	uc, u := member(t, a, "u106")
	srvA := servers(t, a, "srv106", 1)
	setAdmins(t, a, each(srvA, u))
	zoneA := newZone(t, uc, uniq("zone106"), srvA...)
	listA := list(t, uc, zoneA.AreaKey, entry{"say", true}, entry{"kick", false})
	other, otherID := member(t, a, "mod106")
	otherAssign := mustAssign(t, uc, map[string]any{"user_id": otherID, "zone_id": zoneA.ID, "role": "moderator", "command_list_id": listA})
	var inv createdInvite
	uc.do(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{zoneA.ID}, "command_list_id": listA}).
		want(t, "invitation of U", http.StatusCreated).decode(t, &inv)

	// U is moderator in a zone of another area B.
	b := newArea(t, a, 1)
	// The RCON admin assigns: the admin of B does not see U of area A.
	mustAssign(t, a, map[string]any{"user_id": u, "zone_id": b.zone.ID, "role": "moderator", "command_list_id": b.list})

	// Control: the assignments of the other users.
	before := map[string]assignment{}
	for _, as := range []assignment{otherAssign, b.modAssign} {
		got, _ := getAssignment(t, a, as.ID)
		before[as.ID] = got
	}

	// Before: U holds both roles and his invitation.
	if len(assignmentsOf(t, a, u)) != 1 || !isServerAdmin(t, a, u) || !slices.Contains(inviteIDs(t, a, u), inv.Invite.ID) {
		t.Fatal("before the deletion U lacks his assignment, his admin role or his invitation")
	}

	// A server admin does not delete (D-141).
	b.admin.do(http.MethodDelete, "/users/"+u, nil).want(t, "delete by a server admin", http.StatusForbidden)

	a.do(http.MethodDelete, "/users/"+u, nil).want(t, "delete U", http.StatusNoContent)

	if as := assignmentsOf(t, a, u); len(as) != 0 {
		t.Errorf("assignments of the deleted user left: %v", as)
	}
	if isServerAdmin(t, a, u) {
		t.Error("the deleted user is still server admin")
	}
	if ids := inviteIDs(t, a, u); len(ids) != 0 {
		t.Errorf("invitations of the deleted user left: %v", ids)
	}

	// Zone and list stay; the area is the RCON admin's, without server admin.
	z, _ := getZone(t, a, zoneA.ID)
	if z.AreaKey != "" {
		t.Errorf("area of the zone after the deletion: %q, want the area without server admin", z.AreaKey)
	}
	if !slices.Contains(z.ServerIDs, srvA[0]) {
		t.Error("the server left the zone")
	}
	a.do(http.MethodGet, "/command-lists/"+listA, nil).want(t, "the list of the area stays", http.StatusOK)

	// The other moderator keeps his access.
	other.do(http.MethodGet, "/zones/"+zoneA.ID, nil).want(t, "the other moderator reads his zone", http.StatusOK)
	if !slices.ContainsFunc(mine(t, other).Assignments, func(as assignment) bool {
		return as.ID == otherAssign.ID && as.Status == "active"
	}) {
		t.Error("the other moderator lost his assignment")
	}

	// Control: the assignments of other users are unchanged.
	for id, was := range before {
		now, _ := getAssignment(t, a, id)
		now.Version, was.Version = "", ""
		if now != was {
			t.Errorf("assignment %s changed: %+v, was %+v", id, now, was)
		}
	}

	if !auditHasAction(t, a, "user.delete", u) {
		t.Error("no audit entry of the deletion")
	}
}

func assignmentsOf(t *testing.T, c *client, userID string) []assignment {
	t.Helper()
	var as []assignment
	c.do(http.MethodGet, "/assignments?user_id="+userID, nil).want(t, "GET /assignments", http.StatusOK).decodeItems(t, &as)
	return as
}

func isServerAdmin(t *testing.T, a *client, userID string) bool {
	t.Helper()
	var sa serverAdmins
	a.do(http.MethodGet, "/server-admins", nil).want(t, "GET /server-admins", http.StatusOK).decode(t, &sa)
	for _, s := range sa.Servers {
		if slices.Contains(s.AdminIDs, userID) {
			return true
		}
	}
	return false
}

// inviteIDs are the invitations the user made or claimed, as the RCON
// admin sees them.
func inviteIDs(t *testing.T, a *client, userID string) []string {
	t.Helper()
	var l []struct {
		ID        string `json:"id"`
		CreatedBy string `json:"created_by"`
		ClaimedBy string `json:"claimed_by"`
	}
	a.do(http.MethodGet, "/invites", nil).want(t, "GET /invites", http.StatusOK).decodeItems(t, &l)
	var ids []string
	for _, i := range l {
		if i.CreatedBy == userID || i.ClaimedBy == userID {
			ids = append(ids, i.ID)
		}
	}
	return ids
}

func auditHasAction(t *testing.T, a *client, action, target string) bool {
	t.Helper()
	var l []struct {
		Action   string `json:"action"`
		TargetID string `json:"target_id"`
		Result   string `json:"result"`
	}
	a.do(http.MethodGet, "/audit?kind=admin&limit=200", nil).want(t, "GET /audit", http.StatusOK).decodeItems(t, &l)
	return slices.ContainsFunc(l, func(e struct {
		Action   string `json:"action"`
		TargetID string `json:"target_id"`
		Result   string `json:"result"`
	}) bool {
		return e.Action == action && e.TargetID == target && e.Result == "ok"
	})
}
