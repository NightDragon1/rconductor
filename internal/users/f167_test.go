// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// TestF167UserFilterByRoleOnTheServers (D-147, ROLE-011): every account but
// the RCON admin is a member; the filter of the user list by server admin
// or moderator takes who holds the role on a server.
func TestF167UserFilterByRoleOnTheServers(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for role, want := range map[perm.Role][]string{
		perm.ServerAdmin: {"sa", "sa2"},
		perm.Moderator:   {"m", "m2"},
		perm.RCONAdmin:   {"admin"},
		RoleMember:       {"m", "m2", "sa", "sa2", "sup"},
	} {
		got, err := f.svc.List(ctx, f.as("admin"), Filter{Role: role})
		if err != nil {
			t.Fatal(err)
		}
		if n := names(got); !slices.Equal(n, want) {
			t.Errorf("filter %s = %v, want %v", role, n, want)
		}
	}
}
