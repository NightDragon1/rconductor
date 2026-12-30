// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package webrcon is the protocol webrcon (PROT-004): RCON over a WebSocket
// with JSON messages, used by Rust. The password is the path of the address
// and the connection is not encrypted, so no error of a library, which may
// name the address, ever leaves this package.
package webrcon

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/coder/websocket"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/source"
)

// Protocol is the name of the protocol in game profiles and servers.
const Protocol = "webrcon"

const (
	// MaxMessage bounds one message, and with it one answer (SEC-006).
	MaxMessage = 1 << 20
	// MaxCommand bounds a command; the profile limit is usually lower.
	MaxCommand = 10000
	// settle is how long a connection must stay open to count as signed
	// in: the server takes any address and closes it on a wrong password.
	settle = time.Second
	// defaultTimeout applies when the context has no deadline.
	defaultTimeout = 10 * time.Second
	// clientName is the name of the panel in the server's console.
	clientName = "RCONductor"
)

var (
	errUnreachable = errors.New("webrcon: no connection to the server")
	errClosed      = errors.New("webrcon: the connection is closed")
	errCommand     = errors.New("webrcon: invalid command")
)

// Adapter opens connections of the protocol.
type Adapter struct {
	// dial replaces the TCP connection in tests.
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

var _ rcon.Adapter = Adapter{}

// firstByte remembers the first byte the server sent: on a wrong password
// Rust writes a bare close frame (0x88) instead of an HTTP answer.
type firstByte struct {
	net.Conn
	first *atomic.Int32 // -1 before the first byte
}

func (c firstByte) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.first.CompareAndSwap(-1, int32(p[0]))
	}
	return n, err
}

// closeFrame is the first byte of a WebSocket close frame.
const closeFrame = 0x88

// Dial connects and signs in: the server refuses with HTTP 401 or 403, with
// a close frame, or by closing within a second.
func (a Adapter) Dial(ctx context.Context, addr string, password logging.Secret) (rcon.Conn, error) {
	dial := a.dial
	if dial == nil {
		dial = (&net.Dialer{KeepAliveConfig: source.KeepAlive}).DialContext
	}
	var first atomic.Int32
	first.Store(-1)
	tr := &http.Transport{
		Proxy: nil,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			c, err := dial(ctx, network, addr)
			if err != nil {
				return nil, err
			}
			return firstByte{c, &first}, nil
		},
	}
	defer tr.CloseIdleConnections()
	ws, resp, err := websocket.Dial(ctx, "ws://"+addr+"/"+url.PathEscape(password.Reveal()), &websocket.DialOptions{
		HTTPClient: &http.Client{
			Transport: tr,
			// A redirect would carry the password elsewhere.
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	})
	if resp != nil && resp.Body != nil {
		defer func() { _ = resp.Body.Close() }()
	}
	if err != nil {
		switch {
		case resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden), first.Load() == closeFrame:
			return nil, rcon.ErrAuth
		case ctx.Err() != nil:
			return nil, ctx.Err()
		}
		return nil, errUnreachable
	}
	ws.SetReadLimit(MaxMessage)
	c := &Conn{ws: ws, done: make(chan struct{})}
	rctx, cancel := context.WithCancel(context.Background())
	c.cancel = cancel
	go c.readLoop(rctx)
	t := time.NewTimer(settle)
	defer t.Stop()
	select {
	case <-t.C:
		return c, nil
	case <-c.done:
		_ = c.Close()
		return nil, rcon.ErrAuth
	case <-ctx.Done():
		_ = c.Close()
		return nil, ctx.Err()
	}
}

// Conn is one signed-in connection.
type Conn struct {
	ws     *websocket.Conn
	cancel context.CancelFunc
	done   chan struct{} // closed when the read loop ended; err is set then
	err    error
	// invalid counts messages that were no JSON of the protocol.
	invalid atomic.Int64

	mu        sync.Mutex
	last      int // identifier of the last command, from 1
	pending   chan string
	onMessage func(string)
}

var (
	_ rcon.Prober        = (*Conn)(nil)
	_ rcon.Pinger        = (*Conn)(nil)
	_ rcon.MessageSource = (*Conn)(nil)
)

type request struct {
	Identifier int
	Message    string
	Name       string
}

type response struct {
	Identifier *int
	Message    string
	Type       string
}

// OnMessage sets the receiver of what the server sends unasked.
func (c *Conn) OnMessage(f func(text string)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onMessage = f
}

func (c *Conn) readLoop(ctx context.Context) {
	defer close(c.done)
	for {
		_, data, err := c.ws.Read(ctx)
		if err != nil {
			c.err = errClosed
			if errors.Is(err, websocket.ErrMessageTooBig) {
				c.err = rcon.ErrTooLarge
			}
			return
		}
		var r response
		if json.Unmarshal(data, &r) != nil || r.Identifier == nil {
			c.invalid.Add(1)
			continue
		}
		c.take(r)
	}
}

// take gives an answer to its command; the answer of a command that is over
// is dropped. Any other identifier is a message of the server.
func (c *Conn) take(r response) {
	c.mu.Lock()
	id, last, pending, f := *r.Identifier, c.last, c.pending, c.onMessage
	if id == last && id > 0 {
		c.pending = nil
	}
	c.mu.Unlock()
	switch {
	case id > 0 && id <= last:
		if id == last && pending != nil {
			pending <- r.Message
		}
	case f != nil:
		f(messageText(r))
	}
}

// messageText is the text of a message; chat comes as JSON with the name of
// the player.
func messageText(r response) string {
	if r.Type != "Chat" {
		return r.Message
	}
	var chat struct{ Username, Message string }
	if json.Unmarshal([]byte(r.Message), &chat) != nil || chat.Username == "" {
		return r.Message
	}
	return chat.Username + ": " + chat.Message
}

// Execute sends one command and waits for the message with its identifier.
func (c *Conn) Execute(ctx context.Context, command string) (string, error) {
	if strings.TrimSpace(command) == "" || len(command) > MaxCommand {
		return "", errCommand
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	answer := make(chan string, 1)
	c.mu.Lock()
	c.last++
	id := c.last
	c.pending = answer
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.pending = nil
		c.mu.Unlock()
	}()
	data, err := json.Marshal(request{Identifier: id, Message: command, Name: clientName})
	if err != nil {
		return "", errCommand
	}
	if c.ws.Write(ctx, websocket.MessageText, data) != nil {
		// The library closes the connection after a write that failed.
		if err := ctx.Err(); err != nil {
			return "", errors.Join(rcon.ErrBroken, err)
		}
		return "", c.broken()
	}
	select {
	case s := <-answer:
		return s, nil
	case <-c.done:
		select {
		case s := <-answer: // it came right before the end
			return s, nil
		default:
		}
		return "", c.broken()
	case <-ctx.Done():
		// The identifier keeps a late answer away from the next command.
		return "", ctx.Err()
	}
}

// broken is the error of a connection that ended.
func (c *Conn) broken() error {
	c.cancel()
	<-c.done
	return errors.Join(c.err, rcon.ErrBroken)
}

// Alive reports whether the server still holds the connection.
func (c *Conn) Alive() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

// Ping sends a WebSocket ping and waits for its answer.
func (c *Conn) Ping(ctx context.Context) error {
	if c.ws.Ping(ctx) != nil {
		return errClosed
	}
	return nil
}

// Close ends the connection; no message comes after it.
func (c *Conn) Close() error {
	c.cancel()
	_ = c.ws.CloseNow()
	<-c.done
	return nil
}
