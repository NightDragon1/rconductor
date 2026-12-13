// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"testing"
)

// TestC442ManagedReadInTheLock (Design 9.3, D-141): a user who leaves
// the caller's management between the check before a write and its
// transaction is not changed or deleted; each refusal is not found, as for
// an unknown user, and audited. Under the model 1.4 only the RCON admin
// locks and deletes accounts; an account leaves his management when it
// becomes an RCON admin itself.
func TestC442ManagedReadInTheLock(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	leave := func() {
		f.exec(`UPDATE users SET role = 'rcon_admin' WHERE id = ?`, f.ids["m"])
	}
	back := func() {
		f.exec(`UPDATE users SET role = 'member' WHERE id = ?`, f.ids["m"])
	}
	f.svc.beforeTx = leave
	off := true
	if _, err := f.svc.Update(ctx, f.as("admin"), f.ids["m"], Update{Version: f.version("users", f.ids["m"]), Disabled: &off}); !errors.Is(err, ErrNotFound) {
		t.Errorf("update: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM users WHERE id = ? AND disabled_at IS NOT NULL`, f.ids["m"]); n != 0 {
		t.Error("the user was locked")
	}
	back()
	if err := f.svc.Delete(ctx, f.as("admin"), f.ids["m"]); !errors.Is(err, ErrNotFound) {
		t.Errorf("delete: %v", err)
	}
	if n := f.count(`SELECT count(*) FROM users WHERE id = ? AND deleted_at IS NULL`, f.ids["m"]); n != 1 {
		t.Error("the user was deleted")
	}
	if n := f.count(`SELECT count(*) FROM audit_log WHERE target_id = ? AND result = 'denied' AND reason_code = 'not_found'`, f.ids["m"]); n != 2 {
		t.Errorf("%d refusals audited, want 2", n)
	}
}
