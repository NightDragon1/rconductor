// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agentview

import (
	"context"
	"database/sql"
	"errors"
	"log/slog"
)

// Switches of the RCON admin for what server admins see (UI-032, D-363),
// for the whole panel and on by default.
const (
	SettingDisplayCPU   = "display.cpu"
	SettingDisplayMem   = "display.mem"
	SettingDisplayPorts = "display.ports"
)

// Display is what server admins see; the RCON admin sees everything, the
// other roles nothing of it either way (UI-006).
type Display struct{ CPU, Mem, Ports bool }

// Display reads the switches for something that goes to a server admin. A
// value other than the one open pages are at is noted, so that
// DisplayChanged brings those who got it back to the stored one.
func (v *View) Display(ctx context.Context) Display {
	// Held while reading: DisplayChanged sees either the note, or this read
	// comes after its own and is as new.
	v.shownMu.RLock()
	defer v.shownMu.RUnlock()
	d := v.readDisplay(ctx)
	if d != v.shown {
		v.strayed.Store(true)
	}
	return d
}

// readDisplay reads the switches. A missing one is on, one that cannot be
// read is off: nothing hidden gets out through a failure.
func (v *View) readDisplay(ctx context.Context) Display {
	read := func(key string) bool {
		var on bool
		err := v.st.GuardedSetting(ctx, v.log, key, &on)
		return errors.Is(err, sql.ErrNoRows) || err == nil && on
	}
	return Display{CPU: read(SettingDisplayCPU), Mem: read(SettingDisplayMem), Ports: read(SettingDisplayPorts)}
}

// RightsBus tells server admins to load their session and servers again.
type RightsBus interface{ PublishDisplay() }

// WatchDisplay takes the switches as they are now; DisplayChanged compares
// with them. Call it before the panel serves.
func (v *View) WatchDisplay(ctx context.Context, bus RightsBus) {
	v.shownMu.Lock()
	defer v.shownMu.Unlock()
	v.shown, v.rights = v.readDisplay(ctx), bus
	v.strayed.Store(false)
}

// DisplayChanged brings open pages to the present switches (UI-032): the
// runtime and metrics of every server go out again, then server admins are
// told to load the rest. It does nothing when no switch changed; one that
// went there and back counts if anybody got the value in between.
func (v *View) DisplayChanged() {
	ctx := context.Background()
	v.showMu.Lock()
	defer v.showMu.Unlock()
	if !v.takeDisplay(ctx) {
		return
	}
	rows, err := v.st.Queries.ListServers(ctx)
	if err != nil {
		v.strayed.Store(true) // the next call tries again
		v.log.Error("servers not listed after a change of the display", slog.Any("err", err))
		return
	}
	for _, r := range rows {
		if !r.AgentID.Valid || !r.ContainerName.Valid {
			continue
		}
		v.publishMetrics(ctx, r.ID, r.AgentID.String, r.ContainerName.String)
		v.publishRuntime(ctx, r.ID)
	}
	v.rights.PublishDisplay()
}

// takeDisplay takes the present switches as those of the open pages and
// tells whether a page may be at others.
func (v *View) takeDisplay(ctx context.Context) bool {
	v.shownMu.Lock()
	defer v.shownMu.Unlock()
	now := v.readDisplay(ctx)
	changed := now != v.shown
	v.shown = now
	return v.strayed.Swap(false) || changed
}

// hide takes away what a server admin does not see.
func (d Display) hide(c *ContainerRuntime) {
	if !d.CPU {
		c.CPUPercent, c.CPULoad, c.CPUOverloaded = nil, nil, nil
	}
	if !d.Mem {
		c.MemBytes, c.MemLimit, c.MemOverloaded = nil, nil, nil
	}
	if !d.Ports {
		c.Ports = nil
	}
	if h := c.Host; h != nil {
		if !d.CPU {
			h.CPULoad, h.CPUOverloaded = nil, nil
		}
		if !d.Mem {
			h.MemBytes, h.MemTotal, h.MemOverloaded = nil, nil, nil
		}
	}
}

func (d Display) hideMetrics(m *Metrics) {
	if !d.CPU {
		m.CPUPercent = nil
	}
	if !d.Mem {
		m.MemBytes, m.MemLimit = nil, nil
	}
}
