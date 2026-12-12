// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Assignments of moderators and supporters to zones (ROLE-014, ROLE-019). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListAssignments(ctx context.Context, _ api.ListAssignmentsRequestObject) (api.ListAssignmentsResponseObject, error) {
	return nil, s.stub(ctx, "listAssignments", false)
}

func (s *apiServer) CreateAssignment(ctx context.Context, _ api.CreateAssignmentRequestObject) (api.CreateAssignmentResponseObject, error) {
	return nil, s.stub(ctx, "createAssignment", true)
}

func (s *apiServer) GetAssignment(ctx context.Context, _ api.GetAssignmentRequestObject) (api.GetAssignmentResponseObject, error) {
	return nil, s.stub(ctx, "getAssignment", false)
}

func (s *apiServer) UpdateAssignment(ctx context.Context, _ api.UpdateAssignmentRequestObject) (api.UpdateAssignmentResponseObject, error) {
	return nil, s.stub(ctx, "updateAssignment", true)
}

func (s *apiServer) DeleteAssignment(ctx context.Context, _ api.DeleteAssignmentRequestObject) (api.DeleteAssignmentResponseObject, error) {
	return nil, s.stub(ctx, "deleteAssignment", true)
}

func (s *apiServer) ApproveAssignment(ctx context.Context, _ api.ApproveAssignmentRequestObject) (api.ApproveAssignmentResponseObject, error) {
	return nil, s.stub(ctx, "approveAssignment", true)
}
