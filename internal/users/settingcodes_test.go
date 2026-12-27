// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"encoding/json"
	"errors"
	"maps"
	"testing"
)

// NFR-007: a refused setting names itself and its limits as values; the
// English text stays.
func TestNFR007SettingCodes(t *testing.T) {
	f := newFixture(t)
	for _, c := range []struct {
		key, value, code, detail string
		params                   map[string]any
	}{
		{"login.max_failures", `0`, "setting.number", "login.max_failures must be a whole number from 1 to 100",
			map[string]any{"setting": "login.max_failures", "min": 1, "max": 100}},
		{"session.idle_timeout", `"1s"`, "setting.duration", "session.idle_timeout must be a duration from 1m0s to 720h0m0s",
			map[string]any{"setting": "session.idle_timeout", "min": "1m0s", "max": "720h0m0s"}},
		{"session.idle_timeout", `5`, "setting.duration_form", `session.idle_timeout must be a duration such as "24h"`,
			map[string]any{"setting": "session.idle_timeout"}},
		{SettingShortcuts, `null`, "setting.switch", SettingShortcuts + " must be true or false", map[string]any{"setting": SettingShortcuts}},
		{"no.setting", `1`, "setting.unknown", `unknown setting "no.setting"`, map[string]any{"setting": "no.setting"}},
	} {
		_, err := f.svc.UpdateSettings(t.Context(), f.as("admin"),
			map[string]json.RawMessage{c.key: json.RawMessage(c.value)}, f.version("settings", ""))
		var bad *InvalidError
		if !errors.As(err, &bad) || bad.Code != c.code || bad.Detail != c.detail || !maps.Equal(bad.Params, c.params) {
			t.Errorf("%s = %s: %+v", c.key, c.value, err)
		}
	}
}
