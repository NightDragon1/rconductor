// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// displayFields are the fields each switch takes from a server admin
// (UI-032): of the container, of the host, of server.<id>.metrics and of
// the server.
var displayFields = map[string]struct{ container, host, metrics, server []string }{
	"display.cpu": {[]string{"cpu_percent", "cpu_load", "cpu_overloaded"}, []string{"cpu_load", "cpu_overloaded"}, []string{"cpu_percent"}, nil},
	"display.mem": {[]string{"mem_bytes", "mem_limit", "mem_overloaded"}, []string{"mem_bytes", "mem_total", "mem_overloaded"},
		[]string{"mem_bytes", "mem_limit"}, nil},
	"display.ports": {[]string{"ports"}, nil, nil, []string{"game_ports", "game_ports_override"}},
}

var displaySession = map[string]string{"display.cpu": "display_cpu", "display.mem": "display_mem", "display.ports": "display_ports"}

// checkFields checks that o has exactly the fields of the switches that
// are on, for the part of displayFields that of picks.
func checkFields(o map[string]any, off string, of func(string) []string) error {
	for key := range displayFields {
		for _, field := range of(key) {
			if _, ok := o[field]; ok == (key == off) {
				return fmt.Errorf("with %q off: %s present = %v", off, field, ok)
			}
		}
	}
	return nil
}

func checkRuntime(rt map[string]any, off string) error {
	c, _ := rt["container"].(map[string]any)
	h, _ := c["host"].(map[string]any)
	if h == nil {
		return fmt.Errorf("no host in %v", rt)
	}
	if err := checkFields(c, off, func(k string) []string { return displayFields[k].container }); err != nil {
		return err
	}
	return checkFields(h, off, func(k string) []string { return displayFields[k].host })
}

// eventsSince are the data of the events of a topic from message n on.
func eventsSince(r *wsRecorder, topic string, n int) []map[string]any {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []map[string]any
	for _, raw := range r.raw[n:] {
		var m struct {
			Type, Topic string
			Data        map[string]any
		}
		if json.Unmarshal([]byte(raw), &m) == nil && m.Type == "event" && m.Topic == topic {
			out = append(out, m.Data)
		}
	}
	return out
}

func eventually(t *testing.T, what string, cond func() error) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		err := cond()
		if err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: %v", what, err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestDisplaySwitches covers UI-032 over REST and the WebSocket with two
