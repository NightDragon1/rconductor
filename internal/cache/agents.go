// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package cache

import (
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/logging"
)

// Timing of agent data (Gesamtkonzept 4.6).
const (
	MetricsStale = 30 * time.Second
	LogRing      = 50
	// A container that started LoopStarts times within LoopWindow is in a
	// restart loop (UI-003, revision 2.4 candidate 2).
	LoopStarts = 3
	LoopWindow = 10 * time.Minute
)

// StateUnknown is the container state while its agent is disconnected.
const StateUnknown = "unknown"

// ContainerView is a container as the panel shows it, with its age.
type ContainerView struct {
	agentproto.Container
	UpdatedAt   time.Time
	RestartLoop bool
	// StateSince is when the panel saw the container change to its state.
	StateSince time.Time
}

// MetricView is the last sample of a container; Stale is set after 30 s,
// when the agent is gone or the container does not run (NFR-005).
type MetricView struct {
	agentproto.Metric
	At    time.Time
	Stale bool
	// CPULoad is the CPU in percent of what the container may use, nil
	// from an agent before 1.5; the others tell a lasting load over the
	// limit (UI-030).
	CPULoad                      *float64
	CPUOverloaded, MemOverloaded bool
}

type containerEntry struct {
	c        agentproto.Container
	updated  time.Time
	since    time.Time // when the panel saw c.State begin
	metric   *agentproto.Metric
	metricAt time.Time
	high     high
	logs     []string
	logSeq   uint64      // deliveries of log lines so far, for Design 2.3
	logTotal uint64      // log lines so far: the number of the newest one
	starts   []time.Time // distinct start times within LoopWindow
}

// started notes the start time of the container, if new.
func (e *containerEntry) started(t time.Time) {
	if t.IsZero() || (len(e.starts) > 0 && e.starts[len(e.starts)-1].Equal(t)) {
		return
	}
	e.starts = append(e.starts, t)
	if len(e.starts) > 16 {
		e.starts = slices.Clone(e.starts[len(e.starts)-16:])
	}
}

// take replaces the container. The load begins anew with a container that
// stopped, started again or was replaced (UI-030).
func (e *containerEntry) take(c agentproto.Container, now time.Time) {
	if c.State != "running" || c.ID != e.c.ID || !c.StartedAt.Equal(e.c.StartedAt) {
		e.high = high{}
	}
	if c.State != e.c.State || c.ID != e.c.ID {
		e.since = now
	}
	e.c, e.updated = c, now
}

func (e *containerEntry) inLoop(now time.Time) bool {
	n := 0
	for _, t := range e.starts {
		if now.Sub(t) <= LoopWindow {
			n++
		}
	}
	return n >= LoopStarts
}

type agentEntry struct {
	connected  bool
	containers map[string]*containerEntry
	// counts keeps the log numbers of containers that went: one recreated
	// under its name goes on counting, or clients take its lines for known
	// ones (C5).
	counts map[string]logCount
	// host is the last load of the host, nil without one.
	host     *agentproto.HostMetric
	hostAt   time.Time
	hostHigh high
}

type logCount struct{ seq, total uint64 }

// maxLogCounts bounds the names kept; losing them costs a gap in a log.
const maxLogCounts = 10000

// drop removes a container and keeps its numbers.
func (a *agentEntry) drop(name string) {
	e := a.containers[name]
	if e == nil {
		return
	}
	if len(a.counts) >= maxLogCounts {
		clear(a.counts)
	}
	a.counts[name] = logCount{e.logSeq, e.logTotal}
	delete(a.containers, name)
}

// fresh starts the entry of a container, with its numbers if it was here.
func (a *agentEntry) fresh(name string) *containerEntry {
	n := a.counts[name]
	delete(a.counts, name)
	e := &containerEntry{logSeq: n.seq, logTotal: n.total}
	a.containers[name] = e
	return e
}

// AgentData holds what agents report, in memory only (NFR-005).
type AgentData struct {
	log *slog.Logger
	now func() time.Time
	// limits of the load warning.
	limits func() LoadLimits

	mu     sync.Mutex
	agents map[string]*agentEntry
	// Receivers for the event bus; set before data arrives.
	onChange  func(agentID, container string)
	onMetrics func(agentID string, containers []string)
	onLines   func(agentID string, ll agentproto.LogLines, seq, first uint64)
	onConnect func(agentID string)
	onHost    func(agentID string, sampled []string)
}

// OnMetrics sets the receiver of new samples.
func (d *AgentData) OnMetrics(f func(agentID string, containers []string)) { d.onMetrics = f }

// OnLines sets the receiver of new log lines; seq numbers the delivery
// per container, so a reader of Logs can tell which deliveries its lines
// already hold.
func (d *AgentData) OnLines(f func(agentID string, ll agentproto.LogLines, seq, first uint64)) {
	d.onLines = f
}

