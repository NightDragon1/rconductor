// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package acceptance

import (
	"net/http"
	"testing"
)

// SEC-014: every API request needs X-RCD-Request: 1 (D-138); the panel
// works with it and the diagnostic export loads. The WebSocket upgrade
// is exempt but needs the Origin of the panel (D-142).
func TestSEC014RequestHeader(t *testing.T) {
	a := admin(t)
	a.do(http.MethodGet, "/me", nil).want(t, "GET /me with the header", http.StatusOK)
	a.do(http.MethodGet, "/diagnostics", nil).want(t, "diagnostic export with the header", http.StatusOK)
	a.do(http.MethodGet, "/me", nil, "X-RCD-Request", "").want(t, "GET /me without the header", http.StatusForbidden)
	a.do(http.MethodGet, "/diagnostics", nil, "X-RCD-Request", "").want(t, "diagnostic export without the header", http.StatusForbidden)
	a.do(http.MethodGet, "/me", nil, "X-RCD-Request", "0").want(t, "GET /me with a wrong value", http.StatusForbidden)

	ws := func(origin string) int {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, a.base+"/api/v1/ws", nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Connection", "Upgrade")
		req.Header.Set("Upgrade", "websocket")
		req.Header.Set("Sec-WebSocket-Version", "13")
		req.Header.Set("Sec-WebSocket-Key", "dGhlIHNhbXBsZSBub25jZQ==") // gitleaks:allow (sample key of RFC 6455)
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		resp, err := a.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		return resp.StatusCode
	}
	if s := ws(""); s != http.StatusForbidden {
		t.Fatalf("upgrade without Origin: %d, want 403", s)
	}
	if s := ws("http://evil.example"); s != http.StatusForbidden {
		t.Fatalf("upgrade with a foreign Origin: %d, want 403", s)
	}
	if s := ws(a.base); s != http.StatusSwitchingProtocols {
		t.Fatalf("upgrade with the Origin of the panel: %d, want 101", s)
	}
}

// UI-028 (API part): the paths of server and user groups are gone.
func TestUI028OldPathsGone(t *testing.T) {
	a := admin(t)
	_, id := member(t, a, "x")
	for _, p := range []string{"/server-groups", "/user-groups", "/users/" + id + "/assignments"} {
		a.do(http.MethodGet, p, nil).want(t, "GET "+p, http.StatusNotFound)
	}
}
