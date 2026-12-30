// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/rcon"
	"github.com/NightDragon1/rconductor/internal/rcon/httpapi"
)

const palPassword = "Mk-pal/pass word"

// palServer answers like the REST API of a Palworld server, after its
// documentation (docs.palworldgame.com, REST API): HTTP, Basic Auth as
// admin, one path per function below /v1/api, GET for reading.
type palServer struct {
	*httptest.Server
	mu      sync.Mutex
	calls   []string // "METHOD path body"
	answers map[string]string
	status  int // answers every POST with this code instead of 200
	hang    chan struct{}
}

func startPal(t *testing.T) *palServer {
	t.Helper()
	s := &palServer{answers: map[string]string{
		"GET info":      `{"version":"v1.1.0","servername":"Pal <b>Server</b>","worldguid":"A7E97BAA767DB9029EF013BB71E993A0"}`,
		"GET players":   `{"players":[]}`,
		"GET metrics":   `{"serverfps":57,"currentplayernum":1,"maxplayernum":32}`,
		"GET settings":  `{"ServerName":"Pal","AdminPassword":"hidden-admin","nested":[{"serverPASSWORD_2":{"a":"hidden-deep"}}],"RCONPort":25575}`,
		"GET game-data": `{"ActorData":[]}`,
		"POST announce": "", "POST kick": "", "POST ban": "", "POST unban": "", "POST save": "", "POST shutdown": "", "POST stop": "",
	}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.handle))
	t.Cleanup(s.Close)
	return s
}

func (s *palServer) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.calls = append(s.calls, strings.TrimSpace(r.Method+" "+r.URL.Path+" "+string(body)))
	answer, ok := s.answers[r.Method+" "+strings.TrimPrefix(r.URL.Path, "/v1/api/")]
	status, hang := s.status, s.hang
	s.mu.Unlock()
	if u, p, basic := r.BasicAuth(); !basic || u != "admin" || p != palPassword {
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	if hang != nil && r.Method == http.MethodPost {
		<-hang
	}
	switch {
	case !ok:
		w.WriteHeader(http.StatusNotFound)
	case strings.HasPrefix(answer, "redirect:"):
		http.Redirect(w, r, strings.TrimPrefix(answer, "redirect:"), http.StatusTemporaryRedirect)
	case status != 0 && r.Method == http.MethodPost:
		w.WriteHeader(status)
	default:
		_, _ = io.WriteString(w, answer)
	}
}

func (s *palServer) set(call, answer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.answers[call] = answer
}

// taken returns the calls since the last time.
func (s *palServer) taken() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.calls
	s.calls = nil
	return c
}

