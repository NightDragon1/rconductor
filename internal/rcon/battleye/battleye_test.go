// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package battleye

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

const marker = "Mk-secret"

func inBubble(t *testing.T, handler func(string) [][]byte, f func(t *testing.T, a Adapter, s *rcontest.BattlEye)) {
	synctest.Test(t, func(t *testing.T) {
		n := rcontest.NewPacketNet()
		s := rcontest.ServeBattlEye(n, marker, handler)
		defer s.Close()
		f(t, Adapter{dial: n.Dial}, s)
	})
}

func dial(t *testing.T, a Adapter) *Conn {
	t.Helper()
	c, err := a.Dial(t.Context(), "192.0.2.1:2306", marker)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn)
}

// TestPROT004SignIn: a wrong password is ErrAuth after one try, a server
// without an answer or a closed port is unreachable; no error names the
// password or the address.
func TestPROT004SignIn(t *testing.T) {
	clean := func(t *testing.T, err error) {
		t.Helper()
		if err == nil || strings.Contains(err.Error(), "Mk-") || strings.Contains(err.Error(), "192.0.2.1") || strings.Contains(err.Error(), "127.0.0.1") {
			t.Errorf("error = %v", err)
		}
	}
	inBubble(t, nil, func(t *testing.T, a Adapter, s *rcontest.BattlEye) {
		_, err := a.Dial(t.Context(), "192.0.2.1:2306", "Mk-wrong")
		if logins, _, _ := s.Counts(); !errors.Is(err, rcon.ErrAuth) || logins != 1 {
			t.Errorf("wrong password: %v after %d sign-ins", err, logins)
		}
		clean(t, err)
	})
	inBubble(t, nil, func(t *testing.T, a Adapter, s *rcontest.BattlEye) {
		s.Close()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		_, err := a.Dial(ctx, "192.0.2.1:2306", marker)
		if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, rcon.ErrAuth) {
			t.Errorf("silent server: %v", err)
		}
		clean(t, err)
	})
	s, err := rcontest.StartBattlEye(marker, nil)
	if err != nil {
		t.Fatal(err)
	}
	s.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	_, err = Adapter{}.Dial(ctx, s.Addr, marker)
	if errors.Is(err, rcon.ErrAuth) {
		t.Errorf("closed port: %v", err)
	}
	clean(t, err)
}

// TestPROT004Parts: the parts of an answer may come swapped and doubled;
// foreign and broken packets in between change nothing.
func TestPROT004Parts(t *testing.T) {
	long := strings.Repeat("0123456789abcdef", 16000) // 256 000 bytes
	inBubble(t, func(cmd string) [][]byte {
		switch cmd {
		case "long":
			return rcontest.BattlEyeParts(long, 255)
		case "swapped":
			p := rcontest.BattlEyeParts("one two three", 3)
			return [][]byte{p[2], p[0], p[2], {0, 3, 3, 'x'}, {0, 4, 1, 'x'}, {0, 0, 0}, p[0], p[1], p[1], []byte("late")}
		case "empty":
			return [][]byte{nil}
		}
		return [][]byte{[]byte(cmd), []byte(cmd)} // doubled
	}, func(t *testing.T, a Adapter, s *rcontest.BattlEye) {
		c := dial(t, a)
		for i := range 300 { // the number passes 255
			want := fmt.Sprint("n", i)
			if got, err := c.Execute(t.Context(), want); err != nil || got != want {
				t.Fatalf("%s = %q, %v", want, got, err)
			}
		}
		for cmd, want := range map[string]string{"long": long, "swapped": "one two three", "empty": ""} {
			if got, err := c.Execute(t.Context(), cmd); err != nil || got != want {
				t.Errorf("%s = %d bytes, %v, want %d", cmd, len(got), err, len(want))
			}
		}
		if n := len(s.Commands()); n != 303 {
			t.Errorf("the server got %d commands, want 303", n)
		}
	})
}

// TestPROT004LostPackets: a lost part or answer ends the command after its
// time as broken, without a second packet of the command.
func TestPROT004LostPackets(t *testing.T) {
	for _, lost := range []string{"part", "answer"} {
		t.Run(lost, func(t *testing.T) {
			inBubble(t, func(string) [][]byte {
				if lost == "part" {
					return rcontest.BattlEyeParts("one two three", 3)[:2]
				}
				return nil
			}, func(t *testing.T, a Adapter, s *rcontest.BattlEye) {
				c := dial(t, a)
				start := time.Now()
				got, err := c.Execute(t.Context(), "restart")
				if got != "" || !errors.Is(err, rcon.ErrBroken) || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 10*time.Second {
					t.Errorf("= %q, %v after %v", got, err, time.Since(start))
				}
				if got := s.Commands(); !slices.Equal(got, []string{"restart"}) {
					t.Errorf("the server got %q, want the command once", got)
				}
				if _, err := c.Execute(t.Context(), "again"); !errors.Is(err, rcon.ErrBroken) || c.Alive() == nil {
					t.Errorf("command on the closed connection: %v", err)
				}
			})
		})
	}
}

