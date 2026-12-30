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
	"io"
	"net"
	"net/http"
	"net/url"
	"slices"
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
	// endCommand reads a variable every server has and answers without a line
	// in its log. The server runs one command after the other, so the answer
	// to it ends the answer of the command before it.
	endCommand = "server.maxplayers"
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
// Rust closes the connection without one; older versions write a bare close
// frame (0x88) instead of an HTTP answer.
type firstByte struct {
	net.Conn
	first *atomic.Int32 // -1 before the first byte, noByte if none came
}

func (c firstByte) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.first.CompareAndSwap(-1, int32(p[0]))
	} else if errors.Is(err, io.EOF) {
		c.first.CompareAndSwap(-1, noByte)
	}
	return n, err
}

const (
	// closeFrame is the first byte of a WebSocket close frame.
	closeFrame = 0x88
	// noByte: the server closed the connection before its first byte.
	noByte = -2
)

// Dial connects and signs in: the server refuses by closing without an
// answer or within a second, with a close frame, or with HTTP 401 or 403.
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
		case resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden), first.Load() == closeFrame, first.Load() == noByte:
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
	// regular: the server ended the connection, it did not break off.
	regular bool
	// invalid counts messages that were no JSON of the protocol.
	invalid atomic.Int64

	mu        sync.Mutex
	last      int // identifier of the last end command, from 1
	pending   *answer
	onMessage func(string)
}

var (
	_ rcon.Prober        = (*Conn)(nil)
	_ rcon.Pinger        = (*Conn)(nil)
	_ rcon.MessageSource = (*Conn)(nil)
)

// answer collects the messages of the running command.
type answer struct {
	text     strings.Builder
	tooLarge bool
	done     chan struct{} // closed at the answer to endCommand
}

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
			switch websocket.CloseStatus(err) {
			case websocket.StatusNormalClosure, websocket.StatusGoingAway:
				c.regular = true
			default:
				c.regular = errors.Is(err, io.EOF)
			}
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

// take adds a message to the answer of its command, which the answer to
// endCommand ends; those of a command that is over are dropped. Any other
// identifier is a message of the server.
func (c *Conn) take(r response) {
	c.mu.Lock()
	id, last, f := *r.Identifier, c.last, c.onMessage
	if a := c.pending; a != nil && id == last {
		c.pending = nil
		close(a.done)
	} else if a != nil && id == last-1 {
		a.add(r.Message)
	}
	c.mu.Unlock()
	if f != nil && (id <= 0 || id > last) {
		f(messageText(r))
	}
}

// add appends a message as lines of its own; together they are bounded like
// one message (SEC-006).
func (a *answer) add(text string) {
	if text == "" || a.tooLarge {
		return
	}
	if a.text.Len()+1+len(text) > MaxMessage {
		a.text.Reset()
		a.tooLarge = true
		return
	}
	if n := a.text.Len(); n > 0 && a.text.String()[n-1] != '\n' {
		a.text.WriteByte('\n')
	}
	a.text.WriteString(text)
}

func (a *answer) result() (string, error) {
	if a.tooLarge {
		return "", rcon.ErrTooLarge
	}
	return a.text.String(), nil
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

// Execute sends one command and endCommand, and returns every message with
// the identifier of the command: first the lines the command wrote to the
// log, then its result. An unknown command has none.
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
	return c.send(ctx, command)
}

// send sends command, if it is not empty, and endCommand.
func (c *Conn) send(ctx context.Context, command string) (string, error) {
	a := &answer{done: make(chan struct{})}
	c.mu.Lock()
	id := c.last + 1
	c.last += 2
	c.pending = a
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		c.pending = nil
		c.mu.Unlock()
	}()
	for i, text := range []string{command, endCommand} {
		if text == "" {
			continue
		}
		data, err := json.Marshal(request{Identifier: id + i, Message: text, Name: clientName})
		if err != nil {
			return "", errCommand
		}
		if c.ws.Write(ctx, websocket.MessageText, data) != nil {
			// The library closes the connection after a write that failed.
			if err := ctx.Err(); err != nil {
				return "", errors.Join(rcon.ErrBroken, err)
			}
			break
		}
	}
	select {
	case <-a.done:
		return a.result()
	case <-c.done:
		select {
		case <-a.done: // it came right before the end
			return a.result()
		default:
		}
		// The read loop ended, so nothing adds to the answer any more. It
		// is complete only if the server ends because of the command.
		text, err := a.result()
		if err == nil && text != "" && c.regular && stops(command) {
			return text, nil
		}
		return "", errors.Join(err, c.broken())
	case <-ctx.Done():
		// The identifier keeps a late answer away from the next command.
		return "", ctx.Err()
	}
}

// stops reports whether Rust ends itself with command.
func stops(command string) bool {
	fields := strings.Fields(strings.ToLower(command))
	return len(fields) > 0 && slices.Contains([]string{"quit", "restart", "server.stop"}, strings.TrimPrefix(fields[0], "global."))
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

// Ping sends endCommand and waits for its answer, as Rust does not answer
// the ping of a WebSocket.
func (c *Conn) Ping(ctx context.Context) error {
	if _, err := c.send(ctx, ""); err != nil {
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
