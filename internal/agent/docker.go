// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/client"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/pattern"
)

// dockerAPI is the part of the Docker API the agent uses: no create,
// remove, exec, image or volume calls exist here (AGT-004); DiskUsage only
// reads the used size of volumes (AGT-007), Info the host (AGT-014).
type dockerAPI interface {
	ContainerList(ctx context.Context, options client.ContainerListOptions) (client.ContainerListResult, error)
	ContainerInspect(ctx context.Context, id string, options client.ContainerInspectOptions) (client.ContainerInspectResult, error)
	ContainerStart(ctx context.Context, id string, options client.ContainerStartOptions) (client.ContainerStartResult, error)
	ContainerStop(ctx context.Context, id string, options client.ContainerStopOptions) (client.ContainerStopResult, error)
	ContainerRestart(ctx context.Context, id string, options client.ContainerRestartOptions) (client.ContainerRestartResult, error)
	ContainerStats(ctx context.Context, id string, options client.ContainerStatsOptions) (client.ContainerStatsResult, error)
	ContainerLogs(ctx context.Context, id string, options client.ContainerLogsOptions) (client.ContainerLogsResult, error)
	Events(ctx context.Context, options client.EventsListOptions) client.EventsResult
	DiskUsage(ctx context.Context, options client.DiskUsageOptions) (client.DiskUsageResult, error)
	// Info only reads the name and address of the host (AGT-014).
	Info(ctx context.Context, options client.InfoOptions) (client.SystemInfoResult, error)
}

// Timing of the Docker backend (Design 1.5, Gesamtkonzept 4.6).
const (
	MetricsInterval = 10 * time.Second
	followFlush     = 500 * time.Millisecond
	maxFollows      = 16
	// sampleParallel are the containers sampled at once: one sample takes
	// up to 2 s, and a round has to end long before values are stale.
	sampleParallel = 8
)

// Docker is the backend for Docker hosts; it sees only containers with the
// label (AGT-002) and checks it again for every order (Design 1.6).
type Docker struct {
	api        dockerAPI
	log        *slog.Logger
	labelKey   string
	labelValue string
	limiter    *orderLimiter
	// followLimiter is for logs.follow: switching between console and logs
	// must not use up the actions of a container (#155), and still costs
	// calls to Docker (C4).
	followLimiter *orderLimiter
	metrics       time.Duration
	maxFollows    int
	// selfID is the agent's own container, empty outside a container
	// (D-091); only its logs are allowed without the label.
	selfID string
	host   hostLoad

	mu      sync.Mutex
	follows map[string]context.CancelFunc
}

// NewDocker connects to the Docker daemon at RCD_DOCKER_HOST.
func NewDocker(cfg config.Agent, log *slog.Logger) (*Docker, error) {
	c, err := client.New(client.WithHost(cfg.DockerHost))
	if err != nil {
		return nil, fmt.Errorf("docker client: %w", err)
	}
	d := newDocker(c, cfg, log)
	d.selfID = ownContainerID("/proc/self/mountinfo")
	d.checkSelf(context.Background())
	return d, nil
}

// checkSelf keeps the own container only when the daemon knows it: a
// remote daemon or Docker in Docker has another one, and then the agent
// reports no own logs (D-091).
func (d *Docker) checkSelf(ctx context.Context) {
	if d.selfID == "" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	switch _, err := d.resolveSelf(ctx); {
	case errors.Is(err, errSelfUnknown):
		d.log.Info("own container not known to the daemon, no own logs")
		d.selfID = ""
	case err != nil:
		// Not reachable now: each order checks again (F-93).
		d.log.Warn("own container not checked, the daemon is not reachable")
	}
}

func newDocker(api dockerAPI, cfg config.Agent, log *slog.Logger) *Docker {
	orders, burst, metrics, follows := 10, 3, MetricsInterval, maxFollows
	if cfg.OrdersPerMinute > 0 {
		orders = cfg.OrdersPerMinute
	}
	if cfg.OrdersBurst > 0 {
		burst = cfg.OrdersBurst
	}
	if cfg.MetricsInterval > 0 {
		metrics = cfg.MetricsInterval
	}
	if cfg.MaxFollows > 0 {
		follows = cfg.MaxFollows
	}
	followRate, followBurst := 60, 20
	if cfg.FollowsPerMinute > 0 {
		followRate = cfg.FollowsPerMinute
	}
	if cfg.FollowsBurst > 0 {
		followBurst = cfg.FollowsBurst
	}
	return &Docker{
		api: api, log: log, labelKey: cfg.LabelKey, labelValue: cfg.LabelValue, maxFollows: follows,
		host:    hostLoad{proc: "/proc", local: strings.HasPrefix(cfg.DockerHost, "unix://")},
		limiter: newOrderLimiter(orders, burst), followLimiter: newOrderLimiter(followRate, followBurst), metrics: metrics, follows: map[string]context.CancelFunc{},
	}
}

