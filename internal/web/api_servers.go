// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/agentview"
	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/profiles"
	"github.com/NightDragon1/rconductor/internal/servers"
)

func uuids(ids []string) []uuid.UUID {
	out := make([]uuid.UUID, 0, len(ids))
	for _, s := range ids {
		if id, err := uuid.Parse(s); err == nil {
			out = append(out, id)
		}
	}
	return out
}

// toAPIServer leaves out the game ports unless ports is set (UI-032).
func toAPIServer(s servers.Server, ports bool) api.Server {
	id, _ := uuid.Parse(s.ID)
	out := api.Server{
		Id: id, Number: s.Number, Name: s.Name, ProfileIds: profileIDs(s.ProfileIDs), Groups: uuids(s.GroupIDs),
		Status: api.ServerStatus(s.Status), StatusSince: s.StatusSince,
		Formatting: formattingOf(s.Formatting),
	}
	if !s.Detailed {
		return out
	}
	cred := api.ServerCredentials(s.Credentials)
	game := make([]api.GamePort, 0, len(s.GamePorts))
	for _, p := range s.GamePorts {
		game = append(game, api.GamePort{Port: p.Port, Proto: api.GamePortProto(p.Proto), Name: p.Name})
	}
	out.Protocol, out.Credentials = &s.Protocol, &cred
	out.AgentId, out.ContainerName = strPtr(s.AgentID), strPtr(s.ContainerName)
	if ports {
		out.GamePorts, out.GamePortsOverride = &game, &s.GamePortsOverride
	}
	out.TlsFingerprint = strPtr(s.TLSFingerprint)
	out.TlsNotAfter = s.TLSNotAfter
	if s.Connection {
		// Host and RCON port: the RCON admin only (D-056).
		out.Host, out.Port = &s.Host, &s.Port
	}
	return out
}

// formattingOf is the formatting of a profile or server for the API
// (CMD-017); none or a value the panel does not know is missing, also one
// that was stored without the check of the profile.
func formattingOf(f string) *api.Formatting {
	if !slices.Contains(profiles.Formattings, f) {
		return nil
	}
	v := api.Formatting(f)
	return &v
}

func serverInput(b *api.ServerInput) (servers.Input, error) {
	in := servers.Input{Name: b.Name, Host: b.Host, Port: b.Port, AgentID: b.AgentId, ContainerName: b.ContainerName,
		TLSFingerprint: b.TlsFingerprint}
	if b.ProfileIds != nil {
		list := strIDs(*b.ProfileIds)
		in.ProfileIDs = &list
	}
	if b.Password != nil {
		pw := logging.Secret(*b.Password)
		in.Password = &pw
	}
	if b.GamePorts != nil {
		ports := make([]profiles.GamePort, 0, len(*b.GamePorts))
		for _, p := range *b.GamePorts {
			ports = append(ports, profiles.GamePort{Port: p.Port, Proto: string(p.Proto), Name: p.Name})
		}
		in.GamePorts = &ports
	}
	return in, nil
}

func bodyRequired() error {
	return &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
}

func (s *apiServer) ListServers(ctx context.Context, _ api.ListServersRequestObject) (api.ListServersResponseObject, error) {
	list, err := s.servers.List(ctx, adminRequest(ctx))
	if err != nil {
		return nil, adminError(err)
	}
	hosts, err := s.hostGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := api.ServerList{Items: make([]api.Server, 0, len(list))}
	for _, sv := range list {
		item := s.withRuntime(ctx, sv)
		item.HostGroup = hosts.of(sv)
		out.Items = append(out.Items, item)
	}
	return api.ListServers200JSONResponse(out), nil
}

func (s *apiServer) CreateServer(ctx context.Context, req api.CreateServerRequestObject) (api.CreateServerResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	in, err := serverInput(req.Body)
	if err != nil {
		return nil, adminError(err)
	}
	sv, err := s.servers.Create(ctx, adminRequest(ctx), in)
	if err != nil {
		return nil, adminError(err)
	}
	return api.CreateServer201JSONResponse(s.withRuntime(ctx, sv)), nil
}

func (s *apiServer) TestServerConnection(ctx context.Context, req api.TestServerConnectionRequestObject) (api.TestServerConnectionResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	in := servers.ConnectionData{Host: req.Body.Host, Port: req.Body.Port, TLSFingerprint: req.Body.TlsFingerprint}
	if id := req.Body.ServerId; id != nil {
		in.ServerID = id.String()
	}
	if ids := req.Body.ProfileIds; ids != nil {
		list := strIDs(*ids)
		in.ProfileIDs = &list
	}
	if pw := req.Body.Password; pw != nil {
		v := logging.Secret(*pw)
		in.Password = &v
	}
	result, err := s.servers.TestConnection(ctx, adminRequest(ctx), in)
	if errors.Is(err, servers.ErrTestRateLimited) {
		return nil, &problem{status: http.StatusTooManyRequests, reason: api.ReasonCodeRateLimited, retryAfter: 6}
	}
	if err != nil {
		return nil, adminError(err)
	}
	out := api.TestServerConnection200JSONResponse{Result: api.ConnectionTestResultResult(result.Result), Fingerprint: strPtr(result.Fingerprint)}
	if !result.NotAfter.IsZero() {
		na := result.NotAfter
		out.NotAfter = &na
	}
	return out, nil
}

