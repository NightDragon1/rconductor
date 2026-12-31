// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package logmask

import (
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// TestColorsWithinTheLine (UI-022): colors inside a text, sequences a logger
// wrote out, and a line cut at the bound; [m before a letter is ordinary
// text alone and a color next to others.
func TestColorsWithinTheLine(t *testing.T) {
	m, err := New([]Text{NewText("topsecret", false)}, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("x", agentproto.MaxLogLine-10)
	for in, want := range map[string]string{
		"a \x1b[1mtop\x1b[31msecret\x1b[0m b":      "a \x1b[1m•••\x1b[0m b",
		`msg="\x1b[36mpassword\x1b[0m=hunter2 b"`:  `msg="\x1b[36mpassword\x1b[0m=••• b"`,
		`"\u001b[36mpassword\u001b[0m: hunter2 b"`: `"\u001b[36mpassword\u001b[0m: ••• b"`,
		"[31mtop[msecret b":                        "[31m••• b",
		"password[?25h=hunter2 b":                  "password[?25h=••• b",
		long + "top[0msec":                         long + "•••",
	} {
		if got := m.Line(in); got != want {
			t.Errorf("%.60q: got %q, want %q", in, got[max(0, len(got)-60):], want[max(0, len(want)-60):])
		}
	}
}