// OnConnect sets the receiver of the first snapshot after a connection.
func (d *AgentData) OnConnect(f func(agentID string)) { d.onConnect = f }

// NewAgentData returns an empty store.
func NewAgentData(log *slog.Logger) *AgentData {
	return &AgentData{log: log, now: func() time.Time { return time.Now().UTC() }, agents: map[string]*agentEntry{},
		limits: func() LoadLimits { return LoadLimits{Percent: DefaultLoadPercent, For: DefaultLoadFor} }}
}

// OnChange sets the receiver of container changes.
func (d *AgentData) OnChange(f func(agentID, container string)) { d.onChange = f }

func (d *AgentData) agent(id string) *agentEntry {
	a := d.agents[id]
	if a == nil {
		a = &agentEntry{containers: map[string]*containerEntry{}, counts: map[string]logCount{}}
		d.agents[id] = a
	}
	return a
}

func (d *AgentData) changed(agentID string, names ...string) {
	if d.onChange == nil {
		return
	}
	for _, n := range names {
		d.onChange(agentID, n)
	}
}

// Snapshot replaces the containers of an agent; it also marks the agent
// connected.
func (d *AgentData) Snapshot(agentID string, s agentproto.Snapshot) {
	d.mu.Lock()
	a := d.agent(agentID)
	fresh := !a.connected
	a.connected = true
	if fresh {
		a.host = nil // the agent may be another version now
	}
	now := d.now()
	seen := map[string]bool{}
	var names []string
	for i, c := range s.Containers {
		if i == agentproto.MaxContainers {
			break
		}
		c.Clean()
		if c.Name == "" {
			continue
		}
		seen[c.Name] = true
		e := a.containers[c.Name]
		if e == nil {
			e = a.fresh(c.Name)
		}
		if e.c.ID != "" && e.c.ID != c.ID {
			e.logs, e.metric = nil, nil // another container under this name
		}
		e.take(c, now)
		e.started(c.StartedAt)
		names = append(names, c.Name)
	}
	for n := range a.containers {
		if !seen[n] {
			a.drop(n)
			names = append(names, n)
		}
	}
	d.mu.Unlock()
	d.changed(agentID, names...)
	if fresh && d.onConnect != nil {
		d.onConnect(agentID)
	}
}

// Event applies a status change (Gesamtkonzept 4.6: at once).
func (d *AgentData) Event(agentID string, ev agentproto.ContainerEvent) {
	c := ev.Container
	c.Clean()
	if c.Name == "" {
		return
	}
	d.mu.Lock()
	a := d.agent(agentID)
	if ev.Gone {
		a.drop(c.Name)
	} else {
		e := a.containers[c.Name]
		if e == nil {
			e = a.fresh(c.Name)
		}
		// A container that starts again or was replaced begins with an
		// empty log ring (Gesamtkonzept 4.6).
		if (e.c.ID != "" && e.c.ID != c.ID) || (e.c.State != "running" && c.State == "running") {
			e.logs = nil
		}
		e.take(c, d.now())
		e.started(c.StartedAt)
	}
	d.mu.Unlock()
	d.changed(agentID, c.Name)
}

// Metrics stores a sample for every container in it and of the host; host
// values that cannot be are dropped (AGT-004).
func (d *AgentData) Metrics(agentID string, m agentproto.Metrics) {
	limits := d.limits()
	d.mu.Lock()
	a := d.agent(agentID)
	now := d.now()
	var names []string
	for i, s := range m.Containers {
		if i == agentproto.MaxContainers {
			break
		}
		e := a.containers[s.Name]
		if e == nil {
			continue // not in the snapshot: nothing to show it under
		}
		s := s
		if a.connected && e.c.State == "running" {
			mem := -1.0
			// An agent before 1.5 names no cores and sends the memory of
			// the host as limit of a container without one.
			if e.c.CPUCores > 0 {
				mem = percentOf(float64(s.MemBytes), float64(s.MemLimit))
			}
			e.high.sample(now, e.metricAt, cpuLoad(s, e.c), mem, limits)
		}
		e.metric, e.metricAt = &s, now
		names = append(names, s.Name)
	}
	host := a.connected && m.Host != nil && m.Host.Plausible()
	if host {
		h := *m.Host
		a.hostHigh.sample(now, a.hostAt, h.CPUPercent, percentOf(float64(h.MemBytes), float64(h.MemTotal)), limits)
		a.host, a.hostAt = &h, now
	}
	d.mu.Unlock()
	if d.onMetrics != nil && len(names) > 0 {
		d.onMetrics(agentID, names)
	}
	if d.onHost != nil && host {
		d.onHost(agentID, names)
	}
}

