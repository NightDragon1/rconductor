// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"bytes"
	"context"
	"errors"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

const linkBase = "https://panel.example.org/"

type confirmMail struct{ subject, body string }

type confirmFixture struct {
	*sfFixture
	mu     sync.Mutex
	now    time.Time
	smtp   bool
	failed bool
	mails  map[string][]confirmMail
}

func newConfirmFixture(t *testing.T) *confirmFixture {
	t.Helper()
	f := &confirmFixture{sfFixture: newSFFixture(t), now: time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC), smtp: true, mails: map[string][]confirmMail{}}
	cfg := f.svc.sf.cfg
	cfg.EmailConfirm = &EmailConfirm{
		Send: func(_ context.Context, to, subject, body string) string {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.failed {
				return "tls"
			}
			f.mails[to] = append(f.mails[to], confirmMail{subject, body})
			return ""
		},
		Configured: func(context.Context) bool { return f.smtp },
		Lifetime:   func(context.Context) time.Duration { return time.Hour },
		Now: func() time.Time {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.now
		},
		Zone: time.FixedZone("CET", 3600),
	}
	f.svc.SetSecondFactor(cfg)
	return f
}

func (f *confirmFixture) advance(d time.Duration) {
	f.mu.Lock()
	f.now = f.now.Add(d)
	f.mu.Unlock()
}

// token is the token of the last link to addr.
func (f *confirmFixture) token(t *testing.T, to string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	m := f.mails[to]
	if len(m) == 0 {
		t.Fatalf("no mail to %s", to)
	}
	_, after, ok := strings.Cut(m[len(m)-1].body, linkBase+"confirm-email#")
	if !ok {
		t.Fatalf("no link in %q", m[len(m)-1].body)
	}
	tok, _, _ := strings.Cut(after, "\r\n")
	return tok
}

