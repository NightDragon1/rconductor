// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package agentproto is the protocol between panel and agent (Design 1):
// one JSON envelope for all messages over a WebSocket on the agent port.
// Panel and agent share these types; each side treats what the other
// sends as foreign data and checks it here before use (SEC-006, SEC-007).
package agentproto

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/buildinfo"
	"github.com/NightDragon1/rconductor/internal/foreign"
)

// Message types (Design 1.5).
const (
	TypeHello           = "hello"
	TypeWelcome         = "welcome"
	TypeReject          = "reject"
	TypeSnapshot        = "snapshot"
	TypeContainerEvent  = "container.event"
	TypeMetrics         = "metrics"
	TypeContainerAction = "container.action"
	TypeLogsTail        = "logs.tail"
	TypeLogsFollow      = "logs.follow"
	TypeLogsStop        = "logs.stop"
	TypeLogLines        = "log.lines"
	TypeVersionDetect   = "version.detect"
	TypeVolumesSize     = "volumes.size"
	// TypeVersionFound and TypeVolumeSizes answer version.detect and
	// volumes.size before their result, like log.lines answers logs.tail
	// (AGT-006, AGT-007).
	TypeVersionFound = "version.found"
	TypeVolumeSizes  = "volume.sizes"
	TypeResult       = "result"
	TypeRevoked      = "revoked"
)

// FromAgent and FromPanel list the types each side may send.
var (
	FromAgent = []string{TypeHello, TypeSnapshot, TypeContainerEvent, TypeMetrics, TypeLogLines,
		TypeVersionFound, TypeVolumeSizes, TypeResult}
	FromPanel = []string{TypeWelcome, TypeReject, TypeContainerAction, TypeLogsTail, TypeLogsFollow, TypeLogsStop,
		TypeVersionDetect, TypeVolumesSize, TypeRevoked}
)

// Result codes (Design 1.5).
const (
	CodeOK          = "ok"
	CodeForbidden   = "forbidden"
	CodeNotFound    = "not_found"
	CodeInvalid     = "invalid"
	CodeTimeout     = "timeout"
	CodeUnsupported = "unsupported"
	// CodeRateLimited and CodeError come with revision 2.3 candidate 2:
	// orders over the rate per container, and Docker refusing an action.
	CodeRateLimited = "rate_limited"
	CodeError       = "error"
)

// Reject reasons (Design 1.3); pending answers a fingerprint pairing that
// waits for the RCON admin (revision 2.3 candidate 4).
const (
	RejectVersion = "version"
	RejectRevoked = "revoked"
	RejectUnknown = "unknown"
	RejectPending = "pending"
	RejectInvalid = "invalid"
)

// Capabilities a release-1 agent reports in hello (Design 1.4).
const (
	CapContainerAction = "container.action"
	CapLogs            = "logs"
	CapMetrics         = "metrics"
	CapRestartInfo     = "restart_info"
	// CapVersionDetect and CapVolumesSize come with 1.1 (AGT-006,
	// AGT-007); an agent 1.0 does not report them.
	CapVersionDetect = "version.detect"
	CapVolumesSize   = "volumes.size"
	// CapSelfLogs comes with 1.2 (D-091): logs.tail and logs.follow for
	// SelfContainer read the agent's own container.
	CapSelfLogs = "logs.self"
	// CapHostMetrics comes with 1.5 (AGT-018): metrics carry the load of
	// the host.
	CapHostMetrics = "host.metrics"
)

// SelfContainer names the agent's own container in logs.tail, logs.follow
// and logs.stop (D-091); no Docker name starts with "@", and every other
// order refuses it.
const SelfContainer = "@self"

// NeededCapability names the capability an agent must report for a
// message type, an order to it or data from it; empty when every agent of
// the major version handles it (AGT-013).
func NeededCapability(typ string) string {
	switch typ {
	case TypeContainerAction:
		return CapContainerAction
	case TypeLogsTail, TypeLogsFollow:
		return CapLogs
	case TypeMetrics:
		return CapMetrics
	case TypeVersionDetect, TypeVersionFound:
		return CapVersionDetect
	case TypeVolumesSize, TypeVolumeSizes:
		return CapVolumesSize
	}
	return ""
}

// Limits (SEC-007, revision 2.3 candidate 2).
const (
	MaxAgentMessage = 1 << 20  // from the agent; above it the panel disconnects
	MaxHelloMessage = 16 << 10 // from the agent until welcome (revision 2.3 no. 13)
	MaxPanelMessage = 64 << 10 // orders from the panel
	MaxLogLines     = 500
	MaxLogBytes     = 512 << 10
	MaxLogLine      = 8 << 10
	MaxContainers   = 1000
	maxName         = 255
	maxCores        = 1 << 16
)

