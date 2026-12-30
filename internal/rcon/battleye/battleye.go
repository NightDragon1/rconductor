// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package battleye is the protocol battleye (PROT-004): BattlEye RCon over
// UDP, used by DayZ and Arma 3
// (https://www.battleye.com/downloads/BERConProtocol.txt). Packets can get
// lost, doubled or swapped. A command is never sent twice, because the
// server would run it twice (D-413); one without a complete answer in time
// ends the connection, and the new one has a port no late packet reaches.
package battleye

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// Protocol is the name of the protocol in game profiles and servers.
const Protocol = "battleye"

const (
	// MaxResponse bounds the text of one answer (SEC-006).
	MaxResponse = 1 << 20
	// MaxCommand keeps a command in one packet of the usual networks; the
	// profile limit is usually lower.
	MaxCommand = 1400
	// defaultTimeout applies when the context has no deadline.
	defaultTimeout = 10 * time.Second
	// maxPacket is the largest payload of a UDP packet.
	maxPacket = 1<<16 - 1
	// headerSize is "BE", the checksum and 0xFF.
	headerSize = 7
)

// The types of packets.
const (
	typeLogin   = 0
	typeCommand = 1
	typeMessage = 2
)

var (
	errUnreachable = errors.New("battleye: no answer of the server")
	errClosed      = errors.New("battleye: the connection is closed")
	errCommand     = errors.New("battleye: invalid command")
)

// Adapter opens connections of the protocol.
type Adapter struct {
	// dial replaces the UDP socket in tests.
	dial func(ctx context.Context, network, addr string) (net.Conn, error)
}

var _ rcon.Adapter = Adapter{}

// encode adds the header to a payload that starts with its type.
func encode(payload ...byte) []byte {
	b := make([]byte, headerSize, headerSize+len(payload))
	b[0], b[1], b[6] = 'B', 'E', 0xff
	b = append(b, payload...)
	binary.LittleEndian.PutUint32(b[2:], crc32.ChecksumIEEE(b[6:]))
	return b
}

// decode returns the payload of a packet with the right header and
// checksum; it has at least the type and one more byte.
func decode(b []byte) ([]byte, bool) {
	if len(b) < headerSize+2 || b[0] != 'B' || b[1] != 'E' || b[6] != 0xff || binary.LittleEndian.Uint32(b[2:]) != crc32.ChecksumIEEE(b[6:]) {
		return nil, false
	}
	return b[headerSize:], true
}

// Dial opens a socket that takes packets of the server only and signs in.
// A server that does not answer is unreachable: BattlEye is then off or has
// no password.
func (a Adapter) Dial(ctx context.Context, addr string, password logging.Secret) (rcon.Conn, error) {
	dial := a.dial
	if dial == nil {
		dial = (&net.Dialer{}).DialContext
	}
	sock, err := dial(ctx, "udp", addr)
	if err != nil {
		return nil, errUnreachable
	}
	c := &Conn{sock: sock, login: make(chan bool, 1), done: make(chan struct{})}
	go c.readLoop()
	if _, err := sock.Write(encode(append([]byte{typeLogin}, password.Reveal()...)...)); err != nil {
		_ = c.Close()
		return nil, errUnreachable
	}
	select {
	case ok := <-c.login:
		if ok {
			return c, nil
		}
		err = rcon.ErrAuth
	case <-c.done:
		err = errUnreachable
	case <-ctx.Done():
		err = ctx.Err()
	}
	_ = c.Close()
	return nil, err
}

// answer collects the answer of the running command.
type answer struct {
	seq   byte
	parts [][]byte // nil entries are missing
	size  int
	text  chan string
}

// Conn is one signed-in connection.
type Conn struct {
	sock  net.Conn
	login chan bool
	done  chan struct{} // closed when the read loop ended; err is set then
	err   error
	// invalid counts packets that were not of the protocol.
	invalid atomic.Int64

	mu        sync.Mutex
	next      byte
	pending   *answer
	onMessage func(string)
}

