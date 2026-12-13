// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store/storetest"
)

func (f *fixture) actor(name string) Actor {
	return Actor{UserID: f.id[name], RCONAdmin: name == "root", Role: "member"}
}

func v(n int64) *int64 { return &n }

func str(s string) *string { return &s }

func TestListAndGetFollowTheAreas(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	ids := func(zs []Zone) []string {
		var out []string
		for _, z := range zs {
			out = append(out, z.ID)
		}
		slices.Sort(out)
		return out
	}
	for who, want := range map[string][]string{
		// root also sees u0, the zone of s4, which has no admin.
		"root": {"u0", "u1", "z1", "z2"}, "a": {"u1", "z1", "z2"}, "b": {"u1", "z1"},
		"m": {"z1"}, // a moderator sees the zones of his assignments
		"c": nil,
	} {
		zs, err := f.svc.List(ctx, f.actor(who), nil)
		if err != nil || !slices.Equal(ids(zs), want) {
			t.Errorf("List(%s) = %v, %v; want %v", who, ids(zs), err, want)
		}
	}
	zs, _ := f.svc.List(ctx, f.actor("a"), str(f.id["a"]))
	if !slices.Equal(ids(zs), []string{"z2"}) {
		t.Errorf("List of one area = %v", ids(zs))
	}
	if _, err := f.svc.Get(ctx, f.actor("b"), "z2"); !errors.Is(err, ErrNotFound) {
		t.Errorf("b reads a zone of a foreign area: %v", err)
	}
	areas, err := f.svc.Areas(ctx, f.actor("b"))
	if err != nil || len(areas) != 1 || areas[0].Key != f.id["ab"] || len(areas[0].Admins) != 2 ||
		!slices.Equal(areas[0].ServerIDs, []string{"s1", "s2"}) {
		t.Errorf("Areas(b) = %+v, %v", areas, err)
	}
	if areas, _ := f.svc.Areas(ctx, f.actor("root")); len(areas) != 3 {
		t.Errorf("RCON admin sees %d areas, want 3", len(areas))
	}
}

func TestCreateUpdateDelete(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a, b := f.actor("a"), f.actor("b")

	z, err := f.svc.Create(ctx, a, f.id["ab"], "  Creative ")
	if err != nil || z.Name != "Creative" || z.AreaKey != f.id["ab"] || len(z.ServerIDs) != 0 {
		t.Fatalf("Create = %+v, %v", z, err)
	}
	if _, err := f.svc.Create(ctx, b, f.id["ab"], "creative"); !errors.Is(err, ErrConflict) {
		t.Errorf("same name in any case: %v", err)
	}
	if _, err := f.svc.Create(ctx, b, f.id["a"], "Other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("zone in a foreign area: %v", err)
	}
	if _, err := f.svc.Create(ctx, f.actor("m"), f.id["ab"], "Other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("moderator adds a zone: %v", err)
	}
	if _, err := f.svc.Create(ctx, f.actor("root"), "nobody,else", "Other"); !errors.Is(err, ErrNotFound) {
		t.Errorf("zone in an area without servers: %v", err)
	}
	for _, n := range []string{"", "   ", strings.Repeat("x", 65), "a\x00b"} {
		var inv *InvalidError
		if _, err := f.svc.Create(ctx, a, f.id["ab"], n); !errors.As(err, &inv) {
			t.Errorf("name %q: %v", n, err)
		}
	}

	// B changes, A sees it at once (ROLE-013); an old version is 409.
	z2, err := f.svc.Update(ctx, b, z.ID, str("Build"), str(" [B] "), v(z.Version))
	if err != nil || z2.Name != "Build" || z2.SayPrefix != "[B]" || z2.Version != z.Version+1 {
		t.Fatalf("Update = %+v, %v", z2, err)
	}
	if got, _ := f.svc.Get(ctx, a, z.ID); got.Name != "Build" {
		t.Errorf("A sees %q", got.Name)
	}
	if _, err := f.svc.Update(ctx, a, z.ID, str("Lost"), nil, v(z.Version)); !errors.Is(err, ErrConflict) {
		t.Errorf("stale version: %v", err)
	}
	if got, _ := f.svc.Get(ctx, a, z.ID); got.Name != "Build" {
		t.Errorf("stale update overwrote: %q", got.Name)
	}
	if _, err := f.svc.Update(ctx, a, z.ID, str("x"), nil, nil); !errors.Is(err, ErrPrecondition) {
		t.Errorf("without If-Match: %v", err)
	}
	if _, err := f.svc.Update(ctx, a, z.ID, str("Survival"), nil, v(z2.Version)); !errors.Is(err, ErrConflict) {
		t.Errorf("rename onto a taken name: %v", err)
	}
	var inv *InvalidError
	if _, err := f.svc.Update(ctx, a, z.ID, nil, str("§c"), v(z2.Version)); !errors.As(err, &inv) {
		t.Errorf("prefix with §: %v", err)
	}
	if _, err := f.svc.Update(ctx, a, "u1", str("Mine"), nil, v(1)); !errors.As(err, &inv) {
		t.Errorf("rename of Unassigned: %v", err)
	}
	if _, err := f.svc.Update(ctx, f.actor("m"), "z1", str("Mine"), nil, v(1)); !errors.Is(err, ErrForbidden) {
		t.Errorf("moderator renames his zone: %v", err)
	}
	if _, err := f.svc.Update(ctx, b, "z2", str("Mine"), nil, v(1)); !errors.Is(err, ErrNotFound) {
		t.Errorf("foreign zone: %v", err)
	}

	// Only an empty zone goes; Unassigned stays.
	for _, id := range []string{"z1", "u1"} {
		if err := f.svc.Delete(ctx, a, id); !errors.Is(err, ErrConflict) {
			t.Errorf("Delete(%s) = %v, want conflict", id, err)
		}
	}
	if err := f.svc.Delete(ctx, b, z.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, a, z.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("deleted zone: %v", err)
	}
	if _, err := f.svc.Create(ctx, a, f.id["ab"], "Build"); err != nil {
		t.Errorf("name of a deleted zone: %v", err)
	}
	var n int
	if err := f.st.DB.QueryRow(`SELECT count(*) FROM audit_log WHERE action LIKE 'zone.%' AND result = 'ok'`).Scan(&n); err != nil || n != 4 {
		t.Errorf("audit entries = %d, %v; want 4", n, err)
	}
}

