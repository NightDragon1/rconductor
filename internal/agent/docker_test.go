// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/events"
	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/NightDragon1/rconductor/internal/agentproto"
	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/logtest"
)

// fakeDocker answers like the daemon for a fixed set of containers and
// records every call that changes something.
type fakeDocker struct {
	mu      sync.Mutex
	items   []container.Summary
	actions []string
	logs    []byte
	tty     bool
	events  chan events.Message
	// since is the Since of the last log call; volumes and diskUsage serve
	// volumes.size.
	since     []string
	volumes   []volume.Volume
	diskUsage int
	// info answers Info, infoErr fails it.
	info    system.Info
	infoErr error
	// health is the healthcheck state Inspect reports, nil for none;
	// inspectErr fails Inspect.
	health     *container.Health
	inspectErr error
	// limits are the limits in the configuration of every container, nil
	// for none; finished is when it stopped last.
	limits   *container.HostConfig
	finished string
	// statsTime is how long one sample takes; busy and most count the
	// samples at the same time.
	statsTime  time.Duration
	busy, most int
}

func (f *fakeDocker) Info(context.Context, client.InfoOptions) (client.SystemInfoResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return client.SystemInfoResult{Info: f.info}, f.infoErr
}

func (f *fakeDocker) ContainerList(ctx context.Context, o client.ContainerListOptions) (client.ContainerListResult, error) {
	if err := ctx.Err(); err != nil {
		return client.ContainerListResult{}, err // a daemon that is not reachable
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []container.Summary
	for _, s := range f.items {
		ok := true
		for name := range o.Filters["name"] {
			ok = ok && "^"+s.Names[0]+"$" == name
		}
		for id := range o.Filters["id"] {
			ok = ok && s.ID == id
		}
		for st := range o.Filters["status"] {
			ok = ok && string(s.State) == st
		}
		// The fake ignores the label filter, so the agent's own check
		// is what keeps unlabeled containers out.
		if ok {
			out = append(out, s)
		}
	}
	return client.ContainerListResult{Items: out}, nil
}

func (f *fakeDocker) ContainerInspect(context.Context, string, client.ContainerInspectOptions) (client.ContainerInspectResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return client.ContainerInspectResult{Container: container.InspectResponse{
		Config: &container.Config{Tty: f.tty}, RestartCount: 2,
		State:      &container.State{StartedAt: "2026-11-03T10:00:00.5Z", FinishedAt: f.finished, Health: f.health},
		HostConfig: f.limits,
	}}, f.inspectErr
}

func (f *fakeDocker) record(a string) {
	f.mu.Lock()
	f.actions = append(f.actions, a)
	f.mu.Unlock()
}

func (f *fakeDocker) ContainerStart(_ context.Context, id string, _ client.ContainerStartOptions) (client.ContainerStartResult, error) {
	f.record("start " + id)
	return client.ContainerStartResult{}, nil
}

func (f *fakeDocker) ContainerStop(_ context.Context, id string, _ client.ContainerStopOptions) (client.ContainerStopResult, error) {
	f.record("stop " + id)
	return client.ContainerStopResult{}, nil
}

func (f *fakeDocker) ContainerRestart(_ context.Context, id string, _ client.ContainerRestartOptions) (client.ContainerRestartResult, error) {
	f.record("restart " + id)
	return client.ContainerRestartResult{}, nil
}

func (f *fakeDocker) ContainerStats(context.Context, string, client.ContainerStatsOptions) (client.ContainerStatsResult, error) {
	f.mu.Lock()
	f.busy++
	f.most = max(f.most, f.busy)
	f.mu.Unlock()
	time.Sleep(f.statsTime)
	f.mu.Lock()
	f.busy--
	f.mu.Unlock()
	b, _ := json.Marshal(sample())
	return client.ContainerStatsResult{Body: io.NopCloser(bytes.NewReader(b))}, nil
}

func (f *fakeDocker) ContainerLogs(_ context.Context, _ string, o client.ContainerLogsOptions) (client.ContainerLogsResult, error) {
	f.mu.Lock()
	f.since = append(f.since, o.Since)
	f.mu.Unlock()
	return io.NopCloser(bytes.NewReader(f.logs)), nil
}

func (f *fakeDocker) DiskUsage(_ context.Context, o client.DiskUsageOptions) (client.DiskUsageResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.diskUsage++
	if !o.Volumes {
		return client.DiskUsageResult{}, nil
	}
	return client.DiskUsageResult{Volumes: client.VolumesDiskUsage{Items: f.volumes}}, nil
}

func (f *fakeDocker) Events(ctx context.Context, _ client.EventsListOptions) client.EventsResult {
	errs := make(chan error)
	go func() { <-ctx.Done(); close(errs) }()
	return client.EventsResult{Messages: f.events, Err: errs}
}

func sample() container.StatsResponse {
	var st container.StatsResponse
	st.CPUStats.CPUUsage.TotalUsage, st.PreCPUStats.CPUUsage.TotalUsage = 3_000, 1_000
	st.CPUStats.SystemUsage, st.PreCPUStats.SystemUsage = 20_000, 10_000
	st.CPUStats.OnlineCPUs = 4
	st.MemoryStats.Usage, st.MemoryStats.Limit = 500, 2_000
	st.MemoryStats.Stats = map[string]uint64{"inactive_file": 100}
	st.Networks = map[string]container.NetworkStats{"eth0": {RxBytes: 10, TxBytes: 20}, "eth1": {RxBytes: 1, TxBytes: 2}}
	st.BlkioStats.IoServiceBytesRecursive = []container.BlkioStatEntry{{Op: "Read", Value: 7}, {Op: "write", Value: 9}, {Op: "Total", Value: 16}}
	return st
}

// mux frames a log stream like the daemon for containers without TTY.
func mux(stream byte, text string) []byte {
	h := make([]byte, 8)
	h[0] = stream
	binary.BigEndian.PutUint32(h[4:], uint32(len(text))) //nolint:gosec // test data
	return append(h, text...)
}

// recorder collects what the backend sends.
type recorder struct {
	mu   sync.Mutex
	msgs []agentproto.Envelope
}

func (r *recorder) Send(_ context.Context, typ, ref string, payload any) error {
	e, err := agentproto.New(typ, ref, payload)
	if err != nil {
		return err
	}
	r.mu.Lock()
	r.msgs = append(r.msgs, e)
	r.mu.Unlock()
	return nil
}

func (r *recorder) of(typ string) []agentproto.Envelope {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []agentproto.Envelope
	for _, e := range r.msgs {
		if e.Type == typ {
			out = append(out, e)
		}
	}
	return out
}

func newTestDocker(t *testing.T) (*Docker, *fakeDocker, *lockedBuf) {
	t.Helper()
	fd := &fakeDocker{events: make(chan events.Message, 4), items: []container.Summary{
		{ID: "id-mc", Names: []string{"/mc"}, Image: "itzg/minecraft-server", State: "running",
			Labels: map[string]string{"rconductor.manage": "true"},
			Ports:  []container.PortSummary{{PrivatePort: 25575, PublicPort: 25575, Type: "tcp"}},
			Mounts: []container.MountPoint{{Type: "volume", Name: "mc-data"}, {Type: "bind", Source: "/etc/hosts"}}},
		{ID: "id-db", Names: []string{"/db"}, Image: "postgres", State: "running", Labels: map[string]string{}},
		{ID: "id-other", Names: []string{"/other"}, Image: "x", State: "running", Labels: map[string]string{"rconductor.manage": "false"}},
		// The label of the test versions up to 0.9 allows nothing any more.
		{ID: "id-old", Names: []string{"/old"}, Image: "x", State: "running", Labels: map[string]string{"rcon.manage": "true"}},
	}}
	logs := &lockedBuf{}
	log := logging.New(logs, "agent", config.Log{Format: "json"}).Root()
	return newDocker(fd, config.Agent{LabelKey: "rconductor.manage", LabelValue: "true", DockerHost: "unix:///var/run/docker.sock"}, log), fd, logs
}

func order(t *testing.T, d *Docker, typ string, payload any) (agentproto.Result, *recorder) {
	t.Helper()
	e, err := agentproto.New(typ, "", payload)
	if err != nil {
		t.Fatal(err)
	}
	rec := &recorder{}
	d.Handle(context.Background(), e, rec)
	res := rec.of(agentproto.TypeResult)
	if len(res) != 1 || res[0].Ref != e.ID {
		t.Fatalf("%s: results %+v", typ, res)
	}
	r, _ := agentproto.Payload[agentproto.Result](res[0])
	return r, rec
}

// TestSnapshotOnlyLabeled covers AGT-002: only containers with the label
// appear, even when the daemon lists more.
func TestSnapshotOnlyLabeled(t *testing.T) {
	d, _, _ := newTestDocker(t)
	rec := &recorder{}
	if err := d.snapshot(context.Background(), rec); err != nil {
		t.Fatal(err)
	}
	snap, _ := agentproto.Payload[agentproto.Snapshot](rec.of(agentproto.TypeSnapshot)[0])
	if len(snap.Containers) != 1 {
		t.Fatalf("snapshot = %+v", snap)
	}
	c := snap.Containers[0]
	if c.Name != "mc" || c.State != "running" || len(c.Ports) != 1 || c.Ports[0].Private != 25575 ||
		len(c.Volumes) != 1 || c.Volumes[0] != "mc-data" || c.RestartCount != 2 || c.StartedAt.IsZero() {
		t.Errorf("container = %+v", c)
	}
}

// TestOrdersCheckedAgain covers AGT-002, AGT-004 and Design 1.6: an order
// for a container without the label is forbidden even when the panel sends
// it; names are checked; unknown orders are unsupported; the rate per
// container is bounded.
func TestOrdersCheckedAgain(t *testing.T) {
	d, fd, logs := newTestDocker(t)
	for _, name := range []string{"db", "other", "nope"} {
		if r, _ := order(t, d, agentproto.TypeContainerAction, agentproto.ContainerAction{Container: name, Action: "restart"}); r.Code != agentproto.CodeForbidden {
			t.Errorf("%s: %+v", name, r)
		}
	}
	logtest.Wait(t, logs, `"event":"agent.forbidden"`)
	for _, bad := range []agentproto.ContainerAction{{Container: "mc|db", Action: "restart"}, {Container: "", Action: "stop"}, {Container: "mc", Action: "remove"}} {
		if r, _ := order(t, d, agentproto.TypeContainerAction, bad); r.Code != agentproto.CodeInvalid {
			t.Errorf("%+v: %+v", bad, r)
		}
	}
	// version.detect and volumes.size exist since 1.1 (AGT-006, AGT-007).
	for _, typ := range []string{"container.exec", "container.create", "volume.remove"} {
		if r, _ := order(t, d, typ, map[string]string{"container": "mc"}); r.Code != agentproto.CodeUnsupported {
			t.Errorf("%s: %+v", typ, r)
		}
	}
	if len(fd.actions) != 0 {
		t.Fatalf("docker called: %v", fd.actions)
	}

	for i, action := range []string{"restart", "stop", "start", "restart"} {
		r, _ := order(t, d, agentproto.TypeContainerAction, agentproto.ContainerAction{Container: "mc", Action: action})
		want := agentproto.CodeOK
		if i == 3 {
			want = agentproto.CodeRateLimited
		}
		if r.Code != want {
			t.Errorf("order %d (%s): %+v, want %s", i, action, r, want)
		}
	}
	if strings.Join(fd.actions, ",") != "restart id-mc,stop id-mc,start id-mc" {
		t.Errorf("actions = %v", fd.actions)
	}
	if logtest.WaitCount(t, logs, `"event":"docker.action"`, 3) != 3 {
		t.Errorf("docker.action events:\n%s", logs.String())
	}
}

// TestLogsTail covers the log part of AGT-003 with SEC-007: the stream is
// demultiplexed, cleaned and bounded.
func TestLogsTail(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	fd.logs = append(mux(1, "line 1\n\x1b[31mline 2\n"), mux(2, "error line\n")...)
	r, rec := order(t, d, agentproto.TypeLogsTail, agentproto.LogsTail{Container: "mc", Lines: 50})
	if r.Code != agentproto.CodeOK {
		t.Fatalf("result = %+v", r)
	}
	ll, _ := agentproto.Payload[agentproto.LogLines](rec.of(agentproto.TypeLogLines)[0])
	if strings.Join(ll.Lines, "|") != "line 1|[31mline 2|error line" || ll.Truncated {
		t.Errorf("lines = %q %v", ll.Lines, ll.Truncated)
	}
	if r, _ := order(t, d, agentproto.TypeLogsTail, agentproto.LogsTail{Container: "db", Lines: 5}); r.Code != agentproto.CodeForbidden {
		t.Errorf("logs of an unlabeled container: %+v", r)
	}
	var many strings.Builder
	for range 700 {
		many.WriteString("x\n")
	}
	fd.tty, fd.logs = true, []byte(many.String())
	d.limiter = newOrderLimiter(100, 100)
	_, rec = order(t, d, agentproto.TypeLogsTail, agentproto.LogsTail{Container: "mc", Lines: 10000})
	ll, _ = agentproto.Payload[agentproto.LogLines](rec.of(agentproto.TypeLogLines)[0])
	if len(ll.Lines) != agentproto.MaxLogLines || !ll.Truncated {
		t.Errorf("bounded lines: %d %v", len(ll.Lines), ll.Truncated)
	}
}

// TestFollowLogs covers UI-009 on the agent: logs.follow streams lines,
// logs.stop ends it (logs.follow.start and logs.follow.stop).
func TestFollowLogs(t *testing.T) {
	d, fd, logs := newTestDocker(t)
	fd.tty, fd.logs = true, []byte("one\ntwo\n")
	e, _ := agentproto.New(agentproto.TypeLogsFollow, "", agentproto.LogsFollow{Container: "mc"})
	rec := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	d.Handle(ctx, e, rec)
	waitFor(t, "lines", func() bool { return len(rec.of(agentproto.TypeLogLines)) > 0 })
	ll, _ := agentproto.Payload[agentproto.LogLines](rec.of(agentproto.TypeLogLines)[0])
	if strings.Join(ll.Lines, ",") != "one,two" || rec.of(agentproto.TypeLogLines)[0].Ref != e.ID {
		t.Errorf("follow = %+v", ll)
	}
	stop, _ := agentproto.New(agentproto.TypeLogsStop, "", agentproto.LogsFollow{Container: "mc"})
	d.Handle(ctx, stop, rec)
	for _, ev := range []string{"logs.follow.start", "logs.follow.stop"} {
		logtest.Wait(t, logs, `"event":"`+ev+`"`)
	}
}

func TestMetrics(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	fd.limits = &container.HostConfig{Resources: container.Resources{Memory: 2000}}
	m, err := d.collect(context.Background())
	if err != nil || len(m.Containers) != 1 {
		t.Fatalf("metrics = %+v %v", m, err)
	}
	got := m.Containers[0]
	want := agentproto.Metric{Name: "mc", CPUPercent: 80, MemBytes: 400, MemLimit: 2000, NetRx: 11, NetTx: 22, BlkRead: 7, BlkWrite: 9}
	if got != want {
		t.Errorf("metric = %+v, want %+v", got, want)
	}
}

// TestEvents: a status change of an allowed container is forwarded; a
// container that left the label set is reported gone; others never.
func TestEvents(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	d.metrics = time.Hour
	rec := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx, rec) }()
	fd.events <- events.Message{Type: "container", Action: "die", Actor: events.Actor{ID: "id-mc", Attributes: map[string]string{"name": "mc"}}}
	fd.events <- events.Message{Type: "container", Action: "exec_start", Actor: events.Actor{ID: "id-mc"}}
	fd.events <- events.Message{Type: "container", Action: "destroy", Actor: events.Actor{ID: "id-gone", Attributes: map[string]string{"name": "old"}}}
	waitFor(t, "events", func() bool { return len(rec.of(agentproto.TypeContainerEvent)) == 2 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	evs := rec.of(agentproto.TypeContainerEvent)
	first, _ := agentproto.Payload[agentproto.ContainerEvent](evs[0])
	second, _ := agentproto.Payload[agentproto.ContainerEvent](evs[1])
	if first.Container.Name != "mc" || first.Gone || second.Container.Name != "old" || !second.Gone {
		t.Errorf("events = %+v %+v", first, second)
	}
	if len(rec.of(agentproto.TypeSnapshot)) != 1 {
		t.Error("no snapshot first")
	}
}

// TestK3FollowOutsideTheOrderLimit covers #155: switching between console
// and logs does not use up the actions of a container.
func TestK3FollowOutsideTheOrderLimit(t *testing.T) {
	d, _, _ := newTestDocker(t)
	for i := range 6 {
		r, _ := order(t, d, agentproto.TypeLogsFollow, agentproto.LogsFollow{Container: "mc"})
		if r.Code != agentproto.CodeOK {
			t.Fatalf("follow %d = %s", i, r.Code)
		}
		if r, _ := order(t, d, agentproto.TypeLogsStop, agentproto.LogsFollow{Container: "mc"}); r.Code != agentproto.CodeOK {
			t.Fatalf("stop %d = %s", i, r.Code)
		}
	}
}

// TestC4FollowHasItsOwnLimit: switching often stays free of the actions but
// does not go without bound.
func TestC4FollowHasItsOwnLimit(t *testing.T) {
	d, _, _ := newTestDocker(t)
	follow := func() string {
		r, _ := order(t, d, agentproto.TypeLogsFollow, agentproto.LogsFollow{Container: "mc"})
		_, _ = order(t, d, agentproto.TypeLogsStop, agentproto.LogsFollow{Container: "mc"})
		return r.Code
	}
	for i := range 20 {
		if code := follow(); code != agentproto.CodeOK {
			t.Fatalf("follow %d = %s", i, code)
		}
	}
	if code := follow(); code != agentproto.CodeRateLimited {
		t.Errorf("follow over the burst = %s", code)
	}
}

// stallingSender holds a send until told, then notes whether its context
// still stood.
type stallingSender struct {
	entered, release chan struct{}
	err              chan error
}

func (s *stallingSender) Send(ctx context.Context, _, _ string, _ any) error {
	s.entered <- struct{}{}
	<-s.release
	s.err <- ctx.Err()
	return nil
}

// stringStream is a log stream that ends when closed.
type stringStream struct {
	io.Reader
	done chan struct{}
}

func (s stringStream) Close() error { close(s.done); return nil }

// TestLogsStopDuringASendKeepsTheSession: a stop that comes while lines are
// on their way must not cancel the write. coder/websocket closes the whole
// connection when the context of a write ends during it, so the send must
// not run under the context of the follow, or the agent loses the panel.
func TestLogsStopDuringASendKeepsTheSession(t *testing.T) {
	d, _, _ := newTestDocker(t)
	session, end := context.WithCancel(context.Background())
	defer end()
	fctx, cancel := context.WithCancel(session)
	d.mu.Lock()
	d.follows["mc"] = cancel
	d.mu.Unlock()
	pr, pw := io.Pipe()
	s := &stallingSender{entered: make(chan struct{}), release: make(chan struct{}), err: make(chan error, 1)}
	go d.pump(fctx, session, stringStream{Reader: pr, done: make(chan struct{})}, "mc", "ref", s)
	go func() { _, _ = io.WriteString(pw, "a line\n") }()
	<-s.entered
	d.stopFollow("mc")
	close(s.release)
	if err := <-s.err; err != nil {
		t.Errorf("the send lost its context: %v", err)
	}
	_ = pw.Close()
}

// TestVersionDetect covers AGT-006 and SEC-003 on the agent: the match of
// the profile's pattern goes back, never a log line; the search starts at
// the container start or at the panel's last attempt, whichever is later;
// it reads at most the bounded part of the log; bad patterns and
// unlabeled containers are refused.
func TestVersionDetect(t *testing.T) {
	d, fd, logs := newTestDocker(t)
	d.limiter = newOrderLimiter(100, 100)
	fd.tty, fd.logs = true, []byte("[init] secret=hunter2\nStarting minecraft server version 1.21.4\nDone\n")
	pat := "Starting minecraft server version (\\S+)"
	r, rec := order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: pat})
	if r.Code != agentproto.CodeOK {
		t.Fatalf("result = %+v", r)
	}
	found := rec.of(agentproto.TypeVersionFound)
	if len(found) != 1 {
		t.Fatalf("answers = %+v", rec.msgs)
	}
	v, _ := agentproto.Payload[agentproto.VersionFound](found[0])
	if v.Version != "1.21.4" || v.Container != "mc" {
		t.Errorf("found = %+v", v)
	}
	if strings.Contains(string(found[0].Payload), "hunter2") || strings.Contains(logs.String(), "hunter2") ||
		len(rec.of(agentproto.TypeLogLines)) != 0 {
		t.Error("a log line left the agent")
	}
	// The container started at 10:00:00.5; an earlier Since counts from
	// the start, a later one from itself.
	order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: pat,
		Since: time.Date(2026, 11, 3, 9, 0, 0, 0, time.UTC)})
	order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: pat,
		Since: time.Date(2026, 11, 3, 11, 0, 0, 0, time.UTC)})
	fd.mu.Lock()
	since := slices.Clone(fd.since)
	fd.mu.Unlock()
	if want := []string{"2026-11-03T10:00:00.5Z", "2026-11-03T10:00:00.5Z", "2026-11-03T11:00:00Z"}; !slices.Equal(since, want) {
		t.Errorf("since = %v, want %v", since, want)
	}

	// No match: an empty answer, no error.
	fd.logs = []byte("nothing here\n")
	r, rec = order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: pat})
	v, _ = agentproto.Payload[agentproto.VersionFound](rec.of(agentproto.TypeVersionFound)[0])
	if r.Code != agentproto.CodeOK || v.Version != "" {
		t.Errorf("no match: %+v %+v", r, v)
	}
	// Bounded: a match after the first MaxVersionLines lines or beyond
	// MaxVersionBytes is not seen; a long match is cut.
	var many strings.Builder
	for range agentproto.MaxVersionLines {
		many.WriteString("x\n")
	}
	fd.logs = []byte(many.String() + "Starting minecraft server version late\n")
	_, rec = order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: pat})
	if v, _ = agentproto.Payload[agentproto.VersionFound](rec.of(agentproto.TypeVersionFound)[0]); v.Version != "" {
		t.Errorf("match beyond the line limit: %q", v.Version)
	}
	fd.logs = []byte(strings.Repeat("y", agentproto.MaxVersionBytes) + "\nStarting minecraft server version late\n")
	_, rec = order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: pat})
	if v, _ = agentproto.Payload[agentproto.VersionFound](rec.of(agentproto.TypeVersionFound)[0]); v.Version != "" {
		t.Errorf("match beyond the byte limit: %q", v.Version)
	}
	fd.logs = []byte("Starting minecraft server version " + strings.Repeat("9", 1000) + "\u202e\n")
	_, rec = order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: pat})
	if v, _ = agentproto.Payload[agentproto.VersionFound](rec.of(agentproto.TypeVersionFound)[0]); len(v.Version) > agentproto.MaxVersion || strings.ContainsRune(v.Version, '\u202e') {
		t.Errorf("long match not bounded: %d bytes", len(v.Version))
	}

	for _, bad := range []string{"", "no group", "(unclosed", strings.Repeat("a", agentproto.MaxVersionPattern+1) + "(x)"} {
		if r, _ := order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "mc", Pattern: bad}); r.Code != agentproto.CodeInvalid {
			t.Errorf("pattern %.20q: %+v", bad, r)
		}
	}
	if r, _ := order(t, d, agentproto.TypeVersionDetect, agentproto.VersionDetect{Container: "db", Pattern: pat}); r.Code != agentproto.CodeForbidden {
		t.Errorf("unlabeled container: %+v", r)
	}
}

