// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/NightDragon1/rconductor/internal/perm"
)

// TestInviteExistingAccount (ROLE-015, D-123): an existing account claims
// the link and sees the invitation open; accept creates the assignment.
// Another account after the claim sees nothing; a second accept is a
// conflict; the claim does not end the countdown, the accept does.
func TestInviteExistingAccount(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	f.exec(`UPDATE users SET unassigned_since = 't' WHERE id = ?`, f.ids["u1"])
	inv, token, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz"}, CommandListID: "lk"})
	if err != nil || inv.Status != InviteOpen || len(inv.ZoneIDs) != 1 {
		t.Fatalf("invite = %+v, %v", inv, err)
	}
	if f.count(`SELECT count(*) FROM audit_log WHERE payload LIKE ?`, "%"+token+"%") != 0 {
		t.Fatal("token in the audit")
	}
	got, err := iv.Claim(ctx, f.as("u1"), token)
	if err != nil || got.Status != InviteClaimed || got.ClaimedBy != f.ids["u1"] {
		t.Fatalf("claim = %+v, %v", got, err)
	}
	if _, err := iv.Claim(ctx, f.as("u1"), token); err != nil {
		t.Fatalf("second claim by the same account: %v", err)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NOT NULL`, f.ids["u1"]) != 1 {
		t.Fatal("the claim ended the countdown")
	}
	own, err := f.svc.OwnAssignments(ctx, f.as("u1"))
	if err != nil || len(own.Invites) != 1 || own.Invites[0].ID != inv.ID {
		t.Fatalf("own = %+v, %v", own, err)
	}
	if _, err := iv.Claim(ctx, f.as("u2"), token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim by another account: %v", err)
	}
	if err := iv.Accept(ctx, f.as("u2"), inv.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("accept by another account: %v", err)
	}
	if own, _ := f.svc.OwnAssignments(ctx, f.as("u2")); len(own.Invites) != 0 {
		t.Fatal("another account sees the invitation")
	}
	if err := iv.Accept(ctx, f.as("u1"), inv.ID); err != nil {
		t.Fatal(err)
	}
	own, _ = f.svc.OwnAssignments(ctx, f.as("u1"))
	if len(own.Assignments) != 1 || own.Assignments[0].ZoneID != "zz" || own.Assignments[0].Role != perm.Moderator ||
		own.Assignments[0].AssignedBy != f.ids["za"] || len(own.Invites) != 0 {
		t.Fatalf("own after accept = %+v", own)
	}
	if f.count(`SELECT count(*) FROM users WHERE id = ? AND unassigned_since IS NULL`, f.ids["u1"]) != 1 {
		t.Fatal("accept did not end the countdown")
	}
	if err := iv.Accept(ctx, f.as("u1"), inv.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("second accept: %v", err)
	}
	if err := iv.Decline(ctx, f.as("u1"), inv.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("decline after accept: %v", err)
	}
	if _, err := iv.Claim(ctx, f.as("u2"), token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim after accept: %v", err)
	}
}

// TestInviteR2AndFieldRights (ROLE-015, R2): a supporter invitation of a
// moderator waits and cannot be claimed or redeemed; he cannot approve
// it, the admin can. A moderator invites no moderator and gives no
// supporter right; the zones of an invitation are of one area.
func TestInviteR2AndFieldRights(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	f.exec(`UPDATE users SET approve_supporter_invites = 1 WHERE id = ?`, f.ids["za"])
	inv, token, err := iv.CreateInZones(ctx, f.as("zm"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil || inv.Status != InvitePending {
		t.Fatalf("invite = %+v, %v", inv, err)
	}
	if _, err := iv.Claim(ctx, f.as("u1"), token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim before approval: %v", err)
	}
	if _, err := iv.Redeem(ctx, token, "Newbie", goodPassword, "req", nil); !errors.Is(err, ErrInviteInvalid) {
		t.Fatalf("redeem before approval: %v", err)
	}
	if _, err := iv.ApproveInvite(ctx, f.as("zm"), inv.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("moderator approves: %v", err)
	}
	if _, err := iv.ApproveInvite(ctx, f.as("zb"), inv.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign admin approves: %v", err)
	}
	if got, err := iv.ApproveInvite(ctx, f.as("za"), inv.ID); err != nil || got.Status != InviteOpen {
		t.Fatalf("admin approves: %+v, %v", got, err)
	}
	if _, err := iv.ApproveInvite(ctx, f.as("za"), inv.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("second approval: %v", err)
	}
	if _, err := iv.Claim(ctx, f.as("u1"), token); err != nil {
		t.Fatalf("claim after approval: %v", err)
	}

	var inval *InvalidError
	if _, _, err := iv.CreateInZones(ctx, f.as("zm"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz"}, CommandListID: "lk"}); !errors.Is(err, ErrForbidden) {
		t.Errorf("moderator invites a moderator: %v", err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("zm"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp", MayManageSupporters: true}); !errors.Is(err, ErrForbidden) {
		t.Errorf("moderator gives the supporter right: %v", err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("admin"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz", "zy"}, CommandListID: "lk"}); !errors.As(err, &inval) {
		t.Errorf("zones of two areas: %v", err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Moderator, CommandListID: "lk"}); !errors.As(err, &inval) {
		t.Errorf("no zone: %v", err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zy"}, CommandListID: "ly"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("zone of a foreign area: %v", err)
	}
	if _, _, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lk"}); !errors.As(err, &inval) {
		t.Errorf("supporter list with a locked command: %v", err)
	}
}

// TestRedeemZoneInvite (ROLE-015, Design 9.4): a new account registers
// with the link; the registration accepts the invitation, no countdown
// starts. An expired link is refused alike.
func TestRedeemZoneInvite(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	_, token, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	u, err := iv.Redeem(ctx, token, "Newbie", goodPassword, "req", nil)
	if err != nil || u.Role != RoleMember || u.DeletionAt != nil {
		t.Fatalf("redeem = %+v, %v", u, err)
	}
	if f.count(`SELECT count(*) FROM assignments WHERE user_id = ? AND zone_id = 'zz' AND role = 'supporter' AND status = 'active'`, u.ID) != 1 {
		t.Fatal("no assignment after the registration")
	}
	if f.count(`SELECT count(*) FROM invites WHERE token_hash IS NOT NULL AND status = 'accepted' AND used_by = ?`, u.ID) != 1 {
		t.Fatal("invitation not accepted")
	}
	_, late, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Supporter, ZoneIDs: []string{"zz"}, CommandListID: "lp"})
	if err != nil {
		t.Fatal(err)
	}
	iv.now = func() time.Time { return f.svc.Now().Add(DefaultInviteLifetime + time.Hour) }
	if _, err := iv.Claim(ctx, f.as("u1"), late); !errors.Is(err, ErrNotFound) {
		t.Fatalf("claim of an expired link: %v", err)
	}
}

// TestParallelClaim: two accounts claim the same link at once; one gets
// it, the other the answer of an unknown link.
func TestParallelClaim(t *testing.T) {
	f := newZoneFixture(t)
	iv := newInvites(t, f.fixture)
	ctx := context.Background()
	_, token, err := iv.CreateInZones(ctx, f.as("za"), ZoneInviteInput{Role: perm.Moderator, ZoneIDs: []string{"zz"}, CommandListID: "lk"})
	if err != nil {
		t.Fatal(err)
	}
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i, who := range []string{"u1", "u2"} {
		wg.Go(func() { _, errs[i] = iv.Claim(ctx, f.as(who), token) })
	}
	wg.Wait()
	if (errs[0] == nil) == (errs[1] == nil) {
		t.Fatalf("claims: %v", errs)
	}
	for _, err := range errs {
		if err != nil && !errors.Is(err, ErrNotFound) {
			t.Fatal(err)
		}
	}
}
