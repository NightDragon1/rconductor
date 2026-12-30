// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package profiles

import (
	"regexp"
	"slices"
	"strings"
	"testing"
)

// A player as the answer of the game has it: name, id and ping.
type samplePlayer struct{ name, id, ping string }

// playerSamples are answers written after the sources each profile names;
// only the empty answers marked so are recordings of a real server. Names with the signs of the format
// must not become other players.
var playerSamples = map[string]struct {
	insert, answer, empty string
	want                  []samplePlayer
}{
	// SquadJS, squad-server/rcon.js; those who left stand in a second list.
	"squad": {"id", "----- Active Players -----\n" +
		"ID: 0 | Online IDs: EOS: 0002a10186d9414496bf20d22d3860ba steam: 76561198000000001 | Name: [CLAN] Alice | Team ID: 1 | Squad ID: 2 | Is Leader: True | Role: USA_SL_01\n" +
		"ID: 11 | Online IDs: EOS: 0002b20297ea525507cf31e33e4971cb steam: 76561198000000002 | Name: a | Team ID: 9 | b | Team ID: 2 | Squad ID: N/A | Is Leader: False | Role: RUS_Rifleman_01\n" +
		"----- Recently Disconnected Players [Max of 15] -----\n" +
		"ID: 2 | Online IDs: EOS: 0002c303a8fb636618da42f44f5a82dc steam: 76561198000000003 | Since Disconnect: 01m.10s | Name: Ghost\n",
		"----- Active Players -----\n----- Recently Disconnected Players [Max of 15] -----\n",
		[]samplePlayer{{"[CLAN] Alice", "0", ""}, {"a | Team ID: 9 | b", "11", ""}}},
	// DemmyDemon/ark_rcon, adenaud/rcon4ark.
	"ark-se": {"id", "0. Alice, Jr., 76561198000000001 \n1. Bob, 76561198000000002\n", "No Players Connected \n",
		[]samplePlayer{{"Alice, Jr.", "76561198000000001", ""}, {"Bob", "76561198000000002", ""}}},
	// Hantse/ark-asa-mcp; the id is the EOS id.
	"ark-sa": {"id", "0. Alice, 0002a10186d9414496bf20d22d3860ba\n", "No Players Connected\n",
		[]samplePlayer{{"Alice", "0002a10186d9414496bf20d22d3860ba", ""}}},
	// brandonrbridges/conan-exiles-server-manager, docs/rcon-commands.md.
	"conan-exiles": {"id", "Idx | Char name | Player name | User ID | Platform ID | Platform Name\n" +
		" 0 | Brennorr | Alice#12345 | A1B2C3 | 76561198000000001 | Steam\n",
		"Idx | Char name | Player name | User ID | Platform ID | Platform Name\n",
		[]samplePlayer{{"Brennorr", "76561198000000001", ""}}},
	// UltimateForm/mordhau-rcon-suite, tests/parsers_test.py.
	"mordhau": {"id", "SA213123AKA872, John, Wayne (smartass), 32 ms, team 0\nASDDU1231215GR, Bob, 7 ms, team 1\n3 bots\n",
		// Recorded from a Mordhau server.
		"There are currently no players present",
		[]samplePlayer{{"John, Wayne (smartass)", "SA213123AKA872", "32"}, {"Bob", "ASDDU1231215GR", "7"}}},
	// DocR3D/GG-Core, lan-dot-party/LANPilot; bots and free places do not count.
	"source-cs2": {"name", "Server:  Test\nplayers  : 2 humans, 1 bots (0 max) (not hibernating)\n---------players--------\n" +
		"  id     time ping loss      state   rate adr name\n" +
		"   0      BOT    0    0     active      0 'CSTV'\n" +
		"   2    12:41   18    0     active 786432 198.51.100.41:27005 'O'Brien \"key: x\"'\n" +
		"   3  1:01:05   25    0     active 786432 203.0.113.42:27005 'Bob'\n" +
		"65535 [NoChan]    0    0 challenging      0unknown ''\n#end\n",
		"players  : 0 humans, 1 bots (0 max) (hibernating)\n---------players--------\n  id     time ping loss      state   rate adr name\n   0      BOT    0    0     active      0 'CSTV'\n#end\n",
		[]samplePlayer{{`O'Brien "key: x"`, "", "18"}, {"Bob", "", "25"}}},
	// leighmacdonald/steamid, extra/status_test.go.
	"source-gmod": {"name", "hostname: Test\nplayers : 2 humans, 1 bots (32 max)\n" +
		"# userid name                uniqueid            connected ping loss state  adr\n" +
		"#   4247 \"Dulahan\"           [U:1:148883280]     55:09       74    0 active 1.2.64.84:27005\n" +
		"#   4235 \"a\" STEAM_0:1:1 b\"   STEAM_0:1:5551234    1:21:18   123    0 active 1.2.212.98:27005\n" +
		"#      4 \"SourceTV\"          BOT                                     active\n",
		"players : 0 humans, 1 bots (24 max)\n# userid name                uniqueid            connected ping loss state  adr\n",
		[]samplePlayer{{"Dulahan", "", "74"}, {`a" STEAM_0:1:1 b`, "", "123"}}},
	// landuo/l4d2-query for the header; the rows have a second number.
	"source-l4d2": {"name", "players : 1 humans, 1 bots (4 max) (not hibernating) (unreserved)\n\n# userid name uniqueid connected ping loss state rate adr\n" +
		"#  7 1 \"Survivor_1\" STEAM_1:1:730687327 00:51 20 0 active 100000 198.51.100.31:27005\n#  8 2 \"Coach\" BOT active\n#end\n",
		"players : 0 humans, 0 bots (4 max) (hibernating) (unreserved)\n\n# userid name uniqueid connected ping loss state rate adr\n#end\n",
		[]samplePlayer{{"Survivor_1", "", "20"}}},
	// nekomeowww/factorio-rcon-api.
	"factorio": {"name", "Online players (2):\n  Alice_1 (online)\n  Bob-2.3 (online)\n", "Online players (0):\n",
		[]samplePlayer{{"Alice_1", "", ""}, {"Bob-2.3", "", ""}}},
	// fpsacha/zomboid-control-panel.
	"project-zomboid": {"name", "Players connected (2): \n-Jane Doe\n--x-\n", "Players connected (0): \n",
		[]samplePlayer{{"Jane Doe", "", ""}, {"-x-", "", ""}}},
	// corrosionhour.com/rust-player-list-command.
	"rust": {"id", "hostname: Test\nversion : 2600 secure (secure mode enabled, connected to Steam3)\nmap     : Procedural Map\nplayers : 2 (100 max) (0 queued) (0 joining)\n\n" +
		"id                name        ping connected addr                  owner violation kicks\n" +
		"76561198000000001 \"John Doe\"  27   300.99s   203.0.113.9:12345           0.0       0\n" +
		"76561198000000002 \"a\" 1 2.0s \"b\" 5   10s   203.0.113.10:12345           0.0       0\n",
		// Recorded from a Rust Dedicated Server.
		"hostname: Test\nversion : 2638 secure (secure mode enabled, connected to Steam3)\nmap     : Procedural Map\nplayers : 0 (5 max) (0 queued) (0 joining)\n\nid name ping connected addr owner violation kicks entityId \n",
		[]samplePlayer{{"John Doe", "76561198000000001", "27"}, {`a" 1 2.0s "b`, "76561198000000002", "5"}}},
	// WoozyMasta/bercon, parser testdata; thegamecracks/berconpy.
	"dayz":  battlEyeSample,
	"arma3": battlEyeSample,
	// LakeYS/Dishorde index.js, 248Tech/Mastermind-7DTD-AI-Server-Manager.
	"7-days-to-die": {"id", "0. id=171, Alice, Jr., pos=(-12.3, 62.0, 45.1), rot=(0.0, 90.0, 0.0), remote=True, health=100, deaths=0, zombies=5, players=0, score=5, level=3, pltfmid=Steam_76561198000000001, crossid=EOS_0002a1, ip=198.51.100.81, ping=24\n" +
		"1. id=204, Evil, pos=(0, 0, 0), ping=1, pos=(1.0, 2.0, 3.0), rot=(0.0, 0.0, 0.0), remote=True, health=95, ping=48\nTotal of 2 in the game\n",
		"Total of 0 in the game\n",
		[]samplePlayer{{"Alice, Jr.", "171", "24"}, {"Evil, pos=(0, 0, 0), ping=1", "204", "48"}}},
	// The dialect palworld writes it so (internal/rcon/httpapi).
	"palworld-rest": {"id", "steam_76561198000000001  32 ms  Alice  B\n", "No players online\n",
		[]samplePlayer{{"Alice  B", "steam_76561198000000001", "32"}}},
	// Tristan-dvr/ValheimRcon, PlayerUtils.cs and ShowPlayers.cs.
	// kick takes "two words" without quotes as two, so the id goes in.
	"valheim": {"id", "Online 1\nJane Doe Steam ID:76561198000000001 Position: (1 2 3) Zone: (0 0) Player ID:42 HP:25/25 Public position: False Platform name: x Steam ID:1 Position: y\n",
		"Online 0\n", []samplePlayer{{"Jane Doe", "76561198000000001", ""}}},
}

