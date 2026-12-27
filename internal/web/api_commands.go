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
	"github.com/NightDragon1/rconductor/internal/commands"
)

// commandError maps refusals of the pipeline to Design 3.5.
func commandError(err error) error {
	var denied *commands.DeniedError
	switch {
	case errors.As(err, &denied):
		switch denied.Reason {
		case commands.ReasonInvalid:
			if denied.Detail == "" {
				return &problem{status: http.StatusUnprocessableEntity, reason: api.ReasonCodeInvalid, code: "command.length", detail: "empty or too long after cleaning"}
			}
			return &problem{status: http.StatusUnprocessableEntity, reason: api.ReasonCodeInvalid, code: denied.Code, detail: denied.Detail, params: denied.Params}
		case commands.ReasonMessageTooLong:
			// The message with sender and prefix is longer than the server
			// takes; it is never cut (CMD-020, D-081).
			return &problem{status: http.StatusBadRequest, reason: api.ReasonCodeMessageTooLong, code: "command.too_long", detail: "message too long for the server"}
		case commands.ReasonRateLimited:
			return &problem{status: http.StatusTooManyRequests, reason: api.ReasonCodeRateLimited,
				retryAfter: max(1, int(math.Ceil(denied.RetryAfter.Seconds())))}
		default:
			return &problem{status: http.StatusForbidden, reason: api.ReasonCode(denied.Reason)}
		}
	case errors.Is(err, commands.ErrUnavailable):
		return &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeServerUnavailable}
	case errors.Is(err, commands.ErrBusy):
		return &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeBusy, retryAfter: 1}
	case errors.Is(err, commands.ErrTimeout):
		return &problem{status: http.StatusGatewayTimeout, reason: api.ReasonCodeTimeout, code: "command.timeout", detail: err.Error()}
	}
	return adminError(err)
}

func (s *apiServer) SendCommand(ctx context.Context, req api.SendCommandRequestObject) (api.SendCommandResponseObject, error) {
	if req.Body == nil {
		return nil, bodyRequired()
	}
	r, err := s.commands.Send(ctx, adminRequest(ctx), req.Id.String(), req.Body.Command)
	if err != nil {
		return nil, commandError(err)
	}
	return api.SendCommand200JSONResponse(commandResult(r)), nil
}

// commandResult is the answer of a single command: result ok, or error
// with reason command_failed when the game reported it as failed (D-073).
func commandResult(r commands.Result) api.CommandResult {
	id, _ := uuid.Parse(r.RequestID)
	out := api.CommandResult{
		RequestId: id, Ts: r.TS, Command: r.Command, Response: r.Response, Truncated: r.Truncated,
		Result: api.CommandResultResultOk,
	}
	if r.Result == commands.ResultError {
		out.Result = api.CommandResultResultError
	}
	if r.Reason != "" {
		reason := api.ReasonCode(r.Reason)
		out.Reason = &reason
	}
	return out
}

func (s *apiServer) GetHistory(ctx context.Context, req api.GetHistoryRequestObject) (api.GetHistoryResponseObject, error) {
	limit, cursor := 0, ""
	if req.Params.Limit != nil {
		limit = *req.Params.Limit
	}
	if req.Params.Cursor != nil {
		cursor = *req.Params.Cursor
	}
	own := req.Params.Own != nil && *req.Params.Own
	entries, next, err := s.commands.History(ctx, adminRequest(ctx), req.Id.String(), limit, cursor, own)
	if err != nil {
		return nil, adminError(err)
	}
	page := api.HistoryPage{Items: make([]api.HistoryEntry, 0, len(entries)), NextCursor: strPtr(next)}
	for _, e := range entries {
		id, _ := uuid.Parse(e.RequestID)
		h := api.HistoryEntry{
			RequestId: id, Ts: e.TS, UserId: uuidPtr(e.UserID), Pseudonym: strPtr(e.Pseudonym), Role: strPtr(e.Role),
			Command: e.Command, Response: strPtr(e.Response), Result: api.HistoryEntryResult(e.Result), Reason: strPtr(e.Reason),
		}
		if e.Truncated {
			h.Truncated = &e.Truncated
		}
		page.Items = append(page.Items, h)
	}
	return api.GetHistory200JSONResponse(page), nil
}

func (s *apiServer) ListAllowedCommands(ctx context.Context, req api.ListAllowedCommandsRequestObject) (api.ListAllowedCommandsResponseObject, error) {
	a, err := s.commands.AllowedCommands(ctx, adminRequest(ctx), req.Id.String())
	if err != nil {
		return nil, adminError(err)
	}
	out := api.AllowedCommands{FreeInput: a.FreeInput, Commands: make([]api.CatalogCommand, 0, len(a.Commands))}
	if a.PlayerPattern != "" {
		out.PlayerPattern = &a.PlayerPattern
	}
	for _, c := range a.Commands {
		out.Commands = append(out.Commands, toAPICatalog(c))
	}
	return api.ListAllowedCommands200JSONResponse(out), nil
}
