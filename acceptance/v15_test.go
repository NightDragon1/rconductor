// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd15

package acceptance

// Acceptance tests of 1.5. The tag rcd15 keeps them out of the runs until
// the features are there; scripts/acceptance-run.sh then sets it.

import (
	"encoding/json"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

type object map[string]json.RawMessage

func (r response) object(t *testing.T) object {
	t.Helper()
	var o object
	r.decode(t, &o)
	return o
}

func (o object) str(t *testing.T, key string) string {
	t.Helper()
	raw, ok := o[key]
	if !ok || string(raw) == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatalf("%s = %s, want a string", key, raw)
	}
	return s
}

func (o object) child(t *testing.T, key string) object {
	t.Helper()
	raw, ok := o[key]
	if !ok {
		t.Fatalf("field %q is missing", key)
	}
	var c object
	if err := json.Unmarshal(raw, &c); err != nil {
		t.Fatalf("%s = %s, want an object", key, raw)
	}
	return c
}

// patchSetting changes one global setting as c and returns the answer.
func patchSetting(t *testing.T, c *client, key string, value any) response {
	t.Helper()
	_, etag := settings(t, admin(t))
	return c.do(http.MethodPatch, "/settings", map[string]any{key: value}, "If-Match", etag)
}

// setFor sets a global setting and puts the old value back at the end.
func setFor(t *testing.T, key string, value any) {
	t.Helper()
	a := admin(t)
	old, _ := settings(t, a)
	before, ok := old[key]
	if !ok {
		t.Fatalf("setting %q is missing", key)
	}
	patchSetting(t, a, key, value).want(t, "set "+key, http.StatusOK)
	t.Cleanup(func() { patchSetting(t, admin(t), key, before).want(t, "restore "+key, http.StatusOK) })
}

func sameDuration(t *testing.T, got any, want time.Duration) {
	t.Helper()
	s, _ := got.(string)
	d, err := time.ParseDuration(s)
	if err != nil || d != want {
		t.Errorf("duration = %v, want %s", got, want)
	}
}

// UI-030: threshold and duration of the load colour are settings with
// defaults 90 % and 10 min and the bounds 50 to 100 % and 1 to 60 min.
func TestUI030Settings(t *testing.T) {
	a := admin(t)
	s, _ := settings(t, a)
	if s["load.warn_percent"] != float64(90) {
		t.Errorf("load.warn_percent = %v, want 90", s["load.warn_percent"])
	}
	sameDuration(t, s["load.warn_duration"], 10*time.Minute)

	for _, v := range []any{49, 101, "90", nil} {
		patchSetting(t, a, "load.warn_percent", v).want(t, "percent out of bounds", http.StatusUnprocessableEntity)
	}
	for _, v := range []any{"0m", "59s", "61m", 10} {
		patchSetting(t, a, "load.warn_duration", v).want(t, "duration out of bounds", http.StatusUnprocessableEntity)
	}
	setFor(t, "load.warn_percent", 50)
	patchSetting(t, a, "load.warn_percent", 100).want(t, "100 %", http.StatusOK)
	setFor(t, "load.warn_duration", "1m")
	patchSetting(t, a, "load.warn_duration", "60m").want(t, "60 min", http.StatusOK)
}

var displayKeys = map[string]string{"display.cpu": "display_cpu", "display.mem": "display_mem", "display.ports": "display_ports"}

func sessionUI(t *testing.T, c *client) object {
	t.Helper()
	return c.do(http.MethodGet, "/auth/session", nil).want(t, "session", http.StatusOK).object(t).child(t, "ui")
}

// UI-032: the three switches are on by default, only the RCON admin
// changes them, and the session of a server admin tells each one at once.
func TestUI032Switches(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	s, _ := settings(t, a)
	for key, flag := range displayKeys {
		if s[key] != true {
			t.Errorf("%s = %v, want true by default", key, s[key])
		}
		if got := string(sessionUI(t, ar.admin)[flag]); got != "true" {
			t.Errorf("session of the server admin: %s = %q, want true", flag, got)
		}
		patchSetting(t, ar.admin, key, false).want(t, "server admin sets "+key, http.StatusForbidden)
		patchSetting(t, a, key, "no").want(t, key+" as text", http.StatusUnprocessableEntity)
	}
	for key := range displayKeys {
		t.Run(key, func(t *testing.T) {
			setFor(t, key, false)
			ui := sessionUI(t, ar.admin)
			for k, f := range displayKeys {
				want := "true"
				if k == key {
					want = "false"
				}
				if got := string(ui[f]); got != want {
					t.Errorf("with %s off: %s = %q, want %s", key, f, got, want)
				}
			}
		})
	}
}