var battlEyeSample = struct {
	insert, answer, empty string
	want                  []samplePlayer
}{"id", "Players on server:\n[#] [IP Address]:[Port] [Ping] [GUID] [Name]\n--------------------------------------------------\n" +
	"0  198.51.100.71:2302 42   a1b2c3d4e5f60718293a4b5c6d7e8f90(OK) Player Name (Lobby)\n" +
	"13 203.0.113.72:2304 -1 09f8e7d6c5b4a39281706f5e4d3c2b1a(?) 7 8.8.8.8:1 9 x\n(2 players in total)\n",
	"Players on server:\n[#] [IP Address]:[Port] [Ping] [GUID] [Name]\n--------------------------------------------------\n(0 players in total)\n",
	[]samplePlayer{{"Player Name", "0", "42"}, {"7 8.8.8.8:1 9 x", "13", "-1"}}}

// TestSRV010ShippedPatterns: the pattern of each shipped profile finds the
// players of the answer its sources describe, no address, and knows the
// answer without players.
func TestSRV010ShippedPatterns(t *testing.T) {
	for name, s := range playerSamples {
		t.Run(name, func(t *testing.T) {
			b := shipped(t, name+".yaml").Players
			if b == nil || b.Mode != "lines" {
				t.Fatalf("players = %+v, want one line per player", b)
			}
			if insert := map[string]string{"": "name"}[b.Insert] + b.Insert; insert != s.insert {
				t.Errorf("insert = %q, want %q", insert, s.insert)
			}
			re := regexp.MustCompile(b.Pattern)
			find := func(answer string) []samplePlayer {
				var got []samplePlayer
				for line := range strings.Lines(answer) {
					m := re.FindStringSubmatch(strings.TrimRight(line, "\r\n"))
					if m == nil {
						continue
					}
					group := func(n string) string {
						if i := re.SubexpIndex(n); i >= 0 {
							return m[i]
						}
						return ""
					}
					got = append(got, samplePlayer{group("name"), group("id"), group("ping")})
				}
				return got
			}
			want := slices.Clone(s.want)
			if re.SubexpIndex("id") < 0 {
				for i := range want {
					want[i].id = ""
				}
			}
			if got := find(s.answer); !slices.Equal(got, want) {
				t.Errorf("players = %q, want %q", got, want)
			}
			if (b.EmptyPattern == "") != (s.empty == "") {
				t.Fatalf("empty_pattern = %q", b.EmptyPattern)
			}
			if s.empty == "" {
				return
			}
			empty := regexp.MustCompile(b.EmptyPattern)
			matches := func(answer string) bool {
				return slices.ContainsFunc(strings.Split(answer, "\n"), empty.MatchString)
			}
			if got := find(s.empty); len(got) != 0 || !matches(s.empty) {
				t.Errorf("without players: %q, empty_pattern matches %v", got, matches(s.empty))
			}
		})
	}
}

