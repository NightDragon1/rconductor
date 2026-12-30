// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package webrcon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/NightDragon1/rconductor/internal/rcon"
)

// rustAnswers are the messages a Rust Dedicated Server (December 2026) sent
// for each command, all with the identifier of the command; the ids of
// players are made up. The lines a command writes to the log come before
// its result, which may be empty.
var rustAnswers = map[string][]string{
	"status": {"hostname: Test\nversion : 2638 secure (secure mode enabled, connected to Steam3)\nmap     : Procedural Map\n" +
		"players : 0 (5 max) (0 queued) (0 joining)\n\nid name ping connected addr owner violation kicks entityId \n"},
	"server.save": {"Invalidate Network Cache took 0.00 seconds",
		"Saved 318 ents, cache(0.01), write(0.02), disk(0.00), navmesh(0.02).", "Saving complete", ""},
	`kick 76561198000000001 "x"`: {"Player not found"},
	"unban 76561198000000009":    {"User 76561198000000009 isn't banned"},
	"say hello there":            {""},
	"echo one":                   {"one", ""},
	"server.maxplayers":          {`server.maxplayers: "5"`},
	"quit": {"Invalidate Network Cache took 0.00 seconds", "Saved 318 ents, cache(0.01), write(0.00), disk(0.00), navmesh(0.00).",
		"Saving complete", "Config Saved", "Quitting", ""},
}

// rustServer answers one command after the other from rustAnswers. A
// command it does not know gets no message at all, a wrong password gets the
// connection closed without a byte, and a ping of the WebSocket gets no pong,
// as the game does it.
func rustServer(t *testing.T) string {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/right" {
			c, _, err := http.NewResponseController(w).Hijack()
			if err == nil {
				_ = c.Close()
			}
			return
		}
		c, err := websocket.Accept(w, r, &websocket.AcceptOptions{OnPingReceived: func(context.Context, []byte) bool { return false }})
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		for {
			_, data, err := c.Read(context.Background())
			if err != nil {
				return
			}
			var in struct {
				Identifier int
				Message    string
			}
			if json.Unmarshal(data, &in) != nil {
				t.Errorf("the server got %q", data)
				return
			}
			if strings.HasPrefix(in.Message, "say ") {
				chat, _ := json.Marshal(map[string]any{"Channel": 2, "Message": strings.TrimPrefix(in.Message, "say "), "UserId": "0", "Username": "SERVER"})
				writeMessage(c, -1, "Chat", string(chat))
			}
			for i, text := range rustAnswers[in.Message] {
				if i > 0 {
					time.Sleep(20 * time.Millisecond) // the save took 58 ms
				}
				writeMessage(c, in.Identifier, "Generic", text)
			}
		}
	}))
	t.Cleanup(s.Close)
	return s.Listener.Addr().String()
}

func writeMessage(c *websocket.Conn, id int, kind, text string) {
	b, _ := json.Marshal(map[string]any{"Message": text, "Identifier": id, "Type": kind, "Stacktrace": ""})
	_ = c.Write(context.Background(), websocket.MessageText, b)
}

// TestPROT005RustAnswers: an answer holds every line the game sent for the
// command, and a command without any answer ends at once and leaves the
// connection open.
func TestPROT005RustAnswers(t *testing.T) {
	c, err := Adapter{}.Dial(t.Context(), rustServer(t), "right")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	messages := make(chan string, 10)
	c.(*Conn).OnMessage(func(s string) { messages <- s })
	for _, tc := range []struct{ command, want string }{
		{"status", rustAnswers["status"][0]},
		{"server.save", "Invalidate Network Cache took 0.00 seconds\nSaved 318 ents, cache(0.01), write(0.02), disk(0.00), navmesh(0.02).\nSaving complete"},
		{`kick 76561198000000001 "x"`, "Player not found"},
		{"unban 76561198000000009", "User 76561198000000009 isn't banned"},
		{"say hello there", ""},
		{"nosuchcommand", ""},
		{"echo one", "one"},
		{"quit", "Invalidate Network Cache took 0.00 seconds\nSaved 318 ents, cache(0.01), write(0.00), disk(0.00), navmesh(0.00).\nSaving complete\nConfig Saved\nQuitting"},
	} {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		got, err := c.Execute(ctx, tc.command)
		cancel()
		if err != nil || got != tc.want {
			t.Errorf("%s = %q, %v, want %q", tc.command, got, err, tc.want)
		}
	}
	var got []string
	for len(messages) > 0 {
		got = append(got, <-messages)
	}
	if !slices.Equal(got, []string{"SERVER: hello there"}) {
		t.Errorf("messages = %q", got)
	}
}

// TestPROT005RustWrongPassword: Rust closes the connection without a byte
// after a wrong password, and after five of them for 300 s also after the
// right one. A reset connection is no answer to the password.
func TestPROT005RustWrongPassword(t *testing.T) {
	if _, err := (Adapter{}).Dial(t.Context(), rustServer(t), "wrong"); !errors.Is(err, rcon.ErrAuth) {
		t.Errorf("wrong password: %v", err)
	}
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	go func() {
		c, err := l.Accept()
		if err != nil {
			return
		}
		_, _ = bufio.NewReader(c).ReadString('\n')
		_ = c.(*net.TCPConn).SetLinger(0)
		_ = c.Close()
	}()
	if _, err := (Adapter{}).Dial(t.Context(), l.Addr().String(), "right"); err == nil || errors.Is(err, rcon.ErrAuth) {
		t.Errorf("reset connection: %v", err)
	}
}

// TestPROT005RustIdle: Rust does not answer the ping of a WebSocket; an open
// connection must not count as lost.
func TestPROT005RustIdle(t *testing.T) {
	c, err := Adapter{}.Dial(t.Context(), rustServer(t), "right")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if err := c.(*Conn).Ping(ctx); err != nil {
		t.Errorf("check of an open connection: %v", err)
	}
	if got, err := c.Execute(t.Context(), "echo one"); err != nil || got != "one" {
		t.Errorf("echo one = %q, %v", got, err)
	}
}
