// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/logging"
)

// codeRequestInvalid is the code of a request the generated code or the
// Go library refuses; their texts have no code of their own.
const codeRequestInvalid = "request.invalid"

// problem is an error that maps to Problem Details.
type problem struct {
	status int
	reason api.ReasonCode
	// code names the text of detail as area.reason and params holds its
	// values, for the translation in the interface (NFR-007).
	code       string
	detail     string
	params     map[string]any
	retryAfter int // seconds; 0 means no Retry-After header
}

func (p *problem) Error() string { return p.detail }

// errBusy answers when the panel is out of capacity, for example all
// password hashing slots are in use (Design 3.5).
func errBusy() error {
	return &problem{status: http.StatusServiceUnavailable, reason: api.ReasonCodeBusy, code: "panel.busy", detail: "busy, try again", retryAfter: 1}
}

func errUnauthenticated() error {
	return &problem{status: http.StatusUnauthorized, reason: api.ReasonCodeUnauthenticated}
}

func (s *apiServer) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var p *problem
	if errors.As(err, &p) {
		if p.retryAfter > 0 {
			w.Header().Set("Retry-After", strconv.Itoa(p.retryAfter))
		}
		WriteProblemCode(w, p.status, p.reason, p.code, p.detail, p.params)
		return
	}
	if s.log != nil {
		s.log.Error("request failed", slog.String(logging.KeyRequestID, RequestID(r.Context())), slog.Any("err", err))
	}
	WriteProblem(w, http.StatusInternalServerError, "", "")
}

// WriteProblem writes an RFC 9457 Problem Details response.
func WriteProblem(w http.ResponseWriter, status int, reason api.ReasonCode, detail string) {
	WriteProblemCode(w, status, reason, "", detail, nil)
}

// WriteProblemCode is WriteProblem with the code of the text and its
// values (NFR-007); an empty code and no params are left out.
func WriteProblemCode(w http.ResponseWriter, status int, reason api.ReasonCode, code, detail string, params map[string]any) {
	p := api.Problem{
		Type:   "about:blank",
		Title:  http.StatusText(status),
		Status: status,
	}
	if reason != "" {
		p.Reason = &reason
	}
	if code != "" {
		p.Code = &code
	}
	p.Params = paramsPtr(params)
	if detail != "" {
		p.Detail = &detail
	}
	if id := w.Header().Get(HeaderRequestID); id != "" {
		p.RequestId = &id
	}
	w.Header().Set("Content-Type", "application/problem+json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(p)
}

// paramsPtr leaves empty values out of an answer.
func paramsPtr(params map[string]any) *map[string]any {
	if len(params) == 0 {
		return nil
	}
	return &params
}