// Envelope is the frame of every message: id is unique per message, ref
// names the id of the order an answer belongs to.
type Envelope struct {
	Type    string          `json:"type"`
	ID      string          `json:"id"`
	Ref     string          `json:"ref,omitempty"`
	TS      time.Time       `json:"ts"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// Hello opens a session. AgentID is empty before the first pairing; Token
// carries the secret of a pairing token (way A), never logged.
type Hello struct {
	AgentID      string   `json:"agent_id,omitempty"`
	Name         string   `json:"name"`
	Version      string   `json:"version"`
	Backend      string   `json:"backend"`
	Capabilities []string `json:"capabilities"`
	Token        string   `json:"token,omitempty"`
	// DockerHost is the host of the Docker daemon as the daemon names it
	// (AGT-014); a panel before 1.2 ignores it.
	DockerHost *DockerHost `json:"docker_host,omitempty"`
}

// DockerHost is the name and address of the host the Docker daemon runs
// on, each empty when the daemon does not give it (AGT-014).
type DockerHost struct {
	Name string `json:"name,omitempty"`
	IP   string `json:"ip,omitempty"`
}

// MaxHostName bounds the host name, the length of a DNS name.
const MaxHostName = 253

// Clean bounds the name and keeps the address only when HostAddr takes it
// (SEC-006).
func (d *DockerHost) Clean() {
	d.Name = foreign.Name(d.Name, MaxHostName)
	d.IP, _ = HostAddr(d.IP)
}

// HostAddr is s as the address of a host, without a zone, which would be
// free text; false for anything else and for addresses no other host can
// reach: loopback, link-local, unspecified, 0.0.0.0/8, multicast and the
// broadcast address (D-084).
func HostAddr(s string) (string, bool) {
	a, err := netip.ParseAddr(s)
	if err != nil {
		return "", false
	}
	a = a.Unmap().WithZone("")
	if a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsLinkLocalMulticast() || a.IsUnspecified() || a.IsMulticast() ||
		a.Is4() && (a.As4()[0] == 0 || a == netip.AddrFrom4([4]byte{255, 255, 255, 255})) {
		return "", false
	}
	return a.String(), true
}

// Welcome accepts the agent and names its ID.
type Welcome struct {
	AgentID string `json:"agent_id"`
}

// Reject refuses the agent with a reason.
type Reject struct {
	Reason  string `json:"reason"`
	Message string `json:"message,omitempty"`
}

// Port is a published port of a container.
type Port struct {
	Private int    `json:"private"`
	Public  int    `json:"public,omitempty"`
	Proto   string `json:"proto"`
}

// Container is a container the label allows.
type Container struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Image     string    `json:"image"`
	State     string    `json:"state"`
	StartedAt time.Time `json:"started_at,omitzero"`
	// FinishedAt is when the container stopped last, missing when it never
	// did; CPUCores is the CPU it may use, its limit or every core of the
	// host. Both are new within major version 1 (SRV-009, UI-030); an agent
	// before 1.5 does not send them.
	FinishedAt time.Time `json:"finished_at,omitzero"`
	CPUCores   float64   `json:"cpu_cores,omitempty"`
	// RestartCount counts restarts by the restart policy; with StartedAt
	// it is new within major version 1 (capability restart_info, revision
	// 2.4 candidate 2).
	RestartCount int `json:"restart_count,omitempty"`
	// Health is the result of the container's Docker healthcheck:
	// starting, healthy or unhealthy; empty without a healthcheck. New
	// within major version 1: an agent that does not send it leaves the
	// state alone (UI-021, UI-011).
	Health  string   `json:"health,omitempty"`
	Ports   []Port   `json:"ports,omitempty"`
	Volumes []string `json:"volumes,omitempty"`
}

// Snapshot lists all allowed containers.
type Snapshot struct {
	Containers []Container `json:"containers"`
}

// ContainerEvent is a status change; Gone means the container left the
// set of allowed containers.
type ContainerEvent struct {
	Container Container `json:"container"`
	Gone      bool      `json:"gone,omitempty"`
}

// Metric holds the usage of one container. MemLimit is its configured
// limit since 1.5, 0 without one; an agent before sends the memory of the
// host then.
type Metric struct {
	Name       string  `json:"name"`
	CPUPercent float64 `json:"cpu_percent"`
	MemBytes   uint64  `json:"mem_bytes"`
	MemLimit   uint64  `json:"mem_limit"`
	NetRx      uint64  `json:"net_rx"`
	NetTx      uint64  `json:"net_tx"`
	BlkRead    uint64  `json:"blk_read"`
	BlkWrite   uint64  `json:"blk_write"`
}

// Metrics holds the usage of all allowed containers, every 10 s. Host is
// new within major version 1 (capability host.metrics): it is missing when
// the Docker daemon runs on another machine than the agent.
type Metrics struct {
	Containers []Metric    `json:"containers"`
	Host       *HostMetric `json:"host,omitempty"`
}

// HostMetric is the load of the host, these three values and nothing else
// (AGT-018, AGT-004): CPU in percent over all cores, memory in bytes.
type HostMetric struct {
	CPUPercent float64 `json:"cpu_percent"`
	MemBytes   int64   `json:"mem_bytes"`
	MemTotal   int64   `json:"mem_total"`
}

// Plausible reports whether the values can be the load of a host; the
// panel drops all three otherwise (SEC-006).
func (h HostMetric) Plausible() bool {
	return h.CPUPercent >= 0 && h.CPUPercent <= 100 && h.MemTotal > 0 && h.MemBytes >= 0 && h.MemBytes <= h.MemTotal
}

// Actions of container.action.
const (
	ActionStart   = "start"
	ActionStop    = "stop"
	ActionRestart = "restart"
)

// ContainerAction orders start, stop or restart.
type ContainerAction struct {
	Container string `json:"container"`
	Action    string `json:"action"`
}

// LogsTail asks for the last lines of a container.
type LogsTail struct {
	Container string `json:"container"`
	Lines     int    `json:"lines"`
}

// LogsFollow starts or (logs.stop) ends the live logs of a container.
type LogsFollow struct {
	Container string `json:"container"`
}

// LogLines carries log lines of a container.
type LogLines struct {
	Container string   `json:"container"`
	Lines     []string `json:"lines"`
	Truncated bool     `json:"truncated,omitempty"`
}

// Bounds of the version search (AGT-006, SEC-003): one attempt reads at
// most this many lines and bytes of the log; the match is cut to
// MaxVersion bytes.
const (
	MaxVersionPattern = 512
	MaxVersionLines   = 1000
	MaxVersionBytes   = 1 << 20
	MaxVersion        = 64
	MaxVolumes        = 1000
)

// VersionDetect asks the agent to search the logs of a container for the
// profile's version pattern, from Since on, never before the start of the
// container (AGT-006, D-009).
type VersionDetect struct {
	Container string    `json:"container"`
	Pattern   string    `json:"pattern"`
	Since     time.Time `json:"since,omitzero"`
}

// VersionFound carries only the match of the pattern, no log line
// (AGT-006); an empty Version means no match in this attempt.
type VersionFound struct {
	Container string `json:"container"`
	Version   string `json:"version,omitempty"`
}

// Clean bounds the foreign version (SEC-006).
func (v *VersionFound) Clean() {
	v.Container = foreign.Name(v.Container, maxName)
	v.Version = foreign.Name(v.Version, MaxVersion)
}

// VolumesSize asks for the used size of the volumes of all allowed
// containers, in one call to Docker (AGT-007).
type VolumesSize struct{}

// VolumeSize is the used size of one volume; Bytes is -1 when Docker does
// not know it (another volume driver).
type VolumeSize struct {
	Name  string `json:"name"`
	Bytes int64  `json:"bytes"`
}

// VolumeSizes answers volumes.size.
type VolumeSizes struct {
	Volumes []VolumeSize `json:"volumes"`
}

// Clean bounds the foreign list (SEC-006).
func (v *VolumeSizes) Clean() {
	if len(v.Volumes) > MaxVolumes {
		v.Volumes = v.Volumes[:MaxVolumes]
	}
	out := v.Volumes[:0]
	for _, s := range v.Volumes {
		s.Name = foreign.Name(s.Name, maxName)
		if s.Name == "" {
			continue
		}
		if s.Bytes < -1 {
			s.Bytes = -1
		}
		out = append(out, s)
	}
	v.Volumes = out
}

// Result answers an order.
type Result struct {
	Code    string `json:"code"`
	Message string `json:"message,omitempty"`
}

// ErrProtocol marks a message that breaks the protocol.
var ErrProtocol = errors.New("agent protocol violation")

func protoErr(format string, args ...any) error {
	return fmt.Errorf("%w: "+format, append([]any{ErrProtocol}, args...)...)
}

// New builds an envelope with a fresh id; ref may be empty.
func New(typ, ref string, payload any) (Envelope, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Envelope{}, err
	}
	e := Envelope{Type: typ, ID: id.String(), Ref: ref, TS: time.Now().UTC()}
	if payload != nil {
		if e.Payload, err = json.Marshal(payload); err != nil {
			return Envelope{}, err
		}
	}
	return e, nil
}

// Encode serializes an envelope.
func Encode(typ, ref string, payload any) ([]byte, error) {
	e, err := New(typ, ref, payload)
	if err != nil {
		return nil, err
	}
	return json.Marshal(e)
}

// Decode parses one message of at most limit bytes from a sender that may
// send the types in allowed. An unknown type is reported with ok false and
// no error, so the receiver can answer unsupported (Design 1.6).
func Decode(data []byte, limit int, allowed []string) (e Envelope, known bool, err error) {
	if len(data) > limit {
		return e, false, protoErr("message of %d bytes over the limit of %d", len(data), limit)
	}
	if err := json.Unmarshal(data, &e); err != nil {
		return e, false, protoErr("not a JSON envelope")
	}
	if e.Type == "" || len(e.Type) > 64 || e.ID == "" || len(e.ID) > 64 || len(e.Ref) > 64 {
		return e, false, protoErr("envelope without valid type or id")
	}
	return e, slices.Contains(allowed, e.Type), nil
}

// Payload decodes the payload of e into v.
func Payload[T any](e Envelope) (T, error) {
	var v T
	if len(e.Payload) == 0 {
		return v, protoErr("%s without payload", e.Type)
	}
	if err := json.Unmarshal(e.Payload, &v); err != nil {
		return v, protoErr("%s with invalid payload", e.Type)
	}
	return v, nil
}

// SameMajor reports whether two release versions share the major version
// (AGT-013); unparsable versions never match.
func SameMajor(a, b string) bool {
	ma := buildinfo.MajorOf(a)
	return ma >= 0 && ma == buildinfo.MajorOf(b)
}

// MaxHelloVersion is the longest version an agent may report (D-080).
const MaxHelloVersion = 64

// Clean bounds and cleans the foreign data of a hello (SEC-006).
func (h *Hello) Clean() error {
	h.Name = foreign.Name(h.Name, 64)
	// A version over MaxHelloVersion characters is unknown, never cut to a
	// plausible one (D-080); it then fails the major check (AGT-013).
	h.Version = foreign.Name(h.Version, len(h.Version)) // counted before any cut
	if utf8.RuneCountInString(h.Version) > MaxHelloVersion {
		h.Version = buildinfo.Unknown
	}
	h.Backend = foreign.Name(h.Backend, 32)
	if len(h.Capabilities) > 32 || len(h.AgentID) > 64 || len(h.Token) > 256 {
		return protoErr("hello over its limits")
	}
	for i, c := range h.Capabilities {
		h.Capabilities[i] = foreign.Name(c, 64)
	}
	if h.DockerHost != nil {
		h.DockerHost.Clean()
	}
	return nil
}

// healthValues are the health states the panel takes from an agent.
var healthValues = []string{HealthStarting, HealthHealthy, HealthUnhealthy}

// Health states of a container with a healthcheck.
const (
	HealthStarting  = "starting"
	HealthHealthy   = "healthy"
	HealthUnhealthy = "unhealthy"
)

// instant is a time of an agent in UTC, the zero time when it cannot be one:
// Docker gives the year 1 for what never was, and tomorrow is no clock that
// is merely off. The zone counts, else the year in UTC may leave 0 to 9999.
func instant(t time.Time) time.Time {
	t = t.UTC()
	if t.Year() <= 1 || t.After(time.Now().Add(24*time.Hour)) {
		return time.Time{}
	}
	return t
}

// Clean bounds and cleans a container from the agent (SEC-006).
func (c *Container) Clean() {
	c.ID = foreign.Name(c.ID, 128)
	c.Name = foreign.Name(c.Name, maxName)
	c.Image = foreign.Name(c.Image, maxName)
	c.State = foreign.Name(c.State, 32)
	if !slices.Contains(healthValues, c.Health) {
		c.Health = ""
	}
	if !(c.CPUCores > 0 && c.CPUCores <= maxCores) { // also NaN
		c.CPUCores = 0
	}
	c.StartedAt, c.FinishedAt = instant(c.StartedAt), instant(c.FinishedAt)
	if len(c.Ports) > 64 {
		c.Ports = c.Ports[:64]
	}
	if len(c.Volumes) > 64 {
		c.Volumes = c.Volumes[:64]
	}
	for i, v := range c.Volumes {
		c.Volumes[i] = foreign.Name(v, maxName)
	}
}

// LimitLines cleans log lines and bounds them to MaxLogLines lines,
// MaxLogLine bytes per line and MaxLogBytes in all; it keeps the newest
// lines and reports whether anything was cut (revision 2.3 candidate 2).
func LimitLines(lines []string) ([]string, bool) {
	cut := false
	if len(lines) > MaxLogLines {
		lines, cut = lines[len(lines)-MaxLogLines:], true
	}
	out := make([]string, 0, len(lines))
	total := 0
	for i := len(lines) - 1; i >= 0; i-- {
		l, short := foreign.LogText(lines[i], MaxLogLine)
		cut = cut || short
		if total+len(l) > MaxLogBytes {
			cut = true
			break
		}
		total += len(l)
		out = append(out, l)
	}
	slices.Reverse(out)
	return out, cut
}
