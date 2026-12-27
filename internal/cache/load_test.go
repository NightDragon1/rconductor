// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package cache

import (
	"slices"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// loadFixture is an agent a1 with the running container mc: 2 cores and a
// memory limit of 1000 bytes unless a test changes it.
type loadFixture struct {
	t   *testing.T
	d   *AgentData
	now *time.Time
	c   agentproto.Container
}

func newLoadFixture(t *testing.T) *loadFixture {
	t.Helper()
	d, _, now := newAgentData(t)
	f := &loadFixture{t: t, d: d, now: now, c: running("1", "mc")}
	f.c.CPUCores, f.c.StartedAt = 2, now.Add(-time.Hour)
	f.snapshot()
	return f
}

func (f *loadFixture) snapshot() {
	f.d.Snapshot("a1", agentproto.Snapshot{Containers: []agentproto.Container{f.c}})
}

// send stores one sample: percent of one core, bytes of 1000, and the same
// load for the host, with 100 % of the container's 2 cores being 200.
func (f *loadFixture) send(cpu float64, mem uint64) {
	f.d.Metrics("a1", agentproto.Metrics{
		Containers: []agentproto.Metric{{Name: "mc", CPUPercent: cpu, MemBytes: mem, MemLimit: 1000}},
		Host:       &agentproto.HostMetric{CPUPercent: cpu / 2, MemBytes: int64(mem), MemTotal: 1000}, //nolint:gosec // small
	})
}

// hold sends the same sample every 10 s for d; the last one is at the end
// of d.
func (f *loadFixture) hold(d time.Duration, cpu float64, mem uint64) {
	for end := f.now.Add(d); f.now.Before(end); {
		*f.now = f.now.Add(10 * time.Second)
		f.send(cpu, mem)
	}
}

func (f *loadFixture) want(what string, cpu, mem bool) {
	f.t.Helper()
	m, ok := f.d.Metric("a1", "mc")
	if !ok || m.CPUOverloaded != cpu || m.MemOverloaded != mem {
		f.t.Errorf("%s: container CPU %v, RAM %v (%v), want %v, %v", what, m.CPUOverloaded, m.MemOverloaded, ok, cpu, mem)
	}
	h, ok := f.d.Host("a1")
	if !ok || h.CPUOverloaded != cpu || h.MemOverloaded != mem {
		f.t.Errorf("%s: host CPU %v, RAM %v (%v), want %v, %v", what, h.CPUOverloaded, h.MemOverloaded, ok, cpu, mem)
	}
}

// TestOverload covers UI-030: 1.9 of 2 cores are 95 %; that is normal
// after 9 minutes, overloaded after 10 and normal again below 90 %, each
// value on its own.
func TestOverload(t *testing.T) {
	f := newLoadFixture(t)
	f.send(190, 100)
	if m, _ := f.d.Metric("a1", "mc"); m.CPULoad == nil || *m.CPULoad != 95 {
		t.Errorf("CPU load = %v, want 95", m.CPULoad)
	}
	f.hold(9*time.Minute, 190, 100)
	f.want("after 9 min", false, false)
	f.hold(time.Minute, 190, 100)
	f.want("after 10 min", true, false)
	f.hold(10*time.Second, 178, 950) // 89 %
	f.want("below the threshold", false, false)
	f.hold(10*time.Minute, 180, 950) // 90 % counts; CPU from the first of these samples on
	f.want("RAM for 10 min, CPU for 9:50", false, true)
	f.hold(10*time.Second, 180, 950)
	f.want("both for 10 min", true, true)
	f.hold(10*time.Second, 180, 899)
	f.want("RAM below", true, false)
}

// TestOverloadBeginsAnew covers UI-030: a gap of more than 30 s, a stop, a
// restart, another container and a lost agent each begin the time anew; a
// gap of 30 s and a changed health do not.
func TestOverloadBeginsAnew(t *testing.T) {
	event := func(f *loadFixture, change func(*agentproto.Container)) {
		c := f.c
		change(&c)
		f.d.Event("a1", agentproto.ContainerEvent{Container: c})
	}
	for name, c := range map[string]struct {
		between         func(f *loadFixture)
		container, host bool // overloaded right after
	}{
		"gap of 30 s": {func(f *loadFixture) { *f.now = f.now.Add(20 * time.Second) }, true, true},
		"longer gap":  {func(f *loadFixture) { *f.now = f.now.Add(21 * time.Second) }, false, false},
		"health":      {func(f *loadFixture) { event(f, func(c *agentproto.Container) { c.Health = "healthy" }) }, true, true},
		"stop and start": {func(f *loadFixture) {
			event(f, func(c *agentproto.Container) { c.State = "exited" })
			event(f, func(*agentproto.Container) {})
		}, false, true},
		"restart": {func(f *loadFixture) { event(f, func(c *agentproto.Container) { c.StartedAt = *f.now }) }, false, true},
		"another container": {func(f *loadFixture) {
			f.c.ID = "2"
			f.snapshot()
		}, false, true},
		"lost agent": {func(f *loadFixture) {
			f.d.Disconnected("a1")
			f.snapshot()
		}, false, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newLoadFixture(t)
			f.hold(11*time.Minute, 200, 1000)
			f.want("before", true, true)
			c.between(f)
			f.hold(10*time.Second, 200, 1000)
			m, _ := f.d.Metric("a1", "mc")
			h, _ := f.d.Host("a1")
			if m.CPUOverloaded != c.container || m.MemOverloaded != c.container || h.CPUOverloaded != c.host || h.MemOverloaded != c.host {
				t.Errorf("container %v %v want %v, host %v %v want %v", m.CPUOverloaded, m.MemOverloaded, c.container,
					h.CPUOverloaded, h.MemOverloaded, c.host)
			}
			f.hold(10*time.Minute, 200, 1000)
			f.want("10 min later", true, true)
		})
	}
}

