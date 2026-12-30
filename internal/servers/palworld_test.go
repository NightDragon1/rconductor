// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package servers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/NightDragon1/rconductor/internal/connmgr"
)

// TestPROT006WithoutCertificate: a server with the REST API of Palworld is
// tested and stored without a certificate, also when a fingerprint is sent
// along; a wrong password is auth_failed, a closed port unreachable, and
// the password is in no log.
func TestPROT006WithoutCertificate(t *testing.T) {
	h := newHTTPFixture(t)
	ctx := context.Background()
	const password = "Mk-palworld"
	var tries atomic.Int64
	game := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		tries.Add(1)
		if u, p, _ := r.BasicAuth(); u != "admin" || p != password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		_, _ = w.Write([]byte(`{"version":"v1.1.0"}`))
	}))
	defer game.Close()
	var profile string
	if err := h.f.st.DB.QueryRowContext(ctx, `SELECT id FROM game_profiles WHERE slug = 'palworld-rest'`).Scan(&profile); err != nil {
		t.Fatalf("profile palworld-rest: %v", err)
	}
	host, port := hostPort(t, game.Listener.Addr().String())
	pin := strings.Repeat("ab", 32)
	test := func(password string, port int) ConnectionResult {
		t.Helper()
		r, err := h.svc.TestConnection(ctx, h.f.as("admin"), ConnectionData{ProfileIDs: &[]string{profile}, Host: &host, Port: &port, Password: secretOf(password), TLSFingerprint: &pin})
		if err != nil {
			t.Fatal(err)
		}
		if r.Fingerprint != "" || !r.NotAfter.IsZero() {
			t.Errorf("result with a certificate: %+v", r)
		}
		return r
	}
	if r := test(password, port); r.Result != ConnectionOK || tries.Load() != 1 {
		t.Errorf("right password = %+v after %d requests", r, tries.Load())
	}
	if r := test("Mk-wrong", port); r.Result != ConnectionAuthFailed {
		t.Errorf("wrong password = %+v", r)
	}
	name := "Pals"
	sv, err := h.svc.Create(ctx, h.f.as("admin"), Input{Name: &name, ProfileIDs: &[]string{profile}, Host: &host, Port: &port, Password: secretOf(password), TLSFingerprint: &pin})
	if err != nil {
		t.Fatal(err)
	}
	if sv.TLSFingerprint != "" {
		t.Errorf("stored fingerprint %q", sv.TLSFingerprint)
	}
	waitStatus(t, h.svc, sv.ID, connmgr.Connected)
	game.Close()
	if r := test(password, port); r.Result != ConnectionUnreachable {
		t.Errorf("closed port = %+v", r)
	}
	if l := h.logs.String(); strings.Contains(l, "Mk-") {
		t.Error("the password is in the log")
	}
}
