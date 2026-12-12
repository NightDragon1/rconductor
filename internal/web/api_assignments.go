// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Assignments of moderators and supporters to zones (ROLE-014, ROLE-019). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListAssignments(_ context.Context, _ api.ListAssignmentsRequestObject) (api.ListAssignmentsResponseObject, error) {
	return nil, notImplemented("listAssignments")
}

func (s *apiServer) CreateAssignment(_ context.Context, _ api.CreateAssignmentRequestObject) (api.CreateAssignmentResponseObject, error) {
	return nil, notImplemented("createAssignment")
}

func (s *apiServer) GetAssignment(_ context.Context, _ api.GetAssignmentRequestObject) (api.GetAssignmentResponseObject, error) {
	return nil, notImplemented("getAssignment")
}

func (s *apiServer) UpdateAssignment(_ context.Context, _ api.UpdateAssignmentRequestObject) (api.UpdateAssignmentResponseObject, error) {
	return nil, notImplemented("updateAssignment")
}

func (s *apiServer) DeleteAssignment(_ context.Context, _ api.DeleteAssignmentRequestObject) (api.DeleteAssignmentResponseObject, error) {
	return nil, notImplemented("deleteAssignment")
}

func (s *apiServer) ApproveAssignment(_ context.Context, _ api.ApproveAssignmentRequestObject) (api.ApproveAssignmentResponseObject, error) {
	return nil, notImplemented("approveAssignment")
}
