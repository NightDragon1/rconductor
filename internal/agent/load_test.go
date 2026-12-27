// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/system"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/config"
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

// TestHostLoadOnlyOfThisMachine covers AGT-018: with a daemon behind TCP
// the host goes out only when that daemon knows the agent's own container,
// as through a socket proxy; the capability goes with it.
func TestHostLoadOnlyOfThisMachine(t *testing.T) {
	const self = "4f6e1d0a"
	for name, c := range map[string]struct {
		dockerHost, selfID string
		known, want        bool
	}{
		"socket":                           {"unix:///var/run/docker.sock", "", false, true},
		"proxy on this machine":            {"tcp://socket-proxy:2375", self, true, true},
		"other machine":                    {"tcp://198.51.100.7:2375", "", false, false},
		"other machine, not reached first": {"tcp://198.51.100.7:2375", self, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			fd := &fakeDocker{info: system.Info{Name: "h"}}
			if c.known {
				fd.items = []container.Summary{{ID: self, Names: []string{"/agent"}}}
			}
			d := newDocker(fd, config.Agent{DockerHost: c.dockerHost}, slog.New(slog.DiscardHandler))
			d.selfID = c.selfID
			if got := hostOnWire(t, d, 5) != nil; got != c.want {
				t.Errorf("host sent = %v, want %v", got, c.want)
			}
			if c.known || c.selfID == "" {
				if got := slices.Contains(d.Capabilities(), agentproto.CapHostMetrics); got != c.want {
					t.Errorf("capability = %v, want %v", got, c.want)
				}
			}
		})
	}
}

// TestCPUFromProcStat: busy is everything but idle and iowait, and guest
// time is not counted twice. By hand: from the first to the second reading
// 200 of 800 ticks are busy, so 25 %.
func TestCPUFromProcStat(t *testing.T) {
	const first = "cpu  1000 100 500 8000 300 50 50 0 400 0\n" +
		"cpu0 500 50 250 4000 150 25 25 0 200 0\ncpu1 500 50 250 4000 150 25 25 0 200 0\n" +
		"intr 12345 1 2\nctxt 99\ncpufreq x\n"
	const second = "cpu  1100 110 560 8500 400 55 65 10 480 0\ncpu0 1 1 1 1 1 1 1 1 0 0\n"
	a, cores, err := parseCPU(first)
	if err != nil || cores != 2 || a != (cpuTimes{busy: 1700, total: 10000}) {
		t.Fatalf("first = %+v, %d cores, %v", a, cores, err)
	}
	b, _, err := parseCPU(second)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := b.percentSince(a); !ok || got != 25 {
		t.Errorf("CPU = %v %v, want 25", got, ok)
	}
	for name, pair := range map[string][2]cpuTimes{
		"no reading before": {b, {}}, "no time passed": {a, a}, "counters went back": {a, b},
	} {
		if got, ok := pair[0].percentSince(pair[1]); ok {
			t.Errorf("%s: %v", name, got)
		}
	}
	for _, bad := range []string{"", "intr 1 2 3\n", "cpu  a b c d\n", "cpu  -1 0 0 5\n", "cpu 0 0 0 0\n"} {
		if got, _, err := parseCPU(bad); err == nil {
			t.Errorf("%q gives %+v", bad, got)
		}
	}
}

// TestMemoryFromProcMeminfo: in use is what is not available, in bytes; by
// hand 16000000 - 6000000 kB = 10240000000 bytes.
func TestMemoryFromProcMeminfo(t *testing.T) {
	used, total, err := parseMemory("MemTotal:       16000000 kB\nMemFree:         1000000 kB\nMemAvailable:    6000000 kB\nHugePages_Total:       0\n")
	if err != nil || used != 10_240_000_000 || total != 16_384_000_000 {
		t.Errorf("used %d, total %d, %v", used, total, err)
	}
	for _, bad := range []string{"", "MemTotal: 16 kB\n", "MemAvailable: 6 kB\n", "MemTotal: 5 kB\nMemAvailable: 6 kB\n",
		"MemTotal: x kB\nMemAvailable: 6 kB\n", "MemTotal: 5 kB\nMemAvailable: -6 kB\n"} {
		if used, total, err := parseMemory(bad); err == nil {
			t.Errorf("%q gives %d of %d", bad, used, total)
		}
	}
}

// TestCoresWithoutInfo: a socket proxy that refuses to describe the host
// leaves the cores of this machine; a daemon elsewhere leaves none.
func TestCoresWithoutInfo(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	d.host.proc = t.TempDir()
	if err := os.WriteFile(filepath.Join(d.host.proc, "stat"), []byte("cpu 1 1 1 1\ncpu0 1 1 1 1\ncpu1 1 1 1 1\ncpu2 1 1 1 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fd.infoErr = errors.New("403 Forbidden")
	d.Host(context.Background())
	if got := string(containerOnWire(t, d)["cpu_cores"]); got != "3" {
		t.Errorf("cpu_cores = %q, want 3", got)
	}
	d.host.local = false
	if got, ok := containerOnWire(t, d)["cpu_cores"]; ok {
		t.Errorf("cpu_cores with a daemon elsewhere = %s", got)
	}
}
