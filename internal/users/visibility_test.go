// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/perm"
)

func ids(list []User) []string {
	out := []string{}
	for _, u := range list {
		out = append(out, u.ID)
	}
	slices.Sort(out)
	return out
}

// TestVisibilityModelV2 (ROLE-016, M-11, D-141): a server admin sees the
// users of his areas and his co-admins, reads them, changes none of them
// (403); a user of a foreign area is 404, also for a write; the RCON
// admin keeps the account sovereignty.
func TestVisibilityModelV2(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	co := f.ids["u2"]
	// u2 becomes co-admin of area A: the area key holds both.
	f.exec(`UPDATE zones SET area_key = ? WHERE area_key = ?`, sortedKey(f.ids["za"], co), f.ids["za"])
	f.exec(`UPDATE command_lists SET area_key = ? WHERE area_key = ?`, sortedKey(f.ids["za"], co), f.ids["za"])
	other, err := f.svc.CreateAssignment(ctx, f.as("zb"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"})
	if err != nil {
		t.Fatal(err)
	}
	_ = other
	list, err := f.svc.List(ctx, f.as("za"), Filter{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{f.ids["za"], f.ids["zm"], co}
	slices.Sort(want)
	if got := ids(list); !slices.Equal(got, want) {
		t.Fatalf("server admin sees %v, want %v", got, want)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), co); err != nil {
		t.Fatalf("read the co-admin: %v", err)
	}
	if _, err := f.svc.Get(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Fatalf("user of a foreign area: %v", err)
	}
	locked := true
	name := "x"
	for _, c := range []struct {
		name   string
		target string
		up     Update
		want   error
	}{
		{"lock the moderator", f.ids["zm"], Update{Disabled: &locked}, ErrForbidden},
		{"rename the co-admin", co, Update{FirstName: &name}, ErrForbidden},
		{"lock a foreign user", f.ids["u1"], Update{Disabled: &locked}, ErrNotFound},
	} {
		c.up.Version = f.version("users", c.target)
		if _, err := f.svc.Update(ctx, f.as("za"), c.target, c.up); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if err := f.svc.Delete(ctx, f.as("za"), f.ids["zm"]); !errors.Is(err, ErrForbidden) {
		t.Errorf("delete the moderator: %v", err)
	}
	if err := f.svc.EndSessions(ctx, f.as("za"), f.ids["zm"]); !errors.Is(err, ErrForbidden) {
		t.Errorf("end the sessions of the moderator: %v", err)
	}
	if err := f.svc.Delete(ctx, f.as("za"), f.ids["u1"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete a foreign user: %v", err)
	}
	if u, err := f.svc.Update(ctx, f.as("admin"), f.ids["zm"], Update{Disabled: &locked, Version: f.version("users", f.ids["zm"])}); err != nil || !u.Disabled {
		t.Fatalf("RCON admin locks: %+v, %v", u, err)
	}
	if !slices.Equal(f.revoked, []string{f.ids["zm"]}) {
		t.Fatalf("sessions ended for %v, want only the locked one", f.revoked)
	}
	if me, err := f.svc.Get(ctx, f.as("u1"), f.ids["u1"]); err != nil || me.ID != f.ids["u1"] {
		t.Fatalf("own user: %v", err)
	}
}

func sortedKey(ids ...string) string {
	s := slices.Clone(ids)
	slices.Sort(s)
	out := ""
	for i, id := range s {
		if i > 0 {
			out += ","
		}
		out += id
	}
	return out
}

// TestUnassignedList (D-125, D-130): the admin of the last zone and a
// moderator who manages its supporters list the account; a moderator
// without the right, or without the global release, gets 404.
func TestUnassignedList(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	f.exec(`UPDATE users SET unassigned_since = '2027-01-04T10:00:00Z', last_zone_id = 'zz' WHERE id = ?`, f.ids["u1"])
	f.exec(`UPDATE users SET unassigned_since = '2027-01-04T10:00:00Z', last_zone_id = 'zy' WHERE id = ?`, f.ids["u2"])
	for _, c := range []struct {
		as   string
		want []string
	}{{"za", []string{f.ids["u1"]}}, {"zb", []string{f.ids["u2"]}}, {"zm", []string{f.ids["u1"]}}} {
		list, err := f.svc.Unassigned(ctx, f.as(c.as))
		if err != nil || !slices.Equal(ids(list), c.want) {
			t.Errorf("%s: %v, %v; want %v", c.as, ids(list), err, c.want)
		}
	}
	all, err := f.svc.Unassigned(ctx, f.as("admin"))
	if err != nil || len(all) < 2 {
		t.Fatalf("RCON admin: %v, %v", ids(all), err)
	}
	if u, err := f.svc.Get(ctx, f.as("zm"), f.ids["u1"]); err != nil || u.ID != f.ids["u1"] {
		t.Fatalf("moderator reads an account of the list: %v", err)
	}
	f.exec(`UPDATE assignments SET may_manage_supporters = 0 WHERE id = ?`, f.modAs.ID)
	if _, err := f.svc.Unassigned(ctx, f.as("zm")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("without the supporter right: %v", err)
	}
	f.exec(`UPDATE assignments SET may_manage_supporters = 1 WHERE id = ?`, f.modAs.ID)
	f.exec(`UPDATE settings SET value = 'false' WHERE key = 'supporters.enabled'`)
	if _, err := f.svc.Unassigned(ctx, f.as("zm")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("without the global release: %v", err)
	}
	if _, err := f.svc.Unassigned(ctx, f.as("u1")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member: %v", err)
	}
}

// TestAreaLists (M-9, ROLE-014): an admin makes lists in his area only, a
// list may be passable only; a moderator reads the lists of his area and
// changes none; a locked command in a list a supporter uses is refused;
// a list in use is not deleted.
func TestAreaLists(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	area := f.ids["za"]
	l, err := f.svc.CreateCommandListIn(ctx, f.as("za"), "helpers", area, []Entry{{"say", true}})
	if err != nil || l.AreaKey != area {
		t.Fatalf("list = %+v, %v", l, err)
	}
	var inv *InvalidError
	if _, err := f.svc.CreateCommandListIn(ctx, f.as("za"), "x", f.ids["zb"], nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("list in a foreign area: %v", err)
	}
	if _, err := f.svc.CreateCommandListIn(ctx, f.as("za"), "x", "", nil); !errors.As(err, &inv) {
		t.Errorf("list without area: %v", err)
	}
	if _, err := f.svc.CreateCommandListIn(ctx, f.as("zm"), "x", area, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("moderator makes a list: %v", err)
	}
	mine, err := f.svc.CommandListsOf(ctx, f.as("zm"), "", false)
	if err != nil || len(mine) != 3 {
		t.Fatalf("moderator reads %d lists, %v", len(mine), err)
	}
	if _, err := f.svc.CommandList(ctx, f.as("zb"), l.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign admin reads: %v", err)
	}
	v := f.version("command_lists", l.ID)
	if _, err := f.svc.UpdateCommandList(ctx, f.as("zm"), l.ID, nil, &[]Entry{{"say", true}}, v); !errors.Is(err, ErrForbidden) {
		t.Errorf("moderator changes a list: %v", err)
	}
	if _, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: l.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.UpdateCommandList(ctx, f.as("za"), l.ID, nil, &[]Entry{{"say", true}, {"kick", false}}, v); !errors.As(err, &inv) {
		t.Errorf("locked command in a supporter list: %v", err)
	}
	if err := f.svc.DeleteCommandList(ctx, f.as("za"), l.ID); !errors.As(err, &inv) {
		t.Errorf("delete a list in use: %v", err)
	}
	unused, err := f.svc.CommandListsOf(ctx, f.as("za"), area, true)
	if err != nil || slices.ContainsFunc(unused, func(c CommandList) bool { return c.ID == l.ID || c.ID == "lk" }) {
		t.Fatalf("unused lists = %+v, %v", unused, err)
	}
}

// TestApproveSwitch (R2): the switch of a server admin is stored under the
// model 1.4 and makes the supporters of his moderators wait.
func TestApproveSwitch(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	p := &Profiles{users: f.svc}
	on := true
	u, err := p.Update(ctx, f.as("za"), ProfileUpdate{ApproveSupporterInvites: &on})
	if err != nil || !u.ApproveSupporterInvites {
		t.Fatalf("switch = %+v, %v", u, err)
	}
	a, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"})
	if err != nil || a.Status != StatusPending {
		t.Fatalf("assignment = %+v, %v", a, err)
	}
}
