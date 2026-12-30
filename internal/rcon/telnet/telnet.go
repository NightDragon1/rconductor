// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package telnet is the protocol telnet (PROT-004): the text console of
// 7 Days to Die over TCP. Answers have neither a number nor an end, and the
// lines of the server log come in between. So an unknown command with a
// random name follows each command, and the answer ends at the error line of
// the game that names it.
package telnet

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"net"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/source"
)

// Protocol is the name of the protocol in game profiles and servers.
const Protocol = "telnet"

const (
	// MaxResponse bounds one answer (SEC-006).
	MaxResponse = 1 << 20
	// MaxLine bounds one line of the server.
	MaxLine = 64 << 10
	// MaxCommand bounds a command; the profile limit is usually lower.
	MaxCommand = 4096
	// readSize is what the game reads at once. It looks for the rest only
	// when something new arrives, so longer lines go out in pieces.
	readSize = 64
	// piecePause is the pause between two pieces, so that they do not
	// arrive as one.
	piecePause = 50 * time.Millisecond
	// nudgeEvery is how often an empty line, which the game ignores, makes
	// it look for the rest while the marker is missing.
	nudgeEvery = 500 * time.Millisecond
	// defaultTimeout applies when the context has no deadline.
	defaultTimeout = 10 * time.Second
)

// The texts of the sign-in and of an unknown command of 7 Days to Die.
const (
	textQuestion = "Please enter password"
	textSignedIn = "Logon successful"
	textRefused  = "Password incorrect"
	textUnknown  = "*** ERROR: unknown command '"
)

var (
	errUnreachable = errors.New("telnet: no sign-in at the server")
	errClosed      = errors.New("telnet: the connection is closed")
	errCommand     = errors.New("telnet: invalid command")
	errPattern     = errors.New("telnet: invalid pattern for the lines of the log")
)

