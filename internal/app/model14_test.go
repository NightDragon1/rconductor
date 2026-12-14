// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

// Acceptance criteria of 1.4 that need what the black-box run in
// acceptance/ cannot give: a game server, a test clock, received mails
// (acceptance.md section 12). The panel runs with the rights model 1.4.

import (
	"context"
	"encoding/json"
	"maps"
	"net"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

// testClock is the clock of the panel in these tests.
type testClock struct {
	mu  sync.Mutex
	now time.Time
}

func (c *testClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *testClock) set(t time.Time) {
	c.mu.Lock()
	c.now = t
	c.mu.Unlock()
}

// sentMail is one mail the panel sent.
type sentMail struct{ To, Subject, Body string }

type mailbox struct {
	mu   sync.Mutex
	sent []sentMail
}

func (m *mailbox) add(to, subject, body string) {
	m.mu.Lock()
	m.sent = append(m.sent, sentMail{to, subject, body})
	m.mu.Unlock()
}

func (m *mailbox) to(addr string) []sentMail {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []sentMail
	for _, s := range m.sent {
		if s.To == addr {
			out = append(out, s)
		}
	}
	return out
}

type model14 struct {
	t     *testing.T
	base  string
	admin *client
	clock *testClock
	mails *mailbox
	hooks *TestHooks
}

const model14Password = "Model-14-Password!"

var t0 = time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)

func newModel14(t *testing.T) *model14 {
	t.Helper()
	root := t.TempDir()
	cfg := testConfig(t, root)
	m := &model14{t: t, clock: &testClock{now: t0}, mails: &mailbox{}, hooks: &TestHooks{}}
	var out, console syncBuffer
	ctx, cancel := context.WithCancel(context.Background())
	ready := make(chan string, 1)
	errc := make(chan error, 1)
	go func() {
		errc <- RunPanel(ctx, cfg, &out, PanelOptions{
			Ready: func(a net.Addr) { ready <- a.String() }, Console: &console, HashParams: &fastHash,
			Now: m.clock.Now, MailSink: m.mails.add, Hooks: m.hooks,
		})
	}()
	select {
	case a := <-ready:
		m.base = "http://" + a
	case err := <-errc:
		cancel()
		t.Fatalf("panel did not start: %v\n%s", err, out.String())
	case <-time.After(10 * time.Second):
		cancel()
		t.Fatalf("panel not ready in time:\n%s", out.String())
	}
	t.Cleanup(func() {
		cancel()
		if err := <-errc; err != nil {
			t.Logf("panel: %v", err)
		}
	})
	pw := regexp.MustCompile(`password: (\S+)`).FindStringSubmatch(console.String())[1]
	m.admin = login(t, m.base, "admin", pw)
	m.admin.must(http.MethodPost, "/me/password", map[string]string{"current_password": pw, "new_password": model14Password}, nil, http.StatusNoContent)
	m.admin.must(http.MethodPatch, "/settings", map[string]any{"supporters.enabled": true}, nil, http.StatusOK)
	return m
}

var memberSeq int

// member creates an account without a role (D-144) and logs it in.
func (m *model14) member(prefix string) (*client, string) {
	m.t.Helper()
	memberSeq++
	name := prefix + strconv.Itoa(memberSeq)
	var inv struct{ Token string }
	m.admin.must(http.MethodPost, "/invites", map[string]any{"role": "member"}, &inv, http.StatusCreated)
	var u struct{ ID string }
	anon := &client{t: m.t, base: m.base}
	anon.must(http.MethodPost, "/invites/redeem", map[string]string{"token": inv.Token, "pseudonym": name, "password": model14Password}, &u, http.StatusCreated)
	return login(m.t, m.base, name, model14Password), u.ID
}

func (m *model14) server(name, host string, port int) string {
	m.t.Helper()
	var profiles struct {
		Items []struct{ ID, Protocol string }
	}
	m.admin.must(http.MethodGet, "/profiles", nil, &profiles, http.StatusOK)
	pid := ""
	for _, p := range profiles.Items {
		if p.Protocol == "source-rcon" {
			pid = p.ID
		}
	}
	var s struct{ ID string }
	m.admin.must(http.MethodPost, "/servers", map[string]any{"name": name, "profile_ids": []string{pid}, "host": host, "port": port, "password": "rconpw"}, &s, http.StatusCreated)
	return s.ID
}

// admins sets the admin set of the servers through preview and apply with
// the default decisions.
func (m *model14) admins(serverIDs []string, adminIDs ...string) {
	m.t.Helper()
	change := map[string][]string{}
	for _, id := range serverIDs {
		change[id] = adminIDs
	}
	applyAdmins(m.t, m.admin, change)
}

