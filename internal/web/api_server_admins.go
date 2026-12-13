// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// The admin assignment of the servers (ROLE-012, M-1 to M-12, Design 9.4). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) GetServerAdmins(ctx context.Context, _ api.GetServerAdminsRequestObject) (api.GetServerAdminsResponseObject, error) {
	return nil, s.stub(ctx, "getServerAdmins", false)
}

func (s *apiServer) PreviewServerAdmins(ctx context.Context, _ api.PreviewServerAdminsRequestObject) (api.PreviewServerAdminsResponseObject, error) {
	return nil, s.stub(ctx, "previewServerAdmins", true)
}

func (s *apiServer) ApplyServerAdmins(ctx context.Context, _ api.ApplyServerAdminsRequestObject) (api.ApplyServerAdminsResponseObject, error) {
	return nil, s.stub(ctx, "applyServerAdmins", true)
}
