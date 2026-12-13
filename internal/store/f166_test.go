// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package store_test

import (
	"bytes"
	"context"
	"database/sql"
	"slices"
	"testing"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// TestF166HistoryOf10AfterTheMigration (D-067, D-185, ROLE-009): commands
// of 1.0 carry no author role; the history takes the role stored with the
// user. 00027 sets every account but the RCON admin to member, so it
// writes the old role into those entries first: after the migration a
// moderator and a server admin still see the commands of a moderator and
// a supporter of 1.0, and a moderator still does not see those of a
// server admin.
func TestF166HistoryOf10AfterTheMigration(t *testing.T) {
	ctx := context.Background()
	st := openFixture(t)
	for _, c := range []struct{ id, author string }{{"h-m", "m"}, {"h-sup", "sup"}, {"h-sa", "sa"}} {
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO audit_log (id, ts, kind, actor_id, server_id, action, result)
			SELECT ?, 't', 'command', id, 's1', 'cmd.sent', 'ok' FROM users WHERE pseudonym = ?`, c.id, c.author); err != nil {
			t.Fatal(err)
		}
	}
	var logs bytes.Buffer
	log := logging.New(&logs, "panel", config.Log{Format: "json"})
	if _, err := st.Migrate(ctx, log.Root(), store.MigrateOptions{}); err != nil {
		t.Fatalf("migrate: %v\n%s", err, logs.String())
	}
	seen := func(minRank int64) []string {
		t.Helper()
		rows, err := sqlitedb.New(st.DB).ListCommandHistory(ctx, sqlitedb.ListCommandHistoryParams{
			ServerID: sql.NullString{String: "s1", Valid: true}, ActorID: "", MinRank: minRank, CursorTs: "", Lim: 100,
		})
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, r := range rows {
			if r.ID[:2] == "h-" {
				ids = append(ids, r.ID)
			}
		}
		slices.Sort(ids)
		return ids
	}
	// Ranks of perm.AuthorRank: server admin 1, moderator and supporter 2.
	if got := seen(2); !slices.Equal(got, []string{"h-m", "h-sup"}) {
		t.Errorf("a moderator sees %v, want h-m h-sup", got)
	}
	if got := seen(1); !slices.Equal(got, []string{"h-m", "h-sa", "h-sup"}) {
		t.Errorf("a server admin sees %v, want all three", got)
	}
}
