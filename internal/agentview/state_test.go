// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agentview

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/connmgr"
)

// TestStates covers SRV-009 and D-366: the state of a server and since when
// it holds, for each state of the container and of RCON.
func TestStates(t *testing.T) {
	seen := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC) // the panel saw the change
	started, stopped := seen.Add(-2*time.Hour), seen.Add(-time.Hour)
	rcon := seen.Add(-10 * time.Minute)
	never := time.Time{}
	for name, c := range map[string]struct {
		container string // empty: the agent is gone
		finished  time.Time
		status    connmgr.Status
		state     string
		since     time.Time
	}{
		"running":                    {"running", stopped, connmgr.Connected, "running", started},
		"running, no RCON":           {"running", never, connmgr.Offline, "rcon_error", rcon},
		"running, password refused":  {"running", never, connmgr.AuthFailed, "rcon_error", rcon},
		"stopped":                    {"exited", stopped, connmgr.Offline, "stopped", stopped},
		"stopped, RCON not yet gone": {"exited", stopped, connmgr.Connected, "stopped", stopped},
		"stopped, agent before 1.5":  {"exited", never, connmgr.Offline, "stopped", never},
		"never started":              {"created", never, connmgr.Offline, "stopped", never},
		"paused":                     {"paused", never, connmgr.Connected, "paused", seen},
		"restarting":                 {"restarting", stopped, connmgr.Offline, "restarting", seen},
		"dead":                       {"dead", stopped, connmgr.Offline, "dead", stopped},
		"dead, no stop known":        {"dead", never, connmgr.Offline, "dead", seen},
		"unknown to the panel":       {"haunted", stopped, connmgr.Offline, "offline", rcon},
		"no agent, online":           {"", never, connmgr.Connected, "online", rcon},
		"no agent, offline":          {"", never, connmgr.Offline, "offline", rcon},
		"no agent, refused":          {"", never, connmgr.AuthFailed, "auth_failed", rcon},
		"no agent, certificate":      {"", never, connmgr.CertMismatch, "cert_mismatch", rcon},
	} {
		t.Run(name, func(t *testing.T) {
			f := newInsightFixture(t)
			now := seen
			f.data.UseClock(func() time.Time { return now })
			f.view.UseReachability(func(string) (connmgr.Status, time.Time) { return c.status, rcon })
			box := agentproto.Container{ID: "1", Name: "mc", State: c.container, StartedAt: started, FinishedAt: c.finished}
			f.data.Snapshot("a1", agentproto.Snapshot{Containers: []agentproto.Container{box}})
			if c.container == "" {
				f.data.Disconnected("a1")
			}
			// The same state again, also after a lost connection, is no change.
			now = now.Add(time.Minute)
			if c.container != "" {
				f.data.Disconnected("a1")
				f.data.Snapshot("a1", agentproto.Snapshot{Containers: []agentproto.Container{box}})
			}
			for _, level := range []Level{LevelPlayers, LevelServerAdmin, LevelRCONAdmin} {
				rt := f.view.RuntimeFor(context.Background(), "s1", level)
				got := never
				if rt.StateSince != nil {
					got = *rt.StateSince
				}
				if rt.State != c.state || !got.Equal(c.since) {
					t.Errorf("level %d: %s since %v, want %s since %v", level, rt.State, got, c.state, c.since)
				}
			}
		})
	}
}

// runtimeBus counts the runtime events per server.
type runtimeBus struct {
	nullBus
	mu   sync.Mutex
	last map[string][]string
}

func (b *runtimeBus) PublishRuntime(id string, _, admin, _ any) {
	raw, _ := json.Marshal(admin)
	b.mu.Lock()
	b.last[id] = append(b.last[id], string(raw))
	b.mu.Unlock()
}

// TestHostReachesStoppedServers covers AGT-018: a new load of the host is
// told for every server on it once, also for one without a running
// container.
func TestHostReachesStoppedServers(t *testing.T) {
	f := newInsightFixture(t)
	bus := &runtimeBus{last: map[string][]string{}}
	f.view.bus = bus
	f.data.Snapshot("a1", agentproto.Snapshot{Containers: []agentproto.Container{
		{ID: "1", Name: "mc", State: "running"}, {ID: "2", Name: "mc2", State: "exited"}}})
	clear(bus.last)
	f.data.Metrics("a1", agentproto.Metrics{Containers: []agentproto.Metric{{Name: "mc", CPUPercent: 5}},
		Host: &agentproto.HostMetric{CPUPercent: 7, MemBytes: 1, MemTotal: 2}})
	for _, id := range []string{"s1", "s2"} {
		if len(bus.last[id]) != 1 {
			t.Fatalf("%s: %d events, want 1", id, len(bus.last[id]))
		}
		var rt Runtime
		if err := json.Unmarshal([]byte(bus.last[id][0]), &rt); err != nil {
			t.Fatal(err)
		}
		if h := rt.Container.Host; h == nil || h.CPULoad == nil || *h.CPULoad != 7 {
			t.Errorf("%s: host = %+v", id, h)
		}
	}
}
