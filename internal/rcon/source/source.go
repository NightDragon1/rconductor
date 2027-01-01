// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package source implements the Source RCON protocol over TCP (PROT-001),
// used by Minecraft, ARK, Factorio and others. Long responses arrive in
// several packets without end mark; after the first packet of a response
// an empty packet is sent as marker, and the response is collected until
// the server answers that marker. Games that refuse that packet, such as
// Factorio, use the end marker none from their game profile: the first
// packet is the whole response.
package source

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"sync"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
)

// Packet types of the protocol.
const (
	typeResponseValue = 0
	typeChat          = 1 // Squad sends chat unasked
	typeExecCommand   = 2
	typeAuthResponse  = 2
	typeAuth          = 3
)

// Limits for foreign data (SEC-006).
const (
	// MaxPacketBody is far above the 4096 bytes servers send; larger
	// packets are refused as broken or hostile.
	MaxPacketBody = 64 << 10
	// MaxResponse bounds the collected response of one command.
	MaxResponse = 1 << 20
	// MaxCommand bounds a command; the profile limit is usually lower.
	MaxCommand = 4000
)

// End markers a game profile chooses (source_rcon.end_marker, PROT-001,
// D-079): the end marker and the idle probe hold only where the profile
// keeps them.
const (
	// EndMarkerEmptyResponse sends an empty SERVERDATA_RESPONSE_VALUE
	// after the first answer packet and collects until its answer; it is
	// the default and the idle probe sends the same packet (Design 3.8).
	EndMarkerEmptyResponse = "empty_response"
	// EndMarkerNone sends no marker: the first answer packet is the whole
	// response. For servers that answer every command in one packet and
	// refuse packets of type 0 (Factorio). Nothing tells an answer that
	// comes late, or the next packet of a split one, from that of the next
	// command, so an error while waiting and data before a command close
	// the connection (D-449).
	// The idle probe sends nothing; TCP keepalive notices a dead peer.
	EndMarkerNone = "none"
	// EndMarkerEmptyCommand sends an empty command right after the command
	// and collects until its answer; the idle probe sends the same packet.
	// For Squad, which does not answer a packet of type 0 (PROT-005). Its
	// empty answers bring surplus bytes, see skipSurplus.
	EndMarkerEmptyCommand = "empty_command"
)

// EndMarkers lists the end markers a profile can name.
func EndMarkers() []string {
	return []string{EndMarkerEmptyResponse, EndMarkerNone, EndMarkerEmptyCommand}
}

// KnownEndMarker reports whether a profile may name m.
func KnownEndMarker(m string) bool { return slices.Contains(EndMarkers(), m) }

// DefaultTimeout applies when the context has no deadline.
const DefaultTimeout = 10 * time.Second

// Adapter dials Source RCON servers.
type Adapter struct{}

var (
	_ rcon.Adapter        = Adapter{}
	_ rcon.EndpointDialer = Adapter{}
)

var (
	_ rcon.Prober = (*Conn)(nil)
	_ rcon.Pinger = (*Conn)(nil)
)

// Conn is an authenticated Source RCON connection.
type Conn struct {
	mu     sync.Mutex
	conn   net.Conn
	r      *bufio.Reader
	nextID int32
	// marker is the end marker of the connection.
	marker string
	// surplus: the last packet was an empty answer to which Squad may have
	// added surplus bytes.
	surplus bool
	// strayID: the ids of the answers say nothing. Palworld answers commands
	// with the id 0, Conan Exiles with the id of the packet before.
	strayID bool
}

// KeepAlive is the TCP keepalive of every connection (Design 3.8): the
// kernel notices a dead peer after about 19 s without traffic.
var KeepAlive = net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 3 * time.Second, Count: 3}

// Dial connects and authenticates, with the default end marker.
func (a Adapter) Dial(ctx context.Context, addr string, password logging.Secret) (rcon.Conn, error) {
	return a.dial(ctx, addr, password, EndMarkerEmptyResponse)
}

// DialEndpoint connects and authenticates with the end marker of the
// endpoint; an empty one is the default.
func (a Adapter) DialEndpoint(ctx context.Context, e rcon.Endpoint) (rcon.Conn, error) {
	m := e.EndMarker
	if m == "" {
		m = EndMarkerEmptyResponse
	}
	if !KnownEndMarker(m) {
		return nil, fmt.Errorf("rcon: unknown end marker %q", m)
	}
	return a.dial(ctx, e.Addr, e.Secret, m)
}

