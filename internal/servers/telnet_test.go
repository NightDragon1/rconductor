// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package servers

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/profiles"
)

// TestPROT004TargetLogPattern: a Telnet server gets the pattern for the
// lines of the log from its profile.
func TestPROT004TargetLogPattern(t *testing.T) {
	f := newFixture(t)
	ctx := t.Context()
	custom := t.TempDir()
	const text = "schema: 1\nid: zombies\nname: Zombies\nprotocol: { type: telnet, default_port: 8081 }\ntelnet: { log_pattern: '^\\d+ INF ' }\n"
	if err := os.WriteFile(filepath.Join(custom, "zombies.yaml"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := profiles.NewImporter(f.st, f.svc.log, os.DirFS("../../profiles"), custom).Sync(ctx); err != nil {
		t.Fatal(err)
	}
	var id string
	if err := f.st.DB.QueryRowContext(ctx, `SELECT id FROM game_profiles WHERE slug = 'zombies'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	name, host, pw := "Zombies", "zombies.lan", logging.Secret(rconPassword)
	sv, err := f.svc.Create(ctx, f.as("admin"), Input{Name: &name, ProfileIDs: &[]string{id}, Host: &host, Password: &pw})
	if err != nil {
		t.Fatal(err)
	}
	tg, ok, err := f.svc.Target(ctx, sv.ID)
	if err != nil || !ok || tg.LogPattern != `^\d+ INF ` || tg.EndMarker != "" {
		t.Errorf("target = %q, %q (%v, %v)", tg.LogPattern, tg.EndMarker, ok, err)
	}
	if tg, _, _ := f.svc.Target(ctx, f.create("Survival").ID); tg.LogPattern != "" {
		t.Errorf("Minecraft got the pattern %q", tg.LogPattern)
	}
}
