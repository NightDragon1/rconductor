// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package foreign

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestText(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want string
		max      int
		cut      bool
	}{
		"html stays text":   {"<b>hi</b><script>alert(1)</script>", "<b>hi</b><script>alert(1)</script>", 100, false},
		"color codes stay":  {"§cRed §zodd", "§cRed §zodd", 100, false},
		"line ends":         {"a\r\nb\rc\n\td", "a\nb\nc\n\td", 100, false},
		"controls dropped":  {"a\x00b\x1b[31mc\x7fd\u0085e", "ab[31mcde", 100, false},
		"bidi kept":         {"x\u202Ey", "x\u202Ey", 100, false},
		"invalid utf-8":     {"a\xffb", "a\uFFFDb", 100, false},
		"cut at boundary":   {"aä€", "aä", 4, true},
		"exactly the limit": {"abcd", "abcd", 4, false},
	} {
		got, cut := Text(tc.in, tc.max)
		if got != tc.want || cut != tc.cut {
			t.Errorf("%s: Text(%q) = %q, %v; want %q, %v", name, tc.in, got, cut, tc.want, tc.cut)
		}
		if len(got) > tc.max || !utf8.ValidString(got) {
			t.Errorf("%s: %q over the limit or not UTF-8", name, got)
		}
	}
}

func TestName(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want string
		max      int
	}{
		"script stays text": {"<script>alert(1)</script>", "<script>alert(1)</script>", 64},
		"bidi override":     {"evil\u202Egnp.exe", "evilgnp.exe", 64},
		"zero width":        {"Ste\u200Bve\uFEFF", "Steve", 64},
		"controls":          {" \tA\x00l\x1bex\n ", "Alex", 64},
		"invalid utf-8":     {"a\xffb", "a\uFFFDb", 64},
		"long":              {strings.Repeat("ä", 70), strings.Repeat("ä", 64), 64},
	} {
		if got := Name(tc.in, tc.max); got != tc.want {
			t.Errorf("%s: Name(%q) = %q, want %q", name, tc.in, got, tc.want)
		}
	}
}

// TestBlank: space, control, format and other invisible characters alone
// are no text; any visible character is one (SEC-006).
func TestBlank(t *testing.T) {
	for _, s := range []string{"", " \n\t\r", "\u200B\u200C\u200D\u2060\uFEFF", "\u202E\u2066\u2069\u061C",
		"\uFE0F\U000E0100", "\u034F\u115F\u1160\u17B4\u17B5\u2800\u3164\uFFA0", "\u00AD", "\x00\x1b"} {
		if !Blank(s) {
			t.Errorf("Blank(%q) = false", s)
		}
	}
	for _, s := range []string{"a", "\u200Bx", " . ", "\u00e9", "\U0001F600", "\u3000\u4e00"} {
		if Blank(s) {
			t.Errorf("Blank(%q) = true", s)
		}
	}
}

// TestLogText: control sequences go as a whole, as ECMA-48 and xterm
// define them, also an incomplete one at the line end; other text stays.
func TestLogText(t *testing.T) {
	for in, want := range map[string]string{
		"a\x1b[1;36mb\x1b[0mc":               "abc",
		"a\x1b[38:2::1:2:3mb\x1b[?25lc":      "abc",
		"a\u009b31mb":                        "ab",
		"a\x1b(Bb\x1b[mc":                    "abc",
		"a\x1b]0;title\x07b":                 "ab",
		"a\x1b]8;;https://x\x1b\\b":          "ab",
		"a\x1b]0;open\nb":                    "a\nb",
		"a\x1b]0;open\x1b[0mb":               "ab",
		"a\x1b7b\x1b8c":                      "abc",
		"a\x1b[31":                           "a",
		"a\x1b":                              "a",
		"a\x1b(":                             "a",
		"a\x1b[2K\rb":                        "a\nb",
		"[Server] [12m ago] list[0] \u00a7c": "[Server] [12m ago] list[0] \u00a7c",
	} {
		if got, cut := LogText(in, 100); got != want || cut {
			t.Errorf("LogText(%q) = %q, %v; want %q", in, got, cut, want)
		}
	}
	// Sequences do not count toward the bound.
	if got, cut := LogText("\x1b[31mab\x1b[0mcd", 4); got != "abcd" || cut {
		t.Errorf("at the bound: %q, %v", got, cut)
	}
}
