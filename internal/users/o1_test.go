// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/store"
)

// TestO1MigrationEntriesInScopedAudit covers AUD-004 for the entries of
// migration 00018 (no actor): a server admin sees those about users he
// manages, like any entry about them, and not those about others; the
// RCON admin sees all. The entries are written as 00018 wrote them: the
// old tables are gone with 00028.
func TestO1MigrationEntriesInScopedAudit(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for _, e := range [][2]string{{"o-m", "m"}, {"o-sa2", "sa2"}} {
		f.exec(`INSERT INTO audit_log (id, ts, kind, target_type, target_id, action, payload, result)
			VALUES (?, ?, 'admin', 'user', ?, ?, ?, 'ok')`, "audit-"+e[0], store.Now(), f.ids[e[1]], ActionAssignmentRemoved,
			`{"section":"grants","id":"`+e[0]+`","entry":{"server_id":"gone"},"cause":"target_deleted"}`)
	}
	seen := func(actor string) []string {
		t.Helper()
		es, _, err := f.svc.Audit(ctx, f.as(actor), AuditQuery{Kind: "admin", Limit: MaxAuditLimit})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, e := range es {
			if e.Action == ActionAssignmentRemoved {
				if e.ActorID != "" || e.ActorRole != "" || e.SessionRef != "" {
					t.Errorf("entry %s has an actor: %+v", e.ID, e)
				}
				id, _ := e.Payload["id"].(string)
				out = append(out, id)
			}
		}
		slices.Sort(out)
		return out
	}
	if got := seen("sa"); !slices.Equal(got, []string{"o-m"}) {
		t.Errorf("server admin sees %v", got)
	}
	if got := seen("admin"); !slices.Equal(got, []string{"o-m", "o-sa2"}) {
		t.Errorf("RCON admin sees %v", got)
	}
}
