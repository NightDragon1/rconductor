// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

// RC2 feedback on the own profile over HTTP: the public confirmation of a
// new address (FB-3, D-211, D-218), a second request (FB-8), resend,
// cancel and the mail text (FB-9, D-215, D-221), saving everything
// together with the password (FB-5, D-213, D-219) and the own username
// (FB-7, D-214, D-220).

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/auth"
)

// reply is the answer to a raw call: status, body as JSON, headers.
type reply struct {
	status int
	body   map[string]any
	header http.Header
}

func (r reply) reason() string { s, _ := r.body["reason"].(string); return s }

// raw sends a request with the session of c, or none, and decodes any
// JSON answer.
func raw(t *testing.T, c *client, method, path string, body any) reply {
	t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, c.base+"/api/v1"+path, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", c.base)
	req.Header.Set("X-RCD-Request", "1")
	if c.cookie != nil {
		req.AddCookie(c.cookie)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	out := reply{status: resp.StatusCode, header: resp.Header, body: map[string]any{}}
	_ = json.NewDecoder(resp.Body).Decode(&out.body)
	return out
}

// mailbox helpers: the token of the last link to addr.
func (m *model14) lastToken(addr string) string {
	m.t.Helper()
	got := m.mails.to(addr)
	if len(got) == 0 {
		m.t.Fatalf("no mail to %s", addr)
	}
	tok := confirmLink.FindStringSubmatch(got[len(got)-1].Body)
	if tok == nil {
		m.t.Fatalf("no link with a token in %q", got[len(got)-1].Body)
	}
	return tok[1]
}

// limits raises auth.recovery_per_hour, so that the public calls of one
// test from 127.0.0.1 stay within it.
func (m *model14) limits(n int) {
	m.t.Helper()
	m.admin.must(http.MethodPatch, "/settings", map[string]any{"auth.recovery_per_hour": n}, nil, http.StatusOK)
}

type meView struct {
	Pseudonym            string     `json:"pseudonym"`
	FirstName            string     `json:"first_name"`
	Email                string     `json:"email"`
	PendingEmail         string     `json:"pending_email"`
	PendingExpiresAt     *time.Time `json:"pending_expires_at"`
	PseudonymChangedAt   *time.Time `json:"pseudonym_changed_at"`
	PseudonymChangeAfter *time.Time `json:"pseudonym_change_after"`
	PseudonymInterval    int        `json:"pseudonym_change_interval"`
}

func me(t *testing.T, c *client) meView {
	t.Helper()
	var v meView
	c.must(http.MethodGet, "/me", nil, &v, http.StatusOK)
	return v
}

// TestFB3PublicConfirmation (D-211, D-218): the link works without a
// session, by POST only; opening the page and the lookup change nothing;
// once, until it expires; a newer link replaces it; unusable is 410, with
// expired_at only for a known, expired token.
func TestFB3PublicConfirmation(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	m.limits(100)
	u, uid := m.member("conf")
	m.setEmail(uid, "old@example.org")
	anon := &client{t: t, base: m.base}

	u.must(http.MethodPut, "/me/email", map[string]string{"email": "new@example.org", "password": model14Password}, nil, http.StatusAccepted)
	tok := m.lastToken("new@example.org")
	// Opening the page sends no token to the panel and confirms nothing.
	resp, err := http.Get(m.base + "/confirm-email")
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	r := raw(t, anon, http.MethodPost, "/email-confirmations/lookup", map[string]string{"token": tok})
	if r.status != http.StatusOK || r.body["email"] != "new@example.org" || !strings.HasPrefix(r.body["pseudonym"].(string), "conf") || r.body["expires_at"] == nil {
		t.Fatalf("lookup = %d %v", r.status, r.body)
	}
	if v := me(t, u); v.Email != "old@example.org" || v.PendingEmail != "new@example.org" || v.PendingExpiresAt == nil {
		t.Fatalf("after open and lookup: %+v", v)
	}
	r = raw(t, anon, http.MethodPost, "/email-confirmations/confirm", map[string]string{"token": tok})
	if r.status != http.StatusOK || r.body["email"] != "new@example.org" {
		t.Fatalf("confirm = %d %v", r.status, r.body)
	}
	if v := me(t, u); v.Email != "new@example.org" || v.PendingEmail != "" {
		t.Fatalf("after confirm: %+v", v)
	}
	// Used: gone, without a date.
	for _, path := range []string{"/email-confirmations/lookup", "/email-confirmations/confirm"} {
		if r := raw(t, anon, http.MethodPost, path, map[string]string{"token": tok}); r.status != http.StatusGone || r.body["expired_at"] != nil {
			t.Fatalf("%s used = %d %v", path, r.status, r.body)
		}
	}
	// Made up, empty, huge.
	for _, bad := range []string{"made-up-token-of-some-length", "", strings.Repeat("A", 1<<16)} {
		if r := raw(t, anon, http.MethodPost, "/email-confirmations/confirm", map[string]string{"token": bad}); r.status != http.StatusGone && r.status != http.StatusBadRequest && r.status != http.StatusRequestEntityTooLarge {
			t.Fatalf("bad token = %d", r.status)
		}
	}
	// Replaced by a newer link.
	u.must(http.MethodPut, "/me/email", map[string]string{"email": "a@example.org", "password": model14Password}, nil, http.StatusAccepted)
	first := m.lastToken("a@example.org")
	u.must(http.MethodPut, "/me/email", map[string]string{"email": "b@example.org", "password": model14Password}, nil, http.StatusAccepted)
	if r := raw(t, anon, http.MethodPost, "/email-confirmations/confirm", map[string]string{"token": first}); r.status != http.StatusGone {
		t.Fatalf("replaced = %d", r.status)
	}
	// Expired: gone with its date; the address stays.
	late := m.lastToken("b@example.org")
	m.clock.set(t0.Add(30 * 24 * time.Hour))
	r = raw(t, anon, http.MethodPost, "/email-confirmations/confirm", map[string]string{"token": late})
	if r.status != http.StatusGone || r.body["expired_at"] == nil {
		t.Fatalf("expired = %d %v", r.status, r.body)
	}
	if v := me(t, u); v.Email != "new@example.org" {
		t.Fatalf("an expired link changed the address: %+v", v)
	}
	var audit struct {
		Items []struct {
			Action string `json:"action"`
		}
	}
	m.admin.must(http.MethodGet, "/audit", nil, &audit, http.StatusOK)
	found := false
	for _, e := range audit.Items {
		found = found || e.Action == "profile.email.confirmed"
	}
	if !found {
		t.Fatal("no audit entry profile.email.confirmed")
	}
}

// TestFB3ConfirmationLimit (D-218, D-261): the failed public calls count
// per client up to auth.email_confirm_failures_per_hour; the next one is
// 429 with Retry-After.
func TestFB3ConfirmationLimit(t *testing.T) {
	m := newModel14(t)
	anon := &client{t: t, base: m.base}
	for range auth.DefaultEmailConfirmFailuresPerHour {
		if r := raw(t, anon, http.MethodPost, "/email-confirmations/lookup", map[string]string{"token": "made-up-token-of-some-length"}); r.status != http.StatusGone {
			t.Fatalf("lookup = %d", r.status)
		}
	}
	r := raw(t, anon, http.MethodPost, "/email-confirmations/confirm", map[string]string{"token": "made-up-token-of-some-length"})
	if r.status != http.StatusTooManyRequests || r.header.Get("Retry-After") == "" {
		t.Fatalf("over the limit = %d %v", r.status, r.header)
	}
}

// TestFB8SecondRequest: a second request for an address before the first
// link is used replaces the link and sends a new mail; no error.
func TestFB8SecondRequest(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	m.limits(100)
	u, _ := m.member("again")
	anon := &client{t: t, base: m.base}
	u.must(http.MethodPut, "/me/email", map[string]string{"email": "new@example.org", "password": model14Password}, nil, http.StatusAccepted)
	first := m.lastToken("new@example.org")
	r := raw(t, u, http.MethodPatch, "/me", map[string]string{"email": "new@example.org", "password": model14Password})
	if r.status != http.StatusOK || r.body["pending_email"] != "new@example.org" {
		t.Fatalf("second request = %d %v", r.status, r.body)
	}
	if n := len(m.mails.to("new@example.org")); n != 2 {
		t.Fatalf("mails = %d, want 2", n)
	}
	second := m.lastToken("new@example.org")
	if r := raw(t, anon, http.MethodPost, "/email-confirmations/confirm", map[string]string{"token": first}); r.status != http.StatusGone {
		t.Fatalf("first link = %d", r.status)
	}
	if r := raw(t, anon, http.MethodPost, "/email-confirmations/confirm", map[string]string{"token": second}); r.status != http.StatusOK {
		t.Fatalf("second link = %d", r.status)
	}
}

var validUntil = regexp.MustCompile(`The link is valid until \d{1,2} [A-Z][a-z]+ \d{4}, \d{2}:\d{2} \([^)]+\) and works once\. A newer request replaces it\.`)

// TestFB9ResendCancelAndText (D-215, D-221): the mail is plain text with
// the fixed subject and text; resend sends a new link and the old one
// stops working; cancel ends the pending change; resend counts per user.
func TestFB9ResendCancelAndText(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	m.limits(100)
	u, _ := m.member("resend")
	anon := &client{t: t, base: m.base}
	if r := raw(t, u, http.MethodPost, "/me/email/resend", nil); r.status != http.StatusNotFound {
		t.Fatalf("resend without a pending change = %d", r.status)
	}
	u.must(http.MethodPut, "/me/email", map[string]string{"email": "new@example.org", "password": model14Password}, nil, http.StatusAccepted)
	mail := m.mails.to("new@example.org")[0]
	name := me(t, u).Pseudonym
	if mail.Subject != "Confirm your email address for RCONductor" {
		t.Errorf("subject = %q", mail.Subject)
	}
	for _, want := range []string{name, "/confirm-email#",
		"If you did not ask for this, ignore this mail. Nothing changes without your confirmation."} {
		if !strings.Contains(mail.Body, want) {
			t.Errorf("body without %q:\n%s", want, mail.Body)
		}
	}
	if !validUntil.MatchString(mail.Body) {
		t.Errorf("body without the validity:\n%s", mail.Body)
	}
	if strings.Contains(mail.Body, "<") || strings.Contains(mail.Body, "?") {
		t.Errorf("markup or tracking in the body:\n%s", mail.Body)
	}
	old := m.lastToken("new@example.org")
	if r := raw(t, u, http.MethodPost, "/me/email/resend", nil); r.status != http.StatusAccepted {
		t.Fatalf("resend = %d %v", r.status, r.body)
	}
	if n := len(m.mails.to("new@example.org")); n != 2 {
		t.Fatalf("mails after resend = %d", n)
	}
	if r := raw(t, anon, http.MethodPost, "/email-confirmations/lookup", map[string]string{"token": old}); r.status != http.StatusGone {
		t.Fatalf("old link after resend = %d", r.status)
	}
	fresh := m.lastToken("new@example.org")
	u.must(http.MethodDelete, "/me/email/pending", nil, nil, http.StatusNoContent)
	if r := raw(t, anon, http.MethodPost, "/email-confirmations/lookup", map[string]string{"token": fresh}); r.status != http.StatusGone {
		t.Fatalf("link after cancel = %d", r.status)
	}
	if v := me(t, u); v.PendingEmail != "" || v.Email != "" {
		t.Fatalf("after cancel: %+v", v)
	}
	u.must(http.MethodDelete, "/me/email/pending", nil, nil, http.StatusNoContent)

	// The limit per user: auth.recovery_per_hour resends.
	m.limits(1)
	u.must(http.MethodPut, "/me/email", map[string]string{"email": "c@example.org", "password": model14Password}, nil, http.StatusAccepted)
	r := raw(t, u, http.MethodPost, "/me/email/resend", nil)
	if r.status != http.StatusTooManyRequests || r.header.Get("Retry-After") == "" {
		t.Fatalf("resend over the limit = %d", r.status)
	}
}

// TestFB5SaveTogether (D-213, D-219): PATCH /me takes the address with
// the password; a wrong password changes nothing and names its cause.
func TestFB5SaveTogether(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	u, _ := m.member("together")
	r := raw(t, u, http.MethodPatch, "/me", map[string]any{"first_name": "Kim", "email": "kim@example.org", "password": "wrong"})
	if r.status != http.StatusUnprocessableEntity || r.reason() != "password_wrong" {
		t.Fatalf("wrong password = %d %v", r.status, r.body)
	}
	if v := me(t, u); v.FirstName != "" || v.PendingEmail != "" {
		t.Fatalf("a refused save changed something: %+v", v)
	}
	if r := raw(t, u, http.MethodPatch, "/me", map[string]any{"email": "kim@example.org"}); r.status != http.StatusUnprocessableEntity || r.reason() != "password_wrong" {
		t.Fatalf("without the password = %d %v", r.status, r.body)
	}
	r = raw(t, u, http.MethodPatch, "/me", map[string]any{"first_name": "Kim", "email": "kim@example.org", "password": model14Password})
	if r.status != http.StatusOK || r.body["first_name"] != "Kim" || r.body["pending_email"] != "kim@example.org" {
		t.Fatalf("save = %d %v", r.status, r.body)
	}
	// Without an address in the body no password is needed.
	if r := raw(t, u, http.MethodPatch, "/me", map[string]any{"first_name": "Kim B"}); r.status != http.StatusOK {
		t.Fatalf("without address = %d", r.status)
	}

	// With the second factor: a wrong code, then a code used already.
	var setup struct{ Secret string }
	u.must(http.MethodPost, "/me/second-factor/setup", map[string]string{"password": model14Password}, &setup, http.StatusOK)
	code := codeAt(t, setup.Secret, 0)
	u.must(http.MethodPost, "/me/second-factor/confirm", map[string]string{"code": code}, nil, http.StatusNoContent)
	if r := raw(t, u, http.MethodPatch, "/me", map[string]any{"email": "x@example.org", "password": model14Password, "code": "000000"}); r.status != http.StatusUnprocessableEntity || r.reason() != "code_wrong" {
		t.Fatalf("wrong code = %d %v", r.status, r.body)
	}
	if r := raw(t, u, http.MethodPatch, "/me", map[string]any{"first_name": "Other", "email": "x@example.org", "password": model14Password, "code": code}); r.status != http.StatusUnprocessableEntity || r.reason() != "code_used" {
		t.Fatalf("used code = %d %v", r.status, r.body)
	}
	if v := me(t, u); v.FirstName != "Kim B" || v.PendingEmail != "kim@example.org" {
		t.Fatalf("a refused save changed something: %+v", v)
	}
}

// TestFB7OwnUsername (D-214, D-220): the user changes his username; the
// next change waits for accounts.username_change_interval; the same
// checks as at the start; the session stays; two parallel saves: one
// wins, the other is 409; the emergency admin keeps his name.
func TestFB7OwnUsername(t *testing.T) {
	m := newModel14(t)
	u, uid := m.member("named")
	other, _ := m.member("taken")
	takenName := me(t, other).Pseudonym
	if r := raw(t, u, http.MethodPatch, "/me", map[string]any{"pseudonym": takenName}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("taken name = %d", r.status)
	}
	if r := raw(t, u, http.MethodPatch, "/me", map[string]any{"pseudonym": "x"}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("too short = %d", r.status)
	}
	if v := me(t, u); v.PseudonymChangedAt != nil || v.PseudonymChangeAfter != nil {
		t.Fatalf("block before any change: %+v", v)
	}
	// The interval is known before the first change, for the hint (D-214).
	if v := me(t, u); v.PseudonymInterval != 336*3600 {
		t.Fatalf("interval = %d s, want 336 h", v.PseudonymInterval)
	}
	oldName := me(t, u).Pseudonym
	r := raw(t, u, http.MethodPatch, "/me", map[string]any{"pseudonym": "renamed one"})
	if r.status != http.StatusOK || r.body["pseudonym"] != "renamed one" {
		t.Fatalf("rename = %d %v", r.status, r.body)
	}
	v := me(t, u)
	if v.PseudonymChangedAt == nil || v.PseudonymChangeAfter == nil || !v.PseudonymChangeAfter.Equal(t0.Add(336*time.Hour)) {
		t.Fatalf("after the change: %+v", v)
	}
	var session struct{ User struct{ Pseudonym string } }
	u.must(http.MethodGet, "/auth/session", nil, &session, http.StatusOK)
	if session.User.Pseudonym != "renamed one" {
		t.Fatalf("session = %+v", session)
	}
	if r := raw(t, u, http.MethodPatch, "/me", map[string]any{"pseudonym": "renamed two"}); r.status != http.StatusConflict {
		t.Fatalf("within the interval = %d", r.status)
	}
	// Logging in with the new name works; the old one is gone.
	login(t, m.base, "renamed one", model14Password)
	if r := raw(t, &client{t: t, base: m.base}, http.MethodPost, "/auth/login", map[string]string{"pseudonym": oldName, "password": model14Password}); r.status != http.StatusUnauthorized {
		t.Fatal("old name still in use")
	}
	// The block is the user's own: the RCON admin's view of the account
	// is unchanged.
	m.admin.must(http.MethodGet, "/users/"+uid, nil, nil, http.StatusOK)

	m.clock.set(t0.Add(336 * time.Hour))
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, name := range []string{"tab one", "tab two"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i] = raw(t, u, http.MethodPatch, "/me", map[string]any{"pseudonym": name}).status
		}()
	}
	wg.Wait()
	if codes[0]+codes[1] != http.StatusOK+http.StatusConflict || codes[0] != http.StatusOK && codes[1] != http.StatusOK {
		t.Fatalf("parallel saves = %v", codes)
	}
	// The emergency admin keeps his name.
	if r := raw(t, m.admin, http.MethodPatch, "/me", map[string]any{"pseudonym": "boss"}); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("emergency admin rename = %d", r.status)
	}
}
