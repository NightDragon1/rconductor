// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package acceptance

import (
	"encoding/json"
	"net/http"
	"slices"
	"sync"
	"testing"
)

// boundInvite is an invitation bound to an existing account (F-RC4-1).
type boundInvite struct {
	ID               string   `json:"id"`
	Status           string   `json:"status"`
	ClaimedBy        string   `json:"claimed_by"`
	ClaimedPseudonym string   `json:"claimed_pseudonym"`
	ZoneIDs          []string `json:"zone_ids"`
	ExpiresAt        string   `json:"expires_at"`
}

// wantBound checks an invitation bound to user for zone and returns it.
func wantBound(t *testing.T, what string, r response, user, name, zone string) boundInvite {
	t.Helper()
	var inv boundInvite
	r.decode(t, &inv)
	if inv.ID == "" || inv.Status != "claimed" || inv.ClaimedBy != user || inv.ClaimedPseudonym != name ||
		!slices.Equal(inv.ZoneIDs, []string{zone}) || inv.ExpiresAt == "" {
		t.Fatalf("%s = %s, want an invitation bound to %s for zone %s", what, trim(r.body), name, zone)
	}
	return inv
}

// ownInviteIDs are the IDs of the open invitations of c.
func ownInviteIDs(t *testing.T, c *client) []string {
	t.Helper()
	var ids []string
	for _, i := range mine(t, c).Invites {
		ids = append(ids, i.ID)
	}
	return ids
}

// unassignedIDs are the accounts of the list Unassigned of c (D-125).
func unassignedIDs(t *testing.T, c *client) []string {
	t.Helper()
	var l struct {
		Items []idOnly `json:"items"`
	}
	c.do(http.MethodGet, "/users/unassigned", nil).want(t, "GET /users/unassigned", http.StatusOK).decode(t, &l)
	var ids []string
	for _, u := range l.Items {
		ids = append(ids, u.ID)
	}
	return ids
}

// ROLE-014 (Rev 3, F-RC4-1): a server admin assigns a moderator of a
// foreign area in his own zone; the account he could not see before gets
// an invitation bound to it (202), sees it as "Invitation open", and only
// its accept creates the assignment. Abuse: a second open invitation or one
// where the account is assigned → 409 already_assigned; the zone of another
// server admin → 404; a server admin of the area as moderator or supporter
// there → 409 server_admin_of_area.
func TestROLE014AssignAcrossAreas(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)
	name := pseudonymOf(t, a, other.modID)

	body := map[string]any{"user_id": other.modID, "zone_id": ar.zone.ID, "role": "moderator", "command_list_id": ar.list}
	r := assign(ar.admin, body).want(t, "assignment of a foreign moderator", http.StatusAccepted)
	inv := wantBound(t, "assignment of a foreign moderator", r, other.modID, name, ar.zone.ID)
	var raw map[string]json.RawMessage
	r.decode(t, &raw)
	if _, ok := raw["token"]; ok {
		t.Error("a bound invitation carries a token")
	}
	var zoneList struct {
		Items []assignment `json:"items"`
	}
	ar.admin.do(http.MethodGet, "/assignments?zone_id="+ar.zone.ID, nil).want(t, "assignments of the zone", http.StatusOK).decode(t, &zoneList)
	if slices.ContainsFunc(zoneList.Items, func(as assignment) bool { return as.UserID == other.modID }) {
		t.Fatal("the invitation created an assignment before the accept")
	}
	var invites struct {
		Items []boundInvite `json:"items"`
	}
	ar.admin.do(http.MethodGet, "/invites", nil).want(t, "GET /invites", http.StatusOK).decode(t, &invites)
	if !slices.ContainsFunc(invites.Items, func(i boundInvite) bool { return i.ID == inv.ID && i.ClaimedPseudonym == name && i.ExpiresAt != "" }) {
		t.Errorf("the invitation list does not show %s with the expiry: %+v", name, invites.Items)
	}
	if r := assign(ar.admin, body).want(t, "second open invitation in the same zone", http.StatusConflict); r.reason(t) != "already_assigned" {
		t.Errorf("second open invitation: reason %q, want already_assigned", r.reason(t))
	}

	if !slices.Contains(ownInviteIDs(t, other.mod), inv.ID) {
		t.Fatal("the account does not see the invitation open")
	}
	other.mod.do(http.MethodPost, "/me/invites/"+inv.ID+"/accept", nil).want(t, "accept", http.StatusOK)
	if !slices.ContainsFunc(mine(t, other.mod).Assignments, func(as assignment) bool {
		return as.ZoneID == ar.zone.ID && as.Role == "moderator" && as.Status == "active"
	}) {
		t.Fatal("no active assignment after the accept")
	}
	if r := assign(ar.admin, body).want(t, "second assignment in the same zone", http.StatusConflict); r.reason(t) != "already_assigned" {
		t.Errorf("second assignment: reason %q, want already_assigned", r.reason(t))
	}
	r = ar.admin.do(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{ar.zone.ID},
		"command_list_id": ar.list, "user_id": other.modID})
	r.want(t, "invitation where the account is assigned", http.StatusConflict)
	if r.reason(t) != "already_assigned" {
		t.Errorf("invitation where the account is assigned: reason %q, want already_assigned", r.reason(t))
	}

	_, m := member(t, a, "mod")
	assign(ar.admin, map[string]any{"user_id": m, "zone_id": other.zone.ID, "role": "moderator", "command_list_id": ar.list}).
		want(t, "zone of another server admin", http.StatusNotFound)

	for _, role := range []string{"moderator", "supporter"} {
		passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
		r := assign(a, map[string]any{"user_id": ar.adminID, "zone_id": ar.zone.ID, "role": role, "command_list_id": passable})
		r.want(t, "server admin of the area as "+role, http.StatusConflict)
		if got := r.reason(t); got != "server_admin_of_area" {
			t.Errorf("server admin of the area as %s: reason %q, want server_admin_of_area", role, got)
		}
	}
}

