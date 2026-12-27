// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/NightDragon1/rconductor/internal/api"
)

// NFR-007: everybody sets the own language, one of nine; the profile and
// the session name it.
func TestNFR007OwnLanguage(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	mod := f.login(t, "Mod")
	read := func() string {
		t.Helper()
		var me api.User
		var s api.Session
		for path, to := range map[string]any{"/api/v1/me": &me, "/api/v1/auth/session": &s} {
			rec := f.do(t, call{method: http.MethodGet, path: path, cookies: []*http.Cookie{mod}})
			if err := json.Unmarshal(rec.Body.Bytes(), to); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("%s = %d %s", path, rec.Code, rec.Body.String())
			}
		}
		if deref(me.Language) != deref(s.User.Language) {
			t.Errorf("language: /me %q, session %q", deref(me.Language), deref(s.User.Language))
		}
		return deref(me.Language)
	}
	set := func(body string) int {
		t.Helper()
		return f.do(t, call{method: http.MethodPatch, path: "/api/v1/me", body: body, cookies: []*http.Cookie{mod}, origin: "http://panel.lan"}).Code
	}
	if got := read(); got != "" {
		t.Errorf("language before a choice = %q, want none", got)
	}
	if code := set(`{"language":"pl"}`); code != http.StatusOK || read() != "pl" {
		t.Errorf("set pl = %d, language %q", code, read())
	}
	for _, l := range []string{"xx", "", "PL", "de-DE"} {
		if code := set(`{"language":"` + l + `"}`); code != http.StatusUnprocessableEntity || read() != "pl" {
			t.Errorf("set %q = %d, language %q", l, code, read())
		}
	}
	// Another change of the profile leaves the language alone.
	if code := set(`{"first_name":"Max"}`); code != http.StatusOK || read() != "pl" {
		t.Errorf("other change = %d, language %q", code, read())
	}
	// Nobody reads the language of somebody else.
	rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/users/" + f.userID, cookies: []*http.Cookie{f.login(t, "Boss")}})
	var u api.User
	if err := json.Unmarshal(rec.Body.Bytes(), &u); err != nil || rec.Code != http.StatusOK || u.Language != nil {
		t.Errorf("user read by the RCON admin = %d %s", rec.Code, rec.Body.String())
	}
}

// NFR-007: the account of a redeemed invitation starts with the language
// of the browser; an unknown one is refused.
func TestNFR007InviteLanguage(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	admin := f.login(t, "Boss")
	redeem := func(name, language string) int {
		t.Helper()
		rec := f.do(t, call{method: http.MethodPost, path: "/api/v1/invites", body: `{"role":"member"}`, cookies: []*http.Cookie{admin}, origin: "http://panel.lan"})
		var inv api.InviteCreated
		if err := json.Unmarshal(rec.Body.Bytes(), &inv); err != nil || rec.Code != http.StatusCreated {
			t.Fatalf("invite = %d %s", rec.Code, rec.Body.String())
		}
		return f.do(t, call{method: http.MethodPost, path: "/api/v1/invites/redeem", origin: "http://panel.lan",
			body: `{"token":"` + deref(inv.Token) + `","pseudonym":"` + name + `","password":"` + testPassword + `","language":"` + language + `"}`}).Code
	}
	if code := redeem("Nova", "xx"); code != http.StatusUnprocessableEntity {
		t.Errorf("unknown language = %d", code)
	}
	if code := redeem("Nova", "hu"); code != http.StatusCreated {
		t.Fatalf("redeem = %d", code)
	}
	rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/auth/session", cookies: []*http.Cookie{f.login(t, "Nova")}})
	var s api.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil || deref(s.User.Language) != "hu" {
		t.Errorf("session = %d %s", rec.Code, rec.Body.String())
	}
}
