// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"sync"
	"testing"
)

func (f *fixture) set(server string, admins ...string) AdminSet {
	ids := []string{}
	for _, a := range admins {
		ids = append(ids, f.id[a])
	}
	return AdminSet{ServerID: server, AdminIDs: ids}
}

// apply previews and applies with the given choices (zone → choice).
func (f *fixture) apply(choices map[string]string, sets ...AdminSet) Preview {
	f.t.Helper()
	ctx := context.Background()
	root := f.actor("root")
	p, err := f.svc.PreviewAdmins(ctx, root, sets, nil)
	if err != nil {
		f.t.Fatalf("preview: %v", err)
	}
	var dec []Decision
	for zone, c := range choices {
		dec = append(dec, Decision{ZoneID: zone, Choice: c})
	}
	if _, _, err := f.svc.ApplyAdmins(ctx, root, sets, dec, v(p.BaseVersion)); err != nil {
		f.t.Fatalf("apply: %v", err)
	}
	return p
}

func (f *fixture) zoneOf(server string) Zone {
	f.t.Helper()
	r, err := f.st.Queries.GetLiveServerZone(context.Background(), server)
	if err != nil {
		f.t.Fatalf("zone of %s: %v", server, err)
	}
	z, err := f.svc.ZoneByID(context.Background(), r.ZoneID)
	if err != nil {
		f.t.Fatal(err)
	}
	return z
}

func (f *fixture) assignmentExists(id string) bool {
	var n int
	_ = f.st.DB.QueryRow(`SELECT count(*) FROM assignments WHERE id = ?`, id).Scan(&n)
	return n == 1
}

