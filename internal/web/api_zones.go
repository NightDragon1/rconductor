// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// Zones of an area (ROLE-013, D-131).

// zonesActor is the caller for the zones module.
func zonesActor(ctx context.Context) zones.Actor {
	p, _ := principal(ctx)
	return zones.Actor{UserID: p.UserID, RCONAdmin: perm.Role(p.Role) == perm.RCONAdmin, Role: p.Role,
		Pseudonym: p.Pseudonym, SessionID: p.SessionHash, SessionRef: p.SessionRef(), RequestID: RequestID(ctx)}
}

// model14 answers 404 for a server built without the zones module (tests
// of other modules); the session is checked before by authenticate.
func (s *apiServer) model14() error {
	if s.zones == nil || s.perm == nil {
		return &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound}
	}
	return nil
}

func zonesError(err error) error {
	var inv *zones.InvalidError
	switch {
	case errors.Is(err, zones.ErrNotFound):
		return &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound}
	case errors.Is(err, zones.ErrForbidden):
		return &problem{status: http.StatusForbidden, reason: api.ReasonCodeForbidden}
	case errors.Is(err, zones.ErrConflict):
		return &problem{status: http.StatusConflict, reason: api.ReasonCodeConflict, code: "zone.conflict", detail: "changed by someone else, name taken or in use"}
	case errors.Is(err, zones.ErrPrecondition):
		return &problem{status: http.StatusPreconditionRequired, reason: api.ReasonCodePreconditionRequired, code: "request.precondition", detail: "If-Match with the version read before is required"}
	case errors.As(err, &inv):
		return &problem{status: http.StatusUnprocessableEntity, reason: api.ReasonCodeInvalid, code: inv.Code, detail: inv.Detail, params: inv.Params}
	}
	return err
}

func toAPIZone(z zones.Zone) api.Zone {
	id, _ := uuid.Parse(z.ID)
	return api.Zone{Id: id, AreaKey: z.AreaKey, Name: z.Name, IsUnassigned: z.IsUnassigned, SayPrefix: z.SayPrefix,
		Version: versionString(z.Version), ServerIds: uuids(z.ServerIDs)}
}

func toAPIEffects(effects []zones.Effect) []api.PreviewEffect {
	out := make([]api.PreviewEffect, 0, len(effects))
	for _, e := range effects {
		pe := api.PreviewEffect{Kind: e.Kind, Text: e.Text, Code: strPtr(e.Code), Params: paramsPtr(e.Params)}
		if id, err := uuid.Parse(e.ZoneID); err == nil {
			pe.ZoneId = &id
		}
		if len(e.UserIDs) > 0 {
			u := uuids(e.UserIDs)
			pe.UserIds = &u
		}
		if len(e.ServerIDs) > 0 {
			sv := uuids(e.ServerIDs)
			pe.ServerIds = &sv
		}
		out = append(out, pe)
	}
	return out
}

func (s *apiServer) ListZones(ctx context.Context, req api.ListZonesRequestObject) (api.ListZonesResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	list, err := s.zones.List(ctx, zonesActor(ctx), req.Params.AreaKey)
	if err != nil {
		return nil, zonesError(err)
	}
	out := api.ListZones200JSONResponse{Items: make([]api.Zone, 0, len(list))}
	for _, z := range list {
		out.Items = append(out.Items, toAPIZone(z))
	}
	return out, nil
}

func (s *apiServer) CreateZone(ctx context.Context, req api.CreateZoneRequestObject) (api.CreateZoneResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bodyRequired()
	}
	z, err := s.zones.Create(ctx, zonesActor(ctx), req.Body.AreaKey, req.Body.Name)
	if err != nil {
		return nil, zonesError(err)
	}
	return api.CreateZone201JSONResponse(toAPIZone(z)), nil
}

func (s *apiServer) GetZone(ctx context.Context, req api.GetZoneRequestObject) (api.GetZoneResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	z, err := s.zones.Get(ctx, zonesActor(ctx), req.Id.String())
	if err != nil {
		return nil, zonesError(err)
	}
	return api.GetZone200JSONResponse(toAPIZone(z)), nil
}

func (s *apiServer) UpdateZone(ctx context.Context, req api.UpdateZoneRequestObject) (api.UpdateZoneResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bodyRequired()
	}
	z, err := s.zones.Update(ctx, zonesActor(ctx), req.Id.String(), req.Body.Name, req.Body.SayPrefix, ifMatch(req.Params.IfMatch))
	if err != nil {
		return nil, zonesError(err)
	}
	return api.UpdateZone200JSONResponse(toAPIZone(z)), nil
}

func (s *apiServer) DeleteZone(ctx context.Context, req api.DeleteZoneRequestObject) (api.DeleteZoneResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	if err := s.zones.Delete(ctx, zonesActor(ctx), req.Id.String()); err != nil {
		return nil, zonesError(err)
	}
	return api.DeleteZone204Response{}, nil
}

func (s *apiServer) MoveServersToZone(ctx context.Context, req api.MoveServersToZoneRequestObject) (api.MoveServersToZoneResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	if req.Body == nil {
		return nil, bodyRequired()
	}
	ids := make([]string, 0, len(req.Body.ServerIds))
	for _, id := range req.Body.ServerIds {
		ids = append(ids, id.String())
	}
	effects, err := s.zones.Move(ctx, zonesActor(ctx), req.Id.String(), ids, req.Body.DryRun != nil && *req.Body.DryRun)
	if err != nil {
		return nil, zonesError(err)
	}
	return api.MoveServersToZone200JSONResponse{Effects: toAPIEffects(effects)}, nil
}
