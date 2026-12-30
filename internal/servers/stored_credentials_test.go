// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package servers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/connmgr"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/httpapi/httpapitest"
	"github.com/NightDragon1/rconductor/internal/users"
)

// seenConns keeps every target a connection test opens; every server shows
// the certificate seenPin and takes every password.
type seenConns struct{ tried []connmgr.Target }

var seenPin = strings.Repeat("ab", 32)

func (*seenConns) Reload(context.Context, string) error { return nil }
func (*seenConns) Status(string) (connmgr.Status, time.Time) {
	return connmgr.Connected, time.Time{}
}
func (c *seenConns) Try(_ context.Context, t connmgr.Target) error {
	c.tried = append(c.tried, t)
	return nil
}
func (*seenConns) Certificate(context.Context, string, string) (rcon.Certificate, bool, error) {
	return rcon.Certificate{Fingerprint: seenPin}, true, nil
}

// ways are the shipped profiles of every protocol and dialect, with the
// way the credentials take (Design 5.7, PROT-001 to PROT-006).
var ways = []struct{ slug, protocol, dialect string }{
	{"minecraft-java", "source-rcon", ""},
	{"rust", "webrcon", ""},
	{"dayz", "battleye", ""},
	{"7-days-to-die", "telnet", ""},
	{"satisfactory", "http-api", "satisfactory"},
	{"palworld-rest", "http-api", "palworld"},
}

func (h *httpFixture) shipped(t *testing.T, slug string) string {
	t.Helper()
	var id string
	if err := h.f.st.DB.QueryRow(`SELECT id FROM game_profiles WHERE slug = ?`, slug).Scan(&id); err != nil {
		t.Fatalf("profile %s: %v", slug, err)
	}
	return id
}

func wantOtherProtocol(t *testing.T, what string, err error) {
	t.Helper()
	var inv *users.InvalidError
	if !errors.As(err, &inv) || inv.Code != "server.other_protocol" {
		t.Errorf("%s = %v, want server.other_protocol", what, err)
	}
}

// TestF192StoredCredentialsKeepTheirWay (D-050, D-076): a connection test
// and a change of a server use the stored password only with the protocol
// and the dialect it was stored for, at the same address and at another.
// With a password typed in, the test really connects the new way.
func TestF192StoredCredentialsKeepTheirWay(t *testing.T) {
	h := newHTTPFixture(t)
	ctx, admin := context.Background(), h.f.as("admin")
	conns := &seenConns{}
	h.svc.SetConnections(conns)
	host, port, elsewhere := "192.0.2.1", 7777, "192.0.2.2"
	for _, from := range ways {
		name := from.slug
		sv, err := h.svc.Create(ctx, admin, Input{Name: &name, ProfileIDs: &[]string{h.shipped(t, from.slug)}, Host: &host, Port: &port,
			Password: secretOf("stored"), TLSFingerprint: &seenPin})
		if err != nil {
			t.Fatal(err)
		}
		for _, to := range ways {
			list := []string{h.shipped(t, to.slug)}
			for _, addr := range []string{host, elsewhere} {
				t.Run(from.slug+" to "+to.slug+" at "+addr, func(t *testing.T) {
					try := func(pw *logging.Secret) ([]connmgr.Target, ConnectionResult, error) {
						conns.tried, h.svc.tests.users = nil, nil // no limit here
						res, err := h.svc.TestConnection(ctx, admin, ConnectionData{ServerID: sv.ID, ProfileIDs: &list, Host: &addr, Port: &port, Password: pw, TLSFingerprint: &seenPin})
						return conns.tried, res, err
					}
					for _, typed := range []string{"typed", "stored"} {
						got, res, err := try(secretOf(typed))
						if err != nil || res.Result != ConnectionOK {
							t.Fatalf("password %q: %+v, %v", typed, res, err)
						}
						if from == to && addr == host && typed == "stored" && to.slug != "satisfactory" {
							if len(got) != 0 { // the running connection answers (SRV-007)
								t.Errorf("unchanged data opened %+v", got)
							}
							continue
						}
						if len(got) != 1 || got[0].Protocol != to.protocol || got[0].Dialect != to.dialect || got[0].Password != logging.Secret(typed) || got[0].Addr != addr+":7777" {
							t.Errorf("password %q opened %+v, want one connection to %s with %s %s", typed, got, addr, to.protocol, to.dialect)
						}
					}
					got, _, err := try(nil)
					if from == to {
						if err != nil {
							t.Errorf("same way without a password: %v", err)
						}
						return
					}
					wantOtherProtocol(t, "test without a password", err)
					for _, c := range got {
						t.Errorf("the stored password went out: %s %s to %s", c.Protocol, c.Dialect, c.Addr)
					}
					_, err = h.svc.Update(ctx, admin, sv.ID, Input{Version: h.f.version(sv.ID), ProfileIDs: &list, Host: &addr, TLSFingerprint: &seenPin})
					wantOtherProtocol(t, "change without a password", err)
				})
			}
		}
	}
}

