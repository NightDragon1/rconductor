// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package web

import (
	"errors"
	"testing"

	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/commands"
	"github.com/NightDragon1/rconductor/internal/users"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// NFR-007: the refusals of the modules keep their code and values on the
// way to the answer; reason and detail stay as they were.
func TestNFR007RefusalsKeepTheirCode(t *testing.T) {
	max64 := map[string]any{"max": 64}
	for name, c := range map[string]struct {
		err          error
		code, detail string
		max          bool
	}{
		"users":    {adminError(&users.InvalidError{Code: "list.name_length", Detail: "a", Params: max64}), "list.name_length", "a", true},
		"zones":    {zonesError(&zones.InvalidError{Code: "zone.name", Detail: "b", Params: max64}), "zone.name", "b", true},
		"messages": {messageError(&users.InvalidError{Code: "message.user_count", Detail: "c", Params: max64}), "message.user_count", "c", true},
		"masking":  {maskingError(&users.InvalidError{Code: "log_mask.text_count", Detail: "d", Params: max64}), "log_mask.text_count", "d", true},
		"command": {commandError(&commands.DeniedError{Reason: commands.ReasonInvalid, Code: "command.param_range", Detail: "e", Params: max64}),
			"command.param_range", "e", true},
		"no command": {commandError(&commands.DeniedError{Reason: commands.ReasonInvalid}), "command.length", "empty or too long after cleaning", false},
		"code used":  {secondFactorError(auth.ErrCodeUsed), "auth.code_used", "code used already, wait for the next one", false},
		"code wrong": {secondFactorError(auth.ErrCodeWrong), "auth.code_wrong", "code wrong", false},
		"password":   {secondFactorError(auth.ErrPasswordWrong), "auth.password_wrong", "password wrong", false},
	} {
		var p *problem
		if !errors.As(c.err, &p) || p.code != c.code || p.detail != c.detail || (p.params["max"] == 64) != c.max {
			t.Errorf("%s: %+v", name, p)
		}
	}
}

// FB-16, D-260: only a time-out or a refusal of the mail server is worth
// another try, any other category means the setup is wrong.
func TestFB16MailFailureCodes(t *testing.T) {
	for category, code := range map[string]string{
		"timeout": "email.mail_failed", "rejected": "email.mail_failed",
		"auth": "email.mail_setup", "tls": "email.mail_setup", "untrusted": "email.mail_setup", "pin_missing": "email.mail_setup",
		"pin_mismatch": "email.mail_setup", "no_starttls": "email.mail_setup", "connect": "email.mail_setup",
	} {
		var p *problem
		err := emailError(errors.Join(&auth.MailFailedError{Category: category}, nil))
		if !errors.As(err, &p) || p.code != code || p.status != 503 || p.detail != "the confirmation mail could not be sent: "+category {
			t.Errorf("%s: %+v", category, p)
		}
	}
}
