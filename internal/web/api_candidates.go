// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"

	"github.com/NightDragon1/rconductor/internal/api"
)

// ListAssignmentCandidates is the search "Existing user" (ROLE-014,
// ROLE-016 Rev 3): contract first, built in RC4.
func (s *apiServer) ListAssignmentCandidates(ctx context.Context, _ api.ListAssignmentCandidatesRequestObject) (api.ListAssignmentCandidatesResponseObject, error) {
	if _, ok := principal(ctx); !ok {
		return nil, errUnauthenticated()
	}
	return nil, notImplemented("listAssignmentCandidates")
}
