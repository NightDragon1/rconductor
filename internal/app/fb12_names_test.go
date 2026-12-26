// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

type names struct {
	FirstName *string `json:"first_name"`
	LastName  *string `json:"last_name"`
}

// TestFB12NamesContract: PATCH /me takes first and last name apart, GET
// /me and the user entry return them, an empty value removes one, the
// search finds both and an overlong value is refused.
func TestFB12NamesContract(t *testing.T) {
	f := newRightsFixture(t)
	sup := f.as(rSU)
	var got names
	sup.must(http.MethodPatch, "/me", map[string]string{"first_name": "Kim", "last_name": "Nguyen"}, &got, http.StatusOK)
	if got.FirstName == nil || *got.FirstName != "Kim" || got.LastName == nil || *got.LastName != "Nguyen" {
		t.Fatalf("PATCH /me: %+v", got)
	}
	got = names{}
	sup.must(http.MethodGet, "/me", nil, &got, http.StatusOK)
	if got.FirstName == nil || *got.FirstName != "Kim" || got.LastName == nil || *got.LastName != "Nguyen" {
		t.Fatalf("GET /me: %+v", got)
	}
	for _, q := range []string{"kim", "nguyen"} {
		var list struct{ Items []struct{ ID string } }
		f.as(rA).must(http.MethodGet, "/users?q="+q, nil, &list, http.StatusOK)
		if len(list.Items) != 1 || list.Items[0].ID != f.ids[rSU] {
			t.Errorf("search %q: %+v", q, list.Items)
		}
	}
	got = names{}
	sup.must(http.MethodPatch, "/me", map[string]string{"last_name": ""}, &got, http.StatusOK)
	if got.FirstName == nil || *got.FirstName != "Kim" || got.LastName != nil {
		t.Errorf("last name removed: %+v", got)
	}
	if status, _ := f.rawBody(rSU, http.MethodPatch, "/me", map[string]string{"last_name": strings.Repeat("x", 65)}); status != http.StatusUnprocessableEntity && status != http.StatusBadRequest {
		t.Errorf("65 characters: %d", status)
	}
}

// TestFB12NamesByRole is the matrix of the names (AUTH-009, D-141): who
// sees the user entry of the supporter sees both names (RCON admin, the
// server admin of the area, the moderator who manages supporters, the
// supporter himself); others find no entry. Only the RCON admin changes
// them on the entry; everyone changes his own through /me.
func TestFB12NamesByRole(t *testing.T) {
	f := newRightsFixture(t)
	f.as(rSU).must(http.MethodPatch, "/me", map[string]string{"first_name": "Sam", "last_name": "Supporter"}, nil, http.StatusOK)
	path := "/users/" + f.ids[rSU]
	for _, role := range []string{rA, rSI, rSO, rMR, rMN, rSU} {
		status, body := f.rawBody(role, http.MethodGet, path, nil)
		var u names
		_ = json.Unmarshal(body, &u)
		switch role {
		case rSO, rMN:
			if status != http.StatusNotFound {
				t.Errorf("%s reads: %d, want 404", role, status)
			}
		default:
			if status != http.StatusOK || u.FirstName == nil || *u.FirstName != "Sam" || u.LastName == nil || *u.LastName != "Supporter" {
				t.Errorf("%s reads: %d %s", role, status, body)
			}
		}
	}
	for _, role := range []string{rA, rSI, rSO, rMR, rMN, rSU} {
		want := map[string]int{rA: http.StatusOK, rSI: http.StatusForbidden, rSO: http.StatusNotFound,
			rMR: http.StatusForbidden, rMN: http.StatusNotFound, rSU: http.StatusForbidden}[role]
		if status, body := f.rawBody(role, http.MethodPatch, path, map[string]string{"last_name": "By " + role}); status != want {
			t.Errorf("%s changes: %d %s, want %d", role, status, body, want)
		}
	}
	var u names
	f.as(rA).must(http.MethodGet, path, nil, &u, http.StatusOK)
	if u.LastName == nil || *u.LastName != "By "+rA {
		t.Errorf("after the RCON admin: %+v", u)
	}
	for _, role := range []string{rA, rSI, rSO, rMR, rMN, rSU} {
		var me names
		f.as(role).must(http.MethodPatch, "/me", map[string]string{"first_name": "F " + role, "last_name": "L " + role}, &me, http.StatusOK)
		if me.FirstName == nil || *me.FirstName != "F "+role || me.LastName == nil || *me.LastName != "L "+role {
			t.Errorf("%s own: %+v", role, me)
		}
	}
}