func (f *confirmFixture) email(t *testing.T, id string) string {
	t.Helper()
	var e string
	if err := f.st.DB.QueryRow(`SELECT email FROM users WHERE id = ?`, id).Scan(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

func gone(err error) (*ConfirmGoneError, bool) {
	var g *ConfirmGoneError
	return g, errors.As(err, &g)
}

// TestEmailConfirmation (AUTH-012, D-211, D-218): the link is confirmed
// without a session; the lookup changes nothing; once, until it expires;
// a newer request replaces it (FB-8); unusable is gone, with the date only
// for a known expired token; the token is stored only as its hash and
// never logged; the mail has the fixed text (D-215).
func TestEmailConfirmation(t *testing.T) {
	f := newConfirmFixture(t)
	f.set(t, SettingRecoveryPerHour, "100")
	ctx := context.Background()
	id := f.user(t, storetest.User{Pseudonym: "kiwi"})
	p, _, err := f.login(t, "kiwi", client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RequestEmail(ctx, p, client, "new@example.org", "wrong", "", linkBase); !errors.Is(err, ErrPasswordWrong) {
		t.Fatalf("without the password: %v", err)
	}
	if pending, err := f.svc.RequestEmail(ctx, p, client, "new@example.org", testPassword, "", linkBase); err != nil || !pending {
		t.Fatalf("request = %v, %v", pending, err)
	}
	m := f.mails["new@example.org"][0]
	want := "Someone asked to use this address for the RCONductor account kiwi.\r\n\r\n" +
		"To confirm it, open this link:\r\n\r\n" + linkBase + "confirm-email#" + f.token(t, "new@example.org") + "\r\n\r\n" +
		"The link is valid until 4 January 2027, 12:00 (CET) and works once. A newer request replaces it.\r\n\r\n" +
		"If you did not ask for this, ignore this mail. Nothing changes without your confirmation.\r\n"
	if m.subject != "Confirm your email address for RCONductor" || m.body != want {
		t.Fatalf("mail = %q\n%q", m.subject, m.body)
	}
	tok := f.token(t, "new@example.org")
	c, err := f.svc.LookupEmail(ctx, client, tok)
	if err != nil || c.Email != "new@example.org" || c.Pseudonym != "kiwi" || !c.ExpiresAt.Equal(f.now.Add(time.Hour)) {
		t.Fatalf("lookup = %+v, %v", c, err)
	}
	if f.email(t, id) != "" {
		t.Fatal("the lookup changed the address")
	}
	for _, bad := range []string{"", "unknown-token-of-enough-length"} {
		if g, ok := gone(func() error { _, err := f.svc.ConfirmEmail(ctx, client, bad); return err }()); !ok || g.ExpiredAt != nil {
			t.Fatalf("token %q: %v", bad, g)
		}
	}
	// A second request replaces the first link and sends a new mail (FB-8).
	if _, err := f.svc.RequestEmail(ctx, p, client, "new@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ConfirmEmail(ctx, client, tok); err == nil {
		t.Fatal("replaced link confirmed")
	}
	tok = f.token(t, "new@example.org")
	if c, err := f.svc.ConfirmEmail(ctx, client, tok); err != nil || c.Email != "new@example.org" {
		t.Fatalf("confirm = %+v, %v", c, err)
	}
	if f.email(t, id) != "new@example.org" {
		t.Fatalf("address = %q", f.email(t, id))
	}
	if g, ok := gone(func() error { _, err := f.svc.ConfirmEmail(ctx, client, tok); return err }()); !ok || g.ExpiredAt != nil {
		t.Fatalf("second use: %v", g)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'profile.email.confirmed' AND actor_id = '`+id+`'`); n != 1 {
		t.Fatalf("audit entries = %d", n)
	}

	// Expired: gone with its date.
	if _, err := f.svc.RequestEmail(ctx, p, client, "late@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	f.advance(time.Hour)
	late := f.token(t, "late@example.org")
	if g, ok := gone(func() error { _, err := f.svc.LookupEmail(ctx, client, late); return err }()); !ok || g.ExpiredAt == nil || !g.ExpiredAt.Equal(f.now) {
		t.Fatalf("expired link: %+v", g)
	}
	if f.email(t, id) != "new@example.org" {
		t.Fatal("an expired link changed the address")
	}
	if n := f.count(t, `SELECT count(*) FROM email_changes WHERE token_hash = '`+late+`'`); n != 0 {
		t.Fatal("token stored in plain")
	}
	if bytes.Contains(f.logs.Bytes(), []byte(late)) {
		t.Fatal("token in the log")
	}
}

// TestEmailMailFails (FB-8): a link that did not go out does not replace
// the one before; the error names the mail, not the password.
func TestEmailMailFails(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	id := f.user(t, storetest.User{Pseudonym: "kiwi"})
	p, _, _ := f.login(t, "kiwi", client)
	if _, err := f.svc.RequestEmail(ctx, p, client, "a@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	first := f.token(t, "a@example.org")
	f.failed = true
	if _, err := f.svc.RequestEmail(ctx, p, client, "b@example.org", testPassword, "", linkBase); !errors.Is(err, ErrMailFailed) || errors.Is(err, ErrInvalidCredentials) || !strings.Contains(err.Error(), "tls") {
		t.Fatalf("failed mail: %v", err)
	}
	if err := f.svc.ResendEmail(ctx, p, linkBase); !errors.Is(err, ErrMailFailed) {
		t.Fatalf("failed resend: %v", err)
	}
	f.failed = false
	if c, err := f.svc.ConfirmEmail(ctx, client, first); err != nil || c.Email != "a@example.org" || f.email(t, id) != "a@example.org" {
		t.Fatalf("the link before = %+v, %v", c, err)
	}
	// Without a link before, a failed one leaves nothing pending.
	f.failed = true
	_, _ = f.svc.RequestEmail(ctx, p, client, "c@example.org", testPassword, "", linkBase)
	if e, _, err := f.svc.PendingEmail(ctx, id); err != nil || e != "" {
		t.Fatalf("pending after a failed mail: %q, %v", e, err)
	}
	// Without SMTP the address changes at once and ends a pending change.
	f.failed = false
	if _, err := f.svc.RequestEmail(ctx, p, client, "d@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	f.smtp = false
	if pending, err := f.svc.RequestEmail(ctx, p, client, "direct@example.org", testPassword, "", linkBase); err != nil || pending || f.email(t, id) != "direct@example.org" {
		t.Fatalf("without SMTP: %v, %v, %q", pending, err, f.email(t, id))
	}
	if e, _, _ := f.svc.PendingEmail(ctx, id); e != "" {
		t.Fatalf("pending after a direct change: %q", e)
	}
}

// TestEmailResendCancel (D-215, D-221): resend makes the link before
// unusable and counts per user; cancel ends the change.
func TestEmailResendCancel(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	id := f.user(t, storetest.User{Pseudonym: "kiwi"})
	p, _, _ := f.login(t, "kiwi", client)
	if err := f.svc.ResendEmail(ctx, p, linkBase); !errors.Is(err, ErrNoPendingEmail) {
		t.Fatalf("nothing pending: %v", err)
	}
	if _, err := f.svc.RequestEmail(ctx, p, client, "a@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	old := f.token(t, "a@example.org")
	f.advance(30 * time.Minute)
	if err := f.svc.ResendEmail(ctx, p, linkBase); err != nil {
		t.Fatal(err)
	}
	if _, ok := gone(func() error { _, err := f.svc.LookupEmail(ctx, client, old); return err }()); !ok {
		t.Fatal("old link after resend")
	}
	if c, err := f.svc.LookupEmail(ctx, client, f.token(t, "a@example.org")); err != nil || !c.ExpiresAt.Equal(f.now.Add(time.Hour)) {
		t.Fatalf("new link = %+v, %v", c, err)
	}
	for range DefaultRecoveryPerHour - 1 {
		if err := f.svc.ResendEmail(ctx, p, linkBase); err != nil {
			t.Fatal(err)
		}
	}
	var locked *LockedError
	if err := f.svc.ResendEmail(ctx, p, linkBase); !errors.As(err, &locked) || locked.RetryAfter <= 0 || locked.RetryAfter > time.Hour {
		t.Fatalf("over the limit: %v", err)
	}
	tok := f.token(t, "a@example.org")
	if err := f.svc.CancelEmail(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, ok := gone(func() error { _, err := f.svc.ConfirmEmail(ctx, client, tok); return err }()); !ok || f.email(t, id) != "" {
		t.Fatal("link after cancel")
	}
	if err := f.svc.CancelEmail(ctx, p); err != nil {
		t.Fatalf("cancel twice: %v", err)
	}
}

// TestEmailConfirmLimit (D-218, D-261): only failed public calls count
// per client within auth.email_confirm_failures_per_hour; the window ends
// after an hour; parallel calls with one token confirm once.
func TestEmailConfirmLimit(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	f.user(t, storetest.User{Pseudonym: "kiwi"})
	p, _, _ := f.login(t, "kiwi", client)
	other := Client{IP: netip.MustParseAddr("192.0.2.77")}
	for range DefaultEmailConfirmFailuresPerHour {
		if _, err := f.svc.LookupEmail(ctx, other, "made-up"); err == nil {
			t.Fatal("made-up token")
		}
	}
	var locked *LockedError
	if _, err := f.svc.ConfirmEmail(ctx, other, "made-up"); !errors.As(err, &locked) {
		t.Fatalf("over the limit: %v", err)
	}
	f.sessionFixture.now = f.sessionFixture.now.Add(time.Hour)
	if _, err := f.svc.LookupEmail(ctx, other, "made-up"); errors.As(err, &locked) {
		t.Fatal("limit after the hour")
	}

	f.set(t, SettingRecoveryPerHour, "100")
	if _, err := f.svc.RequestEmail(ctx, p, client, "a@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	tok := f.token(t, "a@example.org")
	var wg sync.WaitGroup
	var mu sync.Mutex
	ok := 0
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.svc.ConfirmEmail(ctx, client, tok); err == nil {
				mu.Lock()
				ok++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if ok != 1 {
		t.Fatalf("parallel confirmations = %d", ok)
	}
}

// TestCheckEmailCauses (D-213): the refusal names its cause; a code holds
// once.
func TestCheckEmailCauses(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	f.user(t, storetest.User{Pseudonym: "kiwi"})
	key := f.enable(t, "kiwi")
	_, step, _ := f.login(t, "kiwi", client)
	_, p, err := f.svc.LoginCode(ctx, step, f.code(key), client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.CheckEmail(ctx, p, client, "a@example.org", "wrong", ""); !errors.Is(err, ErrPasswordWrong) {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := f.svc.CheckEmail(ctx, p, client, "a@example.org", testPassword, "000000"); !errors.Is(err, ErrCodeWrong) {
		t.Fatalf("wrong code: %v", err)
	}
	code := f.code(key)
	first, err := f.svc.CheckEmail(ctx, p, client, "a@example.org", testPassword, code)
	if err != nil {
		t.Fatal(err)
	}
	// The code is spent with the save (F-179): a second check of the same
	// code passes, but only one of the two writes.
	second, err := f.svc.CheckEmail(ctx, p, client, "a@example.org", testPassword, code)
	if err != nil {
		t.Fatalf("check before the save: %v", err)
	}
	write := func(e *EmailChange) error {
		tx, err := f.st.DB.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if err := e.Write(ctx, tx); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err := write(first); err != nil {
		t.Fatal(err)
	}
	if err := write(second); !errors.Is(err, ErrCodeUsed) {
		t.Fatalf("second save with the same code: %v", err)
	}
	if _, err := f.svc.CheckEmail(ctx, p, client, "a@example.org", testPassword, code); !errors.Is(err, ErrCodeUsed) {
		t.Fatalf("used code: %v", err)
	}
	if _, err := f.svc.CheckEmail(ctx, p, client, "not an address", testPassword, f.code(key)); !errors.Is(err, ErrInvalidEmail) {
		t.Fatalf("bad address: %v", err)
	}
}
