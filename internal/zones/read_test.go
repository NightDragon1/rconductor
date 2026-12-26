// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

// fixture is a small structure of the model 1.4:
//
//	s1, s2: admins a, b (area "a,b"), zone z1 = {s1}, Unassigned u1 = {s2}
//	s3: admin a (area "a"), zone z2 = {s3}
//	s4: no admin (area ""), no zone yet; s5 deleted, admin c
//	moderator m in z1 (may manage supporters), moderator n in z1 (may not)
type fixture struct {
	t   *testing.T
	st  *store.Store
	svc *Service
	id  map[string]string
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	st := storetest.New(t)
	if err := perm.EnsureDefaults(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	log := logging.New(io.Discard, "panel", config.Log{}).Module("zones")
	f := &fixture{t: t, st: st, svc: New(st, perm.NewChecker(st, log), log), id: map[string]string{}}
	f.id["root"] = storetest.CreateUser(t, st, storetest.User{Pseudonym: "root", Role: "rcon_admin"})
	for _, p := range []string{"a", "b", "c", "m", "n"} {
		f.id[p] = storetest.CreateUser(t, st, storetest.User{Pseudonym: p})
	}
	ab := AreaKey([]string{f.id["a"], f.id["b"]})
	f.id["ab"] = ab
	f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('z1', ?, 'Survival', 0, 't'), ('u1', ?, 'Unassigned', 1, 't'), ('z2', ?, 'PvP', 0, 't')`,
		ab, ab, f.id["a"])
	// s4 has no admin: the Unassigned zone of the servers without admin;
	// s5 (deleted) went there with its delete.
	f.exec(`INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES ('u0', '', 'Unassigned', 1, 't')`)
	for _, s := range [][2]any{{"s1", "z1"}, {"s2", "u1"}, {"s3", "z2"}, {"s4", "u0"}, {"s5", "u0"}} {
		f.exec(`INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES (?, ?, ?, 't', 't')`, s[0], s[0], s[1])
	}
	f.exec(`UPDATE servers SET deleted_at = 't' WHERE id = 's5'`)
	for _, sa := range [][2]string{{"s1", "a"}, {"s1", "b"}, {"s2", "a"}, {"s2", "b"}, {"s3", "a"}, {"s5", "c"}} {
		f.exec(`INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES (?, ?, ?, 't')`, sa[0], f.id[sa[1]], f.id["root"])
	}
	f.exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES ('l1', 'l1', ?, ?, 't', 't')`, f.id["a"], ab)
	f.exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, may_manage_supporters, assigned_by, created_at)
		VALUES ('as1', ?, 'z1', 'moderator', 'l1', 1, ?, 't'), ('as2', ?, 'z1', 'moderator', 'l1', 0, ?, 't')`,
		f.id["m"], f.id["a"], f.id["n"], f.id["a"])
	return f
}

func (f *fixture) exec(q string, args ...any) {
	f.t.Helper()
	if _, err := f.st.DB.ExecContext(context.Background(), q, args...); err != nil {
		f.t.Fatalf("%s: %v", q, err)
	}
}

func (f *fixture) supporters(on bool) {
	f.t.Helper()
	v := "false"
	if on {
		v = "true"
	}
	f.exec(`UPDATE settings SET value = ? WHERE key = ?`, v, perm.SettingSupportersEnabled)
}

func TestAreaOf(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for srv, want := range map[string]string{"s1": f.id["ab"], "s3": f.id["a"], "s4": ""} {
		got, err := f.svc.AreaOf(ctx, srv)
		if err != nil || got != want {
			t.Errorf("AreaOf(%s) = %q, %v; want %q", srv, got, err, want)
		}
	}
	for _, srv := range []string{"s5", "nope"} {
		if _, err := f.svc.AreaOf(ctx, srv); !errors.Is(err, ErrNotFound) {
			t.Errorf("AreaOf(%s) = %v, want ErrNotFound", srv, err)
		}
	}
}

func TestZonesOfAreaAndByID(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	zs, err := f.svc.ZonesOfArea(ctx, f.id["ab"])
	if err != nil {
		t.Fatal(err)
	}
	if len(zs) != 2 || zs[0].ID != "u1" || !zs[0].IsUnassigned || zs[1].ID != "z1" || !slices.Equal(zs[1].ServerIDs, []string{"s1"}) {
		t.Fatalf("ZonesOfArea = %+v", zs)
	}
	z, err := f.svc.ZoneByID(ctx, "z2")
	if err != nil || z.Name != "PvP" || !slices.Equal(z.ServerIDs, []string{"s3"}) || z.Version != 1 {
		t.Fatalf("ZoneByID = %+v, %v", z, err)
	}
	f.exec(`UPDATE zones SET deleted_at = 't' WHERE id = 'z2'`)
	if _, err := f.svc.ZoneByID(ctx, "z2"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("deleted zone: %v", err)
	}
}

func TestActorAreas(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, c := range []struct {
		a    Actor
		want []string
	}{
		{Actor{UserID: f.id["root"], RCONAdmin: true}, []string{"", f.id["a"], f.id["ab"]}},
		{Actor{UserID: f.id["a"]}, []string{f.id["a"], f.id["ab"]}},
		{Actor{UserID: f.id["b"]}, []string{f.id["ab"]}},
		{Actor{UserID: f.id["c"]}, nil}, // only on a deleted server
		{Actor{UserID: f.id["m"]}, nil}, // a moderator is no admin of an area
	} {
		want := slices.Clone(c.want)
		slices.Sort(want)
		got, err := f.svc.ActorAreas(ctx, c.a)
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ActorAreas(%+v) = %q, %v; want %q", c.a, got, err, want)
		}
	}
}

func TestCanManage(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.supporters(true)
	for _, c := range []struct {
		who, zone         string
		rcon              bool
		manage, supporter bool
	}{
		{"root", "z1", true, true, true},
		{"a", "z1", false, true, true},
		{"b", "z1", false, true, true},
		{"b", "z2", false, false, false}, // B is no admin of the area "a"
		{"m", "z1", false, false, true},  // moderator with the supporter right (D-130)
		{"n", "z1", false, false, false}, // moderator without it
		{"m", "z2", false, false, false}, // no assignment there
		{"c", "z1", false, false, false},
	} {
		a := Actor{UserID: f.id[c.who], RCONAdmin: c.rcon}
		if got, err := f.svc.CanManageZone(ctx, a, c.zone); err != nil || got != c.manage {
			t.Errorf("CanManageZone(%s, %s) = %v, %v; want %v", c.who, c.zone, got, err, c.manage)
		}
		if got, err := f.svc.CanManageSupporters(ctx, a, c.zone); err != nil || got != c.supporter {
			t.Errorf("CanManageSupporters(%s, %s) = %v, %v; want %v", c.who, c.zone, got, err, c.supporter)
		}
	}
	// Without the global release the moderator manages no supporters.
	f.supporters(false)
	if ok, _ := f.svc.CanManageSupporters(ctx, Actor{UserID: f.id["m"]}, "z1"); ok {
		t.Error("moderator manages supporters while supporters are off")
	}
	if ok, _ := f.svc.CanManageSupporters(ctx, Actor{UserID: f.id["a"]}, "z1"); !ok {
		t.Error("the admin of the area lost the supporter management with the switch")
	}
	// A pending assignment gives no right (R2).
	f.supporters(true)
	f.exec(`UPDATE assignments SET status = 'pending_approval' WHERE id = 'as1'`)
	if ok, _ := f.svc.CanManageSupporters(ctx, Actor{UserID: f.id["m"]}, "z1"); ok {
		t.Error("pending assignment manages supporters")
	}
	for _, fn := range []func(context.Context, Actor, string) (bool, error){f.svc.CanManageZone, f.svc.CanManageSupporters} {
		if _, err := fn(ctx, Actor{UserID: f.id["a"]}, "nope"); !errors.Is(err, ErrNotFound) {
			t.Errorf("unknown zone: %v", err)
		}
	}
}