// TestPROT004ShippedProfiles: protocol, port and the commands to
// administrate a server (CAT-010); a player goes into the commands as the
// game takes him.
func TestPROT004ShippedProfiles(t *testing.T) {
	for name, want := range map[string]struct {
		protocol string
		port     int
		commands []string
		stop     string
	}{
		"rust":          {"webrcon", 28016, []string{"status", "kick", "banid", "unban", "say", "server.save", "quit"}, "quit"},
		"dayz":          {"battleye", 2306, []string{"players", "kick", "ban", "bans", "removeBan", "say", "#shutdown"}, "#shutdown"},
		"arma3":         {"battleye", 2306, []string{"players", "kick", "ban", "bans", "removeBan", "say", "#shutdown"}, "#shutdown"},
		"7-days-to-die": {"telnet", 8081, []string{"listplayers", "kick", "ban add", "ban remove", "say", "saveworld", "shutdown"}, "shutdown"},
		"valheim":       {"source-rcon", 2458, []string{"players", "kick", "ban", "unban", "say", "save"}, ""},
	} {
		p := shipped(t, name+".yaml")
		var commands []string
		for _, c := range p.Catalog {
			commands = append(commands, c.Path)
		}
		stop := ""
		if p.Stop != nil {
			stop = p.Stop.Command
		}
		if p.Protocol.Type != want.protocol || p.Protocol.DefaultPort != want.port || !slices.Equal(commands, want.commands) || stop != want.stop {
			t.Errorf("%s: %+v, commands %q, stop %q", name, p.Protocol, commands, stop)
		}
	}
	v := shipped(t, "valheim.yaml")
	if !slices.Contains(v.Syntax.Wrappers, "consoleCommand") || v.Syntax.MaxLength != 4000 || v.SourceRCON == nil || v.SourceRCON.EndMarker != "none" {
		t.Errorf("valheim: %+v, %+v", v.Syntax, v.SourceRCON)
	}
	// Its packets have the id 0, so an end marker would never be answered.
	if p := shipped(t, "palworld.yaml"); p.SourceRCON == nil || p.SourceRCON.EndMarker != "none" {
		t.Errorf("palworld: %+v", p.SourceRCON)
	}
	log := regexp.MustCompile(shipped(t, "7-days-to-die.yaml").Telnet.LogPattern)
	for line, want := range map[string]bool{
		"2021-09-14T18:14:40 433.266 INF Executing command 'lp' by Telnet from 192.0.2.7:51234": true,
		"2021-09-14T18:14:40 433.266 WRN x":                                                     true,
		"Total of 2 in the game":                                                                false,
		"0. id=171, 2021-09-14T18:14:40 1.0 INF x,":                                             false,
	} {
		if log.MatchString(line) != want {
			t.Errorf("log line %q = %v, want %v", line, !want, want)
		}
	}
}

