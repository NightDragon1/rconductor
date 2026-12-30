// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package source

import (
	"context"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon"
)

// squadServer answers like a Squad server, after the client of SquadJS
// (core/rcon.js): a packet of type 0 gets no answer, an empty command gets
// an empty answer, and after every empty answer a second packet follows
// that says it is 10 bytes long but has 7 bytes more. Chat comes unasked
// as type 1.
type squadServer struct {
	addr   string
	mute   atomic.Bool // the end marker gets no answer
	empty  atomic.Int64
	split  bool // the surplus bytes come in their own segment
	answer func(string) string
}

func startSquad(t *testing.T, split bool, answer func(string) string) *squadServer {
	t.Helper()
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	s := &squadServer{addr: ln.Addr().String(), split: split, answer: answer}
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go s.serve(c)
		}
	}()
	return s
}

func squadPacket(id, typ uint32, body string) []byte {
	b := binary.LittleEndian.AppendUint32(nil, uint32(10+len(body))) //nolint:gosec // test data
	b = binary.LittleEndian.AppendUint32(b, id)
	b = binary.LittleEndian.AppendUint32(b, typ)
	return append(append(b, body...), 0, 0)
}

func (s *squadServer) serve(c net.Conn) {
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
		switch {
		case typ == 3:
			_, _ = c.Write(append(squadPacket(id, 0, ""), squadPacket(id, 2, "")...))
		case typ != 2:
		case body == "":
			s.empty.Add(1)
			if s.mute.Load() {
				continue
			}
			s.emptyAnswer(c, id)
		default:
			_, _ = c.Write(squadPacket(0, 1, "[ChatAll] someone : "+body))
			out := s.answer(body)
			if out == "" {
				s.emptyAnswer(c, id)
			}
			for len(out) > 0 {
				n := min(len(out), 4096)
				_, _ = c.Write(squadPacket(id, 0, out[:n]))
				out = out[n:]
			}
		}
	}
}

func (s *squadServer) emptyAnswer(c net.Conn, id uint32) {
	b := append(squadPacket(id, 0, ""), squadPacket(id, 0, "")...)
	surplus := []byte{0, 1, 0, 0, 0, 0, 0}
	if !s.split {
		_, _ = c.Write(append(b, surplus...))
		return
	}
	_, _ = c.Write(b)
	time.Sleep(20 * time.Millisecond) // two segments on the wire
	_, _ = c.Write(surplus)
}

func dialSquad(t *testing.T, s *squadServer) *Conn {
	t.Helper()
	c, err := Adapter{}.DialEndpoint(t.Context(), rcon.Endpoint{Addr: s.addr, Secret: "secret", EndMarker: "empty_command"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn)
}

// TestPROT005EmptyCommand: with the end marker empty_command long and
// empty answers arrive whole, chat never mixes in, and the surplus bytes
// after an empty answer do not break the connection, neither for the next
// command nor for the checks while idle.
func TestPROT005EmptyCommand(t *testing.T) {
	long := strings.Repeat("ID: 1 | Name: Player\n", 1200) // 25 200 bytes, 7 packets
	for _, split := range []bool{false, true} {
		s := startSquad(t, split, func(cmd string) string {
			switch cmd {
			case "ListPlayers":
				return long
			case "Quiet":
				return ""
			}
			return "ok: " + cmd
		})
		c := dialSquad(t, s)
		for range 3 {
			for cmd, want := range map[string]string{"ListPlayers": long, "Quiet": "", "ShowNextMap": "ok: ShowNextMap"} {
				if got, err := c.Execute(t.Context(), cmd); err != nil || got != want {
					t.Fatalf("split %v, %s = %d bytes, %v, want %d", split, cmd, len(got), err, len(want))
				}
			}
			if err := c.Ping(t.Context()); err != nil {
				t.Fatalf("split %v, ping: %v", split, err)
			}
			if err := c.Alive(); err != nil {
				t.Fatalf("split %v, alive: %v", split, err)
			}
		}
		if n := s.empty.Load(); n != 12 {
			t.Errorf("split %v: %d empty commands for 9 commands and 3 pings, want 12", split, n)
		}
	}
}

// TestPROT005NoEndMarker: when the marker gets no answer the command ends
// with the timeout, and the next one gets its own answer.
func TestPROT005NoEndMarker(t *testing.T) {
	s := startSquad(t, false, func(cmd string) string { return "ok: " + cmd })
	c := dialSquad(t, s)
	s.mute.Store(true)
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	var ne net.Error
	if got, err := c.Execute(ctx, "first"); got != "" || !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("without the marker = %q, %v, want a timeout", got, err)
	}
	s.mute.Store(false)
	if got, err := c.Execute(t.Context(), "second"); err != nil || got != "ok: second" {
		t.Errorf("next command = %q, %v", got, err)
	}
}

// TestPROT005SquadWrongPassword: a Squad server closes the connection
// without a packet after a wrong password. A server that keeps the default
// end marker answers one, so there the same end is a lost connection.
func TestPROT005SquadWrongPassword(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = io.ReadFull(c, make([]byte, len(squadPacket(1, 3, "wrong"))))
			_ = c.Close()
		}
	}()
	for marker, want := range map[string]bool{"empty_command": true, "empty_response": false} {
		_, err := Adapter{}.DialEndpoint(t.Context(), rcon.Endpoint{Addr: ln.Addr().String(), Secret: "wrong", EndMarker: marker})
		if err == nil || errors.Is(err, rcon.ErrAuth) != want {
			t.Errorf("%s: %v, auth failed must be %v", marker, err, want)
		}
	}
}