// server admins: each switch alone takes exactly its fields from them, at
// once in an open session, and gives them back; the RCON admin keeps all,
// moderator and supporter never get any; only the RCON admin switches.
func TestDisplaySwitches(t *testing.T) {
	f := newRightsFixture(t)
	servers := map[string]string{rA: f.server, rSI: f.server, rSO: f.server2, rMR: f.server, rSU: f.server}
	backend := &hostBackend{second: true, cores: 4, load: &agentproto.HostMetric{CPUPercent: 5, MemBytes: 1 << 30, MemTotal: 2 << 30}}
	agentID := pairAgent(t, f.as(rA), f.agentAddr, f.server, backend)
	f.as(rA).must(http.MethodPatch, "/servers/"+f.server2, map[string]string{"agent_id": agentID, "container_name": "mc2"}, nil, http.StatusOK)
	rec := map[string]*wsRecorder{}
	for role, server := range servers {
		rec[role] = recordTopics(t, f, role, server)
	}
	// check waits until role sees off in every way and then watches more
	// events for a value that still gets out.
	check := func(role, off string) {
		t.Helper()
		server := servers[role]
		awaitRuntime(t, f, rec, role, server, fmt.Sprintf("%q off", off), func(rt map[string]any) bool { return checkRuntime(rt, off) == nil })
		metrics := "server." + server + ".metrics"
		eventually(t, role+": metrics", func() error {
			e := eventsSince(rec[role], metrics, 0)
			if len(e) == 0 {
				return fmt.Errorf("no metrics")
			}
			return checkFields(e[len(e)-1], off, func(k string) []string { return displayFields[k].metrics })
		})
		n := rec[role].size()
		eventually(t, role+": more events", func() error {
			if got := len(eventsSince(rec[role], metrics, n)); got < 3 {
				return fmt.Errorf("%d", got)
			}
			return nil
		})
		for _, e := range eventsSince(rec[role], metrics, n) {
			if err := checkFields(e, off, func(k string) []string { return displayFields[k].metrics }); err != nil {
				t.Errorf("%s: metrics %v", role, err)
			}
		}
		for _, e := range eventsSince(rec[role], "servers.overview", n) {
			if e["kind"] == "runtime" {
				if err := checkRuntime(e, off); err != nil {
					t.Errorf("%s: runtime %v", role, err)
				}
			}
		}
		// REST: the server, the list and the answer to a change.
		var one, changed map[string]any
		var list struct{ Items []map[string]any }
		f.as(role).must(http.MethodGet, "/servers/"+server, nil, &one, http.StatusOK)
		f.as(role).must(http.MethodGet, "/servers", nil, &list, http.StatusOK)
		f.as(role).must(http.MethodPatch, "/servers/"+server, map[string]any{"profile_ids": one["profile_ids"]}, &changed, http.StatusOK)
		for what, sv := range map[string]map[string]any{"server": one, "list": list.Items[0], "answer to a change": changed} {
			if err := checkFields(sv, off, func(k string) []string { return displayFields[k].server }); err != nil {
				t.Errorf("%s: %s %v", role, what, err)
			}
			if err := checkRuntime(sv["runtime"].(map[string]any), off); err != nil {
				t.Errorf("%s: %s %v", role, what, err)
			}
		}
	}
	session := func(role, off string) {
		t.Helper()
		var s struct{ UI map[string]any }
		f.as(role).must(http.MethodGet, "/auth/session", nil, &s, http.StatusOK)
		for key, flag := range displaySession {
			var want any
			if role == rSI || role == rSO {
				want = key != off
			}
			if s.UI[flag] != want {
				t.Errorf("%s: with %q off %s = %v, want %v", role, off, flag, s.UI[flag], want)
			}
		}
	}
	for _, role := range []string{rA, rSI, rSO} {
		check(role, "") // on by default
	}
	for _, off := range []string{"display.cpu", "display.mem", "display.ports"} {
		for _, role := range []string{rSI, rMR, rSU} {
			if status, _ := f.raw(role, http.MethodPatch, "/settings", map[string]any{off: false}, `"1"`); status != http.StatusForbidden {
				t.Errorf("%s switches %s: %d", role, off, status)
			}
		}
		for _, on := range []bool{false, true} {
			before := map[string]int{}
			for role, r := range rec {
				before[role] = r.size()
			}
			f.as(rA).must(http.MethodPatch, "/settings", map[string]any{off: on}, nil, http.StatusOK)
			now := off
			if on {
				now = ""
			}
			for _, role := range []string{rSI, rSO} {
				check(role, now)
				session(role, now)
				eventually(t, role+": told to load again", func() error {
					if len(eventsSince(rec[role], "user.rights", before[role])) == 0 {
						return fmt.Errorf("no user.rights")
					}
					return nil
				})
			}
			check(rA, "")
			for _, role := range []string{rA, rMR, rSU} {
				session(role, now)
				if n := len(eventsSince(rec[role], "user.rights", before[role])); n != 0 {
					t.Errorf("%s: told %d times to load again", role, n)
				}
			}
		}
	}
	for _, role := range []string{rMR, rSU} {
		_, server := f.rawBody(role, http.MethodGet, "/servers/"+f.server, nil)
		_, list := f.rawBody(role, http.MethodGet, "/servers", nil)
		for _, field := range []string{"cpu_", "mem_", `"ports"`, "game_ports", `"host"`} {
			if strings.Contains(rec[role].all()+string(server)+string(list), field) {
				t.Errorf("%s gets %s", role, field)
			}
		}
	}
}

