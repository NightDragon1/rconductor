// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// The say prefix belongs to the zone of a server in the model 1.4 (D-131);
// it is read with GET /zones/{id} and set with PATCH /zones/{id}.

// sayPrefixOf reads the zone as c, with status.
func sayPrefixOf(t *testing.T, f *apiFixture, c *http.Cookie, zone string) (api.Zone, int) {
	t.Helper()
	rec := f.do(t, call{method: http.MethodGet, path: "/api/v1/zones/" + zone, cookies: []*http.Cookie{c}})
	var z api.Zone
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &z); err != nil {
			t.Fatal(err)
		}
	}
	return z, rec.Code
}

// putSayPrefix changes the zone with body as c; ifMatch "" sends no
// If-Match.
func putSayPrefix(t *testing.T, f *apiFixture, c *http.Cookie, zone, body, ifMatch string) (int, string) {
	t.Helper()
	h := map[string]string{}
	if ifMatch != "" {
		h["If-Match"] = `"` + ifMatch + `"`
	}
	rec := f.do(t, call{method: http.MethodPatch, path: "/api/v1/zones/" + zone, cookies: []*http.Cookie{c},
		origin: "http://panel.lan", body: body, headers: h})
	return rec.Code, rec.Body.String()
}

// TestSayPrefix: GET and PATCH /zones/{id} (CMD-020, D-082, D-131) are 404
// for an unknown zone; the RCON admin reads, sets and clears the prefix;
// invalid prefixes are 422, a stale version 409, and every change is in
// the audit.
func TestSayPrefix(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	admin := f.login(t, "Boss")
	id, _ := storetest.Assign(t, f.st, storetest.Assignment{User: f.userID, Servers: []string{storetest.CreateServer(t, f.st, "", "mc")}})
	if got := f.do(t, call{method: http.MethodGet, path: "/api/v1/zones/" + id}).Code; got != http.StatusUnauthorized {
		t.Errorf("without session = %d, want 401", got)
	}
	const unknown = "00000000-0000-4000-8000-000000000000"
	if _, got := sayPrefixOf(t, f, admin, unknown); got != http.StatusNotFound {
		t.Errorf("GET unknown zone = %d, want 404", got)
	}
	if got, _ := putSayPrefix(t, f, admin, unknown, `{"say_prefix":"[R]"}`, "1"); got != http.StatusNotFound {
		t.Errorf("PATCH unknown zone = %d, want 404", got)
	}
	p, got := sayPrefixOf(t, f, admin, id)
	if got != http.StatusOK || p.SayPrefix != "" {
		t.Fatalf("GET = %d %+v, want no prefix", got, p)
	}
	for _, bad := range []string{strings.Repeat("x", 17), "[§cR]", "a\u0001", "a\u202eb", "a\nb"} {
		body, _ := json.Marshal(map[string]string{"say_prefix": bad})
		if got, b := putSayPrefix(t, f, admin, id, string(body), p.Version); got != http.StatusUnprocessableEntity {
			t.Errorf("prefix %q = %d %s, want 422", bad, got, b)
		}
	}
	if got, b := putSayPrefix(t, f, admin, id, `{"say_prefix":" [R] "}`, p.Version); got != http.StatusOK || !strings.Contains(b, `"say_prefix":"[R]"`) {
		t.Fatalf("set = %d %s", got, b)
	}
	if got, _ := putSayPrefix(t, f, admin, id, `{"say_prefix":"[X]"}`, p.Version); got != http.StatusConflict {
		t.Errorf("stale version = %d, want 409", got)
	}
	q, _ := sayPrefixOf(t, f, admin, id)
	if q.SayPrefix != "[R]" || q.Version == p.Version {
		t.Errorf("after set: %+v, before %+v", q, p)
	}
	// CMD-020: a missing or null say_prefix removes nothing; "" does.
	for _, body := range []string{`{}`, `{"say_prefix":null}`} {
		cur, _ := sayPrefixOf(t, f, admin, id)
		_, _ = putSayPrefix(t, f, admin, id, body, cur.Version)
		if r, _ := sayPrefixOf(t, f, admin, id); r.SayPrefix != "[R]" {
			t.Errorf("%s removed the prefix: %+v", body, r)
		}
	}
	q, _ = sayPrefixOf(t, f, admin, id)
	if got, _ := putSayPrefix(t, f, admin, id, `{"say_prefix":""}`, q.Version); got != http.StatusOK {
		t.Errorf("clear = %d", got)
	}
	if r, _ := sayPrefixOf(t, f, admin, id); r.SayPrefix != "" {
		t.Errorf("after clear: %+v", r)
	}
	var n int
	if err := f.st.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'zone.update' AND target_id = ? AND payload LIKE '%"say_prefix":"[R]"%'`, id).Scan(&n); err != nil || n < 1 {
		t.Errorf("audit entries with the prefix = %d %v", n, err)
	}
	if err := f.st.DB.QueryRow(`SELECT COUNT(*) FROM audit_log WHERE action = 'zone.update' AND target_id = ? AND payload LIKE '%"say_prefix":""%'`, id).Scan(&n); err != nil || n != 1 {
		t.Errorf("audit entries of the clear = %d %v, want 1", n, err)
	}
}

// TestSayPrefixRoles: the RCON admin and a server admin of the zone's area
// read and write the prefix; a server admin of another area gets 404 as
// outside his areas; moderators and supporters get 403 (Design 9.3). The
// rights come before the version: without If-Match only those who may
// write get 428 (D-051).
func TestSayPrefixRoles(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	hash := f.passwordHash(t)
	saID := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "SA", PasswordHash: hash, CreatedBy: f.adminID})
	otherID := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "Other", PasswordHash: hash, CreatedBy: f.adminID})
	supID := storetest.CreateUser(t, f.st, storetest.User{Pseudonym: "Sup", PasswordHash: hash, CreatedBy: f.adminID})
	a, b := storetest.CreateServer(t, f.st, "", "a"), storetest.CreateServer(t, f.st, "", "b")
	storetest.ServerAdmin(t, f.st, saID, a)
	storetest.ServerAdmin(t, f.st, otherID, b)
	own, _ := storetest.Assign(t, f.st, storetest.Assignment{User: f.userID, Servers: []string{a}})
	storetest.Assign(t, f.st, storetest.Assignment{User: supID, Role: "supporter", Zone: own})
	var foreign string
	if err := f.st.DB.QueryRow(`SELECT zone_id FROM servers WHERE id = ?`, b).Scan(&foreign); err != nil {
		t.Fatal(err)
	}
	if _, err := f.st.DB.Exec(`UPDATE settings SET value = 'true' WHERE key = 'supporters.enabled'`); err != nil {
		t.Fatal(err)
	}
	f.checker.Invalidate()
	admin := f.login(t, "Boss")
	sa, mod, sup := f.login(t, "SA"), f.login(t, "Mod"), f.login(t, "Sup")
	for _, tc := range []struct {
		who  string
		c    *http.Cookie
		zone string
		want int // refusal, or 0 for allowed
	}{
		{"RCON admin", admin, foreign, 0},
		{"server admin of the area", sa, own, 0},
		{"server admin of another area", sa, foreign, http.StatusNotFound},
		{"moderator", mod, own, http.StatusForbidden},
		{"supporter", sup, own, http.StatusForbidden},
	} {
		p, get := sayPrefixOf(t, f, tc.c, tc.zone)
		noVersion, _ := putSayPrefix(t, f, tc.c, tc.zone, `{"say_prefix":"[R]"}`, "")
		version := p.Version
		if version == "" {
			version = "1"
		}
		put, _ := putSayPrefix(t, f, tc.c, tc.zone, `{"say_prefix":"[R]"}`, version)
		if tc.want == 0 {
			if get != http.StatusOK || noVersion != http.StatusPreconditionRequired || put != http.StatusOK {
				t.Errorf("%s: GET %d, PATCH without If-Match %d, PATCH %d; want 200, 428, 200", tc.who, get, noVersion, put)
			}
			continue
		}
		// Moderator and supporter see their zone (GET 200) but may not
		// change it; outside the areas even the zone is unknown.
		wantGet := http.StatusOK
		if tc.want == http.StatusNotFound {
			wantGet = http.StatusNotFound
		}
		if get != wantGet || noVersion != tc.want || put != tc.want {
			t.Errorf("%s: GET %d, PATCH without If-Match %d, PATCH %d; want GET %d, PATCH %d", tc.who, get, noVersion, put, wantGet, tc.want)
		}
	}
}

// TestC414SayPrefixRoleBeforeBody (D-051): a role without the right gets
// 403 for a PATCH with an invalid say_prefix, not the refusal of the body;
// the RCON admin gets 422 for it.
func TestC414SayPrefixRoleBeforeBody(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	admin, mod := f.login(t, "Boss"), f.login(t, "Mod")
	id, _ := storetest.Assign(t, f.st, storetest.Assignment{User: f.userID, Servers: []string{storetest.CreateServer(t, f.st, "", "g414")}})
	f.checker.Invalidate()
	p, _ := sayPrefixOf(t, f, admin, id)
	for _, body := range []string{`{"say_prefix":"a\u0001"}`, `{"say_prefix":"` + strings.Repeat("x", 17) + `"}`} {
		if got, b := putSayPrefix(t, f, mod, id, body, p.Version); got != http.StatusForbidden {
			t.Errorf("moderator with body %q = %d %s, want 403", body, got, b)
		}
	}
	if got, b := putSayPrefix(t, f, admin, id, `{"say_prefix":"a\u0001"}`, p.Version); got != http.StatusUnprocessableEntity {
		t.Errorf("admin with an invalid say_prefix = %d %s, want 422", got, b)
	}
}
