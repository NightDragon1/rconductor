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

// Display reads the switches. A missing one is on, one that cannot be read
// is off: nothing hidden gets out through a failure.
func (v *View) Display(ctx context.Context) Display {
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
	v.shown, v.rights = v.Display(ctx), bus
}

// DisplayChanged brings open pages to the present switches (UI-032): the
// runtime and metrics of every server go out again, then server admins are
// told to load the rest. It does nothing when no switch changed.
func (v *View) DisplayChanged() {
	ctx := context.Background()
	v.showMu.Lock()
	defer v.showMu.Unlock()
	now := v.Display(ctx)
	if now == v.shown {
		return
	}
	rows, err := v.st.Queries.ListServers(ctx)
	if err != nil {
		v.log.Error("servers not listed after a change of the display", slog.Any("err", err))
		return
	}
	v.shown = now
	for _, r := range rows {
		if !r.AgentID.Valid || !r.ContainerName.Valid {
			continue
		}
		v.publishMetrics(ctx, r.ID, r.AgentID.String, r.ContainerName.String)
		v.publishRuntime(ctx, r.ID)
	}
	v.rights.PublishDisplay()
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
