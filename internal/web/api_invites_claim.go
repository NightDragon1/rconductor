// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Invitations of existing accounts and their approval (ROLE-015, D-123,
// R2), with the rights model 1.4.

func (s *apiServer) ApproveInvite(ctx context.Context, req api.ApproveInviteRequestObject) (api.ApproveInviteResponseObject, error) {
	inv, err := s.invites.ApproveInvite(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, s.assignmentError(ctx, "approveInvite", true, err)
	}
	return api.ApproveInvite200JSONResponse(toAPIInvite(inv)), nil
}

func (s *apiServer) ClaimInvite(ctx context.Context, req api.ClaimInviteRequestObject) (api.ClaimInviteResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	inv, err := s.invites.Claim(ctx, adminRequest(ctx), req.Body.Token)
	if err != nil {
		return nil, s.assignmentError(ctx, "claimInvite", true, err)
	}
	return api.ClaimInvite200JSONResponse(toAPIInvite(inv)), nil
}
