// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// TestNFR007RefusalCodes: a refusal names its reason and the values of its
// text; the English text stays as it was.
func TestNFR007RefusalCodes(t *testing.T) {
	pf := newProfiles(t)
	long, control := strings.Repeat("a", 65), "a\x07b"
	for _, c := range []struct {
		name   string
		in     ProfileUpdate
		code   string
		detail string
		params map[string]any
	}{
		{"first name", ProfileUpdate{FirstName: &long}, "user.first_name_length", "the first name has at most 64 characters", map[string]any{"max": 64}},
		{"last name", ProfileUpdate{LastName: &control}, "user.last_name_control", "the last name must not contain control characters", nil},
		{"pseudonym", ProfileUpdate{Pseudonym: &control}, "user.pseudonym_characters", "a pseudonym has only letters, digits, space and . _ -", nil},
	} {
		_, err := pf.p.Update(context.Background(), pf.as("m"), c.in)
		var inv *InvalidError
		if !errors.As(err, &inv) {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if inv.Code != c.code || inv.Detail != c.detail || !reflect.DeepEqual(inv.Params, c.params) {
			t.Errorf("%s: %q %q %v", c.name, inv.Code, inv.Detail, inv.Params)
		}
	}
}
