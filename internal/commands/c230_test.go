// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package commands

import (
	"testing"
)

// TestC230SayPrefixChoice covers CMD-020 and D-131 in the pipeline: the
// prefix of the server's zone, a quote in the prefix stays inside the JSON
// text, and a deleted zone counts no more.
func TestC230SayPrefixChoice(t *testing.T) {
	w := newWorld(t)
	w.exec(`UPDATE zones SET say_prefix = ? WHERE id = ?`, `["B"]`, w.zone)
	last := func() string {
		t.Helper()
		got := w.gameReceived()
		if len(got) == 0 {
			t.Fatal("nothing sent")
		}
		return got[len(got)-1]
	}
	if _, err := w.send("admin", "say hi"); err != nil {
		t.Fatal(err)
	}
	if got := last(); got != `tellraw @a {"text":"","extra":[{"text":"[\"B\"] "},{"text":"admin: "},{"text":"hi"}]}` {
		t.Errorf("quote: %s", got)
	}
	w.exec(`UPDATE zones SET deleted_at = 't' WHERE id = ?`, w.zone)
	if _, err := w.send("admin", "say hi"); err != nil {
		t.Fatal(err)
	}
	if got := last(); got != `tellraw @a {"text":"","extra":[{"text":"admin: "},{"text":"hi"}]}` {
		t.Errorf("deleted zone still counts: %s", got)
	}
}
