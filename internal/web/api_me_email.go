// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/auth"
)

// The own mail address (AUTH-008) and its confirmation by a link
// (AUTH-012, D-134). The link points to the public URL of the panel, or
// else to the origin the request was checked against; its token is in the
// fragment and never logged.

func (s *apiServer) SetEmail(ctx context.Context, req api.SetEmailRequestObject) (api.SetEmailResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	p, _ := principal(ctx)
	code := ""
	if req.Body.Code != nil {
		code = *req.Body.Code
	}
	pending, err := s.auth.RequestEmail(ctx, p, s.authClient(ctx), req.Body.Email, deref(req.Body.Password), code, s.linkBase(ctx))
	switch {
	case errors.Is(err, auth.ErrMailFailed):
		return nil, &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeBusy, retryAfter: 60, detail: err.Error()}
	case err != nil:
		return nil, secondFactorError(err)
	case pending:
		return api.SetEmail202Response{}, nil
	case req.Body.Email == "":
		return api.SetEmail204Response{}, nil
	}
	return api.SetEmail200Response{}, nil
}

// Public confirmation (D-211, D-218), resend and cancel (D-215, D-221):
// contract first, built in RC2.

func (s *apiServer) LookupEmailConfirmation(ctx context.Context, _ api.LookupEmailConfirmationRequestObject) (api.LookupEmailConfirmationResponseObject, error) {
	return nil, s.stub(ctx, "lookupEmailConfirmation", true)
}

func (s *apiServer) ConfirmEmail(ctx context.Context, _ api.ConfirmEmailRequestObject) (api.ConfirmEmailResponseObject, error) {
	return nil, s.stub(ctx, "confirmEmail", true)
}

func (s *apiServer) ResendEmailConfirmation(ctx context.Context, _ api.ResendEmailConfirmationRequestObject) (api.ResendEmailConfirmationResponseObject, error) {
	return nil, s.stub(ctx, "resendEmailConfirmation", true)
}

func (s *apiServer) CancelEmailChange(ctx context.Context, _ api.CancelEmailChangeRequestObject) (api.CancelEmailChangeResponseObject, error) {
	return nil, s.stub(ctx, "cancelEmailChange", true)
}

// linkBase is the base of a link in a mail: the public URL, or the origin
// of the panel the request came through.
func (s *apiServer) linkBase(ctx context.Context) string {
	if u := s.proxies.PublicURL; u != nil {
		return u.String()
	}
	return s.expectedOrigin(httpOf(ctx).r)
}
