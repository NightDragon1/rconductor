// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Confirmation of a new mail address (AUTH-012). Stubs of contract first until the
// handler is built (make stubs).

func (s *apiServer) ConfirmEmail(ctx context.Context, _ api.ConfirmEmailRequestObject) (api.ConfirmEmailResponseObject, error) {
	return nil, s.stub(ctx, "confirmEmail", true)
}
