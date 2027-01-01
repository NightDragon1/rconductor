// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package commands is the command pipeline (Design 3.3, Overview 4.2):
// clean the input, split it into tokens, check wrappers and the command
// list, apply the rate limit, mark, audit, send over the one connection
// of the server and return the answer.
package commands

import (
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/foreign"
	"github.com/NightDragon1/rconductor/internal/profiles"
)

// Reasons of a refused command (Design 3.5).
const (
	ReasonInvalid   = "invalid"
	ReasonNotInList = "not_in_list"
	// ReasonMessageTooLong: the built message would exceed what the server
	// takes in one command (D-081); it is never cut.
	ReasonMessageTooLong = "message_too_long"
	ReasonWrapperBlocked = "wrapper_blocked"
	ReasonRateLimited    = "rate_limited"
)

// Syntax are the command rules of the server's game profile (CAT-005).
type Syntax struct {
	CaseSensitive bool
	StripPrefix   string
	MaxLength     int
	Wrappers      []string
	// Player is the profile's player_pattern (PlayerPattern), anchored;
	// nil without one.
	Player        *regexp.Regexp
	PlayerPattern string
	// Separators start another command in the game's console (T-006).
	Separators []string
	// Message is the profile's message_command (CMD-020); nil without one.
	Message *profiles.MessageCommand
}

// HasSeparator reports whether the command holds a command separator of the
// game profile.
func HasSeparator(cmd string, syn Syntax) bool {
	for _, sep := range syn.Separators {
		if sep != "" && strings.Contains(cmd, sep) {
			return true
		}
	}
	return false
}

// ErrInvalid means the command is empty or too long after cleaning.
var ErrInvalid = errors.New("the command is empty or too long")

// Clean removes line breaks and every other control character, so that
// one input is exactly one command at the game server (CMD-006, T-005);
// tabs become spaces. It trims the input, removes the profile's prefix
// once and checks the length (CAT-005).
func Clean(input string, syn Syntax) (string, error) {
	var b strings.Builder
	for _, r := range input {
		switch {
		case r == '\t':
			b.WriteRune(' ')
		case foreign.DroppedFromCommand(r):
			// dropped
		default:
			b.WriteRune(r)
		}
	}
	cmd := strings.TrimSpace(b.String())
	if syn.StripPrefix != "" {
		cmd = strings.TrimSpace(strings.TrimPrefix(cmd, syn.StripPrefix))
	}
	if cmd == "" || (syn.MaxLength > 0 && utf8.RuneCountInString(cmd) > syn.MaxLength) {
		return "", ErrInvalid
	}
	return cmd, nil
}

// Tokens splits a cleaned command at white space.
func Tokens(cmd string) []string { return strings.Fields(cmd) }

func equal(a, b string, caseSensitive bool) bool {
	if caseSensitive {
		return a == b
	}
	return strings.EqualFold(a, b)
}

// IsWrapper reports whether the command name is a wrapper of the profile,
// such as Minecraft's execute; wrappers are always refused for moderators
// and supporters, whatever their list says (CMD-005, D-026). A namespace
// prefix in front of the name counts as the name alone: minecraft:execute
// and foo:execute are execute, whatever the namespace (Design 3.3).
func IsWrapper(tokens []string, syn Syntax) bool {
	if len(tokens) == 0 {
		return false
	}
	name := tokens[0]
	bare := ""
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		bare = name[i+1:]
	}
	for _, w := range syn.Wrappers {
		if equal(name, w, syn.CaseSensitive) || (bare != "" && equal(bare, w, syn.CaseSensitive)) {
			return true
		}
	}
	return false
}

// Allowed reports whether a list entry permits the command: the entry is
// a path of whole tokens at the start of the command, and everything
// after it passes unchanged (CMD-004). "op" does not permit "opfoo".
func Allowed(tokens, path []string, caseSensitive bool) bool {
	if len(path) == 0 || len(path) > len(tokens) {
		return false
	}
	for i, p := range path {
		if !equal(tokens[i], p, caseSensitive) {
			return false
		}
	}
	return true
}

