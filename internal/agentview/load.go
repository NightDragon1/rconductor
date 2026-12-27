// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package agentview

import (
	"context"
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