// TestF192WithoutProfiles: a server whose list is gone has a password for an
// unknown dialect of its protocol; a new one needs a new password.
func TestF192WithoutProfiles(t *testing.T) {
	h := newHTTPFixture(t)
	ctx, admin := context.Background(), h.f.as("admin")
	conns := &seenConns{}
	h.svc.SetConnections(conns)
	name, host, port := "bare", "192.0.2.1", 7777
	sv, err := h.svc.Create(ctx, admin, Input{Name: &name, ProfileIDs: &[]string{h.shipped(t, "satisfactory")}, Host: &host, Port: &port,
		Password: secretOf("stored"), TLSFingerprint: &seenPin})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.f.st.DB.Exec(`DELETE FROM server_profiles WHERE server_id = ?`, sv.ID); err != nil {
		t.Fatal(err)
	}
	list := []string{h.shipped(t, "palworld-rest")}
	_, err = h.svc.TestConnection(ctx, admin, ConnectionData{ServerID: sv.ID, ProfileIDs: &list})
	wantOtherProtocol(t, "test", err)
	_, err = h.svc.Update(ctx, admin, sv.ID, Input{Version: h.f.version(sv.ID), ProfileIDs: &list})
	wantOtherProtocol(t, "change", err)
	if len(conns.tried) != 0 {
		t.Errorf("the stored password went out %d times", len(conns.tried))
	}
}

// TestF192OnTheWire: the same with real sockets, from the API with a trusted
// certificate to the one without TLS.
func TestF192OnTheWire(t *testing.T) {
	h := newHTTPFixture(t)
	ctx, admin := context.Background(), h.f.as("admin")
	game := httpapitest.Start(httpapitest.Fixtures["satisfactory"], apiToken, 0, func(string) string { return "ok" })
	t.Cleanup(game.Close)
	var credentials atomic.Int64
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			credentials.Add(1)
		}
		_, _ = w.Write([]byte(`{"version":"v1.1.0"}`))
	}))
	t.Cleanup(other.Close)
	name := "wire"
	host, port := hostPort(t, game.Addr())
	sv, err := h.svc.Create(ctx, admin, Input{Name: &name, ProfileIDs: &[]string{h.shipped(t, "satisfactory")}, Host: &host, Port: &port,
		Password: secretOf(apiToken), TLSFingerprint: &game.Fingerprint})
	if err != nil {
		t.Fatal(err)
	}
	host, port = hostPort(t, other.Listener.Addr().String())
	in := ConnectionData{ServerID: sv.ID, ProfileIDs: &[]string{h.shipped(t, "palworld-rest")}, Host: &host, Port: &port, Password: secretOf("typed")}
	if r, err := h.svc.TestConnection(ctx, admin, in); err != nil || r.Result != ConnectionOK || credentials.Load() == 0 {
		t.Fatalf("with a new password: %+v, %v after %d requests with credentials", r, err, credentials.Load())
	}
	credentials.Store(0)
	in.Password = nil
	_, err = h.svc.TestConnection(ctx, admin, in)
	wantOtherProtocol(t, "test without a password", err)
	if n := credentials.Load(); n != 0 {
		t.Errorf("%d requests with the stored password", n)
	}
}
