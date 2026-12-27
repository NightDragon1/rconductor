// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// modelV2 sets a test clock for the countdown and the deadlines of the
// rights model 1.4.
func (f *fixture) modelV2(now time.Time) {
	f.t.Helper()
	f.svc.SetClock(func() time.Time { return now })
}

// TestMemberInviteModelV2 (D-144, D-147, ROLE-017): only the RCON admin
// invites an account without a role; it is stored and shown as member and
// starts its countdown at the clock.
func TestMemberInviteModelV2(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()
	t0 := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	f.modelV2(t0)
	if _, _, err := iv.CreateInZones(ctx, f.as("sa"), ZoneInviteInput{Role: RoleMember}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member invitation by a server admin: %v, want forbidden", err)
	}
	_, token, err := iv.CreateInZones(ctx, f.as("admin"), ZoneInviteInput{Role: RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	u, err := iv.Redeem(ctx, token, "Lonely", goodPassword, "req", nil)
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != RoleMember {
		t.Fatalf("role = %s, want member", u.Role)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND role = 'member'`, u.ID) != 1 {
		t.Fatal("not stored as member")
	}
	if u.DeletionAt == nil || !u.DeletionAt.Equal(t0.Add(DefaultUnassignedRetention)) {
		t.Fatalf("deletion_at = %v, want %v", u.DeletionAt, t0.Add(DefaultUnassignedRetention))
	}
	admin, err := f.svc.load(ctx, f.ids["admin"])
	if err != nil || admin.Role != perm.RCONAdmin || admin.DeletionAt != nil {
		t.Fatalf("RCON admin = %+v, %v", admin, err)
	}
}

// TestModelV2Settings (ROLE-017, AUTH-012): the new settings keep their
// minimum; switching supporters off ends no session (D-129).
func TestModelV2Settings(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	patch := func(key, value string) error {
		t.Helper()
		v, err := f.svc.SettingsVersion(ctx)
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.svc.UpdateSettings(ctx, f.as("admin"), map[string]json.RawMessage{key: json.RawMessage(value)}, &v)
		return err
	}
	f.modelV2(time.Now())
	for _, c := range []struct {
		key, value string
		ok         bool
	}{
		{SettingUnassignedRetention, `"168h"`, false},
		{SettingUnassignedRetention, `"192h"`, true},
		{SettingUnassignedRetention, `8`, false},
		{SettingEmailConfirmLifetime, `"9m"`, false},
		{SettingEmailConfirmLifetime, `"10m"`, true},
	} {
		if err := patch(c.key, c.value); (err == nil) != c.ok {
			t.Errorf("%s = %s: %v", c.key, c.value, err)
		}
	}
	if got := f.svc.UnassignedRetention(ctx); got != 192*time.Hour {
		t.Fatalf("retention = %v", got)
	}
	if err := patch(perm.SettingSupportersEnabled, `true`); err != nil {
		t.Fatal(err)
	}
	if err := patch(perm.SettingSupportersEnabled, `false`); err != nil {
		t.Fatal(err)
	}
	if len(f.revoked) != 0 {
		t.Fatalf("sessions ended: %v", f.revoked)
	}
}

// TestUpdateVersionAndAccountFields (ROLE-019, D-141): a stale version
// changes nothing (409), two writes with the same version let one pass;
// first name and address are for the RCON admin only, checked and kept
// out of the audit; they end no session.
func TestUpdateVersionAndAccountFields(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	id := f.ids["m"]
	name, addr := "Real Name", "m@example.org"
	v := f.version("users", id)
	if _, err := f.svc.Update(ctx, f.as("sa"), id, Update{FirstName: &name, Version: v}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("server admin sets the first name: %v", err)
	}
	u, err := f.svc.Update(ctx, f.as("admin"), id, Update{FirstName: &name, Email: &addr, Version: v})
	if err != nil || u.FirstName != name || !u.EmailSet || u.Version == *v {
		t.Fatalf("update = %+v, %v", u, err)
	}
	if len(f.revoked) != 0 {
		t.Fatalf("sessions ended for account fields: %v", f.revoked)
	}
	other := "x"
	if _, err := f.svc.Update(ctx, f.as("admin"), id, Update{FirstName: &other, Version: v}); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale version: %v, want conflict", err)
	}
	var inv *InvalidError
	for _, bad := range []string{"Name <x@example.org>", "a@b\n", "not an address"} {
		if _, err := f.svc.Update(ctx, f.as("admin"), id, Update{Email: &bad, Version: f.version("users", id)}); !errors.As(err, &inv) {
			t.Errorf("email %q: %v, want invalid", bad, err)
		}
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE payload LIKE '%example.org%'`) != 0 {
		t.Fatal("the address is in the audit")
	}

	cur := f.version("users", id)
	results := make(chan error, 2)
	for _, n := range []string{"one", "two"} {
		go func() {
			_, err := f.svc.Update(ctx, f.as("admin"), id, Update{FirstName: &n, Version: cur})
			results <- err
		}()
	}
	ok, conflict := 0, 0
	for range 2 {
		switch err := <-results; {
		case err == nil:
			ok++
		case errors.Is(err, ErrConflict):
			conflict++
		default:
			t.Fatal(err)
		}
	}
	if ok != 1 || conflict != 1 {
		t.Fatalf("parallel writes: %d ok, %d conflicts", ok, conflict)
	}
}
