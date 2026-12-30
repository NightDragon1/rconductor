// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"golang.org/x/sync/semaphore"

	"github.com/NightDragon1/rconductor/internal/agents"
	"github.com/NightDragon1/rconductor/internal/api"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/cache"
	"github.com/NightDragon1/rconductor/internal/commands"
	"github.com/NightDragon1/rconductor/internal/diag"
	"github.com/NightDragon1/rconductor/internal/events"
	"github.com/NightDragon1/rconductor/internal/features"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/logmask"
	"github.com/NightDragon1/rconductor/internal/mail"
	"github.com/NightDragon1/rconductor/internal/messages"
	"github.com/NightDragon1/rconductor/internal/ops/backup"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/servers"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/users"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// publicOperations need no session; every other operation is rejected
// with 401 unless a valid session is present (default deny).
// The names are the generated Go method names of the operations.
var publicOperations = map[string]bool{"Login": true, "RedeemInvite": true, "LoginCode": true, "RequestRecovery": true, "RedeemRecovery": true, "GetAbout": true,
	"LookupEmailConfirmation": true, "ConfirmEmail": true}

// whileMustChange are the only operations a user with a forced password
// change may call (AUTH-010).
var whileMustChange = map[string]bool{"ChangePassword": true, "Logout": true, "GetSession": true, "GetAbout": true,
	"LookupEmailConfirmation": true, "ConfirmEmail": true}

// apiServer implements the generated strict server interface.
type apiServer struct {
	agents   *agents.Service
	runtime  RuntimeSource
	hub      *events.Hub
	cache    *cache.Cache
	commands *commands.Service
	servers  *servers.Service
	store    *store.Store
	auth     *auth.Service
	perm     *perm.Checker
	users    *users.Service
	mail     *mail.Service
	messages *messages.Service
	diag     *diag.Service
	masking  *logmask.Settings
	invites  *users.Invites
	profiles *users.Profiles
	log      *slog.Logger
	proxies  Proxies
	// decode and pictures bound the bodies in work (limitBodies).
	decode   *semaphore.Weighted
	pictures *semaphore.Weighted
	features *features.Set
	zones    *zones.Service
	backups  *backup.Backuper
}

var _ api.StrictServerInterface = (*apiServer)(nil)

func (s *apiServer) handler() api.ServerInterface {
	return api.NewStrictHandlerWithOptions(s, []api.StrictMiddlewareFunc{s.featureGate, s.authenticate}, api.StrictHTTPServerOptions{
		RequestErrorHandlerFunc: func(w http.ResponseWriter, _ *http.Request, err error) {
			WriteProblemCode(w, http.StatusBadRequest, api.ReasonCodeInvalid, codeRequestInvalid, err.Error(), nil)
		},
		ResponseErrorHandlerFunc: s.writeError,
	})
}

type httpKey struct{}

type httpPair struct {
	w http.ResponseWriter
	r *http.Request
}

type principalKey struct{}

// principal returns the authenticated user of a request.
func principal(ctx context.Context) (auth.Principal, bool) {
	p, ok := ctx.Value(principalKey{}).(auth.Principal)
	return p, ok
}

// requireSession refuses a write without a session before its body is read:
// the generated handlers decode JSON ahead of authenticate, and decoding takes
// many times the memory of the body (T-025). Only the public operations come
// through, under their own small limit (withBodyLimit).
func (s *apiServer) requireSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || publicBody(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if token := readSessionCookie(r); s.auth != nil && token != "" {
			p, err := s.auth.Authenticate(r.Context(), token)
			switch {
			case err == nil:
				if adminsChange(r.URL.Path) && p.Role != string(perm.RCONAdmin) {
					r.Body = http.MaxBytesReader(w, r.Body, MaxBody)
				}
				next.ServeHTTP(w, r)
				return
			case errors.Is(err, auth.ErrUnauthenticated):
				clearSessionCookie(w, r)
			default:
				s.writeError(w, r, err)
				return
			}
		}
		s.writeError(w, r, errUnauthenticated())
	})
}

// authenticate resolves the session cookie for every operation, rejects
// non-public operations without a session, and makes the HTTP request and
// response writer available to the handlers (for cookies).
// featureGate answers an operation of a feature flag that is off like an
// unknown endpoint (NFR-019). authenticate wraps it, so a caller without
// a session gets 401 as for every other operation.
func (s *apiServer) featureGate(next api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
	name, guarded := s.features.ForOperation(operationID)
	if !guarded {
		return next
	}
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		if !s.features.Enabled(ctx, s.store, name) {
			return nil, &problem{status: http.StatusNotFound, reason: api.ReasonCodeNotFound}
		}
		return next(ctx, w, r, request)
	}
}

