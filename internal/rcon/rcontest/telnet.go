// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package rcontest

import (
	"bufio"
	"context"
	"io"
	"net"
	"strings"
	"sync"
	"sync/atomic"
)

// Telnet is a console like that of 7 Days to Die for tests: it asks for the
// password, greets, writes its log to everybody and answers an unknown
// command with an error line.
type Telnet struct {
	Addr     string
	Password string
	// Handler answers a known command with its lines, false means unknown;
	// nil answers "echo <text>" with the text.
	Handler func(command string) (answer string, known bool)

	ln       net.Listener
	wg       sync.WaitGroup
	accepted atomic.Int64

	mu       sync.Mutex
	conns    map[net.Conn]bool
	commands []string
}

// TelnetLog is the start of a line of the server log.
const TelnetLog = "2026-12-30T18:14:40 433.266 INF "

// StartTelnet listens on a free local port.
func StartTelnet(password string, handler func(string) (string, bool)) (*Telnet, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	s := &Telnet{Addr: ln.Addr().String(), Password: password, Handler: handler, ln: ln, conns: map[net.Conn]bool{}}
	s.wg.Go(func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			s.wg.Go(func() { s.Serve(c) })
		}
	})
	return s, nil
}

// Serve talks to one client until it leaves.
func (s *Telnet) Serve(c net.Conn) {
	defer func() { _ = c.Close() }()
	r := bufio.NewReader(c)
	line := func() (string, bool) {
		l, err := r.ReadString('\n')
		return strings.TrimRight(l, "\r\n"), err == nil
	}
	_, _ = io.WriteString(c, "Please enter password:\r\n")
	for try := 0; ; try++ {
		p, ok := line()
		if !ok {
			return
		}
		if p == s.Password {
			break
		}
		if try == 2 {
			_, _ = io.WriteString(c, "Too many failed login attempts!\r\n")
			return
		}
		_, _ = io.WriteString(c, "Password incorrect, please enter password:\r\n")
	}
	s.accepted.Add(1)
	s.mu.Lock()
	if s.conns == nil {
		s.conns = map[net.Conn]bool{}
	}
	s.conns[c] = true
	_, _ = io.WriteString(c, "Logon successful.\r\n\r\n\r\n\r\n*** Connected with 7DTD server.\r\n*** Dedicated server only build\r\n\r\nPress 'help' to get a list of all commands. Press 'exit' to end session.\r\n\r\n")
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
	}()
	for {
		cmd, ok := line()
		if !ok {
			return
		}
		s.Send(TelnetLog + "Executing command '" + cmd + "' by Telnet from " + c.RemoteAddr().String() + "\r\n")
		answer, known := strings.CutPrefix(cmd, "echo ")
		if s.Handler != nil {
			answer, known = s.Handler(cmd)
		}
		if !known {
			answer = "*** ERROR: unknown command '" + cmd + "'"
		}
		s.mu.Lock()
		if !strings.HasPrefix(cmd, "rcd-") {
			s.commands = append(s.commands, cmd)
		}
		_, _ = io.WriteString(c, strings.ReplaceAll(answer, "\n", "\r\n")+"\r\n")
		s.mu.Unlock()
	}
}

// Send writes text as it is to every client.
func (s *Telnet) Send(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_, _ = io.WriteString(c, text)
	}
}

// Commands lists the commands the server got, without the markers.
func (s *Telnet) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.commands...)
}

// Connections counts the accepted sign-ins.
func (s *Telnet) Connections() int64 { return s.accepted.Load() }

// DropConnections closes all connections.
func (s *Telnet) DropConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Close()
	}
}

// Close stops the server.
func (s *Telnet) Close() {
	_ = s.ln.Close()
	s.DropConnections()
	s.wg.Wait()
}