// Name implements Backend.
func (d *Docker) Name() string { return "docker" }

// Capabilities implements Backend (AGT-013).
func (d *Docker) Capabilities() []string {
	caps := []string{agentproto.CapContainerAction, agentproto.CapLogs, agentproto.CapMetrics, agentproto.CapRestartInfo,
		agentproto.CapVersionDetect, agentproto.CapVolumesSize}
	if d.selfID != "" {
		caps = append(caps, agentproto.CapSelfLogs)
	}
	if d.host.local || d.selfID != "" {
		caps = append(caps, agentproto.CapHostMetrics)
	}
	return caps
}

// Host returns the host of the daemon as the daemon names it (AGT-014):
// its name, and its address only where the daemon has one (Swarm); nil
// when the daemon gives neither or does not answer.
func (d *Docker) Host(ctx context.Context) *agentproto.DockerHost {
	r, err := d.api.Info(ctx, client.InfoOptions{})
	if err != nil {
		d.log.Warn("docker host not read", slog.Any("err", err))
		return nil
	}
	d.host.cores.Store(int64(r.Info.NCPU))
	h := &agentproto.DockerHost{Name: r.Info.Name, IP: r.Info.Swarm.NodeAddr}
	h.Clean()
	if h.Name == "" && h.IP == "" {
		return nil
	}
	return h
}

func (d *Docker) labelFilter() client.Filters {
	return client.Filters{}.Add("label", d.labelKey+"="+d.labelValue)
}

func (d *Docker) list(ctx context.Context, f client.Filters) ([]container.Summary, error) {
	r, err := d.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: f})
	if err != nil {
		return nil, err
	}
	out := r.Items[:0]
	for _, s := range r.Items {
		// The daemon filters, the agent checks again.
		if s.Labels[d.labelKey] == d.labelValue {
			out = append(out, s)
		}
	}
	return out, nil
}

func toContainer(s container.Summary) agentproto.Container {
	c := agentproto.Container{ID: s.ID, Image: s.Image, State: string(s.State)}
	if len(s.Names) > 0 {
		c.Name = strings.TrimPrefix(s.Names[0], "/")
	}
	for _, p := range s.Ports {
		c.Ports = append(c.Ports, agentproto.Port{Private: int(p.PrivatePort), Public: int(p.PublicPort), Proto: p.Type})
	}
	for _, m := range s.Mounts {
		if m.Type == "volume" && m.Name != "" {
			c.Volumes = append(c.Volumes, m.Name)
		}
	}
	c.Clean()
	return c
}

// withStart adds start and stop time, restart count, health and CPU limit
// from an inspect; without them the panel shows none of them (revision 2.4
// candidate 2).
func (d *Docker) withStart(ctx context.Context, c agentproto.Container) agentproto.Container {
	ictx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := d.api.ContainerInspect(ictx, c.ID, client.ContainerInspectOptions{})
	if err != nil {
		return c
	}
	c.RestartCount = r.Container.RestartCount
	if r.Container.State != nil && r.Container.State.Health != nil {
		c.Health = string(r.Container.State.Health.Status) // "none" is cleaned away
		c.Clean()
	}
	if r.Container.State != nil {
		if t, err := time.Parse(time.RFC3339Nano, r.Container.State.StartedAt); err == nil && t.Year() > 1 {
			c.StartedAt = t.UTC()
		}
		if t, err := time.Parse(time.RFC3339Nano, r.Container.State.FinishedAt); err == nil && t.Year() > 1 {
			c.FinishedAt = t.UTC()
		}
	}
	c.CPUCores = cpuCores(r.Container.HostConfig, d.hostCores())
	return c
}

