// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// NFR-020: an agent that hears from its panel notes when in a file for the
// health check: only a time, only for its own user. What a run before left
// behind does not count.
func TestNFR020SignOfLife(t *testing.T) {
	p := newPanel(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "health")
	if err := os.WriteFile(file, []byte(time.Now().UTC().Format(time.RFC3339)), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := agentCfg(t, dir)
	r := start(t, cfg) // unpaired
	waitFor(t, "the end of the old file", func() bool { _, err := os.Stat(file); return os.IsNotExist(err) })
	r.stop()

	cfg.PairingToken, cfg.PanelAddr = p.token(), p.addr
	begin := time.Now().Truncate(time.Second)
	start(t, cfg)
	waitFor(t, "a sign of life", func() bool { _, err := os.Stat(file); return err == nil })
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.Parse(time.RFC3339, strings.TrimSpace(string(b)))
	if err != nil || at.Before(begin) || at.After(time.Now()) {
		t.Errorf("file holds %q (%v)", b, err)
	}
	if fi, err := os.Stat(file); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("file: %v %v", fi, err)
	}
}
