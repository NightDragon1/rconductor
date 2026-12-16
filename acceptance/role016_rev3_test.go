// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package acceptance

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"testing"
)

// candidates asks GET /assignment-candidates as c and returns the raw
// items, so that the test sees every field of the answer.
func candidates(t *testing.T, c *client, q, zoneID string) []map[string]json.RawMessage {
	t.Helper()
	v := url.Values{"q": {q}}
	if zoneID != "" {
		v.Set("zone_id", zoneID)
	}
	var l struct {
		Items []map[string]json.RawMessage `json:"items"`
	}
	c.do(http.MethodGet, "/assignment-candidates?"+v.Encode(), nil).want(t, "search "+q, http.StatusOK).decode(t, &l)
	return l.Items
}

func pseudonymOf(t *testing.T, a *client, id string) string {
	t.Helper()
	var u struct {
		Pseudonym string `json:"pseudonym"`
	}
	a.do(http.MethodGet, "/users/"+id, nil).want(t, "GET user", http.StatusOK).decode(t, &u)
	return u.Pseudonym
}

func hasID(items []map[string]json.RawMessage, id string) bool {
	return slices.ContainsFunc(items, func(m map[string]json.RawMessage) bool {
		var got string
		_ = json.Unmarshal(m["id"], &got)
		return got == id
	})
}

// inviteOf is the field invite of the hit id, nil when it is not listed.
func inviteOf(t *testing.T, items []map[string]json.RawMessage, id string) any {
	t.Helper()
	for _, m := range items {
		var got string
		_ = json.Unmarshal(m["id"], &got)
		if got != id {
			continue
		}
		var inv bool
		if err := json.Unmarshal(m["invite"], &inv); err != nil {
			t.Fatalf("invite of %s: %v", id, err)
		}
		return inv
	}
	return nil
}

// ROLE-016 (Rev 3, F-RC4-1): until the account accepts an invitation of a
// server admin who could not see it before, he gets nothing more of it
// than the invitation shows: GET /users/{id} stays 404.
func TestROLE016InvitedAccountHidden(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)
	r := assign(ar.admin, map[string]any{"user_id": other.modID, "zone_id": ar.zone.ID, "role": "moderator", "command_list_id": ar.list})
	ar.admin.do(http.MethodGet, "/users/"+other.modID, nil).want(t, "GET user before the accept", http.StatusNotFound)
	r.want(t, "assignment of an account not seen before", http.StatusAccepted)
}

// ROLE-016 (Rev 3): the search "Existing user" finds a moderator of a
// foreign area for a server admin and answers only ID, username and
// picture; invite marks an account the caller could not see before
// (F-RC4-1). Abuse: the caller, the RCON admin, locked accounts, server
// admins of the area and users already assigned in the zone are not
// listed; a short input → 422; moderator and supporter → 403; at most 20
// hits.
func TestROLE016Candidates(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	other := newArea(t, a, 1)

	items := candidates(t, ar.admin, pseudonymOf(t, a, other.modID), ar.zone.ID)
	if !hasID(items, other.modID) {
		t.Fatalf("moderator of a foreign area not found: %v", items)
	}
	for _, m := range items {
		for k := range m {
			if k != "id" && k != "pseudonym" && k != "has_avatar" && k != "invite" {
				t.Errorf("field %q in the answer; only id, pseudonym, has_avatar and invite", k)
			}
		}
	}

	if inviteOf(t, items, other.modID) != true {
		t.Error("a moderator of a foreign area is not marked invite")
	}
	if own := candidates(t, ar.admin, pseudonymOf(t, a, ar.modID), ""); inviteOf(t, own, ar.modID) != false {
		t.Error("a moderator of the own area is marked invite or not listed")
	}

	_, locked := member(t, a, "lck")
	a.do(http.MethodPatch, "/users/"+locked, map[string]any{"disabled": true}, "If-Match", userVersion(t, a, locked)).
		want(t, "lock", http.StatusOK)
	for what, id := range map[string]string{
		"the caller":                   ar.adminID,
		"a locked account":             locked,
		"a user assigned in the zone":  ar.modID,
		"the server admin of the area": ar.adminID,
	} {
		if hasID(candidates(t, ar.admin, pseudonymOf(t, a, id), ar.zone.ID), id) {
			t.Errorf("%s is listed", what)
		}
	}
	for _, it := range candidates(t, ar.admin, "admin", ar.zone.ID) {
		var name string
		_ = json.Unmarshal(it["pseudonym"], &name)
		if name == "admin" {
			t.Error("the RCON admin is listed")
		}
	}

	ar.admin.do(http.MethodGet, "/assignment-candidates?q=a", nil).want(t, "one character", http.StatusUnprocessableEntity)
	ar.mod.do(http.MethodGet, "/assignment-candidates?q=mod", nil).want(t, "moderator searches", http.StatusForbidden)
	sc, sup := member(t, a, "sup")
	passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
	mustAssign(t, ar.admin, map[string]any{"user_id": sup, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable})
	sc.do(http.MethodGet, "/assignment-candidates?q=mod", nil).want(t, "supporter searches", http.StatusForbidden)

	prefix := uniq("many")
	for i := 0; i < 21; i++ {
		member(t, a, prefix)
	}
	if n := len(candidates(t, ar.admin, prefix, "")); n != 20 {
		t.Errorf("hits for 21 matching accounts = %d, want 20", n)
	}
}
