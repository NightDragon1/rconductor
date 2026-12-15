// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package acceptance

import (
	"net/http"
	"testing"
)

// ROLE-014 (Rev 3): a server admin assigns a moderator of a foreign area in
// his own zone. Abuse: the zone of another server admin → 404; a second
// assignment in the same zone → 409 already_assigned; a server admin of
// the area as moderator or supporter there → 409 server_admin_of_area.
func TestROLE014AssignAcrossAreas(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)

	body := map[string]any{"user_id": other.modID, "zone_id": ar.zone.ID, "role": "moderator", "command_list_id": ar.list}
	as := mustAssign(t, ar.admin, body)
	if as.Status != "active" || as.UserID != other.modID || as.ZoneID != ar.zone.ID {
		t.Fatalf("assignment of a foreign moderator = %+v, want active in the own zone", as)
	}
	if r := assign(ar.admin, body).want(t, "second assignment in the same zone", http.StatusConflict); r.reason(t) != "already_assigned" {
		t.Errorf("second assignment: reason %q, want already_assigned", r.reason(t))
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