// Lines appends log lines to the ring of the container.
func (d *AgentData) Lines(agentID string, ll agentproto.LogLines) {
	lines, cut := agentproto.LimitLines(ll.Lines)
	d.mu.Lock()
	e := d.agent(agentID).containers[ll.Container]
	if e == nil {
		d.mu.Unlock()
		return
	}
	e.logs = append(e.logs, lines...)
	if len(e.logs) > LogRing {
		e.logs = slices.Clone(e.logs[len(e.logs)-LogRing:])
	}
	e.logSeq++
	seq := e.logSeq
	first := e.logTotal + 1
	e.logTotal += uint64(len(lines))
	d.mu.Unlock()
	if d.onLines != nil && len(lines) > 0 {
		d.onLines(agentID, agentproto.LogLines{Container: ll.Container, Lines: lines, Truncated: cut || ll.Truncated}, seq, first)
	}
}

// Disconnected marks the containers of an agent unknown and their metrics
// stale at once (NFR-005).
func (d *AgentData) Disconnected(agentID string) {
	d.mu.Lock()
	a := d.agents[agentID]
	if a == nil || !a.connected {
		d.mu.Unlock()
		return
	}
	a.connected = false
	a.hostHigh = high{}
	host := a.host != nil
	names := make([]string, 0, len(a.containers))
	for n, e := range a.containers {
		e.high = high{}
		names = append(names, n)
	}
	d.mu.Unlock()
	d.log.Info("agent data is stale", logging.Event(logging.CacheStale), slog.String("agent_id", agentID),
		slog.String("data", "containers"), slog.String(logging.KeyReason, "agent_disconnected"))
	d.changed(agentID, names...)
	if d.onHost != nil && host {
		d.onHost(agentID, names)
	}
}

// Receive takes a message of an agent from the hub; payloads that do not
// decode are dropped.
func (d *AgentData) Receive(agentID string, e agentproto.Envelope) {
	switch e.Type {
	case agentproto.TypeSnapshot:
		if s, err := agentproto.Payload[agentproto.Snapshot](e); err == nil {
			d.Snapshot(agentID, s)
		}
	case agentproto.TypeContainerEvent:
		if ev, err := agentproto.Payload[agentproto.ContainerEvent](e); err == nil {
			d.Event(agentID, ev)
		}
	case agentproto.TypeMetrics:
		if m, err := agentproto.Payload[agentproto.Metrics](e); err == nil {
			d.Metrics(agentID, m)
		}
	case agentproto.TypeLogLines:
		if ll, err := agentproto.Payload[agentproto.LogLines](e); err == nil {
			d.Lines(agentID, ll)
		}
	}
}

// Container returns a container; its state is unknown while the agent is
// disconnected.
func (d *AgentData) Container(agentID, name string) (ContainerView, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agents[agentID]
	if a == nil {
		return ContainerView{}, false
	}
	e := a.containers[name]
	if e == nil {
		return ContainerView{}, false
	}
	v := ContainerView{Container: e.c, UpdatedAt: e.updated, RestartLoop: e.inLoop(d.now()), StateSince: e.since}
	v.Ports, v.Volumes = slices.Clone(e.c.Ports), slices.Clone(e.c.Volumes)
	if !a.connected {
		v.State = StateUnknown
	}
	return v, true
}

// Containers lists the allowed containers of an agent by name, with their
// state (unknown while the agent is away).
func (d *AgentData) Containers(agentID string) []ContainerView {
	d.mu.Lock()
	a := d.agents[agentID]
	var names []string
	if a != nil {
		for n := range a.containers {
			names = append(names, n)
		}
	}
	d.mu.Unlock()
	slices.Sort(names)
	out := make([]ContainerView, 0, len(names))
	for _, n := range names {
		if v, ok := d.Container(agentID, n); ok {
			out = append(out, v)
		}
	}
	return out
}

// Metric returns the last sample of a container.
func (d *AgentData) Metric(agentID, name string) (MetricView, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agents[agentID]
	if a == nil {
		return MetricView{}, false
	}
	e := a.containers[name]
	if e == nil || e.metric == nil {
		return MetricView{}, false
	}
	stale := !a.connected || e.c.State != "running" || d.now().Sub(e.metricAt) > MetricsStale
	v := MetricView{Metric: *e.metric, At: e.metricAt, Stale: stale}
	if l := cpuLoad(v.Metric, e.c); l >= 0 {
		v.CPULoad = &l
	}
	if !stale {
		v.CPUOverloaded, v.MemOverloaded = e.high.cpuOver, e.high.memOver
	}
	return v, true
}

// Logs returns the last log lines of a container, oldest first, the number
// of the last delivery they hold and the number of the first line.
func (d *AgentData) Logs(agentID, name string) ([]string, uint64, uint64) {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agents[agentID]
	if a == nil || a.containers[name] == nil {
		return nil, 0, 0
	}
	e := a.containers[name]
	return slices.Clone(e.logs), e.logSeq, e.logTotal - uint64(len(e.logs)) + 1
}

// Connected reports whether the agent's data is live.
func (d *AgentData) Connected(agentID string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	a := d.agents[agentID]
	return a != nil && a.connected
}
