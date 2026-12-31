// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package profiles

import (
	"slices"
	"testing"
)

// TestF186SourceSeparators: each profile for a game with the Source engine
// names the command separator itself, so it holds also on a server without
// the profile source-engine.
func TestF186SourceSeparators(t *testing.T) {
	want := shipped(t, "source-engine.yaml").Syntax.Separators
	if !slices.Contains(want, ";") {
		t.Fatalf("source-engine: %q", want)
	}
	for _, name := range []string{"source-gmod", "source-l4d2", "source-cs2"} {
		got := Effective([]*Profile{shipped(t, name+".yaml")}).Syntax.Separators
		for _, s := range want {
			if !slices.Contains(got, s) {
				t.Errorf("%s: separators %q without %q", name, got, s)
			}
		}
	}
}
