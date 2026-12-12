// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Areas of the rights model 1.4 (ROLE-012, Design 9.1). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ListAreas(ctx context.Context, _ api.ListAreasRequestObject) (api.ListAreasResponseObject, error) {
	return nil, s.stub(ctx, "listAreas", false)
}
