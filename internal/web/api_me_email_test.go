// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/auth"
)

// TestFB16MailFailureNamesCategory covers D-231 and D-260: a failed mail
// of the profile is 503 and its detail ends with the category, which the
// profile turns into its text (setup wrong or try again later).
func TestFB16MailFailureNamesCategory(t *testing.T) {
	for _, category := range []string{"pin_mismatch", "untrusted", "timeout"} {
		err := emailError(fmt.Errorf("%w: %s", auth.ErrMailFailed, category))
		var p *problem
		if !errors.As(err, &p) || p.status != http.StatusServiceUnavailable || !strings.HasSuffix(p.detail, ": "+category) {
			t.Errorf("%s: %#v", category, err)
		}
	}
}
