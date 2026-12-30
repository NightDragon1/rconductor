// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package connmgr

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/battleye"
	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
	"github.com/NightDragon1/rconductor/internal/rcon/telnet"
	"github.com/NightDragon1/rconductor/internal/rcon/webrcon"
)

const protocolPassword = "Mk-secret/a?b"

// connected runs a manager with one server at addr and waits for its
// sign-in; the changes of the status and the messages come in channels. The
// password must be in no log at the end.
func connected(t *testing.T, target Target, a rcon.Adapter, opts Options) (*Manager, chan Status, chan string) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	target.ID, target.Name, target.Password, target.Usable = "s", "s", protocolPassword, true
	src := &fakeSource{targets: map[string]Target{"s": target}}
	states, messages := make(chan Status, 64), make(chan string, 64)
	opts.OnStatus = func(_ string, s Status) { states <- s }
	opts.OnMessage = func(id, text string) { messages <- id + ": " + text }
	opts.MaxBackoff = 50 * time.Millisecond
	logs := &lockedBuf{}
	m := New(rcon.Registry{target.Protocol: a}, src, slog.New(slog.NewJSONHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})), opts)
	t.Cleanup(func() {
		cancel()
		m.Wait()
		if strings.Contains(logs.String(), "Mk-") {
			t.Error("the password is in the log")
		}
	})
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	await(t, states, Connected)
	return m, states, messages
}

// await reads from ch until want comes.
func await[T comparable](t *testing.T, ch chan T, want T) {
	t.Helper()
	deadline := time.After(15 * time.Second)
	for {
		select {
		case got := <-ch:
			if got == want {
				return
			}
		case <-deadline:
			t.Fatalf("%v never came", want)
		}
	}
}

// TestPROT004WebRCONServer: commands and messages of a WebRCON server pass
// the manager; after a lost connection it signs in again and sends no
// command a second time.
func TestPROT004WebRCONServer(t *testing.T) {
	s, err := rcontest.StartWebRCON(protocolPassword, rcontest.RefuseFrame, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, states, messages := connected(t, Target{Protocol: webrcon.Protocol, Addr: s.Addr}, webrcon.Adapter{}, Options{ProbeInterval: 20 * time.Millisecond, IdleProbe: 50 * time.Millisecond})
	if got, err := m.Execute(t.Context(), "s", "status"); err != nil || got != "status" {
		t.Fatalf("status = %q, %v", got, err)
	}
	s.Send(0, "Generic", "hello")
	await(t, messages, "s: hello")
	s.DropConnections()
	await(t, states, Connected)
	s.Send(0, "Generic", "again")
	await(t, messages, "s: again")
	if got, err := m.Execute(t.Context(), "s", "players"); err != nil || got != "players" {
		t.Errorf("players = %q, %v", got, err)
	}
	if got := s.Commands(); !slices.Equal(got, []string{"status", "players"}) {
		t.Errorf("the server got %q", got)
	}
}

// TestPROT004BattlEyeServer: the same with BattlEye; a server that forgot
// the sign-in does not answer the empty command, so the manager signs in
// again.
func TestPROT004BattlEyeServer(t *testing.T) {
	s, err := rcontest.StartBattlEye(protocolPassword, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, states, messages := connected(t, Target{Protocol: battleye.Protocol, Addr: s.Addr}, battleye.Adapter{},
		Options{ProbeInterval: 20 * time.Millisecond, IdleProbe: 50 * time.Millisecond, ProbeTimeout: time.Second})
	if got, err := m.Execute(t.Context(), "s", "players"); err != nil || got != "players" {
		t.Fatalf("players = %q, %v", got, err)
	}
	s.Send(0, "hello")
	await(t, messages, "s: hello")
	s.Forget()
	await(t, states, Connected)
	s.Send(0, "again")
	await(t, messages, "s: again")
	if got, err := m.Execute(t.Context(), "s", "bans"); err != nil || got != "bans" {
		t.Errorf("bans = %q, %v", got, err)
	}
	if got := s.Commands(); !slices.Equal(got, []string{"players", "bans"}) {
		t.Errorf("the server got %q", got)
	}
}

// TestPROT004TelnetServer: the same with Telnet; the pattern of the profile
// reaches the adapter, so the line of the log each command causes is in no
// answer, and nothing the server writes becomes a message (D-416).
func TestPROT004TelnetServer(t *testing.T) {
	s, err := rcontest.StartTelnet(protocolPassword, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	m, states, messages := connected(t, Target{Protocol: telnet.Protocol, Addr: s.Addr, LogPattern: `^\d{4}-\d\d-\d\dT\S+ \S+ INF `}, telnet.Adapter{}, Options{ProbeInterval: 20 * time.Millisecond})
	if got, err := m.Execute(t.Context(), "s", "echo one"); err != nil || got != "one" {
		t.Fatalf("echo one = %q, %v", got, err)
	}
	s.DropConnections()
	await(t, states, Connected)
	if got, err := m.Execute(t.Context(), "s", "echo two"); err != nil || got != "two" {
		t.Errorf("echo two = %q, %v", got, err)
	}
	if got := s.Commands(); !slices.Equal(got, []string{"echo one", "echo two"}) {
		t.Errorf("the server got %q", got)
	}
	if len(messages) != 0 {
		t.Errorf("message %q", <-messages)
	}
}
