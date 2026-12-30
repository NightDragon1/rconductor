// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package httpapitest has a fake game server per http-api dialect for the
// common test suite (D-071). A new dialect adds its Fixture to Fixtures;
// the suite then runs for it as for every other. A dialect without TLS has
// tests of its own.
package httpapitest

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon/httpapi"
)

// Fixture answers like the game server of one dialect.
type Fixture interface {
	// Handler accepts token only and answers a console command with run;
	// an answer made with Failed is the game's "failed" with that text.
	// It reports players as the number online.
	Handler(token string, players int, run func(command string) string) http.Handler
}

// Fixtures holds one fake server per dialect, by dialect name.
var Fixtures = map[string]Fixture{
	"satisfactory": Satisfactory{},
}

// Names lists the dialects the suite runs for: all with a certificate and
// a token.
func Names() []string {
	return slices.DeleteFunc(httpapi.Names(), httpapi.Unencrypted)
}

// failedMark starts an answer of run that the game reports as failed.
const failedMark = "\x00failed\x00"

// Failed is the answer of run for a command the game ran and reported as
// failed, with text as its output.
func Failed(text string) string { return failedMark + text }

// Server is a fake game server over TLS with its own certificate.
type Server struct {
	*httptest.Server
	// Fingerprint is the SHA-256 of the server's certificate.
	Fingerprint string
	// Authorized counts requests that carried an Authorization header.
	Authorized atomic.Int64
	// Requests counts all requests.
	Requests atomic.Int64
	// Redirect makes every answer a redirect to another host.
	Redirect atomic.Bool
}

// Start runs the fake server of a dialect.
func Start(f Fixture, token string, players int, run func(command string) string) *Server {
	return start(f, nil, token, players, run)
}

// StartWithCertificate runs the fake server with the given certificate,
// such as an expired one from ExpiredCertificate.
func StartWithCertificate(f Fixture, cert tls.Certificate, token string, players int, run func(command string) string) *Server {
	return start(f, &cert, token, players, run)
}

// ExpiredCertificate is a self-signed certificate for 127.0.0.1 whose
// validity ended a day ago.
func ExpiredCertificate() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	now := time.Now()
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "expired"},
		NotBefore:    now.Add(-48 * time.Hour),
		NotAfter:     now.Add(-24 * time.Hour),
		IPAddresses:  []net.IP{net.IPv4(127, 0, 0, 1)},
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

func start(f Fixture, cert *tls.Certificate, token string, players int, run func(command string) string) *Server {
	s := &Server{}
	inner := f.Handler(token, players, run)
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.Requests.Add(1)
		if r.Header.Get("Authorization") != "" {
			s.Authorized.Add(1)
		}
		if s.Redirect.Load() {
			http.Redirect(w, r, "https://elsewhere.invalid/api/v1", http.StatusFound)
			return
		}
		inner.ServeHTTP(w, r)
	}))
	if cert != nil {
		s.TLS = &tls.Config{Certificates: []tls.Certificate{*cert}}
	}
	s.StartTLS()
	s.Fingerprint = httpapi.Fingerprint(s.Certificate().Raw)
	return s
}

// Addr is host:port of the server.
func (s *Server) Addr() string { return s.Listener.Addr().String() }

// Satisfactory is the fake Satisfactory dedicated server.
type Satisfactory struct{}

// Handler answers HealthCheck, QueryServerState and RunCommand on /api/v1.
func (Satisfactory) Handler(token string, players int, run func(string) string) http.Handler {
	write := func(w http.ResponseWriter, status int, v any) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(v)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/v1" {
			write(w, http.StatusNotFound, map[string]string{"errorCode": "not_found"})
			return
		}
		var req struct {
			Function string `json:"function"`
			Data     struct {
				Command string `json:"command"`
			} `json:"data"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			write(w, http.StatusBadRequest, map[string]string{"errorCode": "invalid_request"})
			return
		}
		if req.Function == "HealthCheck" {
			write(w, http.StatusOK, map[string]any{"data": map[string]string{"health": "healthy", "serverCustomData": ""}})
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+token {
			write(w, http.StatusUnauthorized, map[string]string{"errorCode": "invalid_token", "errorMessage": "invalid token"})
			return
		}
		switch req.Function {
		case "QueryServerState":
			write(w, http.StatusOK, map[string]any{"data": map[string]any{"serverGameState": map[string]any{
				"activeSessionName": "test", "numConnectedPlayers": players, "playerLimit": 4,
			}}})
		case "RunCommand":
			out, ok := run(req.Data.Command), true
			if text, failed := strings.CutPrefix(out, failedMark); failed {
				out, ok = text, false
			}
			write(w, http.StatusOK, map[string]any{"data": map[string]any{"commandResult": out, "returnValue": ok}})
		default:
			write(w, http.StatusBadRequest, map[string]string{"errorCode": "unknown_function"})
		}
	})
}
