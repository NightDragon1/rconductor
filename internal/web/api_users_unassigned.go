// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Accounts without assignment whose last zone the caller manages (D-125),
// with the rights model 1.4.

func (s *apiServer) ListUnassignedUsers(ctx context.Context, _ api.ListUnassignedUsersRequestObject) (api.ListUnassignedUsersResponseObject, error) {
	list, err := s.users.Unassigned(ctx, adminRequest(ctx))
	if err != nil {
		return nil, s.assignmentError(ctx, "listUnassignedUsers", false, err)
	}
	out := api.UserList{Items: make([]api.User, 0, len(list))}
	for _, u := range list {
		out.Items = append(out.Items, toAPIUser(u))
	}
	return api.ListUnassignedUsers200JSONResponse(out), nil
}
