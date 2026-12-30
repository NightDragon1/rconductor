// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package reference checks the servers for tests in internal/rcon/rcontest
// with clients of others, so that adapter and test server cannot share a
// wrong idea of a protocol (PROT-004). It is a module of its own: the
// clients never become dependencies of the panel. Run it with
//
//	go -C internal/rcon/testdata/reference test ./...
package reference

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/gorcon/telnet"
	"github.com/gorcon/websocket"
	battleye "github.com/multiplay/go-battleye"

	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

const password = "secret"

func TestWebRCON(t *testing.T) {
	s, err := rcontest.StartWebRCON(password, rcontest.RefuseFrame, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := websocket.Dial(s.Addr, "wrong"); !errors.Is(err, websocket.ErrAuthFailed) {
		t.Errorf("wrong password: %v", err)
	}
	c, err := websocket.Dial(s.Addr, password)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if got, err := c.Execute("status"); err != nil || got != "status" {
		t.Errorf("status = %q, %v", got, err)
	}
}

func TestTelnet(t *testing.T) {
	s, err := rcontest.StartTelnet(password, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := telnet.Dial(s.Addr, "wrong"); !errors.Is(err, telnet.ErrAuthFailed) {
		t.Errorf("wrong password: %v", err)
	}
	c, err := telnet.Dial(s.Addr, password, telnet.SetClearResponse(true))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if got, err := c.Execute("echo hello"); err != nil || got != "hello" {
		t.Errorf("echo = %q, %v", got, err)
	}
}

func TestBattlEye(t *testing.T) {
	const long = "Players on server: one two three four"
	s, err := rcontest.StartBattlEye(password, func(cmd string) [][]byte {
		if cmd == "players" {
			p := rcontest.BattlEyeParts(long, 3)
			slices.Reverse(p)
			return p
		}
		return [][]byte{[]byte(cmd)}
	})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	if _, err := battleye.NewClient(s.Addr, "wrong"); err == nil {
		t.Error("wrong password accepted")
	}
	c, err := battleye.NewClient(s.Addr, password)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	for cmd, want := range map[string]string{"version": "version", "players": long} {
		if got, err := c.Exec(cmd); err != nil || got != want {
			t.Errorf("%s = %q, %v", cmd, got, err)
		}
	}
	s.Send(0, "hello")
	select {
	case got := <-c.Messages():
		if got != "hello" {
			t.Errorf("message %q", got)
		}
	case <-time.After(5 * time.Second):
		t.Error("no message")
	}
}