func kinds(p Preview) []string {
	var out []string
	for _, e := range p.Effects {
		out = append(out, e.Kind)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// M-1: a server without zone and admin gets its first admin.
func TestAdminsM1FirstAdmin(t *testing.T) {
	f := newFixture(t)
	p := f.apply(nil, f.set("s4", "c"))
	if len(p.Decisions) != 0 {
		t.Errorf("decisions %+v", p.Decisions)
	}
	z := f.zoneOf("s4")
	if !z.IsUnassigned || z.AreaKey != f.id["c"] {
		t.Errorf("s4 in %+v, want the Unassigned zone of c", z)
	}
	if !slices.Contains(kinds(p), "access_gained") {
		t.Errorf("effects %v", kinds(p))
	}
}

// M-2 and M-5: a zone whose servers all change alike moves as a whole and
// is never merged with a zone of the same name.
func TestAdminsM2WholeZone(t *testing.T) {
	f := newFixture(t)
	f.exec(`UPDATE zones SET name = 'Survival' WHERE id = 'z2'`)
	f.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('as3', ?, 'z2', 'moderator', 'l1', ?, 't')`,
		f.id["n"], f.id["a"])
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('l2', 'l2', ?, ?, 't', 't')`, f.id["a"], f.id["a"])
	f.exec(`UPDATE assignments SET command_list_id = 'l2' WHERE id = 'as3'`)
	p := f.apply(nil, f.set("s3", "a", "b"))
	if len(p.Decisions) != 0 || !slices.Contains(kinds(p), "zone_moves") {
		t.Fatalf("preview %+v", p)
	}
	z := f.zoneOf("s3")
	if z.ID != "z2" || z.AreaKey != f.id["ab"] || z.Name != "Survival (2)" {
		t.Errorf("zone after the move %+v", z)
	}
	if !f.assignmentExists("as3") {
		t.Error("the assignment did not move with the zone")
	}
	var area string
	_ = f.st.DB.QueryRow(`SELECT area_key FROM command_lists WHERE id = 'l2'`).Scan(&area)
	if area != f.id["ab"] {
		t.Errorf("list l2 in area %q, want the new one (M-9)", area)
	}
}

// M-12: a moderator becomes admin of all servers of his zone.
func TestAdminsM12Promotion(t *testing.T) {
	f := newFixture(t)
	p := f.apply(nil, f.set("s1", "a", "b", "m"))
	if !slices.Contains(kinds(p), "promotion") || len(p.Decisions) != 0 {
		t.Fatalf("preview %+v", p)
	}
	if f.assignmentExists("as1") || !f.assignmentExists("as2") {
		t.Error("promotion: the moderator assignment must go, the other stay")
	}
	if z := f.zoneOf("s1"); z.ID != "z1" || z.AreaKey != AreaKey([]string{f.id["a"], f.id["b"], f.id["m"]}) {
		t.Errorf("zone %+v", z)
	}
	var n int
	_ = f.st.DB.QueryRow(`SELECT count(*) FROM audit_log WHERE action = 'server_admins.apply' AND payload LIKE '%as1%'`).Scan(&n)
	if n != 1 {
		t.Error("no audit entry names the removed assignment")
	}
}

// M-3: a part of a zone changes: copy, unassigned or assign_all.
func TestAdminsM3Partial(t *testing.T) {
	for _, c := range []string{ChoiceCopy, ChoiceUnassigned, ChoiceAssignAll} {
		t.Run(c, func(t *testing.T) {
			f := newFixture(t)
			f.exec(`UPDATE servers SET zone_id = 'z1' WHERE id = 's2'`)
			ctx := context.Background()
			change := f.set("s1", "a")
			p, err := f.svc.PreviewAdmins(ctx, f.actor("root"), []AdminSet{change}, nil)
			if err != nil || len(p.Decisions) != 1 || p.Decisions[0].ZoneID != "z1" || p.Decisions[0].Kind != KindPartial || p.Decisions[0].Default != ChoiceCopy {
				t.Fatalf("preview %+v %v", p, err)
			}
			// Without the decision nothing is written.
			if _, _, err := f.svc.ApplyAdmins(ctx, f.actor("root"), []AdminSet{change}, nil, v(p.BaseVersion)); !errors.Is(err, ErrDecisionRequired) {
				t.Fatalf("apply without decision: %v", err)
			}
			if z := f.zoneOf("s1"); z.ID != "z1" {
				t.Fatal("refused apply changed the zone")
			}
			f.apply(map[string]string{"z1": c}, change)
			s1, s2 := f.zoneOf("s1"), f.zoneOf("s2")
			switch c {
			case ChoiceCopy:
				if s2.ID != "z1" || s1.ID == "z1" || s1.AreaKey != f.id["a"] || s1.Name != "Survival" || s1.IsUnassigned {
					t.Errorf("copy: s1 %+v s2 %+v", s1, s2)
				}
				var n int
				_ = f.st.DB.QueryRow(`SELECT count(*) FROM assignments WHERE zone_id = ?`, s1.ID).Scan(&n)
				if n != 2 {
					t.Errorf("copied assignments = %d, want 2", n)
				}
				// The list is used in two areas now: the copy gets its own (M-9).
				var lists int
				_ = f.st.DB.QueryRow(`SELECT count(DISTINCT command_list_id) FROM assignments`).Scan(&lists)
				if lists != 2 {
					t.Errorf("lists in use = %d, want 2", lists)
				}
			case ChoiceUnassigned:
				if s2.ID != "z1" || !s1.IsUnassigned || s1.AreaKey != f.id["a"] {
					t.Errorf("unassigned: s1 %+v", s1)
				}
			case ChoiceAssignAll:
				if s1.ID != "z1" || s2.ID != "z1" || s1.AreaKey != f.id["a"] {
					t.Errorf("assign_all: s1 %+v s2 %+v", s1, s2)
				}
				_, sets, _ := f.svc.Admins(ctx, f.actor("root"))
				for _, s := range sets {
					if s.ServerID == "s2" && !slices.Equal(s.AdminIDs, []string{f.id["a"]}) {
						t.Errorf("s2 admins %v", s.AdminIDs)
					}
				}
			}
		})
	}
}

// M-6: the last admin goes: keep or dissolve.
func TestAdminsM6LastAdmin(t *testing.T) {
	for _, c := range []string{ChoiceKeep, ChoiceDissolve} {
		t.Run(c, func(t *testing.T) {
			f := newFixture(t)
			f.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, assigned_by, created_at) VALUES ('as3', ?, 'z2', 'moderator', 'l1', ?, 't')`,
				f.id["n"], f.id["a"])
			p, err := f.svc.PreviewAdmins(context.Background(), f.actor("root"), []AdminSet{f.set("s3")}, nil)
			if err != nil || len(p.Decisions) != 1 || p.Decisions[0].Kind != KindLastAdmin || p.Decisions[0].Default != ChoiceKeep {
				t.Fatalf("preview %+v %v", p, err)
			}
			f.apply(map[string]string{"z2": c}, f.set("s3"))
			z := f.zoneOf("s3")
			if c == ChoiceKeep && (z.ID != "z2" || z.AreaKey != "" || !f.assignmentExists("as3")) {
				t.Errorf("keep: %+v", z)
			}
			if c == ChoiceDissolve {
				if !z.IsUnassigned || z.AreaKey != "" || f.assignmentExists("as3") {
					t.Errorf("dissolve: %+v", z)
				}
				if _, err := f.svc.ZoneByID(context.Background(), "z2"); !errors.Is(err, ErrNotFound) {
					t.Error("dissolved zone still there")
				}
			}
		})
	}
}

func TestAdminsRefusals(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	root := f.actor("root")
	for _, who := range []string{"a", "m"} {
		if _, err := f.svc.PreviewAdmins(ctx, f.actor(who), []AdminSet{f.set("s3", "a")}, nil); !errors.Is(err, ErrForbidden) {
			t.Errorf("preview as %s: %v", who, err)
		}
		if _, _, err := f.svc.ApplyAdmins(ctx, f.actor(who), []AdminSet{f.set("s3", "a")}, nil, v(1)); !errors.Is(err, ErrForbidden) {
			t.Errorf("apply as %s: %v", who, err)
		}
		if _, _, err := f.svc.Admins(ctx, f.actor(who)); !errors.Is(err, ErrForbidden) {
			t.Errorf("read as %s: %v", who, err)
		}
	}
	var inv *InvalidError
	if _, err := f.svc.PreviewAdmins(ctx, root, []AdminSet{f.set("s3", "root")}, nil); !errors.As(err, &inv) {
		t.Errorf("RCON admin as server admin: %v", err)
	}
	if _, err := f.svc.PreviewAdmins(ctx, root, []AdminSet{{ServerID: "s3", AdminIDs: []string{"nobody"}}}, nil); !errors.As(err, &inv) {
		t.Errorf("unknown admin: %v", err)
	}
	if _, err := f.svc.PreviewAdmins(ctx, root, []AdminSet{f.set("s3", "a"), f.set("s3", "b")}, nil); !errors.As(err, &inv) {
		t.Errorf("server twice: %v", err)
	}
	for _, s := range []string{"s5", "nope"} {
		if _, err := f.svc.PreviewAdmins(ctx, root, []AdminSet{f.set(s, "a")}, nil); !errors.Is(err, ErrNotFound) {
			t.Errorf("server %s: %v", s, err)
		}
	}
	v0, _, _ := f.svc.Admins(ctx, root)
	if _, _, err := f.svc.ApplyAdmins(ctx, root, []AdminSet{f.set("s3", "a", "b")}, nil, nil); !errors.Is(err, ErrPrecondition) {
		t.Errorf("without If-Match: %v", err)
	}
	if _, _, err := f.svc.ApplyAdmins(ctx, root, []AdminSet{f.set("s3", "a", "b")}, nil, v(v0-1)); !errors.Is(err, ErrConflict) {
		t.Errorf("stale version: %v", err)
	}
	if v1, _, _ := f.svc.Admins(ctx, root); v1 != v0 || f.zoneOf("s3").AreaKey != f.id["a"] {
		t.Error("a refused apply wrote")
	}
}

// Two applies on the same version: one wins, the other gets a conflict.
func TestAdminsConcurrent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	v0, _, _ := f.svc.Admins(ctx, f.actor("root"))
	var wg sync.WaitGroup
	errs := make(chan error, 4)
	for _, who := range []string{"b", "c", "m", "n"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, err := f.svc.ApplyAdmins(ctx, f.actor("root"), []AdminSet{f.set("s3", "a", who)}, nil, v(v0))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	won := 0
	for err := range errs {
		if err == nil {
			won++
		}
	}
	if won != 1 {
		t.Errorf("%d applies won, want 1", won)
	}
}

// Leave of a server admin: the co-admin inherits (M-2); the last admin
// leaves the zone without admin (M-6 a).
func TestLeaveServerAdmin(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	leave := func(who string, servers ...string) error {
		tx, err := f.st.DB.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback() }()
		if err := f.svc.LeaveServerAdmin(ctx, tx, f.actor(who), servers); err != nil {
			return err
		}
		return tx.Commit()
	}
	if err := leave("b", "s1", "s2"); err != nil {
		t.Fatal(err)
	}
	if z := f.zoneOf("s1"); z.ID != "z1" || z.AreaKey != f.id["a"] {
		t.Errorf("after b leaves: %+v", z)
	}
	if err := leave("b", "s1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("leave twice: %v", err)
	}
	if err := leave("a", "s3"); err != nil {
		t.Fatal(err)
	}
	if z := f.zoneOf("s3"); z.ID != "z2" || z.AreaKey != "" {
		t.Errorf("after the last admin leaves: %+v", z)
	}
	var n sql.NullInt64
	_ = f.st.DB.QueryRow(`SELECT count(*) FROM server_admins WHERE user_id = ?`, f.id["b"]).Scan(&n)
	if n.Int64 != 0 {
		t.Error("b is still admin")
	}
}
