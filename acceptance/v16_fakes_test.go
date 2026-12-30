// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd15 && rcd16

package acceptance

// Fake game servers and a small WebSocket (RFC 6455, text messages only)
// for the acceptance tests of 1.6, from the standard library.

import (
	"archive/zip"
	"bufio"
	"bytes"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

// hostAddress is an address of this host the panel's container reaches.
func hostAddress(t *testing.T) string {
	t.Helper()
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.IP.To4() != nil && n.IP.IsGlobalUnicast() {
			return n.IP.String()
		}
	}
	t.Fatal("this host has no address but loopback")
	return ""
}

func listen(t *testing.T) (net.Listener, string, int) {
	t.Helper()
	l, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return l, hostAddress(t), l.Addr().(*net.TCPAddr).Port
}

// freePort is a port nothing listens on.
func freePort(t *testing.T) int {
	t.Helper()
	l, _, port := listen(t)
	_ = l.Close()
	return port
}

func serve(t *testing.T, l net.Listener, h http.HandlerFunc) {
	s := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = s.Serve(l) }()
	t.Cleanup(func() { _ = s.Close() })
}

// frames is one end of a WebSocket after the handshake.
type frames struct {
	conn   net.Conn
	r      *bufio.Reader
	client bool // a client masks what it sends
	mu     sync.Mutex
}

func (f *frames) write(op byte, p []byte) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	h := []byte{0x80 | op}
	mask := byte(0)
	if f.client {
		mask = 0x80
	}
	switch {
	case len(p) < 126:
		h = append(h, mask|byte(len(p)))
	case len(p) < 1<<16:
		h = binary.BigEndian.AppendUint16(append(h, mask|126), uint16(len(p)))
	default:
		h = binary.BigEndian.AppendUint64(append(h, mask|127), uint64(len(p)))
	}
	out := bytes.Clone(p)
	if f.client {
		var key [4]byte
		_, _ = rand.Read(key[:])
		h = append(h, key[:]...)
		for i := range out {
			out[i] ^= key[i%4]
		}
	}
	_, err := f.conn.Write(append(h, out...))
	return err
}

// text reads the next text message and answers pings.
func (f *frames) text() ([]byte, error) {
	var msg []byte
	for {
		var h [2]byte
		if _, err := io.ReadFull(f.r, h[:]); err != nil {
			return nil, err
		}
		n := uint64(h[1] & 0x7f)
		switch n {
		case 126:
			var b [2]byte
			if _, err := io.ReadFull(f.r, b[:]); err != nil {
				return nil, err
			}
			n = uint64(binary.BigEndian.Uint16(b[:]))
		case 127:
			var b [8]byte
			if _, err := io.ReadFull(f.r, b[:]); err != nil {
				return nil, err
			}
			n = binary.BigEndian.Uint64(b[:])
		}
		if n > 4<<20 {
			return nil, errors.New("frame too long")
		}
		var key [4]byte
		if h[1]&0x80 != 0 {
			if _, err := io.ReadFull(f.r, key[:]); err != nil {
				return nil, err
			}
		}
		p := make([]byte, n)
		if _, err := io.ReadFull(f.r, p); err != nil {
			return nil, err
		}
		for i := range p {
			p[i] ^= key[i%4]
		}
		switch op := h[0] & 0x0f; op {
		case 0, 1, 2:
			msg = append(msg, p...)
			if h[0]&0x80 != 0 {
				return msg, nil
			}
		case 8:
			_ = f.write(8, p)
			return nil, io.EOF
		case 9:
			if err := f.write(10, p); err != nil {
				return nil, err
			}
		}
	}
}

func acceptKey(key string) string {
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	return base64.StdEncoding.EncodeToString(h[:])
}

// socket is a WebSocket to the panel in the session of a client.
type socket struct{ f *frames }

type event struct {
	Type   string          `json:"type"`
	Topic  string          `json:"topic"`
	Reason string          `json:"reason"`
	Data   json.RawMessage `json:"data"`
}

