// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd15 && rcd16

package acceptance

// Acceptance tests of 1.6. The tag rcd16 keeps them out of the runs until
// the features are there; scripts/acceptance-run.sh then sets it. The game
// servers are fakes in this process (v16_fakes_test.go); the panel reaches
// them over an address of this host.

import (
	"encoding/json"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

type gameProfile struct {
	ID          string `json:"id"`
	Slug        string `json:"slug"`
	Protocol    string `json:"protocol"`
	Unencrypted *bool  `json:"unencrypted"`
}

func gameProfiles(t *testing.T) map[string]gameProfile {
	t.Helper()
	var l struct {
		Items []gameProfile `json:"items"`
	}
	admin(t).do(http.MethodGet, "/profiles", nil).want(t, "GET /profiles", http.StatusOK).decode(t, &l)
	out := map[string]gameProfile{}
	for _, p := range l.Items {
		out[p.Slug] = p
	}
	return out
}

func profileID(t *testing.T, slug string) string {
	t.Helper()
	p, ok := gameProfiles(t)[slug]
	if !ok {
		t.Fatalf("no game profile %q", slug)
	}
	return p.ID
}

func addServer(t *testing.T, slug, host string, port int, password string) string {
	t.Helper()
	var s idOnly
	admin(t).do(http.MethodPost, "/servers", map[string]any{"name": uniq(slug), "profile_ids": []string{profileID(t, slug)},
		"host": host, "port": port, "password": password}).want(t, "add server "+slug, http.StatusCreated).decode(t, &s)
	return s.ID
}

// eventually waits until ok, at most 30 s.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); time.Now().Before(end); time.Sleep(200 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s: not within 30 s", what)
}

func waitStatus(t *testing.T, server, status string) {
	t.Helper()
	eventually(t, "status "+status, func() bool {
		return admin(t).do(http.MethodGet, "/servers/"+server, nil).want(t, "GET server", http.StatusOK).object(t).str(t, "status") == status
	})
}

func testConnection(t *testing.T, slug, host string, port int, password string) response {
	t.Helper()
	return admin(t).do(http.MethodPost, "/servers/test-connection", map[string]any{"profile_ids": []string{profileID(t, slug)},
		"host": host, "port": port, "password": password}).want(t, "test connection "+slug, http.StatusOK)
}

type backupEntry struct {
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
	Size      int64     `json:"size"`
	Kind      string    `json:"kind"`
}

func backups(t *testing.T, r response) []backupEntry {
	t.Helper()
	var raw json.RawMessage
	r.want(t, "GET /backups", http.StatusOK).decode(t, &raw)
	var l struct {
		Items []backupEntry `json:"items"`
	}
	if err := json.Unmarshal(raw, &l); err != nil {
		t.Fatalf("list of backups %s: %v", trim(raw), err)
	}
	return l.Items
}

// NFR-022: only the RCON admin gets at the backups, on every endpoint, also
// at one that exists; the refused calls change nothing.
func TestNFR022OnlyRCONAdmin(t *testing.T) {
	a := admin(t)
	var b backupEntry
	a.do(http.MethodPost, "/backups", nil).want(t, "back up now", http.StatusCreated).decode(t, &b)
	path := "/backups/" + b.Name
	t.Cleanup(func() { admin(t).do(http.MethodDelete, path, nil) })

	ar := newArea(t, a, 1)
	sup, supID := member(t, a, "sup")
	passable := list(t, ar.admin, ar.zone.AreaKey, entry{"say", true})
	mustAssign(t, ar.admin, map[string]any{"user_id": supID, "zone_id": ar.zone.ID, "role": "supporter", "command_list_id": passable})
	plain, _ := member(t, a, "plain")
	before := len(backups(t, a.do(http.MethodGet, "/backups", nil)))
	for what, c := range map[string]*client{"server admin": ar.admin, "moderator": ar.mod, "supporter": sup, "member": plain} {
		for _, p := range []string{path, "/backups/unknown.db"} {
			c.do(http.MethodGet, p+"/file", nil).want(t, what+" downloads", http.StatusForbidden)
			c.do(http.MethodDelete, p, nil).want(t, what+" deletes", http.StatusForbidden)
		}
		r := c.do(http.MethodGet, "/backups", nil).want(t, what+" lists", http.StatusForbidden)
		if strings.Contains(string(r.body), b.Name) {
			t.Errorf("%s: the refusal names a backup", what)
		}
		c.do(http.MethodPost, "/backups", nil).want(t, what+" backs up", http.StatusForbidden)
	}
	newClient(t).do(http.MethodGet, "/backups", nil).want(t, "without a session", http.StatusUnauthorized)
	if after := len(backups(t, a.do(http.MethodGet, "/backups", nil))); after != before {
		t.Errorf("backups after the refused calls = %d, want %d", after, before)
	}
}

