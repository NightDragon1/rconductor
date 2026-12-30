// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package source

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon"
)

// TestPROT005Palworld: a Palworld server (v1.1.1.106792) answers every
// command with one packet of the id 0; the texts are recorded from it.
func TestPROT005Palworld(t *testing.T) {
	answers := map[string]string{
		"ShowPlayers": "name,playeruid,steamid\n",
		"Info":        "Welcome to Pal Server[v1.1.1.106792] Test\n",
		"nosuch":      "Unknown command\n",
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer func() { _ = c.Close() }()
		for {
			var head [4]byte
			if _, err := io.ReadFull(c, head[:]); err != nil {
				return
			}
			rest := make([]byte, binary.LittleEndian.Uint32(head[:]))
			if _, err := io.ReadFull(c, rest); err != nil {
				return
			}
			id, typ, body := binary.LittleEndian.Uint32(rest), binary.LittleEndian.Uint32(rest[4:]), string(rest[8:len(rest)-2])
			if typ == 3 {
				if body != "right" {
					id = 1<<32 - 1
				}
				_, _ = c.Write(squadPacket(id, 2, ""))
				continue
			}
			if body == "Save" {
				time.Sleep(200 * time.Millisecond) // answers too late
			}
			_, _ = c.Write(squadPacket(0, 0, answers[body]))
		}
	}()
	c, err := Adapter{}.DialEndpoint(t.Context(), rcon.Endpoint{Addr: ln.Addr().String(), Secret: "right", EndMarker: "none"})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	for _, cmd := range []string{"ShowPlayers", "Info", "nosuch", "ShowPlayers"} {
		ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
		got, err := c.Execute(ctx, cmd)
		cancel()
		if err != nil || got != answers[cmd] {
			t.Fatalf("%s = %q, %v, want %q", cmd, got, err, answers[cmd])
		}
	}
	if err := c.(*Conn).Ping(t.Context()); err != nil || errors.Is(c.(*Conn).Alive(), io.EOF) {
		t.Errorf("idle check: %v", err)
	}
	// Without an id the late answer would become that of the next command.
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if got, err := c.Execute(ctx, "Save"); got != "" || !errors.Is(err, rcon.ErrBroken) {
		t.Errorf("late answer: %q, %v", got, err)
	}
	if got, err := c.Execute(t.Context(), "Info"); err == nil {
		t.Errorf("command after the late answer = %q", got)
	}
}
