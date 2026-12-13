// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Accounts without assignment (D-125). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListUnassignedUsers(ctx context.Context, _ api.ListUnassignedUsersRequestObject) (api.ListUnassignedUsersResponseObject, error) {
	return nil, s.stub(ctx, "listUnassignedUsers", false)
}
