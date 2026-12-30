// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package connmgr

import (
	"slices"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
	"github.com/NightDragon1/rconductor/internal/rcon/telnet"
)

// TestPROT004TelnetServer: commands and messages of a Telnet server
// pass the manager; the pattern of the profile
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
