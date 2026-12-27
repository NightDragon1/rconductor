// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"
)

// settingsOf reads the global settings as the RCON admin.
func settingsOf(t *testing.T, f *rightsFixture) map[string]json.RawMessage {
	t.Helper()
	var s map[string]json.RawMessage
	f.as(rA).must(http.MethodGet, "/settings", nil, &s, http.StatusOK)
	return s
}

// TestLoadSettings covers UI-030: the load warns at 90 % for 10 minutes by
// default; values outside 50 to 100 % and 1 to 60 minutes are refused and
// change nothing.
func TestLoadSettings(t *testing.T) {
	f := newRightsFixture(t)
	const percent, duration = "load.warn_percent", "load.warn_duration"
	is := func(what, wantPercent string, wantDuration time.Duration) {
		t.Helper()
		s := settingsOf(t, f)
		var text string
		_ = json.Unmarshal(s[duration], &text)
		d, err := time.ParseDuration(text)
		if string(s[percent]) != wantPercent || err != nil || d != wantDuration {
			t.Errorf("%s: %s %%, %s, want %s %%, %s", what, s[percent], s[duration], wantPercent, wantDuration)
		}
	}
	is("default", "90", 10*time.Minute)
	for key, values := range map[string][]any{percent: {49, 101, 90.5, "90", nil}, duration: {"0m", "59s", "61m", 10, nil}} {
		for _, v := range values {
			f.as(rA).must(http.MethodPatch, "/settings", map[string]any{key: v}, nil, http.StatusUnprocessableEntity)
		}
	}
	is("after refused values", "90", 10*time.Minute)
	for _, c := range []struct {
		percent  int
		duration string
		want     time.Duration
	}{{50, "1m", time.Minute}, {100, "60m", time.Hour}} {
		f.as(rA).must(http.MethodPatch, "/settings", map[string]any{percent: c.percent, duration: c.duration}, nil, http.StatusOK)
		b, _ := json.Marshal(c.percent)
		is("bounds", string(b), c.want)
	}
}