// ROLE-014 (F-RC4-1): POST /invites with user_id binds the invitation to
// the account without token or link; the server admin withdraws it, and
// the account no longer sees or accepts it. Abuse: an invitation to the
// RCON admin → 404.
func TestROLE014BoundInvitationWithdrawn(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)

	r := ar.admin.do(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{ar.zone.ID},
		"command_list_id": ar.list, "user_id": other.modID}).want(t, "bound invitation", http.StatusCreated)
	var created struct {
		Invite json.RawMessage `json:"invite"`
		Token  *string         `json:"token"`
		URL    *string         `json:"url"`
	}
	r.decode(t, &created)
	if created.Token != nil || created.URL != nil {
		t.Error("a bound invitation answers a token or link")
	}
	inv := wantBound(t, "bound invitation", response{status: r.status, body: created.Invite}, other.modID, pseudonymOf(t, a, other.modID), ar.zone.ID)
	if !slices.Contains(ownInviteIDs(t, other.mod), inv.ID) {
		t.Fatal("the account does not see the invitation open")
	}
	ar.admin.do(http.MethodDelete, "/invites/"+inv.ID, nil).want(t, "withdraw", http.StatusNoContent)
	if slices.Contains(ownInviteIDs(t, other.mod), inv.ID) {
		t.Error("the account still sees the withdrawn invitation")
	}
	other.mod.do(http.MethodPost, "/me/invites/"+inv.ID+"/accept", nil).want(t, "accept after the withdrawal", http.StatusNotFound)

	var users struct {
		Items []struct {
			ID   string `json:"id"`
			Role string `json:"role"`
		} `json:"items"`
	}
	a.do(http.MethodGet, "/users", nil).want(t, "GET /users", http.StatusOK).decode(t, &users)
	for _, u := range users.Items {
		if u.Role != "rcon_admin" {
			continue
		}
		ar.admin.do(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{ar.zone.ID},
			"command_list_id": ar.list, "user_id": u.ID}).want(t, "invitation to the RCON admin", http.StatusNotFound)
		assign(ar.admin, map[string]any{"user_id": u.ID, "zone_id": ar.zone.ID, "role": "moderator", "command_list_id": ar.list}).
			want(t, "assignment of the RCON admin", http.StatusNotFound)
	}
}

