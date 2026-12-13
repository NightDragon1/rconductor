// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/buildinfo"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// UI-015: every role learns the panel version from GET /auth/session,
// and the login answer carries it as well.
func TestSessionCarriesPanelVersion(t *testing.T) {
	old := buildinfo.Version
	buildinfo.Version = "0.10"
	t.Cleanup(func() { buildinfo.Version = old })

	f := newAPIFixture(t, Proxies{})
	hash := f.passwordHash(t)
	sadmin := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "Sadmin", PasswordHash: hash, CreatedBy: f.adminID})
	low := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "Low", PasswordHash: hash, CreatedBy: f.adminID})
	server := storetest.CreateServer(t, f.st, "", "mc")
	storetest.ServerAdmin(t, f.st, sadmin, server)
	zone, _ := storetest.Assign(t, f.st, storetest.Assignment{User: f.userID, Servers: []string{server}})
	storetest.Assign(t, f.st, storetest.Assignment{User: low, Role: "supporter", Zone: zone})

	// The session names the account role: rcon_admin or member (Design 9.1).
	for _, tc := range []struct{ pseudonym, role, account string }{
		{"Boss", "rcon_admin", "rcon_admin"}, {"Sadmin", "server_admin", "member"}, {"Mod", "moderator", "member"}, {"Low", "supporter", "member"},
	} {
		t.Run(tc.role, func(t *testing.T) {
			rec := f.do(t, call{method: http.MethodPost, path: "/api/v1/auth/login", body: loginBody(tc.pseudonym, testPassword), origin: "http://panel.lan"})
			var login api.Session
			if err := json.Unmarshal(rec.Body.Bytes(), &login); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("login = %d %s", rec.Code, rec.Body.String())
			}
			if login.PanelVersion != "0.10" {
				t.Errorf("login panel_version = %q", login.PanelVersion)
			}
			c := sessionCookie(t, rec, "rcd_session")
			rec = f.do(t, call{method: http.MethodGet, path: "/api/v1/auth/session", cookies: []*http.Cookie{c}})
			var s api.Session
			if err := json.Unmarshal(rec.Body.Bytes(), &s); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("session = %d %s", rec.Code, rec.Body.String())
			}
			if string(s.User.Role) != tc.account || s.PanelVersion != "0.10" {
				t.Errorf("session role %q panel_version %q", s.User.Role, s.PanelVersion)
			}
		})
	}
}
