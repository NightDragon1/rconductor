// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"net/http"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// TestF180StartTimeAtTheEdges covers SRV-009 and SEC-006: a start at the
// edge of the calendar in its own zone counts as unknown, and the servers
// stay readable for every role over REST and the WebSocket.
func TestF180StartTimeAtTheEdges(t *testing.T) {
	f := newRightsFixture(t)
	roles := []string{rA, rSI, rMR}
	rec := map[string]*wsRecorder{}
	for _, role := range roles {
		rec[role] = recordTopics(t, f, role, f.server)
	}
	backend := &hostBackend{quiet: true, events: make(chan agentproto.Container)}
	pairAgent(t, f.as(rA), f.agentAddr, f.server, backend)
	good := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	const zone = 23*3600 + 59*60
	for name, bad := range map[string]time.Time{
		"after the last year":   time.Date(9999, 12, 31, 23, 59, 59, 0, time.FixedZone("", -zone)),
		"before the first year": time.Date(0, 1, 1, 0, 0, 0, 0, time.FixedZone("", zone)),
	} {
		for _, at := range []time.Time{good, bad} {
			backend.events <- agentproto.Container{ID: "c1", Name: "mc", Image: "mc", State: "running", StartedAt: at}
			for _, role := range roles {
				awaitRuntime(t, f, rec, role, f.server, name, func(rt map[string]any) bool {
					_, known := rt["state_since"]
					return rt["state"] == "running" && known == at.Equal(good)
				})
				f.as(role).must(http.MethodGet, "/servers", nil, nil, http.StatusOK)
			}
		}
	}
}

// TestF181ProfilePortsFollowTheSwitch covers UI-032: with the ports hidden
// a server admin finds the game ports in no profile either; the RCON admin
// keeps them, and they come back with the switch.
func TestF181ProfilePortsFollowTheSwitch(t *testing.T) {
	f := newRightsFixture(t)
	for _, on := range []bool{true, false, true} {
		f.as(rA).must(http.MethodPatch, "/settings", map[string]any{"display.ports": on}, nil, http.StatusOK)
		for role, want := range map[string]bool{rA: true, rSI: on, rMR: false} {
			var one map[string]any
			var list struct{ Items []map[string]any }
			f.as(role).must(http.MethodGet, "/servers/"+f.server+"/profile", nil, &one, http.StatusOK)
			f.as(role).must(http.MethodGet, "/profiles", nil, &list, http.StatusOK)
			if len(list.Items) == 0 {
				t.Fatal("no profiles")
			}
			for _, p := range append(list.Items, one) {
				if _, ok := p["game_ports"]; ok != want {
					t.Errorf("%s, ports shown %v: game_ports in %v = %v, want %v", role, on, p["name"], ok, want)
				}
			}
		}
	}
}
