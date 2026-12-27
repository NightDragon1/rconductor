// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/auth/password"
	"github.com/NightDragon1/rconductor/internal/users"
)

func (s *apiServer) GetMe(ctx context.Context, _ api.GetMeRequestObject) (api.GetMeResponseObject, error) {
	u, err := s.profiles.Me(ctx, adminRequest(ctx))
	if err != nil {
		return nil, adminError(err)
	}
	out, err := s.meView(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.GetMe200JSONResponse(out), nil
}

// meView adds what only the user himself reads: his address, the one
// waiting for its link (D-221), his language (NFR-007) and the block of
// his username (D-214).
func (s *apiServer) meView(ctx context.Context, u users.User) (api.User, error) {
	out := toAPIUser(u)
	p, _ := principal(ctx)
	if s.auth != nil {
		sf, err := s.auth.SecondFactorOf(ctx, p)
		if err != nil {
			return out, err
		}
		if sf.Email != "" {
			out.Email = &sf.Email
		}
		pending, expires, err := s.auth.PendingEmail(ctx, u.ID)
		if err != nil {
			return out, err
		}
		if pending != "" {
			out.PendingEmail, out.PendingExpiresAt = &pending, &expires
		}
	}
	language, err := s.users.Language(ctx, u.ID)
	if err != nil {
		return out, err
	}
	out.Language = strPtr(language)
	changed, after, err := s.profiles.PseudonymChange(ctx, u.ID)
	out.PseudonymChangedAt, out.PseudonymChangeAfter = changed, after
	secs := int(s.profiles.UsernameInterval(ctx) / time.Second)
	out.PseudonymChangeInterval = &secs
	return out, err
}

func (s *apiServer) UpdateMe(ctx context.Context, req api.UpdateMeRequestObject) (api.UpdateMeResponseObject, error) {
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	b := req.Body
	up := users.ProfileUpdate{
		Pseudonym: b.Pseudonym, FirstName: b.FirstName, LastName: b.LastName, Contacts: b.Contacts,
		ApproveSupporterInvites: b.ApproveSupporterInvites, Language: b.Language,
	}
	// A new address is saved with the rest or not at all (D-219); its link
	// goes out after the commit.
	var change *auth.EmailChange
	if b.Email != nil && s.auth != nil {
		p, _ := principal(ctx)
		up.Email = func() (users.EmailWriter, error) {
			var err error
			change, err = s.auth.CheckEmail(ctx, p, s.authClient(ctx), *b.Email, deref(b.Password), deref(b.Code))
			return change, err
		}
	}
	u, err := s.profiles.Update(ctx, adminRequest(ctx), up)
	switch {
	case errors.Is(err, users.ErrPseudonymLocked):
		return nil, &problem{status: http.StatusConflict, reason: api.ReasonCodeConflict, code: "user.pseudonym_locked", detail: err.Error()}
	case errors.Is(err, auth.ErrInvalidCredentials), errors.Is(err, auth.ErrInvalidEmail), errors.As(err, new(*auth.LockedError)),
		errors.Is(err, password.ErrBusy):
		return nil, secondFactorError(err)
	case err != nil:
		return nil, adminError(err)
	}
	if change != nil {
		change.Account = u.Pseudonym
		if err := change.Send(ctx, s.linkBase(ctx)); err != nil {
			return nil, emailError(err)
		}
	}
	out, err := s.meView(ctx, u)
	if err != nil {
		return nil, err
	}
	return api.UpdateMe200JSONResponse(out), nil
}

func (s *apiServer) ChangePassword(ctx context.Context, req api.ChangePasswordRequestObject) (api.ChangePasswordResponseObject, error) {
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	err := s.profiles.ChangePassword(ctx, adminRequest(ctx), req.Body.CurrentPassword, req.Body.NewPassword)
	switch {
	case errors.Is(err, users.ErrTooManyTries):
		return nil, &problem{status: http.StatusTooManyRequests, reason: api.ReasonCodeRateLimited, retryAfter: 60}
	case errors.Is(err, users.ErrWrongPassword):
		return nil, &problem{status: http.StatusForbidden, reason: api.ReasonCodeForbidden, code: "password.current_wrong", detail: err.Error()}
	case errors.Is(err, password.ErrBusy):
		return nil, errBusy()
	case err != nil:
		return nil, adminError(err)
	}
	return api.ChangePassword204Response{}, nil
}

func (s *apiServer) SetMyAvatar(ctx context.Context, req api.SetMyAvatarRequestObject) (api.SetMyAvatarResponseObject, error) {
	data, err := io.ReadAll(io.LimitReader(req.Body, users.MaxAvatarBytes+1))
	if err != nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "avatar.unreadable", detail: "cannot read the image"}
	}
	if err := s.profiles.SetAvatar(ctx, adminRequest(ctx), data); err != nil {
		return nil, adminError(err)
	}
	return api.SetMyAvatar204Response{}, nil
}

func (s *apiServer) DeleteMyAvatar(ctx context.Context, _ api.DeleteMyAvatarRequestObject) (api.DeleteMyAvatarResponseObject, error) {
	if err := s.profiles.SetAvatar(ctx, adminRequest(ctx), nil); err != nil {
		return nil, adminError(err)
	}
	return api.DeleteMyAvatar204Response{}, nil
}

func (s *apiServer) GetUserAvatar(ctx context.Context, req api.GetUserAvatarRequestObject) (api.GetUserAvatarResponseObject, error) {
	data, mediaType, err := s.profiles.Avatar(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, adminError(err)
	}
	// The picture is user content: never sniffed, never active (SEC-006).
	h := httpOf(ctx).w.Header()
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox; frame-ancestors 'none'")
	h.Set("Cache-Control", "private, no-cache")
	h.Set("Content-Disposition", "inline")
	if mediaType == "image/jpeg" {
		return api.GetUserAvatar200ImagejpegResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
	}
	return api.GetUserAvatar200ImagepngResponse{Body: bytes.NewReader(data), ContentLength: int64(len(data))}, nil
}

func (s *apiServer) ResetPassword(ctx context.Context, req api.ResetPasswordRequestObject) (api.ResetPasswordResponseObject, error) {
	pw, err := s.profiles.ResetPassword(ctx, adminRequest(ctx), req.Id.String())
	switch {
	case errors.Is(err, password.ErrBusy):
		return nil, errBusy()
	case err != nil:
		return nil, adminError(err)
	}
	// The temporary password must not stay in any cache.
	httpOf(ctx).w.Header().Set("Cache-Control", "no-store")
	return api.ResetPassword200JSONResponse(api.PasswordReset{Password: pw}), nil
}

func (s *apiServer) GetFavorites(ctx context.Context, _ api.GetFavoritesRequestObject) (api.GetFavoritesResponseObject, error) {
	ids, err := s.users.Favorites(ctx, adminRequest(ctx))
	if err != nil {
		return nil, adminError(err)
	}
	return api.GetFavorites200JSONResponse(api.Favorites{ServerIds: uuids(ids)}), nil
}

func (s *apiServer) SetFavorites(ctx context.Context, req api.SetFavoritesRequestObject) (api.SetFavoritesResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	in := make([]string, 0, len(req.Body.ServerIds))
	for _, id := range req.Body.ServerIds {
		in = append(in, id.String())
	}
	ids, err := s.users.SetFavorites(ctx, adminRequest(ctx), in)
	if err != nil {
		return nil, adminError(err)
	}
	return api.SetFavorites200JSONResponse(api.Favorites{ServerIds: uuids(ids)}), nil
}
