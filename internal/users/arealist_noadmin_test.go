// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// TestM9ListWithoutServerAdmin: the servers without a server admin are an
// area as well (M-9): the RCON admin makes a list there and assigns a
// moderator with it; for everyone else the area does not exist.
func TestM9ListWithoutServerAdmin(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('zn', '', 'Nobody', 't')`)
	l, err := f.svc.CreateCommandListIn(ctx, f.as("admin"), "nobody", "", []Entry{{"say", true}})
	if err != nil || l.AreaKey != "" || len(l.Entries) != 1 {
		t.Fatalf("list = %+v, %v", l, err)
	}
	a, err := f.svc.CreateAssignment(ctx, f.as("admin"), AssignmentInput{
		UserID: f.ids["u1"], ZoneID: "zn", Role: perm.Moderator, CommandListID: l.ID,
	})
	if err != nil || a.Status != StatusActive {
		t.Fatalf("assignment = %+v, %v", a, err)
	}
	// Only the moderator of that area reads it, none of another area does.
	if _, err := f.svc.CommandList(ctx, f.as("u1"), l.ID); err != nil {
		t.Errorf("its moderator reads: %v", err)
	}
	for _, name := range []string{"za", "zm"} {
		if _, err := f.svc.CommandList(ctx, f.as(name), l.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s reads: %v", name, err)
		}
	}
}
