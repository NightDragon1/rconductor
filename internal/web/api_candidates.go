// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"math"
	"net/http"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/users"
)

// ListAssignmentCandidates is the search "Existing user" (ROLE-014,
// ROLE-016 Rev 3): only ID, username, whether a picture exists and whether
// the caller invites the account (F-RC4-1).
func (s *apiServer) ListAssignmentCandidates(ctx context.Context, req api.ListAssignmentCandidatesRequestObject) (api.ListAssignmentCandidatesResponseObject, error) {
	if _, ok := principal(ctx); !ok {
		return nil, errUnauthenticated()
	}
	var zoneIDs []string
	if req.Params.ZoneId != nil {
		for _, id := range *req.Params.ZoneId {
			zoneIDs = append(zoneIDs, id.String())
		}
	}
	list, err := s.users.AssignmentCandidates(ctx, adminRequest(ctx), req.Params.Q, zoneIDs)
	var limited *users.RateLimitedError
	if errors.As(err, &limited) {
		return nil, &problem{status: http.StatusTooManyRequests, reason: api.ReasonCodeRateLimited, code: "candidate.rate_limited", detail: limited.Error(),
			retryAfter: max(1, int(math.Ceil(limited.RetryAfter.Seconds())))}
	}
	if err != nil {
		return nil, adminError(err)
	}
	out := api.AssignmentCandidateList{Items: make([]api.AssignmentCandidate, 0, len(list))}
	for _, c := range list {
		id, _ := uuid.Parse(c.ID)
		out.Items = append(out.Items, api.AssignmentCandidate{Id: id, Pseudonym: c.Pseudonym, HasAvatar: c.HasAvatar, Invite: c.Invite})
	}
	return api.ListAssignmentCandidates200JSONResponse(out), nil
}
