// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/auth/password"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/users"
)

func toAPIInvite(i users.Invite) api.Invite {
	id, _ := uuid.Parse(i.ID)
	by, _ := uuid.Parse(i.CreatedBy)
	out := api.Invite{
		Id: id, CreatedBy: by, Role: api.Role(i.Role), TemplateUserId: uuidPtr(i.TemplateUserID),
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, UsedAt: i.UsedAt, UsedBy: uuidPtr(i.UsedBy),
	}
	// The rights model 1.4 (ROLE-015).
	if i.Status != "" {
		st := api.InviteStatus(i.Status)
		zs := make([]uuid.UUID, 0, len(i.ZoneIDs))
		for _, z := range i.ZoneIDs {
			if u := uuidPtr(z); u != nil {
				zs = append(zs, *u)
			}
		}
		out.Status, out.ZoneIds, out.CommandListId, out.ClaimedBy = &st, &zs, uuidPtr(i.CommandListID), uuidPtr(i.ClaimedBy)
		out.MayManageSupporters = &i.MayManageSupporters
		if i.ClaimedPseudonym != "" {
			out.ClaimedPseudonym = &i.ClaimedPseudonym
		}
	}
	return out
}

// inviteURL is the link for an invitee; the token goes into the fragment,
// which browsers never send to a server.
func (s *apiServer) inviteURL(ctx context.Context, token string) string {
	base := s.expectedOrigin(httpOf(ctx).r)
	if u := s.proxies.PublicURL; u != nil {
		base = u.String()
	}
	for len(base) > 0 && base[len(base)-1] == '/' {
		base = base[:len(base)-1]
	}
	return base + "/invite#" + token
}

func (s *apiServer) ListInvites(ctx context.Context, _ api.ListInvitesRequestObject) (api.ListInvitesResponseObject, error) {
	list, err := s.invites.ListZoneInvites(ctx, adminRequest(ctx))
	if err != nil {
		return nil, adminError(err)
	}
	out := api.InviteList{Items: make([]api.Invite, 0, len(list))}
	for _, i := range list {
		out.Items = append(out.Items, toAPIInvite(i))
	}
	return api.ListInvites200JSONResponse(out), nil
}

func (s *apiServer) CreateInvite(ctx context.Context, req api.CreateInviteRequestObject) (api.CreateInviteResponseObject, error) {
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	in := users.ZoneInviteInput{Role: perm.Role(req.Body.Role), CommandListID: idOf(req.Body.CommandListId),
		MayManageSupporters: req.Body.MayManageSupporters != nil && *req.Body.MayManageSupporters}
	if req.Body.ZoneIds != nil {
		for _, z := range *req.Body.ZoneIds {
			in.ZoneIDs = append(in.ZoneIDs, z.String())
		}
	}
	// An invitation bound to an existing account has no token and no link
	// (F-RC4-1, D-281).
	in.UserID = idOf(req.Body.UserId)
	inv, token, err := s.invites.CreateInZones(ctx, adminRequest(ctx), in)
	if err != nil {
		return nil, adminError(err)
	}
	if in.UserID != "" {
		return api.CreateInvite201JSONResponse(api.InviteCreated{Invite: toAPIInvite(inv)}), nil
	}
	url := s.inviteURL(ctx, token)
	return api.CreateInvite201JSONResponse(api.InviteCreated{Invite: toAPIInvite(inv), Token: &token, Url: &url}), nil
}

func (s *apiServer) DeleteInvite(ctx context.Context, req api.DeleteInviteRequestObject) (api.DeleteInviteResponseObject, error) {
	if err := s.invites.Delete(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, adminError(err)
	}
	return api.DeleteInvite204Response{}, nil
}

func (s *apiServer) RedeemInvite(ctx context.Context, req api.RedeemInviteRequestObject) (api.RedeemInviteResponseObject, error) {
	if req.Body == nil || s.invites == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	u, err := s.invites.Redeem(ctx, req.Body.Token, req.Body.Pseudonym, req.Body.Password, RequestID(ctx), req.Body.Language)
	switch {
	case errors.Is(err, users.ErrInviteInvalid):
		return nil, &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound, code: "invite.invalid", detail: err.Error()}
	case errors.Is(err, password.ErrBusy):
		return nil, errBusy()
	case err != nil:
		return nil, adminError(err)
	}
	id, _ := uuid.Parse(u.ID)
	return api.RedeemInvite201JSONResponse(api.SessionUser{Id: id, Pseudonym: u.Pseudonym, Role: api.Role(u.Role), Language: req.Body.Language}), nil
}
