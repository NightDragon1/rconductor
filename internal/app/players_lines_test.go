// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/rcon/rcontest"
)

// TestSRV010PlayersByLine reads player lists with one player per line
// through a running panel: own profiles in /data/profiles, one per case, and
// a game server that answers the command of each.
func TestSRV010PlayersByLine(t *testing.T) {
	type player struct {
		Name, ID, Value string
		Ping            *int
	}
	type list struct {
		Available bool
		Players   []string
		Entries   []player
		Count     *int
	}
	ping := func(n int) *int { return &n }
	const byID = `pattern: '^\s*(?P<id>\d+)\s+(?P<ping>\d+)\s+(?P<name>.+)$', empty_pattern: '^No players', insert: id`
	const table = "# id ping name\n  7   42  Steve\n  8   13  Alex, the <b>Great</b>\n  9    5  Steve\n(3 in total)\n"
	cases := map[string]struct {
		block, answer string
		want          list
	}{
		"id": {byID, table, list{true, []string{"Steve", "Alex, the <b>Great</b>", "Steve"}, []player{
			{"Steve", "7", "7", ping(42)}, {"Alex, the <b>Great</b>", "8", "8", ping(13)}, {"Steve", "9", "9", ping(5)},
		}, ping(3)}},
		"id-insert-name": {`pattern: '^(?P<id>\d+) (?P<name>.+)$'`, "7 Steve\r\n", list{true, []string{"Steve"},
			[]player{{"Steve", "7", "Steve", nil}}, ping(1)}},
		"names-only": {`pattern: '^- (?P<name>.+)$'`, "Players:\n- Steve\n- evil\u202Egnp\n", list{true, []string{"Steve", "evilgnp"},
			[]player{{"Steve", "", "Steve", nil}, {"evilgnp", "", "evilgnp", nil}}, ping(2)}},
		"empty":            {byID, "No players connected\n", list{true, []string{}, []player{}, ping(0)}},
		"unknown":          {byID, "Unknown command\n", list{Players: []string{}}},
		"no-empty-pattern": {`pattern: '^- (?P<name>.+)$'`, "Players:\n", list{Players: []string{}}},
	}
	game, err := rcontest.Start("rconpw", rcontest.Minecraft, func(cmd string) string {
		if cmd == "list" {
			return "There are 2 of a max of 20 players online: Steve, Alex"
		}
		return cases[cmd].answer
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(game.Close)
	r := newRestartable(t, game, "rconpw")
	dir := filepath.Join(r.root, "data", "profiles")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	for name, tc := range cases {
		yaml := fmt.Sprintf("schema: 1\nid: lines-%s\nname: Lines %s\nprotocol: { type: source-rcon, default_port: 1 }\nplayers: { command: %s, mode: lines, %s }\n", name, name, name, tc.block)
		if err := os.WriteFile(filepath.Join(dir, "lines-"+name+".yaml"), []byte(yaml), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	profiles := map[string]string{}
	for deadline := time.Now().Add(10 * time.Second); profiles["lines-id"] == "" || len(profiles) < len(cases); time.Sleep(50 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatalf("own profiles not imported: %v", profiles)
		}
		var p struct{ Items []struct{ ID, Slug string } }
		r.admin.must(http.MethodGet, "/profiles", nil, &p, http.StatusOK)
		clear(profiles)
		for _, x := range p.Items {
			for name := range cases {
				if x.Slug == "lines-"+name {
					profiles[x.Slug] = x.ID
				}
			}
		}
	}
	host, port, _ := net.SplitHostPort(game.Addr)
	n, _ := strconv.Atoi(port)
	// The profile in the old form gives the same list with names as values.
	r.waitServer("connected")
	var old list
	r.admin.must(http.MethodGet, "/servers/"+r.server+"/players", nil, &old, http.StatusOK)
	if want := (list{true, []string{"Steve", "Alex"}, []player{{"Steve", "", "Steve", nil}, {"Alex", "", "Alex", nil}}, ping(2)}); !reflect.DeepEqual(old, want) {
		t.Errorf("old form: %+v, want %+v", old, want)
	}
	for name, tc := range cases {
		var s struct{ ID string }
		r.admin.must(http.MethodPost, "/servers", map[string]any{"name": name, "profile_ids": []string{profiles["lines-"+name]}, "host": host, "port": n, "password": "rconpw"}, &s, http.StatusCreated)
		r.server = s.ID
		r.waitServer("connected")
		var got list
		r.admin.must(http.MethodGet, "/servers/"+s.ID+"/players", nil, &got, http.StatusOK)
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: %+v, want %+v", name, got, tc.want)
		}
	}
}
