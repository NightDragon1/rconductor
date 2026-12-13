// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package acceptance

import (
	"net/http"
	"testing"
)

type ownInvite struct {
	ID      string   `json:"id"`
	Role    string   `json:"role"`
	ZoneIDs []string `json:"zone_ids"`
	Status  string   `json:"status"`
}

type ownAssignments struct {
	Assignments []assignment `json:"assignments"`
	Invites     []ownInvite  `json:"invites"`
}

func mine(t *testing.T, c *client) ownAssignments {
	t.Helper()
	var m ownAssignments
	c.do(http.MethodGet, "/me/assignments", nil).want(t, "GET /me/assignments", http.StatusOK).decode(t, &m)
	return m
}

// ROLE-015: an existing account opens the link signed in and sees the
// invitation open; accept creates the assignment (D-123). Abuse: another
// account after the claim and an invitation not yet approved see nothing;
// a second accept is refused; a moderator invites as moderator → 403; an
// invitation with zones of two areas → 422.
func TestROLE015InviteExistingAccount(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 2)
	u, uid := member(t, a, "invited")

	var inv struct {
		ID    string `json:"id"`
		Token string `json:"token"`
	}
	ar.admin.do(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{ar.zone.ID}, "command_list_id": ar.list}).
		want(t, "invite into the zone", http.StatusCreated).decode(t, &inv)
	u.do(http.MethodPost, "/invites/claim", map[string]string{"token": inv.Token}).want(t, "claim signed in", http.StatusOK)
	m := mine(t, u)
	if len(m.Invites) != 1 || m.Invites[0].ID != inv.ID || m.Invites[0].Status != "claimed" {
		t.Fatalf("open invitations = %+v, want the claimed one", m.Invites)
	}

	other, _ := member(t, a, "other")
	other.do(http.MethodPost, "/invites/claim", map[string]string{"token": inv.Token}).want(t, "claim by another account", http.StatusNotFound)
	other.do(http.MethodPost, "/me/invites/"+inv.ID+"/accept", nil).want(t, "accept by another account", http.StatusNotFound)
	if len(mine(t, other).Invites) != 0 {
		t.Fatal("another account sees the invitation")
	}

	u.do(http.MethodPost, "/me/invites/"+inv.ID+"/accept", nil).want(t, "accept", http.StatusOK)
	m = mine(t, u)
	if len(m.Assignments) != 1 || m.Assignments[0].ZoneID != ar.zone.ID || m.Assignments[0].Role != "moderator" || m.Assignments[0].UserID != uid {
		t.Fatalf("assignments after accept = %+v", m.Assignments)
	}
	u.do(http.MethodPost, "/me/invites/"+inv.ID+"/accept", nil).want(t, "second accept", http.StatusConflict)

	// An invitation waiting for approval (R2) cannot be claimed.
	passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
	ar.admin.do(http.MethodPatch, "/me", map[string]any{"approve_supporter_invites": true}).want(t, "switch R2 on", http.StatusOK)
	var waiting struct {
		Token  string `json:"token"`
		Status string `json:"status"`
	}
	ar.mod.do(http.MethodPost, "/invites", map[string]any{"role": "supporter", "zone_ids": []string{ar.zone.ID}, "command_list_id": passable}).
		want(t, "moderator invites a supporter", http.StatusCreated).decode(t, &waiting)
	if waiting.Status != "pending_approval" {
		t.Fatalf("status = %q, want pending_approval", waiting.Status)
	}
	other.do(http.MethodPost, "/invites/claim", map[string]string{"token": waiting.Token}).want(t, "claim before approval", http.StatusNotFound)

	ar.mod.do(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{ar.zone.ID}, "command_list_id": ar.list}).
		want(t, "moderator invites a moderator", http.StatusForbidden)
	second := newArea(t, a, 1)
	a.do(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{ar.zone.ID, second.zone.ID}, "command_list_id": ar.list}).
		want(t, "zones of two areas", http.StatusUnprocessableEntity)
}

// UI-027 (API part): leave removes the own assignment; a foreign
// assignment ID → 404. The dialog runs in web/e2e.
func TestUI027LeaveOwnOnly(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)
	ar.mod.do(http.MethodPost, "/me/assignments/"+other.modAssign.ID+"/leave", nil).want(t, "leave a foreign assignment", http.StatusNotFound)
	ar.mod.do(http.MethodPost, "/me/assignments/"+ar.modAssign.ID+"/leave", nil).want(t, "leave", http.StatusNoContent)
	if len(mine(t, ar.mod).Assignments) != 0 {
		t.Fatal("assignment still there after leave")
	}
	var msgs struct {
		Items []struct {
			Body string `json:"body"`
		} `json:"items"`
	}
	ar.admin.do(http.MethodGet, "/messages", nil).want(t, "messages of the admin", http.StatusOK).decode(t, &msgs)
	if len(msgs.Items) == 0 {
		t.Fatal("no panel message to the admin of the zone after leave (D-140)")
	}
}

// UI-028 (API part): the paths of server and user groups are gone.
func TestUI028OldPathsGone(t *testing.T) {
	a := admin(t)
	_, id := member(t, a, "x")
	for _, p := range []string{"/server-groups", "/user-groups", "/users/" + id + "/assignments"} {
		a.do(http.MethodGet, p, nil).want(t, "GET "+p, http.StatusNotFound)
	}
}
