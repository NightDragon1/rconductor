// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package webrcon

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/coder/websocket"
)

// TestPROT004WebRCON: a command goes out as JSON with an identifier and the
// answer with the same identifier comes back (docs of WebRCON as used by
// gorcon/websocket).
func TestPROT004WebRCON(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() != "/a%2Fb%20c%3F" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		c, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer func() { _ = c.CloseNow() }()
		_, data, err := c.Read(r.Context())
		if err != nil || string(data) != `{"Identifier":1,"Message":"status","Name":"RCONductor"}` {
			t.Errorf("the server got %s, %v", data, err)
		}
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"Message":"hostname: test","Identifier":1,"Type":"Generic","Stacktrace":""}`))
		_ = c.Write(r.Context(), websocket.MessageText, []byte(`{"Message":"server.maxplayers: \"5\"","Identifier":2,"Type":"Generic","Stacktrace":""}`))
		_, _, _ = c.Read(r.Context())
	}))
	defer s.Close()
	c, err := Adapter{}.Dial(t.Context(), s.Listener.Addr().String(), "a/b c?")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	if got, err := c.Execute(t.Context(), "status"); err != nil || got != "hostname: test" {
		t.Errorf("status = %q, %v", got, err)
	}
}
