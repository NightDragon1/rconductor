// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// NFR-022: a refused call at the backups is 403 for every other role and
// stands in the audit log with the action.
func TestNFR022DeniedIsAudited(t *testing.T) {
	f := newRightsFixture(t)
	calls := []struct{ method, path, action string }{
		{http.MethodGet, "/backups", "backup.list"},
		{http.MethodPost, "/backups", "backup.create"},
		{http.MethodGet, "/backups/any.db/file", "backup.download"},
		{http.MethodDelete, "/backups/any.db", "backup.delete"},
	}
	for _, role := range []string{rSI, rSO, rMR, rMN, rSU} {
		for _, c := range calls {
			if status, reason := f.raw(role, c.method, c.path, nil); status != http.StatusForbidden || reason != "forbidden" {
				t.Errorf("%s %s as %s: %d %s, want 403", c.method, c.path, role, status, reason)
			}
		}
	}
	_, b := f.rawBody(rA, http.MethodGet, "/audit?limit=200", nil)
	var page struct {
		Items []struct{ Action, Result string }
	}
	if err := json.Unmarshal(b, &page); err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, e := range page.Items {
		if strings.HasPrefix(e.Action, "backup.") && e.Result == "denied" {
			got[e.Action]++
		}
	}
	for _, c := range calls {
		if got[c.action] != 5 {
			t.Errorf("denied entries of %s = %d, want 5", c.action, got[c.action])
		}
	}
}