// NFR-022: the RCON admin backs up, sees it, downloads a database and
// deletes it; each action is in the audit log. A name is only ever one of
// the list, never a path.
func TestNFR022Backup(t *testing.T) {
	a := admin(t)
	start := time.Now().Add(-time.Minute)
	var b backupEntry
	a.do(http.MethodPost, "/backups", nil).want(t, "back up now", http.StatusCreated).decode(t, &b)
	if b.Kind != "manual" || b.Size <= 0 || b.Name == "" || b.CreatedAt.Before(start) {
		t.Errorf("new backup = %+v, want kind manual with name, size and time", b)
	}
	items := backups(t, a.do(http.MethodGet, "/backups", nil))
	if !slices.ContainsFunc(items, func(e backupEntry) bool { return e.Name == b.Name && e.Size == b.Size && e.Kind == b.Kind }) {
		t.Errorf("the new backup %s is not in the list %+v", b.Name, items)
	}
	if !slices.IsSortedFunc(items, func(x, y backupEntry) int { return y.CreatedAt.Compare(x.CreatedAt) }) {
		t.Errorf("the list is not newest first: %+v", items)
	}
	f := a.do(http.MethodGet, "/backups/"+b.Name+"/file", nil).want(t, "download", http.StatusOK)
	if !strings.HasPrefix(string(f.body), "SQLite format 3\x00") || int64(len(f.body)) != b.Size {
		t.Errorf("download: %d bytes, want the database of %d bytes", len(f.body), b.Size)
	}
	if d := f.header.Get("Content-Disposition"); !strings.HasPrefix(d, "attachment") {
		t.Errorf("Content-Disposition = %q, want attachment", d)
	}

	for _, name := range []string{"unknown.db", "../secrets/master.key", "../data/rconductor.db", "/etc/passwd", "..", "./" + b.Name, b.Name + "/../" + b.Name} {
		p := "/backups/" + url.PathEscape(name)
		if r := a.do(http.MethodGet, p+"/file", nil); r.status < 400 || r.status > 499 {
			t.Errorf("download of %q: status %d, want a refusal", name, r.status)
		}
		if r := a.do(http.MethodDelete, p, nil); r.status < 400 || r.status > 499 {
			t.Errorf("delete of %q: status %d, want a refusal", name, r.status)
		}
	}
	a.do(http.MethodGet, "/backups/"+b.Name+"/file", nil).want(t, "download after the refused names", http.StatusOK)

	a.do(http.MethodDelete, "/backups/"+b.Name, nil).want(t, "delete", http.StatusNoContent)
	a.do(http.MethodGet, "/backups/"+b.Name+"/file", nil).want(t, "download a deleted one", http.StatusNotFound)
	a.do(http.MethodDelete, "/backups/"+b.Name, nil).want(t, "delete it again", http.StatusNotFound)

	var page struct {
		Items []json.RawMessage `json:"items"`
	}
	a.do(http.MethodGet, "/audit?kind=admin&limit=200", nil).want(t, "GET /audit", http.StatusOK).decode(t, &page)
	for _, action := range []string{"backup.create", "backup.download", "backup.delete"} {
		if !slices.ContainsFunc(page.Items, func(e json.RawMessage) bool {
			return strings.Contains(string(e), `"`+action+`"`) && strings.Contains(string(e), b.Name)
		}) {
			t.Errorf("no audit entry %s for %s", action, b.Name)
		}
	}
}

