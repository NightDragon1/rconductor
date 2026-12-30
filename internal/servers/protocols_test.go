// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package servers

import (
	"context"
	"log/slog"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/connmgr"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/profiles"
	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/battleye"
	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
	"github.com/NightDragon1/rconductor/internal/rcon/telnet"
	"github.com/NightDragon1/rconductor/internal/rcon/webrcon"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// TestPROT004ConnectionTest: the connection test with the shipped profiles
// of WebRCON, BattlEye and Telnet knows a wrong password and a closed port;
// a saved server connects, and the password is in neither log nor audit.
func TestPROT004ConnectionTest(t *testing.T) {
	const password = "Mk-secret/a?b"
	web, err := rcontest.StartWebRCON(password, rcontest.RefuseFrame, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer web.Close()
	be, err := rcontest.StartBattlEye(password, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer be.Close()
	tel, err := rcontest.StartTelnet(password, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tel.Close()

	st := storetest.New(t)
	logs := &lockedBuffer{}
	log := logging.New(logs, "panel", config.Log{Format: "json", Level: slog.LevelDebug}).Module("servers")
	c := perm.NewChecker(st, log)
	f := &fixture{t: t, st: st, c: c, svc: NewService(st, c, newBox(t), log), ids: map[string]string{}}
	f.ids["admin"] = storetest.CreateUser(t, st, storetest.User{Pseudonym: "admin", Role: "rcon_admin"})
	if err := profiles.NewImporter(st, log, os.DirFS("../../profiles"), t.TempDir()).Sync(t.Context()); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	m := connmgr.New(rcon.Registry{webrcon.Protocol: webrcon.Adapter{}, battleye.Protocol: battleye.Adapter{}, telnet.Protocol: telnet.Adapter{}}, f.svc, log,
		connmgr.Options{DialTimeout: 2 * time.Second})
	f.svc.SetConnections(m)
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	defer m.Wait()
	defer cancel()

	var lc net.ListenConfig
	closed, err := lc.Listen(ctx, "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	_ = closed.Close()
	for slug, addr := range map[string]string{"rust": web.Addr, "dayz": be.Addr, "7-days-to-die": tel.Addr} {
		var profile string
		if err := st.DB.QueryRowContext(ctx, `SELECT id FROM game_profiles WHERE slug = ?`, slug).Scan(&profile); err != nil {
			t.Fatalf("profile %s: %v", slug, err)
		}
		for _, tc := range []struct{ addr, password, want string }{
			{addr, password, ConnectionOK}, {addr, "Mk-wrong", ConnectionAuthFailed}, {closed.Addr().String(), password, ConnectionUnreachable},
		} {
			host, port := hostPort(t, tc.addr)
			r, err := f.svc.TestConnection(ctx, f.as("admin"), ConnectionData{ProfileIDs: &[]string{profile}, Host: &host, Port: &port, Password: secretOf(tc.password)})
			if err != nil || r.Result != tc.want {
				t.Errorf("%s: %q, %v, want %s", slug, r.Result, err, tc.want)
			}
		}
		host, port := hostPort(t, addr)
		name := slug
		sv, err := f.svc.Create(ctx, f.as("admin"), Input{Name: &name, ProfileIDs: &[]string{profile}, Host: &host, Port: &port, Password: secretOf(password)})
		if err != nil {
			t.Fatal(err)
		}
		waitStatus(t, f.svc, sv.ID, connmgr.Connected)
	}
	if strings.Contains(logs.String(), "Mk-") {
		t.Error("the password is in the log")
	}
	var tests, leaks int
	if err := st.DB.QueryRowContext(ctx, `SELECT count(*), count(CASE WHEN payload LIKE '%Mk-%' THEN 1 END) FROM audit_log`).Scan(&tests, &leaks); err != nil {
		t.Fatal(err)
	}
	if tests < 12 || leaks != 0 {
		t.Errorf("%d audit entries, %d with the password", tests, leaks)
	}
}
