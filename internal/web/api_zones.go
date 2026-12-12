// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Zones of an area (ROLE-013, D-131). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListZones(ctx context.Context, _ api.ListZonesRequestObject) (api.ListZonesResponseObject, error) {
	return nil, s.stub(ctx, "listZones", false)
}

func (s *apiServer) CreateZone(ctx context.Context, _ api.CreateZoneRequestObject) (api.CreateZoneResponseObject, error) {
	return nil, s.stub(ctx, "createZone", true)
}

func (s *apiServer) GetZone(ctx context.Context, _ api.GetZoneRequestObject) (api.GetZoneResponseObject, error) {
	return nil, s.stub(ctx, "getZone", false)
}

func (s *apiServer) UpdateZone(ctx context.Context, _ api.UpdateZoneRequestObject) (api.UpdateZoneResponseObject, error) {
	return nil, s.stub(ctx, "updateZone", true)
}

func (s *apiServer) DeleteZone(ctx context.Context, _ api.DeleteZoneRequestObject) (api.DeleteZoneResponseObject, error) {
	return nil, s.stub(ctx, "deleteZone", true)
}

func (s *apiServer) MoveServersToZone(ctx context.Context, _ api.MoveServersToZoneRequestObject) (api.MoveServersToZoneResponseObject, error) {
	return nil, s.stub(ctx, "moveServersToZone", true)
}
