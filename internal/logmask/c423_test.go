// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

//go:build rcd14

package logmask

import "testing"

// TestC423OSCFiltered: operating system commands (ESC ] … BEL and
// ESC ] … ESC \), such as a window title or a hyperlink, do not reach the
// log view; the text around them stays.
func TestC423OSCFiltered(t *testing.T) {
	m, err := New(nil, DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{
		"a\x1b]0;window title\x07b":                             "ab",
		"a\x1b]2;title\x1b\\b":                                  "ab",
		"see \x1b]8;;https://x.example\x1b\\link\x1b]8;;\x1b\\": "see link",
		"\x1b[32mgreen\x1b[0m":                                  "\x1b[32mgreen\x1b[0m",
		"open \x1b]0;never ends":                                "open ",
		"password=\x1b]0;t\x07hunter2":                          "password=•••",
	} {
		if got := m.Line(in); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