// cpuCores is the CPU a container may use: its limit, without one every
// core of the host; 0 while neither is known (D-354).
func cpuCores(hc *container.HostConfig, host float64) float64 {
	limit := 0.0
	if hc != nil {
		switch period := float64(hc.CPUPeriod); {
		case hc.NanoCPUs > 0:
			limit = float64(hc.NanoCPUs) / 1e9
		case hc.CPUQuota > 0 && period > 0:
			limit = float64(hc.CPUQuota) / period
		case hc.CPUQuota > 0:
			limit = float64(hc.CPUQuota) / 100_000 // the default period
		}
	}
	if limit == 0 || (host > 0 && limit > host) {
		return host
	}
	return limit
}

// resolve finds an allowed container by name; a container without the
// label does not exist for the agent (revision 2.3 candidate 1).
func (d *Docker) resolve(ctx context.Context, name string) (container.Summary, error) {
	if name == agentproto.SelfContainer {
		return d.resolveSelf(ctx)
	}
	items, err := d.list(ctx, d.labelFilter().Add("name", "^/"+name+"$"))
	if err != nil {
		return container.Summary{}, err
	}
	for _, s := range items {
		if len(s.Names) > 0 && strings.TrimPrefix(s.Names[0], "/") == name {
			return s, nil
		}
	}
	return container.Summary{}, errForbidden
}

// resolveSelf finds the agent's own container by its ID, the one
// exception to the label (D-091); only the log orders reach it.
func (d *Docker) resolveSelf(ctx context.Context) (container.Summary, error) {
	if d.selfID == "" {
		return container.Summary{}, errForbidden
	}
	r, err := d.api.ContainerList(ctx, client.ContainerListOptions{All: true, Filters: client.Filters{}.Add("id", d.selfID)})
	if err != nil {
		return container.Summary{}, err
	}
	for _, s := range r.Items {
		if s.ID == d.selfID {
			return s, nil
		}
	}
	return container.Summary{}, errSelfUnknown
}

var (
	errForbidden   = errors.New("container not allowed")
	errSelfUnknown = errors.New("own container not known to the daemon")
)

// containerMount finds the ID of the own container in the mounts Docker
// sets up for it (hostname, hosts, resolv.conf).
var containerMount = regexp.MustCompile(`/containers/([0-9a-f]{64})/`)

// ownContainerID reads the ID of the container the agent runs in from
// mountinfo; empty outside a container (D-091).
func ownContainerID(mountinfo string) string {
	b, err := os.ReadFile(mountinfo) //nolint:gosec // a fixed path under /proc, or a test file
	if err != nil {
		return ""
	}
	// Only the mount of /etc/hostname names the own container; another
	// mount under .../containers/<id>/ can be a foreign one.
	for line := range strings.Lines(string(b)) {
		f := strings.Fields(line)
		if len(f) < 5 || f[4] != "/etc/hostname" {
			continue
		}
		if m := containerMount.FindStringSubmatch(f[3]); m != nil {
			return m[1]
		}
	}
	return ""
}

// Run implements Backend: snapshot, then events and metrics. The events
// are subscribed before each snapshot, so that a change during the
// snapshot follows it as an event instead of getting lost.
func (d *Docker) Run(ctx context.Context, out Sender) error {
	defer d.stopFollows()
	first := true
	for {
		ectx, cancel := context.WithCancel(ctx)
		res := d.api.Events(ectx, client.EventsListOptions{Filters: d.labelFilter().Add("type", "container")})
		if err := d.snapshot(ctx, out); err != nil {
			if first {
				cancel()
				return err
			}
			d.log.Warn("snapshot failed", slog.Any("err", err))
		}
		if first {
			first = false
			go d.metricsLoop(ctx, out)
		}
		err := d.events(ctx, res, out)
		cancel()
		if ctx.Err() != nil {
			return nil //nolint:nilerr // shutting down is no error
		}
		d.log.Warn("docker events ended; resubscribing", slog.Any("err", err))
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(2 * time.Second):
		}
	}
}

func (d *Docker) snapshot(ctx context.Context, out Sender) error {
	items, err := d.list(ctx, d.labelFilter())
	if err != nil {
		return fmt.Errorf("list containers: %w", err)
	}
	if len(items) > agentproto.MaxContainers {
		items = items[:agentproto.MaxContainers]
	}
	snap := agentproto.Snapshot{Containers: make([]agentproto.Container, 0, len(items))}
	for _, s := range items {
		snap.Containers = append(snap.Containers, d.withStart(ctx, toContainer(s)))
	}
	return out.Send(ctx, agentproto.TypeSnapshot, "", snap)
}

