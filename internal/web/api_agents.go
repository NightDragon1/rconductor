// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/agents"
	"github.com/NightDragon1/rconductor/internal/agentview"
	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/users"
)

func toAPIAgent(a agents.Agent) api.Agent {
	id, _ := uuid.Parse(a.ID)
	out := api.Agent{
		Id: id, Name: a.Name, Fingerprint: a.Fingerprint, Status: api.AgentStatus(a.Status), Version: a.Version,
		Capabilities: a.Capabilities, Connected: a.Connected, CreatedAt: a.CreatedAt,
		PairedBy: uuidPtr(a.PairedBy), LastSeenAt: a.LastSeenAt, RevokedAt: a.RevokedAt,
	}
	if a.Remote != "" {
		out.Remote = &a.Remote
	}
	if a.DisplayName != "" {
		out.DisplayName = &a.DisplayName
	}
	if d := a.DockerHost; d != nil {
		out.DockerHost = &api.DockerHost{}
		if d.Name != "" {
			out.DockerHost.Name = &d.Name
		}
		if d.IP != "" {
			out.DockerHost.Ip = &d.IP
		}
	}
	return out
}

// agentOut is an agent with the load of its host; every caller is the RCON
// admin (AGT-018).
func (s *apiServer) agentOut(a agents.Agent) api.Agent {
	out := toAPIAgent(a)
	if s.runtime != nil {
		out.Host = hostLoad(s.runtime.Host(a.ID))
	}
	return out
}

func hostLoad(h *agentview.HostLoad) *api.HostLoad {
	if h == nil {
		return nil
	}
	return &api.HostLoad{CpuLoad: h.CPULoad, MemBytes: h.MemBytes, MemTotal: h.MemTotal,
		CpuOverloaded: h.CPUOverloaded, MemOverloaded: h.MemOverloaded, Stale: h.Stale}
}

func (s *apiServer) ListAgents(ctx context.Context, _ api.ListAgentsRequestObject) (api.ListAgentsResponseObject, error) {
	list, err := s.agents.List(ctx, adminRequest(ctx))
	if err != nil {
		return nil, adminError(err)
	}
	out := api.AgentList{Items: make([]api.Agent, 0, len(list))}
	for _, a := range list {
		out.Items = append(out.Items, s.agentOut(a))
	}
	return api.ListAgents200JSONResponse(out), nil
}

func (s *apiServer) GetAgent(ctx context.Context, req api.GetAgentRequestObject) (api.GetAgentResponseObject, error) {
	a, err := s.agents.Get(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, adminError(err)
	}
	return api.GetAgent200JSONResponse(s.agentOut(a)), nil
}

func (s *apiServer) ListAgentContainers(ctx context.Context, req api.ListAgentContainersRequestObject) (api.ListAgentContainersResponseObject, error) {
	// The agent's own check decides: RCON admin only, 404 for an unknown
	// agent (revision 2.4 candidate 22).
	if _, err := s.agents.Get(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, adminError(err)
	}
	out := api.AgentContainers{Items: []struct {
		Image *string `json:"image,omitempty"`
		Name  string  `json:"name"`
		State string  `json:"state"`
	}{}}
	if s.runtime == nil {
		return api.ListAgentContainers200JSONResponse(out), nil
	}
	list, connected := s.runtime.Containers(req.Id.String())
	out.Connected = connected
	for _, c := range list {
		item := struct {
			Image *string `json:"image,omitempty"`
			Name  string  `json:"name"`
			State string  `json:"state"`
		}{Name: c.Name, State: c.State}
		if c.Image != "" {
			img := c.Image
			item.Image = &img
		}
		out.Items = append(out.Items, item)
	}
	return api.ListAgentContainers200JSONResponse(out), nil
}

func (s *apiServer) DeleteAgent(ctx context.Context, req api.DeleteAgentRequestObject) (api.DeleteAgentResponseObject, error) {
	if err := s.agents.Delete(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, adminError(err)
	}
	return api.DeleteAgent204Response{}, nil
}

func (s *apiServer) ApproveAgent(ctx context.Context, req api.ApproveAgentRequestObject) (api.ApproveAgentResponseObject, error) {
	a, err := s.agents.Approve(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, adminError(err)
	}
	return api.ApproveAgent200JSONResponse(s.agentOut(a)), nil
}

func (s *apiServer) CreateAgentToken(ctx context.Context, _ api.CreateAgentTokenRequestObject) (api.CreateAgentTokenResponseObject, error) {
	t, err := s.agents.CreateToken(ctx, adminRequest(ctx))
	if err != nil {
		return nil, adminError(err)
	}
	out := api.AgentToken{Token: t.Token, ExpiresAt: t.ExpiresAt, PanelFingerprint: t.PanelFingerprint, Compose: t.Compose}
	if t.PanelAddr != "" {
		out.PanelAddr = &t.PanelAddr
	}
	return api.CreateAgentToken201JSONResponse(out), nil
}

func (s *apiServer) UpdateAgent(ctx context.Context, req api.UpdateAgentRequestObject) (api.UpdateAgentResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	a, err := s.agents.SetDisplayName(ctx, adminRequest(ctx), req.Id.String(), req.Body.DisplayName, !req.Body.DisplayNameMissing())
	// The contract answers an invalid display name with 400 (D-089).
	if inv := (*users.InvalidError)(nil); errors.As(err, &inv) {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: inv.Code, detail: inv.Detail, params: inv.Params}
	}
	if err != nil {
		return nil, adminError(err)
	}
	return api.UpdateAgent200JSONResponse(s.agentOut(a)), nil
}
