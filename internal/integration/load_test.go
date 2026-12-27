// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build integration

package integration

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/testcontainers/testcontainers-go"
	"golang.org/x/sync/errgroup"

	"github.com/NightDragon1/rconductor/internal/cache"
)

// startSleeper creates a container the agent sees, with limits, and starts
// it unless started is false.
func startSleeper(ctx context.Context, name string, limits container.Resources, started bool) (testcontainers.Container, error) {
	return testcontainers.GenericContainer(ctx, testcontainers.GenericContainerRequest{
		ContainerRequest: testcontainers.ContainerRequest{
			Image: alpineImage, Name: name, Labels: map[string]string{label: "true"},
			// The trap ends the shell at once on docker stop.
			Cmd: []string{"sh", "-c", "trap 'exit 0' TERM; while true; do sleep 1; done"},
			HostConfigModifier: func(hc *container.HostConfig) {
				hc.NanoCPUs, hc.Memory = limits.NanoCPUs, limits.Memory
			},
		},
		Started: started,
	})
}

// TestStopTimeAndLimits covers SRV-009 and UI-030 against the real Docker
// daemon: the stop time is the one of docker inspect, a container that
// never ran has none, and the limits are the configured ones.
func TestStopTimeAndLimits(t *testing.T) {
	ctx := context.Background()
	limited, free, never := uniq("limited"), uniq("free"), uniq("never")
	ctrs := map[string]testcontainers.Container{}
	for name, limits := range map[string]container.Resources{
		limited: {NanoCPUs: 500_000_000, Memory: 64 << 20}, free: {}, never: {},
	} {
		c, err := startSleeper(ctx, name, limits, name != never)
		testcontainers.CleanupContainer(t, c)
		if err != nil {
			t.Fatal(err)
		}
		ctrs[name] = c
	}
	p := newPanelSide(t, "127.0.0.1:0")
	runAgent(t, p, dockerHost())
	id := p.connectedAgent()
	for name, limit := range map[string]uint64{limited: 64 << 20, free: 0} {
		waitUntil(t, 60*time.Second, "metrics of "+name, func() bool { _, ok := p.data.Metric(id, name); return ok })
		if m, _ := p.data.Metric(id, name); m.MemLimit != limit {
			t.Errorf("%s: mem_limit = %d, want %d", name, m.MemLimit, limit)
		}
	}
	if c, _ := p.data.Container(id, limited); c.CPUCores != 0.5 || !c.FinishedAt.IsZero() {
		t.Errorf("limited: %v cores, finished %v", c.CPUCores, c.FinishedAt)
	}
	if c, _ := p.data.Container(id, free); c.CPUCores < 1 {
		t.Errorf("without a limit: %v cores, want those of the host", c.CPUCores)
	}
	if c, ok := p.data.Container(id, never); !ok || c.State != "created" || !c.FinishedAt.IsZero() {
		t.Errorf("never started: %+v", c)
	}
	if err := ctrs[limited].Stop(ctx, nil); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, 30*time.Second, "stop", func() bool { c, _ := p.data.Container(id, limited); return c.State == "exited" })
	info, err := ctrs[limited].Inspect(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want, err := time.Parse(time.RFC3339Nano, info.State.FinishedAt)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := p.data.Container(id, limited); !c.FinishedAt.Equal(want) {
		t.Errorf("finished at %v, docker inspect says %v", c.FinishedAt, want)
	}
}

// TestFortyContainers covers UI-030: with 40 running containers no value
// gets older than 30 s between two rounds of the agent.
func TestFortyContainers(t *testing.T) {
	const n, rounds = 40, 4
	var mu sync.Mutex
	var g errgroup.Group
	g.SetLimit(8)
	prefix := uniq("many")
	for i := range n {
		g.Go(func() error {
			c, err := startSleeper(context.Background(), fmt.Sprintf("%s-%02d", prefix, i), container.Resources{}, true)
			mu.Lock()
			defer mu.Unlock()
			testcontainers.CleanupContainer(t, c)
			return err
		})
	}
	if err := g.Wait(); err != nil {
		t.Fatal(err)
	}
	p := newPanelSide(t, "127.0.0.1:0")
	last, seen := map[string]time.Time{}, map[string]int{}
	var worst time.Duration
	p.data.OnMetrics(func(_ string, names []string) {
		mu.Lock()
		defer mu.Unlock()
		for _, name := range names {
			if at, ok := last[name]; ok {
				worst = max(worst, time.Since(at))
			}
			last[name] = time.Now()
			seen[name]++
		}
	})
	runAgent(t, p, dockerHost())
	p.connectedAgent()
	waitUntil(t, 4*time.Minute, "rounds of 40 containers", func() bool {
		mu.Lock()
		defer mu.Unlock()
		done := 0
		for i := range n {
			if seen[fmt.Sprintf("%s-%02d", prefix, i)] >= rounds {
				done++
			}
		}
		return done == n
	})
	mu.Lock()
	defer mu.Unlock()
	t.Logf("longest gap between two samples: %s", worst)
	if worst >= cache.MetricsStale {
		t.Errorf("a sample came %s after the one before, want less than %s", worst, cache.MetricsStale)
	}
}