// events forwards status changes of allowed containers until the stream
// ends.
func (d *Docker) events(ctx context.Context, res client.EventsResult, out Sender) error {
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case err := <-res.Err:
			return err
		case m := <-res.Messages:
			d.event(ctx, out, m)
		}
	}
}

// statusActions are the events that change what the panel shows.
var statusActions = map[events.Action]bool{
	"create": true, "start": true, "stop": true, "die": true, "kill": true, "restart": true,
	"pause": true, "unpause": true, "destroy": true, "rename": true,
	// docker update changes the CPU limit.
	"update":                         true,
	events.ActionHealthStatusHealthy: true, events.ActionHealthStatusUnhealthy: true,
	events.ActionHealthStatusRunning: true, events.ActionHealthStatus: true,
}

func (d *Docker) event(ctx context.Context, out Sender, m events.Message) {
	if !statusActions[m.Action] {
		return
	}
	name := strings.TrimPrefix(m.Actor.Attributes["name"], "/")
	items, err := d.list(ctx, d.labelFilter().Add("id", m.Actor.ID))
	if err != nil {
		d.log.Warn("container event not resolved", slog.Any("err", err))
		return
	}
	ev := agentproto.ContainerEvent{}
	if len(items) == 1 {
		ev.Container = d.withStart(ctx, toContainer(items[0]))
		// Docker reports a health change once; without the inspect the
		// event itself names the new health, so it is not lost.
		if h, ok := strings.CutPrefix(string(m.Action), string(events.ActionHealthStatus)+": "); ok && ev.Container.Health == "" {
			ev.Container.Health = h
			ev.Container.Clean()
		}
	} else {
		ev.Container = agentproto.Container{ID: m.Actor.ID, Name: name}
		ev.Container.Clean()
		ev.Gone = true
	}
	if err := out.Send(ctx, agentproto.TypeContainerEvent, "", ev); err != nil {
		d.log.Debug("container event not sent", slog.Any("err", err))
	}
}

func (d *Docker) metricsLoop(ctx context.Context, out Sender) {
	t := time.NewTicker(d.metrics)
	defer t.Stop()
	d.hostMetric(ctx) // CPU needs a first reading to compare with
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			m, err := d.collect(ctx)
			if err != nil {
				d.log.Warn("metrics not collected", slog.Any("err", err))
				continue
			}
			if err := out.Send(ctx, agentproto.TypeMetrics, "", m); err != nil {
				d.log.Debug("metrics not sent", slog.Any("err", err))
			}
		}
	}
}

// collect reads one sample of the host and of every running allowed
// container (AGT-003, AGT-018), sampleParallel containers at a time.
func (d *Docker) collect(ctx context.Context) (agentproto.Metrics, error) {
	items, err := d.list(ctx, d.labelFilter().Add("status", "running"))
	if err != nil {
		return agentproto.Metrics{}, err
	}
	if len(items) > agentproto.MaxContainers {
		items = items[:agentproto.MaxContainers]
	}
	m := agentproto.Metrics{Containers: []agentproto.Metric{}, Host: d.hostMetric(ctx)}
	samples := make([]*agentproto.Metric, len(items))
	slots := make(chan struct{}, sampleParallel)
	var wg sync.WaitGroup
	for i, s := range items {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			c := toContainer(s)
			mt, err := d.sample(ctx, s.ID)
			if err != nil {
				d.log.Debug("stats not read", slog.String("container", c.Name), slog.Any("err", err))
				return
			}
			mt.Name = c.Name
			samples[i] = &mt
		})
	}
	wg.Wait()
	for _, s := range samples {
		if s != nil {
			m.Containers = append(m.Containers, *s)
		}
	}
	return m, nil
}

// sample reads the usage of a container and its memory limit. The limit
// comes from the configuration: the stats give the memory of the host for
// a container without one (D-360).
func (d *Docker) sample(ctx context.Context, id string) (agentproto.Metric, error) {
	st, err := d.stats(ctx, id)
	if err != nil {
		return agentproto.Metric{}, err
	}
	ictx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := d.api.ContainerInspect(ictx, id, client.ContainerInspectOptions{})
	if err != nil {
		return agentproto.Metric{}, err
	}
	m := metricOf(st)
	if hc := r.Container.HostConfig; hc != nil && hc.Memory > 0 {
		m.MemLimit = uint64(hc.Memory)
	}
	return m, nil
}