// AllowedByList reports whether any entry of the list permits the command.
func AllowedByList(tokens []string, list []string, caseSensitive bool) bool {
	for _, entry := range list {
		if Allowed(tokens, Tokens(entry), caseSensitive) {
			return true
		}
	}
	return false
}

// CatalogEntry returns the catalog command whose path starts the command;
// of several, the longest path wins.
func CatalogEntry(tokens []string, catalog []profiles.Command, caseSensitive bool) (profiles.Command, bool) {
	var best profiles.Command
	found := false
	for _, c := range catalog {
		path := Tokens(c.Path)
		if Allowed(tokens, path, caseSensitive) && (!found || len(path) > len(Tokens(best.Path))) {
			best, found = c, true
		}
	}
	return best, found
}

// ParamProblem is a parameter that does not fit: Name is empty for an
// unexpected argument, Values are those of a choice.
type ParamProblem struct {
	Name, Code, Text string
	Values           []string
}

// refuse writes the problem into a refusal, with its code and values
// (NFR-007).
func (p *ParamProblem) refuse(d *DeniedError) {
	d.Code, d.Detail = p.Code, p.Text
	if p.Name != "" {
		d.Detail = "parameter " + p.Name + ": " + p.Text
		d.Params = map[string]any{"name": p.Name}
	}
	if len(p.Values) > 0 {
		d.Params["values"] = strings.Join(p.Values, ", ")
	}
}

// CheckParams checks the arguments after a catalog path against its
// parameters for moderators and supporters (revision 2.4 candidate 19):
// a player is a name after the profile's pattern, never a selector or a
// quoted form; a choice one of its values; a number a whole number in
// range; text the rest of the line; required parameters must be there.
// Further arguments are allowed only after a text parameter: CMD-004
// rules the path, not the form of the arguments. It returns the first
// parameter that does not fit and why, or nil.
func CheckParams(args []string, params []profiles.Param, syn Syntax) *ParamProblem {
	for i, p := range params {
		if i >= len(args) {
			if p.Optional {
				return nil
			}
			return &ParamProblem{Name: p.Name, Code: "command.param_missing", Text: "missing"}
		}
		a := args[i]
		switch p.Type {
		case profiles.ParamText:
			return nil // the rest of the line
		case profiles.ParamPlayer:
			if !PlayerName(a, syn) {
				return &ParamProblem{Name: p.Name, Code: "command.param_player", Text: "not a player name"}
			}
		case profiles.ParamChoice:
			if !slices.ContainsFunc(p.Values, func(v string) bool { return equal(a, v, syn.CaseSensitive) }) {
				return &ParamProblem{Name: p.Name, Code: "command.param_choice", Text: "not one of " + strings.Join(p.Values, ", "), Values: p.Values}
			}
		case profiles.ParamNumber:
			n, err := strconv.Atoi(a)
			if err != nil {
				return &ParamProblem{Name: p.Name, Code: "command.param_number", Text: "not a whole number"}
			}
			if (p.Min != nil && n < *p.Min) || (p.Max != nil && n > *p.Max) {
				return &ParamProblem{Name: p.Name, Code: "command.param_range", Text: "out of range"}
			}
		}
	}
	if len(args) > len(params) {
		return &ParamProblem{Code: "command.extra_argument", Text: "unexpected argument"}
	}
	return nil
}

// PlayerName reports whether a token may stand for a player: after the
// profile's pattern, or else not a selector (@a, @e[...]), not quoted and
// without control characters.
func PlayerName(a string, syn Syntax) bool {
	if syn.Player != nil {
		return syn.Player.MatchString(a)
	}
	if a == "" || strings.HasPrefix(a, "@") || strings.ContainsAny(a, "\"'`") {
		return false
	}
	return !strings.ContainsFunc(a, unicode.IsControl)
}