// UI-032: with the ports switched off the API gives a server admin no game
// ports, in no answer about the server; the RCON admin keeps them, a
// moderator never gets them.
func TestUI032GamePorts(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	path := "/servers/" + ar.servers[0]
	get := func(c *client) object {
		return c.do(http.MethodGet, path, nil).want(t, "GET server", http.StatusOK).object(t)
	}
	has := func(what string, o object, want bool) {
		t.Helper()
		for _, k := range []string{"game_ports", "game_ports_override"} {
			if _, ok := o[k]; ok != want {
				t.Errorf("%s: %s present = %v, want %v", what, k, ok, want)
			}
		}
	}
	has("switched on, server admin", get(ar.admin), true)
	has("switched on, moderator", get(ar.mod), false)

	setFor(t, "display.ports", false)
	has("switched off, server admin", get(ar.admin), false)
	has("switched off, RCON admin", get(a), true)
	has("switched off, moderator", get(ar.mod), false)

	var list struct {
		Items []object `json:"items"`
	}
	ar.admin.do(http.MethodGet, "/servers", nil).want(t, "GET /servers", http.StatusOK).decode(t, &list)
	if len(list.Items) != 1 {
		t.Fatalf("servers of the server admin = %d, want 1", len(list.Items))
	}
	has("switched off, server list", list.Items[0], false)
	has("switched off, answer to a change", ar.admin.do(http.MethodPatch, path, map[string]any{"profile_ids": []string{rconProfile(t, a)}},
		"If-Match", etagOf(get(ar.admin).str(t, "version"))).want(t, "change profiles", http.StatusOK).object(t), false)
}

// UI-006, SRV-009: a moderator gets state and instant of a server, and
// nothing of the container. Without an agent both follow the reachability
// over RCON (D-362); nothing listens on the port of the test servers.
func TestUI006StateForModerator(t *testing.T) {
	ar := newArea(t, admin(t), 1)
	for what, c := range map[string]*client{"moderator": ar.mod, "server admin": ar.admin} {
		sv := c.do(http.MethodGet, "/servers/"+ar.servers[0], nil).want(t, "GET server", http.StatusOK).object(t)
		rt := sv.child(t, "runtime")
		if got := rt.str(t, "state"); got != "offline" {
			t.Errorf("%s: state = %q, want offline", what, got)
		}
		since, err := time.Parse(time.RFC3339, rt.str(t, "state_since"))
		if err != nil {
			t.Errorf("%s: state_since: %v", what, err)
		}
		status, err := time.Parse(time.RFC3339, sv.str(t, "status_since"))
		if err != nil || !since.Equal(status) {
			t.Errorf("%s: state_since = %v, want status_since %v", what, since, status)
		}
		if _, ok := rt["container"]; ok {
			t.Errorf("%s: container part without an agent", what)
		}
	}
}

// UI-021: GET /areas names the server admins to admins only.
func TestUI021AreaAdmins(t *testing.T) {
	a := admin(t)
	ar := newArea(t, a, 1)
	sup, supID := member(t, a, "sup")
	passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
	mustAssign(t, ar.admin, map[string]any{"user_id": supID, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable})
	name := pseudonymOf(t, a, ar.adminID)
	for _, c := range []struct {
		what   string
		client *client
		names  bool
	}{{"RCON admin", a, true}, {"server admin", ar.admin, true}, {"moderator", ar.mod, false}, {"supporter", sup, false}} {
		r := c.client.do(http.MethodGet, "/areas", nil).want(t, "GET /areas", http.StatusOK)
		var areas struct {
			Items []struct {
				Key    string            `json:"key"`
				Admins []json.RawMessage `json:"admins"`
			} `json:"items"`
		}
		r.decode(t, &areas)
		found := false
		for _, it := range areas.Items {
			if it.Key != ar.zone.AreaKey {
				continue
			}
			found = true
			if (len(it.Admins) > 0) != c.names {
				t.Errorf("%s: %d admins, want names = %v", c.what, len(it.Admins), c.names)
			}
		}
		if !found {
			t.Errorf("%s: the own area is missing", c.what)
		}
		if strings.Contains(string(r.body), name) != c.names {
			t.Errorf("%s: name of the server admin in the answer = %v, want %v", c.what, !c.names, c.names)
		}
	}
}

func languageOf(t *testing.T, c *client) string {
	t.Helper()
	me := c.do(http.MethodGet, "/me", nil).want(t, "GET /me", http.StatusOK).object(t).str(t, "language")
	s := c.do(http.MethodGet, "/auth/session", nil).want(t, "session", http.StatusOK).object(t).child(t, "user").str(t, "language")
	if me != s {
		t.Errorf("language: /me %q, session %q", me, s)
	}
	return me
}

