// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package app

import (
	"net/http"
	"testing"
)

// TestUI026SessionFlagsFollowTheAssignment: under the rights model 1.4 the
// session shows server_admin from the server admins, not from users.role,
// and game ports of profiles reach a server admin (D-056) but not a member
// without any role. The flags only hide entries; the backend decides.
func TestUI026SessionFlagsFollowTheAssignment(t *testing.T) {
	m := newModel14(t)
	c, id := m.member("sa")

	type session struct {
		UI struct {
			ServerAdmin *bool `json:"server_admin"`
		} `json:"ui"`
	}
	type profiles struct {
		Items []struct {
			GamePorts *[]any `json:"game_ports"`
		} `json:"items"`
	}
	check := func(want bool) {
		t.Helper()
		var s session
		c.must(http.MethodGet, "/auth/session", nil, &s, http.StatusOK)
		if s.UI.ServerAdmin == nil || *s.UI.ServerAdmin != want {
			t.Fatalf("ui.server_admin = %v, want %v", s.UI.ServerAdmin, want)
		}
		var p profiles
		c.must(http.MethodGet, "/profiles", nil, &p, http.StatusOK)
		for _, it := range p.Items {
			if (it.GamePorts != nil) != want {
				t.Fatalf("game ports shown = %v, want %v", it.GamePorts != nil, want)
			}
		}
	}

	check(false)
	s1 := m.server("s1", "127.0.0.1", 1)
	m.admins([]string{s1}, id)
	check(true)
	m.admins([]string{s1}) // the admin leaves the server (D-129: same session)
	check(false)
}
