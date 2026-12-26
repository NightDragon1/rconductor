// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
)

// TestC253PreconditionBeforeInvalid (AUD-003): a settings write without
// version is 428 before its values are checked, as the contract orders
// 403, 428, 400.
func TestC253PreconditionBeforeInvalid(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.UpdateSettings(context.Background(), f.as("admin"), map[string]json.RawMessage{"no.such.key": json.RawMessage(`1`)}, nil)
	if !errors.Is(err, ErrPreconditionRequired) {
		t.Errorf("no version and a bad key = %v, want 428", err)
	}
}
