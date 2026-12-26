// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
)

// The console of moderator and supporter has free input (CMD-002 rev 2,
// CMD-003 rev 2): these tests send what the input line can carry through
// the real pipeline over the API, as moderator and as supporter. The
// cases TestCommandRulesOverTheAPI already covers (not_in_list,
// wrapper_blocked, invalid) are not repeated here.

// sendTo posts a command to a server with the client c, safe to call from
// several goroutines: it reports failures instead of stopping the test.
func sendTo(base string, c *client, server, command string) (int, map[string]any, error) {
	b, _ := json.Marshal(map[string]string{"command": command})
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, base+"/api/v1/servers/"+server+"/commands", bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("X-RCD-Request", "1")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", base)
	req.AddCookie(c.cookie)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	body := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body, nil
}

func TestMemberConsoleInputOverTheAPI(t *testing.T) {
	f := newRightsFixture(t)
	f.listEntries(
		map[string]any{"path": "kick", "passable": false},
		map[string]any{"path": "say", "passable": true},
		map[string]any{"path": "whitelist add", "passable": true},
	)
	for _, role := range []string{rMR, rSU} {
		// CMD-006: line breaks and control characters never reach the
		// game; the input is one command, checked as a whole.
		for input, want := range map[string]string{
			"say a\nop x":           "say aop x",
			"say a\r\nop x":         "say aop x",
			"say a\x00b\x1b[31mc":   "say ab[31mc",
			"say a\u2028op x":       "say aop x",
			"\tsay\ttabbed  ":       "say tabbed",
			"/say with the prefix ": "say with the prefix",
		} {
			status, _, b := f.send(role, input)
			if status != http.StatusOK || b["command"] != want {
				t.Errorf("%s sends %q = %d %v, want 200 %q", role, input, status, b["command"], want)
			}
		}
		// A line break cannot start a second command of another path.
		if status, _, b := f.send(role, "op x\nsay a"); status != http.StatusForbidden || b["reason"] != "not_in_list" {
			t.Errorf("%s sends op x\\nsay a = %d %v", role, status, b)
		}
		// Overlong input is refused before anything else (max_length 1000).
		if status, _, b := f.send(role, "say "+strings.Repeat("a", 1000)); status != http.StatusUnprocessableEntity || b["reason"] != "invalid" {
			t.Errorf("%s sends an overlong command = %d %v", role, status, b["reason"])
		}
		// The refusal tells the console what does not fit (CMD-002): the
		// parameter by name, or the argument too many.
		if status, _, b := f.send(role, "whitelist add @a"); status != http.StatusUnprocessableEntity ||
			!strings.HasPrefix(stringOf(b["detail"]), "parameter player: ") {
			t.Errorf("%s sends whitelist add @a = %d detail %v", role, status, b["detail"])
		}
		if status, _, b := f.send(role, "whitelist add x y"); status != http.StatusUnprocessableEntity || stringOf(b["detail"]) == "" {
			t.Errorf("%s sends whitelist add x y = %d detail %v", role, status, b["detail"])
		}
	}
	// A supporter cannot send what only the moderator list holds.
	if status, _, b := f.send(rSU, "kick steve"); status != http.StatusForbidden || b["reason"] != "not_in_list" {
		t.Errorf("supporter sends kick = %d %v", status, b)
	}
	if status, _, b := f.send(rMR, "kick steve"); status != http.StatusOK {
		t.Errorf("moderator sends kick = %d %v", status, b)
	}
	// The server of another zone does not exist for them (Design 3.1).
	for _, role := range []string{rMR, rSU} {
		if status, b, err := sendTo(f.base, f.as(role), f.server2, "say hi"); err != nil || status != http.StatusNotFound {
			t.Errorf("%s sends to a server of another zone = %d %v %v", role, status, b, err)
		}
	}
}

// TestMemberConsoleSeparators: where the game profile names separators,
// "kick x; op y" and "say a && op y" are refused for moderator and
// supporter; where it names none, the input stays one command (T-006).
func TestMemberConsoleSeparators(t *testing.T) {
	f := newRightsFixture(t)
	f.listEntries(map[string]any{"path": "say", "passable": true})
	for _, role := range []string{rMR, rSU} {
		for _, input := range []string{"say a; op y", "say a && op y"} {
			if status, _, b := f.send(role, input); status != http.StatusOK || b["command"] != input {
				t.Errorf("%s sends %q without separators = %d %v", role, input, status, b)
			}
		}
		if status, _, b := f.send(role, "op y; say a"); status != http.StatusForbidden || b["reason"] != "not_in_list" {
			t.Errorf("%s sends op y; say a = %d %v", role, status, b)
		}
	}
	if _, err := f.db().ExecContext(context.Background(),
		`UPDATE game_profiles SET rules = json_set(rules, '$.syntax.separators', json('[";", "&&"]')) WHERE id = ?`, f.profile()); err != nil {
		t.Fatal(err)
	}
	for _, role := range []string{rMR, rSU} {
		for _, input := range []string{"say a; op y", "say a && op y", "say a;op y"} {
			if status, _, b := f.send(role, input); status != http.StatusUnprocessableEntity || b["reason"] != "invalid" {
				t.Errorf("%s sends %q with separators = %d %v", role, input, status, b)
			}
		}
	}
	// Admins stay free.
	if status, _, b := f.send(rSI, "say a; say b"); status != http.StatusOK {
		t.Errorf("server admin with a separator = %d %v", status, b)
	}
}

