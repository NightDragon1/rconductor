// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/auth/password"
	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// TestFB17ConfirmFailuresPerClientBehindAProxy covers D-261: behind a
// trusted proxy the failed confirmations count per visitor, not per
// proxy; a visitor over the limit gets 429 with Retry-After, another one
// behind the same proxy still gets 410.
func TestFB17ConfirmFailuresPerClientBehindAProxy(t *testing.T) {
	ctx := context.Background()
	st := storetest.New(t)
	if err := auth.EnsureDefaults(ctx, st); err != nil {
		t.Fatal(err)
	}
	if err := auth.EnsureSecondFactorDefaults(ctx, st); err != nil {
		t.Fatal(err)
	}
	hasher, err := password.NewHasher(fastParams, 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	log := logging.New(&lockedBuffer{}, "panel", config.Log{Level: slog.LevelDebug, Format: "json"}).Module("web")
	svc := auth.NewService(st, hasher, log, true)
	svc.SetSecondFactor(auth.SecondFactor{EmailConfirm: &auth.EmailConfirm{
		Send:       func(context.Context, string, string, string, string, time.Time) string { return "" },
		Configured: func(context.Context) bool { return true },
		Lifetime:   func(context.Context) time.Duration { return time.Hour },
		Now:        time.Now,
	}})
	h := NewHandler(Options{Log: log, Store: st, Auth: svc,
		Proxies: Proxies{Trusted: []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8")}}})
	confirm := func(visitor string) *httptest.ResponseRecorder {
		r := apiRequest(http.MethodPost, "http://panel.lan/api/v1/email-confirmations/confirm", strings.NewReader(`{"token":"made-up"}`))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", "http://panel.lan")
		r.Header.Set("X-Forwarded-For", visitor)
		r.RemoteAddr = "10.0.0.2:4000"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		return rec
	}
	for i := range auth.DefaultEmailConfirmFailuresPerHour {
		if rec := confirm("192.0.2.50"); rec.Code != http.StatusGone {
			t.Fatalf("failure %d = %d %s", i+1, rec.Code, rec.Body.String())
		}
	}
	if rec := confirm("192.0.2.50"); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Fatalf("over the limit = %d %v", rec.Code, rec.Header())
	}
	if rec := confirm("192.0.2.51"); rec.Code != http.StatusGone {
		t.Errorf("other visitor behind the proxy = %d", rec.Code)
	}
}
