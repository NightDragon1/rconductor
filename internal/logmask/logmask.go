// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package logmask masks known secrets in container log lines before the
// panel keeps or sends them (UI-022, D-088). Sources in this order: a
// built-in list of RE2 expressions, fixed in the code; the RE2 patterns of
// the profiles of the server; then the fixed texts of the RCON admin, no
// expressions. The list and the texts take time linear in the length of
// the line; a profile pattern can take more, so Lines bounds a batch in
// time, also between the patterns of one line.
package logmask

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/agentproto"
)

// Replacement stands for every masked value (D-088).
const Replacement = "•••"

// secretKey is a name that marks its value as a secret.
const secretKey = `[A-Za-z0-9_.-]*(?:password|passwd|secret|token|api[_-]?key)[A-Za-z0-9_.-]*` //nolint:gosec // names that mark secrets, no credential

// quoted is the inside of single quotes in a shell trace (set -x), where a
// quote in the value is closed, escaped and opened again.
const quoted = `(?:[^']|'\\'')*`

// dquoted is the inside of double quotes, where \" is a quote of the value.
const dquoted = `(?:[^"\\]|\\.)*`

// gap is space and terminal escape sequences, as a colored log puts them
// around a name or a separator: CSI with any parameters, also colon ones,
// and the choice of a character set such as ESC ( B.
const gap = `(?:\s|\x1b(?:\[[0-?]*[ -/]*[@-~]|[()]\w))*`

// sep is the end of a name and the separator: a closing quote of the name,
// also an escaped one or one of a Python dict, then =, ==, : or :=, with
// a gap around it.
const sep = `(?:\\?["'])?` + gap + `(?::=|==?|:)` + gap

// builtin keeps the name, separator and any opening quote (group 1) and
// any group 2, and masks the rest of the match: up to the closing quote, or
// the line end for an open one; a bare value up to space or a separator.
var builtin = []*regexp.Regexp{
	// 'KEY=value' as a whole in single quotes: up to the closing quote.
	regexp.MustCompile(`(?i)('` + secretKey + gap + `(?::=|[=:])\s*)` + quoted),
	// KEY=value, key: value, "key": "value", 'key': 'value', key := value,
	// also with prefixes such as RCON_PASSWORD or db_password.
	regexp.MustCompile(`(?i)(\b` + secretKey + sep + `")` + dquoted),
	regexp.MustCompile(`(?i)(\b` + secretKey + sep + `')` + quoted),
	// Escaped JSON inside a string: \"key\":\"value\", where \\\" is a
	// quote of the value.
	regexp.MustCompile(`(?i)(\b` + secretKey + sep + `\\")(?:[^\\]|\\\\\\"|\\[^"])*`),
	// A bare value; a backslash before a quote opens an escaped value, and
	// an = before a quote belongs to the separator.
	regexp.MustCompile(`(?i)(\b` + secretKey + sep + `)=*(?:[^\s"',;&\\=]|\\[^"']|\\$)(?:[^\s"',;&\\]|\\[^"']|\\$)*`),
	// Command-line flags: --rcon-password value, -password "value",
	// --rcon-password 'value'.
	regexp.MustCompile(`(?i)(-` + secretKey + `\s+")` + dquoted),
	regexp.MustCompile(`(?i)(-` + secretKey + `\s+')` + quoted),
	regexp.MustCompile(`(?i)(-` + secretKey + `\s+)[^\s"']+`),
	// Authorization: Bearer <token>.
	regexp.MustCompile(`(?i)(\bBearer\s+)[A-Za-z0-9._~+/=-]+`),
	// User info of a URL: scheme://user:password@host, up to the first @
	// and, for an @ in the password, up to the last one before the path.
	regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://)[^\s/@]+(@)`),
	regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://)[^\s/?#]+(@)`),
	// DSN of a Go SQL driver: user:password@tcp(host)/db, user:password@/db.
	regexp.MustCompile(`(?i)(\b[A-Za-z0-9_.-]+:)[^\s]+?(@(?:(?:tcp6?|udp|unix)\(|/))`),
}

// Line masks one line: built-in values keep their name, a text of the
// admin is replaced as a whole. Every source
// searches the line as it came, into one cover, and each run of covered
// bytes becomes one Replacement, so no source misses what another one
// changed. A line with color sequences is searched a second time without
// them; they stay in the result outside of a value. The result is cut to
// the line bound of the protocol.
func (m *Masker) Line(s string) string {
	out, _ := m.line(s, nil)
	return out
}

// line is Line; over, if set, is asked between the sources and patterns,
// and once it reports true the line is not finished: stopped is true and
// the line must not leave.
func (m *Masker) line(s string, over func() bool) (out string, stopped bool) {
	s = osc.ReplaceAllString(cut(s, agentproto.MaxLogLine), "")
	atBound := len(s) > agentproto.MaxLogLine-utf8.UTFMax
	cover := make([]int32, len(s)+1)
	found, stopped := m.mark(s, cover, atBound, over)
	if seqs := colors.FindAllStringIndex(s, -1); colored(s, seqs) && !stopped {
		var more bool
		more, stopped = m.markPlain(s, seqs, cover, atBound, over)
		found = more || found
	}
	if stopped {
		return "", true
	}
	if !found {
		return s, false
	}
	var b strings.Builder
	depth, hidden := int32(0), false
	for i := 0; i < len(s); i++ {
		depth += cover[i]
		switch {
		case depth == 0:
			b.WriteByte(s[i])
			hidden = false
		case !hidden:
			b.WriteString(Replacement)
			hidden = true
		}
	}
	return cut(b.String(), agentproto.MaxLogLine), false
}

