// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/auth/password"
	"github.com/NightDragon1/rconductor/internal/logtest"
	"github.com/NightDragon1/rconductor/internal/perm"
)

const goodPassword = "a long enough password"

func newInvites(t *testing.T, f *fixture) *Invites {
	t.Helper()
	if err := EnsureDefaults(context.Background(), f.st); err != nil {
		t.Fatal(err)
	}
	h, err := password.NewHasher(password.Params{Time: 1, MemoryKiB: 64, Threads: 1, SaltLen: 16, KeyLen: 32}, 2, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return NewInvites(f.svc, h)
}

// TestInviteAndRedeem (ROLE-015): sa invites a moderator into his zone
// with a list of his area; the token is stored only as hash, the
// invitation lives for the default lifetime, the new account is a member
// with the moderator role on the server of the zone, and the link works
// once.
func TestInviteAndRedeem(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()

	inv, token, err := iv.CreateInZones(ctx, f.as("sa"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{f.ids["z1"]}, CommandListID: "l1"})
	if err != nil {
		t.Fatal(err)
	}
	if !inv.ExpiresAt.Equal(inv.CreatedAt.Add(DefaultInviteLifetime)) || len(token) < 40 {
		t.Errorf("invite = %+v, token length %d", inv, len(token))
	}
	if f.count(`SELECT count(*) FROM invites WHERE token_hash = ?`, token) != 0 {
		t.Error("token stored in plain")
	}

	u, err := iv.Redeem(ctx, token, " Nova ", goodPassword, "req-r", nil)
	if err != nil {
		t.Fatal(err)
	}
	if u.Pseudonym != "Nova" || u.Role != RoleMember {
		t.Errorf("new user = %+v", u)
	}
	logtest.Wait(t, f.logs, `"event":"auth.invite.used"`)
	r, _ := f.checker.For(ctx, u.ID)
	if r.RoleOn("s1") != perm.Moderator {
		t.Errorf("new account has role %q on s1, want moderator", r.RoleOn("s1"))
	}
	if _, ok := r.Server("s2"); ok {
		t.Error("new account reaches a server outside the zone")
	}

	// Single use.
	if _, err := iv.Redeem(ctx, token, "Other", goodPassword, "req", nil); !errors.Is(err, ErrInviteInvalid) {
		t.Errorf("second use: %v", err)
	}
}

func TestRedeemRules(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()
	_, token, err := iv.CreateInZones(ctx, f.as("admin"), ZoneInviteInput{Role: RoleMember})
	if err != nil {
		t.Fatal(err)
	}
	var inv *InvalidError
	for name, tc := range map[string][2]string{
		"reserved pseudonym": {"Admin", goodPassword},
		"too short":          {"x", goodPassword},
		"markup":             {"<b>x</b>", goodPassword},
		"taken":              {"m", goodPassword},
		"short password":     {"Fresh", "short"},
	} {
		if _, err := iv.Redeem(ctx, token, tc[0], tc[1], "req", nil); !errors.As(err, &inv) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := iv.Redeem(ctx, "made-up", "Fresh", goodPassword, "req", nil); !errors.Is(err, ErrInviteInvalid) {
		t.Errorf("unknown token: %v", err)
	}
	iv.now = func() time.Time { return time.Now().Add(DefaultInviteLifetime + time.Minute) }
	if _, err := iv.Redeem(ctx, token, "Fresh", goodPassword, "req", nil); !errors.Is(err, ErrInviteInvalid) {
		t.Errorf("expired token: %v", err)
	}
}

// TestWhoMayInvite (Design 9.3, ROLE-015, D-144): an account without a
// role only the RCON admin; into a zone only who manages it, a moderator
// only supporters into his zones while supporters are enabled; an
// invitation is withdrawn by its maker or an admin of its area.
func TestWhoMayInvite(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()
	z1 := []string{f.ids["z1"]}
	for name, tc := range map[string]struct {
		actor string
		in    ZoneInviteInput
		want  error
	}{
		"server admin invites a member":            {"sa", ZoneInviteInput{Role: RoleMember}, ErrForbidden},
		"server admin invites into a foreign area": {"sa2", ZoneInviteInput{Role: perm.Moderator, ZoneIDs: z1, CommandListID: "l1"}, ErrNotFound},
		// Their own zone they see: 403 (D-125, D-130); m2 has no part in z1.
		"supporter invites":                            {"sup", ZoneInviteInput{Role: perm.Supporter, ZoneIDs: z1, CommandListID: "ls"}, ErrForbidden},
		"moderator while supporters are off":           {"m", ZoneInviteInput{Role: perm.Supporter, ZoneIDs: z1, CommandListID: "ls"}, ErrForbidden},
		"moderator without the right on his zone (m2)": {"m2", ZoneInviteInput{Role: perm.Supporter, ZoneIDs: z1, CommandListID: "ls"}, ErrNotFound},
	} {
		if _, _, err := iv.CreateInZones(ctx, f.as(tc.actor), tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
	}
	f.exec(`UPDATE settings SET value = 'true' WHERE key = ?`, perm.SettingSupportersEnabled)
	f.checker.Invalidate()
	if _, _, err := iv.CreateInZones(ctx, f.as("m"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: z1, CommandListID: "l1"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("moderator invites a moderator: %v", err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("m"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: z1, CommandListID: "ls"}); err != nil {
		t.Errorf("moderator who manages supporters: %v", err)
	}
	list, _ := iv.ListZoneInvites(ctx, f.as("m"))
	if len(list) != 1 {
		t.Fatalf("moderator sees %d invites", len(list))
	}
	if err := iv.Delete(ctx, f.as("sa2"), list[0].ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("admin of another area deletes the invite: %v", err)
	}
	if err := iv.Delete(ctx, f.as("m"), list[0].ID); err != nil {
		t.Errorf("delete own invite: %v", err)
	}
}

// TestInviterSeesInviteeAfterRedeem: whoever invites sees the open
// invitation from the start and, once it is redeemed, the new user in his
// user list instead of an open invitation (UI-007, UI-008, ROLE-016).
func TestInviterSeesInviteeAfterRedeem(t *testing.T) {
	f := newFixture(t)
	iv := newInvites(t, f)
	ctx := context.Background()
	f.exec(`UPDATE settings SET value = 'true' WHERE key = ?`, perm.SettingSupportersEnabled)
	f.checker.Invalidate()

	for name, tc := range map[string]struct {
		inviter   string
		role      perm.Role
		list      string
		pseudonym string
	}{
		"server admin invites a moderator": {"sa", perm.Moderator, "l1", "Fresh Mod"},
		"moderator invites a supporter":    {"m", perm.Supporter, "ls", "Fresh Sup"},
	} {
		t.Run(name, func(t *testing.T) {
			req := f.as(tc.inviter)
			inv, token, err := iv.CreateInZones(ctx, req, ZoneInviteInput{Role: tc.role, ZoneIDs: []string{f.ids["z1"]}, CommandListID: tc.list})
			if err != nil {
				t.Fatal(err)
			}
			open := func() bool {
				list, err := iv.ListZoneInvites(ctx, req)
				if err != nil {
					t.Fatal(err)
				}
				for _, i := range list {
					if i.ID == inv.ID {
						return i.UsedAt == nil
					}
				}
				return false
			}
			if !open() {
				t.Fatal("the new invitation is not open for its inviter")
			}
			u, err := iv.Redeem(ctx, token, tc.pseudonym, goodPassword, "req-"+tc.pseudonym, nil)
			if err != nil {
				t.Fatal(err)
			}
			users, err := f.svc.List(ctx, req, Filter{})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Contains(names(users), tc.pseudonym) {
				t.Errorf("%s does not see %s: %v", tc.inviter, tc.pseudonym, names(users))
			}
			if open() {
				t.Error("the redeemed invitation is still open")
			}
			if r, _ := f.checker.For(ctx, u.ID); r.RoleOn("s1") != tc.role {
				t.Errorf("role on s1 = %s, want %s", r.RoleOn("s1"), tc.role)
			}
		})
	}
}
