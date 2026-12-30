// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"time"

	"golang.org/x/sync/semaphore"

	"github.com/NightDragon1/rconductor/internal/api"
)

// Request bodies are bounded (T-025): JSON takes far more memory than its
// bytes when decoded, so its limit is small, and smaller still for the
// operations open to anyone. Only a profile picture of 1 MiB needs more, and
// a change of the server admins: the contract allows 1000 servers with 64
// admins each, about 2.6 MB.
const (
	MaxBody        = 256 << 10
	MaxPublicBody  = 16 << 10
	MaxPictureBody = 2 << 20
	MaxAdminsBody  = 3 << 20
)

// A body under its limit can still take many times its size when decoded,
// and the rights of an operation are checked after that, so the bodies of a
// session of any role count (T-025). So only this many bytes of bodies are in work at once, and more wait
// up to bodyWait. Four of the largest bodies fit; everyday ones are far smaller.
const (
	decodeBudget  = 1 << 20
	pictureBudget = 4 * MaxPictureBody
	bodyWait      = 5 * time.Second
	pictureRead   = 10 * time.Second
	// actionWrite is above the 70 s an action may take.
	actionWrite = 80 * time.Second
	// backupWrite is what a backup or its download may take (NFR-022).
	backupWrite = 10 * time.Minute
)

// publicBody reports whether path takes a body without a session: the
// login with its second step, the invitation, the recovery of the second
// factor (AUTH-008) and the confirmation link of an address (D-211).
func publicBody(path string) bool {
	for _, p := range []string{"/auth/login", "/auth/login/totp", "/invites/redeem", "/auth/recovery", "/auth/recovery/redeem",
		"/email-confirmations/lookup", "/email-confirmations/confirm"} {
		if strings.HasSuffix(path, p) {
			return true
		}
	}
	return false
}

// adminsChange reports whether path takes a change of the server admins.
func adminsChange(path string) bool {
	return path == APIBase+"/server-admins/preview" || path == APIBase+"/server-admins/apply"
}

// APIPolicy is the Content-Security-Policy of every answer that is not the
// interface: nothing may load or frame it (SEC-009).
const APIPolicy = "default-src 'none'; frame-ancestors 'none'"

// withBodyLimit refuses a body over the limit by its declared length and cuts
// one of unknown length there.
func withBodyLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		limit := int64(MaxBody)
		switch {
		case publicBody(r.URL.Path):
			limit = MaxPublicBody
		case strings.HasSuffix(r.URL.Path, "/me/avatar"):
			limit = MaxPictureBody
		case adminsChange(r.URL.Path):
			limit = MaxAdminsBody // for the RCON admin alone, see requireSession
		}
		if r.ContentLength > limit {
			WriteProblemCode(w, http.StatusRequestEntityTooLarge, api.ReasonCodeInvalid, "request.too_large", "the request is too large", nil)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, limit)
		if r.ContentLength < 0 && publicBody(r.URL.Path) {
			// Decoding would call a chunked body over the limit invalid.
			body, err := io.ReadAll(r.Body)
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				WriteProblemCode(w, http.StatusRequestEntityTooLarge, api.ReasonCodeInvalid, "request.too_large", "the request is too large", nil)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(body))
		}
		// An action may take longer than the usual write deadline.
		if strings.HasSuffix(r.URL.Path, "/actions") {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(actionWrite))
		}
		if longBackup(r) {
			_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(backupWrite))
		}
		next.ServeHTTP(w, r)
	})
}

// longBackup reports whether r writes or downloads a backup.
func longBackup(r *http.Request) bool {
	rest, ok := strings.CutPrefix(r.URL.Path, APIBase+"/backups")
	return ok && (r.Method == http.MethodPost && rest == "" || r.Method == http.MethodGet && strings.HasSuffix(rest, "/file"))
}

// limitBodies keeps the bodies in work within their budgets. It reads a JSON
// body first, so that a slow sender holds no part of the budget; a picture
// is too large for that and takes its part before it is read. Operations open
// to anyone stay outside: their bodies are small, and without a session nobody
// must be able to use up what the signed-in users need. The generated code
// applies middleware per request, so the budgets live in the server.
func (s *apiServer) limitBodies(next http.Handler) http.Handler {
	take := func(w http.ResponseWriter, r *http.Request, budget *semaphore.Weighted, n int64) bool {
		ctx, cancel := context.WithTimeout(r.Context(), bodyWait)
		defer cancel()
		if err := budget.Acquire(ctx, n); err != nil {
			w.Header().Set("Retry-After", "5")
			WriteProblemCode(w, http.StatusServiceUnavailable, api.ReasonCodeBusy, "panel.busy", "the panel is busy, try again", nil)
			return false
		}
		return true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet || r.Method == http.MethodHead || r.ContentLength == 0 || publicBody(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/me/avatar") {
			if take(w, r, s.pictures, MaxPictureBody) {
				defer s.pictures.Release(MaxPictureBody)
				// A slow upload holds its part of the budget only briefly.
				_ = http.NewResponseController(w).SetReadDeadline(time.Now().Add(pictureRead))
				next.ServeHTTP(w, r)
			}
			return
		}
		size := min(r.ContentLength, MaxBody)
		if size < 0 {
			size = MaxBody
		}
		var body bytes.Buffer
		body.Grow(int(size) + bytes.MinRead)
		if _, err := body.ReadFrom(r.Body); err != nil {
			var tooLarge *http.MaxBytesError
			if errors.As(err, &tooLarge) {
				WriteProblemCode(w, http.StatusRequestEntityTooLarge, api.ReasonCodeInvalid, "request.too_large", "the request is too large", nil)
			} else {
				WriteProblemCode(w, http.StatusBadRequest, api.ReasonCodeInvalid, "request.unreadable", "the request could not be read", nil)
			}
			return
		}
		// A body over the whole budget is in work alone.
		n := min(int64(body.Len()), decodeBudget)
		if !take(w, r, s.decode, n) {
			return
		}
		defer s.decode.Release(n)
		r.Body = io.NopCloser(&body)
		next.ServeHTTP(w, r)
	})
}

// withSecurityHeaders sets the headers every answer carries (SEC-009).
// The interface replaces the policy with its own (internal/webui); other
// handlers may set a stricter one.
func withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", APIPolicy)
		next.ServeHTTP(w, r)
	})
}
