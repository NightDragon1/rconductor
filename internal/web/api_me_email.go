// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"math"
	"net/http"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/mail"
)

// The own mail address (AUTH-008) and its confirmation by a link
// (AUTH-012, D-211): the public page shows and confirms it without a
// session (D-218); resend and cancel from the profile (D-215, D-221). The
// link points to the public URL of the panel, or else to the origin the
// request was checked against; its token is in the fragment and never
// logged.

func (s *apiServer) SetEmail(ctx context.Context, req api.SetEmailRequestObject) (api.SetEmailResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	p, _ := principal(ctx)
	pending, err := s.auth.RequestEmail(ctx, p, s.authClient(ctx), req.Body.Email, deref(req.Body.Password), deref(req.Body.Code), s.linkBase(ctx))
	switch {
	case err != nil:
		return nil, emailError(err)
	case pending:
		return api.SetEmail202Response{}, nil
	case req.Body.Email == "":
		return api.SetEmail204Response{}, nil
	}
	return api.SetEmail200Response{}, nil
}

// emailError maps the errors of a change of the own address: a failed
// mail is 503 with its cause, never a wrong password (FB-8).
func emailError(err error) error {
	var failed *auth.MailFailedError
	if errors.As(err, &failed) {
		// Only a time-out or a refusal is worth another try; any other
		// category means the mail setup is wrong (FB-16, D-260).
		code := "email.mail_setup"
		if failed.Category == mail.CategoryTimeout || failed.Category == mail.CategoryRejected {
			code = "email.mail_failed"
		}
		return &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeBusy, retryAfter: 60, code: code, detail: err.Error()}
	}
	return secondFactorError(err)
}

// maxConfirmToken is the field length of a token (EmailConfirm).
const maxConfirmToken = 128

// confirmError maps the errors of the public confirmation (D-218).
func confirmError(err error) (gone *api.EmailConfirmationGone, _ error) {
	var g *auth.ConfirmGoneError
	var locked *auth.LockedError
	switch {
	case errors.As(err, &g):
		return &api.EmailConfirmationGone{ExpiredAt: g.ExpiredAt}, nil
	case errors.As(err, &locked):
		return nil, &problem{status: http.StatusTooManyRequests, reason: api.ReasonCodeRateLimited,
			retryAfter: max(1, int(math.Ceil(locked.RetryAfter.Seconds())))}
	}
	return nil, err
}

func (s *apiServer) LookupEmailConfirmation(ctx context.Context, req api.LookupEmailConfirmationRequestObject) (api.LookupEmailConfirmationResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	c, err := s.auth.LookupEmail(ctx, s.authClient(ctx), confirmToken(req.Body.Token))
	if err != nil {
		gone, err := confirmError(err)
		if gone != nil {
			return api.LookupEmailConfirmation410JSONResponse(*gone), nil
		}
		return nil, err
	}
	return api.LookupEmailConfirmation200JSONResponse{Email: c.Email, Pseudonym: c.Pseudonym, ExpiresAt: c.ExpiresAt}, nil
}

func (s *apiServer) ConfirmEmail(ctx context.Context, req api.ConfirmEmailRequestObject) (api.ConfirmEmailResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	c, err := s.auth.ConfirmEmail(ctx, s.authClient(ctx), confirmToken(req.Body.Token))
	if err != nil {
		gone, err := confirmError(err)
		if gone != nil {
			return api.ConfirmEmail410JSONResponse(*gone), nil
		}
		return nil, err
	}
	return api.ConfirmEmail200JSONResponse{Email: c.Email, Pseudonym: c.Pseudonym, ExpiresAt: c.ExpiresAt}, nil
}

// confirmToken cuts a token past its field length, so that it finds
// nothing; the call counts as a failure (D-261).
func confirmToken(t string) string {
	if len(t) > maxConfirmToken {
		return ""
	}
	return t
}

func (s *apiServer) ResendEmailConfirmation(ctx context.Context, _ api.ResendEmailConfirmationRequestObject) (api.ResendEmailConfirmationResponseObject, error) {
	p, _ := principal(ctx)
	err := s.auth.ResendEmail(ctx, p, s.linkBase(ctx))
	switch {
	case errors.Is(err, auth.ErrNoPendingEmail):
		return nil, &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound, code: "email.no_pending", detail: err.Error()}
	case err != nil && !errors.Is(err, auth.ErrMailFailed):
		_, err = confirmError(err)
		return nil, err
	case err != nil:
		return nil, emailError(err)
	}
	return api.ResendEmailConfirmation202Response{}, nil
}

func (s *apiServer) CancelEmailChange(ctx context.Context, _ api.CancelEmailChangeRequestObject) (api.CancelEmailChangeResponseObject, error) {
	p, _ := principal(ctx)
	if err := s.auth.CancelEmail(ctx, p); err != nil {
		return nil, err
	}
	return api.CancelEmailChange204Response{}, nil
}

// linkBase is the base of a link in a mail: the public URL, or the origin
// of the panel the request came through.
func (s *apiServer) linkBase(ctx context.Context) string {
	if u := s.proxies.PublicURL; u != nil {
		return u.String()
	}
	return s.expectedOrigin(httpOf(ctx).r)
}
