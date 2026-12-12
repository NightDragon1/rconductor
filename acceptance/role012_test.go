// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package acceptance

import (
	"net/http"
	"slices"
	"strings"
	"testing"
)

// ROLE-011 (REST part): a moderator with an assignment in a zone sees its
// servers; a server outside is 404. After the assignment is removed, the
// same session gets 404 at once, without a new login (D-129). The command
// and the WebSocket part run in internal/app (TestROLE011*).
func TestROLE011RightsFollowTheAssignment(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 2)
	outside := servers(t, a, "outside", 1)[0]

	ar.mod.do(http.MethodGet, "/servers/"+ar.servers[0], nil).want(t, "moderator on a server of his zone", http.StatusOK)
	ar.mod.do(http.MethodGet, "/servers/"+outside, nil).want(t, "moderator on a server outside his zone", http.StatusNotFound)

	ar.admin.do(http.MethodDelete, "/assignments/"+ar.modAssign.ID, nil).want(t, "remove the assignment", http.StatusNoContent)
	ar.mod.do(http.MethodGet, "/servers/"+ar.servers[0], nil).want(t, "same session after removal", http.StatusNotFound)
	ar.mod.do(http.MethodGet, "/auth/session", nil).want(t, "session stays (D-129)", http.StatusOK)
}

// ROLE-012: the RCON admin adds B to all servers of a zone: the zone moves
// as a whole into the area A+B, the preview asks nothing (M-2). A server
// admin cannot change the admin assignment (403), not even to remove a
// co-admin (D-141).
func TestROLE012ZoneMovesAsAWhole(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 4)
	_, b := member(t, a, "sb")

	p := setAdmins(t, a, each(ar.servers, ar.adminID, b))
	if len(p.Decisions) != 0 {
		t.Fatalf("preview asks %d decisions for a whole zone, want none (M-2)", len(p.Decisions))
	}
	z, _ := getZone(t, a, ar.zone.ID)
	if z.AreaKey != areaKey(ar.adminID, b) {
		t.Fatalf("zone area = %q, want %q", z.AreaKey, areaKey(ar.adminID, b))
	}
	slices.Sort(z.ServerIDs)
	want := slices.Clone(ar.servers)
	slices.Sort(want)
	if !slices.Equal(z.ServerIDs, want) {
		t.Fatalf("zone servers = %v, want %v", z.ServerIDs, want)
	}
	var mine []assignment
	ar.admin.do(http.MethodGet, "/assignments?zone_id="+z.ID, nil).want(t, "assignments of the moved zone", http.StatusOK).decodeItems(t, &mine)
	if len(mine) != 1 || mine[0].ID != ar.modAssign.ID {
		t.Fatalf("assignments of the moved zone = %+v, want the moderator's", mine)
	}

	// Abuse: the server admin changes the admin assignment.
	_, r := previewAdmins(t, ar.admin, each(ar.servers, ar.adminID))
	r.want(t, "server admin asks for a preview", http.StatusForbidden)
	ar.admin.do(http.MethodPost, "/server-admins/apply", map[string]any{"servers": each(ar.servers, ar.adminID), "decisions": []any{}},
		"If-Match", etagOf(p.BaseVersion+1)).want(t, "server admin removes a co-admin", http.StatusForbidden)
	ar.admin.do(http.MethodGet, "/server-admins", nil).want(t, "server admin reads the admin assignment", http.StatusForbidden)
}

// ROLE-012 (M-12): a moderator becomes server admin of all servers of his
// zone: the zone moves, his moderator assignment goes, with an audit entry.
func TestROLE012M12Promotion(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 2)

	setAdmins(t, a, each(ar.servers, ar.adminID, ar.modID))
	z, _ := getZone(t, a, ar.zone.ID)
	if z.AreaKey != areaKey(ar.adminID, ar.modID) {
		t.Fatalf("zone area = %q, want %q", z.AreaKey, areaKey(ar.adminID, ar.modID))
	}
	a.do(http.MethodGet, "/assignments/"+ar.modAssign.ID, nil).want(t, "the moderator assignment after the promotion", http.StatusNotFound)
	var me struct {
		Assignments []assignment `json:"assignments"`
		AdminAreas  []struct {
			ID      string `json:"id"`
			AreaKey string `json:"area_key"`
		} `json:"admin_areas"`
	}
	ar.mod.do(http.MethodGet, "/me/assignments", nil).want(t, "GET /me/assignments", http.StatusOK).decode(t, &me)
	if len(me.Assignments) != 0 || len(me.AdminAreas) != 1 || me.AdminAreas[0].AreaKey != z.AreaKey {
		t.Fatalf("own assignments after the promotion = %+v", me)
	}
	if !auditHas(t, a, ar.modAssign.ID) {
		t.Fatal("no audit entry names the removed moderator assignment")
	}
}

// ROLE-013: A and B manage the same zone; a change of A is visible to B at
// once. Abuse: A moves his server into the zone of a foreign area → 404.
func TestROLE013SharedZone(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 2)
	bc, b := member(t, a, "sb")
	setAdmins(t, a, each(ar.servers, ar.adminID, b))

	_, etag := getZone(t, ar.admin, ar.zone.ID)
	name := uniq("renamed")
	ar.admin.do(http.MethodPatch, "/zones/"+ar.zone.ID, map[string]any{"name": name, "say_prefix": "[Z]"}, "If-Match", etag).
		want(t, "A renames the zone", http.StatusOK)
	z, _ := getZone(t, bc, ar.zone.ID)
	if z.Name != name || z.SayPrefix != "[Z]" {
		t.Fatalf("B sees name %q prefix %q, want %q [Z]", z.Name, z.SayPrefix, name)
	}

	other := newArea(t, a, 1)
	ar.admin.do(http.MethodPost, "/zones/"+other.zone.ID+"/servers", map[string]any{"server_ids": []string{ar.servers[0]}}).
		want(t, "move into a foreign zone", http.StatusNotFound)
	if zoneOf(t, a, ar.servers[0]).ID != ar.zone.ID {
		t.Fatal("refused move changed the zone of the server")
	}
}

// auditHas reports whether an audit entry mentions the text.
func auditHas(t *testing.T, a *client, text string) bool {
	t.Helper()
	r := a.do(http.MethodGet, "/audit?limit=100", nil).want(t, "GET /audit", http.StatusOK)
	return strings.Contains(string(r.body), text)
}

// decodeItems decodes a list answer {"items": [...]}.
func (r response) decodeItems(t *testing.T, v any) {
	t.Helper()
	var l struct {
		Items any `json:"items"`
	}
	l.Items = v
	r.decode(t, &l)
}
