// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Invitations of existing accounts and their approval (ROLE-015, R2). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ApproveInvite(ctx context.Context, _ api.ApproveInviteRequestObject) (api.ApproveInviteResponseObject, error) {
	return nil, s.stub(ctx, "approveInvite", true)
}

func (s *apiServer) ClaimInvite(ctx context.Context, _ api.ClaimInviteRequestObject) (api.ClaimInviteResponseObject, error) {
	return nil, s.stub(ctx, "claimInvite", true)
}