var (
	_ rcon.Prober        = (*Conn)(nil)
	_ rcon.Pinger        = (*Conn)(nil)
	_ rcon.MessageSource = (*Conn)(nil)
)

// OnMessage sets the receiver of the messages of the server.
func (c *Conn) OnMessage(f func(text string)) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.onMessage = f
}

func (c *Conn) readLoop() {
	defer close(c.done)
	defer func() { _ = c.sock.Close() }()
	buf := make([]byte, maxPacket)
	lastMessage := -1
	for {
		n, err := c.sock.Read(buf)
		if err != nil {
			c.err = errClosed
			return
		}
		p, ok := decode(buf[:n])
		if !ok {
			c.invalid.Add(1)
			continue
		}
		switch p[0] {
		case typeLogin:
			select {
			case c.login <- p[1] == 1:
			default: // a doubled packet
			}
		case typeCommand:
			if !c.take(p[1], p[2:]) {
				c.err = rcon.ErrTooLarge
				return
			}
		case typeMessage:
			// Without it the server sends the message again and then
			// drops the client; the same number again is such a repeat.
			_, _ = c.sock.Write(encode(typeMessage, p[1]))
			if int(p[1]) == lastMessage {
				continue
			}
			lastMessage = int(p[1])
			c.mu.Lock()
			f := c.onMessage
			c.mu.Unlock()
			if f != nil {
				f(string(p[2:]))
			}
		default:
			c.invalid.Add(1)
		}
	}
}

// take adds a packet to the answer of the running command, in any order;
// packets of other commands and doubled parts are dropped. It returns false
// if the answer is too large.
func (c *Conn) take(seq byte, data []byte) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	a := c.pending
	if a == nil || a.seq != seq {
		return true
	}
	count, index := 1, 0
	if len(data) >= 3 && data[0] == 0 { // one part of several
		count, index = int(data[1]), int(data[2])
		data = data[3:]
	}
	if a.parts == nil && index < count {
		a.parts = make([][]byte, count)
	}
	if index >= count || count != len(a.parts) {
		c.invalid.Add(1)
		return true
	}
	if a.parts[index] != nil {
		return true
	}
	a.parts[index] = append([]byte{}, data...)
	if a.size += len(data); a.size > MaxResponse {
		return false
	}
	var text strings.Builder
	for _, p := range a.parts {
		if p == nil {
			return true
		}
		text.Write(p)
	}
	c.pending = nil
	a.text <- text.String()
	return true
}

// Execute sends one command and waits for its complete answer.
func (c *Conn) Execute(ctx context.Context, command string) (string, error) {
	if strings.TrimSpace(command) == "" || len(command) > MaxCommand {
		return "", errCommand
	}
	return c.send(ctx, command)
}

func (c *Conn) send(ctx context.Context, command string) (string, error) {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, defaultTimeout)
		defer cancel()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	a := &answer{text: make(chan string, 1)}
	c.mu.Lock()
	a.seq = c.next
	c.next++ // after 255 comes 0
	c.pending = a
	c.mu.Unlock()
	if _, err := c.sock.Write(encode(append([]byte{typeCommand, a.seq}, command...)...)); err != nil {
		return "", c.broken()
	}
	select {
	case s := <-a.text:
		return s, nil
	case <-c.done:
		return "", c.broken()
	case <-ctx.Done():
		_ = c.Close()
		return "", errors.Join(rcon.ErrBroken, ctx.Err())
	}
}

// broken closes the connection and returns the error of its end.
func (c *Conn) broken() error {
	_ = c.Close()
	return errors.Join(c.err, rcon.ErrBroken)
}

// Alive reports whether the socket is still usable.
func (c *Conn) Alive() error {
	select {
	case <-c.done:
		return c.err
	default:
		return nil
	}
}

// Ping sends the empty command that keeps the sign-in: the server drops a
// client that sent nothing for 45 s.
func (c *Conn) Ping(ctx context.Context) error {
	_, err := c.send(ctx, "")
	return err
}

// Close ends the connection; no message comes after it.
func (c *Conn) Close() error {
	_ = c.sock.Close()
	<-c.done
	return nil
}
