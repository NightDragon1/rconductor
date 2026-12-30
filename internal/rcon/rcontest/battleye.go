// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package rcontest

import (
	"context"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"net"
	"sync"
	"time"
)

// battlEyeIdle is the time without a command after which the server drops a
// client (specification of BattlEye, section 2).
const battlEyeIdle = 45 * time.Second

// BattlEye is a BattlEye RCon server for tests, built from the published
// specification. Like the real one it says nothing to a client that is not
// signed in or was silent for more than 45 s.
type BattlEye struct {
	Addr     string
	Password string
	// Handler answers a command with the payloads to send, each without
	// the sequence number, in this order; nil echoes the command.
	Handler func(command string) [][]byte

	pc   net.PacketConn
	done chan struct{}

	mu       sync.Mutex
	clients  map[string]*battlEyeClient
	commands []string
	logins   int
	pings    int
	acks     []byte
}

type battlEyeClient struct {
	addr net.Addr
	last time.Time
}

// StartBattlEye listens on a free local port.
func StartBattlEye(password string, handler func(string) [][]byte) (*BattlEye, error) {
	var lc net.ListenConfig
	pc, err := lc.ListenPacket(context.Background(), "udp", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	return ServeBattlEye(pc, password, handler), nil
}

// ServeBattlEye serves on pc, for a test with packets in memory.
func ServeBattlEye(pc net.PacketConn, password string, handler func(string) [][]byte) *BattlEye {
	s := &BattlEye{Addr: pc.LocalAddr().String(), Password: password, Handler: handler, pc: pc, done: make(chan struct{}), clients: map[string]*battlEyeClient{}}
	go s.serve()
	return s
}

// BattlEyePacket adds the header to a payload.
func BattlEyePacket(payload []byte) []byte {
	b := append([]byte{'B', 'E', 0, 0, 0, 0, 0xff}, payload...)
	binary.LittleEndian.PutUint32(b[2:6], crc32.ChecksumIEEE(b[6:]))
	return b
}

// BattlEyeParts splits an answer into count parts with their headers.
func BattlEyeParts(text string, count int) [][]byte {
	var out [][]byte
	size := (len(text) + count - 1) / count
	for i := range count {
		part := text[min(i*size, len(text)):min((i+1)*size, len(text))]
		out = append(out, append([]byte{0, byte(count & 0xff), byte(i & 0xff)}, part...))
	}
	return out
}

func (s *BattlEye) serve() {
	defer close(s.done)
	buf := make([]byte, 1<<16)
	for {
		n, addr, err := s.pc.ReadFrom(buf)
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil || n < 8 || string(BattlEyePacket(buf[7:n])) != string(buf[:n]) {
			continue
		}
		s.packet(addr, buf[7:n])
	}
}

func (s *BattlEye) packet(addr net.Addr, p []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.clients[addr.String()]
	if c != nil && time.Since(c.last) > battlEyeIdle {
		delete(s.clients, addr.String())
		c = nil
	}
	switch {
	case p[0] == 0:
		s.logins++
		if string(p[1:]) != s.Password {
			s.write(addr, []byte{0, 0})
			return
		}
		s.clients[addr.String()] = &battlEyeClient{addr: addr, last: time.Now()}
		s.write(addr, []byte{0, 1})
	case c == nil || len(p) < 2:
	case p[0] == 1:
		c.last = time.Now()
		command := string(p[2:])
		if command == "" {
			s.pings++
			s.write(addr, []byte{1, p[1]})
			return
		}
		s.commands = append(s.commands, command)
		answers := [][]byte{[]byte(command)}
		if s.Handler != nil {
			answers = s.Handler(command)
		}
		for _, a := range answers {
			s.write(addr, append([]byte{1, p[1]}, a...))
		}
	case p[0] == 2:
		s.acks = append(s.acks, p[1])
	}
}

func (s *BattlEye) write(addr net.Addr, payload []byte) {
	_, _ = s.pc.WriteTo(BattlEyePacket(payload), addr)
}

// Send sends a message with its number to every client.
func (s *BattlEye) Send(seq byte, text string) {
	s.SendRaw(BattlEyePacket(append([]byte{2, seq}, text...)))
}

// SendRaw sends a packet as it is to every client.
func (s *BattlEye) SendRaw(packet []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, c := range s.clients {
		_, _ = s.pc.WriteTo(packet, c.addr)
	}
}

// Forget drops all clients without telling them, as a restarted server does.
func (s *BattlEye) Forget() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.clients)
}

