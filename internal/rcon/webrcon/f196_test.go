// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package webrcon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"

	"github.com/NightDragon1/rconductor/internal/rcon"
)

// endingServer sends texts as the answer to the first command and then ends
// the connection without the answer to the end command: with a close
// frame, or by dropping it.
func endingServer(t *testing.T, closeFrame bool, texts ...string) *Conn {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		c.SetReadLimit(1 << 20)
		_, data, err := c.Read(context.Background())
		if err != nil {
			return
		}
		var in struct{ Identifier int }
		_ = json.Unmarshal(data, &in)
		if _, _, err := c.Read(context.Background()); err != nil { // the end command
			return
		}
		for _, text := range texts {
			writeMessage(c, in.Identifier, "Generic", text)
		}
		if closeFrame {
			_ = c.Close(websocket.StatusNormalClosure, "")
		}
	}))
	t.Cleanup(s.Close)
	c, err := Adapter{}.Dial(t.Context(), s.Listener.Addr().String(), "right")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c.(*Conn)
}

// TestF196PartOfAnAnswer: text that came before the connection ended is no
// complete answer. Only a server that ends after a stop command has said
// all it had to say.
func TestF196PartOfAnAnswer(t *testing.T) {
	for _, closeFrame := range []bool{false, true} {
		got, err := endingServer(t, closeFrame, "line 1").Execute(t.Context(), "status")
		if got != "" || !errors.Is(err, rcon.ErrBroken) {
			t.Errorf("close frame %v: status = %q, %v, want ErrBroken", closeFrame, got, err)
		}
		got, err = endingServer(t, closeFrame, "Saving complete", "Quitting").Execute(t.Context(), "quit")
		if got != "Saving complete\nQuitting" || err != nil {
			t.Errorf("close frame %v: quit = %q, %v", closeFrame, got, err)
		}
	}
}

// TestF196TooLargeAtTheEnd: an answer over the bound is an error also when
// the connection ends behind it, and after a stop command.
func TestF196TooLargeAtTheEnd(t *testing.T) {
	half := strings.Repeat("x", MaxMessage/2)
	for name, texts := range map[string][]string{
		"in sum":         {half, half, "end"},
		"in one message": {"part", strings.Repeat("x", MaxMessage+1)},
	} {
		for _, command := range []string{"status", "quit"} {
			got, err := endingServer(t, true, texts...).Execute(t.Context(), command)
			if len(got) != 0 || !errors.Is(err, rcon.ErrTooLarge) {
				t.Errorf("%s: %s = %d bytes, %v, want ErrTooLarge", name, command, len(got), err)
			}
		}
	}
}
