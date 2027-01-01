// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package cache

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/rcon"
)

// answerExec answers every command, and tells the players of a game whose
// connection knows them itself.
type answerExec struct {
	answer  string
	players rcon.Players
}

func (g answerExec) Execute(context.Context, string, string) (string, error) { return g.answer, nil }

func (g answerExec) Players(context.Context, string) (rcon.Players, error) { return g.players, nil }

// valuesOf reads the player list of a new server with the shipped profile
// slug and gives the value of each name.
func valuesOf(t *testing.T, slug, answer string, names ...string) map[string]string {
	t.Helper()
	c, _, _ := newCache(t)
	c.exec = answerExec{answer: answer, players: rcon.Players{Count: len(names), Names: names}}
	ctx := context.Background()
	if _, err := c.st.DB.ExecContext(ctx, `UPDATE server_profiles SET profile_id = (SELECT id FROM game_profiles WHERE slug = ?) WHERE server_id = 's1'`, slug); err != nil {
		t.Fatal(err)
	}
	if names != nil {
		if _, err := c.st.DB.ExecContext(ctx, `UPDATE servers SET protocol = 'http-api' WHERE id = 's1'`); err != nil {
			t.Fatal(err)
		}
	}
	p, err := c.Players(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, e := range p.Entries {
		out[e.Name] = e.Value
	}
	return out
}

func checkValues(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("%s: %d players %q, want %d", what, len(got), got, len(want))
	}
	for name, value := range want {
		if v, ok := got[name]; !ok || v != value {
			t.Errorf("%s: %q has the value %q (listed %v), want %q", what, name, v, ok, value)
		}
	}
}

const mcList = "There are 9 of a max of 20 players online: "

func gmodStatus(names ...string) string {
	var b strings.Builder
	b.WriteString("players : 9 humans, 0 bots (24 max)\n# userid name                uniqueid            connected ping loss state  adr\n")
	for _, n := range names {
		b.WriteString("#   4247 \"" + n + "\"           [U:1:148883280]     55:09       74    0 active 198.51.100.4:27005\n")
	}
	return b.String()
}

// TestF195ChangedNameHasNoValue: a name that is not shown as the game wrote
// it could be that of someone else, so nothing goes into a command. Space
// around it does not count.
func TestF195ChangedNameHasNoValue(t *testing.T) {
	long := strings.Repeat("x", MaxPlayerName+1)
	checkValues(t, "one line", valuesOf(t, "minecraft-java", mcList+" Steve , St\u200beve2, Al\x07ex, "+long),
		map[string]string{"Steve": "Steve", "Steve2": "", "Alex": "", long[:MaxPlayerName]: ""})
	wide := strings.Repeat("y", MaxLineField+1)
	checkValues(t, "one per line", valuesOf(t, "source-gmod", gmodStatus("Alice", "Bo\u202eb", wide)),
		map[string]string{"Alice": "Alice", "Bob": "", wide[:MaxLineField]: ""})
	checkValues(t, "from the game", valuesOf(t, "satisfactory", "", "Ada", "E\u200bve"), map[string]string{"Ada": "Ada", "Eve": ""})
	// With an id the name does not matter.
	checkValues(t, "with ids", valuesOf(t, "squad", "----- Active Players -----\nID: 3 | Online IDs: EOS: 0002a1 | Name: E\u200bv;e | Team ID: 1\n"),
		map[string]string{"Ev;e": "3"})
}

// TestF195ColorCodes: color codes are no part of the name; the value is the
// name without them.
func TestF195ColorCodes(t *testing.T) {
	checkValues(t, "color codes", valuesOf(t, "minecraft-java", mcList+"\u00a7aSteve\u00a7r, \u00a7cAl\u200bex"),
		map[string]string{"\u00a7aSteve\u00a7r": "Steve", "\u00a7cAlex": ""})
}