func dialPal(t *testing.T, s *palServer) rcon.Conn {
	t.Helper()
	c, err := httpapi.Adapter{}.DialEndpoint(t.Context(), rcon.Endpoint{Addr: s.Listener.Addr().String(), Secret: palPassword, Dialect: "palworld"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	s.taken()
	return c
}

// TestPROT006Unencrypted: only the dialect palworld speaks HTTP without a
// certificate; Satisfactory still sends nothing without a pin.
func TestPROT006Unencrypted(t *testing.T) {
	if !httpapi.Known("palworld") || !httpapi.Unencrypted("palworld") || httpapi.Unencrypted("satisfactory") {
		t.Fatalf("dialects %v: palworld must be unencrypted, satisfactory not", httpapi.Names())
	}
	s := startPal(t)
	_, err := httpapi.Adapter{}.DialEndpoint(t.Context(), rcon.Endpoint{Addr: s.Listener.Addr().String(), Secret: palPassword, Dialect: "satisfactory"})
	if !errors.Is(err, rcon.ErrUnpinned) || len(s.taken()) != 0 {
		t.Errorf("satisfactory without a pin: %v", err)
	}
}

// TestPROT006Commands: every command calls its function as documented and
// shows a readable answer.
func TestPROT006Commands(t *testing.T) {
	s := startPal(t)
	s.set("GET players", `{"players":[
		{"name":"Pal User","accountName":"x","userId":"steam_00000000000000001","ip":"192.0.2.7","ping":3.14,"level":1},
		{"name":"two\nlines\u202e","userId":"steam_00000000000000002","ping":40}]}`)
	c := dialPal(t, s)
	for _, tc := range []struct{ command, call, answer string }{
		{"info", "GET /v1/api/info", "{\n  \"servername\": \"Pal <b>Server</b>\",\n  \"version\": \"v1.1.0\",\n  \"worldguid\": \"A7E97BAA767DB9029EF013BB71E993A0\"\n}"},
		{"METRICS", "GET /v1/api/metrics", "{\n  \"currentplayernum\": 1,\n  \"maxplayernum\": 32,\n  \"serverfps\": 57\n}"},
		{"game-data", "GET /v1/api/game-data", "{\n  \"ActorData\": []\n}"},
		{"Players", "GET /v1/api/players", "steam_00000000000000001  3 ms  Pal User\nsteam_00000000000000002  40 ms  two lines"},
		{"save", "POST /v1/api/save", ""},
		{"stop", "POST /v1/api/stop", ""},
		{"Announce  Hello  \"all\"", `POST /v1/api/announce {"message":"Hello  \"all\""}`, ""},
		{"kick steam_1", `POST /v1/api/kick {"userid":"steam_1"}`, ""},
		{"ban steam_1 bad  words", `POST /v1/api/ban {"userid":"steam_1","message":"bad  words"}`, ""},
		{"unban steam_1", `POST /v1/api/unban {"userid":"steam_1"}`, ""},
		{"shutdown 1", `POST /v1/api/shutdown {"waittime":1}`, ""},
		{"shutdown 3600 back soon", `POST /v1/api/shutdown {"waittime":3600,"message":"back soon"}`, ""},
	} {
		got, err := c.Execute(t.Context(), tc.command)
		if err != nil || got != tc.answer {
			t.Errorf("%s = %q, %v, want %q", tc.command, got, err, tc.answer)
		}
		if calls := s.taken(); len(calls) != 1 || calls[0] != tc.call {
			t.Errorf("%s called %q, want %q", tc.command, calls, tc.call)
		}
	}
	p, err := c.(rcon.PlayerCounter).Players(t.Context())
	if err != nil || p.Count != 2 || len(p.Names) != 2 || p.Names[0] != "Pal User" {
		t.Errorf("players = %+v, %v", p, err)
	}
	s.set("GET players", `{"players":[]}`)
	if got, err := c.Execute(t.Context(), "players"); err != nil || got != "No players online" {
		t.Errorf("empty server = %q, %v", got, err)
	}
}

// TestPROT006Refused: what the API does not offer is refused before
// anything is sent, with the list of commands; a wrong parameter with the
// usage of its command.
func TestPROT006Refused(t *testing.T) {
	s := startPal(t)
	c := dialPal(t, s)
	for _, cmd := range []string{"help", "ShowPlayers", "../info", "info/../stop", "announcement x", "v1/api/stop", "ſave"} {
		got, err := c.Execute(t.Context(), cmd)
		if !errors.Is(err, rcon.ErrCommandFailed) || !strings.HasPrefix(got, "Not available over the REST API") {
			t.Errorf("%s = %q, %v", cmd, got, err)
		}
		for _, name := range []string{"announce", "ban", "game-data", "info", "kick", "metrics", "players", "save", "settings", "shutdown", "stop", "unban"} {
			if !strings.Contains(got, name) {
				t.Errorf("%s: the answer does not name %s: %q", cmd, name, got)
			}
		}
	}
	for cmd, usage := range map[string]string{
		"announce": "announce <message>", "kick": "kick <userid> [message]", "ban ": "ban <userid> [message]",
		"unban": "unban <userid>", "unban a b": "unban <userid>", "save now": "save", "stop 5": "stop",
		"shutdown": "shutdown <seconds> [message]", "shutdown 0": "shutdown <seconds> [message]", "shutdown 3601": "shutdown <seconds> [message]",
		"shutdown -1": "shutdown <seconds> [message]", "shutdown soon": "shutdown <seconds> [message]",
	} {
		if got, err := c.Execute(t.Context(), cmd); !errors.Is(err, rcon.ErrCommandFailed) || !strings.Contains(got, "Usage: "+usage) {
			t.Errorf("%s = %q, %v, want the usage %q", cmd, got, err, usage)
		}
	}
	if calls := s.taken(); len(calls) != 0 {
		t.Errorf("refused commands sent %q", calls)
	}
}

// TestPROT006Passwords: values of fields with password in their name never
// come back, at any depth (D-419).
func TestPROT006Passwords(t *testing.T) {
	s := startPal(t)
	c := dialPal(t, s)
	got, err := c.Execute(t.Context(), "settings")
	if err != nil || strings.Contains(got, "hidden") || !strings.Contains(got, `"AdminPassword": "•••"`) ||
		!strings.Contains(got, `"serverPASSWORD_2": "•••"`) || !strings.Contains(got, `"RCONPort": 25575`) {
		t.Errorf("settings = %s, %v", got, err)
	}
	s.set("POST save", `{"password":"hidden-post"}`)
	if got, err := c.Execute(t.Context(), "save"); err != nil || strings.Contains(got, "hidden") {
		t.Errorf("save = %s, %v", got, err)
	}
	s.set("GET settings", `{"AdminPassword":"hidden-broken"`)
	if got, err := c.Execute(t.Context(), "settings"); err == nil || strings.Contains(got+err.Error(), "hidden") {
		t.Errorf("broken JSON = %s, %v", got, err)
	}
}

// TestPROT006Failures: a wrong password is refused at the sign-in and
// appears in no error; other codes are failed commands with their code; a
// redirect is not followed; too large answers and the deadline end the
// command.
func TestPROT006Failures(t *testing.T) {
	s := startPal(t)
	const marker = "Mk-wrong"
	addr := s.Listener.Addr().String()
	_, err := httpapi.Adapter{}.DialEndpoint(t.Context(), rcon.Endpoint{Addr: addr, Secret: logging.Secret(marker), Dialect: "palworld"})
	if !errors.Is(err, rcon.ErrAuth) || strings.Contains(err.Error(), marker) {
		t.Errorf("wrong password: %v", err)
	}
	c := dialPal(t, s)
	s.mu.Lock()
	s.status = http.StatusBadRequest
	s.mu.Unlock()
	if got, err := c.Execute(t.Context(), "save"); !errors.Is(err, rcon.ErrCommandFailed) || !strings.Contains(got, "400") {
		t.Errorf("HTTP 400 = %q, %v", got, err)
	}
	s.mu.Lock()
	s.status = 0
	s.mu.Unlock()
	elsewhere := startPal(t)
	s.set("POST save", "redirect:"+elsewhere.URL+"/v1/api/save")
	if _, err := c.Execute(t.Context(), "save"); err == nil || errors.Is(err, rcon.ErrAuth) {
		t.Errorf("redirect: %v", err)
	}
	if calls := elsewhere.taken(); len(calls) != 0 {
		t.Errorf("the redirect was followed: %q", calls)
	}
	s.set("GET info", `{"a":"`+strings.Repeat("x", httpapi.MaxResponse)+`"}`)
	if got, err := c.Execute(t.Context(), "info"); !errors.Is(err, rcon.ErrTooLarge) || got != "" {
		t.Errorf("large answer: %d bytes, %v", len(got), err)
	}
	hang := make(chan struct{})
	defer close(hang)
	s.mu.Lock()
	s.hang = hang
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	if _, err := c.Execute(ctx, "stop"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: %v", err)
	}
}
