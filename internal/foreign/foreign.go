// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package foreign cleans data from game servers and agents before the
// panel keeps or forwards it (SEC-006): valid UTF-8, bounded in size,
// without control characters. Escaping is left to the output (JSON here,
// the interface in the browser); color codes stay for the interface to
// translate into its fixed list of styles.
package foreign

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Text cleans free text such as an RCON answer or a log line: invalid
// UTF-8 becomes U+FFFD, line ends become \n, and control characters other
// than \n and \t are dropped. Format characters stay, longer text is the
// interface's to isolate (revision 2.2 candidate 9). The result has at most
// maxBytes bytes, cut at a character boundary; truncated reports a cut.
func Text(s string, maxBytes int) (out string, truncated bool) {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = strings.ReplaceAll(s, "\r\n", "\n")
	var b strings.Builder
	b.Grow(min(len(s), maxBytes))
	for _, r := range s {
		switch {
		case r == '\r':
			r = '\n'
		case r != '\n' && r != '\t' && unicode.IsControl(r):
			continue
		}
		if b.Len()+utf8.RuneLen(r) > maxBytes {
			return b.String(), true
		}
		b.WriteRune(r)
	}
	return b.String(), false
}

// sequence is a terminal control sequence as a whole: CSI (ESC [ or U+009B)
// up to its final byte; OSC and the other strings (ESC ] and so on) up to
// BEL, ESC \ or U+009C, or up to the next escape or the line end when it is
// not closed; the choice of a character set such as ESC ( B; the single
// characters 7, 8, = and >. Of an incomplete one goes what is there.
var sequence = regexp.MustCompile(`(?:\x1b\[|\x{9b})[0-?]*[ -/]*[@-~]?` +
	`|(?:\x1b[\]PX^_]|[\x{90}\x{98}\x{9d}-\x{9f}])[^\x07\x1b\x{9c}\r\n]*(?:\x07|\x1b\\|\x{9c})?` +
	`|\x1b[ -/]+[0-~]?|\x1b[78=>]?`)

// LogText cleans like Text and drops terminal control sequences as a whole
// before, so that no part of them comes between a name and its value when
// the text is masked. Color codes of a game (such as \u00a7a) stay.
func LogText(s string, maxBytes int) (out string, truncated bool) {
	return Text(sequence.ReplaceAllString(strings.ToValidUTF8(s, "\uFFFD"), ""), maxBytes)
}

// Name cleans an identifier such as a player or container name: control
// and format characters (among them bidi overrides that reverse the
// display) are dropped, surrounding space is trimmed and at most maxRunes
// characters are kept (revision 2.2 candidate 9).
func Name(s string, maxRunes int) string {
	s = strings.ToValidUTF8(s, "\uFFFD")
	s = strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s))
	if utf8.RuneCountInString(s) > maxRunes {
		s = strings.TrimSpace(string([]rune(s)[:maxRunes]))
	}
	return s
}

// DroppedFromCommand reports whether a command loses r when it is cleaned
// (CMD-006): control characters, which end a line or do worse, the line and
// paragraph separators and what stands for broken text. A tab is replaced
// by a space before.
func DroppedFromCommand(r rune) bool {
	return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' || r == utf8.RuneError
}

// Blank reports whether a text shows nothing: it is empty or holds only
// space, control, format characters (such as U+200B or bidi marks),
// variation selectors and the characters that render as blank (Hangul
// fillers, Khmer inherent vowels, the blank Braille pattern). Such a text
// counts as missing (SEC-006).
func Blank(s string) bool {
	for _, r := range s {
		switch {
		case unicode.IsSpace(r), unicode.IsControl(r), unicode.Is(unicode.Cf, r),
			unicode.Is(unicode.Variation_Selector, r):
		case r == '\u034F', r == '\u115F', r == '\u1160', r == '\u17B4', r == '\u17B5', r == '\u2800', r == '\u3164', r == '\uFFA0':
		default:
			return false
		}
	}
	return true
}