// mark counts what every source finds in s in cover.
func (m *Masker) mark(s string, cover []int32, atBound bool, over func() bool) (found, stopped bool) {
	found, stopped = markPatterns(builtin, s, cover, over)
	if m == nil || stopped {
		return found, stopped
	}
	more, stopped := markPatterns(m.patterns, s, cover, over)
	// A pattern of a profile is written for one line, with ^ and $ at its
	// ends, so it searches each line of a longer text too.
	for from := 0; !stopped && strings.Contains(s, "\n") && from <= len(s); {
		l, _, _ := strings.Cut(s[from:], "\n")
		var again bool
		again, stopped = markPatterns(m.patterns, strings.TrimSuffix(l, "\r"), cover[from:], over)
		more = again || more
		from += len(l) + 1
	}
	if stopped {
		return true, true
	}
	return m.markTexts(s, cover, atBound) || more || found, false
}

// colors are the parts of a line that only set its look: terminal
// sequences, the same written out by a logger (\x1b[), what is left of them
// without the escape character, as agents up to 1.5 send it, and the color
// codes of Minecraft. The search without them only adds to what is masked,
// so ordinary text that looks like such a rest does no harm.
var colors = regexp.MustCompile(`(?:\x1b|\x{9b}|\\(?:x1[bB]|u001[bB]|033|e))?\[(?:[0-9;:]+[mA-HJKSTsu]|[mHJK]|\?[0-9;]*[hl]|[0-9;:?]*$)` +
	`|\x1b\[[0-?]*[ -/]*[@-~]?|\x{9b}[0-?]*[ -/]*[@-~]?|\x1b?[()][AB0]|\x1b[78=>]?` +
	`|\x{a7}[0-9A-FK-ORXa-fk-orx]`)

// colored reports whether a line needs the search without the parts seqs. A
// single [m, [H, [J or [K before a letter is ordinary text such as [main],
// as most lines of a Minecraft log have it; it counts only next to others.
func colored(s string, seqs [][]int) bool {
	return slices.ContainsFunc(seqs, func(q []int) bool {
		if q[1]-q[0] > 2 || s[q[0]] != '[' || q[1] == len(s) {
			return true
		}
		next := s[q[1]] | 0x20 // lower case
		return next < 'a' || next > 'z'
	})
}

// markPlain searches the line without the parts seqs and counts each run it
// finds in cover, at its place in s.
func (m *Masker) markPlain(s string, seqs [][]int, cover []int32, atBound bool, over func() bool) (found, stopped bool) {
	var b strings.Builder
	at := make([]int, 0, len(s)) // the place in s of each byte
	keep := func(from, to int) {
		b.WriteString(s[from:to])
		for i := from; i < to; i++ {
			at = append(at, i)
		}
	}
	last := 0
	for _, q := range seqs {
		keep(last, q[0])
		last = q[1]
	}
	keep(last, len(s))
	plain := make([]int32, len(at)+1)
	if found, stopped = m.mark(b.String(), plain, atBound, over); !found || stopped {
		return found, stopped
	}
	depth := int32(0)
	for i := range at {
		before := depth
		depth += plain[i]
		if before == 0 && depth > 0 {
			cover[at[i]]++
		}
		if before > 0 && depth == 0 {
			cover[at[i-1]+1]--
		}
	}
	if depth > 0 {
		cover[at[len(at)-1]+1]--
	}
	return true, false
}

// osc is an operating system command, such as a window title or a
// hyperlink: ESC ] up to BEL or ESC \, or up to the next escape or the
// line end when it is not closed. It never reaches the log view (#423).
var osc = regexp.MustCompile(`\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)?`)

// markPatterns counts every match of the patterns in cover: from the end
// of group 1 to the start of group 2 or the end of the match. A match the
// profile check rules out masks as a whole: without group 1, with text
// before it, or with nothing between group 1 and a group 2 that follows;
// an empty value after group 1 masks nothing, so its name stays.
// over is asked before each pattern; stopped reports that it said true.
// leadingEscape is a CSI or charset sequence, as the separator gap knows it.
var leadingEscape = regexp.MustCompile(`^\x1b(?:\[[0-?]*[ -/]*[@-~]|[()]\w)`)

func markPatterns(res []*regexp.Regexp, s string, cover []int32, over func() bool) (found, stopped bool) {
	for _, re := range res {
		if over != nil && over() {
			return found, true
		}
		for _, l := range re.FindAllStringSubmatchIndex(s, -1) {
			from, to := l[0], l[1]
			if len(l) > 3 && l[2] == l[0] && l[3] >= 0 {
				from = l[3]
			}
			if len(l) > 5 && l[4] >= from {
				to = l[4]
			}
			// A color or charset sequence at the start of the value is no
			// part of it: it stays, so the colors of the line do not run on
			// (C424); a value of such sequences alone masks nothing here.
			lead := from
			for from < to {
				m := leadingEscape.FindStringIndex(s[from:to])
				if m == nil {
					break
				}
				from += m[1]
			}
			if from >= to && from > lead {
				continue
			}
			if from >= to && l[1] > from {
				// Something after group 1 but nothing to mask: whole match.
				from, to = l[0], l[1]
			}
			if from < to {
				cover[from]++
				cover[to]--
				found = true
			}
		}
	}
	return found, false
}

// cut bounds s to n bytes on a rune boundary.
func cut(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