// TestVolumeSizes covers AGT-007 on the agent: one call to Docker gives
// the sizes of the volumes of allowed containers only; unknown sizes are
// -1.
func TestVolumeSizes(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	fd.volumes = []volume.Volume{
		{Name: "mc-data", UsageData: &volume.UsageData{Size: 1 << 30, RefCount: 1}},
		{Name: "db-data", UsageData: &volume.UsageData{Size: 5, RefCount: 1}},
	}
	r, rec := order(t, d, agentproto.TypeVolumesSize, agentproto.VolumesSize{})
	if r.Code != agentproto.CodeOK {
		t.Fatalf("result = %+v", r)
	}
	s, _ := agentproto.Payload[agentproto.VolumeSizes](rec.of(agentproto.TypeVolumeSizes)[0])
	if len(s.Volumes) != 1 || s.Volumes[0] != (agentproto.VolumeSize{Name: "mc-data", Bytes: 1 << 30}) {
		t.Errorf("sizes = %+v", s.Volumes)
	}
	fd.volumes[0].UsageData = nil
	_, rec = order(t, d, agentproto.TypeVolumesSize, agentproto.VolumesSize{})
	s, _ = agentproto.Payload[agentproto.VolumeSizes](rec.of(agentproto.TypeVolumeSizes)[0])
	if len(s.Volumes) != 1 || s.Volumes[0].Bytes != -1 {
		t.Errorf("unknown size = %+v", s.Volumes)
	}
	fd.mu.Lock()
	defer fd.mu.Unlock()
	if fd.diskUsage != 2 {
		t.Errorf("disk usage calls = %d, want one per order", fd.diskUsage)
	}
}

