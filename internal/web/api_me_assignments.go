// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/users"
)

// The caller's own assignments, server admin roles and invitations
// (UI-027, D-123, D-126), with the rights model 1.4.

func toAPIOwn(o users.Own) api.OwnAssignments {
	out := api.OwnAssignments{Assignments: []api.Assignment{}, AdminAreas: []api.AdminArea{}, Invites: []api.Invite{}}
	for _, a := range o.Assignments {
		out.Assignments = append(out.Assignments, toAPIAssignment(a))
	}
	for _, a := range o.AdminAreas {
		ids := make([]uuid.UUID, 0, len(a.ServerIDs))
		for _, id := range a.ServerIDs {
			if u, err := uuid.Parse(id); err == nil {
				ids = append(ids, u)
			}
		}
		out.AdminAreas = append(out.AdminAreas, api.AdminArea{Id: "area:" + a.AreaKey, AreaKey: a.AreaKey, ServerIds: ids})
	}
	for _, i := range o.Invites {
		out.Invites = append(out.Invites, toAPIInvite(i))
	}
	return out
}

func (s *apiServer) ListOwnAssignments(ctx context.Context, _ api.ListOwnAssignmentsRequestObject) (api.ListOwnAssignmentsResponseObject, error) {
	o, err := s.users.OwnAssignments(ctx, adminRequest(ctx))
	if err != nil {
		return nil, s.assignmentError(ctx, "listOwnAssignments", false, err)
	}
	return api.ListOwnAssignments200JSONResponse(toAPIOwn(o)), nil
}

func (s *apiServer) LeaveAssignment(ctx context.Context, req api.LeaveAssignmentRequestObject) (api.LeaveAssignmentResponseObject, error) {
	if err := s.users.LeaveAssignment(ctx, adminRequest(ctx), req.Id, s.messages); err != nil {
		return nil, s.assignmentError(ctx, "leaveAssignment", true, err)
	}
	return api.LeaveAssignment204Response{}, nil
}

func (s *apiServer) AcceptInvite(ctx context.Context, req api.AcceptInviteRequestObject) (api.AcceptInviteResponseObject, error) {
	r := adminRequest(ctx)
	if err := s.invites.Accept(ctx, r, req.Id.String()); err != nil {
		return nil, s.assignmentError(ctx, "acceptInvite", true, err)
	}
	o, err := s.users.OwnAssignments(ctx, r)
	if err != nil {
		return nil, err
	}
	return api.AcceptInvite200JSONResponse(toAPIOwn(o)), nil
}

func (s *apiServer) DeclineInvite(ctx context.Context, req api.DeclineInviteRequestObject) (api.DeclineInviteResponseObject, error) {
	if err := s.invites.Decline(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, s.assignmentError(ctx, "declineInvite", true, err)
	}
	return api.DeclineInvite204Response{}, nil
}
