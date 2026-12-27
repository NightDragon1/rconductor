// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// freshUI refuses a built interface in dist that is older than one of its
// sources in web: the E2E tests would run against an old one.
func freshUI(dist, web string) error {
	built, err := os.Stat(filepath.Join(dist, "index.html"))
	if err != nil {
		return fmt.Errorf("the web interface is not built (npm run build in web/): %w", err)
	}
	newer := func(path string, at time.Time) error {
		if !at.After(built.ModTime()) {
			return nil
		}
		return fmt.Errorf("%s is newer than the web interface in %s: run npm run build in web/", path, dist)
	}
	for _, src := range []string{"src", "public", "index.html", "vite.config.ts", "package-lock.json"} {
		err := filepath.WalkDir(filepath.Join(web, src), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || strings.Contains(d.Name(), ".test.") {
				return err
			}
			info, err := d.Info()
			if err != nil {
				return err
			}
			return newer(path, info.ModTime())
		})
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	}
	return nil
}