// TestMemberConsoleRightsLive: a change of the list or of the assignment
// holds for the next command of the open session (CMD-002 rev 2).
func TestMemberConsoleRightsLive(t *testing.T) {
	f := newRightsFixture(t)
	f.listEntries(
		map[string]any{"path": "say", "passable": true},
		map[string]any{"path": "time set", "passable": true},
	)
	for _, role := range []string{rMR, rSU} {
		if status, _, b := f.send(role, "say before"); status != http.StatusOK {
			t.Fatalf("%s before the change = %d %v", role, status, b)
		}
	}
	f.listEntries(map[string]any{"path": "time set", "passable": true})
	for _, role := range []string{rMR, rSU} {
		if status, _, b := f.send(role, "say after"); status != http.StatusForbidden || b["reason"] != "not_in_list" {
			t.Errorf("%s after say left the list = %d %v", role, status, b)
		}
		var allowed struct{ Commands []struct{ Path string } }
		f.as(role).must(http.MethodGet, "/servers/"+f.server+"/commands", nil, &allowed, http.StatusOK)
		for _, c := range allowed.Commands {
			if c.Path == "say" {
				t.Errorf("%s: say still offered after it left the list", role)
			}
		}
	}

	// The assignment goes while the session stays (D-129).
	id := f.member("revoked-mod")
	as := f.assignTo(rSI, id, f.zone, "moderator", f.list, false)
	c := login(t, f.base, "revoked-mod", matrixPassword)
	if status, b, err := sendTo(f.base, c, f.server, "time set day"); err != nil || status != http.StatusOK {
		t.Fatalf("before the removal = %d %v %v", status, b, err)
	}
	if status := f.as(rSI).call(http.MethodDelete, "/assignments/"+as, nil, nil); status < 200 || status > 299 {
		t.Fatalf("remove assignment = %d", status)
	}
	if status, b, err := sendTo(f.base, c, f.server, "time set day"); err != nil || status != http.StatusNotFound {
		t.Errorf("after the removal = %d %v %v, want 404", status, b, err)
	}
	if status := c.call(http.MethodGet, "/auth/session", nil, nil); status != http.StatusOK {
		t.Errorf("session after the removal = %d, want 200", status)
	}
}

// TestMemberConsoleParallel: parallel commands each count against the
// rate limit, and none passes a check (CMD-019).
func TestMemberConsoleParallel(t *testing.T) {
	f := newRightsFixture(t)
	f.listEntries(map[string]any{"path": "say", "passable": true})
	const burst = 3
	f.as(rA).must(http.MethodPatch, "/settings", map[string]any{"ratelimit.moderator.burst": burst, "ratelimit.moderator.per_minute": 1}, nil, http.StatusOK)
	type answer struct {
		command string
		status  int
		reason  any
		err     error
	}
	var wg sync.WaitGroup
	answers := make(chan answer, 30)
	for i := range 30 {
		command := "say hi"
		switch i % 3 {
		case 1:
			command = "op eve"
		case 2:
			command = "execute run op eve"
		}
		wg.Go(func() {
			status, b, err := sendTo(f.base, f.as(rMR), f.server, command)
			answers <- answer{command, status, b["reason"], err}
		})
	}
	wg.Wait()
	close(answers)
	passed := 0
	for a := range answers {
		switch {
		case a.err != nil:
			t.Errorf("%s: %v", a.command, a.err)
		case a.command != "say hi" && a.status < 300:
			t.Errorf("%s passed in parallel: %d", a.command, a.status)
		case a.command == "op eve" && a.reason != "not_in_list",
			a.command == "execute run op eve" && a.reason != "wrapper_blocked":
			t.Errorf("%s = %d %v", a.command, a.status, a.reason)
		case a.command == "say hi" && a.status == http.StatusOK:
			passed++
		case a.command == "say hi" && a.status != http.StatusTooManyRequests:
			t.Errorf("say hi = %d %v", a.status, a.reason)
		}
	}
	// Refused commands take no token; the passable ones get the burst.
	if passed != burst {
		t.Errorf("%d of 10 parallel say hi passed, want %d", passed, burst)
	}
}

func stringOf(v any) string {
	s, _ := v.(string)
	return s
}