func (d *Docker) stats(ctx context.Context, id string) (container.StatsResponse, error) {
	sctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	r, err := d.api.ContainerStats(sctx, id, client.ContainerStatsOptions{IncludePreviousSample: true})
	if err != nil {
		return container.StatsResponse{}, err
	}
	defer func() { _ = r.Body.Close() }()
	var st container.StatsResponse
	if err := jsonDecode(io.LimitReader(r.Body, 1<<20), &st); err != nil {
		return container.StatsResponse{}, err
	}
	return st, nil
}

// metricOf turns a Docker sample into the numbers of Design 1.5: CPU as
// percent of one core times the cores, memory without the page cache,
// network and block I/O as totals; the memory limit is not in it.
func metricOf(st container.StatsResponse) agentproto.Metric {
	var m agentproto.Metric
	cpu := float64(st.CPUStats.CPUUsage.TotalUsage) - float64(st.PreCPUStats.CPUUsage.TotalUsage)
	sys := float64(st.CPUStats.SystemUsage) - float64(st.PreCPUStats.SystemUsage)
	cores := float64(st.CPUStats.OnlineCPUs)
	if cores == 0 {
		cores = float64(len(st.CPUStats.CPUUsage.PercpuUsage))
	}
	if cpu > 0 && sys > 0 {
		m.CPUPercent = cpu / sys * cores * 100
	}
	m.MemBytes = st.MemoryStats.Usage
	if cache, ok := st.MemoryStats.Stats["inactive_file"]; ok && cache < m.MemBytes {
		m.MemBytes -= cache
	}
	for _, n := range st.Networks {
		m.NetRx += n.RxBytes
		m.NetTx += n.TxBytes
	}
	for _, b := range st.BlkioStats.IoServiceBytesRecursive {
		switch strings.ToLower(b.Op) {
		case "read":
			m.BlkRead += b.Value
		case "write":
			m.BlkWrite += b.Value
		}
	}
	return m
}

// Handle implements Backend: every order is checked against the label and
// the rate per container before it reaches Docker (Design 1.6).
func (d *Docker) Handle(ctx context.Context, e agentproto.Envelope, out Sender) {
	code, msg := d.handle(ctx, e, out)
	if err := out.Send(ctx, agentproto.TypeResult, e.ID, agentproto.Result{Code: code, Message: msg}); err != nil {
		d.log.Debug("result not sent", slog.Any("err", err))
	}
}

func (d *Docker) handle(ctx context.Context, e agentproto.Envelope, out Sender) (code, msg string) {
	var name string
	switch e.Type {
	case agentproto.TypeContainerAction:
		a, err := agentproto.Payload[agentproto.ContainerAction](e)
		if err != nil || !validName(a.Container) {
			return agentproto.CodeInvalid, ""
		}
		name = a.Container
		if a.Action != agentproto.ActionStart && a.Action != agentproto.ActionStop && a.Action != agentproto.ActionRestart {
			return agentproto.CodeInvalid, "unknown action"
		}
		s, code := d.allow(ctx, name, e.Type)
		if code != "" {
			return code, ""
		}
		return d.action(ctx, s, name, a.Action)
	case agentproto.TypeLogsTail:
		t, err := agentproto.Payload[agentproto.LogsTail](e)
		if err != nil || !logName(t.Container) || t.Lines < 1 {
			return agentproto.CodeInvalid, ""
		}
		s, code := d.allow(ctx, t.Container, e.Type)
		if code != "" {
			return code, ""
		}
		return d.tail(ctx, s, t.Container, min(t.Lines, agentproto.MaxLogLines), e.ID, out)
	case agentproto.TypeLogsFollow:
		f, err := agentproto.Payload[agentproto.LogsFollow](e)
		if err != nil || !logName(f.Container) {
			return agentproto.CodeInvalid, ""
		}
		s, code := d.allow(ctx, f.Container, e.Type)
		if code != "" {
			return code, ""
		}
		return d.follow(ctx, s, f.Container, e.ID, out)
	case agentproto.TypeLogsStop:
		f, err := agentproto.Payload[agentproto.LogsFollow](e)
		if err != nil || !logName(f.Container) {
			return agentproto.CodeInvalid, ""
		}
		d.stopFollow(f.Container)
		return agentproto.CodeOK, ""
	case agentproto.TypeVersionDetect:
		v, err := agentproto.Payload[agentproto.VersionDetect](e)
		if err != nil || !validName(v.Container) {
			return agentproto.CodeInvalid, ""
		}
		p, err := pattern.Compile(v.Pattern, 1)
		if err != nil {
			return agentproto.CodeInvalid, "invalid pattern"
		}
		s, code := d.allow(ctx, v.Container, e.Type)
		if code != "" {
			return code, ""
		}
		return d.detectVersion(ctx, s, v, p, e.ID, out)
	case agentproto.TypeVolumesSize:
		return d.volumeSizes(ctx, e.ID, out)
	}
	d.log.Warn("order not supported", logging.Event(logging.AgentUnsupported), slog.String("type", e.Type))
	return agentproto.CodeUnsupported, ""
}