func (s *apiServer) GetServer(ctx context.Context, req api.GetServerRequestObject) (api.GetServerResponseObject, error) {
	sv, err := s.servers.Get(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, adminError(err)
	}
	hosts, err := s.hostGroups(ctx)
	if err != nil {
		return nil, err
	}
	out := s.withRuntime(ctx, sv)
	out.HostGroup = hosts.of(sv)
	return api.GetServer200JSONResponse(out), nil
}

func (s *apiServer) UpdateServer(ctx context.Context, req api.UpdateServerRequestObject) (api.UpdateServerResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	in, err := serverInput(req.Body)
	if err != nil {
		return nil, adminError(err)
	}
	in.Version = ifMatch(req.Params.IfMatch)
	sv, err := s.servers.Update(ctx, adminRequest(ctx), req.Id.String(), in)
	if err != nil {
		return nil, adminError(err)
	}
	return api.UpdateServer200JSONResponse(s.withRuntime(ctx, sv)), nil
}

func (s *apiServer) DeleteServer(ctx context.Context, req api.DeleteServerRequestObject) (api.DeleteServerResponseObject, error) {
	if err := s.servers.Delete(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, adminError(err)
	}
	return api.DeleteServer204Response{}, nil
}

func (s *apiServer) ServerAction(ctx context.Context, req api.ServerActionRequestObject) (api.ServerActionResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	r, err := s.servers.Action(ctx, adminRequest(ctx), req.Id.String(), string(req.Body.Action))
	if err != nil {
		return nil, actionError(err)
	}
	return api.ServerAction200JSONResponse(api.ServerActionResult{
		Action: api.ServerActionResultAction(r.Action), Via: api.ServerActionResultVia(r.Via),
	}), nil
}

func (s *apiServer) GetServerLogs(ctx context.Context, req api.GetServerLogsRequestObject) (api.GetServerLogsResponseObject, error) {
	n := servers.DefaultTailLines
	if req.Params.Lines != nil {
		n = *req.Params.Lines
	}
	if n < 1 || n > servers.MaxTailLines {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "server.log_lines", detail: "lines must be 1 to 500", params: map[string]any{"min": 1, "max": 500}}
	}
	t, err := s.servers.Logs(ctx, adminRequest(ctx), req.Id.String(), n)
	if err != nil {
		return nil, actionError(err)
	}
	id, _ := uuid.Parse(t.ServerID)
	lines := t.Lines
	if lines == nil {
		lines = []string{}
	}
	return api.GetServerLogs200JSONResponse(api.LogTail{ServerId: id, Container: t.Container, Lines: lines, Truncated: t.Truncated}), nil
}

// actionError maps the errors of an action to Design 3.5 (revision 2.3
// candidate 6).
func actionError(err error) error {
	var failed *servers.ActionFailedError
	switch {
	case errors.Is(err, servers.ErrAgentUnavailable):
		return &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeAgentUnavailable, code: "agent.unavailable", detail: err.Error()}
	case errors.Is(err, servers.ErrAgentUnsupported):
		return &problem{status: http.StatusConflict, reason: api.ReasonCodeAgentUnsupported, code: "agent.unsupported", detail: err.Error()}
	case errors.Is(err, servers.ErrRCONUnavailable):
		return &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeServerUnavailable}
	case errors.Is(err, servers.ErrActionTimeout):
		return &problem{status: http.StatusGatewayTimeout, reason: api.ReasonCodeTimeout, code: "server.action_timeout", detail: err.Error()}
	case errors.Is(err, servers.ErrActionRateLimited):
		return &problem{status: http.StatusTooManyRequests, reason: api.ReasonCodeRateLimited, retryAfter: 6}
	case errors.As(err, &failed):
		return &problem{status: http.StatusBadGateway, reason: api.ReasonCodeActionFailed, code: "server.action_refused", detail: failed.Error()}
	}
	return adminError(err)
}

// RuntimeSource provides the runtime data of a server (agentview).
type RuntimeSource interface {
	RuntimeFor(ctx context.Context, serverID string, level agentview.Level) agentview.Runtime
	Containers(agentID string) ([]agentview.Container, bool)
	Host(agentID string) *agentview.HostLoad
	// Display is what server admins see (UI-032).
	Display(ctx context.Context) agentview.Display
}

