// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package connmgr

import (
	"slices"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon/battleye"
	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

// TestPROT004BattlEyeServer: commands and messages of a BattlEye
// server pass the manager; a server that forgot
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
