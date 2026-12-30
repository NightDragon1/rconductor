// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package agentview connects the agent data in the cache with the servers
// and the event bus: it maps containers to servers, serves the topics
// server.<id>.metrics and server.<id>.logs, and follows logs only while
// someone views them (UI-009, AGT-003).
package agentview

import (
	"context"
	"database/sql"
	"log/slog"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/cache"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// Agents sends orders to agents and knows what they reported in hello.
type Agents interface {
	Request(ctx context.Context, agentID, typ string, payload any) (agentproto.Result, error)
	RequestData(ctx context.Context, agentID, typ string, payload any, collect func(agentproto.Envelope)) (agentproto.Result, error)
	// Capabilities of the agent's last hello; false when not seen yet.
	Capabilities(agentID string) ([]string, bool)
}

// Bus publishes to the WebSocket topics.
type Bus interface {
	PublishAgentData(serverID, kind string, data any)
	// PublishMetrics sends server.<id>.metrics in the view of the RCON
	// admin and of the server admin in scope.
	PublishMetrics(serverID string, rcon, admin any)
	// PublishRuntime sends the runtime data of a server in the view of
	// the RCON admin, of the server admin in scope and of the other roles.
	PublishRuntime(serverID string, rcon, admin, reduced any)
}

// ContainerRuntime is the agent part of a server's runtime data; only
// RCON admin and server admin see it (UI-006).
type ContainerRuntime struct {
	Name         string     `json:"name"`
	Image        string     `json:"image,omitempty"`
	State        string     `json:"state"`
	Health       string     `json:"health,omitempty"` // healthcheck result, empty without one
	StartedAt    *time.Time `json:"started_at,omitempty"`
	RestartCount int        `json:"restart_count"`
	RestartLoop  bool       `json:"restart_loop"`
	CPUPercent   *float64   `json:"cpu_percent,omitempty"`
	MemBytes     *uint64    `json:"mem_bytes,omitempty"`
	MemLimit     *uint64    `json:"mem_limit,omitempty"`
	// CPULoad is the CPU in percent of what the container may use (D-354),
	// missing from an agent before 1.5; the two others tell a lasting load
	// over the limit (UI-030).
	CPULoad       *float64  `json:"cpu_load,omitempty"`
	CPUOverloaded *bool     `json:"cpu_overloaded,omitempty"`
	MemOverloaded *bool     `json:"mem_overloaded,omitempty"`
	Host          *HostLoad `json:"host,omitempty"`

	MetricsAt      *time.Time `json:"metrics_at,omitempty"`
	Stale          bool       `json:"stale"`
	AgentConnected bool       `json:"agent_connected"`
	// Capabilities of the agent's last hello (AGT-013); nil while unknown.
	Capabilities *[]string `json:"capabilities,omitempty"`
	// Volumes of the container with the sizes the agent measured (AGT-007).
	Volumes []VolumeView `json:"volumes,omitempty"`
	// Ports of the container: game ports for the server admin, all
	// relevant ones for the RCON admin (UI-005).
	Ports []PortView `json:"ports,omitempty"`
}

// Runtime is what cards and the server head show (revision 2.4 candidates
// 3 and 4); kind is runtime in servers.overview.
type Runtime struct {
	Kind     string `json:"kind"`
	ServerID string `json:"server_id"`
	// State and StateSince are for every role in scope (SRV-009, UI-006).
	State        string     `json:"state,omitempty"`
	StateSince   *time.Time `json:"state_since,omitempty"`
	Players      *int       `json:"players,omitempty"`
	PlayersAt    *time.Time `json:"players_at,omitempty"`
	PlayersStale bool       `json:"players_stale,omitempty"`
	// GameVersion is a server datum for every role that sees the server
	// (AGT-006, UI-006); foreign data (SEC-006).
	GameVersion string            `json:"game_version,omitempty"`
	Container   *ContainerRuntime `json:"container,omitempty"`
}

// Metrics is the data of server.<id>.metrics.
type Metrics struct {
	ServerID  string `json:"server_id"`
	Container string `json:"container"`
	State     string `json:"state"`
	// Missing for a server admin when display.cpu or display.mem is off.
	CPUPercent *float64  `json:"cpu_percent,omitempty"`
	MemBytes   *uint64   `json:"mem_bytes,omitempty"`
	MemLimit   *uint64   `json:"mem_limit,omitempty"`
	NetRx      uint64    `json:"net_rx"`
	NetTx      uint64    `json:"net_tx"`
	BlkRead    uint64    `json:"blk_read"`
	BlkWrite   uint64    `json:"blk_write"`
	At         time.Time `json:"at"`
	Stale      bool      `json:"stale"`
}

type follow struct {
	agentID, container string
	viewers            int
}

// View serves the agent topics.
type View struct {
	st     *store.Store
	data   *cache.AgentData
	agents Agents
	bus    Bus
	log    *slog.Logger

	players *cache.Cache
	reach   Reachability
	// pub orders the runtime events: the last one sent is the newest.
	pub sync.Mutex
	// showMu lets one DisplayChanged run at a time. shown are the switches
	// open pages know (UI-032), under shownMu; strayed is set when somebody
	// got others since.
	showMu  sync.Mutex
	shownMu sync.RWMutex
	shown   Display
	strayed atomic.Bool
	rights  RightsBus
	in      *insight

	mu      sync.Mutex
	follows map[string]*follow // by server ID
	orders  map[string]*logOrders
	// run names this count of log lines, see Logs.
	run string

	// mask masks log lines before they leave the panel; queue carries the
	// live deliveries to it (UI-022, logs.go).
	mask    Masking
	maskCtx context.Context
	qmu     sync.Mutex
	queues  map[string]*agentQueue // by agent ID
	now     func() time.Time
}

// SetPlayers adds the player counts to the runtime data.
func (v *View) SetPlayers(p *cache.Cache) {
	v.players = p
	p.OnPlayers(func(id string) { v.publishRuntime(context.Background(), id) })
}

// Runtime returns the runtime data of a server; agentData adds the
// container part in the view of the RCON admin.
func (v *View) Runtime(ctx context.Context, serverID string, agentData bool) Runtime {
	if agentData {
		return v.RuntimeFor(ctx, serverID, LevelRCONAdmin)
	}
	return v.RuntimeFor(ctx, serverID, LevelPlayers)
}

// RuntimeFor returns the runtime data of a server for a level (UI-005,
// UI-006).
func (v *View) RuntimeFor(ctx context.Context, serverID string, level Level) Runtime {
	rt := Runtime{Kind: "runtime", ServerID: serverID}
	if v.players != nil {
		if p, ok := v.players.Cached(serverID); ok && !p.Unknown {
			n, at := p.Count, p.UpdatedAt
			rt.Players, rt.PlayersAt, rt.PlayersStale = &n, &at, p.Stale
		}
	}
	rt.GameVersion = v.gameVersion(serverID)
	srv, err := v.st.Queries.GetServer(ctx, serverID)
	bound := err == nil && srv.AgentID.Valid && srv.ContainerName.Valid
	agentID, name := srv.AgentID.String, srv.ContainerName.String
	var c *cache.ContainerView
	if bound {
		if cv, ok := v.data.Container(agentID, name); ok {
			c = &cv
		}
	}
	state, since := v.stateOf(serverID, c)
	rt.State = state
	if !since.IsZero() {
		since = since.UTC()
		rt.StateSince = &since
	}
	if level < LevelServerAdmin || !bound {
		return rt
	}
	var snapshot []agentproto.Port
	cr := &ContainerRuntime{Name: name, State: cache.StateUnknown, AgentConnected: v.data.Connected(agentID), Stale: true}
	if caps, ok := v.agents.Capabilities(agentID); ok {
		c := append([]string{}, caps...)
		cr.Capabilities = &c
	}
	if c != nil {
		cr.State, cr.Image, cr.RestartCount, cr.RestartLoop = c.State, c.Image, c.RestartCount, c.RestartLoop
		if c.State == "running" {
			cr.Health = c.Health
		}
		if len(c.Volumes) > 0 {
			cr.Volumes = v.volumesOf(agentID, c.Volumes)
		}
		snapshot = c.Ports
		if !c.StartedAt.IsZero() {
			t := c.StartedAt
			cr.StartedAt = &t
		}
	}
	if m, ok := v.data.Metric(agentID, name); ok {
		cpu, mem, limit, at := m.CPUPercent, m.MemBytes, m.MemLimit, m.At
		cr.CPUPercent, cr.MemBytes, cr.MemLimit, cr.MetricsAt, cr.Stale = &cpu, &mem, &limit, &at, m.Stale
		cr.MemOverloaded = &m.MemOverloaded
		if m.CPULoad != nil {
			cr.CPULoad, cr.CPUOverloaded = m.CPULoad, &m.CPUOverloaded
		}
	}
	cr.Host = v.Host(agentID)
	if ports := v.portsOf(ctx, srv, snapshot, level); len(ports) > 0 {
		cr.Ports = ports
	}
	if level < LevelRCONAdmin {
		v.Display(ctx).hide(cr)
	}
	rt.Container = cr
	return rt
}

// Container is a container an agent offers, for the server form.
type Container struct {
	Name  string
	Image string
	State string
}

// Containers lists the containers of an agent and whether it is
// connected (revision 2.4 candidate 22).
func (v *View) Containers(agentID string) ([]Container, bool) {
	var out []Container
	for _, c := range v.data.Containers(agentID) {
		out = append(out, Container{Name: c.Name, Image: c.Image, State: c.State})
	}
	return out, v.data.Connected(agentID)
}

func (v *View) publishRuntime(ctx context.Context, serverID string) {
	v.pub.Lock()
	defer v.pub.Unlock()
	v.bus.PublishRuntime(serverID, v.RuntimeFor(ctx, serverID, LevelRCONAdmin),
		v.RuntimeFor(ctx, serverID, LevelServerAdmin), v.RuntimeFor(ctx, serverID, LevelPlayers))
}

// New wires the cache's notifications to the bus.
func New(st *store.Store, data *cache.AgentData, agents Agents, bus Bus, log *slog.Logger) *View {
	v := &View{st: st, data: data, agents: agents, bus: bus, log: log, follows: map[string]*follow{},
		orders: map[string]*logOrders{}, run: strconv.FormatInt(time.Now().UnixNano(), 36), in: newInsight()}
	data.UseLoadLimits(v.loadLimits)
	data.OnMetrics(v.metrics)
	data.OnHost(v.host)
	data.OnChange(func(agentID, container string) {
		v.metrics(agentID, []string{container})
		v.in.wake()
	})
	data.OnLines(v.lines)
	data.OnConnect(func(agentID string) {
		v.reconnected(agentID)
		v.in.wake()
	})
	return v
}

// container returns the agent and container of a server.
func (v *View) container(ctx context.Context, serverID string) (agentID, name string, ok bool) {
	r, err := v.st.Queries.GetServer(ctx, serverID)
	if err != nil || !r.AgentID.Valid || !r.ContainerName.Valid {
		return "", "", false
	}
	return r.AgentID.String, r.ContainerName.String, true
}

func (v *View) servers(agentID, container string) []string {
	ids, err := v.st.Queries.ListServersByContainer(context.Background(), sqlitedb.ListServersByContainerParams{
		AgentID: sql.NullString{String: agentID, Valid: true}, ContainerName: sql.NullString{String: container, Valid: true},
	})
	if err != nil {
		v.log.Error("servers of a container not found", slog.Any("err", err))
		return nil
	}
	return ids
}

func (v *View) metricsOf(serverID, agentID, container string) (Metrics, bool) {
	m, ok := v.data.Metric(agentID, container)
	if !ok {
		return Metrics{}, false
	}
	out := Metrics{
		ServerID: serverID, Container: container, CPUPercent: &m.CPUPercent, MemBytes: &m.MemBytes, MemLimit: &m.MemLimit,
		NetRx: m.NetRx, NetTx: m.NetTx, BlkRead: m.BlkRead, BlkWrite: m.BlkWrite, At: m.At, Stale: m.Stale,
	}
	if c, ok := v.data.Container(agentID, container); ok {
		out.State = c.State
	}
	return out, true
}

// Current implements events.AgentViews.
func (v *View) Current(ctx context.Context, serverID, kind string, rconAdmin bool) (any, bool) {
	agentID, container, ok := v.container(ctx, serverID)
	if !ok {
		return nil, false
	}
	switch kind {
	case "metrics":
		m, ok := v.metricsOf(serverID, agentID, container)
		if !rconAdmin {
			v.Display(ctx).hideMetrics(&m)
		}
		return m, ok
	case "logs":
		return v.currentLogs(ctx, serverID, agentID, container), true
	}
	return nil, false
}

// metrics publishes the current sample of the containers, also after a
// change of state or a lost agent, so that stale values show at once
// (NFR-005).
func (v *View) metrics(agentID string, containers []string) {
	for _, c := range containers {
		for _, id := range v.servers(agentID, c) {
			v.publishMetrics(context.Background(), id, agentID, c)
			v.publishRuntime(context.Background(), id)
		}
	}
}

func (v *View) publishMetrics(ctx context.Context, serverID, agentID, container string) {
	v.pub.Lock()
	defer v.pub.Unlock()
	m, ok := v.metricsOf(serverID, agentID, container)
	if !ok {
		return
	}
	admin := m
	v.Display(ctx).hideMetrics(&admin)
	v.bus.PublishMetrics(serverID, m, admin)
}

// FollowLogs implements events.AgentViews: the first viewer of a server
// starts logs.follow, the last one sends logs.stop (UI-009).
func (v *View) FollowLogs(ctx context.Context, serverID string) func() {
	agentID, container, ok := v.container(ctx, serverID)
	if !ok {
		return func() {}
	}
	v.mu.Lock()
	f := v.follows[serverID]
	if f == nil {
		f = &follow{agentID: agentID, container: container}
		v.follows[serverID] = f
	}
	f.viewers++
	first := f.viewers == 1
	v.mu.Unlock()
	if first {
		v.want(ctx, agentID, agentproto.TypeLogsFollow, container)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			v.mu.Lock()
			f.viewers--
			last := f.viewers == 0
			if last {
				delete(v.follows, serverID)
			}
			v.mu.Unlock()
			if last {
				v.want(ctx, agentID, agentproto.TypeLogsStop, container)
			}
		})
	}
}