func dialPanel(t *testing.T, c *client) *socket {
	t.Helper()
	u, err := url.Parse(c.base)
	if err != nil {
		t.Fatal(err)
	}
	conn, err := net.DialTimeout("tcp", u.Host, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	req, err := http.NewRequest(http.MethodGet, c.base+"/api/v1/ws", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, ck := range c.http.Jar.Cookies(req.URL) {
		req.AddCookie(ck)
	}
	nonce := make([]byte, 16)
	_, _ = rand.Read(nonce)
	key := base64.StdEncoding.EncodeToString(nonce)
	for k, v := range map[string]string{"Connection": "Upgrade", "Upgrade": "websocket", "Sec-WebSocket-Version": "13", "Sec-WebSocket-Key": key, "Origin": c.base} {
		req.Header.Set(k, v)
	}
	if err := req.Write(conn); err != nil {
		t.Fatal(err)
	}
	r := bufio.NewReader(conn)
	resp, err := http.ReadResponse(r, req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusSwitchingProtocols || resp.Header.Get("Sec-WebSocket-Accept") != acceptKey(key) {
		t.Fatalf("WebSocket to the panel: status %d", resp.StatusCode)
	}
	return &socket{&frames{conn: conn, r: r, client: true}}
}

func (s *socket) send(t *testing.T, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.f.write(1, b); err != nil {
		t.Fatal(err)
	}
}

// read returns the next message, decoded and as it came.
func (s *socket) read(t *testing.T) (event, string) {
	t.Helper()
	_ = s.f.conn.SetReadDeadline(time.Now().Add(20 * time.Second))
	b, err := s.f.text()
	if err != nil {
		t.Fatalf("WebSocket: %v", err)
	}
	var e event
	if err := json.Unmarshal(b, &e); err != nil {
		t.Fatalf("message %s: %v", trim(b), err)
	}
	// The raw text with the escapes of JSON undone, for a search in it.
	var v any
	_ = json.Unmarshal(b, &v)
	return e, fmt.Sprint(v)
}

// next returns the next message of a topic.
func (s *socket) next(t *testing.T, topic string) event {
	t.Helper()
	for {
		if e, _ := s.read(t); e.Topic == topic {
			return e
		}
	}
}

// rustFake is a WebRCON server: the password is the path of the address, a
// command is JSON with Identifier, Message and Name.
type rustFake struct {
	host     string
	port     int
	password string

	mu        sync.Mutex
	mode      string // "" serves, refuse answers 401, redirect answers 302
	tries     map[string]int
	elsewhere int
	conns     []*frames
}

func newRustFake(t *testing.T, password string) *rustFake {
	t.Helper()
	l, host, port := listen(t)
	f := &rustFake{host: host, port: port, password: password, tries: map[string]int{}}
	serve(t, l, f.handle)
	t.Cleanup(func() {
		f.mu.Lock()
		defer f.mu.Unlock()
		for _, c := range f.conns {
			_ = c.conn.Close()
		}
	})
	return f
}

func (f *rustFake) handle(w http.ResponseWriter, r *http.Request) {
	password := strings.TrimPrefix(r.URL.Path, "/")
	f.mu.Lock()
	if password == "elsewhere" {
		f.elsewhere++
	}
	f.tries[password]++
	mode := f.mode
	f.mu.Unlock()
	switch {
	case mode == "redirect":
		http.Redirect(w, r, "/elsewhere", http.StatusFound)
		return
	case mode == "refuse" || password != f.password:
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	conn, rw, err := http.NewResponseController(w).Hijack()
	if err != nil {
		return
	}
	_, _ = fmt.Fprintf(conn, "HTTP/1.1 101 Switching Protocols\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Accept: %s\r\n\r\n",
		acceptKey(r.Header.Get("Sec-WebSocket-Key")))
	c := &frames{conn: conn, r: rw.Reader}
	f.mu.Lock()
	f.conns = append(f.conns, c)
	f.mu.Unlock()
	for {
		b, err := c.text()
		if err != nil {
			return
		}
		var in struct {
			Identifier int
			Message    string
		}
		if json.Unmarshal(b, &in) != nil {
			continue
		}
		f.reply(c, in.Identifier, "Generic", "ok: "+in.Message)
	}
}

func (f *rustFake) reply(c *frames, id int, kind, text string) {
	b, _ := json.Marshal(map[string]any{"Identifier": id, "Message": text, "Type": kind, "Stacktrace": ""})
	_ = c.write(1, b)
}

// message sends an unrequested line to the connected panel.
func (f *rustFake) message(text string) {
	f.mu.Lock()
	conns := append([]*frames(nil), f.conns...)
	f.mu.Unlock()
	for _, c := range conns {
		f.reply(c, 0, "Generic", text)
	}
}

func (f *rustFake) setMode(m string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.mode = m
}

func (f *rustFake) attempts(password string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tries[password]
}

func (f *rustFake) followed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.elsewhere
}

// palworldFake is the REST API of a Palworld server: HTTP with Basic Auth.
type palworldFake struct {
	host string
	port int

	mu     sync.Mutex
	other  int
	sent   int
	bodies map[string]string
}

func newPalworldFake(t *testing.T, password string) *palworldFake {
	t.Helper()
	l, host, port := listen(t)
	f := &palworldFake{host: host, port: port, bodies: map[string]string{}}
	gets := map[string]string{
		"info":      `{"version":"v0.6.0","servername":"Acct Pal Server","description":""}`,
		"players":   `{"players":[]}`,
		"settings":  `{"ServerName":"Acct Pal Server","AdminPassword":"hidden-admin-pw","ServerPassword":"hidden-server-pw"}`,
		"metrics":   `{"serverfps":57,"currentplayernum":0,"maxplayernum":32}`,
		"game-data": `{}`,
	}
	posts := map[string]bool{"announce": true, "kick": true, "ban": true, "unban": true, "save": true, "shutdown": true, "stop": true}
	serve(t, l, func(w http.ResponseWriter, r *http.Request) {
		if u, p, ok := r.BasicAuth(); !ok || u != "admin" || p != password {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/v1/api/")
		body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<16))
		f.mu.Lock()
		defer f.mu.Unlock()
		switch answer, ok := gets[name]; {
		case ok && r.Method == http.MethodGet:
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, answer)
		case posts[name] && r.Method == http.MethodPost:
			f.sent++
			f.bodies[name] = strings.TrimSpace(string(body))
		default:
			f.other++
			w.WriteHeader(http.StatusNotFound)
		}
	})
	return f
}

// unknown counts the requests for a function the API does not have.
func (f *palworldFake) unknown() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.other
}

func (f *palworldFake) posts() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.sent
}

func (f *palworldFake) lastBody(name string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.bodies[name]
}

// unzip returns the files of an archive.
func unzip(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][]byte{}
	for _, f := range z.File {
		r, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		c, err := io.ReadAll(io.LimitReader(r, 64<<20))
		_ = r.Close()
		if err != nil {
			t.Fatal(err)
		}
		out[f.Name] = c
	}
	return out
}
