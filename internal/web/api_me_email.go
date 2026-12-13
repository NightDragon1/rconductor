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
	if !s.perm.ModelV2() {
		if err := s.auth.SetEmail(ctx, p, s.authClient(ctx), req.Body.Email, deref(req.Body.Password), code); err != nil {
			return nil, secondFactorError(err)
		}
		return api.SetEmail204Response{}, nil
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

func (s *apiServer) ConfirmEmail(ctx context.Context, req api.ConfirmEmailRequestObject) (api.ConfirmEmailResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	p, ok := principal(ctx)
	if !ok {
		return nil, errUnauthenticated()
	}
	err := s.auth.ConfirmEmail(ctx, p, req.Body.Token)
	if errors.Is(err, auth.ErrConfirmInvalid) {
		return nil, &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound, detail: err.Error()}
	}
	if err != nil {
		return nil, err
	}
	return api.ConfirmEmail200Response{}, nil
}

// linkBase is the base of a link in a mail: the public URL, or the origin
// of the panel the request came through.
func (s *apiServer) linkBase(ctx context.Context) string {
	if u := s.proxies.PublicURL; u != nil {
		return u.String()
	}
	return s.expectedOrigin(httpOf(ctx).r)
}