// Adapter opens connections of the protocol.
type Adapter struct {
	// dial replaces the TCP connection in tests.
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

var (
	_ rcon.Adapter        = Adapter{}
	_ rcon.EndpointDialer = Adapter{}
)

// Dial connects without a pattern for the lines of the log.
func (a Adapter) Dial(ctx context.Context, addr string, password logging.Secret) (rcon.Conn, error) {
	return a.DialEndpoint(ctx, rcon.Endpoint{Addr: addr, Secret: password})
}

// DialEndpoint connects, signs in and reads past the greeting.
func (a Adapter) DialEndpoint(ctx context.Context, e rcon.Endpoint) (rcon.Conn, error) {
	c := &Conn{done: make(chan struct{})}
	if e.LogPattern != "" {
		re, err := regexp.Compile(e.LogPattern)
		if err != nil {
			return nil, errPattern
		}
		c.logLine = re
	}
	dial := a.dial
	if dial == nil {
		dial = (&net.Dialer{KeepAliveConfig: source.KeepAlive}).DialContext
	}
	nc, err := dial(ctx, "tcp", e.Addr)
	if err != nil {
		return nil, errUnreachable
	}
	c.nc = nc
	r := bufio.NewReaderSize(nc, MaxLine)
	stop := context.AfterFunc(ctx, func() { _ = nc.Close() })
	err = signIn(nc, r, e.Secret)
	stop()
	if err == nil {
		err = ctx.Err()
	}
	if err != nil {
		_ = nc.Close()
		if !errors.Is(err, rcon.ErrAuth) && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}
	go c.readLoop(r)
	// The greeting has no end either; without this it would be part of the
	// first answer.
	if _, err := c.send(ctx, ""); err != nil {
		_ = c.Close()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errUnreachable
	}
	return c, nil
}

// signIn answers the question for the password.
func signIn(nc net.Conn, r *bufio.Reader, password logging.Secret) error {
	if strings.ContainsAny(password.Reveal(), "\r\n\x00") {
		return rcon.ErrAuth // it would be more than one line
	}
	if _, err := waitFor(r, textQuestion); err != nil {
		return err
	}
	if err := write(nc, password.Reveal()+"\r\n"); err != nil {
		return errUnreachable
	}
	got, err := waitFor(r, textSignedIn, textRefused)
	if err == nil && got == textRefused {
		return rcon.ErrAuth
	}
	return err
}

// write sends text in pieces the game reads at once; closing nc ends it.
func write(nc net.Conn, text string) error {
	for {
		n := min(len(text), readSize)
		if _, err := io.WriteString(nc, text[:n]); err != nil {
			return err
		}
		if text = text[n:]; text == "" {
			return nil
		}
		time.Sleep(piecePause)
	}
}

// waitFor reads up to the end of the first of the texts; a question may come
// without the end of its line.
func waitFor(r *bufio.Reader, texts ...string) (string, error) {
	var got []byte
	for len(got) < MaxLine {
		b, err := r.ReadByte()
		if err != nil {
			return "", errUnreachable
		}
		got = append(got, b)
		for _, t := range texts {
			if bytes.HasSuffix(got, []byte(t)) {
				return t, nil
			}
		}
	}
	return "", errUnreachable
}

// answer collects the lines of the running command up to its marker.
type answer struct {
	marker string
	text   strings.Builder
	done   chan string
}

// Conn is one signed-in connection.
type Conn struct {
	nc      net.Conn
	logLine *regexp.Regexp // nil: no line is one of the log
	done    chan struct{}  // closed when the read loop ended; err is set then
	err     error

	// inLog: the last line was one of a log record that goes on. Only the
	// last line of a record ends with CR LF. Used by the read loop only.
	inLog bool

	mu      sync.Mutex
	pending *answer
}

var _ rcon.Prober = (*Conn)(nil)

// readLoop reads all the time, because the server sends its log also while
// no command runs; at its end it hangs up.
func (c *Conn) readLoop(r *bufio.Reader) {
	defer close(c.done)
	defer func() { _ = c.nc.Close() }()
	for {
		line, err := r.ReadSlice('\n')
		if err == nil {
			err = c.take(string(line))
		}
		if err != nil {
			c.err = errClosed
			if errors.Is(err, bufio.ErrBufferFull) || errors.Is(err, rcon.ErrTooLarge) {
				c.err = rcon.ErrTooLarge
			}
			return
		}
	}
}

// take adds a line to the answer of the running command.
func (c *Conn) take(line string) error {
	last := strings.HasSuffix(line, "\r\n")
	line = strings.TrimRight(line, "\r\n")
	log := c.inLog || c.logLine != nil && c.logLine.MatchString(line)
	c.inLog = log && !last
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.pending
	switch {
	case a == nil:
	case strings.Contains(line, textUnknown+a.marker+"'"):
		c.pending = nil
		a.done <- strings.TrimSuffix(a.text.String(), "\n")
	case strings.Contains(line, a.marker), log:
	default:
		if a.text.Len()+len(line) >= MaxResponse {
			return rcon.ErrTooLarge
		}
		a.text.WriteString(line)
		a.text.WriteByte('\n')
	}
	return nil
}

// Execute sends one command and returns the lines up to its marker, without
// those of the server log.
func (c *Conn) Execute(ctx context.Context, command string) (string, error) {
	if strings.TrimSpace(command) == "" || len(command) > MaxCommand || strings.ContainsAny(command, "\r\n\x00") {
		return "", errCommand
	}
	return c.send(ctx, command+"\r\n")
}

// send sends lines and the marker behind them. A command without its marker
// in time ends the connection: the late answer would be the next one's.
func (c *Conn) send(ctx context.Context, lines string) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	var random [8]byte
	_, _ = rand.Read(random[:]) // never fails since Go 1.24
	a := &answer{marker: "rcd-" + hex.EncodeToString(random[:]), done: make(chan string, 1)}
	c.mu.Lock()
	c.pending = a
	c.mu.Unlock()
	stop := context.AfterFunc(ctx, func() { _ = c.nc.Close() })
	defer stop()
	if err := write(c.nc, lines+a.marker+"\r\n"); err != nil {
		return "", c.broken(ctx)
	}
	nudge := time.NewTicker(nudgeEvery)
	defer nudge.Stop()
	for {
		select {
		case s := <-a.done:
			return s, nil
		case <-nudge.C:
			// An error shows in the read loop too.
			_, _ = io.WriteString(c.nc, "\r\n")
		case <-c.done:
			select {
			case s := <-a.done: // the server ended right behind it
				return s, nil
			default:
			}
			return "", c.broken(ctx)
		}
	}
}

// broken closes the connection and returns the error of its end.
func (c *Conn) broken(ctx context.Context) error {
	_ = c.Close()
	if err := ctx.Err(); err != nil {
		return errors.Join(rcon.ErrBroken, err)
	}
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

// Close ends the connection.
func (c *Conn) Close() error {
	_ = c.nc.Close()
	<-c.done
	return nil
}
