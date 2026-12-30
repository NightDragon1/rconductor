// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"net/http"

	"github.com/google/uuid"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/users"
)

func toAPIList(l users.CommandList) api.CommandList {
	id, _ := uuid.Parse(l.ID)
	owner, _ := uuid.Parse(l.OwnerID)
	out := api.CommandList{Id: id, Name: l.Name, OwnerId: owner, AreaKey: &l.AreaKey, Entries: []api.CommandListEntry{}}
	for _, e := range l.Entries {
		out.Entries = append(out.Entries, api.CommandListEntry{Path: e.Path, Passable: e.Passable})
	}
	return out
}

func entriesOf(in *[]api.CommandListEntry) *[]users.Entry {
	if in == nil {
		return nil
	}
	out := make([]users.Entry, 0, len(*in))
	for _, e := range *in {
		out = append(out, users.Entry{Path: e.Path, Passable: e.Passable})
	}
	return &out
}

func (s *apiServer) ListCommandLists(ctx context.Context, req api.ListCommandListsRequestObject) (api.ListCommandListsResponseObject, error) {
	area := ""
	if req.Params.Area != nil {
		area = *req.Params.Area
	}
	ls, err := s.users.CommandListsOf(ctx, adminRequest(ctx), area, req.Params.Unused != nil && *req.Params.Unused)
	if err != nil {
		return nil, adminError(err)
	}
	out := api.CommandListList{Items: make([]api.CommandList, 0, len(ls))}
	for _, l := range ls {
		// The empty key is an area too: the servers without a server admin.
		if req.Params.Area == nil || l.AreaKey == area {
			out.Items = append(out.Items, s.apiList(ctx, l))
		}
	}
	return api.ListCommandLists200JSONResponse(out), nil
}

func (s *apiServer) CreateCommandList(ctx context.Context, req api.CreateCommandListRequestObject) (api.CreateCommandListResponseObject, error) {
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	var entries []users.Entry
	if e := entriesOf(req.Body.Entries); e != nil {
		entries = *e
	}
	if req.Body.AreaKey == nil {
		_, err := s.users.CreateCommandList(ctx, adminRequest(ctx))
		return nil, adminError(err)
	}
	l, err := s.users.CreateCommandListIn(ctx, adminRequest(ctx), req.Body.Name, *req.Body.AreaKey, entries)
	if err != nil {
		return nil, adminError(err)
	}
	return api.CreateCommandList201JSONResponse(s.apiList(ctx, l)), nil
}

func (s *apiServer) GetCommandList(ctx context.Context, req api.GetCommandListRequestObject) (api.GetCommandListResponseObject, error) {
	l, err := s.users.CommandList(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, adminError(err)
	}
	return api.GetCommandList200JSONResponse(s.apiList(ctx, l)), nil
}

func (s *apiServer) UpdateCommandList(ctx context.Context, req api.UpdateCommandListRequestObject) (api.UpdateCommandListResponseObject, error) {
	if req.Body == nil {
		return nil, &problem{status: http.StatusBadRequest, reason: api.ReasonCodeInvalid, code: "request.body_required", detail: "body required"}
	}
	l, err := s.users.UpdateCommandList(ctx, adminRequest(ctx), req.Id.String(), req.Body.Name, entriesOf(req.Body.Entries), ifMatch(req.Params.IfMatch))
	if err != nil {
		return nil, adminError(err)
	}
	return api.UpdateCommandList200JSONResponse(s.apiList(ctx, l)), nil
}

func (s *apiServer) DeleteCommandList(ctx context.Context, req api.DeleteCommandListRequestObject) (api.DeleteCommandListResponseObject, error) {
	if err := s.users.DeleteCommandList(ctx, adminRequest(ctx), req.Id.String()); err != nil {
		return nil, adminError(err)
	}
	return api.DeleteCommandList204Response{}, nil
}

// apiList adds the stored version (revision 2.4 candidate 24).
func (s *apiServer) apiList(ctx context.Context, l users.CommandList) api.CommandList {
	out := toAPIList(l)
	out.Version = s.listVersions(ctx)[l.ID]
	return out
}