// ROLE-014 (F-RC4-1): parallel invitations of the same account into the
// same zone give exactly one; every other is 409 already_assigned.
func TestROLE014ParallelInvitations(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)
	body := map[string]any{"user_id": other.modID, "zone_id": ar.zone.ID, "role": "moderator", "command_list_id": ar.list}
	rs := make([]response, 6)
	var wg sync.WaitGroup
	for i := range rs {
		wg.Go(func() { rs[i] = assign(ar.admin, body) })
	}
	wg.Wait()
	accepted := 0
	for _, r := range rs {
		switch r.status {
		case http.StatusAccepted:
			accepted++
		case http.StatusConflict:
			if got := r.reason(t); got != "already_assigned" {
				t.Errorf("parallel invitation: reason %q, want already_assigned", got)
			}
		default:
			t.Errorf("parallel invitation: status %d %s", r.status, trim(r.body))
		}
	}
	if accepted != 1 {
		t.Fatalf("%d invitations answered 202, want exactly 1", accepted)
	}
	if n := len(ownInviteIDs(t, other.mod)); n != 1 {
		t.Errorf("the account sees %d open invitations, want 1", n)
	}
}

// ROLE-017 (F-RC4-1): decline, and the removal of an assignment that came
// from an invitation to an account the server admin could not see before,
// leave the account's last zone: it stays in the list Unassigned of its
// former area and never shows up in the inviting admin's.
func TestROLE014InvitedAccountKeepsLastZone(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)
	other.admin.do(http.MethodDelete, "/assignments/"+other.modAssign.ID, nil).want(t, "remove in the former area", http.StatusNoContent)
	if !slices.Contains(unassignedIDs(t, other.admin), other.modID) {
		t.Fatal("the account is not in Unassigned of its former area")
	}
	body := map[string]any{"user_id": other.modID, "zone_id": ar.zone.ID, "role": "moderator", "command_list_id": ar.list}

	var inv boundInvite
	assign(ar.admin, body).want(t, "invitation", http.StatusAccepted).decode(t, &inv)
	other.mod.do(http.MethodPost, "/me/invites/"+inv.ID+"/decline", nil).want(t, "decline", http.StatusNoContent)
	if !slices.Contains(unassignedIDs(t, other.admin), other.modID) || slices.Contains(unassignedIDs(t, ar.admin), other.modID) {
		t.Fatal("the decline changed the last zone")
	}
	ar.admin.do(http.MethodGet, "/users/"+other.modID, nil).want(t, "GET user after the decline", http.StatusNotFound)

	assign(ar.admin, body).want(t, "invitation after the decline", http.StatusAccepted).decode(t, &inv)
	other.mod.do(http.MethodPost, "/me/invites/"+inv.ID+"/accept", nil).want(t, "accept", http.StatusOK)
	var id string
	for _, as := range mine(t, other.mod).Assignments {
		if as.ZoneID == ar.zone.ID {
			id = as.ID
		}
	}
	if id == "" {
		t.Fatal("no assignment after the accept")
	}
	ar.admin.do(http.MethodGet, "/users/"+other.modID, nil).want(t, "GET user while assigned", http.StatusOK)
	ar.admin.do(http.MethodDelete, "/assignments/"+id, nil).want(t, "remove", http.StatusNoContent)
	if slices.Contains(unassignedIDs(t, ar.admin), other.modID) {
		t.Error("the removal made the inviting admin's zone the last zone")
	}
	if !slices.Contains(unassignedIDs(t, other.admin), other.modID) {
		t.Error("the account left Unassigned of its former area")
	}
	ar.admin.do(http.MethodGet, "/users/"+other.modID, nil).want(t, "GET user after the removal", http.StatusNotFound)
}
