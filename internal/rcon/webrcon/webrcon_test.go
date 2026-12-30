// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package webrcon

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

const marker = "Mk-secret/a?b#c%d e"

// memory is a listener with connections in memory, for the fake clock.
type memory struct {
	conns chan net.Conn
	done  chan struct{}
	once  sync.Once
}

func newMemory() *memory { return &memory{conns: make(chan net.Conn), done: make(chan struct{})} }

func (m *memory) Accept() (net.Conn, error) {
	select {
	case c := <-m.conns:
		return c, nil
	case <-m.done:
		return nil, net.ErrClosed
	}
}

func (m *memory) Close() error   { m.once.Do(func() { close(m.done) }); return nil }
func (m *memory) Addr() net.Addr { return &net.TCPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 28016} }

func (m *memory) dial(ctx context.Context, _, _ string) (net.Conn, error) {
	client, server := net.Pipe()
	select {
	case m.conns <- server:
		return client, nil
	case <-m.done:
		return nil, errors.New("refused at 192.0.2.1 with " + marker)
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// inBubble runs f with a server and the adapter for it on the fake clock.
func inBubble(t *testing.T, refuse string, handler func(string) string, f func(t *testing.T, a Adapter, s *rcontest.WebRCON)) {
	synctest.Test(t, func(t *testing.T) {
		m := newMemory()
		s := rcontest.ServeWebRCON(m, marker, refuse, handler)
		defer func() { s.Close(); synctest.Wait() }()
		f(t, Adapter{dial: m.dial}, s)
	})
}

func dial(t *testing.T, a Adapter) *Conn {
	t.Helper()
	c, err := a.Dial(t.Context(), "192.0.2.1:28016", marker)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn)
}

// TestPROT004WrongPassword: every way a server refuses a password is
// ErrAuth, a redirect is not followed, and no error names the password or
// the address.
func TestPROT004WrongPassword(t *testing.T) {
	for _, refuse := range []string{rcontest.RefuseDrop, rcontest.RefuseFrame, rcontest.RefuseClose, rcontest.RefuseStatus, rcontest.RefuseRedirect} {
		t.Run(refuse, func(t *testing.T) {
			inBubble(t, refuse, nil, func(t *testing.T, a Adapter, s *rcontest.WebRCON) {
				_, err := a.Dial(t.Context(), "192.0.2.1:28016", "Mk-wrong")
				if want := refuse != rcontest.RefuseRedirect; err == nil || errors.Is(err, rcon.ErrAuth) != want {
					t.Errorf("wrong password: %v, auth failed must be %v", err, want)
				}
				if err != nil && (strings.Contains(err.Error(), "Mk-") || strings.Contains(err.Error(), "192.0.2.1")) {
					t.Errorf("the error names the password or the address: %v", err)
				}
				if n := s.Followed(); n != 0 {
					t.Errorf("the redirect was followed %d times", n)
				}
			})
		})
	}
	inBubble(t, "", nil, func(t *testing.T, a Adapter, s *rcontest.WebRCON) {
		s.Close()
		_, err := a.Dial(t.Context(), "192.0.2.1:28016", marker)
		if err == nil || errors.Is(err, rcon.ErrAuth) || strings.Contains(err.Error(), "Mk-") || strings.Contains(err.Error(), "192.0.2.1") {
			t.Errorf("unreachable server: %v", err)
		}
	})
	synctest.Test(t, func(t *testing.T) { // takes the connection, says nothing
		m := newMemory()
		defer func() { _ = m.Close() }()
		go func() {
			c, err := m.Accept()
			if err == nil {
				defer func() { _ = c.Close() }()
				_, _ = c.Read(make([]byte, 4096))
				<-m.done
			}
		}()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		if _, err := (Adapter{dial: m.dial}).Dial(ctx, "192.0.2.1:28016", marker); !errors.Is(err, context.DeadlineExceeded) || strings.Contains(err.Error(), "Mk-") {
			t.Errorf("silent server: %v", err)
		}
	})
}

// TestPROT004Answers: long answers arrive whole; after a timeout the
// connection stays, the late answer is dropped and the next command gets
// its own; no command is sent twice.
func TestPROT004Answers(t *testing.T) {
	long := strings.Repeat("76561198000000000 \"Player\" 20\n", 8000) // 232 000 bytes
	inBubble(t, "", func(cmd string) string {
		switch cmd {
		case "long":
			return long
		case "slow":
			time.Sleep(15 * time.Second)
		}
		return "ok: " + cmd
	}, func(t *testing.T, a Adapter, s *rcontest.WebRCON) {
		c := dial(t, a)
		var messages []string
		c.OnMessage(func(text string) { messages = append(messages, text) })
		if got, err := c.Execute(t.Context(), "long"); err != nil || got != long {
			t.Fatalf("long answer = %d bytes, %v", len(got), err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if got, err := c.Execute(ctx, "slow"); got != "" || !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, rcon.ErrBroken) {
			t.Fatalf("slow = %q, %v, want a timeout that keeps the connection", got, err)
		}
		for i := range 5 {
			time.Sleep(2 * time.Second) // the late answer comes in between
			if got, err := c.Execute(t.Context(), fmt.Sprint("next ", i)); err != nil || got != fmt.Sprint("ok: next ", i) {
				t.Errorf("next %d = %q, %v", i, got, err)
			}
		}
		if len(messages) != 0 {
			t.Errorf("answers came as messages: %.80q", messages)
		}
		want := []string{"long", "slow", "next 0", "next 1", "next 2", "next 3", "next 4"}
		if got := s.Commands(); !slices.Equal(got, want) || s.Connections() != 1 {
			t.Errorf("the server got %q on %d connections", got, s.Connections())
		}
	})
}

// TestPROT004NoDeadline: without a deadline a command ends after 10 s.
func TestPROT004NoDeadline(t *testing.T) {
	inBubble(t, "", nil, func(t *testing.T, a Adapter, s *rcontest.WebRCON) {
		c := dial(t, a)
		s.Silence(true)
		start := time.Now()
		if _, err := c.Execute(t.Context(), "status"); !errors.Is(err, context.DeadlineExceeded) || time.Since(start) != 10*time.Second {
			t.Errorf("no answer: %v after %v", err, time.Since(start))
		}
	})
}

// TestPROT004Messages: what no command asked for goes to the receiver,
// chat with the name of the player; broken messages are dropped and
// counted; nothing comes after Close.
func TestPROT004Messages(t *testing.T) {
	inBubble(t, "", nil, func(t *testing.T, a Adapter, s *rcontest.WebRCON) {
		c := dial(t, a)
		s.Send(0, "Generic", "before anybody listens")
		synctest.Wait()
		var got []string
		c.OnMessage(func(text string) { got = append(got, text) })
		if out, err := c.Execute(t.Context(), "status"); err != nil || out != "status" {
			t.Fatalf("status = %q, %v", out, err)
		}
		s.Send(1, "Generic", "a second answer to the first command")
		s.Send(0, "Generic", "joined <b>x</b>")
		s.Send(-1, "Chat", `{"Channel":0,"Message":"hello","UserId":"7656","Username":"Player One"}`)
		s.Send(-1, "Chat", "no JSON")
		s.Send(999, "Warning", "never asked for")
		for _, raw := range []string{"", "no JSON", "[]", `{"Message":"without identifier"}`, `{"Identifier":"1","Message":"x"}`} {
			s.SendRaw(raw)
		}
		synctest.Wait()
		want := []string{"joined <b>x</b>", "Player One: hello", "no JSON", "never asked for"}
		if !slices.Equal(got, want) {
			t.Errorf("messages = %q, want %q", got, want)
		}
		if n := c.invalid.Load(); n != 5 {
			t.Errorf("%d invalid messages counted, want 5", n)
		}
		if out, err := c.Execute(t.Context(), "after"); err != nil || out != "after" {
			t.Errorf("after broken messages = %q, %v", out, err)
		}
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
		s.Send(0, "Generic", "after the end")
		synctest.Wait()
		if len(got) != len(want) {
			t.Errorf("a message after Close: %q", got[len(want):])
		}
	})
}

// TestPROT004TooLargeAndLost: a message over 1 MiB and a lost connection
// end the command as broken; the checks while idle see the end.
func TestPROT004TooLargeAndLost(t *testing.T) {
	inBubble(t, "", func(string) string { return strings.Repeat("x", MaxMessage) }, func(t *testing.T, a Adapter, _ *rcontest.WebRCON) {
		c := dial(t, a)
		if got, err := c.Execute(t.Context(), "huge"); got != "" || !errors.Is(err, rcon.ErrTooLarge) || !errors.Is(err, rcon.ErrBroken) {
			t.Errorf("huge = %d bytes, %v", len(got), err)
		}
	})
	inBubble(t, "", nil, func(t *testing.T, a Adapter, s *rcontest.WebRCON) {
		c := dial(t, a)
		if err := errors.Join(c.Alive(), c.Ping(t.Context())); err != nil {
			t.Errorf("open connection: %v", err)
		}
		s.Silence(true)
		go func() { time.Sleep(time.Second); s.DropConnections() }()
		if _, err := c.Execute(t.Context(), "status"); !errors.Is(err, rcon.ErrBroken) || strings.Contains(err.Error(), "Mk-") {
			t.Errorf("lost connection: %v", err)
		}
		if c.Alive() == nil || c.Ping(t.Context()) == nil {
			t.Error("the lost connection counts as open")
		}
		if _, err := c.Execute(t.Context(), "again"); !errors.Is(err, rcon.ErrBroken) {
			t.Errorf("command on a lost connection: %v", err)
		}
	})
}

func TestPROT004InvalidCommands(t *testing.T) {
	inBubble(t, "", nil, func(t *testing.T, a Adapter, s *rcontest.WebRCON) {
		c := dial(t, a)
		for _, cmd := range []string{"", "  ", strings.Repeat("x", MaxCommand+1)} {
			if _, err := c.Execute(t.Context(), cmd); err == nil {
				t.Errorf("command %.10q accepted", cmd)
			}
		}
		if got := s.Commands(); len(got) != 0 {
			t.Errorf("sent %.20q", got)
		}
	})
}
