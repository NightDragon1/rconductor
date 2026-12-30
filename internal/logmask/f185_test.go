// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package logmask

import (
	"regexp"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// TestF185EveryLineOfAText: a pattern bound to the start or the end of a
// line holds in every line of a text, and the text keeps its form.
func TestF185EveryLineOfAText(t *testing.T) {
	m := (*Masker)(nil).WithPatterns([]*regexp.Regexp{regexp.MustCompile(`^(pin )\d+`), regexp.MustCompile(`(\bcode )\d+$`)})
	for in, want := range map[string]string{
		"pin 1234\npin 5678\r\npin 9":        "pin •••\npin •••\r\npin •••",
		"a code 1234\nb code 5678":           "a code •••\nb code •••",
		"x\n\npin 1234\n":                    "x\n\npin •••\n",
		"x pin 1234\ncode 5678 x\ncode 12\n": "x pin 1234\ncode 5678 x\ncode •••\n",
		"password:\n  hunter2\nnext":         "password:\n  •••\nnext",
	} {
		got, held := m.Lines([]string{in, "pin 1"}, Budget{})
		if held != 0 || len(got) != 2 || got[0] != want || got[1] != "pin •••" {
			t.Errorf("%q: got %q (%d withheld), want %q", in, got, held, want)
		}
	}
	// A log line with a carriage return in it becomes such a text.
	lines, _ := agentproto.LimitLines([]string{"loading 10%\rpin 1234"})
	if got := m.Line(lines[0]); strings.Contains(got, "1234") {
		t.Errorf("log line: %q", got)
	}
}