// PROT-004: messages of the game server reach the RCON admin and the server
// admin of the server live, as text. Moderator, supporter and a server
// admin of other servers never get the topic.
func TestPROT004FeedRights(t *testing.T) {
	a := admin(t)
	game := newRustFake(t, "acct-rust-16")
	server := addServer(t, "rust", game.host, game.port, "acct-rust-16")
	waitStatus(t, server, "connected")

	sa, saID := member(t, a, "sa")
	setAdmins(t, a, each([]string{server}, saID))
	z := newZone(t, sa, uniq("zone"), server)
	other := newArea(t, a, 1)
	passable := list(t, sa, z.AreaKey, entry{"status", true})
	mod, modID := member(t, a, "mod")
	mustAssign(t, sa, map[string]any{"user_id": modID, "zone_id": z.ID, "role": "moderator", "command_list_id": passable})
	supportersOn(t, a)
	sup, supID := member(t, a, "sup")
	mustAssign(t, sa, map[string]any{"user_id": supID, "zone_id": z.ID, "role": "supporter", "command_list_id": passable})

	feed := "server." + server + ".feed"
	allowed := map[string]*socket{"RCON admin": dialPanel(t, a), "server admin": dialPanel(t, sa)}
	for what, s := range allowed {
		s.send(t, map[string]string{"type": "subscribe", "topic": feed})
		if m := s.next(t, feed); m.Type != "subscribed" {
			t.Fatalf("%s: answer to the subscription = %+v, want subscribed", what, m)
		}
	}
	refused := map[string]*socket{"moderator": dialPanel(t, mod), "supporter": dialPanel(t, sup), "other server admin": dialPanel(t, other.admin)}
	for what, s := range refused {
		s.send(t, map[string]string{"type": "subscribe", "topic": feed})
		if m := s.next(t, feed); m.Type != "error" || (m.Reason != "forbidden" && m.Reason != "not_found") {
			t.Fatalf("%s: answer to the subscription = %+v, want an error", what, m)
		}
	}

	line := "<b>acct</b> " + uniq("feed")
	game.message(line)
	for what, s := range allowed {
		found := false
		for !found {
			m := s.next(t, feed)
			var d struct {
				Lines []struct {
					Text string `json:"text"`
				} `json:"lines"`
			}
			if err := json.Unmarshal(m.Data, &d); err != nil {
				t.Fatalf("%s: event %s: %v", what, m.Data, err)
			}
			for _, l := range d.Lines {
				found = found || l.Text == line
			}
		}
	}
	// The message is out; a round trip on each refused socket shows that
	// nothing of it came before the answer.
	for what, s := range refused {
		s.send(t, map[string]string{"type": "subscribe", "topic": "acct.unknown"})
		for {
			m, raw := s.read(t)
			if strings.Contains(raw, line) || strings.Contains(raw, feed) {
				t.Errorf("%s got the message of the server: %s", what, raw)
			}
			if m.Topic == "acct.unknown" {
				break
			}
		}
	}
	// Not stored: a new subscription starts empty, no history has it.
	late := dialPanel(t, a)
	late.send(t, map[string]string{"type": "subscribe", "topic": feed})
	late.next(t, feed)
	late.send(t, map[string]string{"type": "subscribe", "topic": "acct.unknown"})
	for {
		m, raw := late.read(t)
		if strings.Contains(raw, line) {
			t.Errorf("a new subscription got the old message: %s", raw)
		}
		if m.Topic == "acct.unknown" {
			break
		}
	}
	for _, c := range []*client{a, sa, mod, sup} {
		if r := c.do(http.MethodGet, "/servers/"+server+"/history", nil); strings.Contains(string(r.body), line) {
			t.Error("the history has the message of the server")
		}
	}
}

// PROT-004, T-027: the password of a WebRCON server is part of the address
// and never shows, in no answer, system log, audit log or diagnostic export:
// wrong password, redirect, unreachable server and save.
func TestPROT004PasswordNowhere(t *testing.T) {
	a := admin(t)
	from := url.QueryEscape(time.Now().UTC().Format(time.RFC3339))
	marker := "Mk" + strings.TrimPrefix(uniq("m"), "m-")
	password := marker + "/a?b#c%d e"
	var seen []string
	look := func(what string, b []byte) {
		t.Helper()
		if strings.Contains(string(b), marker) {
			t.Errorf("%s contains the password: %s", what, trim(b))
		}
		seen = append(seen, what)
	}

	game := newRustFake(t, "another password")
	for _, c := range []struct {
		what   string
		mode   string
		result string
	}{{"wrong password", "refuse", "auth_failed"}, {"redirect", "redirect", ""}} {
		game.setMode(c.mode)
		n := game.attempts(password)
		r := testConnection(t, "rust", game.host, game.port, password)
		look("test, "+c.what, r.body)
		if got := r.object(t).str(t, "result"); got == "ok" || (c.result != "" && got != c.result) {
			t.Errorf("%s: result = %q, want %q", c.what, got, c.result)
		}
		if game.attempts(password) != n+1 {
			t.Errorf("%s: the server saw %d attempts with the password, want 1", c.what, game.attempts(password)-n)
		}
	}
	if n := game.followed(); n != 0 {
		t.Errorf("the panel followed the redirect %d times", n)
	}
	r := testConnection(t, "rust", game.host, freePort(t), password)
	look("test, unreachable", r.body)
	if got := r.object(t).str(t, "result"); got != "unreachable" {
		t.Errorf("unreachable: result = %q", got)
	}

	game.setMode("refuse")
	n := game.attempts(password)
	server := addServer(t, "rust", game.host, game.port, password)
	waitStatus(t, server, "auth_failed")
	if game.attempts(password) <= n {
		t.Fatal("the saved server never tried the password")
	}
	look("server", a.do(http.MethodGet, "/servers/"+server, nil).want(t, "GET server", http.StatusOK).body)
	look("command", a.do(http.MethodPost, "/servers/"+server+"/commands", map[string]string{"command": "status"}).body)
	eventually(t, "the refused password in the system log", func() bool {
		r := a.do(http.MethodGet, "/system-log?limit=500&from="+from, nil).want(t, "GET /system-log", http.StatusOK)
		if !strings.Contains(string(r.body), "rcon.auth_failed") || !strings.Contains(string(r.body), server) {
			return false
		}
		look("system log", r.body)
		return true
	})
	look("audit log", a.do(http.MethodGet, "/audit?limit=200", nil).want(t, "GET /audit", http.StatusOK).body)
	if !strings.Contains(string(a.do(http.MethodGet, "/audit?limit=200", nil).body), "server.connection_test") {
		t.Error("the audit log does not have the connection tests")
	}
	for name, b := range unzip(t, a.do(http.MethodGet, "/diagnostics", nil).want(t, "GET /diagnostics", http.StatusOK).body) {
		look("diagnostic export, "+name, b)
	}
	if len(seen) < 8 {
		t.Errorf("looked only at %v", seen)
	}
}

