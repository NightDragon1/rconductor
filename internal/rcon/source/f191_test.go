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

// plainServer answers each command with reply on a new connection to it;
// the right password is always accepted.
func plainServer(t *testing.T, reply func(c net.Conn, id uint32, command string)) string {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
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
			id := binary.LittleEndian.Uint32(rest)
			if binary.LittleEndian.Uint32(rest[4:]) == 3 {
				_, _ = c.Write(squadPacket(id, 2, ""))
				continue
			}
			reply(c, id, string(rest[8:len(rest)-2]))
		}
	}()
	return ln.Addr().String()
}

func dialNone(t *testing.T, addr string) *Conn {
	t.Helper()
	c, err := Adapter{}.DialEndpoint(t.Context(), rcon.Endpoint{Addr: addr, Secret: "right", EndMarker: "none"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn)
}

// TestF191FirstCommandTimesOut: the very first command of a connection
// without an end marker runs into its time limit. Its late answer never
// becomes that of the second command, whatever id it has.
func TestF191FirstCommandTimesOut(t *testing.T) {
	for name, own := range map[string]bool{"id 0": false, "own id": true} {
		t.Run(name, func(t *testing.T) {
			goOn := make(chan struct{})
			c := dialNone(t, plainServer(t, func(c net.Conn, id uint32, command string) {
				if command == "slow" {
					<-goOn
				}
				if !own {
					id = 0
				}
				_, _ = c.Write(squadPacket(id, 0, "answer to "+command))
			}))
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer cancel()
			var ne net.Error
			if got, err := c.Execute(ctx, "slow"); got != "" || !errors.Is(err, rcon.ErrBroken) || !errors.As(err, &ne) || !ne.Timeout() {
				t.Errorf("first command = %q, %v, want a time limit and ErrBroken", got, err)
			}
			close(goOn)
			ctx2, cancel2 := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel2()
			if got, err := c.Execute(ctx2, "second"); got != "" || err == nil {
				t.Errorf("second command = %q, %v, want an error on the closed connection", got, err)
			}
		})
	}
}

// TestF191SecondPacket: a second packet that waits before the next command
// ends the connection instead of answering that command.
func TestF191SecondPacket(t *testing.T) {
	for name, own := range map[string]bool{"id 0": false, "own id": true} {
		t.Run(name, func(t *testing.T) {
			c := dialNone(t, plainServer(t, func(c net.Conn, id uint32, command string) {
				if !own {
					id = 0
				}
				_, _ = c.Write(append(squadPacket(id, 0, command+" part 1"), squadPacket(id, 0, command+" part 2")...))
			}))
			if got, err := c.Execute(t.Context(), "first"); err != nil || got != "first part 1" {
				t.Fatalf("first command = %q, %v", got, err)
			}
			if got, err := c.Execute(t.Context(), "second"); got != "" || !errors.Is(err, rcon.ErrBroken) {
				t.Errorf("second command = %q, %v, want ErrBroken", got, err)
			}
		})
	}
}

// TestF199IdleCheck: the check between two commands does not drop a packet
// nobody waits for. Without an end marker the rest of an answer may follow
// it, so the connection ends and no later command gets that rest.
func TestF199IdleCheck(t *testing.T) {
	rest := make(chan struct{})
	c := dialNone(t, plainServer(t, func(c net.Conn, _ uint32, command string) {
		if command == "first" {
			_, _ = c.Write(append(squadPacket(0, 0, "first part 1"), squadPacket(0, 0, "first part 2")...))
			<-rest
			_, _ = c.Write(squadPacket(0, 0, "first part 3"))
			return
		}
		_, _ = c.Write(squadPacket(0, 0, "answer to "+command))
	}))
	if got, err := c.Execute(t.Context(), "first"); err != nil || got != "first part 1" {
		t.Fatalf("first command = %q, %v", got, err)
	}
	if err := c.Alive(); !errors.Is(err, rcon.ErrBroken) {
		t.Errorf("idle check with a packet waiting = %v, want ErrBroken", err)
	}
	close(rest)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if got, err := c.Execute(ctx, "second"); got != "" || err == nil {
		t.Errorf("second command = %q, %v, want an error on the closed connection", got, err)
	}
}
