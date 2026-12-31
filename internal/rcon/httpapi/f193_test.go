// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package httpapi_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/rcon"
)

// TestF193IndentedAnswerBounded: the indented form of an answer keeps the
// bound of the answer. 500 nested lists are 1 kB as they come and over
// 500 kB indented; 20 000 numbers are 40 kB and 160 kB.
func TestF193IndentedAnswerBounded(t *testing.T) {
	s := startPal(t)
	c := dialPal(t, s)
	for name, answer := range map[string]string{
		"nested lists":   strings.Repeat("[", 500) + "1" + strings.Repeat("]", 500),
		"nested objects": strings.Repeat(`{"a":`, 500) + "1" + strings.Repeat("}", 500),
		"many numbers":   "[" + strings.Repeat("1,", 20_000) + "1]",
	} {
		s.set("GET info", answer)
		if got, err := c.Execute(t.Context(), "info"); len(got) != 0 || !errors.Is(err, rcon.ErrTooLarge) {
			t.Errorf("%s: %d bytes, %v, want ErrTooLarge", name, len(got), err)
		}
	}
	s.set("GET info", `{"a":[1,{"b":[]}]}`)
	if got, err := c.Execute(t.Context(), "info"); err != nil || got != "{\n  \"a\": [\n    1,\n    {\n      \"b\": []\n    }\n  ]\n}" {
		t.Errorf("small answer = %q, %v", got, err)
	}
}