// PROT-006: the REST API of Palworld takes only the commands it offers;
// anything else is refused with a readable text and nothing is sent. The
// value of a password field never comes back.
func TestPROT006Palworld(t *testing.T) {
	a := admin(t)
	game := newPalworldFake(t, "acct-pal-16")
	if got := testConnection(t, "palworld-rest", game.host, game.port, "wrong").object(t).str(t, "result"); got != "auth_failed" {
		t.Errorf("wrong password: result = %q, want auth_failed", got)
	}
	if got := testConnection(t, "palworld-rest", game.host, game.port, "acct-pal-16").object(t).str(t, "result"); got != "ok" {
		t.Errorf("right password: result = %q, want ok", got)
	}
	server := addServer(t, "palworld-rest", game.host, game.port, "acct-pal-16")
	waitStatus(t, server, "connected")
	run := func(command string) object {
		t.Helper()
		return a.do(http.MethodPost, "/servers/"+server+"/commands", map[string]string{"command": command}).
			want(t, "command "+command, http.StatusOK).object(t)
	}

	if r := run("Info"); r.str(t, "result") != "ok" || !strings.Contains(r.str(t, "response"), "Acct Pal Server") {
		t.Errorf("info = %s %q", r.str(t, "result"), r.str(t, "response"))
	}
	if r := run("announce Hello from here"); r.str(t, "result") != "ok" || game.lastBody("announce") != `{"message":"Hello from here"}` {
		t.Errorf("announce = %s, the game got %s", r.str(t, "result"), game.lastBody("announce"))
	}
	r := run("settings").str(t, "response")
	if !strings.Contains(r, "AdminPassword") || !strings.Contains(r, "ServerName") {
		t.Errorf("settings = %q, want the fields", r)
	}
	if strings.Contains(r, "hidden-admin-pw") || strings.Contains(r, "hidden-server-pw") {
		t.Errorf("settings show a password: %q", r)
	}

	before := game.unknown()
	posts := game.posts()
	for _, c := range []string{"giveitem steam_1 Wood 5", "AdminPassword acct", "../info", "announcement x", "help"} {
		r := run(c)
		if r.str(t, "result") != "error" || r.str(t, "reason") != "command_failed" ||
			!strings.Contains(r.str(t, "response"), "Not available over the REST API") || !strings.Contains(r.str(t, "response"), "announce") {
			t.Errorf("%s: result %q, reason %q, response %q", c, r.str(t, "result"), r.str(t, "reason"), r.str(t, "response"))
		}
	}
	if game.unknown() != before || game.posts() != posts {
		t.Errorf("a refused command reached the game: %d unknown paths, %d posts", game.unknown()-before, game.posts()-posts)
	}
}

// PROT-006, D-415: every profile tells whether its connection is encrypted;
// only the HTTPS API of Satisfactory is.
func TestPROT006Unencrypted(t *testing.T) {
	ps := gameProfiles(t)
	for _, slug := range []string{"satisfactory", "palworld-rest", "rust", "minecraft-java"} {
		if _, ok := ps[slug]; !ok {
			t.Errorf("no game profile %q", slug)
		}
	}
	for slug, p := range ps {
		if p.Unencrypted == nil {
			t.Errorf("%s: unencrypted is missing", slug)
			continue
		}
		if want := slug != "satisfactory"; *p.Unencrypted != want {
			t.Errorf("%s: unencrypted = %v, want %v", slug, *p.Unencrypted, want)
		}
	}
}
