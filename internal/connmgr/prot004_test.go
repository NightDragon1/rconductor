// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package connmgr

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// scriptAdapter dials connections without a network: only the password
// "right" is accepted, the command "hang" ends with its context and leaves
// the connection broken, as an adapter without packet ids does; anything
// else is echoed.
type scriptAdapter struct {
	mu    sync.Mutex
	dials int
	conns []*scriptConn
}

type scriptConn struct {
	mu        sync.Mutex
	closed    bool
	onMessage func(string)
}

func (a *scriptAdapter) Dial(_ context.Context, _ string, password logging.Secret) (rcon.Conn, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.dials++
	if password != "right" {
		return nil, rcon.ErrAuth
	}
	c := &scriptConn{}
	a.conns = append(a.conns, c)
	return c, nil
}

func (a *scriptAdapter) count() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.dials
}

func (c *scriptConn) Execute(ctx context.Context, command string) (string, error) {
	if command == "hang" {
		<-ctx.Done()
		return "", errors.Join(rcon.ErrBroken, ctx.Err())
	}
	return command, nil
}

func (c *scriptConn) OnMessage(f func(string)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onMessage = f
}

func (c *scriptConn) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	return nil
}

func startScript(t *testing.T, protocol, password string, opts Options) (*Manager, *scriptAdapter, *fakeSource) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	src := &fakeSource{targets: map[string]Target{}}
	src.set(Target{ID: "s", Name: "s", Protocol: protocol, Addr: "x:1", Password: logging.Secret(password), Usable: true})
	a := &scriptAdapter{}
	m := New(rcon.Registry{protocol: a}, src, slog.New(slog.DiscardHandler), opts)
	t.Cleanup(func() { cancel(); m.Wait() })
	if err := m.Start(ctx); err != nil {
		t.Fatal(err)
	}
	synctest.Wait()
	return m, a, src
}

// TestPROT004TimeoutOfABrokenConnection: when a command times out and the
// adapter reports its connection as out of step, the sender gets the
// timeout and the manager connects again before the next command, so that
// a late answer cannot reach it.
func TestPROT004TimeoutOfABrokenConnection(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, a, _ := startScript(t, "telnet", "right", Options{})
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		if _, err := m.Execute(ctx, "s", "hang"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("hang: %v, want the timeout", err)
		}
		synctest.Wait()
		if n := a.count(); n != 2 {
			t.Fatalf("%d connections after the timeout, want 2", n)
		}
		a.mu.Lock()
		old := a.conns[0]
		a.mu.Unlock()
		old.mu.Lock()
		closed := old.closed
		old.mu.Unlock()
		if !closed {
			t.Error("the broken connection is still open")
		}
		if got, err := m.Execute(t.Context(), "s", "next"); err != nil || got != "next" {
			t.Errorf("next command = %q, %v", got, err)
		}
	})
}

// TestPROT004PauseAfterAuthFailed covers D-414: WebRCON, BattlEye and
// Telnet try refused credentials once a minute, also when the server is
// saved again with the same ones; new ones go out at once. Source RCON
// keeps its short waits.
func TestPROT004PauseAfterAuthFailed(t *testing.T) {
	for _, protocol := range []string{"webrcon", "battleye", "telnet"} {
		t.Run(protocol, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				m, a, src := startScript(t, protocol, "wrong", Options{})
				if s, _ := m.Status("s"); s != AuthFailed || a.count() != 1 {
					t.Fatalf("start: %s, %d attempts", s, a.count())
				}
				time.Sleep(30 * time.Second)
				renamed, _, _ := src.Target(t.Context(), "s")
				renamed.Name = "renamed"
				src.set(renamed)
				if err := m.Reload(t.Context(), "s"); err != nil {
					t.Fatal(err)
				}
				time.Sleep(29 * time.Second)
				synctest.Wait()
				if n := a.count(); n != 1 {
					t.Errorf("%d attempts within the first minute, want 1", n)
				}
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if n := a.count(); n != 2 {
					t.Errorf("%d attempts after a minute, want 2", n)
				}
				renamed.Password = "right"
				src.set(renamed)
				if err := m.Reload(t.Context(), "s"); err != nil {
					t.Fatal(err)
				}
				synctest.Wait()
				if s, _ := m.Status("s"); s != Connected || a.count() != 3 {
					t.Errorf("new password: %s after %d attempts, want connected at once", s, a.count())
				}
			})
		})
	}
	synctest.Test(t, func(t *testing.T) {
		_, a, _ := startScript(t, "source-rcon", "wrong", Options{})
		time.Sleep(30 * time.Second)
		synctest.Wait()
		if n := a.count(); n < 5 {
			t.Errorf("source-rcon: %d attempts in 30 s, want the short waits", n)
		}
	})
}

// TestPROT004OnMessage: what a game server sends unasked reaches
// Options.OnMessage with the server's id, also after a new connection and
// without a command in between.
func TestPROT004OnMessage(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var got []string
		m, a, _ := startScript(t, "webrcon", "right", Options{OnMessage: func(id, text string) { got = append(got, id+": "+text) }})
		send := func(i int, text string) {
			t.Helper()
			a.mu.Lock()
			c := a.conns[i]
			a.mu.Unlock()
			c.mu.Lock()
			f := c.onMessage
			c.mu.Unlock()
			if f == nil {
				t.Fatalf("connection %d has no receiver of messages", i)
			}
			f(text)
		}
		send(0, "one joined")
		if err := m.Reload(t.Context(), "s"); err != nil {
			t.Fatal(err)
		}
		synctest.Wait()
		send(1, "two joined")
		if len(got) != 2 || got[0] != "s: one joined" || got[1] != "s: two joined" {
			t.Errorf("messages = %q", got)
		}
	})
}
