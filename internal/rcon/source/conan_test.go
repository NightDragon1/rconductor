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

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// conanServer answers as a Conan Exiles server does: every packet with the
// id of the packet before it, also of one on an earlier connection, and
// always with the type 2. The texts are recorded from it.
func conanServer(t *testing.T, last uint32) string {
	t.Helper()
	answers := map[string]string{
		"listplayers":          "Idx | Char name | Player name | User ID | Platform ID | Platform Name\n",
		"broadcast hello":      "Message has been broadcast.",
		"kickplayer index 999": "No player with index 999.",
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	serve := func(c net.Conn) {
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
			before := last
			last = id
			switch {
			case typ == 3 && body != "right":
				_, _ = c.Write(squadPacket(1<<32-1, 2, "Authentication failed."))
				return
			case typ == 3:
				_, _ = c.Write(squadPacket(before, 2, "Authenticated."))
			case body == "listbans":
				time.Sleep(200 * time.Millisecond) // answers too late
				fallthrough
			default:
				_, _ = c.Write(squadPacket(before, 2, answers[body]))
			}
		}
	}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			serve(c)
		}
	}()
	return ln.Addr().String()
}

// TestPROT005Conan: sign-in and answers although no id fits. The id of the
// last packet can be the one a new connection usually starts with.
func TestPROT005Conan(t *testing.T) {
	for _, last := range []uint32{0, 1, 77} {
		addr := conanServer(t, last)
		dial := func(password string) (rcon.Conn, error) {
			ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			return Adapter{}.DialEndpoint(ctx, rcon.Endpoint{Addr: addr, Secret: logging.Secret(password), EndMarker: "none"})
		}
		if _, err := dial("wrong"); !errors.Is(err, rcon.ErrAuth) {
			t.Errorf("last id %d, wrong password: %v, want ErrAuth", last, err)
		}
		for range 2 {
			c, err := dial("right")
			if err != nil {
				t.Fatalf("last id %d: %v", last, err)
			}
			for cmd, want := range map[string]string{
				"listplayers":          "Idx | Char name | Player name | User ID | Platform ID | Platform Name\n",
				"broadcast hello":      "Message has been broadcast.",
				"kickplayer index 999": "No player with index 999.",
			} {
				ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
				got, err := c.Execute(ctx, cmd)
				cancel()
				if err != nil || got != want {
					t.Errorf("last id %d: %s = %q, %v, want %q", last, cmd, got, err, want)
				}
			}
			_ = c.Close()
		}
		// The late answer must not become that of the next command.
		c, err := dial("right")
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		if got, err := c.Execute(ctx, "listbans"); got != "" || !errors.Is(err, rcon.ErrBroken) {
			t.Errorf("late answer: %q, %v", got, err)
		}
		cancel()
		if got, err := c.Execute(t.Context(), "listplayers"); err == nil {
			t.Errorf("command after the late answer = %q", got)
		}
		_ = c.Close()
	}
}
