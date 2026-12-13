// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// The caller's own assignments and invitations (UI-027, D-123, D-126). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListOwnAssignments(ctx context.Context, _ api.ListOwnAssignmentsRequestObject) (api.ListOwnAssignmentsResponseObject, error) {
	return nil, s.stub(ctx, "listOwnAssignments", false)
}

func (s *apiServer) LeaveAssignment(ctx context.Context, _ api.LeaveAssignmentRequestObject) (api.LeaveAssignmentResponseObject, error) {
	return nil, s.stub(ctx, "leaveAssignment", true)
}

func (s *apiServer) AcceptInvite(ctx context.Context, _ api.AcceptInviteRequestObject) (api.AcceptInviteResponseObject, error) {
	return nil, s.stub(ctx, "acceptInvite", true)
}

func (s *apiServer) DeclineInvite(ctx context.Context, _ api.DeclineInviteRequestObject) (api.DeclineInviteResponseObject, error) {
	return nil, s.stub(ctx, "declineInvite", true)
}