// TestNoOverloadWithoutLimit covers UI-030: RAM without a limit never
// warns, also with an agent before 1.5, which sends the memory of the host
// as the limit; that agent gives no CPU load either. A stale value is no
// warning.
func TestNoOverloadWithoutLimit(t *testing.T) {
	d, _, now := newAgentData(t)
	free, old := running("1", "free"), running("2", "old")
	free.CPUCores = 4
	d.Snapshot("a1", agentproto.Snapshot{Containers: []agentproto.Container{free, old}})
	for range 100 {
		*now = now.Add(10 * time.Second)
		d.Metrics("a1", agentproto.Metrics{Containers: []agentproto.Metric{
			{Name: "free", CPUPercent: 401, MemBytes: 1 << 40}, {Name: "old", CPUPercent: 400, MemBytes: 990, MemLimit: 1000}}})
	}
	m, _ := d.Metric("a1", "free")
	if m.MemOverloaded || !m.CPUOverloaded || *m.CPULoad != 100 {
		t.Errorf("without a limit: RAM %v, CPU %v, load %v", m.MemOverloaded, m.CPUOverloaded, *m.CPULoad)
	}
	if m, _ := d.Metric("a1", "old"); m.MemOverloaded || m.CPUOverloaded || m.CPULoad != nil {
		t.Errorf("agent before 1.5: %+v", m)
	}
	if _, ok := d.Host("a1"); ok {
		t.Error("a host load from an agent that sends none")
	}
	*now = now.Add(31 * time.Second)
	if m, _ := d.Metric("a1", "free"); !m.Stale || m.CPUOverloaded {
		t.Errorf("stale value: %+v", m)
	}
}

// TestLimitsApply covers UI-030: changed limits count from the next sample.
func TestLimitsApply(t *testing.T) {
	f := newLoadFixture(t)
	limits := LoadLimits{Percent: 90, For: 10 * time.Minute}
	f.d.UseLoadLimits(func() LoadLimits { return limits })
	f.hold(2*time.Minute, 110, 0) // 55 %
	f.want("90 %", false, false)
	limits = LoadLimits{Percent: 50, For: time.Minute}
	f.hold(10*time.Second, 110, 0)
	f.want("50 % just now", false, false)
	f.hold(time.Minute, 110, 0)
	f.want("50 % for a minute", true, false)
	limits.For = time.Hour
	f.hold(10*time.Second, 110, 0)
	f.want("longer time", false, false)
}

// TestHostData covers AGT-018 and AGT-004: values that cannot be are
// dropped and leave the last ones; the receiver is told of every new load,
// also without a container, and of the loss of the agent.
func TestHostData(t *testing.T) {
	d, _, now := newAgentData(t)
	var told [][]string
	d.OnHost(func(_ string, sampled []string) { told = append(told, sampled) })
	d.Snapshot("a1", agentproto.Snapshot{})
	good := agentproto.HostMetric{CPUPercent: 12, MemBytes: 3, MemTotal: 8}
	d.Metrics("a1", agentproto.Metrics{Host: &good})
	for _, bad := range []agentproto.HostMetric{{CPUPercent: 101, MemBytes: 1, MemTotal: 8}, {CPUPercent: -1, MemBytes: 1, MemTotal: 8}, {CPUPercent: 5, MemBytes: 9, MemTotal: 8}} {
		d.Metrics("a1", agentproto.Metrics{Host: &bad})
	}
	if h, ok := d.Host("a1"); !ok || h.HostMetric != good || h.Stale {
		t.Errorf("host = %+v %v", h, ok)
	}
	if len(told) != 1 || len(told[0]) != 0 {
		t.Errorf("told %v, want once without a container", told)
	}
	*now = now.Add(MetricsStale + time.Second)
	if h, _ := d.Host("a1"); !h.Stale {
		t.Error("not stale after 30 s")
	}
	d.Disconnected("a1")
	d.Metrics("a1", agentproto.Metrics{Host: &good}) // on its way when the agent left
	if h, _ := d.Host("a1"); !h.Stale || len(told) != 2 {
		t.Errorf("after the agent left: %+v, told %d times", h, len(told))
	}
	// It comes back as a version that sends none.
	d.Snapshot("a1", agentproto.Snapshot{Containers: []agentproto.Container{running("1", "mc")}})
	if h, ok := d.Host("a1"); ok {
		t.Errorf("host of the former session: %+v", h)
	}
	d.Metrics("a1", agentproto.Metrics{Host: &good, Containers: []agentproto.Metric{{Name: "mc"}, {Name: "unknown"}}})
	if len(told) != 3 || !slices.Equal(told[2], []string{"mc"}) {
		t.Errorf("told %v, want mc as sampled", told)
	}
}
