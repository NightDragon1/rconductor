// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package app

import (
	"net/http"
	"strings"
	"testing"
)

// TestROLE012ZoneMoveNotice: when a zone moves as a whole to another admin
// set (M-2), its moderator gets a panel system message (D-140); the server
// admin who stays gets none, nobody outside the zone either.
func TestROLE012ZoneMoveNotice(t *testing.T) {
	m := newModel14(t)
	s1 := m.server("s1", "127.0.0.1", 1)
	sa, saID := m.member("sa")
	_, sbID := m.member("sb")
	m.admins([]string{s1}, saID)
	zone := m.zone(sa, "North", s1)
	var l struct{ ID string }
	sa.must(http.MethodPost, "/command-lists", map[string]any{"name": "mods", "area_key": m.areaOfZone(sa, zone),
		"entries": []map[string]any{{"path": "list", "passable": true}}}, &l, http.StatusCreated)
	mod, modID := m.member("mod")
	sa.must(http.MethodPost, "/assignments", map[string]any{"user_id": modID, "zone_id": zone, "role": "moderator", "command_list_id": l.ID}, nil, http.StatusCreated)
	outsider, _ := m.member("out")

	m.admins([]string{s1}, saID, sbID)

	type inbox struct {
		Items []struct {
			Text string `json:"text"`
		} `json:"items"`
	}
	notices := func(c *client) []string {
		t.Helper()
		var in inbox
		c.must(http.MethodGet, "/messages", nil, &in, http.StatusOK)
		var out []string
		for _, it := range in.Items {
			if strings.Contains(it.Text, "North") {
				out = append(out, it.Text)
			}
		}
		return out
	}
	if got := notices(mod); len(got) != 1 {
		t.Fatalf("moderator notices = %v, want one about the move", got)
	}
	if got := notices(outsider); len(got) != 0 {
		t.Fatalf("outsider notices = %v, want none", got)
	}
	if got := notices(sa); len(got) != 0 {
		t.Fatalf("server admin notices = %v, want none", got)
	}
}