// NFR-007: every account sets its own language, one of nine; anything else
// is refused and changes nothing. A new account has none until it chooses.
func TestNFR007Language(t *testing.T) {
	a := admin(t)
	u, id := member(t, a, "lang")
	if got := languageOf(t, u); got != "" {
		t.Errorf("language of a new account = %q, want none", got)
	}
	for _, l := range []string{"de", "pl", "cs", "sk", "hu", "fr", "it", "es", "en"} {
		u.do(http.MethodPatch, "/me", map[string]any{"language": l}).want(t, "language "+l, http.StatusOK)
		if got := languageOf(t, u); got != l {
			t.Errorf("language = %q, want %q", got, l)
		}
	}
	for _, l := range []string{"xx", "", "DE", "de-DE", "../de"} {
		u.do(http.MethodPatch, "/me", map[string]any{"language": l}).want(t, "language "+l, http.StatusUnprocessableEntity)
	}
	if got := languageOf(t, u); got != "en" {
		t.Errorf("language after refused values = %q, want en", got)
	}
	// Only for oneself: nobody sets it for somebody else.
	a.do(http.MethodPatch, "/users/"+id, map[string]any{"language": "de"}, "If-Match", userVersion(t, a, id))
	if got := languageOf(t, u); got != "en" {
		t.Errorf("language after a change by the RCON admin = %q, want en", got)
	}
}

// NFR-007: an invitation redeemed in a language creates the account with it.
func TestNFR007RedeemLanguage(t *testing.T) {
	a := admin(t)
	redeem := func(lang string) (response, string, *client) {
		var inv struct {
			Token string `json:"token"`
		}
		a.do(http.MethodPost, "/invites", map[string]any{"role": "member"}).want(t, "invite", http.StatusCreated).decode(t, &inv)
		c, name := newClient(t), uniq("rl")
		return c.do(http.MethodPost, "/invites/redeem", map[string]string{"token": inv.Token, "pseudonym": name,
			"password": memberPassword, "language": lang}), name, c
	}
	r, name, c := redeem("hu")
	r.want(t, "redeem in hu", http.StatusCreated)
	c.login(name, memberPassword)
	if got := languageOf(t, c); got != "hu" {
		t.Errorf("language = %q, want hu", got)
	}
	r, _, _ = redeem("xx")
	r.want(t, "redeem in an unknown language", http.StatusUnprocessableEntity)
}

var codeFormat = regexp.MustCompile(`^[a-z0-9_]+(\.[a-z0-9_]+)+$`)

// NFR-007: a refused request carries a code of its own beside the English
// text, and the answer does not depend on the language of the caller.
func TestNFR007ErrorCodes(t *testing.T) {
	a := admin(t)
	name := uniq("dup")
	body := map[string]any{"name": name, "profile_ids": []string{rconProfile(t, a)}, "host": "127.0.0.1", "port": 27015, "password": "acct-rcon-15"}
	a.do(http.MethodPost, "/servers", body).want(t, "add server", http.StatusCreated)
	p := a.do(http.MethodPost, "/servers", body).want(t, "same name again", http.StatusUnprocessableEntity).object(t)
	if p.str(t, "code") != "server.name_taken" || p.str(t, "reason") != "invalid" || p.str(t, "detail") != "a server with this name exists" {
		t.Errorf("code %q, reason %q, detail %q", p.str(t, "code"), p.str(t, "reason"), p.str(t, "detail"))
	}

	u, _ := member(t, a, "codes")
	seen := map[string]string{}
	for _, l := range []string{"en", "de"} {
		u.do(http.MethodPatch, "/me", map[string]any{"language": l}).want(t, "language", http.StatusOK)
		o := u.do(http.MethodPatch, "/me", map[string]any{"first_name": strings.Repeat("a", 65)}, "Accept-Language", l).
			want(t, "name too long", http.StatusUnprocessableEntity).object(t)
		if !codeFormat.MatchString(o.str(t, "code")) {
			t.Errorf("code = %q, want area.reason", o.str(t, "code"))
		}
		if !strings.Contains(string(o["params"]), "64") {
			t.Errorf("params = %s, want the limit 64", o["params"])
		}
		delete(o, "request_id")
		b, err := json.Marshal(o)
		if err != nil {
			t.Fatal(err)
		}
		seen[l] = string(b)
	}
	if seen["en"] != seen["de"] {
		t.Errorf("answers differ by language:\n%s\n%s", seen["en"], seen["de"])
	}
}
