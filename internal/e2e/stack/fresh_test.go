// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// The stack starts only with a web interface built after the last change of
// its sources; a changed unit test does not count.
func TestFreshUI(t *testing.T) {
	dir := t.TempDir()
	dist, web := filepath.Join(dir, "dist"), filepath.Join(dir, "web")
	base := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	touch := func(path string, at time.Time) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, at, at); err != nil {
			t.Fatal(err)
		}
	}
	page := filepath.Join(web, "src", "pages", "Home.tsx")
	touch(page, base)
	if freshUI(dist, web) == nil {
		t.Error("a missing build is accepted")
	}
	touch(filepath.Join(dist, "index.html"), base.Add(time.Minute))
	touch(filepath.Join(web, "src", "pages", "Home.test.tsx"), base.Add(time.Hour))
	if err := freshUI(dist, web); err != nil {
		t.Errorf("a build after the last change is refused: %v", err)
	}
	touch(page, base.Add(2*time.Minute))
	if freshUI(dist, web) == nil {
		t.Error("a build older than a page is accepted")
	}
	touch(page, base)
	touch(filepath.Join(web, "vite.config.ts"), base.Add(2*time.Minute))
	if freshUI(dist, web) == nil {
		t.Error("a build older than its configuration is accepted")
	}
}
