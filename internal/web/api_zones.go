// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Zones of an area (ROLE-013, D-131). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListZones(_ context.Context, _ api.ListZonesRequestObject) (api.ListZonesResponseObject, error) {
	return nil, notImplemented("listZones")
}

func (s *apiServer) CreateZone(_ context.Context, _ api.CreateZoneRequestObject) (api.CreateZoneResponseObject, error) {
	return nil, notImplemented("createZone")
}

func (s *apiServer) GetZone(_ context.Context, _ api.GetZoneRequestObject) (api.GetZoneResponseObject, error) {
	return nil, notImplemented("getZone")
}

func (s *apiServer) UpdateZone(_ context.Context, _ api.UpdateZoneRequestObject) (api.UpdateZoneResponseObject, error) {
	return nil, notImplemented("updateZone")
}

func (s *apiServer) DeleteZone(_ context.Context, _ api.DeleteZoneRequestObject) (api.DeleteZoneResponseObject, error) {
	return nil, notImplemented("deleteZone")
}

func (s *apiServer) MoveServersToZone(_ context.Context, _ api.MoveServersToZoneRequestObject) (api.MoveServersToZoneResponseObject, error) {
	return nil, notImplemented("moveServersToZone")
}
