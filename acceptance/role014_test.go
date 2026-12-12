// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package acceptance

import (
	"net/http"
	"testing"
)

// ROLE-014: a moderator with the supporter right and the global release
// assigns a supporter. Abuse: a second assignment in the same zone → 409;
// a supporter list with a command that is not passable → 422; the
// moderator sets role=moderator or may_manage_supporters → 403; a list of
// a foreign area → 422; a zone of a foreign area → 404 (Design 9.3).
func TestROLE014SupporterByModerator(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 2)
	passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
	_, sup := member(t, a, "sup")

	as := mustAssign(t, ar.mod, map[string]any{"user_id": sup, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable})
	if as.Status != "active" || as.Role != "supporter" {
		t.Fatalf("supporter assignment = %+v, want active supporter", as)
	}

	assign(ar.mod, map[string]any{"user_id": sup, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable}).
		want(t, "second assignment in the same zone", http.StatusConflict)

	_, sup2 := member(t, a, "sup")
	assign(ar.mod, map[string]any{"user_id": sup2, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": ar.list}).
		want(t, "supporter list with a locked command", http.StatusUnprocessableEntity)
	assign(ar.mod, map[string]any{"user_id": sup2, "zone_id": ar.zone.ID, "role": "moderator", "command_list_id": passable}).
		want(t, "moderator assigns a moderator", http.StatusForbidden)
	assign(ar.mod, map[string]any{"user_id": sup2, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable, "may_manage_supporters": true}).
		want(t, "moderator sets may_manage_supporters", http.StatusForbidden)
	_, etag := getAssignment(t, ar.mod, as.ID)
	ar.mod.do(http.MethodPatch, "/assignments/"+as.ID, map[string]any{"role": "moderator"}, "If-Match", etag).
		want(t, "moderator raises a supporter to moderator", http.StatusForbidden)

	other := newArea(t, a, 1)
	foreignList := list(t, other.admin, other.zone.AreaKey, entry{"say", true})
	assign(ar.mod, map[string]any{"user_id": sup2, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": foreignList}).
		want(t, "list of a foreign area", http.StatusUnprocessableEntity)
	assign(ar.mod, map[string]any{"user_id": sup2, "zone_id": other.zone.ID, "role": "supporter", "command_list_id": passable}).
		want(t, "zone of a foreign area", http.StatusNotFound)
}

// ROLE-014 (R2): with the switch of an admin of the area, a supporter
// assignment or invitation of a moderator waits for approval; the
// moderator cannot approve his own (403), the admin can.
func TestROLE014R2OwnApprovalRefused(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
	ar.admin.do(http.MethodPatch, "/me", map[string]any{"approve_supporter_invites": true}).want(t, "switch R2 on", http.StatusOK)
	_, sup := member(t, a, "sup")

	as := mustAssign(t, ar.mod, map[string]any{"user_id": sup, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable})
	if as.Status != "pending_approval" {
		t.Fatalf("status = %q, want pending_approval", as.Status)
	}
	ar.mod.do(http.MethodPost, "/assignments/"+as.ID+"/approve", nil).want(t, "moderator approves his own assignment", http.StatusForbidden)
	ar.admin.do(http.MethodPost, "/assignments/"+as.ID+"/approve", nil).want(t, "admin approves", http.StatusOK)

	var inv struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	}
	ar.mod.do(http.MethodPost, "/invites", map[string]any{"role": "supporter", "zone_ids": []string{ar.zone.ID}, "command_list_id": passable}).
		want(t, "moderator invites a supporter", http.StatusCreated).decode(t, &inv)
	if inv.Status != "pending_approval" {
		t.Fatalf("invite status = %q, want pending_approval", inv.Status)
	}
	ar.mod.do(http.MethodPost, "/invites/"+inv.ID+"/approve", nil).want(t, "moderator approves his own invitation", http.StatusForbidden)
	ar.admin.do(http.MethodPost, "/invites/"+inv.ID+"/approve", nil).want(t, "admin approves the invitation", http.StatusOK)
}

// ROLE-019: a change with the current version is stored; a stale version
// → 409 and nothing is overwritten. The same for a user (PATCH /users/{id}).
func TestROLE019VersionedChanges(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	l2 := list(t, ar.admin, ar.zone.AreaKey, entry{"list", true})

	_, etag := getAssignment(t, ar.admin, ar.modAssign.ID)
	ar.admin.do(http.MethodPatch, "/assignments/"+ar.modAssign.ID, map[string]any{"command_list_id": l2}, "If-Match", etag).
		want(t, "change with the current version", http.StatusOK)
	ar.admin.do(http.MethodPatch, "/assignments/"+ar.modAssign.ID, map[string]any{"command_list_id": ar.list}, "If-Match", etag).
		want(t, "change with a stale version", http.StatusConflict)
	got, _ := getAssignment(t, ar.admin, ar.modAssign.ID)
	if got.CommandListID != l2 {
		t.Fatalf("list = %s after the refused change, want %s", got.CommandListID, l2)
	}

	uetag := userVersion(t, a, ar.modID)
	a.do(http.MethodPatch, "/users/"+ar.modID, map[string]any{"disabled": true}, "If-Match", uetag).want(t, "lock with the current version", http.StatusOK)
	a.do(http.MethodPatch, "/users/"+ar.modID, map[string]any{"disabled": false}, "If-Match", uetag).want(t, "unlock with a stale version", http.StatusConflict)
	var u struct {
		Disabled bool `json:"disabled"`
	}
	a.do(http.MethodGet, "/users/"+ar.modID, nil).want(t, "GET user", http.StatusOK).decode(t, &u)
	if !u.Disabled {
		t.Fatal("stale change overwrote the lock")
	}
}

func getAssignment(t *testing.T, c *client, id string) (assignment, string) {
	t.Helper()
	var as assignment
	c.do(http.MethodGet, "/assignments/"+id, nil).want(t, "GET assignment", http.StatusOK).decode(t, &as)
	return as, as.Version
}

// userVersion reads the version of a user for If-Match (ROLE-019).
func userVersion(t *testing.T, c *client, id string) string {
	t.Helper()
	var u struct {
		Version string `json:"version"`
	}
	c.do(http.MethodGet, "/users/"+id, nil).want(t, "GET user", http.StatusOK).decode(t, &u)
	return u.Version
}
