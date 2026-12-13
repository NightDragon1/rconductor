// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/audit"
)

// notImplemented is the answer of a stub handler while an API change is
// built contract first: the operation is in api/openapi.yaml and behind
// the usual session and rights checks, but not done yet. The gate review
// needs none left (make stubs, TestNotImplementedHandlers).
func notImplemented(operationID string) error {
	return &problem{status: http.StatusNotImplemented, reason: api.ReasonCodeInvalid, detail: operationID + " is not implemented yet"}
}

// stub is the handler of an operation of contract first: it needs the
// caller's session, and a write leaves an audit entry of its refusal, like
// every refused write (PRJ-005); then it answers 501.
func (s *apiServer) stub(ctx context.Context, operationID string, write bool) error {
	p, ok := principal(ctx)
	if !ok {
		return errUnauthenticated()
	}
	if write && s.store != nil {
		_, _ = audit.Write(ctx, s.store.DB, audit.Entry{
			Kind: audit.KindAdmin, ActorID: p.UserID, ActorRole: p.Role, SessionID: p.SessionHash,
			Action: operationID, Result: audit.ResultError, Reason: string(api.ReasonCodeInvalid),
		})
	}
	return notImplemented(operationID)
}