// zone adds a zone in the area of the servers and moves them into it.
func (m *model14) zone(c *client, name string, serverIDs ...string) string {
	m.t.Helper()
	return addZone(m.t, c, name, serverIDs...)
}

func (m *model14) areaOfZone(c *client, zoneID string) string {
	m.t.Helper()
	return zoneArea(m.t, c, zoneID)
}

// applyAdmins sets the admin set of each server (server ID to admin IDs)
// through preview and apply of the RCON admin, with the default of every
// decision the preview asks for (M-4).
func applyAdmins(t *testing.T, admin *client, change map[string][]string) {
	t.Helper()
	var servers []map[string]any
	for _, id := range slices.Sorted(maps.Keys(change)) {
		servers = append(servers, map[string]any{"server_id": id, "admin_ids": change[id]})
	}
	var p struct {
		BaseVersion string `json:"base_version"`
		Decisions   []struct {
			ZoneID  string `json:"zone_id"`
			Default string `json:"default"`
		} `json:"decisions"`
	}
	admin.must(http.MethodPost, "/server-admins/preview", map[string]any{"servers": servers}, &p, http.StatusOK)
	dec := []map[string]string{}
	for _, d := range p.Decisions {
		dec = append(dec, map[string]string{"zone_id": d.ZoneID, "choice": d.Default})
	}
	admin.mustWith(http.MethodPost, "/server-admins/apply", `"`+p.BaseVersion+`"`,
		map[string]any{"servers": servers, "decisions": dec}, nil, http.StatusOK)
}

// addZone adds a zone through c in the area of the servers and moves them
// into it.
func addZone(t *testing.T, c *client, name string, serverIDs ...string) string {
	t.Helper()
	var l struct {
		Items []struct {
			ID        string   `json:"id"`
			AreaKey   string   `json:"area_key"`
			ServerIDs []string `json:"server_ids"`
		}
	}
	c.must(http.MethodGet, "/zones", nil, &l, http.StatusOK)
	area := ""
	for _, z := range l.Items {
		if slices.Contains(z.ServerIDs, serverIDs[0]) {
			area = z.AreaKey
		}
	}
	var z struct{ ID string }
	c.must(http.MethodPost, "/zones", map[string]any{"area_key": area, "name": name}, &z, http.StatusCreated)
	c.must(http.MethodPost, "/zones/"+z.ID+"/servers", map[string]any{"server_ids": serverIDs}, nil, http.StatusOK)
	return z.ID
}

// zoneArea returns the area key of a zone c sees.
func zoneArea(t *testing.T, c *client, zoneID string) string {
	t.Helper()
	var z struct {
		AreaKey string `json:"area_key"`
	}
	c.must(http.MethodGet, "/zones/"+zoneID, nil, &z, http.StatusOK)
	return z.AreaKey
}

// mustWith sends a request with an explicit If-Match.
func (c *client) mustWith(method, path, ifMatch string, body, out any, want int) {
	c.t.Helper()
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+"/api/v1"+path, strings.NewReader(string(b)))
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.base)
	req.Header.Set("X-RCD-Request", "1")
	req.Header.Set("If-Match", ifMatch)
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != want {
		c.t.Fatalf("%s %s = %d, want %d", method, path, resp.StatusCode, want)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			c.t.Fatal(err)
		}
	}
}

// socket opens a WebSocket with the session of c.
func (m *model14) socket(c *client) *websocket.Conn {
	m.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	ws, resp, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(m.base, "http")+"/api/v1/ws", &websocket.DialOptions{
		HTTPHeader: http.Header{"Origin": {m.base}, "Cookie": {c.cookie.String()}},
	})
	if resp != nil && resp.Body != nil {
		_ = resp.Body.Close()
	}
	if err != nil {
		m.t.Fatal(err)
	}
	m.t.Cleanup(func() { _ = ws.CloseNow() })
	return ws
}

// subscribeWS sends a subscription and returns the type of the answer to it.
func subscribeWS(t *testing.T, ws *websocket.Conn, topic string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	b, _ := json.Marshal(map[string]string{"type": "subscribe", "topic": topic})
	if err := ws.Write(ctx, websocket.MessageText, b); err != nil {
		t.Fatal(err)
	}
	for {
		_, data, err := ws.Read(ctx)
		if err != nil {
			t.Fatalf("subscribe %s: %v", topic, err)
		}
		var msg struct{ Type, Topic string }
		_ = json.Unmarshal(data, &msg)
		if msg.Topic == topic && (msg.Type == "subscribed" || msg.Type == "error") {
			return msg.Type
		}
	}
}

