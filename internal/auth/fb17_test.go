// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"errors"
	"net/netip"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// TestFB17OnlyFailuresCount covers FB-17 (AUTH-012, D-261): a valid link
// never counts, also when it is opened again and again; unknown tokens
// count per client up to auth.email_confirm_failures_per_hour, then every
// call is 429 with the wait, a valid token too; the window ends after an
// hour.
func TestFB17OnlyFailuresCount(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	id := f.user(t, storetest.User{Pseudonym: "kiwi"})
	p, _, err := f.login(t, "kiwi", client)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RequestEmail(ctx, p, client, "new@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	tok := f.token(t, "new@example.org")
	// Open the link, reload it many times: never limited.
	for i := range 3 * DefaultEmailConfirmFailuresPerHour {
		if _, err := f.svc.LookupEmail(ctx, client, tok); err != nil {
			t.Fatalf("lookup %d of a valid link: %v", i+1, err)
		}
	}
	if _, err := f.svc.ConfirmEmail(ctx, client, tok); err != nil || f.email(t, id) != "new@example.org" {
		t.Fatalf("confirm: %v", err)
	}
	// Reloaded after the confirmation: used, 410, not 429.
	if _, ok := gone(func() error { _, err := f.svc.LookupEmail(ctx, client, tok); return err }()); !ok {
		t.Fatal("reload after the confirmation is not gone")
	}

	// Unknown tokens: the limit goes through as 410, one more is 429.
	attacker := Client{IP: netip.MustParseAddr("198.51.100.7")}
	for i := range DefaultEmailConfirmFailuresPerHour {
		bad := "made-up"
		if i%2 == 1 {
			bad = "" // a token over 128 characters arrives cut to nothing
		}
		if _, ok := gone(func() error { _, err := f.svc.ConfirmEmail(ctx, attacker, bad); return err }()); !ok {
			t.Fatalf("failure %d is not gone", i+1)
		}
	}
	var locked *LockedError
	if _, err := f.svc.LookupEmail(ctx, attacker, "made-up"); !errors.As(err, &locked) || locked.RetryAfter <= 0 || locked.RetryAfter > time.Hour {
		t.Fatalf("over the limit: %v", err)
	}
	// Exhausted, a valid token of the same client is refused too.
	if _, err := f.svc.RequestEmail(ctx, p, client, "b@example.org", testPassword, "", linkBase); err != nil {
		t.Fatal(err)
	}
	valid := f.token(t, "b@example.org")
	if _, err := f.svc.LookupEmail(ctx, attacker, valid); !errors.As(err, &locked) {
		t.Fatalf("valid token over the limit: %v", err)
	}
	// Another client is not limited.
	if _, err := f.svc.LookupEmail(ctx, client, valid); err != nil {
		t.Fatalf("other client: %v", err)
	}
	// The window ends after the hour.
	f.sessionFixture.now = f.sessionFixture.now.Add(time.Hour)
	if _, err := f.svc.LookupEmail(ctx, attacker, "made-up"); errors.As(err, &locked) {
		t.Fatal("limited after the hour")
	}
}

// TestFB17ParallelFailures: of many parallel unknown tokens of one client
// exactly auth.email_confirm_failures_per_hour are answered, the rest is
// 429; a lower value of the setting holds.
func TestFB17ParallelFailures(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	for _, c := range []struct {
		limit int
		ip    string
	}{{DefaultEmailConfirmFailuresPerHour, "203.0.113.1"}, {2, "203.0.113.2"}} {
		limit := c.limit
		if limit != DefaultEmailConfirmFailuresPerHour {
			f.set(t, SettingEmailConfirmFailuresPerHour, "2")
		}
		client := Client{IP: netip.MustParseAddr(c.ip)}
		var wg sync.WaitGroup
		var answered, limited atomic.Int32
		for range 5 * DefaultEmailConfirmFailuresPerHour {
			wg.Go(func() {
				_, err := f.svc.ConfirmEmail(ctx, client, "made-up")
				var locked *LockedError
				switch _, isGone := gone(err); {
				case isGone:
					answered.Add(1)
				case errors.As(err, &locked):
					limited.Add(1)
				default:
					t.Errorf("parallel call: %v", err)
				}
			})
		}
		wg.Wait()
		if int(answered.Load()) != limit || int(limited.Load()) != 5*DefaultEmailConfirmFailuresPerHour-limit {
			t.Errorf("limit %d: answered %d, limited %d", limit, answered.Load(), limited.Load())
		}
	}
}
