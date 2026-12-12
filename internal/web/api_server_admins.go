// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// The admin assignment of the servers (ROLE-012, M-1 to M-12, Design 9.4). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) GetServerAdmins(_ context.Context, _ api.GetServerAdminsRequestObject) (api.GetServerAdminsResponseObject, error) {
	return nil, notImplemented("getServerAdmins")
}

func (s *apiServer) PreviewServerAdmins(_ context.Context, _ api.PreviewServerAdminsRequestObject) (api.PreviewServerAdminsResponseObject, error) {
	return nil, notImplemented("previewServerAdmins")
}

func (s *apiServer) ApplyServerAdmins(_ context.Context, _ api.ApplyServerAdminsRequestObject) (api.ApplyServerAdminsResponseObject, error) {
	return nil, notImplemented("applyServerAdmins")
}
