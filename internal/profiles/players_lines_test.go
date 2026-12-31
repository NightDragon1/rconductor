// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package profiles

import (
	"strings"
	"testing"
)

const linesBase = "schema: 1\nid: g\nname: G\nprotocol: { type: %, default_port: 1 }\n"

func profileOf(protocol, rest string) []byte {
	return []byte(strings.Replace(linesBase, "%", protocol, 1) + rest)
}

// SRV-010, D-412: players.mode lines takes one player per line from named
// groups; the block in the old form stays valid as it was.
func TestSRV010PlayersBlock(t *testing.T) {
	for name, block := range map[string]string{
		"old form":       "players: { command: list, pattern: 'online: (.*)', separator: ',' }\n",
		"names only":     "players: { command: list, mode: lines, pattern: '^(?P<name>.+)$' }\n",
		"id, ping":       "players: { command: list, mode: lines, pattern: '^(?P<id>\\d+) (?P<ping>\\d+) (?P<name>.+)$', empty_pattern: '^No Players', insert: id }\n",
		"insert name":    "players: { command: list, mode: lines, pattern: '^(?P<name>.+)$', insert: name }\n",
		"old, with name": "players: { command: list, pattern: 'online: (.*)', insert: name }\n",
	} {
		p, err := Parse(profileOf("source-rcon", block))
		if err != nil || p.Players == nil || p.Players.Command != "list" {
			t.Errorf("%s: %+v, %v", name, p, err)
		}
	}
	for name, tc := range map[string]struct{ block, want string }{
		"unknown mode":      {"players: { command: list, mode: rows, pattern: '(?P<name>.+)' }\n", "players.mode"},
		"no name group":     {"players: { command: list, mode: lines, pattern: '^(.+)$' }\n", "named group name"},
		"insert id without": {"players: { command: list, mode: lines, pattern: '^(?P<name>.+)$', insert: id }\n", "named group id"},
		"insert id, old":    {"players: { command: list, pattern: '(?P<id>.+)', insert: id }\n", "players.insert id needs"},
		"unknown insert":    {"players: { command: list, mode: lines, pattern: '^(?P<name>.+)$', insert: ip }\n", "players.insert must be"},
		"no spaces, id":     {"players: { command: list, mode: lines, pattern: '^(?P<id>.+) (?P<name>.+)$', insert: id, no_spaces: true }\n", "players.no_spaces is only for"},
		"empty, old form":   {"players: { command: list, pattern: '(.+)', empty_pattern: 'none' }\n", "players.empty_pattern is only for"},
		"broken empty":      {"players: { command: list, mode: lines, pattern: '^(?P<name>.+)$', empty_pattern: '(' }\n", "players.empty_pattern:"},
		"long empty":        {"players: { command: list, mode: lines, pattern: '^(?P<name>.+)$', empty_pattern: '" + strings.Repeat("n", 600) + "' }\n", "players.empty_pattern:"},
	} {
		if _, err := Parse(profileOf("source-rcon", tc.block)); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: %v, want %q", name, err, tc.want)
		}
	}
}

// PROT-004: the telnet block belongs to the protocol telnet, has a valid
// pattern, and a specific profile without it keeps that of its game.
func TestPROT004TelnetBlock(t *testing.T) {
	const block = "telnet: { log_pattern: '^\\d{4}-\\d\\d-\\d\\dT' }\n"
	game, err := Parse(profileOf("telnet", block))
	if err != nil {
		t.Fatal(err)
	}
	mod, err := Parse(append(profileOf("telnet", ""), "kind: specific\n"...))
	if err != nil {
		t.Fatal(err)
	}
	if eff := Effective([]*Profile{mod, game}); eff.Telnet == nil || eff.Telnet.LogPattern != `^\d{4}-\d\d-\d\dT` {
		t.Errorf("effective telnet block = %+v, want that of the game", eff.Telnet)
	}
	for _, data := range [][]byte{profileOf("source-rcon", block), profileOf("telnet", "telnet: { log_pattern: '(' }\n"), profileOf("telnet", "telnet: {}\n")} {
		if _, err := Parse(data); err == nil || !strings.Contains(err.Error(), "telnet") {
			t.Errorf("%s: %v, want a refusal", data, err)
		}
	}
}

// PROT-004, D-390, D-415: what each protocol means for the server form and
// for the console.
func TestPROT004ProtocolTraits(t *testing.T) {
	https := &HTTPAPI{Dialect: "satisfactory"}
	for _, c := range []struct {
		protocol    string
		api         *HTTPAPI
		unencrypted bool
		messages    bool
	}{{"source-rcon", nil, true, false}, {"webrcon", nil, true, true}, {"battleye", nil, true, true}, {"telnet", nil, true, false}, {"http-api", https, false, false}} {
		if _, err := Parse(profileOf(c.protocol, map[bool]string{true: "http_api: { dialect: satisfactory }\n"}[c.api != nil])); err != nil {
			t.Errorf("%s: %v", c.protocol, err)
		}
		if Unencrypted(c.protocol, c.api) != c.unencrypted || ServerMessages(c.protocol) != c.messages {
			t.Errorf("%s: unencrypted %v, messages %v", c.protocol, Unencrypted(c.protocol, c.api), ServerMessages(c.protocol))
		}
	}
}
