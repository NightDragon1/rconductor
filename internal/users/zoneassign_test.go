// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// fakeZones reads the structure straight from the tables, as the logic of
// internal/zones will (Design 9.8); the tests set areas and zones by hand.
type fakeZones struct{ st *store.Store }

func (z fakeZones) ZoneByID(ctx context.Context, id string) (zones.Zone, error) {
	var out zones.Zone
	var un int
	err := z.st.DB.QueryRowContext(ctx, `SELECT id, area_key, name, is_unassigned FROM zones WHERE id = ? AND deleted_at IS NULL`, id).
		Scan(&out.ID, &out.AreaKey, &out.Name, &un)
	if errors.Is(err, sql.ErrNoRows) {
		return out, zones.ErrNotFound
	}
	out.IsUnassigned = un == 1
	return out, err
}

func (z fakeZones) ActorAreas(ctx context.Context, a zones.Actor) ([]string, error) {
	rows, err := z.st.DB.QueryContext(ctx, `SELECT DISTINCT area_key FROM zones WHERE deleted_at IS NULL`)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			return nil, err
		}
		if a.RCONAdmin || slices.Contains(zones.AdminsOf(k), a.UserID) {
			out = append(out, k)
		}
	}
	return out, rows.Err()
}

func (z fakeZones) CanManageZone(ctx context.Context, a zones.Actor, id string) (bool, error) {
	zn, err := z.ZoneByID(ctx, id)
	if errors.Is(err, zones.ErrNotFound) {
		return false, nil
	}
	return a.RCONAdmin || slices.Contains(zones.AdminsOf(zn.AreaKey), a.UserID), err
}

func (z fakeZones) CanManageSupporters(ctx context.Context, a zones.Actor, id string) (bool, error) {
	if ok, err := z.CanManageZone(ctx, a, id); ok || err != nil {
		return ok, err
	}
	var n int
	err := z.st.DB.QueryRowContext(ctx, `SELECT count(*) FROM assignments WHERE user_id = ? AND zone_id = ? AND role = 'moderator'
		AND status = 'active' AND may_manage_supporters = 1
		AND EXISTS (SELECT 1 FROM settings WHERE key = 'supporters.enabled' AND value = 'true')`, a.UserID, id).Scan(&n)
	return n > 0, err
}

func (z fakeZones) LeaveServerAdmin(ctx context.Context, tx *sql.Tx, a zones.Actor, serverIDs []string) error {
	for _, id := range serverIDs {
		if _, err := tx.ExecContext(ctx, `DELETE FROM server_admins WHERE user_id = ? AND server_id = ?`, a.UserID, id); err != nil {
			return err
		}
	}
	return nil
}

type notice struct {
	to   []string
	text string
}

type fakeNotices struct {
	mu   sync.Mutex
	sent []notice
}

func (n *fakeNotices) SystemTx(_ context.Context, _ *sql.Tx, to []string, text string) (string, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.sent = append(n.sent, notice{to, text})
	return "msg", nil
}

func (n *fakeNotices) Announce([]string, string) {}

// zoneFixture: area A with admin "za" and zone Z (list lp passable, lk
// with a locked command), moderator "zm" in Z who manages supporters,
// area B with admin "zb" and zone Y; members "u1", "u2" without role.
type zoneFixture struct {
	*fixture
	notices *fakeNotices
	modAs   ZoneAssignment
}