// Parallel updates with the same version: exactly one wins (ROLE-019).
func TestUpdateConcurrent(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	var wg sync.WaitGroup
	errs := make(chan error, 8)
	for i := range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := f.svc.Update(ctx, f.actor("a"), "z1", str("Name "+string(rune('A'+i))), nil, v(1))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	ok := 0
	for err := range errs {
		switch {
		case err == nil:
			ok++
		case !errors.Is(err, ErrConflict) && !strings.Contains(err.Error(), "busy") && !strings.Contains(err.Error(), "locked"):
			t.Errorf("parallel update: %v", err)
		}
	}
	if ok != 1 {
		t.Errorf("%d updates won, want 1", ok)
	}
}

func TestMove(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	a := f.actor("a")
	effects, err := f.svc.Move(ctx, a, "u1", []string{"s1"}, true)
	if err != nil || len(effects) != 1 || effects[0].Kind != "access_lost" || !slices.Equal(effects[0].ServerIDs, []string{"s1"}) {
		t.Fatalf("dry run = %+v, %v", effects, err)
	}
	if z, _ := f.svc.ZoneByID(ctx, "z1"); !slices.Equal(z.ServerIDs, []string{"s1"}) {
		t.Fatal("dry run moved the server")
	}
	if _, err := f.svc.Move(ctx, a, "z1", []string{"s2", "s2"}, false); err != nil {
		t.Fatal(err)
	}
	if z, _ := f.svc.ZoneByID(ctx, "z1"); !slices.Equal(z.ServerIDs, []string{"s1", "s2"}) {
		t.Errorf("z1 after the move = %v", z.ServerIDs)
	}
	var inv *InvalidError
	if _, err := f.svc.Move(ctx, a, "z1", []string{"s3"}, false); !errors.As(err, &inv) {
		t.Errorf("server of another area: %v", err)
	}
	// B moves into a zone of a foreign area, or a server outside: 404.
	if _, err := f.svc.Move(ctx, f.actor("b"), "z2", []string{"s1"}, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("into a foreign zone: %v", err)
	}
	if _, err := f.svc.Move(ctx, f.actor("b"), "z1", []string{"s3"}, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("a foreign server: %v", err)
	}
	if _, err := f.svc.Move(ctx, f.actor("b"), "z1", []string{"s5"}, false); !errors.Is(err, ErrNotFound) {
		t.Errorf("a deleted server: %v", err)
	}
	if _, err := f.svc.Move(ctx, f.actor("m"), "z1", []string{"s2"}, false); !errors.Is(err, ErrForbidden) {
		t.Errorf("moderator moves: %v", err)
	}
	if z, _ := f.svc.ZoneByID(ctx, "z2"); !slices.Equal(z.ServerIDs, []string{"s3"}) {
		t.Error("a refused move changed a zone")
	}
}

// TestNewServerZone: a new server goes to the Unassigned zone of the
// servers without admin (G2, M-1), the existing one or a new one.
func TestNewServerZone(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	q := f.st.Queries
	if z, err := NewServerZone(ctx, q, f.id["root"]); err != nil || z != "u0" {
		t.Errorf("zone of a new server = %q, %v, want u0", z, err)
	}
	st := storetest.New(t)
	q = st.Queries
	z, err := NewServerZone(ctx, q, "")
	if err != nil {
		t.Fatal(err)
	}
	if u, err := q.GetUnassignedZone(ctx, ""); err != nil || u != z {
		t.Errorf("new zone %q is not the Unassigned zone %q of the servers without admin: %v", z, u, err)
	}
	if again, err := NewServerZone(ctx, q, ""); err != nil || again != z {
		t.Errorf("second server got zone %q, %v, want %q", again, err, z)
	}
}