// Commands lists the commands the server got, without the empty ones.
func (s *BattlEye) Commands() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.commands...)
}

// Counts returns the sign-ins, the empty commands and the numbers of the
// acknowledged messages.
func (s *BattlEye) Counts() (logins, pings int, acks []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.logins, s.pings, append([]byte(nil), s.acks...)
}

// Close stops the server.
func (s *BattlEye) Close() {
	_ = s.pc.Close()
	<-s.done
}

// PacketNet is a network of packets in memory, for tests on a fake clock:
// the server side is the net.PacketConn, Dial opens a client. Like UDP it
// drops packets nobody reads.
type PacketNet struct {
	in      chan memPacket
	done    chan struct{}
	once    sync.Once
	mu      sync.Mutex
	clients map[string]*memClient
	last    int
}

type memPacket struct {
	data []byte
	from net.Addr
}

type memClient struct {
	n    *PacketNet
	addr *net.UDPAddr
	in   chan []byte
	done chan struct{}
	once sync.Once
}

// NewPacketNet returns an empty network.
func NewPacketNet() *PacketNet {
	return &PacketNet{in: make(chan memPacket, 1024), done: make(chan struct{}), clients: map[string]*memClient{}}
}

// Dial opens a client with a port of its own.
func (n *PacketNet) Dial(context.Context, string, string) (net.Conn, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.last++
	c := &memClient{n: n, addr: &net.UDPAddr{IP: net.IPv4(192, 0, 2, 2), Port: 40000 + n.last}, in: make(chan []byte, 1024), done: make(chan struct{})}
	n.clients[c.addr.String()] = c
	return c, nil
}

// ReadFrom reads a packet of a client.
func (n *PacketNet) ReadFrom(b []byte) (int, net.Addr, error) {
	select {
	case p := <-n.in:
		return copy(b, p.data), p.from, nil
	case <-n.done:
		return 0, nil, net.ErrClosed
	}
}

// WriteTo sends a packet to a client.
func (n *PacketNet) WriteTo(b []byte, to net.Addr) (int, error) {
	n.mu.Lock()
	c := n.clients[to.String()]
	n.mu.Unlock()
	if c != nil {
		select {
		case c.in <- append([]byte(nil), b...):
		default:
		}
	}
	return len(b), nil
}

// Close ends the server side.
func (n *PacketNet) Close() error { n.once.Do(func() { close(n.done) }); return nil }

// LocalAddr is the address of the server side.
func (n *PacketNet) LocalAddr() net.Addr {
	return &net.UDPAddr{IP: net.IPv4(192, 0, 2, 1), Port: 2306}
}

// SetDeadline does nothing.
func (n *PacketNet) SetDeadline(time.Time) error { return nil }

// SetReadDeadline does nothing.
func (n *PacketNet) SetReadDeadline(time.Time) error { return nil }

// SetWriteDeadline does nothing.
func (n *PacketNet) SetWriteDeadline(time.Time) error { return nil }

func (c *memClient) Read(b []byte) (int, error) {
	select {
	case p := <-c.in:
		return copy(b, p), nil
	case <-c.done:
		return 0, net.ErrClosed
	}
}

func (c *memClient) Write(b []byte) (int, error) {
	select {
	case <-c.done:
		return 0, net.ErrClosed
	case c.n.in <- memPacket{append([]byte(nil), b...), c.addr}:
	default:
	}
	return len(b), nil
}

func (c *memClient) Close() error                     { c.once.Do(func() { close(c.done) }); return nil }
func (c *memClient) LocalAddr() net.Addr              { return c.addr }
func (c *memClient) RemoteAddr() net.Addr             { return c.n.LocalAddr() }
func (c *memClient) SetDeadline(time.Time) error      { return nil }
func (c *memClient) SetReadDeadline(time.Time) error  { return nil }
func (c *memClient) SetWriteDeadline(time.Time) error { return nil }
