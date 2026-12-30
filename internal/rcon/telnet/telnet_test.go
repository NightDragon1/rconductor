// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package telnet

import (
	"context"
	"errors"
	"net"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

const (
	marker     = "Mk-secret"
	logPattern = `^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2} \d+\.\d+ (INF|WRN|ERR|EXC) `
)

// inBubble runs f with a server whose connections are in memory.
func inBubble(t *testing.T, handler func(string) (string, bool), f func(t *testing.T, a Adapter, s *rcontest.Telnet)) {
	synctest.Test(t, func(t *testing.T) {
		s := &rcontest.Telnet{Password: marker, Handler: handler}
		f(t, Adapter{dial: func(context.Context, string, string) (net.Conn, error) {
			client, server := net.Pipe()
			go s.Serve(server)
			return client, nil
		}}, s)
	})
}

func dial(t *testing.T, a Adapter, password logging.Secret) (*Conn, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	c, err := a.DialEndpoint(ctx, rcon.Endpoint{Addr: "192.0.2.1:8081", Secret: password, LogPattern: logPattern})
	if err != nil {
		if strings.Contains(err.Error(), "Mk-") || strings.Contains(err.Error(), "192.0.2.1") {
			t.Errorf("the error names the password or the address: %v", err)
		}
		return nil, err
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn), nil
}

func mustDial(t *testing.T, a Adapter) *Conn {
	t.Helper()
	c, err := dial(t, a, marker)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// TestPROT004SignIn: a wrong password is ErrAuth, everything else that is
// no sign-in is unreachable.
func TestPROT004SignIn(t *testing.T) {
	inBubble(t, nil, func(t *testing.T, a Adapter, s *rcontest.Telnet) {
		for _, p := range []logging.Secret{"Mk-wrong", "Mk-wrong\r\nshutdown"} {
			if _, err := dial(t, a, p); !errors.Is(err, rcon.ErrAuth) {
				t.Errorf("wrong password: %v", err)
			}
		}
		if len(s.Commands()) != 0 || s.Connections() != 0 {
			t.Errorf("the server got %q", s.Commands())
		}
	})
	for name, server := range map[string]func(net.Conn){
		"silent":      func(net.Conn) {},
		"closes":      func(c net.Conn) { _ = c.Close() },
		"endless":     func(c net.Conn) { _, _ = c.Write([]byte(strings.Repeat("x", 2*MaxLine))) },
		"no password": func(c net.Conn) { _, _ = c.Write([]byte("Press 'help' to get a list of all commands.\r\n")) },
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				start := time.Now()
				_, err := dial(t, Adapter{dial: func(context.Context, string, string) (net.Conn, error) {
					client, remote := net.Pipe()
					go server(remote)
					return client, nil
				}}, marker)
				if err == nil || errors.Is(err, rcon.ErrAuth) || time.Since(start) > 5*time.Second {
					t.Errorf("%v after %v", err, time.Since(start))
				}
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		if _, err := dial(t, Adapter{dial: func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New("refused at 192.0.2.1 with Mk-secret")
		}}, marker); err == nil || errors.Is(err, rcon.ErrAuth) {
			t.Errorf("closed port: %v", err)
		}
	})
}

// TestPROT004Answers: an answer has neither the greeting nor lines of the
// log nor the marker, long ones arrive whole, and an unknown command shows
// the error of the game.
func TestPROT004Answers(t *testing.T) {
	long := strings.TrimSuffix(strings.Repeat("0. id=171, Player, pos=(1.0, 2.0, 3.0)\n", 6000), "\n") // 233 999 bytes
	var server *rcontest.Telnet
	inBubble(t, func(cmd string) (string, bool) {
		switch cmd {
		case "long":
			return long, true
		case "mixed":
			server.Send(rcontest.TelnetLog + "Time: 12.34m FPS: 40\r\n")
			return "one\n" + rcontest.TelnetLog + "Player joined\n\n*** ERROR: unknown command 'rcd-0123456789abcdef'\ntwo", true
		case "none":
			return "", true
		}
		return "", false
	}, func(t *testing.T, a Adapter, s *rcontest.Telnet) {
		server = s
		c := mustDial(t, a)
		for _, tc := range []struct{ cmd, want string }{
			{"mixed", "one\n\n*** ERROR: unknown command 'rcd-0123456789abcdef'\ntwo"},
			{"long", long},
			{"none", ""},
			{"nonsense", "*** ERROR: unknown command 'nonsense'"},
		} {
			s.Send(rcontest.TelnetLog + "between the commands\r\n")
			if got, err := c.Execute(t.Context(), tc.cmd); err != nil || got != tc.want {
				t.Errorf("%s = %d bytes %.200q, %v", tc.cmd, len(got), got, err)
			}
		}
		if got := s.Commands(); !slices.Equal(got, []string{"mixed", "long", "none", "nonsense"}) {
			t.Errorf("the server got %q", got)
		}
	})
}