// TestPROT004TooLarge: an answer over 1 MiB ends the connection.
func TestPROT004TooLarge(t *testing.T) {
	inBubble(t, func(string) [][]byte { return rcontest.BattlEyeParts(strings.Repeat("x", MaxResponse+1), 255) }, func(t *testing.T, a Adapter, _ *rcontest.BattlEye) {
		c := dial(t, a)
		if got, err := c.Execute(t.Context(), "huge"); got != "" || !errors.Is(err, rcon.ErrTooLarge) || !errors.Is(err, rcon.ErrBroken) {
			t.Errorf("huge = %d bytes, %v", len(got), err)
		}
	})
}

// TestPROT004Messages: each message is acknowledged, a repeated one too but
// passed on once; broken packets are dropped and counted.
func TestPROT004Messages(t *testing.T) {
	inBubble(t, nil, func(t *testing.T, a Adapter, s *rcontest.BattlEye) {
		c := dial(t, a)
		s.Send(0, "before anybody listens")
		synctest.Wait()
		var got []string
		c.OnMessage(func(text string) { got = append(got, text) })
		s.Send(1, "Player #0 one connected")
		s.Send(1, "Player #0 one connected")
		s.Send(2, "Player #0 one connected") // the same text, a new message
		broken := rcontest.BattlEyePacket([]byte("\x02\x03broken"))
		broken[2] ^= 1
		for _, raw := range []string{string(broken), "", "BE", "XX" + string(broken[2:]), string(rcontest.BattlEyePacket([]byte{2})), string(rcontest.BattlEyePacket([]byte{9, 9}))} {
			s.SendRaw([]byte(raw))
		}
		s.Send(255, "last")
		s.Send(0, "first again")
		synctest.Wait()
		want := []string{"Player #0 one connected", "Player #0 one connected", "last", "first again"}
		if !slices.Equal(got, want) {
			t.Errorf("messages = %q, want %q", got, want)
		}
		if _, _, acks := s.Counts(); !slices.Equal(acks, []byte{0, 1, 1, 2, 255, 0}) {
			t.Errorf("acknowledged %v", acks)
		}
		if n := c.invalid.Load(); n != 6 {
			t.Errorf("%d invalid packets counted, want 6", n)
		}
		if out, err := c.Execute(t.Context(), "after"); err != nil || out != "after" {
			t.Errorf("after broken packets = %q, %v", out, err)
		}
		_ = c.Close()
		s.Send(1, "after the end")
		synctest.Wait()
		if len(got) != len(want) {
			t.Errorf("a message after Close: %q", got[len(want):])
		}
	})
}

// TestPROT004KeepsTheSignIn: the empty command keeps a client that sends
// nothing else; without it the server drops it after 45 s.
func TestPROT004KeepsTheSignIn(t *testing.T) {
	inBubble(t, nil, func(t *testing.T, a Adapter, s *rcontest.BattlEye) {
		c := dial(t, a)
		for range 10 {
			time.Sleep(30 * time.Second)
			if err := c.Ping(t.Context()); err != nil {
				t.Fatal(err)
			}
		}
		if got, err := c.Execute(t.Context(), "players"); err != nil || got != "players" {
			t.Errorf("after 5 minutes = %q, %v", got, err)
		}
		time.Sleep(46 * time.Second)
		if err := c.Ping(t.Context()); !errors.Is(err, rcon.ErrBroken) || c.Alive() == nil {
			t.Errorf("dropped by the server: %v", err)
		}
		if _, pings, _ := s.Counts(); pings != 10 {
			t.Errorf("%d empty commands, want 10", pings)
		}
	})
}

func TestPROT004InvalidCommands(t *testing.T) {
	inBubble(t, nil, func(t *testing.T, a Adapter, s *rcontest.BattlEye) {
		c := dial(t, a)
		for _, cmd := range []string{"", "  ", strings.Repeat("x", MaxCommand+1)} {
			if _, err := c.Execute(t.Context(), cmd); err == nil {
				t.Errorf("command %.10q accepted", cmd)
			}
		}
		if _, pings, _ := s.Counts(); len(s.Commands()) != 0 || pings != 0 {
			t.Error("an invalid command was sent")
		}
	})
}
