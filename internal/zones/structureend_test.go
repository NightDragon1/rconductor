// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"database/sql"
	"testing"
)

func (f *fixture) lastZone(user string) string {
	f.t.Helper()
	var z sql.NullString
	if err := f.st.DB.QueryRow(`SELECT last_zone_id FROM users WHERE id = ?`, f.id[user]).Scan(&z); err != nil {
		f.t.Fatal(err)
	}
	return z.String
}

// TestStructureEndRecordsLastZone (ROLE-014 Rev 3, ROLE-017, D-294,
// FB-20): an assignment that ends with a change of the structure (M-6
// dissolve, M-12 promotion) records its zone as last zone like every other
// end; an assignment from a bound invitation keeps the last zone.
func TestStructureEndRecordsLastZone(t *testing.T) {
	t.Run("dissolve", func(t *testing.T) {
		f := newFixture(t)
		f.exec(`UPDATE users SET last_zone_id = 'zq' WHERE id = ?`, f.id["m"])
		f.exec(`UPDATE assignments SET keep_last_zone = 1 WHERE id = 'as1'`)
		f.apply(map[string]string{"z1": ChoiceDissolve}, f.set("s1"))
		if got := f.lastZone("n"); got != "z1" {
			t.Errorf("last zone of n after the dissolve %q, want z1", got)
		}
		if got := f.lastZone("m"); got != "zq" {
			t.Errorf("last zone of m (bound) after the dissolve %q, want zq", got)
		}
	})
	t.Run("promotion", func(t *testing.T) {
		f := newFixture(t)
		f.apply(nil, f.set("s1", "a", "b", "m"))
		if f.assignmentExists("as1") {
			t.Fatal("no promotion")
		}
		if got := f.lastZone("m"); got != "z1" {
			t.Errorf("last zone of m after the promotion %q, want z1", got)
		}
	})
	t.Run("promotion bound", func(t *testing.T) {
		f := newFixture(t)
		f.exec(`UPDATE users SET last_zone_id = 'zq' WHERE id = ?`, f.id["m"])
		f.exec(`UPDATE assignments SET keep_last_zone = 1 WHERE id = 'as1'`)
		f.apply(nil, f.set("s1", "a", "b", "m"))
		if got := f.lastZone("m"); got != "zq" {
			t.Errorf("last zone of m (bound) after the promotion %q, want zq", got)
		}
	})
}
