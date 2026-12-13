// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/users"
)

// Assignments of moderators and supporters to zones (ROLE-014, ROLE-016,
// ROLE-019). They exist with the rights model 1.4 (flag model.v2); without
// it the operations stay stubs of contract first.

func toAPIAssignment(a users.ZoneAssignment) api.Assignment {
	id, _ := uuid.Parse(a.ID)
	user, _ := uuid.Parse(a.UserID)
	zone, _ := uuid.Parse(a.ZoneID)
	list, _ := uuid.Parse(a.CommandListID)
	by, _ := uuid.Parse(a.AssignedBy)
	return api.Assignment{
		Id: id, UserId: user, ZoneId: zone, ZoneName: &a.ZoneName, AreaKey: &a.AreaKey, Role: api.AssignmentRole(a.Role),
		CommandListId: list, MayManageSupporters: a.MayManageSupporters, Status: api.AssignmentStatus(a.Status),
		AssignedBy: by, CreatedAt: a.CreatedAt, Version: versionString(a.Version),
	}
}

// assignmentError maps the errors of the assignments; without the model
// 1.4 the operation is a stub.
func (s *apiServer) assignmentError(ctx context.Context, op string, write bool, err error) error {
	if errors.Is(err, users.ErrNotBuilt) {
		return s.stub(ctx, op, write)
	}
	return adminError(err)
}

func (s *apiServer) ListAssignments(ctx context.Context, req api.ListAssignmentsRequestObject) (api.ListAssignmentsResponseObject, error) {
	list, err := s.users.ListAssignments(ctx, adminRequest(ctx), users.AssignmentFilter{UserID: idOf(req.Params.UserId), ZoneID: idOf(req.Params.ZoneId)})
	if err != nil {
		return nil, s.assignmentError(ctx, "listAssignments", false, err)
	}
	out := api.AssignmentList{Items: make([]api.Assignment, 0, len(list))}
	for _, a := range list {
		out.Items = append(out.Items, toAPIAssignment(a))
	}
	return api.ListAssignments200JSONResponse(out), nil
}

func (s *apiServer) CreateAssignment(ctx context.Context, req api.CreateAssignmentRequestObject) (api.CreateAssignmentResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	b := req.Body
	in := users.AssignmentInput{
		UserID: b.UserId.String(), ZoneID: b.ZoneId.String(), Role: perm.Role(b.Role), CommandListID: b.CommandListId.String(),
		MayManageSupporters: b.MayManageSupporters != nil && *b.MayManageSupporters,
	}
	a, err := s.users.CreateAssignment(ctx, adminRequest(ctx), in)
	if err != nil {
		return nil, s.assignmentError(ctx, "createAssignment", true, err)
	}
	return api.CreateAssignment201JSONResponse(toAPIAssignment(a)), nil
}

func (s *apiServer) GetAssignment(ctx context.Context, req api.GetAssignmentRequestObject) (api.GetAssignmentResponseObject, error) {
	a, err := s.users.Assignment(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, s.assignmentError(ctx, "getAssignment", false, err)
	}
	// The version as ETag, for If-Match of the change (D-146).
	httpOf(ctx).w.Header().Set("ETag", `"`+versionString(a.Version)+`"`)
	return api.GetAssignment200JSONResponse(toAPIAssignment(a)), nil
}

func (s *apiServer) UpdateAssignment(ctx context.Context, req api.UpdateAssignmentRequestObject) (api.UpdateAssignmentResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	b := req.Body
	c := users.AssignmentChange{MayManageSupporters: b.MayManageSupporters, Version: ifMatch(req.Params.IfMatch)}
	if b.Role != nil {
		r := perm.Role(*b.Role)
		c.Role = &r
	}
	if b.ZoneId != nil {
		z := b.ZoneId.String()
		c.ZoneID = &z
	}
	if b.CommandListId != nil {
		l := b.CommandListId.String()
		c.CommandListID = &l
	}
	a, err := s.users.UpdateAssignment(ctx, adminRequest(ctx), req.Id.String(), c)
	if err != nil {
		return nil, s.assignmentError(ctx, "updateAssignment", true, err)
	}
	return api.UpdateAssignment200JSONResponse(toAPIAssignment(a)), nil
}

func (s *apiServer) DeleteAssignment(ctx context.Context, req api.DeleteAssignmentRequestObject) (api.DeleteAssignmentResponseObject, error) {
	if err := s.users.DeleteAssignment(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, s.assignmentError(ctx, "deleteAssignment", true, err)
	}
	return api.DeleteAssignment204Response{}, nil
}

func (s *apiServer) ApproveAssignment(ctx context.Context, req api.ApproveAssignmentRequestObject) (api.ApproveAssignmentResponseObject, error) {
	a, err := s.users.ApproveAssignment(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, s.assignmentError(ctx, "approveAssignment", true, err)
	}
	return api.ApproveAssignment200JSONResponse(toAPIAssignment(a)), nil
}