// reconnected starts the follows of an agent again: its earlier session
// took them along (Design 1.5).
func (v *View) reconnected(agentID string) {
	v.mu.Lock()
	var containers []string
	for _, f := range v.follows {
		if f.agentID == agentID {
			containers = append(containers, f.container)
		}
	}
	v.mu.Unlock()
	for _, c := range containers {
		go v.order(context.Background(), agentID, agentproto.TypeLogsFollow, c)
	}
}

// logOrders is what is wanted of a container and what went out last.
type logOrders struct{ want, sent string }

// want asks for a log order. One goroutine per container sends them one
// after the other, so that a stop cannot overtake a follow; of orders that
// pile up only the last counts (#156).
func (v *View) want(ctx context.Context, agentID, typ, container string) {
	key := agentID + "/" + container
	v.mu.Lock()
	defer v.mu.Unlock()
	if o := v.orders[key]; o != nil {
		o.want = typ
		return
	}
	o := &logOrders{want: typ}
	v.orders[key] = o
	go func() {
		for {
			v.mu.Lock()
			next := o.want
			if next == o.sent {
				delete(v.orders, key)
				v.mu.Unlock()
				return
			}
			o.sent = next
			v.mu.Unlock()
			v.order(ctx, agentID, next, container)
		}
	}()
}

// order sends a log order; it outlives the subscription that caused it.
func (v *View) order(ctx context.Context, agentID, typ, container string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 15*time.Second)
	defer cancel()
	r, err := v.agents.Request(ctx, agentID, typ, agentproto.LogsFollow{Container: container})
	if err != nil || r.Code != agentproto.CodeOK {
		v.log.Info("log order not carried out", slog.String("agent_id", agentID), slog.String("type", typ),
			slog.String("container", container), slog.String("code", r.Code), slog.Any("err", err))
		return
	}
	code := logging.LogsFollowStart
	if typ == agentproto.TypeLogsStop {
		code = logging.LogsFollowStop
	}
	v.log.Info("container logs", logging.Event(code), slog.String("agent_id", agentID), slog.String("container", container))
}