// logName is validName or the agent's own container, for the log orders.
func logName(n string) bool { return n == agentproto.SelfContainer || validName(n) }

func validName(n string) bool {
	if n == "" || len(n) > 255 {
		return false
	}
	for _, r := range n {
		ok := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '.' || r == '-'
		if !ok {
			return false
		}
	}
	return true
}

// allow checks the label and the rate; the code is empty when allowed.
func (d *Docker) allow(ctx context.Context, name, typ string) (container.Summary, string) {
	s, err := d.resolve(ctx, name)
	switch {
	case errors.Is(err, errForbidden):
		d.log.Warn("order for a container without the label", logging.Event(logging.AgentForbidden),
			slog.String("container", name), slog.String("type", typ))
		return s, agentproto.CodeForbidden
	case err != nil:
		d.log.Warn("container not resolved", slog.String("container", name), slog.Any("err", err))
		return s, agentproto.CodeNotFound
	}
	limiter := d.limiter
	if typ == agentproto.TypeLogsFollow {
		limiter = d.followLimiter
	}
	if !limiter.allow(name) {
		return s, agentproto.CodeRateLimited
	}
	return s, ""
}

func (d *Docker) action(ctx context.Context, s container.Summary, name, action string) (code, msg string) {
	actx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	// Logged before the call too, so that an agent ended during it still
	// shows the order (AGT-003).
	d.log.Info("container action requested", slog.String("container", name), slog.String("action", action))
	var err error
	switch action {
	case agentproto.ActionStart:
		_, err = d.api.ContainerStart(actx, s.ID, client.ContainerStartOptions{})
	case agentproto.ActionStop:
		_, err = d.api.ContainerStop(actx, s.ID, client.ContainerStopOptions{})
	case agentproto.ActionRestart:
		_, err = d.api.ContainerRestart(actx, s.ID, client.ContainerRestartOptions{})
	}
	result := agentproto.CodeOK
	if err != nil {
		result = agentproto.CodeError
		if errors.Is(actx.Err(), context.DeadlineExceeded) {
			result = agentproto.CodeTimeout
		}
	}
	d.log.Info("container action", logging.Event(logging.DockerAction), slog.String("container", name),
		slog.String("action", action), slog.String("result", result))
	if err != nil {
		return result, "docker refused the action"
	}
	return agentproto.CodeOK, ""
}

// logStream reads container logs; containers without TTY multiplex stdout
// and stderr.
func (d *Docker) logStream(ctx context.Context, s container.Summary, opts client.ContainerLogsOptions) (io.ReadCloser, error) {
	opts.ShowStdout, opts.ShowStderr = true, true
	r, err := d.api.ContainerLogs(ctx, s.ID, opts)
	if err != nil {
		return nil, err
	}
	insp, err := d.api.ContainerInspect(ctx, s.ID, client.ContainerInspectOptions{})
	if err == nil && insp.Container.Config != nil && insp.Container.Config.Tty {
		return r, nil
	}
	pr, pw := io.Pipe()
	go func() {
		_, err := stdcopy.StdCopy(pw, pw, r)
		_ = r.Close()
		_ = pw.CloseWithError(err)
	}()
	return pr, nil
}

