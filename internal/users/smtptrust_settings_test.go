// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"testing"
)

// TestSettingsHideSMTPTrust: the trust in the SMTP certificate has its own
// endpoints (D-217); its keys, the CA in PEM among them, are not general
// settings and do not show up there.
func TestSettingsHideSMTPTrust(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	for key, v := range map[string]any{"smtp.trust": "ca", "smtp.ca_pem": "-----BEGIN CERTIFICATE-----", "smtp.pin_sha256": "AA:BB"} {
		if _, err := f.st.EnsureDefault(ctx, key, v); err != nil {
			t.Fatal(err)
		}
	}
	got, err := f.svc.Settings(ctx, f.as("admin"))
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"smtp.trust", "smtp.ca_pem", "smtp.pin_sha256"} {
		if _, ok := got[key]; ok {
			t.Errorf("%s is listed in the general settings", key)
		}
	}
}
