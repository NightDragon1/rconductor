// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package cache

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/profiles"
)

// SRV-010, SEC-006: players by line are foreign data with limits of their
// own: at most 1000 players, 128 characters each; an ID that does not fit is
// left out, since a cut one could be that of another player, and then
// nothing is put into a command.
func TestSRV010LimitsByLine(t *testing.T) {
	rules := &profiles.Profile{Players: &profiles.Players{Command: "list", Mode: profiles.PlayersLines, Insert: profiles.InsertID,
		Pattern: `^(?P<id>\S*) (?P<ping>-?\d+) (?P<name>.*)$`}}
	long := strings.Repeat("ä", 129)
	answer := "7\u202E8 42 Ste\x1bve\n" + long + " 1 " + long + "\n9 -1 a\n10 99999999999999999999 b\n11 5 \u200b\n 5 12\n"
	got, err := parsePlayerLines(context.Background(), answer, rules)
	if err != nil {
		t.Fatal(err)
	}
	type want struct {
		name, id, value string
		ping            int // -1 for none
	}
	wants := []want{{"Steve", "78", "78", 42}, {strings.Repeat("ä", 128), "", "", 1}, {"a", "9", "9", -1}, {"b", "10", "10", -1}, {"12", "", "", 5}}
	if len(got) != len(wants) {
		t.Fatalf("players = %+v", got)
	}
	for i, w := range wants {
		g := got[i]
		ping := -1
		if g.Ping != nil {
			ping = *g.Ping
		}
		if g.Name != w.name || g.ID != w.id || g.Value != w.value || ping != w.ping {
			t.Errorf("player %d = %+v ping %d, want %+v", i, g, ping, w)
		}
	}
	if many, err := parsePlayerLines(context.Background(), strings.Repeat("1 1 p\n", 1500), rules); err != nil || len(many) != 1000 {
		t.Errorf("%d players, %v; want 1000", len(many), err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := parsePlayerLines(ctx, answer, rules); !errors.Is(err, context.Canceled) {
		t.Errorf("ended search: %v", err)
	}
}