func newZoneFixture(t *testing.T) *zoneFixture {
	t.Helper()
	f := newFixture(t)
	f.modelV2(time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC))
	f.svc.UseStructure(fakeZones{f.st})
	for _, n := range []string{"za", "zb", "zm", "u1", "u2"} {
		f.ids[n] = storetest.CreateUser(t, f.st, storetest.User{Pseudonym: n, Role: "supporter"})
	}
	f.exec(`UPDATE settings SET value = 'true' WHERE key = 'supporters.enabled'`)
	f.exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES ('zz', ?, 'Z', 't'), ('zy', ?, 'Y', 't')`, f.ids["za"], f.ids["zb"])
	f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('zu', ?, 'Unassigned', 1, 't')`, f.ids["za"])
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES
		('lp', 'lp', ?1, ?2, 't', 't'), ('lk', 'lk', ?1, ?2, 't', 't'), ('ly', 'ly', ?3, ?4, 't', 't')`,
		f.ids["za"], f.ids["za"], f.ids["zb"], f.ids["zb"])
	f.exec(`INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES ('e1', 'lp', 'say', 1), ('e2', 'lk', 'say', 1), ('e3', 'lk', 'kick', 0), ('e4', 'ly', 'say', 1)`)
	z := &zoneFixture{fixture: f, notices: &fakeNotices{}}
	var err error
	z.modAs, err = f.svc.CreateAssignment(context.Background(), f.as("za"), AssignmentInput{
		UserID: f.ids["zm"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lk", MayManageSupporters: true,
	})
	if err != nil || z.modAs.Status != StatusActive {
		t.Fatalf("moderator assignment = %+v, %v", z.modAs, err)
	}
	return z
}

// TestCreateAssignmentFieldRights (ROLE-014, Design 9.3): a moderator who
// manages supporters assigns a supporter; the abuse cases in their order.
func TestCreateAssignmentFieldRights(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	f.exec(`UPDATE users SET unassigned_since = 't' WHERE id = ?`, f.ids["u1"])
	sup := AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}
	a, err := f.svc.CreateAssignment(ctx, f.as("zm"), sup)
	if err != nil || a.Status != StatusActive || a.AreaKey != f.ids["za"] || a.ZoneName != "Z" {
		t.Fatalf("supporter = %+v, %v", a, err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NULL`, f.ids["u1"]) != 1 {
		t.Fatal("an active assignment did not end the countdown")
	}
	errInvalid := errors.New("invalid")
	for _, c := range []struct {
		name string
		as   string
		in   AssignmentInput
		want error
	}{
		{"second in the zone", "zm", sup, ErrConflict},
		{"locked command for a supporter", "zm", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lk"}, errInvalid},
		{"moderator assigns a moderator", "zm", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}, ErrForbidden},
		{"moderator sets the supporter right", "zm", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp", MayManageSupporters: true}, ErrForbidden},
		{"list of a foreign area", "zm", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "ly"}, errInvalid},
		{"zone of a foreign area", "zm", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zy", Role: perm.Supporter, CommandListID: "lp"}, ErrNotFound},
		{"admin into a foreign zone", "za", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"}, ErrNotFound},
		{"Unassigned zone", "za", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zu", Role: perm.Moderator, CommandListID: "lp"}, errInvalid},
		{"unknown zone", "za", AssignmentInput{UserID: f.ids["u2"], ZoneID: "nope", Role: perm.Moderator, CommandListID: "lp"}, ErrNotFound},
		{"unknown user", "za", AssignmentInput{UserID: "nope", ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}, ErrNotFound},
		{"RCON admin as target", "za", AssignmentInput{UserID: f.ids["admin"], ZoneID: "zz", Role: perm.Moderator, CommandListID: "lp"}, errInvalid},
		{"no role", "za", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: "", CommandListID: "lp"}, errInvalid},
		{"member without role in the zone", "u2", AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}, ErrNotFound},
	} {
		_, err := f.svc.CreateAssignment(ctx, f.as(c.as), c.in)
		var inv *InvalidError
		if errors.Is(c.want, errInvalid) {
			if !errors.As(err, &inv) {
				t.Errorf("%s: %v, want invalid", c.name, err)
			}
		} else if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}

	// Without the supporter right, or without the global release: 403.
	f.exec(`UPDATE assignments SET may_manage_supporters = 0 WHERE id = ?`, f.modAs.ID)
	u2 := AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}
	if _, err := f.svc.CreateAssignment(ctx, f.as("zm"), u2); !errors.Is(err, ErrForbidden) {
		t.Errorf("without the supporter right: %v", err)
	}
	f.exec(`UPDATE assignments SET may_manage_supporters = 1 WHERE id = ?`, f.modAs.ID)
	f.exec(`UPDATE settings SET value = 'false' WHERE key = 'supporters.enabled'`)
	if _, err := f.svc.CreateAssignment(ctx, f.as("zm"), u2); !errors.Is(err, ErrForbidden) {
		t.Errorf("without the global release: %v", err)
	}
}