// withRuntime adds the runtime data; the container part only for those
// who see the server's details, the admins in scope (UI-006).
func (s *apiServer) withRuntime(ctx context.Context, sv servers.Server) api.Server {
	p, _ := principal(ctx)
	rconAdmin := perm.Role(p.Role) == perm.RCONAdmin
	out := toAPIServer(sv, rconAdmin || s.runtime == nil || s.runtime.Display(ctx).Ports)
	out.Version = s.serverVersions(ctx)[sv.ID]
	if s.runtime == nil {
		return out
	}
	// The details are for the admins in scope; all ports only for the RCON
	// admin (UI-005, UI-006).
	level := agentview.LevelPlayers
	if sv.Detailed {
		level = agentview.LevelServerAdmin
		if rconAdmin {
			level = agentview.LevelRCONAdmin
		}
	}
	rt := s.runtime.RuntimeFor(ctx, sv.ID, level)
	id, _ := uuid.Parse(rt.ServerID)
	ar := &api.ServerRuntime{Kind: api.Runtime, ServerId: id, Players: rt.Players, PlayersAt: rt.PlayersAt}
	if rt.State != "" {
		state := api.ServerRuntimeState(rt.State)
		ar.State, ar.StateSince = &state, rt.StateSince
	}
	if rt.PlayersStale {
		ar.PlayersStale = &rt.PlayersStale
	}
	if rt.GameVersion != "" {
		ar.GameVersion = &rt.GameVersion
	}
	if c := rt.Container; c != nil {
		ac := &api.ContainerRuntime{
			Name: c.Name, State: c.State, StartedAt: c.StartedAt, RestartCount: c.RestartCount, RestartLoop: c.RestartLoop,
			CpuPercent: c.CPUPercent, MetricsAt: c.MetricsAt, Stale: c.Stale, AgentConnected: c.AgentConnected,
			Capabilities: c.Capabilities, CpuLoad: c.CPULoad, CpuOverloaded: c.CPUOverloaded, MemOverloaded: c.MemOverloaded,
			Host: hostLoad(c.Host),
		}
		if c.Image != "" {
			ac.Image = &c.Image
		}
		if c.Health != "" {
			h := api.ContainerRuntimeHealth(c.Health)
			ac.Health = &h
		}
		if len(c.Volumes) > 0 {
			vols := make([]api.VolumeRuntime, 0, len(c.Volumes))
			for _, vv := range c.Volumes {
				vr := api.VolumeRuntime{Name: vv.Name, SizeBytes: vv.SizeBytes, MeasuredAt: vv.MeasuredAt}
				if vv.Stale {
					stale := true
					vr.Stale = &stale
				}
				vols = append(vols, vr)
			}
			ac.Volumes = &vols
		}
		if len(c.Ports) > 0 {
			ports := make([]api.PortRuntime, 0, len(c.Ports))
			for _, p := range c.Ports {
				pr := api.PortRuntime{Kind: api.PortRuntimeKind(p.Kind), Private: p.Private, Proto: p.Proto}
				if p.Name != "" {
					pr.Name = &p.Name
				}
				if p.Public > 0 {
					pr.Public = &p.Public
				}
				if p.SteamURL != "" {
					pr.SteamUrl = &p.SteamURL
				}
				ports = append(ports, pr)
			}
			ac.Ports = &ports
		}
		if c.MemBytes != nil {
			v := int64(min(*c.MemBytes, 1<<62)) //nolint:gosec // bounded
			ac.MemBytes = &v
		}
		if c.MemLimit != nil {
			v := int64(min(*c.MemLimit, 1<<62)) //nolint:gosec // bounded
			ac.MemLimit = &v
		}
		ar.Container = ac
	}
	out.Runtime = ar
	return out
}

// profileIDs is the profile list of a server, top first (SRV-008).
func profileIDs(list []string) *[]uuid.UUID {
	out := make([]uuid.UUID, 0, len(list))
	for _, id := range list {
		if u, err := uuid.Parse(id); err == nil {
			out = append(out, u)
		}
	}
	return &out
}

func strIDs(list []uuid.UUID) []string {
	out := make([]string, len(list))
	for i, u := range list {
		out[i] = u.String()
	}
	return out
}

// hostGroups gives the servers of one answer their host in the overview
// (UI-021, D-089): a key, the same per host within the answer, meaningless
// beyond it and never the agent ID, and the display name. Nil: no agents.
type hostGroups struct{ names, keys map[string]string }

func (s *apiServer) hostGroups(ctx context.Context) (*hostGroups, error) {
	if s.agents == nil {
		return nil, nil
	}
	names, err := s.agents.DisplayNames(ctx)
	if err != nil {
		return nil, err
	}
	return &hostGroups{names: names, keys: map[string]string{}}, nil
}

// of is the host of sv; nil for a server without an agent.
func (h *hostGroups) of(sv servers.Server) *api.HostGroup {
	if h == nil || sv.HostAgentID == "" {
		return nil
	}
	if _, ok := h.keys[sv.HostAgentID]; !ok {
		h.keys[sv.HostAgentID] = strconv.Itoa(len(h.keys) + 1)
	}
	g := &api.HostGroup{Key: h.keys[sv.HostAgentID]}
	if n := h.names[sv.HostAgentID]; n != "" {
		g.DisplayName = &n
	}
	return g
}
