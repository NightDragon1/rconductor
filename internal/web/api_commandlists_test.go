// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// TestM9AreaOfNobody: the empty area_key names the servers without a
// server admin (M-9), in a new list and as a filter; a missing one is
// still refused.
func TestM9AreaOfNobody(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	hash := f.passwordHash(t)
	root := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "root", Role: "rcon_admin", PasswordHash: hash, CreatedBy: f.adminID})
	f.giveRole(t, root, "rcon_admin")
	cookies := []*http.Cookie{f.login(t, "root")}
	post := func(body string) (int, string) {
		rec := f.do(t, call{method: http.MethodPost, path: "/api/v1/command-lists", body: body, origin: "http://panel.lan", cookies: cookies})
		return rec.Code, rec.Body.String()
	}
	if code, body := post(`{"name":"nobody","area_key":""}`); code != http.StatusCreated {
		t.Fatalf("empty area_key = %d %s", code, body)
	}
	if code, body := post(`{"name":"other","area_key":"` + root + `"}`); code != http.StatusCreated {
		t.Fatalf("area_key of an admin = %d %s", code, body)
	}
	if code, _ := post(`{"name":"none"}`); code != http.StatusUnprocessableEntity {
		t.Errorf("no area_key = %d, want 422", code)
	}
	names := func(query string) []string {
		rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/command-lists" + query, cookies: cookies})
		var got struct {
			Items []struct {
				Name string  `json:"name"`
				Area *string `json:"area_key"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, l := range got.Items {
			if l.Area == nil {
				t.Errorf("list %s without area_key", l.Name)
			}
			out = append(out, l.Name)
		}
		return out
	}
	if got := names("?area="); len(got) != 1 || got[0] != "nobody" {
		t.Errorf("lists of the empty area = %v", got)
	}
	if got := names(""); len(got) != 2 {
		t.Errorf("all lists = %v", got)
	}
}
