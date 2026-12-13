// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"testing"
)

// TestF165SupporterReadsNoList (ROLE-016, Design 9.3, D-169): a supporter
// reads neither the list of his moderator, which holds locked commands,
// nor the lists of the area, nor his own list; each refusal is 403 before
// any lookup and in the audit. The moderator reads his list.
func TestF165SupporterReadsNoList(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	sup := f.as("sup")
	for _, id := range []string{"l1", "ls", "unknown"} {
		if _, err := f.svc.CommandList(ctx, sup, id); !errors.Is(err, ErrForbidden) {
			t.Errorf("supporter reads list %s: %v, want forbidden", id, err)
		}
	}
	if _, err := f.svc.CommandListsOf(ctx, sup, f.ids["sa"], false); !errors.Is(err, ErrForbidden) {
		t.Errorf("supporter lists the area: %v, want forbidden", err)
	}
	if n := f.count(`SELECT count(*) FROM audit_log WHERE actor_id = ? AND result = 'denied' AND reason_code = 'forbidden'`, f.ids["sup"]); n != 4 {
		t.Errorf("audited refusals = %d, want 4", n)
	}
	l, err := f.svc.CommandList(ctx, f.as("m"), "l1")
	if err != nil || len(l.Entries) != 2 {
		t.Fatalf("moderator reads his list: %+v, %v", l, err)
	}
}
