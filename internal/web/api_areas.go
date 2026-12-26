// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
)

// ListAreas lists the areas the caller has a role in; the RCON admin all
// (ROLE-012, Design 9.1). Only with the rights model 1.4.
func (s *apiServer) ListAreas(ctx context.Context, _ api.ListAreasRequestObject) (api.ListAreasResponseObject, error) {
	if err := s.model14(); err != nil {
		return nil, err
	}
	areas, err := s.zones.Areas(ctx, zonesActor(ctx))
	if err != nil {
		return nil, zonesError(err)
	}
	out := api.ListAreas200JSONResponse{Items: make([]api.Area, 0, len(areas))}
	for _, a := range areas {
		item := api.Area{Key: a.Key, Admins: make([]api.UserRef, 0, len(a.Admins)), ServerIds: uuids(a.ServerIDs)}
		for _, u := range a.Admins {
			id, _ := uuid.Parse(u.ID)
			item.Admins = append(item.Admins, api.UserRef{Id: id, Pseudonym: u.Pseudonym})
		}
		out.Items = append(out.Items, item)
	}
	return out, nil
}