// TestPROT004LateAnswer: a command without its marker in time ends the
// connection, so that the late answer reaches no other command.
func TestPROT004LateAnswer(t *testing.T) {
	inBubble(t, func(cmd string) (string, bool) {
		if cmd == "slow" {
			time.Sleep(15 * time.Second)
			return "late", true
		}
		return "", false
	}, func(t *testing.T, a Adapter, s *rcontest.Telnet) {
		c := mustDial(t, a)
		start := time.Now()
		if got, err := c.Execute(t.Context(), "slow"); got != "" || !errors.Is(err, rcon.ErrBroken) || !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 10*time.Second {
			t.Errorf("slow = %q, %v after %v", got, err, time.Since(start))
		}
		if _, err := c.Execute(t.Context(), "next"); !errors.Is(err, rcon.ErrBroken) || c.Alive() == nil {
			t.Errorf("command on the closed connection: %v", err)
		}
		time.Sleep(10 * time.Second)
		if got := s.Commands(); !slices.Equal(got, []string{"slow"}) {
			t.Errorf("the server got %q, want the command once", got)
		}
	})
}

// TestPROT004Limits: a line over 64 KiB and an answer over 1 MiB end the
// connection, the line also while no command runs.
func TestPROT004Limits(t *testing.T) {
	inBubble(t, func(cmd string) (string, bool) {
		switch cmd {
		case "line":
			return strings.Repeat("x", MaxLine+1), true
		case "answer":
			return strings.Repeat("0123456789abcde\n", MaxResponse/16) + "x", true
		}
		return "", false
	}, func(t *testing.T, a Adapter, s *rcontest.Telnet) {
		for _, cmd := range []string{"line", "answer"} {
			c := mustDial(t, a)
			if got, err := c.Execute(t.Context(), cmd); got != "" || !errors.Is(err, rcon.ErrTooLarge) || !errors.Is(err, rcon.ErrBroken) {
				t.Errorf("%s = %d bytes, %v", cmd, len(got), err)
			}
		}
		c := mustDial(t, a)
		if err := c.Alive(); err != nil {
			t.Fatal(err)
		}
		s.Send(strings.Repeat("x", MaxLine+1))
		<-c.done
		if err := c.Alive(); !errors.Is(err, rcon.ErrTooLarge) {
			t.Errorf("endless line while idle: %v", err)
		}
	})
}

// TestPROT004InvalidCommands: a command is one line, more would be more
// commands.
func TestPROT004InvalidCommands(t *testing.T) {
	inBubble(t, nil, func(t *testing.T, a Adapter, s *rcontest.Telnet) {
		c := mustDial(t, a)
		for _, cmd := range []string{"", "  ", "say x\nshutdown", "say x\rshutdown", strings.Repeat("x", MaxCommand+1)} {
			if _, err := c.Execute(t.Context(), cmd); err == nil {
				t.Errorf("command %.20q accepted", cmd)
			}
		}
		if got := s.Commands(); len(got) != 0 {
			t.Errorf("sent %q", got)
		}
	})
	if _, err := (Adapter{}).DialEndpoint(t.Context(), rcon.Endpoint{Addr: "192.0.2.1:1", LogPattern: "("}); err == nil {
		t.Error("broken pattern accepted")
	}
}