func (s *apiServer) authenticate(next api.StrictHandlerFunc, operationID string) api.StrictHandlerFunc {
	return func(ctx context.Context, w http.ResponseWriter, r *http.Request, request any) (any, error) {
		ctx = context.WithValue(ctx, httpKey{}, httpPair{w: w, r: r})
		if s.auth != nil {
			if token := readSessionCookie(r); token != "" {
				p, err := s.auth.Authenticate(ctx, token)
				switch {
				case err == nil:
					keepConn(ctx)
					ctx = context.WithValue(ctx, principalKey{}, p)
					// AUTH-006: every request is tied to its session in the log.
					s.log.Debug("request", slog.String(logging.KeyRequestID, RequestID(ctx)),
						slog.String(logging.KeySession, p.SessionRef()), slog.String(logging.KeyUser, p.Pseudonym),
						slog.String(logging.KeyRole, p.Role), slog.String("operation", operationID))
				case errors.Is(err, auth.ErrUnauthenticated):
					clearSessionCookie(w, r)
				default:
					return nil, err
				}
			}
		}
		p, ok := principal(ctx)
		if !ok && !publicOperations[operationID] {
			return nil, errUnauthenticated()
		}
		if ok && p.MustChangePassword && !whileMustChange[operationID] {
			perm.LogDenied(s.log, perm.Denial{
				RequestID: RequestID(ctx), SessionRef: p.SessionRef(), User: p.Pseudonym, Role: perm.Role(p.Role),
				Reason: string(api.ReasonCodePasswordChangeRequired), Action: operationID,
			})
			return nil, &problem{status: http.StatusForbidden, reason: api.ReasonCodePasswordChangeRequired,
				code: "session.password_change_required", detail: "change your password first"}
		}
		// A forced password change comes first; the setup of the second
		// factor follows with the new password (AUTH-010, AUTH-008).
		if ok && p.TOTPSetupRequired && !p.MustChangePassword && !whileTOTPSetup[operationID] {
			perm.LogDenied(s.log, perm.Denial{
				RequestID: RequestID(ctx), SessionRef: p.SessionRef(), User: p.Pseudonym, Role: perm.Role(p.Role),
				Reason: string(api.ReasonCodeTotpSetupRequired), Action: operationID,
			})
			return nil, &problem{status: http.StatusForbidden, reason: api.ReasonCodeTotpSetupRequired,
				code: "session.totp_setup_required", detail: "set up two-factor sign-in first"}
		}
		return next(ctx, w, r, request)
	}
}

func httpOf(ctx context.Context) httpPair {
	h, _ := ctx.Value(httpKey{}).(httpPair)
	return h
}

// checkOrigin rejects write requests whose Origin header does not match the
// panel (CSRF protection together with SameSite, Design 2.1). Browsers send
// Origin on every cross-site and same-site write request. A read that a
// browser marks as coming from another site is refused too: the session
// cookie (SameSite=Lax) goes along with a link, and some reads do work
// (the diagnostic export); the panel's own pages read same-origin.
func (s *apiServer) checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			if site := r.Header.Get("Sec-Fetch-Site"); site == "cross-site" || site == "same-site" {
				WriteProblemCode(w, http.StatusForbidden, api.ReasonCodeForbidden, "request.origin", "origin not allowed", nil)
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if origin := r.Header.Get("Origin"); origin == "" || origin != s.expectedOrigin(r) {
			WriteProblemCode(w, http.StatusForbidden, api.ReasonCodeForbidden, "request.origin", "origin not allowed", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// RequestHeader is the header every API request of the panel's own
// client carries (SEC-014, D-138). A page of another site cannot set it
// without a CORS preflight, which the panel never allows, so a link or a
// form elsewhere never reaches an operation, a read neither.
const RequestHeader = "X-RCD-Request"

// requireRequestHeader refuses a request without X-RCD-Request: 1 before
// anything else (403). The WebSocket upgrade is exempt: a browser cannot
// set headers on it; OpenWebSocket checks its Origin instead (D-142).
func requireRequestHeader(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(RequestHeader) != "1" && r.URL.Path != APIBase+"/ws" {
			WriteProblemCode(w, http.StatusForbidden, api.ReasonCodeForbidden, "request.header_missing", "request header missing", nil)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// expectedOrigin is the origin of RCD_PUBLIC_URL, or else the scheme and
// host the request reached the panel with.
func (s *apiServer) expectedOrigin(r *http.Request) string {
	if u := s.proxies.PublicURL; u != nil {
		return u.Scheme + "://" + u.Host
	}
	scheme := "http"
	if ClientOf(r.Context()).HTTPS {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}
