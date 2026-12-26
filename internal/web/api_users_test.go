// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

func (f *apiFixture) login(t *testing.T, pseudonym string) *http.Cookie {
	t.Helper()
	rec := f.do(t, call{method: http.MethodPost, path: "/api/v1/auth/login", body: loginBody(pseudonym, testPassword), origin: "http://panel.lan"})
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s = %d %s", pseudonym, rec.Code, rec.Body.String())
	}
	return sessionCookie(t, rec, "rcd_session")
}

func TestUsersAPI(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	admin := f.login(t, "Boss")
	mod := f.login(t, "Mod")

	rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/users", cookies: []*http.Cookie{admin}})
	var list api.UserList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	// The RCON admin sees everyone, himself included (Design 9.3).
	if len(list.Items) != 2 || list.Items[0].Pseudonym != "Boss" || list.Items[1].Pseudonym != "Mod" {
		t.Errorf("admin lists %+v", list.Items)
	}

	// A member sees only himself; any other user is outside his
	// visibility and answers 404 (Design 9.3, ROLE-016).
	rec = f.do(t, call{method: http.MethodGet, path: "/api/v1/users/" + f.adminID, cookies: []*http.Cookie{mod}})
	if rec.Code != http.StatusNotFound {
		t.Errorf("member reads the admin = %d", rec.Code)
	}
	// ROLE-008: no promotion to the caller's level.
	rec = f.do(t, call{method: http.MethodPatch, path: "/api/v1/users/" + f.userID, body: `{"role":"rcon_admin"}`,
		cookies: []*http.Cookie{admin}, origin: "http://panel.lan"})
	if rec.Code != http.StatusForbidden {
		t.Errorf("promotion = %d %s", rec.Code, rec.Body.String())
	}
	var cur api.User
	if rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/users/" + f.userID, cookies: []*http.Cookie{admin}}); json.Unmarshal(rec.Body.Bytes(), &cur) != nil || cur.Version == nil {
		t.Fatalf("read the version: %d %s", rec.Code, rec.Body.String())
	}
	// ROLE-019: the version read before is required.
	rec = f.do(t, call{method: http.MethodPatch, path: "/api/v1/users/" + f.userID, body: `{"role":"member"}`,
		cookies: []*http.Cookie{admin}, origin: "http://panel.lan"})
	if rec.Code != http.StatusPreconditionRequired {
		t.Errorf("change without If-Match = %d", rec.Code)
	}
	// The account role of a member stays member (Design 9.1).
	rec = f.do(t, call{method: http.MethodPatch, path: "/api/v1/users/" + f.userID, body: `{"role":"member"}`,
		cookies: []*http.Cookie{admin}, origin: "http://panel.lan", headers: map[string]string{"If-Match": `"` + *cur.Version + `"`}})
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"role":"member"`) {
		t.Errorf("change = %d %s", rec.Code, rec.Body.String())
	}
	// D-129: a change of rights ends no session.
	if rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/auth/session", cookies: []*http.Cookie{mod}}); rec.Code != http.StatusOK {
		t.Errorf("session after the change = %d", rec.Code)
	}
}

// TestForcedPasswordChange covers AUTH-010 over HTTP: with the flag set
// only /me/password, /auth/logout and /auth/session work.
func TestForcedPasswordChange(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	admin := f.login(t, "Boss")
	rec := f.do(t, call{method: http.MethodPost, path: "/api/v1/users/" + f.userID + "/password-reset", cookies: []*http.Cookie{admin}, origin: "http://panel.lan"})
	var reset api.PasswordReset
	if err := json.Unmarshal(rec.Body.Bytes(), &reset); err != nil || rec.Code != http.StatusOK || len(reset.Password) != 20 {
		t.Fatalf("reset = %d %s", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Cache-Control") != "no-store" {
		t.Error("temporary password may be cached")
	}

	r := f.do(t, call{method: http.MethodPost, path: "/api/v1/auth/login", body: loginBody("Mod", reset.Password), origin: "http://panel.lan"})
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"must_change_password":true`) {
		t.Fatalf("login with temporary password = %d %s", r.Code, r.Body.String())
	}
	mod := sessionCookie(t, r, "rcd_session")
	rec = f.do(t, call{method: http.MethodGet, path: "/api/v1/me", cookies: []*http.Cookie{mod}})
	var p api.Problem
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	if rec.Code != http.StatusForbidden || p.Reason == nil || *p.Reason != api.ReasonCodePasswordChangeRequired {
		t.Errorf("GET /me before the change = %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/auth/session", cookies: []*http.Cookie{mod}}); rec.Code != http.StatusOK {
		t.Errorf("session before the change = %d", rec.Code)
	}
	body := `{"current_password":"` + reset.Password + `","new_password":"my own new password"}`
	if rec := f.do(t, call{method: http.MethodPost, path: "/api/v1/me/password", body: body, cookies: []*http.Cookie{mod}, origin: "http://panel.lan"}); rec.Code != http.StatusNoContent {
		t.Fatalf("change = %d %s", rec.Code, rec.Body.String())
	}
	if rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/me", cookies: []*http.Cookie{mod}}); rec.Code != http.StatusOK {
		t.Errorf("GET /me after the change = %d %s", rec.Code, rec.Body.String())
	}
}

