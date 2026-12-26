// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"net/http"
	"testing"
	"time"
)

// TestCardLoadByRole is the matrix behind the load values on the server
// cards (UI-004, UI-006, FB-15): the RCON admin and the server admin in
// scope get cpu_percent and mem_bytes, moderator and supporter get no
// container part, the server admin outside the scope does not see the
// server at all, neither alone nor in the list.
func TestCardLoadByRole(t *testing.T) {
	f := newRightsFixture(t)
	pairAgent(t, f.as(rA), f.agentAddr, f.server, &hostBackend{})

	type container struct {
		CPUPercent *float64 `json:"cpu_percent"`
		MemBytes   *int64   `json:"mem_bytes"`
	}
	type server struct {
		ID      string `json:"id"`
		Runtime struct {
			Container *container `json:"container"`
		} `json:"runtime"`
	}
	load := func(s server) (bool, bool) {
		c := s.Runtime.Container
		if c == nil {
			return false, false
		}
		return c.CPUPercent != nil, c.MemBytes != nil
	}
	// The agent sends its metrics in the background.
	deadline := time.Now().Add(10 * time.Second)
	for {
		var s server
		f.as(rA).must(http.MethodGet, "/servers/"+f.server, nil, &s, http.StatusOK)
		if cpu, mem := load(s); cpu && mem {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no metrics: %+v", s.Runtime.Container)
		}
		time.Sleep(20 * time.Millisecond)
	}
	listed := func(role string) (server, bool) {
		var page struct{ Items []server }
		f.as(role).must(http.MethodGet, "/servers", nil, &page, http.StatusOK)
		for _, s := range page.Items {
			if s.ID == f.server {
				return s, true
			}
		}
		return server{}, false
	}
	for role, want := range map[string]bool{rA: true, rSI: true, rMR: false, rMN: false, rSU: false} {
		var s server
		status := f.as(role).call(http.MethodGet, "/servers/"+f.server, nil, &s)
		if cpu, mem := load(s); status != http.StatusOK || cpu != want || mem != want {
			t.Errorf("%s: %d cpu %v mem %v, want %v", role, status, cpu, mem, want)
		}
		ls, ok := listed(role)
		if cpu, mem := load(ls); !ok || cpu != want || mem != want {
			t.Errorf("%s in the list: listed %v cpu %v mem %v, want %v", role, ok, cpu, mem, want)
		}
	}
	if status := f.as(rSO).call(http.MethodGet, "/servers/"+f.server, nil, &server{}); status != http.StatusNotFound {
		t.Errorf("%s: %d, want 404", rSO, status)
	}
	if _, ok := listed(rSO); ok {
		t.Errorf("%s: the server outside the scope is listed", rSO)
	}
}