func (d *Docker) tail(ctx context.Context, s container.Summary, name string, n int, ref string, out Sender) (code, msg string) {
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	r, err := d.logStream(tctx, s, client.ContainerLogsOptions{Tail: strconv.Itoa(n)})
	if err != nil {
		return agentproto.CodeError, "logs not readable"
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, int64(agentproto.MaxLogLines)*int64(agentproto.MaxLogLine)))
	if err != nil && !errors.Is(err, io.EOF) {
		return agentproto.CodeError, "logs not readable"
	}
	lines := strings.Split(strings.TrimRight(string(b), "\n"), "\n")
	if len(b) == 0 {
		lines = nil
	}
	lines, cut := agentproto.LimitLines(lines)
	if err := out.Send(ctx, agentproto.TypeLogLines, ref, agentproto.LogLines{Container: name, Lines: lines, Truncated: cut}); err != nil {
		return agentproto.CodeError, ""
	}
	return agentproto.CodeOK, ""
}

// detectVersion searches the logs of the container from its start, or
// from the panel's last attempt, for the version pattern; only the match
// goes back, never a log line (AGT-006, SEC-003). One attempt reads at
// most MaxVersionLines lines and MaxVersionBytes bytes.
func (d *Docker) detectVersion(ctx context.Context, s container.Summary, v agentproto.VersionDetect, p *pattern.Pattern, ref string, out Sender) (code, msg string) {
	tctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	since := v.Since
	if insp, err := d.api.ContainerInspect(tctx, s.ID, client.ContainerInspectOptions{}); err == nil && insp.Container.State != nil {
		if started, err := time.Parse(time.RFC3339Nano, insp.Container.State.StartedAt); err == nil && started.After(since) {
			since = started
		}
	}
	opts := client.ContainerLogsOptions{Tail: "all"}
	if !since.IsZero() {
		opts.Since = since.UTC().Format(time.RFC3339Nano)
	}
	r, err := d.logStream(tctx, s, opts)
	if err != nil {
		return agentproto.CodeError, "logs not readable"
	}
	defer func() { _ = r.Close() }()
	b, err := io.ReadAll(io.LimitReader(r, agentproto.MaxVersionBytes))
	if err != nil && !errors.Is(err, io.EOF) && len(b) == 0 {
		return agentproto.CodeError, "logs not readable"
	}
	found := agentproto.VersionFound{Container: v.Container}
	m, ok, err := p.FirstMatch(tctx, string(b))
	if err != nil {
		return agentproto.CodeTimeout, "pattern search timed out"
	}
	if ok && len(m) > 0 {
		found.Version = m[0]
	}
	found.Clean()
	if err := out.Send(ctx, agentproto.TypeVersionFound, ref, found); err != nil {
		return agentproto.CodeError, ""
	}
	return agentproto.CodeOK, ""
}

// volumeSizes reads the used size of the volumes of all allowed containers
// with one call to Docker (AGT-007).
func (d *Docker) volumeSizes(ctx context.Context, ref string, out Sender) (code, msg string) {
	tctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	cs, err := d.list(tctx, d.labelFilter())
	if err != nil {
		return agentproto.CodeError, "containers not listed"
	}
	allowed := map[string]bool{}
	for _, c := range cs {
		for _, m := range c.Mounts {
			if m.Type == "volume" && m.Name != "" {
				allowed[m.Name] = true
			}
		}
	}
	du, err := d.api.DiskUsage(tctx, client.DiskUsageOptions{Volumes: true, Verbose: true})
	if err != nil {
		return agentproto.CodeError, "disk usage not readable"
	}
	sizes := agentproto.VolumeSizes{Volumes: []agentproto.VolumeSize{}}
	for _, v := range du.Volumes.Items {
		if !allowed[v.Name] {
			continue
		}
		n := int64(-1)
		if v.UsageData != nil {
			n = v.UsageData.Size
		}
		sizes.Volumes = append(sizes.Volumes, agentproto.VolumeSize{Name: v.Name, Bytes: n})
	}
	sizes.Clean()
	if err := out.Send(ctx, agentproto.TypeVolumeSizes, ref, sizes); err != nil {
		return agentproto.CodeError, ""
	}
	return agentproto.CodeOK, ""
}