// TestAssignmentR2 (R2): with the switch of an admin of the area, a
// supporter of a moderator waits; the moderator cannot approve it, the
// admin can, once.
func TestAssignmentR2(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	f.exec(`UPDATE users SET approve_supporter_invites = 1 WHERE id = ?`, f.ids["za"])
	a, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"})
	if err != nil || a.Status != StatusPending {
		t.Fatalf("assignment = %+v, %v", a, err)
	}
	if _, err := f.svc.ApproveAssignment(ctx, f.as("zm"), a.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("moderator approves: %v", err)
	}
	if _, err := f.svc.ApproveAssignment(ctx, f.as("zb"), a.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign admin approves: %v", err)
	}
	if got, err := f.svc.ApproveAssignment(ctx, f.as("za"), a.ID); err != nil || got.Status != StatusActive {
		t.Fatalf("admin approves: %+v, %v", got, err)
	}
	if _, err := f.svc.ApproveAssignment(ctx, f.as("za"), a.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("second approval: %v", err)
	}
	// The admin's own supporter needs no approval.
	if b, err := f.svc.CreateAssignment(ctx, f.as("za"), AssignmentInput{UserID: f.ids["u2"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}); err != nil || b.Status != StatusActive {
		t.Fatalf("admin's supporter = %+v, %v", b, err)
	}
}

// TestUpdateAssignment (ROLE-014, ROLE-019): with the current version it
// stores, a stale one changes nothing, none is 428; the moderator cannot
// raise a supporter or give the supporter right.
func TestUpdateAssignment(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	v := f.modAs.Version
	lp := "lp"
	got, err := f.svc.UpdateAssignment(ctx, f.as("za"), f.modAs.ID, AssignmentChange{CommandListID: &lp, Version: &v})
	if err != nil || got.CommandListID != "lp" || got.Version == v {
		t.Fatalf("update = %+v, %v", got, err)
	}
	lk := "lk"
	if _, err := f.svc.UpdateAssignment(ctx, f.as("za"), f.modAs.ID, AssignmentChange{CommandListID: &lk, Version: &v}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version: %v", err)
	}
	if _, err := f.svc.UpdateAssignment(ctx, f.as("za"), f.modAs.ID, AssignmentChange{CommandListID: &lk}); !errors.Is(err, ErrPreconditionRequired) {
		t.Fatalf("no version: %v", err)
	}
	if a, _ := f.svc.Assignment(ctx, f.as("za"), f.modAs.ID); a.CommandListID != "lp" {
		t.Fatal("a refused change was stored")
	}
	sup, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	mod, yes := perm.Moderator, true
	for name, c := range map[string]AssignmentChange{
		"raise to moderator":       {Role: &mod, Version: &sup.Version},
		"give the supporter right": {MayManageSupporters: &yes, Version: &sup.Version},
	} {
		if _, err := f.svc.UpdateAssignment(ctx, f.as("zm"), sup.ID, c); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := f.svc.UpdateAssignment(ctx, f.as("zm"), f.modAs.ID, AssignmentChange{CommandListID: &lk, Version: &got.Version}); !errors.Is(err, ErrForbidden) {
		t.Errorf("moderator changes his own assignment: %v", err)
	}
	y := "zy"
	cur, _ := f.svc.Assignment(ctx, f.as("za"), f.modAs.ID)
	if _, err := f.svc.UpdateAssignment(ctx, f.as("za"), f.modAs.ID, AssignmentChange{ZoneID: &y, Version: &cur.Version}); !errors.Is(err, ErrNotFound) {
		t.Errorf("move into a foreign zone: %v", err)
	}

	// Two changes with the same version: one passes.
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, l := range []string{"lp", "lk"} {
		wg.Go(func() {
			_, errs[i] = f.svc.UpdateAssignment(ctx, f.as("za"), f.modAs.ID, AssignmentChange{CommandListID: &l, Version: &cur.Version})
		})
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) || (!errors.Is(errs[0], ErrConflict) && !errors.Is(errs[1], ErrConflict)) {
		t.Fatalf("parallel changes: %v", errs)
	}
}

// TestAssignmentVisibility (ROLE-016): an assignment of a foreign area is
// 404, also when the same user is visible; a list shows only the own
// area's.
func TestAssignmentVisibility(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	other, err := f.svc.CreateAssignment(ctx, f.as("zb"), AssignmentInput{UserID: f.ids["zm"], ZoneID: "zy", Role: perm.Moderator, CommandListID: "ly"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Assignment(ctx, f.as("za"), other.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign assignment: %v", err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("za"), other.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete a foreign assignment: %v", err)
	}
	list, err := f.svc.ListAssignments(ctx, f.as("za"), AssignmentFilter{UserID: f.ids["zm"]})
	if err != nil || len(list) != 1 || list[0].ID != f.modAs.ID {
		t.Fatalf("list = %+v, %v", list, err)
	}
	mine, err := f.svc.ListAssignments(ctx, f.as("zm"), AssignmentFilter{})
	if err != nil || len(mine) != 2 {
		t.Fatalf("own list = %+v, %v", mine, err)
	}
	all, err := f.svc.ListAssignments(ctx, f.as("admin"), AssignmentFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("RCON admin list = %+v, %v", all, err)
	}
	if _, err := f.svc.Assignment(ctx, f.as("u1"), f.modAs.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("member reads an assignment: %v", err)
	}
}

// TestLeaveAndDelete (UI-027, D-140, ROLE-017): leave takes only the own
// assignment, tells the admins of the area and starts the countdown with
// the zone; delete by the admin does the same without a message.
func TestLeaveAndDelete(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	sup, err := f.svc.CreateAssignment(ctx, f.as("zm"), AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.LeaveAssignment(ctx, f.as("u1"), f.modAs.ID, f.notices); !errors.Is(err, ErrNotFound) {
		t.Fatalf("leave a foreign assignment: %v", err)
	}
	if err := f.svc.LeaveAssignment(ctx, f.as("u1"), sup.ID, f.notices); err != nil {
		t.Fatal(err)
	}
	if len(f.notices.sent) != 1 || !slices.Contains(f.notices.sent[0].to, f.ids["za"]) || !slices.Contains(f.notices.sent[0].to, f.ids["zm"]) ||
		!strings.Contains(f.notices.sent[0].text, "left the zone Z") {
		t.Fatalf("notices = %+v", f.notices.sent)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NOT NULL AND last_zone_id = 'zz'`, f.ids["u1"]) != 1 {
		t.Fatal("no countdown after the last assignment")
	}
	if err := f.svc.LeaveAssignment(ctx, f.as("u1"), sup.ID, f.notices); !errors.Is(err, ErrNotFound) {
		t.Fatalf("second leave: %v", err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("zm"), f.modAs.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("moderator removes himself by delete: %v", err)
	}
	if err := f.svc.DeleteAssignment(ctx, f.as("za"), f.modAs.ID); err != nil {
		t.Fatal(err)
	}
	if len(f.revoked) != 0 {
		t.Fatalf("sessions ended: %v (D-129)", f.revoked)
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE action IN ('assignment.leave', 'assignment.delete') AND result = 'ok'`) != 2 {
		t.Fatal("audit entries missing")
	}
}

// TestParallelCreate: the same user into the same zone from two sessions
// at once gives one assignment and one 409.
func TestParallelCreate(t *testing.T) {
	f := newZoneFixture(t)
	ctx := context.Background()
	in := AssignmentInput{UserID: f.ids["u1"], ZoneID: "zz", Role: perm.Supporter, CommandListID: "lp"}
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = f.svc.CreateAssignment(ctx, f.as("za"), in) })
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, ErrConflict):
			t.Fatal(err)
		}
	}
	if ok != 1 {
		t.Fatalf("%d assignments created, want 1", ok)
	}
}

// TestAssignmentsNeedTheModel: without the flag the operations are not
// there.
func TestAssignmentsNeedTheModel(t *testing.T) {
	f := newFixture(t)
	if _, err := f.svc.ListAssignments(context.Background(), f.as("admin"), AssignmentFilter{}); !errors.Is(err, ErrNotBuilt) {
		t.Fatalf("without the flag: %v", err)
	}
}