// TestF186NameWithSeparator: a name with a sign that ends or quotes a part
// of a command has no value.
func TestF186NameWithSeparator(t *testing.T) {
	names := []string{"a;b", "a|b", "a&b", `a"b`, "a'b", "a`b", `a\b`}
	want := map[string]string{"Alice-1.2_3": "Alice-1.2_3"}
	for _, n := range names {
		want[n] = ""
	}
	checkValues(t, "source-gmod", valuesOf(t, "source-gmod", gmodStatus(append(names, "Alice-1.2_3")...)), want)
}

// TestF187NameWithSpace: Project Zomboid and Factorio read a name up to its
// first space, so such a name has no value there, and is shown. Other games
// keep it.
func TestF187NameWithSpace(t *testing.T) {
	checkValues(t, "project-zomboid", valuesOf(t, "project-zomboid", "Players connected (2): \n-Mira Holt\n-rj\n"),
		map[string]string{"Mira Holt": "", "rj": "rj"})
	checkValues(t, "factorio", valuesOf(t, "factorio", "Online players (2):\n  two words (online)\n  Bob (online)\n"),
		map[string]string{"two words": "", "Bob": "Bob"})
	checkValues(t, "source-gmod", valuesOf(t, "source-gmod", gmodStatus("two words")), map[string]string{"two words": "two words"})
}

// TestF197SignsACommandDrops: a name with a character that is dropped from
// every command would reach the game as the name of somebody else.
func TestF197SignsACommandDrops(t *testing.T) {
	names := []string{"Ste\ufffdve", "Ste\u2028ve", "Ste\u2029ve"}
	want := map[string]string{"Steve": "Steve"}
	for _, n := range names {
		want[n] = ""
	}
	names = append(names, "Steve")
	checkValues(t, "one per line", valuesOf(t, "source-gmod", gmodStatus(names...)), want)
	checkValues(t, "one line", valuesOf(t, "minecraft-java", mcList+strings.Join(names, ", ")), want)
	checkValues(t, "from the game", valuesOf(t, "satisfactory", "", names...), want)
}

// TestF198SpaceAtTheEdge: where the game tells where a name begins and ends,
// space there is part of it; without it the name is that of somebody else.
// In a list on one line only plain spaces belong to the separator.
func TestF198SpaceAtTheEdge(t *testing.T) {
	edge := []string{"Steve", "Steve ", " Steve", "Steve\u00a0", "\u3000Steve"}
	got := func(slug, answer string, names ...string) []string {
		c, _, _ := newCache(t)
		c.exec = answerExec{answer: answer, players: rcon.Players{Count: len(names), Names: names}}
		if _, err := c.st.DB.ExecContext(t.Context(), `UPDATE server_profiles SET profile_id = (SELECT id FROM game_profiles WHERE slug = ?) WHERE server_id = 's1'`, slug); err != nil {
			t.Fatal(err)
		}
		if names != nil {
			if _, err := c.st.DB.ExecContext(t.Context(), `UPDATE servers SET protocol = 'http-api' WHERE id = 's1'`); err != nil {
				t.Fatal(err)
			}
		}
		p, err := c.Players(t.Context(), "s1")
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range p.Entries {
			if e.Name != "Steve" {
				t.Errorf("%s: shown name = %q, want Steve", slug, e.Name)
			}
			out = append(out, e.Value)
		}
		return out
	}
	only := []string{"Steve", "", "", "", ""}
	if v := got("source-gmod", gmodStatus(edge...)); !slices.Equal(v, only) {
		t.Errorf("one per line: values %q, want %q", v, only)
	}
	if v := got("satisfactory", "", edge...); !slices.Equal(v, only) {
		t.Errorf("from the game: values %q, want %q", v, only)
	}
	if v, want := got("minecraft-java", mcList+strings.Join(edge, ", ")), []string{"Steve", "Steve", "Steve", "", ""}; !slices.Equal(v, want) {
		t.Errorf("one line: values %q, want %q", v, want)
	}
}
