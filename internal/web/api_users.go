// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/servers"
	"github.com/NightDragon1/rconductor/internal/users"
)

// adminRequest describes the caller for the administration modules.
func adminRequest(ctx context.Context) users.Request {
	p, _ := principal(ctx)
	return users.Request{
		Actor: perm.Actor{ID: p.UserID, Role: perm.Role(p.Role)}, Pseudonym: p.Pseudonym,
		SessionRef: p.SessionRef(), SessionID: p.SessionHash, RequestID: RequestID(ctx),
	}
}

// adminError maps errors of the administration modules to Problem Details.
func adminError(err error) error {
	var inv *users.InvalidError
	var conflict *users.ConflictError
	switch {
	case errors.Is(err, users.ErrBusy):
		return &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeBusy, retryAfter: 5, code: "panel.busy", detail: "busy, try again"}
	case errors.Is(err, servers.ErrContainerBound):
		return &problem{status: http.StatusConflict, reason: api.ReasonCodeContainerBound, code: "server.container_bound", detail: err.Error()}
	case errors.Is(err, users.ErrNotFound):
		return &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound}
	case errors.As(err, &conflict):
		// A double assignment names its reason (ROLE-014 Rev 3).
		return &problem{status: http.StatusConflict, reason: api.ReasonCode(conflict.Reason()), code: conflict.Code, detail: conflict.Detail}
	case errors.Is(err, users.ErrConflict):
		return &problem{status: http.StatusConflict, reason: api.ReasonCodeConflict, code: "request.changed", detail: "changed by someone else since it was read"}
	case errors.Is(err, users.ErrOwnTOTPRequired):
		return &problem{status: http.StatusConflict, reason: api.ReasonCodeOwnTotpRequired, code: "totp.own_required", detail: err.Error()}
	case errors.Is(err, users.ErrPreconditionRequired):
		return &problem{status: http.StatusPreconditionRequired, reason: api.ReasonCodePreconditionRequired, code: "request.precondition", detail: "If-Match with the version read before is required"}
	case errors.Is(err, users.ErrForbidden):
		return &problem{status: http.StatusForbidden, reason: api.ReasonCodeForbidden, code: "request.forbidden", detail: err.Error()}
	case errors.As(err, &inv):
		return &problem{status: http.StatusUnprocessableEntity, reason: api.ReasonCodeInvalid, code: inv.Code, detail: inv.Detail, params: inv.Params}
	}
	return err
}

func toAPIUser(u users.User) api.User {
	id, _ := uuid.Parse(u.ID)
	out := api.User{
		Id: id, Pseudonym: u.Pseudonym, Role: api.Role(u.Role), Contacts: u.Contacts, HasAvatar: u.HasAvatar,
		Disabled: u.Disabled, IsEmergency: u.IsEmergency, SupportersAllowed: u.SupportersAllowed,
		CreatedAt: u.CreatedAt, LastLoginAt: u.LastLoginAt, TotpEnabled: u.TOTPEnabled, EmailSet: u.EmailSet,
	}
	if u.FirstName != "" {
		out.FirstName = &u.FirstName
	}
	if u.LastName != "" {
		out.LastName = &u.LastName
	}
	v := versionString(u.Version)
	out.Version = &v
	out.DeletionAt = u.DeletionAt
	if u.ApproveSupporterInvites {
		out.ApproveSupporterInvites = &u.ApproveSupporterInvites
	}
	return out
}

func (s *apiServer) ListUsers(ctx context.Context, req api.ListUsersRequestObject) (api.ListUsersResponseObject, error) {
	var f users.Filter
	if req.Params.Role != nil {
		f.Role = perm.Role(*req.Params.Role)
	}
	if req.Params.Q != nil {
		f.Query = *req.Params.Q
	}
	list, err := s.users.List(ctx, adminRequest(ctx), f)
	if err != nil {
		return nil, adminError(err)
	}
	out := api.UserList{Items: make([]api.User, 0, len(list))}
	for _, u := range list {
		out.Items = append(out.Items, toAPIUser(u))
	}
	return api.ListUsers200JSONResponse(out), nil
}

func (s *apiServer) GetUser(ctx context.Context, req api.GetUserRequestObject) (api.GetUserResponseObject, error) {
	u, err := s.users.Get(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, adminError(err)
	}
	return api.GetUser200JSONResponse(toAPIUser(u)), nil
}

func (s *apiServer) UpdateUser(ctx context.Context, req api.UpdateUserRequestObject) (api.UpdateUserResponseObject, error) {
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	var u users.Update
	if req.Body.Role != nil {
		r := perm.Role(*req.Body.Role)
		u.Role = &r
	}
	u.Disabled = req.Body.Disabled
	u.SupportersAllowed = req.Body.SupportersAllowed
	u.FirstName, u.LastName = req.Body.FirstName, req.Body.LastName
	u.Email = req.Body.Email
	u.Version = ifMatch(req.Params.IfMatch)
	got, err := s.users.Update(ctx, adminRequest(ctx), req.Id.String(), u)
	if err != nil {
		return nil, adminError(err)
	}
	return api.UpdateUser200JSONResponse(toAPIUser(got)), nil
}

func (s *apiServer) DeleteUser(ctx context.Context, req api.DeleteUserRequestObject) (api.DeleteUserResponseObject, error) {
	if err := s.users.Delete(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, adminError(err)
	}
	return api.DeleteUser204Response{}, nil
}

func (s *apiServer) EndUserSessions(ctx context.Context, req api.EndUserSessionsRequestObject) (api.EndUserSessionsResponseObject, error) {
	if err := s.users.EndSessions(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, adminError(err)
	}
	return api.EndUserSessions204Response{}, nil
}

func uuidPtr(s string) *uuid.UUID {
	if s == "" {
		return nil
	}
	id, err := uuid.Parse(s)
	if err != nil {
		return nil
	}
	return &id
}

func idOf(p *uuid.UUID) string {
	if p == nil {
		return ""
	}
	return p.String()
}
