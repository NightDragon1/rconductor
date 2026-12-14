// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// apiRequest is a request as the panel's own client sends it: with
// X-RCD-Request: 1 (SEC-014, D-138).
func apiRequest(method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequest(method, target, body)
	r.Header.Set(RequestHeader, "1")
	return r
}

func apiRequestWithContext(ctx context.Context, method, target string, body io.Reader) *http.Request {
	r := httptest.NewRequestWithContext(ctx, method, target, body)
	r.Header.Set(RequestHeader, "1")
	return r
}

// TestSEC014RequestHeader: without X-RCD-Request: 1 every API request is
// 403 before session and body are looked at; the WebSocket upgrade is
// exempt and refused by its Origin check instead (D-142).
func TestSEC014RequestHeader(t *testing.T) {
	f := newAPIFixture(t, Proxies{})
	for _, c := range []struct {
		method, path, value string
		want                int
	}{
		{http.MethodGet, "/api/v1/auth/session", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/auth/session", "0", http.StatusForbidden},
		{http.MethodPost, "/api/v1/auth/login", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/diagnostics", "", http.StatusForbidden},
		{http.MethodGet, "/api/v1/auth/session", "1", http.StatusUnauthorized},
		// The public mail confirmation needs the header too (D-211).
		{http.MethodPost, "/api/v1/email-confirmations/lookup", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/email-confirmations/confirm", "", http.StatusForbidden},
		{http.MethodPost, "/api/v1/email-confirmations/confirm", "0", http.StatusForbidden},
	} {
		r := httptest.NewRequest(c.method, "http://panel.lan"+c.path, nil)
		r.Header.Set("Origin", "http://panel.lan")
		if c.value != "" {
			r.Header.Set(RequestHeader, c.value)
		}
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, r)
		if rec.Code != c.want {
			t.Errorf("%s %s with %q: %d, want %d", c.method, c.path, c.value, rec.Code, c.want)
		}
	}
	// The upgrade without the header reaches the Origin check of the socket.
	cookie := f.login(t, "Boss")
	for _, origin := range []string{"", "http://evil.example"} {
		r := httptest.NewRequest(http.MethodGet, "http://panel.lan/api/v1/ws", nil)
		r.Header.Set("Connection", "Upgrade")
		r.Header.Set("Upgrade", "websocket")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.AddCookie(cookie)
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, r)
		if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "origin not allowed") {
			t.Errorf("upgrade with Origin %q: %d %s, want 403 origin not allowed", origin, rec.Code, rec.Body.String())
		}
	}
}
