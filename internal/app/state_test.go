// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"encoding/json"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// runtimeOnWire is a runtime object without the times and players that
// change from one sample to the next.
func runtimeOnWire(rt map[string]any) map[string]any {
	maps.DeleteFunc(rt, func(k string, _ any) bool { return k == "players" || k == "players_at" || k == "players_stale" })
	if c, ok := rt["container"].(map[string]any); ok {
		delete(c, "metrics_at")
	}
	return rt
}

// restRuntime is the runtime of a server in GET /servers/{id} and in the
// list, which must be the same.
func restRuntime(t *testing.T, f *rightsFixture, role, server string) (rt map[string]any, statusSince string) {
	t.Helper()
	type item struct {
		ID          string
		StatusSince string `json:"status_since"`
		Runtime     map[string]any
	}
	var one item
	f.as(role).must(http.MethodGet, "/servers/"+server, nil, &one, http.StatusOK)
	return runtimeOnWire(one.Runtime), one.StatusSince
}

// lastRuntime is the last runtime event of a server in servers.overview.
func lastRuntime(r *wsRecorder, server string) map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, raw := range slices.Backward(r.raw) {
		var m struct {
			Topic string
			Data  map[string]any
		}
		if json.Unmarshal([]byte(raw), &m) == nil && m.Topic == "servers.overview" && m.Data["kind"] == "runtime" && m.Data["server_id"] == server {
			return runtimeOnWire(m.Data)
		}
	}
	return nil
}

