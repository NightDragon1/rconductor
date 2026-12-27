// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/system"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// fields are the fields of a JSON object as they go over the wire.
type fields map[string]json.RawMessage

func fieldsOf(t *testing.T, raw []byte) fields {
	t.Helper()
	var f fields
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return f
}

// containerOnWire is the one container of a snapshot.
func containerOnWire(t *testing.T, d *Docker) fields {
	t.Helper()
	rec := &recorder{}
	if err := d.snapshot(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	var list []json.RawMessage
	if err := json.Unmarshal(fieldsOf(t, rec.of(agentproto.TypeSnapshot)[0].Payload)["containers"], &list); err != nil || len(list) != 1 {
		t.Fatalf("containers = %s, %v", list, err)
	}
	return fieldsOf(t, list[0])
}

// TestCPUCores covers UI-030: the CPU a container may use is its limit in
// cores, from --cpus or from quota and period (period 100 ms by default),
// and without one every core of the host.
func TestCPUCores(t *testing.T) {
	for name, c := range map[string]struct {
		limits container.Resources
		want   string
	}{
		"cpus":           {container.Resources{NanoCPUs: 2_000_000_000}, "2"},
		"quota":          {container.Resources{CPUQuota: 75_000, CPUPeriod: 50_000}, "1.5"},
		"quota only":     {container.Resources{CPUQuota: 50_000}, "0.5"},
		"no limit":       {container.Resources{}, "12"},
		"no quota (-1)":  {container.Resources{CPUQuota: -1, CPUPeriod: 100_000}, "12"},
		"over the cores": {container.Resources{CPUQuota: 3_200_000, CPUPeriod: 100_000}, "12"},
	} {
		t.Run(name, func(t *testing.T) {
			d, fd, _ := newTestDocker(t)
			fd.info = system.Info{Name: "host", NCPU: 12}
			fd.limits = &container.HostConfig{Resources: c.limits}
			d.Host(context.Background())
			if got := string(containerOnWire(t, d)["cpu_cores"]); got != c.want {
				t.Errorf("cpu_cores = %q, want %s", got, c.want)
			}
		})
	}
}

// TestFinishedAt covers SRV-009: the stop time is the one of docker
// inspect; a container that never ran has none.
func TestFinishedAt(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	fd.finished = "2026-11-03T11:22:33.25Z"
	if got := string(containerOnWire(t, d)["finished_at"]); got != `"2026-11-03T11:22:33.25Z"` {
		t.Errorf("finished_at = %s", got)
	}
	fd.finished = "0001-01-01T00:00:00Z"
	if got, ok := containerOnWire(t, d)["finished_at"]; ok {
		t.Errorf("finished_at of a container that never stopped = %s", got)
	}
}

// TestMemLimit covers UI-030: the memory limit is the configured one; the
// limit in the stats is the memory of the host when none is set.
func TestMemLimit(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	for _, limit := range []int64{0, 1 << 30} {
		fd.limits = &container.HostConfig{Resources: container.Resources{Memory: limit}}
		m, err := d.collect(context.Background())
		if err != nil || len(m.Containers) != 1 {
			t.Fatalf("metrics = %+v %v", m, err)
		}
		if got := m.Containers[0].MemLimit; got != uint64(limit) { //nolint:gosec // not negative
			t.Errorf("mem_limit = %d, want %d", got, limit)
		}
	}
}

// hostOnWire runs the backend until want metrics messages went out and
// returns the first host part, nil without one.
func hostOnWire(t *testing.T, d *Docker, want int) fields {
	t.Helper()
	d.metrics = 50 * time.Millisecond
	rec := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx, rec) }()
	var host fields
	waitFor(t, "metrics", func() bool {
		msgs := rec.of(agentproto.TypeMetrics)
		for _, m := range msgs {
			if raw, ok := fieldsOf(t, m.Payload)["host"]; ok {
				host = fieldsOf(t, raw)
				return true
			}
		}
		return len(msgs) >= want
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	return host
}

// TestHostLoad covers AGT-018 and AGT-004: the load of the host goes out
// with exactly three fields, also without a running container.
func TestHostLoad(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	fd.items = nil
	host := hostOnWire(t, d, 100)
	if got := slices.Sorted(maps.Keys(host)); !slices.Equal(got, []string{"cpu_percent", "mem_bytes", "mem_total"}) {
		t.Fatalf("fields of the host = %v", got)
	}
	var cpu, used, total float64
	for k, v := range map[string]*float64{"cpu_percent": &cpu, "mem_bytes": &used, "mem_total": &total} {
		if err := json.Unmarshal(host[k], v); err != nil {
			t.Errorf("%s = %s: %v", k, host[k], err)
		}
	}
	if cpu < 0 || cpu > 100 || used <= 0 || used > total {
		t.Errorf("cpu %v %%, memory %v of %v", cpu, used, total)
	}
}

// TestMetricsRound covers UI-030: 40 containers whose samples take 2 s
// each are read well within the 30 s after which values are stale, eight
// at a time.
func TestMetricsRound(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, fd, _ := newTestDocker(t)
		one := fd.items[0]
		fd.items = nil
		for i := range 40 {
			s := one
			s.ID, s.Names = fmt.Sprintf("id-%02d", i), []string{fmt.Sprintf("/mc-%02d", i)}
			fd.items = append(fd.items, s)
		}
		fd.statsTime = 2 * time.Second
		start := time.Now()
		m, err := d.collect(t.Context())
		if err != nil || len(m.Containers) != 40 {
			t.Fatalf("%d containers, %v", len(m.Containers), err)
		}
		for i, c := range m.Containers {
			if want := fmt.Sprintf("mc-%02d", i); c.Name != want {
				t.Errorf("container %d = %s, want %s", i, c.Name, want)
			}
		}
		// 40 samples of 2 s, 8 at a time.
		if took := time.Since(start); took != 10*time.Second || fd.most != 8 {
			t.Errorf("round took %s with %d samples at once, want 10s with 8", took, fd.most)
		}
	})
}
