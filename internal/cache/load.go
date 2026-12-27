// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package cache

import (
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// LoadLimits say when load is a warning: a value of at least Percent for
// at least For (UI-030).
type LoadLimits struct {
	Percent float64
	For     time.Duration
}

// Defaults of the load warning.
const (
	DefaultLoadPercent = 90
	DefaultLoadFor     = 10 * time.Minute
)

// HostView is the load of an agent's host (AGT-018); Stale is set after
// 30 s without a sample and when the agent is gone.
type HostView struct {
	agentproto.HostMetric
	CPUOverloaded, MemOverloaded bool
	Stale                        bool
}

// high tells since when CPU and memory of a container or host are over the
// limit, zero while they are not, and whether they were for long enough at
// the last sample. It lives in memory only: a restart of the panel begins
// anew (D-343).
type high struct {
	cpu, mem         time.Time
	cpuOver, memOver bool
}

// sample takes the load of a sample at now, in percent and negative while
// unknown; last is the sample before. A gap over MetricsStale begins anew.
func (h *high) sample(now, last time.Time, cpu, mem float64, l LoadLimits) {
	if now.Sub(last) > MetricsStale {
		*h = high{}
	}
	h.cpu, h.cpuOver = lasting(h.cpu, now, cpu, l)
	h.mem, h.memOver = lasting(h.mem, now, mem, l)
}

// lasting is since when v is over the limit, and whether for long enough.
func lasting(since, now time.Time, v float64, l LoadLimits) (time.Time, bool) {
	if !(v >= l.Percent) {
		return time.Time{}, false
	}
	if since.IsZero() {
		since = now
	}
	return since, now.Sub(since) >= l.For
}

// percentOf is part of whole in percent, negative when whole is unknown.
func percentOf(part, whole float64) float64 {
	if whole <= 0 {
		return -1
	}
	return part / whole * 100
}

// cpuLoad is the CPU of a container in percent of what it may use, at most
// 100 (D-354); negative when its cores are unknown (agent before 1.5).
func cpuLoad(m agentproto.Metric, c agentproto.Container) float64 {
	if !(m.CPUPercent >= 0) {
		return -1
	}
	return min(100, percentOf(m.CPUPercent, c.CPUCores*100))
}

// UseLoadLimits sets the source of the limits, read for every sample; call
// it before data arrives.
func (d *AgentData) UseLoadLimits(f func() LoadLimits) { d.limits = f }

// UseClock replaces the clock, for tests; call it before data arrives.
func (d *AgentData) UseClock(now func() time.Time) { d.now = func() time.Time { return now().UTC() } }

// OnHost sets the receiver of a new load of a host and of its loss;
// sampled are the containers OnMetrics or OnChange tells of as well.
func (d *AgentData) OnHost(f func(agentID string, sampled []string)) { d.onHost = f }

// Host returns the last load of an agent's host.
func (d *AgentData) Host(agentID string) (HostView, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agents[agentID]
	if a == nil || a.host == nil {
		return HostView{}, false
	}
	v := HostView{HostMetric: *a.host, Stale: !a.connected || d.now().Sub(a.hostAt) > MetricsStale}
	if !v.Stale {
		v.CPUOverloaded, v.MemOverloaded = a.hostHigh.cpuOver, a.hostHigh.memOver
	}
	return v, true
}