func (Adapter) dial(ctx context.Context, addr string, password logging.Secret, marker string) (rcon.Conn, error) {
	d := net.Dialer{KeepAliveConfig: KeepAlive}
	nc, err := d.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, err
	}
	c := &Conn{conn: nc, r: bufio.NewReader(nc), nextID: 1, marker: marker}
	if marker == EndMarkerNone {
		// Not the id an earlier connection ended with, which Conan Exiles
		// answers: by chance it would look like the right one.
		var b [4]byte
		_, _ = rand.Read(b[:])
		c.nextID = int32(binary.LittleEndian.Uint32(b[:])>>2) + 1 //nolint:gosec // 30 bits
	}
	if err := c.auth(ctx, password); err != nil {
		_ = nc.Close()
		return nil, err
	}
	return c, nil
}

func (c *Conn) id() int32 {
	id := c.nextID
	c.nextID++
	if c.nextID <= 0 { // never -1, which means auth failure
		c.nextID = 1
	}
	return id
}

func (c *Conn) deadline(ctx context.Context) {
	dl, ok := ctx.Deadline()
	if !ok {
		dl = time.Now().Add(DefaultTimeout)
	}
	_ = c.conn.SetDeadline(dl)
}

func (c *Conn) auth(ctx context.Context, password logging.Secret) error {
	c.deadline(ctx)
	id := c.id()
	if err := c.write(id, typeAuth, password.Reveal()); err != nil {
		return err
	}
	// Some servers send an empty RESPONSE_VALUE before the AUTH_RESPONSE.
	for {
		pid, typ, _, err := c.read()
		if errors.Is(err, io.EOF) && c.marker == EndMarkerEmptyCommand {
			// Squad closes the connection instead of answering a wrong
			// password.
			return rcon.ErrAuth
		}
		if err != nil {
			return err
		}
		if typ != typeAuthResponse {
			continue
		}
		if pid == -1 {
			return rcon.ErrAuth
		}
		if pid != id && c.marker == EndMarkerNone {
			c.strayID = true // only -1 means a wrong password
			return nil
		}
		if pid != id {
			return fmt.Errorf("rcon auth: unexpected packet id %d", pid)
		}
		return nil
	}
}

// Execute sends command and returns the whole response.
func (c *Conn) Execute(ctx context.Context, command string) (string, error) {
	if command == "" || len(command) > MaxCommand || bytes.IndexByte([]byte(command), 0) >= 0 {
		return "", fmt.Errorf("rcon: invalid command")
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.marker == EndMarkerNone {
		if err := c.quiet(); err != nil {
			return "", c.lost(err)
		}
	}
	c.deadline(ctx)
	cmdID, markerID := c.id(), c.id()
	if err := c.write(cmdID, typeExecCommand, command); err != nil {
		return "", c.lost(err)
	}
	var out bytes.Buffer
	marked := c.marker == EndMarkerEmptyCommand
	if marked {
		if err := c.write(markerID, typeExecCommand, ""); err != nil {
			return "", err
		}
	}
	for {
		pid, typ, body, err := c.read()
		if err != nil {
			return "", c.lost(err)
		}
		if c.chat(typ) {
			continue
		}
		if c.marker == EndMarkerNone && (pid == 0 || c.strayID) {
			pid, c.strayID = cmdID, true
		}
		switch pid {
		case cmdID:
			if out.Len()+len(body) > MaxResponse {
				return "", rcon.ErrTooLarge
			}
			out.Write(body)
			if c.marker == EndMarkerNone {
				return out.String(), nil
			}
			// The marker goes out only once the command is answered:
			// Minecraft takes one packet per read and drops a connection
			// whose command and marker arrive together. It answers in
			// order, so the marker's answer still comes last.
			if !marked {
				if err := c.write(markerID, typeResponseValue, ""); err != nil {
					return "", err
				}
				marked = true
			}
		case markerID:
			return out.String(), nil
		default:
			// Late answers to earlier markers (Source servers send two)
			// or unrelated packets are dropped.
		}
	}
}

// quiet reports an error if the server closed the connection or sent
// something nobody waits for, without sending anything.
func (c *Conn) quiet() error {
	_ = c.conn.SetReadDeadline(time.Now().Add(time.Millisecond))
	_, err := c.r.Peek(1)
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return nil
	}
	if err == nil {
		err = errors.New("data before the command")
	}
	return err
}

// lost closes a connection without an end marker after an error: an answer
// that still comes would count as that of the next command (D-449).
func (c *Conn) lost(err error) error {
	if c.marker != EndMarkerNone {
		return err
	}
	_ = c.conn.Close()
	return errors.Join(rcon.ErrBroken, err)
}

// chat reports whether a packet of typ is chat a Squad server sent unasked;
// its id says nothing.
func (c *Conn) chat(typ int32) bool { return c.marker == EndMarkerEmptyCommand && typ == typeChat }

