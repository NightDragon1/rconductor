// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package logmask

import (
	"regexp"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// TestF184ColoredLinesFromAgent: a colored container log line keeps its
// value masked after the cleaning of the agent and of the panel.
func TestF184ColoredLinesFromAgent(t *testing.T) {
	for _, in := range []string{
		"\x1b[36mpassword\x1b[0m=hunter2 next",
		"\x1b[1;36mpassword\x1b[0;39m: \x1b[33mhunter2\x1b[0m next",
		"password\x1b(B\x1b[m=hunter2 next",
		"password\x1b[K=hunter2 next",
		"password\x1b]0;title\x07=hunter2 next",
		"password\x1b]8;;https://x.example\x1b\\=hunter2 next",
		"run --rcon-password\x1b[0m hunter2 next",
	} {
		lines, _ := agentproto.LimitLines([]string{in})
		got := (*Masker)(nil).Line(lines[0])
		if strings.Contains(got, "hunter2") || !strings.Contains(got, Replacement) || !strings.Contains(got, "password") {
			t.Errorf("%q: got %q", in, got)
		}
	}
}

// TestF184LinesOfOlderAgents: agents up to 1.5 send the rest of a sequence
// without its ESC. The value is masked and the other text stays as it is.
func TestF184LinesOfOlderAgents(t *testing.T) {
	m, err := New([]Text{NewText("topsecret", false)}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	m = m.WithPatterns([]*regexp.Regexp{regexp.MustCompile(`^(login )\S+`)})
	for in, want := range map[string]string{
		"[36mpassword[0m=hunter2 next":        "[36mpassword[0m=••• next",
		"[36mpassword[0m=[1;33mhunter2 next":  "[36mpassword[0m=[1;33m••• next",
		"password(B[m=hunter2 next":           "password(B[m=••• next",
		"password[K: hunter2 next":            "password[K: ••• next",
		"run --rcon-password[0m hunter2 next": "run --rcon-password[0m ••• next",
		"say top[1msecret[0m next":            "say •••[0m next",
		"[32mlogin hunter2[0m next":           "[32mlogin •••[0m next",
		"§cpassword§r: hunter2 next":          "§cpassword§r: ••• next",
	} {
		if got := m.Line(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
	for _, in := range []string{"[Server] started", "[12m ago] saved", "[31mred[0m text", "list[0] = a", "§aSteve joined", "[max] 20"} {
		if got := m.Line(in); got != in {
			t.Errorf("%q changed to %q", in, got)
		}
	}
}