// TestROLE011CommandOnlyInTheZone: a moderator with an assignment in zone
// PvP runs a command of his list on a PvP server; on a server outside →
// 404. After the assignment is removed, REST and the open WebSocket refuse
// every action, without a new login (D-129).
func TestROLE011CommandOnlyInTheZone(t *testing.T) {
	m := newModel14(t)
	game, err := rcontest.Start("rconpw", rcontest.Minecraft, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(game.Close)
	host, port, _ := net.SplitHostPort(game.Addr)
	p, _ := strconv.Atoi(port)
	pvp := m.server("pvp-1", host, p)
	outside := m.server("other-1", host, p)
	sa, saID := m.member("sa")
	m.admins([]string{pvp, outside}, saID)
	zone := m.zone(sa, "PvP", pvp)
	var l struct{ ID string }
	sa.must(http.MethodPost, "/command-lists", map[string]any{"name": "mods", "area_key": m.areaOfZone(sa, zone),
		"entries": []map[string]any{{"path": "list", "passable": true}}}, &l, http.StatusCreated)
	mod, modID := m.member("mod")
	var as struct{ ID string }
	sa.must(http.MethodPost, "/assignments", map[string]any{"user_id": modID, "zone_id": zone, "role": "moderator", "command_list_id": l.ID}, &as, http.StatusCreated)

	mod.must(http.MethodPost, "/servers/"+pvp+"/commands", map[string]string{"command": "list"}, nil, http.StatusOK)
	mod.must(http.MethodPost, "/servers/"+outside+"/commands", map[string]string{"command": "list"}, nil, http.StatusNotFound)
	ws := m.socket(mod)
	if got := subscribeWS(t, ws, "server."+pvp+".console"); got != "subscribed" {
		t.Fatalf("subscribe in the zone: %s", got)
	}

	sa.must(http.MethodDelete, "/assignments/"+as.ID, nil, nil, http.StatusNoContent)
	mod.must(http.MethodPost, "/servers/"+pvp+"/commands", map[string]string{"command": "list"}, nil, http.StatusNotFound)
	if got := subscribeWS(t, ws, "server."+pvp+".status"); got != "error" {
		t.Fatalf("subscribe over the open socket after removal: %s, want error", got)
	}
	mod.must(http.MethodGet, "/auth/session", nil, nil, http.StatusOK)
}

type meDeletion struct {
	DeletionAt *time.Time `json:"deletion_at"`
}

func (m *model14) deletionAt(c *client) *time.Time {
	m.t.Helper()
	var me meDeletion
	c.must(http.MethodGet, "/me", nil, &me, http.StatusOK)
	return me.DeletionAt
}

func (m *model14) runAccounts(at time.Time) {
	m.t.Helper()
	m.clock.set(at)
	if err := m.hooks.RunAccounts(context.Background()); err != nil {
		m.t.Fatal(err)
	}
}

func (m *model14) setEmail(id, addr string) {
	m.t.Helper()
	m.admin.must(http.MethodPatch, "/users/"+id, map[string]any{"email": addr}, nil, http.StatusOK)
}

func (m *model14) smtpOn() {
	m.t.Helper()
	m.admin.must(http.MethodPut, "/settings/smtp", map[string]any{"host": "127.0.0.1", "port": 25, "encryption": "none",
		"from": "panel@example.org"}, nil, http.StatusOK)
}

// TestROLE017Countdown: with the test clock, banner date, mails 14, 7
// and 2 days before, deletion; an assignment resets. Abuse: an account
// without assignment has no rights; an open invitation does not reset.
func TestROLE017Countdown(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	day := 24 * time.Hour
	u, uid := m.member("lonely")
	m.setEmail(uid, "lonely@example.org")
	v, vid := m.member("rescued")
	w, wid := m.member("invited")
	_ = wid

	due := m.deletionAt(u)
	if due == nil || !due.Equal(t0.Add(90*day)) {
		t.Fatalf("deletion_at = %v, want %v", due, t0.Add(90*day))
	}

	// An open (claimed) invitation does not reset the countdown.
	srv := m.server("s-1", "127.0.0.1", 27015)
	sa, saID := m.member("sa")
	m.admins([]string{srv}, saID)
	zone := m.zone(sa, "Z", srv)
	var l struct{ ID string }
	sa.must(http.MethodPost, "/command-lists", map[string]any{"name": "l", "area_key": m.areaOfZone(sa, zone),
		"entries": []map[string]any{{"path": "list", "passable": true}}}, &l, http.StatusCreated)
	var inv struct{ Token string }
	sa.must(http.MethodPost, "/invites", map[string]any{"role": "moderator", "zone_ids": []string{zone}, "command_list_id": l.ID}, &inv, http.StatusCreated)
	w.must(http.MethodPost, "/invites/claim", map[string]string{"token": inv.Token}, nil, http.StatusOK)
	if d := m.deletionAt(w); d == nil {
		t.Fatal("an open invitation reset the countdown")
	}

	// An assignment resets it.
	m.clock.set(t0.Add(10 * day))
	sa.must(http.MethodPost, "/assignments", map[string]any{"user_id": vid, "zone_id": zone, "role": "moderator", "command_list_id": l.ID}, nil, http.StatusCreated)
	if d := m.deletionAt(v); d != nil {
		t.Fatalf("deletion_at = %v after an assignment, want none", d)
	}

	for _, c := range []struct {
		at    time.Duration
		mails int
	}{{75 * day, 0}, {76 * day, 1}, {76*day + time.Hour, 1}, {83 * day, 2}, {88 * day, 3}, {89 * day, 3}} {
		m.runAccounts(t0.Add(c.at))
		if got := len(m.mails.to("lonely@example.org")); got != c.mails {
			t.Fatalf("after %v: %d mails, want %d", c.at, got, c.mails)
		}
	}
	m.runAccounts(t0.Add(90*day + time.Hour))
	m.admin.must(http.MethodGet, "/users/"+uid, nil, nil, http.StatusNotFound)
	if s := u.call(http.MethodGet, "/auth/session", nil, nil); s != http.StatusUnauthorized {
		t.Fatalf("session of the deleted account: %d", s)
	}
	v.must(http.MethodGet, "/auth/session", nil, nil, http.StatusOK)
}

// TestROLE017MailsBeforeTheStartFall: with a retention of 8 days the mails
// 14 and 7 days before would fall before the countdown starts (D-139):
// only the mail 2 days before is sent.
func TestROLE017MailsBeforeTheStartFall(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	m.admin.must(http.MethodPatch, "/settings", map[string]any{"accounts.unassigned_retention": "192h"}, nil, http.StatusOK)
	_, uid := m.member("short")
	m.setEmail(uid, "short@example.org")
	for h := 0; h <= 7*24; h += 6 {
		m.runAccounts(t0.Add(time.Duration(h) * time.Hour))
	}
	if got := len(m.mails.to("short@example.org")); got != 1 {
		t.Fatalf("%d mails, want only the one 2 days before", got)
	}
}

var confirmLink = regexp.MustCompile(`#([A-Za-z0-9_-]{20,})`)

// TestAUTH012EmailConfirmation: with SMTP the new address is active only
// after the link; an expired or foreign link changes nothing (D-134).
func TestAUTH012EmailConfirmation(t *testing.T) {
	t.Skip("FB-3: the confirmation moves to the public endpoints (D-211); rebuilt with them")
	m := newModel14(t)
	m.smtpOn()
	u, uid := m.member("mailer")
	m.setEmail(uid, "old@example.org")
	other, _ := m.member("other")

	change := func(addr string) string {
		t.Helper()
		u.must(http.MethodPut, "/me/email", map[string]string{"email": addr, "password": model14Password}, nil, http.StatusAccepted)
		got := m.mails.to(addr)
		if len(got) == 0 {
			t.Fatalf("no confirmation mail to %s", addr)
		}
		tok := confirmLink.FindStringSubmatch(got[len(got)-1].Body)
		if tok == nil {
			t.Fatalf("no link with a token in %q", got[len(got)-1].Body)
		}
		return tok[1]
	}
	email := func() string {
		var me struct{ Email string }
		u.must(http.MethodGet, "/me/second-factor", nil, &me, http.StatusOK)
		return me.Email
	}

	tok := change("new@example.org")
	if email() != "old@example.org" {
		t.Fatal("new address active before the confirmation")
	}
	if s := other.call(http.MethodPost, "/me/email/confirm", map[string]string{"token": tok}, nil); s < 400 {
		t.Fatalf("confirm with a foreign session: %d", s)
	}
	if email() != "old@example.org" {
		t.Fatal("a foreign session confirmed the address")
	}
	u.must(http.MethodPost, "/me/email/confirm", map[string]string{"token": tok}, nil, http.StatusOK)
	if email() != "new@example.org" {
		t.Fatalf("address = %s after the confirmation", email())
	}

	tok = change("late@example.org")
	m.clock.set(t0.Add(30 * 24 * time.Hour))
	if s := u.call(http.MethodPost, "/me/email/confirm", map[string]string{"token": tok}, nil); s < 400 {
		t.Fatalf("confirm an expired link: %d", s)
	}
	if email() != "new@example.org" {
		t.Fatal("an expired link changed the address")
	}
}
