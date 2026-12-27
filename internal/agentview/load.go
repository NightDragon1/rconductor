// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agentview

import (
	"context"
	"log/slog"
	"slices"
	"time"

	"github.com/NightDragon1/rconductor/internal/cache"
)

// Settings of the load warning with their bounds (UI-030, D-343).
const (
	SettingLoadPercent  = "load.warn_percent"
	MinLoadPercent      = 50
	MaxLoadPercent      = 100
	SettingLoadDuration = "load.warn_duration"
	MinLoadDuration     = time.Minute
	MaxLoadDuration     = time.Hour
)

// loadLimits reads the limits of the load warning.
func (v *View) loadLimits() cache.LoadLimits {
	ctx := context.Background()
	percent := cache.DefaultLoadPercent
	if err := v.st.GuardedSetting(ctx, v.log, SettingLoadPercent, &percent); err != nil {
		percent = cache.DefaultLoadPercent
	}
	return cache.LoadLimits{Percent: float64(max(percent, MinLoadPercent)),
		For: v.duration(ctx, SettingLoadDuration, cache.DefaultLoadFor, MinLoadDuration)}
}

// HostLoad is the load of a server's or an agent's host (AGT-018).
type HostLoad struct {
	CPULoad       *float64 `json:"cpu_load,omitempty"`
	MemBytes      *int64   `json:"mem_bytes,omitempty"`
	MemTotal      *int64   `json:"mem_total,omitempty"`
	CPUOverloaded *bool    `json:"cpu_overloaded,omitempty"`
	MemOverloaded *bool    `json:"mem_overloaded,omitempty"`
	Stale         bool     `json:"stale"`
}

// Host returns the load of an agent's host, nil without one. Callers give
// it to the RCON admin only; a server admin gets it on his servers.
func (v *View) Host(agentID string) *HostLoad {
	h, ok := v.data.Host(agentID)
	if !ok {
		return nil
	}
	return &HostLoad{CPULoad: &h.CPUPercent, MemBytes: &h.MemBytes, MemTotal: &h.MemTotal,
		CPUOverloaded: &h.CPUOverloaded, MemOverloaded: &h.MemOverloaded, Stale: h.Stale}
}

// host publishes the runtime of the servers of an agent after a new load
// of its host; those with a container in sampled are told anyway.
func (v *View) host(agentID string, sampled []string) {
	ctx := context.Background()
	rows, err := v.st.Queries.ListServers(ctx)
	if err != nil {
		v.log.Error("servers of a host not listed", slog.Any("err", err))
		return
	}
	for _, r := range rows {
		if r.AgentID.String == agentID && r.ContainerName.Valid && !slices.Contains(sampled, r.ContainerName.String) {
			v.publishRuntime(ctx, r.ID)
		}
	}
}