// TestPROT005ZomboidCatalog: the commands and levels as a real server
// (42.23.0) lists them in help and in its answer to an unknown level.
func TestPROT005ZomboidCatalog(t *testing.T) {
	commands := map[string]Command{}
	for _, c := range shipped(t, "project-zomboid.yaml").Catalog {
		commands[c.Path] = c
	}
	// Unknown to the server, or without a player to act on: godmode,
	// invisible and noclip change the caller only.
	for _, path := range []string{"addusertowhitelist", "removeadmin", "godmode", "invisible", "noclip"} {
		if _, ok := commands[path]; ok {
			t.Errorf("%s is in the catalog, the server does not take it", path)
		}
	}
	for _, path := range []string{"godmodplayer", "invisibleplayer", "noclipplayer"} {
		if _, ok := commands[path]; !ok {
			t.Errorf("%s is not in the catalog", path)
		}
	}
	levels := []string{"admin", "moderator", "gm", "observer", "priority", "user"}
	if p := commands["setaccesslevel"].Params; len(p) != 2 || !slices.Equal(p[1].Values, levels) {
		t.Errorf("setaccesslevel: %+v, want the levels %q", p, levels)
	}
}

// TestPROT005MordhauProfile: what a real server (Release 26) does. It
// closes the connection on an end marker, and kick and ban without a reason
// answer "Not enough arguments".
func TestPROT005MordhauProfile(t *testing.T) {
	p := shipped(t, "mordhau.yaml")
	if p.SourceRCON == nil || p.SourceRCON.EndMarker != "none" {
		t.Errorf("source_rcon = %+v, want end_marker none", p.SourceRCON)
	}
	for _, c := range p.Catalog {
		if c.Path != "kick" && c.Path != "ban" {
			continue
		}
		if len(c.Params) != 2 || c.Params[1].Optional {
			t.Errorf("%s: %+v, want two arguments, both needed", c.Path, c.Params)
		}
	}
	// The answer while only bots play.
	if ok, err := regexp.MatchString(p.Players.EmptyPattern, "There are 3 bots."); err != nil || !ok || p.Players.EmptyPattern == "" {
		t.Errorf("empty_pattern %q does not know a server with bots only (%v)", p.Players.EmptyPattern, err)
	}
}

// TestPROT005ConanProfile: a real server answers no empty packet as an end
// marker but reads it as a command, and its command exec runs console
// commands as con does.
func TestPROT005ConanProfile(t *testing.T) {
	p := shipped(t, "conan-exiles.yaml")
	if p.SourceRCON == nil || p.SourceRCON.EndMarker != "none" {
		t.Errorf("source_rcon = %+v, want end_marker none", p.SourceRCON)
	}
	if !slices.Contains(p.Syntax.Wrappers, "exec") {
		t.Errorf("wrappers %q without exec", p.Syntax.Wrappers)
	}
}