// Ping sends an empty packet, as the end marker, and waits for its answer
// until ctx ends; other packets are dropped (Design 3.8). With the end
// marker none it sends nothing, since such servers refuse the packet:
// Alive and TCP keepalive watch the connection.
func (c *Conn) Ping(ctx context.Context) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.marker == EndMarkerNone {
		return nil
	}
	typ := int32(typeResponseValue)
	if c.marker == EndMarkerEmptyCommand {
		typ = typeExecCommand
	}
	c.deadline(ctx)
	id := c.id()
	if err := c.write(id, typ, ""); err != nil {
		return err
	}
	for {
		pid, typ, _, err := c.read()
		if err != nil {
			return err
		}
		if pid == id && !c.chat(typ) {
			return nil
		}
	}
}

// Alive reports whether the server still holds the connection, without
// sending anything: a short read that times out means alive, end of
// stream means the server closed it. Between commands every packet that
// arrives is stale, such as a late marker answer, and is dropped. Without
// an end marker it ends the connection: more of the same answer may follow
// and would count as that of the next command (D-460).
func (c *Conn) Alive() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.marker == EndMarkerNone {
		if err := c.quiet(); err != nil {
			return c.lost(err)
		}
		return nil
	}
	for range 16 {
		_ = c.conn.SetReadDeadline(time.Now().Add(time.Millisecond))
		_, err := c.r.Peek(1)
		var ne net.Error
		if errors.As(err, &ne) && ne.Timeout() {
			return nil
		}
		if err != nil {
			return err
		}
		_ = c.conn.SetReadDeadline(time.Now().Add(100 * time.Millisecond))
		if skipped, err := c.skipSurplus(); err != nil {
			return err
		} else if skipped {
			continue
		}
		if _, _, _, err := c.read(); err != nil {
			return err
		}
	}
	return nil
}

// Close closes the connection.
func (c *Conn) Close() error { return c.conn.Close() }

func (c *Conn) write(id, typ int32, body string) error {
	size := int32(4 + 4 + len(body) + 2) //nolint:gosec // body is bounded by MaxCommand or the password limit
	buf := make([]byte, 0, 4+size)
	buf = binary.LittleEndian.AppendUint32(buf, uint32(size)) //nolint:gosec // positive
	buf = binary.LittleEndian.AppendUint32(buf, uint32(id))   //nolint:gosec // wire format
	buf = binary.LittleEndian.AppendUint32(buf, uint32(typ))  //nolint:gosec // wire format
	buf = append(buf, body...)
	buf = append(buf, 0, 0)
	_, err := c.conn.Write(buf)
	return err
}

// surplusBytes follow an empty answer of a Squad server: its second packet
// says it is 10 bytes long, but 7 bytes more come (as SquadJS handles it).
var surplusBytes = []byte{0, 1, 0, 0, 0, 0, 0}

// skipSurplus drops the surplus bytes if they come next. They can only
// follow an empty answer; as the start of a packet they would announce 256
// bytes, which is why they are looked for in no other place.
func (c *Conn) skipSurplus() (bool, error) {
	if !c.surplus {
		return false, nil
	}
	head, err := c.r.Peek(4)
	if err != nil {
		return false, err
	}
	if !bytes.Equal(head, surplusBytes[:4]) {
		return false, nil
	}
	all, err := c.r.Peek(len(surplusBytes))
	if err != nil {
		return false, err
	}
	if !bytes.Equal(all, surplusBytes) {
		return false, nil
	}
	_, err = c.r.Discard(len(surplusBytes))
	c.surplus = false
	return true, err
}

func (c *Conn) read() (id, typ int32, body []byte, err error) {
	if _, err = c.skipSurplus(); err != nil {
		return 0, 0, nil, err
	}
	var head [12]byte
	if _, err = io.ReadFull(c.r, head[:4]); err != nil {
		return 0, 0, nil, err
	}
	size := int32(binary.LittleEndian.Uint32(head[:4])) //nolint:gosec // wire format
	if size < 10 || size > MaxPacketBody+10 {
		// The packet stays unread, so the stream is out of step: the next
		// read would take its body for a header. Close the connection.
		_ = c.conn.Close()
		return 0, 0, nil, errors.Join(rcon.ErrTooLarge, rcon.ErrBroken, fmt.Errorf("packet size %d", size))
	}
	rest := make([]byte, size)
	if _, err = io.ReadFull(c.r, rest); err != nil {
		return 0, 0, nil, err
	}
	id = int32(binary.LittleEndian.Uint32(rest[0:4]))  //nolint:gosec // wire format
	typ = int32(binary.LittleEndian.Uint32(rest[4:8])) //nolint:gosec // wire format
	body = bytes.TrimRight(rest[8:], "\x00")
	c.surplus = c.marker == EndMarkerEmptyCommand && size == 10
	return id, typ, body, nil
}
