// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// adminsBody is the largest change the contract allows (ServerAdminsChange):
// 1000 servers with 64 admins each and 1000 decisions.
func adminsBody(t *testing.T) string {
	t.Helper()
	const id = "0b7e3c1a-8c55-4c1b-9d2e-1f2a3b4c5d6e"
	type set struct {
		Server string   `json:"server_id"`
		Admins []string `json:"admin_ids"`
	}
	type decision struct {
		Zone   string `json:"zone_id"`
		Choice string `json:"choice"`
	}
	var in struct {
		Servers   []set      `json:"servers"`
		Decisions []decision `json:"decisions"`
	}
	admins := make([]string, 64)
	for i := range admins {
		admins[i] = id
	}
	for range 1000 {
		in.Servers = append(in.Servers, set{id, admins})
		in.Decisions = append(in.Decisions, decision{id, "assign_all"})
	}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// TestT025AdminsBody: the largest change of the server admins the contract
// allows gets through for the RCON admin, by its length and chunked; for
// every other role and every other path the small limit holds.
func TestT025AdminsBody(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	hash := f.passwordHash(t)
	body := adminsBody(t)
	if len(body) <= MaxBody {
		t.Fatalf("setup: only %d bytes", len(body))
	}
	const large = http.StatusRequestEntityTooLarge
	for _, role := range []string{"rcon_admin", "server_admin", "moderator", "supporter"} {
		name := "body-" + role
		f.giveRole(t, storetest.CreateUser(t, f.st, storetest.User{Pseudonym: name, Role: role, PasswordHash: hash, CreatedBy: f.adminID}), role)
		session := f.login(t, name)
		for _, path := range []string{"/api/v1/server-admins/preview", "/api/v1/server-admins/apply"} {
			for _, chunked := range []bool{false, true} {
				r := apiRequest(http.MethodPost, "http://panel.lan"+path, strings.NewReader(body))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Origin", "http://panel.lan")
				r.Header.Set("If-Match", `"1"`)
				if chunked {
					r.ContentLength = -1
				}
				r.AddCookie(session)
				rec := httptest.NewRecorder()
				f.h.ServeHTTP(rec, r)
				// The RCON admin gets the answer about the content: no such server.
				if role != "rcon_admin" && rec.Code != large || role == "rcon_admin" && (rec.Code == large || rec.Code >= http.StatusInternalServerError) {
					t.Errorf("%s at %s, chunked %v = %d", role, path, chunked, rec.Code)
				}
			}
		}
		if code := f.raw(http.MethodPatch, "/api/v1/settings", body, session); code != large {
			t.Errorf("%s at another path = %d", role, code)
		}
		if code := f.raw(http.MethodPost, "/api/v1/server-admins/preview", strings.Repeat(" ", 3<<20+1), session); code != large {
			t.Errorf("%s over 3 MiB = %d", role, code)
		}
	}
}