func TestProfilesAPI(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	mod := f.login(t, "Mod")
	rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/profiles", cookies: []*http.Cookie{mod}})
	var list api.ProfileList
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("profiles = %d %s", rec.Code, rec.Body.String())
	}
	// All shipped profiles; the list is ordered by name, so look up by slug.
	bySlug := map[string]api.GameProfile{}
	for _, p := range list.Items {
		bySlug[p.Slug] = p
	}
	java, ok := bySlug["minecraft-java"]
	if len(list.Items) != shippedProfiles(t) || !ok || len(java.Catalog) != 38 {
		t.Fatalf("profiles = %+v", list.Items)
	}
	if java.MaxLength != 1000 || len(java.Wrappers) == 0 || java.Wrappers[0] != "execute" || java.LastError != nil {
		t.Errorf("profile details = %+v", java)
	}
	gtnh, ok := bySlug["minecraft-gtnh"]
	if !ok || len(gtnh.Catalog) != 83 || len(gtnh.Wrappers) != 0 || gtnh.LastError != nil {
		t.Errorf("gtnh profile = %+v", gtnh)
	}
}

// TestProfilePortsByRole covers D-056 for GET /profiles: the RCON port
// only for the RCON admin, game ports also for server admins, no port
// field at all for others.
func TestProfilePortsByRole(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	var hash string
	if err := f.st.DB.QueryRow(`SELECT password_hash FROM users WHERE id = ?`, f.userID).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	sa := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "SA", PasswordHash: hash, CreatedBy: f.adminID})
	storetest.ServerAdmin(t, f.st, sa, storetest.CreateServer(t, f.st, "", "mc"))
	for who, want := range map[string][2]bool{"Boss": {true, true}, "SA": {false, true}, "Mod": {false, false}} {
		rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/profiles", cookies: []*http.Cookie{f.login(t, who)}})
		var raw struct {
			Items []map[string]json.RawMessage `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw.Items) == 0 {
			t.Fatalf("%s: %d %s", who, rec.Code, rec.Body.String())
		}
		// formatting (CMD-017) for every role, e.g. on the Minecraft profiles.
		seen := false
		for _, p := range raw.Items {
			seen = seen || string(p["formatting"]) == `"minecraft"`
		}
		if !seen {
			t.Errorf("%s: no profile with formatting minecraft", who)
		}
		for _, p := range raw.Items {
			_, rcon := p["default_port"]
			_, game := p["game_ports"]
			if rcon != want[0] || game != want[1] {
				t.Fatalf("%s: default_port present=%t, game_ports present=%t, want %v", who, rcon, game, want)
			}
		}
	}
}

// TestShortcutsInSession covers revision 2.4 candidate 7 for UI-008:
// keyboard shortcuts are off by default; once the RCON admin switches them
// on, every session shows it.
func TestShortcutsInSession(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	admin := f.login(t, "Boss")
	mod := f.login(t, "Mod")
	session := func(c *http.Cookie) string {
		return f.do(t, call{method: http.MethodGet, path: "/api/v1/auth/session", cookies: []*http.Cookie{c}}).Body.String()
	}
	if !strings.Contains(session(mod), `"shortcuts_enabled":false`) {
		t.Errorf("default = %s", session(mod))
	}
	if rec := f.do(t, call{method: http.MethodPatch, path: "/api/v1/settings", cookies: []*http.Cookie{mod}, origin: "http://panel.lan",
		body: `{"ui.shortcuts_enabled":true}`}); rec.Code != http.StatusForbidden {
		t.Errorf("moderator switches shortcuts: %d", rec.Code)
	}
	if rec := f.do(t, call{method: http.MethodPatch, path: "/api/v1/settings", cookies: []*http.Cookie{admin}, origin: "http://panel.lan",
		body: `{"ui.shortcuts_enabled":true}`}); rec.Code != http.StatusOK {
		t.Fatalf("admin switches shortcuts: %d %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(session(mod), `"shortcuts_enabled":true`) {
		t.Errorf("after switching = %s", session(mod))
	}
}

// shippedProfiles is the number of profile files the panel ships.
func shippedProfiles(t *testing.T) int {
	t.Helper()
	entries, err := os.ReadDir("../../profiles")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".yaml") {
			n++
		}
	}
	return n
}
