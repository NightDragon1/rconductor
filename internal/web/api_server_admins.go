// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// The admin assignment of the servers (ROLE-012, M-1 to M-12, Design
// 9.4): RCON admin only, with the rights model 1.4 (flag model.v2).

func toAPIAdmins(version int64, sets []zones.AdminSet) api.ServerAdmins {
	out := api.ServerAdmins{Version: versionString(version), Servers: make([]api.ServerAdminSet, 0, len(sets))}
	for _, s := range sets {
		id, _ := uuid.Parse(s.ServerID)
		out.Servers = append(out.Servers, api.ServerAdminSet{ServerId: id, AdminIds: uuids(s.AdminIDs)})
	}
	return out
}

func fromAPIChange(b *api.ServerAdminsChange) ([]zones.AdminSet, []zones.Decision) {
	var sets []zones.AdminSet
	for _, s := range b.Servers {
		set := zones.AdminSet{ServerID: s.ServerId.String(), AdminIDs: []string{}}
		for _, a := range s.AdminIds {
			set.AdminIDs = append(set.AdminIDs, a.String())
		}
		sets = append(sets, set)
	}
	var dec []zones.Decision
	if b.Decisions != nil {
		for _, d := range *b.Decisions {
			dec = append(dec, zones.Decision{ZoneID: d.ZoneId.String(), Choice: string(d.Choice)})
		}
	}
	return sets, dec
}

func adminsError(err error) error {
	if errors.Is(err, zones.ErrDecisionRequired) {
		return &problem{status: http.StatusUnprocessableEntity, reason: api.ReasonCodeDecisionRequired, detail: err.Error()}
	}
	return zonesError(err)
}

func (s *apiServer) GetServerAdmins(ctx context.Context, _ api.GetServerAdminsRequestObject) (api.GetServerAdminsResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	v, sets, err := s.zones.Admins(ctx, zonesActor(ctx))
	if err != nil {
		return nil, adminsError(err)
	}
	return api.GetServerAdmins200JSONResponse(toAPIAdmins(v, sets)), nil
}

func (s *apiServer) PreviewServerAdmins(ctx context.Context, req api.PreviewServerAdminsRequestObject) (api.PreviewServerAdminsResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bodyRequired()
	}
	sets, _ := fromAPIChange(req.Body)
	p, err := s.zones.PreviewAdmins(ctx, zonesActor(ctx), sets)
	if err != nil {
		return nil, adminsError(err)
	}
	out := api.PreviewServerAdmins200JSONResponse{BaseVersion: versionString(p.BaseVersion), Effects: toAPIEffects(p.Effects),
		Decisions: make([]api.PreviewDecision, 0, len(p.Decisions))}
	for _, d := range p.Decisions {
		id, _ := uuid.Parse(d.ZoneID)
		out.Decisions = append(out.Decisions, api.PreviewDecision{ZoneId: id, Kind: api.PreviewDecisionKind(d.Kind), Options: d.Options, Default: d.Default})
	}
	return out, nil
}

func (s *apiServer) ApplyServerAdmins(ctx context.Context, req api.ApplyServerAdminsRequestObject) (api.ApplyServerAdminsResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bodyRequired()
	}
	sets, dec := fromAPIChange(req.Body)
	v, after, err := s.zones.ApplyAdmins(ctx, zonesActor(ctx), sets, dec, ifMatch(req.Params.IfMatch))
	if err != nil {
		return nil, adminsError(err)
	}
	return api.ApplyServerAdmins200JSONResponse(toAPIAdmins(v, after)), nil
}
