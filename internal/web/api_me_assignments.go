// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// The caller's own assignments and invitations (UI-027, D-123, D-126). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListOwnAssignments(_ context.Context, _ api.ListOwnAssignmentsRequestObject) (api.ListOwnAssignmentsResponseObject, error) {
	return nil, notImplemented("listOwnAssignments")
}

func (s *apiServer) LeaveAssignment(_ context.Context, _ api.LeaveAssignmentRequestObject) (api.LeaveAssignmentResponseObject, error) {
	return nil, notImplemented("leaveAssignment")
}

func (s *apiServer) AcceptInvite(_ context.Context, _ api.AcceptInviteRequestObject) (api.AcceptInviteResponseObject, error) {
	return nil, notImplemented("acceptInvite")
}

func (s *apiServer) DeclineInvite(_ context.Context, _ api.DeclineInviteRequestObject) (api.DeclineInviteResponseObject, error) {
	return nil, notImplemented("declineInvite")
}
