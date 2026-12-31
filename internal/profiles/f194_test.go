// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package profiles

import (
	"regexp"
	"testing"
)

// TestF194NameKeepsTheID: whatever a player calls himself, the id of his
// line stays the one the game wrote. The form of the line is that of the
// sources each profile names.
func TestF194NameKeepsTheID(t *testing.T) {
	const right = "76561198000000001"
	const tail = " Position: (1 2 3) Zone: (0 0) Player ID:42 HP:25/25 Public position: False"
	for _, tc := range []struct{ profile, line, name, id string }{
		{"valheim", "Eve Steam ID:76561198000000009 Position: Steam ID:" + right + tail + " Platform name: x", "Eve Steam ID:76561198000000009 Position:", right},
		{"valheim", "Eve Steam ID:76561198000000009" + tail + " Steam ID:" + right + tail + " Platform name: x", "Eve Steam ID:76561198000000009" + tail, right},
		{"valheim", "Bob Steam ID:" + right + tail + " Platform name: x Steam ID:1 Position: y", "Bob", right},
		{"valheim", "Bob Steam ID:" + right + " Position: (1 2 3) Zone: (0 0) Public position: True", "Bob", right},
		{"ark-se", "0. Eve, 76561198000000009, " + right, "Eve, 76561198000000009", right},
		{"7-days-to-die", "0. id=171, id=9, Eve, pos=(1.0, 2.0, 3.0), ping=24", "id=9, Eve", "171"},
		{"mordhau", "SA213123AKA872, ASDDU1231215GR, Eve, 32 ms, team 0", "ASDDU1231215GR, Eve", "SA213123AKA872"},
		{"rust", right + ` "76561198000000009 "Eve"" 27 300.99s 203.0.113.9:12345 0.0 0`, `76561198000000009 "Eve"`, right},
		{"squad", "ID: 3 | Online IDs: EOS: 0002a1 steam: " + right + " | Name: Eve | Name: ID: 9 | Team ID: 1", "Eve | Name: ID: 9", "3"},
		{"palworld-rest", "steam_" + right + "  32 ms  steam_9  1 ms  Eve", "steam_9  1 ms  Eve", "steam_" + right},
		{"dayz", "0  198.51.100.71:2302 42   a1b2c3d4e5f60718293a4b5c6d7e8f90(OK) 9 203.0.113.72:2304 1 x(OK) Eve", "9 203.0.113.72:2304 1 x(OK) Eve", "0"},
	} {
		re := regexp.MustCompile(shipped(t, tc.profile+".yaml").Players.Pattern)
		m := re.FindStringSubmatch(tc.line)
		if m == nil || m[re.SubexpIndex("name")] != tc.name || m[re.SubexpIndex("id")] != tc.id {
			t.Errorf("%s: %q gives %q, want %q with the id %s", tc.profile, tc.line, m, tc.name, tc.id)
		}
	}
	// A name with the divider of the columns has no id at all.
	if re := regexp.MustCompile(shipped(t, "conan-exiles.yaml").Players.Pattern); re.MatchString(" 0 | Eve | a | b | 76561198000000009 | Alice#1 | A1B2C3 | " + right + " | Steam") {
		t.Error("conan-exiles: a line with more columns gives a player")
	}
}
