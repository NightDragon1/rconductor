// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"slices"
	"testing"
)

func TestCommandListRules(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sa := f.as("sa")
	var inv *InvalidError
	for name, entries := range map[string][]Entry{
		"duplicate":    {{Path: "kick"}, {Path: "kick "}},
		"control char": {{Path: "say a\nop x"}},
		"empty":        {{Path: "   "}},
	} {
		if _, err := f.svc.CreateCommandListIn(ctx, sa, name, f.ids["sa"], entries); !errors.As(err, &inv) {
			t.Errorf("%s accepted: %v", name, err)
		}
	}
	// CAT-002: any command, also one without catalog entry.
	custom, err := f.svc.CreateCommandListIn(ctx, sa, "custom", f.ids["sa"], []Entry{{Path: "mymod reload"}})
	if err != nil {
		t.Errorf("command without catalog entry: %v", err)
	}
	// A moderator reads the lists of his area; writing it is for its
	// admins, outside them the area is not found (Design 9.3).
	if _, err := f.svc.CreateCommandListIn(ctx, f.as("m"), "x", f.ids["sa"], nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("moderator creates a list: %v", err)
	}
	if _, err := f.svc.CommandList(ctx, f.as("sa2"), "l1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign list: %v", err)
	}
	// Changing the list changes the moderators' commands without logout.
	f.revoked = nil
	entries := []Entry{{Path: "list"}}
	if _, err := f.svc.UpdateCommandList(ctx, sa, "l1", nil, &entries, f.version("command_lists", "l1")); err != nil {
		t.Fatal(err)
	}
	r, _ := f.checker.For(ctx, f.ids["m"])
	if s, _ := r.Server("s1"); !slices.Equal(s.Commands, []string{"list"}) {
		t.Errorf("moderator commands after the list change: %v", s.Commands)
	}
	if len(f.revoked) != 0 {
		t.Errorf("list change ended sessions of %v", f.revoked)
	}
	// A list in use is not deleted (M-9); an unused one is.
	if err := f.svc.DeleteCommandList(ctx, sa, "l1"); !errors.As(err, &inv) {
		t.Errorf("delete a list in use: %v", err)
	}
	r, _ = f.checker.For(ctx, f.ids["m"])
	if s, _ := r.Server("s1"); !slices.Equal(s.Commands, []string{"list"}) {
		t.Errorf("refused delete changed the moderator's commands: %v", s.Commands)
	}
	if err := f.svc.DeleteCommandList(ctx, sa, custom.ID); err != nil {
		t.Errorf("delete an unused list: %v", err)
	}
}
