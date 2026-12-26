// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"slices"
	"testing"
)

func TestAreaKey(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{nil, ""},
		{[]string{"b", "a"}, "a,b"},
		{[]string{"a", "b", "a"}, "a,b"},
	} {
		if got := AreaKey(c.in); got != c.want {
			t.Errorf("AreaKey(%v) = %q, want %q", c.in, got, c.want)
		}
	}
	if got := AdminsOf("a,b"); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("AdminsOf = %v", got)
	}
	if AdminsOf("") != nil {
		t.Error("AdminsOf of the empty key is not empty")
	}
}
