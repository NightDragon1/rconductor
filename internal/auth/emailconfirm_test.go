// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

type confirmFixture struct {
	*sfFixture
	mu     sync.Mutex
	now    time.Time
	smtp   bool
	failed bool
	links  map[string]string
}

func newConfirmFixture(t *testing.T) *confirmFixture {
	t.Helper()
	f := &confirmFixture{sfFixture: newSFFixture(t), now: time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC), smtp: true, links: map[string]string{}}
	cfg := f.svc.sf.cfg
	cfg.EmailConfirm = &EmailConfirm{
		Send: func(_ context.Context, to, link string) string {
			f.mu.Lock()
			defer f.mu.Unlock()
			if f.failed {
				return "connect"
			}
			f.links[to] = link
			return ""
		},
		Configured: func(context.Context) bool { return f.smtp },
		Lifetime:   func(context.Context) time.Duration { return time.Hour },
		Now: func() time.Time {
			f.mu.Lock()
			defer f.mu.Unlock()
			return f.now
		},
	}
	f.svc.SetSecondFactor(cfg)
	return f
}

func (f *confirmFixture) token(t *testing.T, to string) string {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	link := f.links[to]
	if !strings.HasPrefix(link, "https://panel.example.org/confirm-email#") {
		t.Fatalf("link = %q", link)
	}
	return strings.TrimPrefix(link, "https://panel.example.org/confirm-email#")
}

func (f *confirmFixture) email(t *testing.T, id string) string {
	t.Helper()
	var e string
	if err := f.st.DB.QueryRow(`SELECT email FROM users WHERE id = ?`, id).Scan(&e); err != nil {
		t.Fatal(err)
	}
	return e
}

// TestEmailConfirmation (AUTH-012, D-134): with SMTP the new address
// waits for its link; the link works only with the session of the same
// user, once, before it expires; a new request replaces the link before;
// the token is stored only as its hash and never logged.
func TestEmailConfirmation(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	id := f.user(t, storetest.User{Pseudonym: "kiwi"})
	f.user(t, storetest.User{Pseudonym: "lime"})
	p, _, err := f.login(t, "kiwi", client)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := f.login(t, "lime", client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RequestEmail(ctx, p, client, "new@example.org", "wrong", "", "https://panel.example.org/"); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("without the password: %v", err)
	}
	pending, err := f.svc.RequestEmail(ctx, p, client, "new@example.org", testPassword, "", "https://panel.example.org/")
	if err != nil || !pending {
		t.Fatalf("request = %v, %v", pending, err)
	}
	tok := f.token(t, "new@example.org")
	if f.email(t, id) != "" {
		t.Fatal("address active before the link")
	}
	if err := f.svc.ConfirmEmail(ctx, other, tok); !errors.Is(err, ErrConfirmInvalid) {
		t.Fatalf("foreign session: %v", err)
	}
	if err := f.svc.ConfirmEmail(ctx, p, "unknown-token-of-enough-length"); !errors.Is(err, ErrConfirmInvalid) {
		t.Fatalf("unknown token: %v", err)
	}
	// A second request replaces the first link.
	if _, err := f.svc.RequestEmail(ctx, p, client, "newer@example.org", testPassword, "", "https://panel.example.org/"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.ConfirmEmail(ctx, p, tok); !errors.Is(err, ErrConfirmInvalid) {
		t.Fatalf("replaced link: %v", err)
	}
	tok = f.token(t, "newer@example.org")
	if err := f.svc.ConfirmEmail(ctx, p, tok); err != nil {
		t.Fatal(err)
	}
	if f.email(t, id) != "newer@example.org" {
		t.Fatalf("address = %q", f.email(t, id))
	}
	if err := f.svc.ConfirmEmail(ctx, p, tok); !errors.Is(err, ErrConfirmInvalid) {
		t.Fatalf("second use: %v", err)
	}

	// Expired.
	if _, err := f.svc.RequestEmail(ctx, p, client, "late@example.org", testPassword, "", "https://panel.example.org/"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.now = f.now.Add(time.Hour)
	f.mu.Unlock()
	if err := f.svc.ConfirmEmail(ctx, p, f.token(t, "late@example.org")); !errors.Is(err, ErrConfirmInvalid) {
		t.Fatalf("expired link: %v", err)
	}
	if f.email(t, id) != "newer@example.org" {
		t.Fatal("an expired link changed the address")
	}
	var n int
	if err := f.st.DB.QueryRow(`SELECT count(*) FROM email_changes WHERE token_hash = ?`, f.token(t, "late@example.org")).Scan(&n); err != nil || n != 0 {
		t.Fatalf("token stored in plain: %d, %v", n, err)
	}
	if bytes.Contains(f.logs.Bytes(), []byte(f.token(t, "late@example.org"))) {
		t.Fatal("token in the log")
	}

	// Without SMTP the address changes at once; a failed mail is told.
	f.smtp = false
	if pending, err := f.svc.RequestEmail(ctx, p, client, "direct@example.org", testPassword, "", ""); err != nil || pending || f.email(t, id) != "direct@example.org" {
		t.Fatalf("without SMTP: %v, %v, %q", pending, err, f.email(t, id))
	}
	f.smtp, f.failed = true, true
	if _, err := f.svc.RequestEmail(ctx, p, client, "lost@example.org", testPassword, "", "https://panel.example.org/"); !errors.Is(err, ErrMailFailed) {
		t.Fatalf("failed mail: %v", err)
	}
}