// TestAnswersOnlyOnRequest covers AGT-013 for the new answers of 1.1:
// version.found and volume.sizes come only as the answer to the panel's
// order, with its ID as ref, never from the agent's own loop. A panel 1.0
// knows neither type and would end the session on an unasked one.
func TestAnswersOnlyOnRequest(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	d.metrics = 10 * time.Millisecond
	fd.tty, fd.logs = true, []byte("Starting minecraft server version 1.21.4\n")
	fd.volumes = []volume.Volume{{Name: "mc-data", UsageData: &volume.UsageData{Size: 1}}}
	rec := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx, rec) }()
	fd.events <- events.Message{Type: "container", Action: "start", Actor: events.Actor{ID: "id-mc", Attributes: map[string]string{"name": "mc"}}}
	waitFor(t, "loop output", func() bool {
		return len(rec.of(agentproto.TypeContainerEvent)) == 1 && len(rec.of(agentproto.TypeMetrics)) >= 3
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n := len(rec.of(agentproto.TypeVersionFound)) + len(rec.of(agentproto.TypeVolumeSizes)); n != 0 {
		t.Fatalf("the loop sent %d answers without an order", n)
	}

	d.limiter = newOrderLimiter(100, 100)
	for _, o := range []struct {
		typ, answer string
		payload     any
	}{
		{agentproto.TypeVersionDetect, agentproto.TypeVersionFound, agentproto.VersionDetect{Container: "mc", Pattern: `version (\S+)`}},
		{agentproto.TypeVolumesSize, agentproto.TypeVolumeSizes, agentproto.VolumesSize{}},
	} {
		e, err := agentproto.New(o.typ, "", o.payload)
		if err != nil {
			t.Fatal(err)
		}
		rec := &recorder{}
		d.Handle(context.Background(), e, rec)
		answers := rec.of(o.answer)
		if len(answers) != 1 || answers[0].Ref != e.ID {
			t.Errorf("%s: answers %+v, want one with ref %s", o.typ, answers, e.ID)
		}
	}
}

// TestDockerHost covers AGT-014: the agent names the host as the daemon
// does, the address only where the daemon has one; a daemon without either
// or one that fails gives no host, and that is no error.
func TestDockerHost(t *testing.T) {
	for name, tc := range map[string]struct {
		info system.Info
		err  error
		want *agentproto.DockerHost
	}{
		"name and swarm address": {info: system.Info{Name: "nas", Swarm: swarm.Info{NodeAddr: "192.168.1.5"}},
			want: &agentproto.DockerHost{Name: "nas", IP: "192.168.1.5"}},
		"name only":    {info: system.Info{Name: "nas"}, want: &agentproto.DockerHost{Name: "nas"}},
		"cleaned":      {info: system.Info{Name: "n\u202eas", Swarm: swarm.Info{NodeAddr: "no ip"}}, want: &agentproto.DockerHost{Name: "nas"}},
		"nothing":      {info: system.Info{}},
		"daemon fails": {info: system.Info{Name: "nas"}, err: errors.New("down")},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeDocker{info: tc.info, infoErr: tc.err}
			d := newDocker(f, config.Agent{}, slog.New(slog.DiscardHandler))
			got := d.Host(context.Background())
			if (got == nil) != (tc.want == nil) || got != nil && *got != *tc.want {
				t.Errorf("host = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestSelfLogs covers D-091: the agent gives the logs of its own container
// without the label, and nothing else: no action and no version search on
// it, other unlabeled containers stay forbidden, and outside a container
// there is no own container.
func TestSelfLogs(t *testing.T) {
	d, fd, _ := newTestDocker(t)
	if r, _ := order(t, d, agentproto.TypeLogsTail, agentproto.LogsTail{Container: agentproto.SelfContainer, Lines: 5}); r.Code != agentproto.CodeForbidden ||
		slices.Contains(d.Capabilities(), agentproto.CapSelfLogs) {
		t.Errorf("outside a container: %+v %v", r, d.Capabilities())
	}
	d.selfID = "id-db" // the agent's container carries no label
	fd.logs = mux(1, "agent started\n")
	r, rec := order(t, d, agentproto.TypeLogsTail, agentproto.LogsTail{Container: agentproto.SelfContainer, Lines: 5})
	ll, _ := agentproto.Payload[agentproto.LogLines](rec.of(agentproto.TypeLogLines)[0])
	if r.Code != agentproto.CodeOK || strings.Join(ll.Lines, "|") != "agent started" || !slices.Contains(d.Capabilities(), agentproto.CapSelfLogs) {
		t.Errorf("own logs: %+v %q", r, ll.Lines)
	}
	if r, _ := order(t, d, agentproto.TypeLogsStop, agentproto.LogsFollow{Container: agentproto.SelfContainer}); r.Code != agentproto.CodeOK {
		t.Errorf("logs.stop: %+v", r)
	}
	for typ, payload := range map[string]any{
		agentproto.TypeContainerAction: agentproto.ContainerAction{Container: agentproto.SelfContainer, Action: "restart"},
		agentproto.TypeVersionDetect:   agentproto.VersionDetect{Container: agentproto.SelfContainer, Pattern: "x"},
	} {
		if r, _ := order(t, d, typ, payload); r.Code != agentproto.CodeInvalid {
			t.Errorf("%s on the own container: %+v", typ, r)
		}
	}
	if r, _ := order(t, d, agentproto.TypeLogsTail, agentproto.LogsTail{Container: "db", Lines: 5}); r.Code != agentproto.CodeForbidden {
		t.Errorf("the own container by name: %+v", r)
	}
	if len(fd.actions) != 0 {
		t.Errorf("docker called: %v", fd.actions)
	}
}

// TestOwnContainerID reads the ID from the mounts of a container; outside
// one it is empty.
func TestOwnContainerID(t *testing.T) {
	dir := t.TempDir()
	id := strings.Repeat("ab12", 16)
	in := filepath.Join(dir, "in")
	_ = os.WriteFile(in, []byte("1 2 0:1 / / rw - overlay overlay rw\n3 1 8:1 /var/lib/docker/containers/"+id+"/hostname /etc/hostname rw - ext4 /dev/sda1 rw\n"), 0o600)
	out := filepath.Join(dir, "out")
	_ = os.WriteFile(out, []byte("1 2 0:1 / / rw - ext4 /dev/sda1 rw\n"), 0o600)
	if got := ownContainerID(in); got != id {
		t.Errorf("in a container: %q", got)
	}
	if got := ownContainerID(out) + ownContainerID(filepath.Join(dir, "none")); got != "" {
		t.Errorf("outside: %q", got)
	}
}

// TestHealth covers UI-021 and UI-011: the agent reports the result of a
// Docker healthcheck, nothing without one, and forwards health changes.
func TestHealth(t *testing.T) {
	for name, tc := range map[string]struct {
		health *container.Health
		want   string
	}{
		"no healthcheck": {nil, ""},
		"none":           {&container.Health{Status: container.NoHealthcheck}, ""},
		"starting":       {&container.Health{Status: container.Starting}, "starting"},
		"healthy":        {&container.Health{Status: container.Healthy}, "healthy"},
		"unhealthy":      {&container.Health{Status: container.Unhealthy}, "unhealthy"},
		"unknown value":  {&container.Health{Status: "sick\u202e"}, ""},
	} {
		d, fd, _ := newTestDocker(t)
		fd.health = tc.health
		rec := &recorder{}
		if err := d.snapshot(context.Background(), rec); err != nil {
			t.Fatal(err)
		}
		snap, _ := agentproto.Payload[agentproto.Snapshot](rec.of(agentproto.TypeSnapshot)[0])
		if got := snap.Containers[0].Health; got != tc.want || snap.Containers[0].State != "running" {
			t.Errorf("%s: health %q state %q, want %q running", name, got, snap.Containers[0].State, tc.want)
		}
	}

	d, fd, _ := newTestDocker(t)
	fd.health = &container.Health{Status: container.Unhealthy}
	d.metrics = time.Hour
	rec := &recorder{}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.Run(ctx, rec) }()
	fd.events <- events.Message{Type: "container", Action: events.ActionHealthStatusUnhealthy, Actor: events.Actor{ID: "id-mc", Attributes: map[string]string{"name": "mc"}}}
	waitFor(t, "health event", func() bool { return len(rec.of(agentproto.TypeContainerEvent)) == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	ev, _ := agentproto.Payload[agentproto.ContainerEvent](rec.of(agentproto.TypeContainerEvent)[0])
	if ev.Container.Health != "unhealthy" || ev.Gone {
		t.Errorf("event = %+v", ev)
	}

	// Without the inspect the health comes from the event; a value outside
	// the known ones does not (other values never pass the action filter).
	for action, want := range map[events.Action]string{
		events.ActionHealthStatusHealthy:   "healthy",
		events.ActionHealthStatusUnhealthy: "unhealthy",
		events.ActionHealthStatusRunning:   "",
	} {
		d, fd, _ := newTestDocker(t)
		d.metrics = time.Hour
		rec := &recorder{}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() { done <- d.Run(ctx, rec) }()
		waitFor(t, "snapshot", func() bool { return len(rec.of(agentproto.TypeSnapshot)) == 1 })
		fd.mu.Lock()
		fd.inspectErr = errors.New("inspect timed out")
		fd.mu.Unlock()
		fd.events <- events.Message{Type: "container", Action: action, Actor: events.Actor{ID: "id-mc", Attributes: map[string]string{"name": "mc"}}}
		waitFor(t, "health event", func() bool { return len(rec.of(agentproto.TypeContainerEvent)) == 1 })
		cancel()
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		ev, _ := agentproto.Payload[agentproto.ContainerEvent](rec.of(agentproto.TypeContainerEvent)[0])
		if ev.Container.Health != want {
			t.Errorf("%s without inspect: health %q, want %q", action, ev.Container.Health, want)
		}
	}
}
