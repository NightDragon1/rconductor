// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package app

import (
	"net/http"
	"testing"
)

// TestF178ConfirmationDuringSecondFactorSetup: a session that must set up
// the second factor first does not block the public mail confirmation in
// the same browser (D-211).
func TestF178ConfirmationDuringSecondFactorSetup(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	m.limits(100)
	u, uid := m.member("setup")
	m.setEmail(uid, "old@example.org")
	u.must(http.MethodPut, "/me/email", map[string]string{"email": "new@example.org", "password": model14Password}, nil, http.StatusAccepted)
	tok := m.lastToken("new@example.org")

	ownSecondFactor(t, m.admin, model14Password)
	m.admin.must(http.MethodPatch, "/settings", map[string]any{"auth.totp_required": true}, nil, http.StatusOK)
	r := raw(t, u, http.MethodGet, "/servers", nil)
	if r.status != http.StatusForbidden || r.reason() != "totp_setup_required" {
		t.Fatalf("session not restricted: %d %v", r.status, r.body)
	}
	for _, path := range []string{"/email-confirmations/lookup", "/email-confirmations/confirm"} {
		if r := raw(t, u, http.MethodPost, path, map[string]string{"token": tok}); r.status != http.StatusOK {
			t.Fatalf("%s with a restricted session = %d %v", path, r.status, r.body)
		}
	}
	// Confirmed: the link is used up.
	if r := raw(t, u, http.MethodPost, "/email-confirmations/lookup", map[string]string{"token": tok}); r.status != http.StatusGone {
		t.Fatalf("lookup after the confirmation = %d", r.status)
	}
}

// TestF179RefusedFieldKeepsCode: a save refused for another field, here a
// username taken already, does not spend the code; the same code works
// right after (D-213, D-231).
func TestF179RefusedFieldKeepsCode(t *testing.T) {
	m := newModel14(t)
	m.smtpOn()
	u, _ := m.member("keeper")
	_, otherID := m.member("taken")
	var other struct{ Pseudonym string }
	m.admin.must(http.MethodGet, "/users/"+otherID, nil, &other, http.StatusOK)

	var setup struct{ Secret string }
	u.must(http.MethodPost, "/me/second-factor/setup", map[string]string{"password": model14Password}, &setup, http.StatusOK)
	u.must(http.MethodPost, "/me/second-factor/confirm", map[string]string{"code": codeAt(t, setup.Secret, 0)}, nil, http.StatusNoContent)
	code := codeAt(t, setup.Secret, 1)
	r := raw(t, u, http.MethodPatch, "/me", map[string]any{"pseudonym": other.Pseudonym, "email": "k@example.org", "password": model14Password, "code": code})
	if r.status != http.StatusUnprocessableEntity || r.reason() == "code_used" {
		t.Fatalf("taken username = %d %v", r.status, r.body)
	}
	r = raw(t, u, http.MethodPatch, "/me", map[string]any{"email": "k@example.org", "password": model14Password, "code": code})
	if r.status != http.StatusOK || r.body["pending_email"] != "k@example.org" {
		t.Fatalf("same code after a refused save = %d %v", r.status, r.body)
	}
}
