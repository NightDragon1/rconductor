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

// modelV2 switches the fixture to the rights model 1.4 with a test clock.
func (f *fixture) modelV2(now time.Time) {
	f.t.Helper()
	f.checker.UseModelV2()
	f.svc.SetClock(func() time.Time { return now })
	if err := EnsureModelV2Defaults(context.Background(), f.st); err != nil {
		f.t.Fatal(err)
	}
}

// TestMemberInviteModelV2 (D-144, D-147, ROLE-017): only the RCON admin
// invites an account without a role; it is stored with the placeholder
// role, shown as member, and starts its countdown at the clock.
func TestMemberInviteModelV2(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()
	if _, _, err := iv.Create(ctx, f.as("admin"), RoleMember, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member invitation without the flag: %v, want forbidden", err)
	}
	t0 := time.Date(2027, 1, 4, 10, 0, 0, 0, time.UTC)
	f.modelV2(t0)
	if _, _, err := iv.Create(ctx, f.as("sa"), RoleMember, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("member invitation by a server admin: %v, want forbidden", err)
	}
	_, token, err := iv.Create(ctx, f.as("admin"), RoleMember, "")
	if err != nil {
		t.Fatal(err)
	}
	u, err := iv.Redeem(ctx, token, "Lonely", goodPassword, "req")
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != RoleMember {
		t.Fatalf("role = %s, want member", u.Role)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND role = 'supporter'`, u.ID) != 1 {
		t.Fatal("not stored with the placeholder role")
	}
	if u.DeletionAt == nil || !u.DeletionAt.Equal(t0.Add(DefaultUnassignedRetention)) {
		t.Fatalf("deletion_at = %v, want %v", u.DeletionAt, t0.Add(DefaultUnassignedRetention))
	}
	admin, err := f.svc.load(ctx, f.ids["admin"])
	if err != nil || admin.Role != perm.RCONAdmin || admin.DeletionAt != nil {
		t.Fatalf("RCON admin = %+v, %v", admin, err)
	}
}

// TestModelV2Settings (ROLE-017, AUTH-012): the new settings exist only
// with the flag and keep their minimum; switching supporters off ends no
// session under the model 1.4 (D-129).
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
	var inv *InvalidError
	if err := patch(SettingUnassignedRetention, `"192h"`); !errors.As(err, &inv) {
		t.Fatalf("without the flag: %v, want an unknown setting", err)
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