// TestDisplayKeepsPorts covers UI-032: a change by a server admin who does
// not see the game ports leaves the stored ones alone.
func TestDisplayKeepsPorts(t *testing.T) {
	f := newRightsFixture(t)
	ports := []any{map[string]any{"port": 25565.0, "proto": "udp", "name": "voice"}}
	f.as(rA).must(http.MethodPatch, "/servers/"+f.server, map[string]any{"game_ports": ports}, nil, http.StatusOK)
	f.as(rA).must(http.MethodPatch, "/settings", map[string]any{"display.ports": false}, nil, http.StatusOK)
	var sv struct {
		Profiles  []string `json:"profile_ids"`
		GamePorts []any    `json:"game_ports"`
		Override  bool     `json:"game_ports_override"`
	}
	f.as(rSI).must(http.MethodGet, "/servers/"+f.server, nil, &sv, http.StatusOK)
	// The profiles are what a server admin changes on his server.
	var answer map[string]any
	f.as(rSI).must(http.MethodPatch, "/servers/"+f.server, map[string]any{"profile_ids": sv.Profiles}, &answer, http.StatusOK)
	for _, k := range []string{"game_ports", "game_ports_override"} {
		if v, ok := answer[k]; ok {
			t.Errorf("the answer to the server admin has %s = %v", k, v)
		}
	}
	f.as(rSI).must(http.MethodPatch, "/servers/"+f.server, map[string]any{"name": "renamed"}, nil, http.StatusForbidden)
	f.as(rA).must(http.MethodGet, "/servers/"+f.server, nil, &sv, http.StatusOK)
	if !sv.Override || !reflect.DeepEqual(sv.GamePorts, ports) {
		t.Errorf("server = %+v, want the ports %v", sv, ports)
	}
}

// TestDisplayParallelAndNewAdmin covers UI-032: after switches at the same
// time every open page ends at the stored value, though no agent message
// brings it, and a user who becomes server admin meanwhile starts there.
func TestDisplayParallelAndNewAdmin(t *testing.T) {
	f := newRightsFixture(t)
	pairAgent(t, f.as(rA), f.agentAddr, f.server, &hostBackend{quiet: true})
	rec := map[string]*wsRecorder{}
	for _, role := range []string{rSI, rSO} {
		rec[role] = recordTopics(t, f, role, f.server)
	}
	hasPorts := func(rt map[string]any) bool {
		c, _ := rt["container"].(map[string]any)
		return c["ports"] != nil
	}
	for round := range 5 {
		var wg sync.WaitGroup
		for i := range 6 {
			wg.Go(func() {
				// A version read by another switch at the same time is
				// refused; what is stored counts.
				if s := f.as(rA).call(http.MethodPatch, "/settings", map[string]any{"display.ports": (i+round)%2 == 0}, nil); s != http.StatusOK && s != http.StatusConflict && s != http.StatusPreconditionFailed {
					t.Errorf("switch = %d", s)
				}
			})
		}
		wg.Wait()
		on := string(settingsOf(t, f)["display.ports"]) == "true"
		// One more switch, so that the pages are told at least once.
		f.as(rA).must(http.MethodPatch, "/settings", map[string]any{"display.ports": !on}, nil, http.StatusOK)
		awaitRuntime(t, f, rec, rSI, f.server, fmt.Sprintf("ports %v", !on), func(rt map[string]any) bool { return hasPorts(rt) == !on })
	}
	f.as(rA).must(http.MethodPatch, "/settings", map[string]any{"display.ports": false}, nil, http.StatusOK)
	applyAdmins(t, f.as(rA), map[string][]string{f.server: {f.ids[rSI], f.ids[rP], f.ids[rSO]}})
	f.as(rA).must(http.MethodPatch, "/settings", map[string]any{"display.cpu": false}, nil, http.StatusOK)
	awaitRuntime(t, f, rec, rSO, f.server, "new server admin", func(rt map[string]any) bool { return rt["container"] != nil && !hasPorts(rt) })
	if slices.ContainsFunc(eventsSince(rec[rSO], "servers.overview", 0), hasPorts) {
		t.Error("the new server admin got the ports")
	}
}