// follow streams new log lines until logs.stop or the session ends (UI-009:
// only while someone views them).
func (d *Docker) follow(ctx context.Context, s container.Summary, name, ref string, out Sender) (code, msg string) {
	d.mu.Lock()
	if _, ok := d.follows[name]; ok {
		d.mu.Unlock()
		return agentproto.CodeOK, "" // already following
	}
	if len(d.follows) >= d.maxFollows {
		d.mu.Unlock()
		return agentproto.CodeRateLimited, "too many followed logs"
	}
	fctx, cancel := context.WithCancel(ctx)
	d.follows[name] = cancel
	d.mu.Unlock()
	r, err := d.logStream(fctx, s, client.ContainerLogsOptions{Follow: true, Tail: "0"})
	if err != nil {
		d.stopFollow(name)
		return agentproto.CodeError, "logs not readable"
	}
	d.log.Info("following container logs", logging.Event(logging.LogsFollowStart), slog.String("container", name))
	go d.pump(fctx, ctx, r, name, ref, out)
	return agentproto.CodeOK, ""
}

// pump sends the lines of a follow until ctx ends. Sends run under session,
// not ctx: coder/websocket closes the connection when the context of a write
// ends during it, so a logs.stop in the middle of a send would end the session.
func (d *Docker) pump(ctx, session context.Context, r io.ReadCloser, name, ref string, out Sender) {
	defer func() {
		_ = r.Close()
		d.stopFollow(name)
	}()
	lines := make(chan string, agentproto.MaxLogLines)
	go func() {
		defer close(lines)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-ctx.Done():
				return
			}
		}
	}()
	t := time.NewTicker(followFlush)
	defer t.Stop()
	var batch []string
	flush := func() {
		if len(batch) == 0 {
			return
		}
		ls, cut := agentproto.LimitLines(batch)
		batch = nil
		_ = out.Send(session, agentproto.TypeLogLines, ref, agentproto.LogLines{Container: name, Lines: ls, Truncated: cut})
	}
	for {
		select {
		case <-ctx.Done():
			return
		case l, ok := <-lines:
			if !ok {
				flush()
				return
			}
			batch = append(batch, l)
			if len(batch) >= agentproto.MaxLogLines {
				flush()
			}
		case <-t.C:
			flush()
		}
	}
}

func (d *Docker) stopFollow(name string) {
	d.mu.Lock()
	cancel, ok := d.follows[name]
	delete(d.follows, name)
	d.mu.Unlock()
	if ok {
		cancel()
		d.log.Info("stopped following container logs", logging.Event(logging.LogsFollowStop), slog.String("container", name))
	}
}

func (d *Docker) stopFollows() {
	d.mu.Lock()
	names := make([]string, 0, len(d.follows))
	for n := range d.follows {
		names = append(names, n)
	}
	d.mu.Unlock()
	for _, n := range names {
		d.stopFollow(n)
	}
}

// orderLimiter is a token bucket per container (Design 1.6, revision 2.3
// candidate 2: 10 per minute, 3 at once).
type orderLimiter struct {
	perMinute, burst float64
	now              func() time.Time

	mu      sync.Mutex
	buckets map[string]*tokens
	// overflow is the one bucket that all new containers share while
	// buckets is full; it has the limit of one container (D-077).
	overflow *tokens
}

type tokens struct {
	n    float64
	last time.Time
}

// maxOrderBuckets bounds the containers an orderLimiter counts.
const maxOrderBuckets = 10000

func newOrderLimiter(perMinute, burst int) *orderLimiter {
	return &orderLimiter{perMinute: float64(perMinute), burst: float64(burst), now: time.Now, buckets: map[string]*tokens{}}
}

func (l *orderLimiter) allow(name string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	b := l.buckets[name]
	if b == nil {
		// A full table drops only buckets that are full again; if it stays
		// full, new containers share the overflow bucket, and no count
		// already held is lost (D-076, D-077).
		if len(l.buckets) >= maxOrderBuckets {
			for k, old := range l.buckets {
				if old.n+now.Sub(old.last).Minutes()*l.perMinute >= l.burst {
					delete(l.buckets, k)
				}
			}
		}
		switch {
		case len(l.buckets) < maxOrderBuckets:
			b = &tokens{n: l.burst, last: now}
			l.buckets[name] = b
		case l.overflow == nil:
			l.overflow = &tokens{n: l.burst, last: now}
			b = l.overflow
		default:
			b = l.overflow
		}
	}
	b.n = min(l.burst, b.n+now.Sub(b.last).Minutes()*l.perMinute)
	b.last = now
	if b.n < 1 {
		return false
	}
	b.n--
	return true
}

func jsonDecode(r io.Reader, v any) error { return json.NewDecoder(r).Decode(v) }