// awaitRuntime waits until the WebSocket of role shows a runtime that fits
// and REST gives exactly the same, and returns it with status_since.
func awaitRuntime(t *testing.T, f *rightsFixture, rec map[string]*wsRecorder, role, server, what string, fits func(map[string]any) bool) (map[string]any, string) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		ws := lastRuntime(rec[role], server)
		rest, since := restRuntime(t, f, role, server)
		if ws != nil && fits(ws) && reflect.DeepEqual(ws, rest) {
			return ws, since
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %s: WebSocket %v, REST %v", role, what, ws, rest)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// sameInstant compares two times of the API, whatever their zones.
func sameInstant(a any, b string) bool {
	s, _ := a.(string)
	x, xerr := time.Parse(time.RFC3339, s)
	y, yerr := time.Parse(time.RFC3339, b)
	return xerr == nil && yerr == nil && x.Equal(y)
}

// TestStateForEveryRole covers SRV-009 and UI-006 over REST and the
// WebSocket: every role in scope sees the state and since when it holds,
// the stop as docker inspect tells it; moderator and supporter get nothing
// else of the container. When only RCON goes away the open page is told.
func TestStateForEveryRole(t *testing.T) {
	f := newRightsFixture(t)
	roles := []string{rA, rSI, rMR, rMN, rSU}
	rec := map[string]*wsRecorder{}
	for _, role := range roles {
		rec[role] = recordTopics(t, f, role, f.server)
	}
	// since is the expected instant, "status" for the one of status_since.
	check := func(state, since string) {
		t.Helper()
		for _, role := range roles {
			rt, status := awaitRuntime(t, f, rec, role, f.server, state+" since "+since, func(rt map[string]any) bool {
				at, _ := rt["state_since"].(string)
				return rt["state"] == state && (at == since || since == "status")
			})
			if since == "status" && !sameInstant(rt["state_since"], status) {
				t.Errorf("%s: %s since %v, want status_since %s", role, state, rt["state_since"], status)
			}
			if _, ok := rt["container"]; ok != (role == rA || role == rSI) {
				t.Errorf("%s: container part = %v", role, ok)
			}
			if role == rA || role == rSI {
				continue
			}
			allowed := []string{"kind", "server_id", "state", "state_since", "game_version"}
			for k := range rt {
				if !slices.Contains(allowed, k) {
					t.Errorf("%s: field %s in the runtime", role, k)
				}
			}
		}
	}

	started := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	c := agentproto.Container{ID: "c1", Name: "mc", Image: "mc", State: "running", StartedAt: started}
	backend := &hostBackend{quiet: true, events: make(chan agentproto.Container)}
	pairAgent(t, f.as(rA), f.agentAddr, f.server, backend)
	send := func(state string, finished time.Time) {
		c.State, c.FinishedAt = state, finished
		backend.events <- c
	}

	send("running", time.Time{})
	check("running", "2026-12-01T08:00:00Z")
	send("exited", time.Date(2026, 12, 1, 9, 30, 0, 500_000_000, time.UTC))
	check("stopped", "2026-12-01T09:30:00.5Z")
	// An agent before 1.5 does not tell the stop, nor is there one for a
	// container that never ran.
	send("exited", time.Time{})
	check("stopped", "")

	// Only RCON changes; no agent message brings the event.
	send("running", time.Time{})
	check("running", "2026-12-01T08:00:00Z")
	f.as(rA).must(http.MethodPatch, "/servers/"+f.server, map[string]any{"port": 1}, nil, http.StatusOK)
	check("rcon_error", "status")
}

// TestStateWithoutAgent covers SRV-009: without an agent, and while it is
// gone, the state is the reachability over RCON and holds as long.
func TestStateWithoutAgent(t *testing.T) {
	f := newRightsFixture(t)
	for role, want := range map[string]struct{ server, state string }{
		rMR: {f.server, "online"}, rSI: {f.server, "online"}, rA: {f.server2, "offline"}, rSO: {f.server2, "offline"},
	} {
		deadline := time.Now().Add(10 * time.Second)
		for {
			rt, status := restRuntime(t, f, role, want.server)
			if rt["state"] == want.state {
				if !sameInstant(rt["state_since"], status) {
					t.Errorf("%s: since %v, want status_since %s", role, rt["state_since"], status)
				}
				if _, ok := rt["container"]; ok {
					t.Errorf("%s: container part without an agent", role)
				}
				break
			}
			if time.Now().After(deadline) {
				t.Fatalf("%s: state %v, want %s", role, rt["state"], want.state)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
}

// TestHostLoadByRole covers AGT-018 and UI-006 over REST and the
// WebSocket: the load of a host reaches the RCON admin, for a host without
// a server in the agents, and the server admin on his own server; no other
// role gets it, and the agents stay closed to all but the RCON admin.
func TestHostLoadByRole(t *testing.T) {
	f := newRightsFixture(t)
	roles := []string{rA, rSI, rSO, rMR, rMN, rSU}
	rec := map[string]*wsRecorder{}
	for _, role := range roles {
		rec[role] = recordTopics(t, f, role, f.server, f.server2)
	}
	backend := &hostBackend{cores: 4, load: &agentproto.HostMetric{CPUPercent: 37.5, MemBytes: 3 << 30, MemTotal: 8 << 30}}
	agentID := pairAgent(t, f.as(rA), f.agentAddr, f.server, backend)
	want := map[string]any{"cpu_load": 37.5, "mem_bytes": float64(3 << 30), "mem_total": float64(8 << 30),
		"cpu_overloaded": false, "mem_overloaded": false, "stale": false}
	for _, role := range []string{rA, rSI} {
		rt, _ := awaitRuntime(t, f, rec, role, f.server, "host load", func(rt map[string]any) bool {
			c, _ := rt["container"].(map[string]any)
			return c != nil && c["host"] != nil
		})
		c := rt["container"].(map[string]any)
		if !reflect.DeepEqual(c["host"], want) {
			t.Errorf("%s: host = %v, want %v", role, c["host"], want)
		}
		// 42 % of one core of 4 (D-354).
		if c["cpu_load"] != 10.5 || c["cpu_overloaded"] != false {
			t.Errorf("%s: cpu_load %v, overloaded %v", role, c["cpu_load"], c["cpu_overloaded"])
		}
	}
	// The host stays in the agents when its last server goes.
	f.as(rA).must(http.MethodPatch, "/servers/"+f.server, map[string]any{"agent_id": "", "container_name": ""}, nil, http.StatusOK)
	var list struct {
		Items []struct {
			ID   string
			Host map[string]any
		}
	}
	f.as(rA).must(http.MethodGet, "/agents", nil, &list, http.StatusOK)
	var one struct{ Host map[string]any }
	f.as(rA).must(http.MethodGet, "/agents/"+agentID, nil, &one, http.StatusOK)
	if len(list.Items) != 1 || !reflect.DeepEqual(list.Items[0].Host, want) || !reflect.DeepEqual(one.Host, want) {
		t.Errorf("agents = %+v, one = %+v, want %v", list.Items, one, want)
	}
	for _, role := range roles[1:] {
		if status, _ := f.raw(role, http.MethodGet, "/agents", nil); status != http.StatusForbidden {
			t.Errorf("%s: GET /agents = %d", role, status)
		}
	}
	for _, role := range []string{rSO, rMR, rMN, rSU} {
		all := rec[role].all()
		for _, leak := range []string{`"host"`, "mem_total", "cpu_load"} {
			if strings.Contains(all, leak) {
				t.Errorf("%s got %s over the WebSocket", role, leak)
			}
		}
	}
}
