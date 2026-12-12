// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package acceptance

import (
	"net/http"
	"testing"
)

// ROLE-016: A sees B read-only in a shared area (M-11). Abuse: users and
// assignments of a foreign area by ID → 404, also at a visible user; a
// server admin locks, deletes or resets the password of a moderator → 403
// (D-141); a moderator without the supporter right or without the global
// release does not see "Unassigned" and cannot assign (D-125, D-130).
func TestROLE016Visibility(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	bc, b := member(t, a, "sb")
	setAdmins(t, a, each(ar.servers, ar.adminID, b))

	ar.admin.do(http.MethodGet, "/users/"+b, nil).want(t, "A reads co-admin B", http.StatusOK)
	r := ar.admin.do(http.MethodGet, "/users/"+b, nil)
	ar.admin.do(http.MethodPatch, "/users/"+b, map[string]any{"real_name": "x"}, "If-Match", r.header.Get("ETag")).
		want(t, "A changes co-admin B", http.StatusForbidden)

	other := newArea(t, a, 1)
	ar.admin.do(http.MethodGet, "/users/"+other.modID, nil).want(t, "user of a foreign area", http.StatusNotFound)
	ar.admin.do(http.MethodGet, "/assignments/"+other.modAssign.ID, nil).want(t, "assignment of a foreign area", http.StatusNotFound)
	ar.admin.do(http.MethodDelete, "/assignments/"+other.modAssign.ID, nil).want(t, "delete a foreign assignment", http.StatusNotFound)

	// The same moderator in both areas: the foreign assignment stays 404.
	mustAssign(t, other.admin, map[string]any{"user_id": ar.modID, "zone_id": other.zone.ID, "role": "moderator", "command_list_id": other.list})
	var mine []assignment
	ar.admin.do(http.MethodGet, "/assignments?user_id="+ar.modID, nil).want(t, "assignments of a visible user", http.StatusOK).decodeItems(t, &mine)
	for _, as := range mine {
		if as.ZoneID == other.zone.ID {
			t.Fatal("A sees the assignment of the visible moderator in a foreign area")
		}
	}

	// Account sovereignty (D-141).
	ur := ar.admin.do(http.MethodGet, "/users/"+ar.modID, nil).want(t, "A reads his moderator", http.StatusOK)
	ar.admin.do(http.MethodPatch, "/users/"+ar.modID, map[string]any{"disabled": true}, "If-Match", ur.header.Get("ETag")).
		want(t, "server admin locks a moderator", http.StatusForbidden)
	ar.admin.do(http.MethodDelete, "/users/"+ar.modID, nil).want(t, "server admin deletes a moderator", http.StatusForbidden)
	ar.admin.do(http.MethodPost, "/users/"+ar.modID+"/password-reset", nil).want(t, "server admin resets a password", http.StatusForbidden)
	ar.admin.do(http.MethodDelete, "/users/"+ar.modID+"/sessions", nil).want(t, "server admin ends sessions", http.StatusForbidden)

	// Unassigned (D-125): the admin sees it, a moderator without the
	// supporter right does not.
	ar.admin.do(http.MethodGet, "/users/unassigned", nil).want(t, "admin lists Unassigned", http.StatusOK)
	_, sup := member(t, a, "sup")
	passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
	_, etag := getAssignment(t, ar.admin, ar.modAssign.ID)
	ar.admin.do(http.MethodPatch, "/assignments/"+ar.modAssign.ID, map[string]any{"may_manage_supporters": false}, "If-Match", etag).
		want(t, "take the supporter right", http.StatusOK)
	ar.mod.do(http.MethodGet, "/users/unassigned", nil).want(t, "moderator without the supporter right lists Unassigned", http.StatusNotFound)
	assign(ar.mod, map[string]any{"user_id": sup, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable}).
		want(t, "moderator without the supporter right assigns", http.StatusForbidden)

	// With the right but without the global release (D-130).
	_, etag = getAssignment(t, ar.admin, ar.modAssign.ID)
	ar.admin.do(http.MethodPatch, "/assignments/"+ar.modAssign.ID, map[string]any{"may_manage_supporters": true}, "If-Match", etag).
		want(t, "give the supporter right", http.StatusOK)
	_, setag := settings(t, a)
	a.do(http.MethodPatch, "/settings", map[string]any{"supporters.enabled": false}, "If-Match", setag).want(t, "supporters off", http.StatusOK)
	t.Cleanup(func() { supportersOn(t, a) })
	ar.mod.do(http.MethodGet, "/users/unassigned", nil).want(t, "moderator without the global release lists Unassigned", http.StatusNotFound)
	assign(ar.mod, map[string]any{"user_id": sup, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable}).
		want(t, "moderator without the global release assigns", http.StatusForbidden)
	_ = bc
}

// ROLE-017 (API part): an account without an assignment has no rights and
// shows when it will be deleted; the retention below 8 days → 422. Clock,
// mails and the deletion run in internal/app (TestROLE017*).
func TestROLE017NoAssignmentNoRights(t *testing.T) {
	a := admin(t)
	servers(t, a, "srv", 1)
	u, _ := member(t, a, "lonely")
	var list struct {
		Items []any `json:"items"`
	}
	u.do(http.MethodGet, "/servers", nil).want(t, "servers of an account without assignment", http.StatusOK).decode(t, &list)
	if len(list.Items) != 0 {
		t.Fatalf("account without assignment sees %d servers", len(list.Items))
	}
	var me struct {
		DeletionAt string `json:"deletion_at"`
	}
	u.do(http.MethodGet, "/me", nil).want(t, "GET /me", http.StatusOK).decode(t, &me)
	if me.DeletionAt == "" {
		t.Fatal("GET /me has no deletion_at for an account without assignment")
	}
	_, etag := settings(t, a)
	a.do(http.MethodPatch, "/settings", map[string]any{"accounts.unassigned_retention": "168h"}, "If-Match", etag).
		want(t, "retention of 7 days", http.StatusUnprocessableEntity)
	a.do(http.MethodPatch, "/settings", map[string]any{"accounts.unassigned_retention": "192h"}, "If-Match", etag).
		want(t, "retention of 8 days", http.StatusOK)
	_, etag = settings(t, a)
	a.do(http.MethodPatch, "/settings", map[string]any{"accounts.unassigned_retention": "2160h"}, "If-Match", etag).
		want(t, "retention back to 90 days", http.StatusOK)
}
