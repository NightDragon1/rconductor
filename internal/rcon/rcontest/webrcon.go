// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package rcontest

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"
)

// How a WebRCON server refuses a wrong password.
const (
	// RefuseDrop closes the connection without an answer, as Rust does.
	RefuseDrop = "drop"
	// RefuseFrame writes a bare close frame instead of an HTTP answer
	// (gorcon/websocket knows it as the failed sign-in).
	RefuseFrame = "frame"
	// RefuseClose accepts the WebSocket and closes it at once.
	RefuseClose = "close"
	// RefuseStatus answers HTTP 401.
	RefuseStatus = "status"
	// RefuseRedirect answers a redirect to /elsewhere.
	RefuseRedirect = "redirect"
)

// WebRCON is a Rust-like server for tests: the password is the path of the
// address, commands and answers are JSON with an identifier. It answers
// one command after the other, as the game does it.
type WebRCON struct {
	Addr     string
	Password string
	Refuse   string
	// Handler answers a command; nil echoes it.
	Handler func(command string) string

	srv       *http.Server
	mu        sync.Mutex
	conns     map[*websocket.Conn]bool
	commands  []string
	accepted  atomic.Int64
	elsewhere atomic.Int64
	silent    atomic.Bool
}

// StartWebRCON listens on a free local port.
func StartWebRCON(password, refuse string, handler func(string) string) (*WebRCON, error) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return ServeWebRCON(ln, password, refuse, handler), nil
}

// ServeWebRCON serves on ln, for a test with connections in memory.
func ServeWebRCON(ln net.Listener, password, refuse string, handler func(string) string) *WebRCON {
	s := &WebRCON{Addr: ln.Addr().String(), Password: password, Refuse: refuse, Handler: handler, conns: map[*websocket.Conn]bool{}}
	s.srv = &http.Server{Handler: http.HandlerFunc(s.serve), ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.srv.Serve(ln) }()
	return s
}

func (s *WebRCON) serve(w http.ResponseWriter, r *http.Request) {
	password, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/"))
	if password == "elsewhere" {
		s.elsewhere.Add(1)
	}
	if password != s.Password {
		switch s.Refuse {
		case RefuseStatus:
			w.WriteHeader(http.StatusUnauthorized)
			return
		case RefuseRedirect:
			http.Redirect(w, r, "/elsewhere", http.StatusFound)
			return
		case RefuseDrop, RefuseFrame:
			c, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				if s.Refuse == RefuseFrame {
					_, _ = c.Write([]byte{0x88, 0x02, 0x03, 0xe8})
				}
				_ = c.Close()
			}
			return
		}
	}
	c, err := websocket.Accept(w, r, nil)
	if err != nil {
		return
	}
	if password != s.Password {
		_ = c.CloseNow()
		return
	}
	c.SetReadLimit(1 << 20)
	s.accepted.Add(1)
	s.mu.Lock()
	s.conns[c] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.conns, c)
		s.mu.Unlock()
		_ = c.CloseNow()
	}()
	// The game reads on while a command runs.
	commands := make(chan webCommand, 100)
	defer close(commands)
	go func() {
		for in := range commands {
			s.answer(c, in)
		}
	}()
	for {
		_, data, err := c.Read(context.Background())
		if err != nil {
			return
		}
		var in webCommand
		if json.Unmarshal(data, &in) == nil {
			commands <- in
		}
	}
}

type webCommand struct {
	Identifier int
	Message    string
}

func (s *WebRCON) answer(c *websocket.Conn, in webCommand) {
	answer := `server.maxplayers: "5"`
	if in.Message != webEndCommand {
		s.mu.Lock()
		s.commands = append(s.commands, in.Message)
		s.mu.Unlock()
		answer = in.Message
		if s.Handler != nil {
			answer = s.Handler(in.Message)
		}
	}
	if !s.silent.Load() {
		_ = c.Write(context.Background(), websocket.MessageText, webMessage(in.Identifier, "Generic", answer))
	}
}

// webEndCommand is what the adapter sends after each command to find the
// end of its answer.
const webEndCommand = "server.maxplayers"

func webMessage(id int, kind, text string) []byte {
	b, _ := json.Marshal(map[string]any{"Identifier": id, "Message": text, "Type": kind, "Stacktrace": ""})
	return b
}

// Send sends a message to every connection; an identifier of 0 or below is
// one no command asked for.
func (s *WebRCON) Send(id int, kind, text string) { s.SendRaw(string(webMessage(id, kind, text))) }

// SendRaw sends a text message as it is.
func (s *WebRCON) SendRaw(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.Write(context.Background(), websocket.MessageText, []byte(text))
	}
}

// Silence makes the server answer no command from now on.
func (s *WebRCON) Silence(on bool) { s.silent.Store(on) }

// Commands lists the commands the server got, without webEndCommand.
func (s *WebRCON) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.commands...)
}

// Connections counts the accepted sign-ins.
func (s *WebRCON) Connections() int64 { return s.accepted.Load() }

// Followed counts the requests that followed the redirect.
func (s *WebRCON) Followed() int64 { return s.elsewhere.Load() }

// DropConnections closes all connections without a close frame.
func (s *WebRCON) DropConnections() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for c := range s.conns {
		_ = c.CloseNow()
	}
}

// Close stops the server.
func (s *WebRCON) Close() {
	_ = s.srv.Close()
	s.DropConnections()
}
