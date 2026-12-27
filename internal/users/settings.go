// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	"github.com/NightDragon1/rconductor/internal/agentview"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/commands/limits"
	"github.com/NightDragon1/rconductor/internal/diag/diagconf"
	"github.com/NightDragon1/rconductor/internal/features"
	"github.com/NightDragon1/rconductor/internal/logmask/maskconf"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/profiles"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// Settings keys of the WebSocket limits and their defaults (SEC-008,
// revision 2.2 candidate 10).
const (
	SettingWSMaxSockets = "ws.max_sockets_per_session"
	SettingWSMaxSubs    = "ws.max_subscriptions_per_socket"
	DefaultWSMaxSockets = 20
	DefaultWSMaxSubs    = 16
)

// SettingConnectionTests limits tests of RCON data per user and minute
// (SRV-007).
const (
	SettingConnectionTests = "servers.connection_test_per_minute"
	DefaultConnectionTests = 10
)

// Requests at once to one game server with an HTTPS API (PROT-003,
// D-071); RCON keeps its one connection (PROT-002).
const (
	SettingHTTPParallel = "servers.http_parallel"
	DefaultHTTPParallel = 4
	MinHTTPParallel     = 1
)

// SettingShortcuts switches keyboard shortcuts on for everyone (UI-008);
// off by default, readable by all through the session (revision 2.4
// candidate 7).
const SettingShortcuts = "ui.shortcuts_enabled"

// SettingFingerprintPairing opens pairing by fingerprint (way B, AGT-005);
// off by default, it closes itself after PairingWindow (revision 2.3
// candidate 3).
const (
	SettingFingerprintPairing = "agents.fingerprint_pairing"
	PairingWindow             = 30 * time.Minute
)

// SettingLogMasking holds the masking settings with the sealed texts of
// the RCON admin (UI-022, D-088); it has its own API and never shows in
// the global settings.
const SettingLogMasking = maskconf.Setting

// Settings key of the audit retention and its default (AUD-003).
const (
	SettingAuditRetentionDays = "audit.retention_days"
	DefaultAuditRetentionDays = 90
	MinAuditRetentionDays     = 30
)

// Settings of the mail (NFR-017): the time for one delivery and the test
// mails per user and minute.
const (
	SettingSMTPTimeout       = "smtp.timeout"
	DefaultSMTPTimeout       = 10 * time.Second
	MinSMTPTimeout           = time.Second
	SettingSMTPTestPerMinute = "smtp.test_per_minute"
	DefaultSMTPTestPerMinute = 5
	MinSMTPTestPerMinute     = 1
)

// Searches "Existing user" per user and minute (ROLE-016 Rev 3, D-264).
const (
	SettingCandidatesPerMinute = "users.candidates_per_minute"
	DefaultCandidatesPerMinute = 60
	MinCandidatesPerMinute     = 1
)

// Messages (MSG-001 to MSG-003, D-085): length of a text in characters,
// user IDs of one message, users an audience may resolve to, and messages
// per sender and hour.
const (
	SettingMessagesMaxText       = "messages.max_text"
	DefaultMessagesMaxText       = 2000
	MinMessagesMaxText           = 100
	SettingMessagesMaxRecipients = "messages.max_recipients"
	DefaultMessagesMaxRecipients = 100
	SettingMessagesMaxResolved   = "messages.max_resolved_recipients"
	DefaultMessagesMaxResolved   = 5000
	SettingMessagesPerHour       = "messages.per_hour"
	DefaultMessagesPerHour       = 20
	// Comments (MSG-003): length in characters and comments per author
	// and hour.
	SettingMessagesMaxComment = "messages.max_comment"
	DefaultMessagesMaxComment = 2000
	SettingCommentsPerHour    = "messages.comments_per_hour"
	DefaultCommentsPerHour    = 60
	// Days a message is kept with its recipients and comments (D-086).
	SettingMessagesRetentionDays = "messages.retention_days"
	DefaultMessagesRetentionDays = 180
	MinMessagesRetentionDays     = 7
)

// Display name of an agent's host in characters (UI-021, D-089).
const (
	SettingAgentDisplayNameMax = "agents.display_name_max"
	DefaultAgentDisplayNameMax = 64
	MinAgentDisplayNameMax     = 16
)

// Total size of the system log in bytes (D-091); beyond it the oldest
// entries go first.
const (
	SettingSystemLogMaxBytes = "system_log.max_bytes"
	DefaultSystemLogMaxBytes = 64 << 20
	MinSystemLogMaxBytes     = 1 << 20
)

// Diagnostic package (NFR-018, D-090): its size in bytes before
// compression, beyond which the period of the system log is shortened, and
// the exports at the same time.
const (
	SettingDiagnosticsMaxBytes = "diagnostics.max_bytes"
	DefaultDiagnosticsMaxBytes = diagconf.DefaultMaxBytes
	MinDiagnosticsMaxBytes     = diagconf.MinMaxBytes
	SettingDiagnosticsParallel = "diagnostics.parallel"
	DefaultDiagnosticsParallel = diagconf.DefaultParallel
	MinDiagnosticsParallel     = diagconf.MinParallel
)

// Command templates per server (CMD-008, D-068).
const (
	SettingTemplatesPerServer = "commands.templates_per_server"
	DefaultTemplatesPerServer = limits.DefaultTemplatesPerServer
	MinTemplatesPerServer     = limits.MinTemplatesPerServer
)

// Commands to several servers at once (CMD-010, D-069): servers per call
// and runs at the same time.
const (
	SettingMultiMaxServers = "commands.multi_max_servers"
	DefaultMultiMaxServers = limits.DefaultMultiMaxServers
	MinMultiMaxServers     = limits.MinMultiMaxServers
	SettingMultiParallel   = "commands.multi_parallel"
	DefaultMultiParallel   = limits.DefaultMultiParallel
	MinMultiParallel       = limits.MinMultiParallel
)

// rule checks one setting value; it returns the value to store.
type rule func(raw json.RawMessage) (any, error)

// valueError says what a value must be, with the code of its text (NFR-007).
type valueError struct {
	code, must string
	params     map[string]any
}

func (e *valueError) Error() string { return e.must }

func durationRule(lo, hi time.Duration) rule {
	return func(raw json.RawMessage) (any, error) {
		var v string
		if err := json.Unmarshal(raw, &v); err != nil {
			return nil, &valueError{code: "setting.duration_form", must: "a duration such as \"24h\""}
		}
		d, err := time.ParseDuration(v)
		if err != nil || d < lo || d > hi {
			return nil, &valueError{code: "setting.duration", must: fmt.Sprintf("a duration from %s to %s", lo, hi),
				params: map[string]any{"min": lo.String(), "max": hi.String()}}
		}
		return d.String(), nil
	}
}

func intRule(lo, hi int) rule {
	return func(raw json.RawMessage) (any, error) {
		var n int
		if err := json.Unmarshal(raw, &n); err != nil || n < lo || n > hi {
			return nil, &valueError{code: "setting.number", must: fmt.Sprintf("a whole number from %d to %d", lo, hi),
				params: map[string]any{"min": lo, "max": hi}}
		}
		return n, nil
	}
}

// boolRule takes exactly true or false; null is refused, never stored
// as false.
func boolRule(raw json.RawMessage) (any, error) {
	if s := string(bytes.TrimSpace(raw)); s == "true" || s == "false" {
		return s == "true", nil
	}
	return nil, &valueError{code: "setting.switch", must: "true or false"}
}

// flagRule takes exactly true or false for a feature flag (NFR-019).
func flagRule(raw json.RawMessage) (any, error) {
	if s := string(raw); s == "true" || s == "false" {
		return s == "true", nil
	}
	return nil, &valueError{code: "setting.switch", must: "true or false"}
}

// settingRules are the global settings the RCON admin may change (Design
// 5.1); any other key is refused.
var settingRules = map[string]rule{
	"backup.interval":             durationRule(time.Hour, 30*24*time.Hour),
	"backup.keep_auto":            intRule(1, 1000),
	"backup.keep_pre_migration":   intRule(1, 1000),
	"session.idle_timeout":        durationRule(time.Minute, 30*24*time.Hour),
	"session.max_lifetime":        durationRule(time.Minute, 90*24*time.Hour),
	"login.max_failures":          intRule(1, 100),
	"login.max_client_failures":   intRule(1, 1000),
	"login.max_tracked":           intRule(1000, 1000000),
	"login.lockout_duration":      durationRule(time.Minute, 24*time.Hour),
	"login.overflow_gap":          durationRule(50*time.Millisecond, 10*time.Second),
	"login.overflow_line":         intRule(1, 1000),
	SettingInviteLifetime:         durationRule(time.Minute, 30*24*time.Hour),
	perm.SettingSupportersEnabled: boolRule,
	SettingAuditRetentionDays:     intRule(MinAuditRetentionDays, 3650),
	SettingWSMaxSockets:           intRule(1, 100),
	SettingWSMaxSubs:              intRule(1, 64),
	profiles.SettingPollInterval:  durationRule(profiles.MinPollInterval, time.Hour),
	SettingFingerprintPairing:     boolRule,
	SettingShortcuts:              boolRule,
	SettingConnectionTests:        intRule(1, 120),
	SettingHTTPParallel:           intRule(MinHTTPParallel, 64),
	// Version search and volume sizes (AGT-006, AGT-007).
	agentview.SettingVersionRetry:   durationRule(agentview.MinVersionRetry, time.Hour),
	agentview.SettingVersionWindow:  durationRule(agentview.MinVersionWindow, 24*time.Hour),
	agentview.SettingVolumeInterval: durationRule(agentview.MinVolumeInterval, 7*24*time.Hour),
	agentview.SettingVolumeStale:    durationRule(agentview.MinVolumeStale, 30*24*time.Hour),
	// Warning of a lasting load (UI-030).
	agentview.SettingLoadPercent:  intRule(agentview.MinLoadPercent, agentview.MaxLoadPercent),
	agentview.SettingLoadDuration: durationRule(agentview.MinLoadDuration, agentview.MaxLoadDuration),
	// What server admins see (UI-032).
	agentview.SettingDisplayCPU:   boolRule,
	agentview.SettingDisplayMem:   boolRule,
	agentview.SettingDisplayPorts: boolRule,
	// Second factor (AUTH-008).
	auth.SettingTOTPRequired:                boolRule,
	auth.SettingSecondFactorWindow:          durationRule(auth.MinSecondFactorWindow, time.Hour),
	auth.SettingRecoveryLifetime:            durationRule(auth.MinRecoveryLifetime, 24*time.Hour),
	auth.SettingRecoveryPerHour:             intRule(auth.MinRecoveryPerHour, 100),
	auth.SettingEmailConfirmFailuresPerHour: intRule(auth.MinEmailConfirmFailuresPerHour, 100),
	auth.SettingRecoveryWorkers:             intRule(auth.MinRecoveryWorkers, 64),
	auth.SettingRecoveryQueue:               intRule(auth.MinRecoveryQueue, 10000),
	SettingSMTPTimeout:                      durationRule(MinSMTPTimeout, 5*time.Minute),
	SettingSMTPTestPerMinute:                intRule(MinSMTPTestPerMinute, 60),
	SettingCandidatesPerMinute:              intRule(MinCandidatesPerMinute, 600),
	SettingMessagesMaxText:                  intRule(MinMessagesMaxText, 8192),
	SettingMessagesMaxRecipients:            intRule(1, 500),
	SettingMessagesMaxResolved:              intRule(1, 100000),
	SettingMessagesPerHour:                  intRule(1, 1000),
	SettingAgentDisplayNameMax:              intRule(MinAgentDisplayNameMax, 256),
	SettingSystemLogMaxBytes:                intRule(MinSystemLogMaxBytes, 1<<30),
	SettingDiagnosticsMaxBytes:              intRule(MinDiagnosticsMaxBytes, diagconf.MaxMaxBytes),
	SettingDiagnosticsParallel:              intRule(MinDiagnosticsParallel, diagconf.MaxParallel),
	SettingMessagesMaxComment:               intRule(1, 4096),
	SettingCommentsPerHour:                  intRule(1, 3600),
	SettingMessagesRetentionDays:            intRule(MinMessagesRetentionDays, 3650),
	SettingTemplatesPerServer:               intRule(MinTemplatesPerServer, limits.MaxTemplatesPerServer),
	SettingMultiMaxServers:                  intRule(MinMultiMaxServers, limits.MaxMultiMaxServers),
	SettingMultiParallel:                    intRule(MinMultiParallel, limits.MaxMultiParallel),
}

// Rate limits per role (Design 3.4, 5.6): ratelimit.<role>.per_minute and
// ratelimit.<role>.burst; the defaults come from the command pipeline.
func init() {
	for _, r := range perm.Roles {
		settingRules["ratelimit."+string(r)+".per_minute"] = intRule(limits.MinRatePerMinute, limits.MaxRatePerMinute)
		settingRules["ratelimit."+string(r)+".burst"] = intRule(limits.MinRateBurst, limits.MaxRateBurst)
	}
}

// EnsureAuditDefaults stores the default audit retention unless it exists.
func EnsureAuditDefaults(ctx context.Context, st *store.Store) error {
	for key, v := range map[string]int{
		SettingAuditRetentionDays:    DefaultAuditRetentionDays,
		SettingWSMaxSockets:          DefaultWSMaxSockets,
		SettingWSMaxSubs:             DefaultWSMaxSubs,
		SettingConnectionTests:       DefaultConnectionTests,
		SettingCandidatesPerMinute:   DefaultCandidatesPerMinute,
		SettingTemplatesPerServer:    DefaultTemplatesPerServer,
		SettingMultiMaxServers:       DefaultMultiMaxServers,
		SettingMultiParallel:         DefaultMultiParallel,
		SettingHTTPParallel:          DefaultHTTPParallel,
		SettingMessagesMaxText:       DefaultMessagesMaxText,
		SettingMessagesMaxRecipients: DefaultMessagesMaxRecipients,
		SettingMessagesMaxResolved:   DefaultMessagesMaxResolved,
		SettingMessagesPerHour:       DefaultMessagesPerHour,
		SettingAgentDisplayNameMax:   DefaultAgentDisplayNameMax,
		SettingSystemLogMaxBytes:     DefaultSystemLogMaxBytes,
		SettingDiagnosticsMaxBytes:   DefaultDiagnosticsMaxBytes,
		SettingDiagnosticsParallel:   DefaultDiagnosticsParallel,
		SettingMessagesMaxComment:    DefaultMessagesMaxComment,
		SettingCommentsPerHour:       DefaultCommentsPerHour,
		SettingMessagesRetentionDays: DefaultMessagesRetentionDays,
	} {
		if _, err := st.EnsureDefault(ctx, key, v); err != nil {
			return err
		}
	}
	for _, key := range []string{SettingFingerprintPairing, SettingShortcuts} {
		if _, err := st.EnsureDefault(ctx, key, false); err != nil {
			return err
		}
	}
	return nil
}

// ownEndpoint are settings kept through endpoints of their own, not shown
// with the general ones: the trust in the SMTP certificate (D-217).
var ownEndpoint = map[string]bool{"smtp.trust": true, "smtp.ca_pem": true, "smtp.pin_sha256": true}

// Settings returns the global settings; only the RCON admin reads them.
// Stored values of flags this build no longer has stay unread (NFR-019).
func (s *Service) Settings(ctx context.Context, req Request) (map[string]json.RawMessage, error) {
	if req.Actor.Role != perm.RCONAdmin {
		s.deniedOn(ctx, req, "settings.read", "settings", "", "forbidden", nil)
		return nil, ErrForbidden
	}
	rows, err := s.st.Queries.ListGlobalSettings(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]json.RawMessage{}
	for _, r := range rows {
		if r.Key == SettingLogMasking || ownEndpoint[r.Key] || (strings.HasPrefix(r.Key, features.KeyPrefix) && !s.features.Known(r.Key)) {
			continue
		}
		out[r.Key] = json.RawMessage(r.Value)
	}
	return out, nil
}

// SettingsVersion is the version of the global settings, for If-Match.
func (s *Service) SettingsVersion(ctx context.Context) (int64, error) {
	return s.st.Queries.GetSettingsVersion(ctx)
}

// UpdateSettings changes global settings; only the RCON admin, only known
// keys with valid values, all or nothing (AUD-003, AUD-004). Switching
// supporters off ends the sessions of all supporters (decision W2).
func (s *Service) UpdateSettings(ctx context.Context, req Request, in map[string]json.RawMessage, version *int64) (map[string]json.RawMessage, error) {
	if req.Actor.Role != perm.RCONAdmin {
		keysTried := make([]string, 0, len(in))
		for k := range in {
			keysTried = append(keysTried, k)
		}
		s.deniedOn(ctx, req, "settings.update", "settings", "", "forbidden", map[string]any{"keys": keysTried})
		return nil, ErrForbidden
	}
	// The version is required, checked after the role and before the
	// values (403, 428, 400 as the contract says).
	if version == nil {
		return nil, ErrPreconditionRequired
	}
	values := map[string]string{}
	for k, raw := range in {
		r, ok := settingRules[k]
		if !ok {
			r, ok = modelV2Rules[k]
		}
		if !ok && s.features.Known(k) {
			r, ok = flagRule, true
		}
		if !ok {
			return nil, &InvalidError{Code: "setting.unknown", Detail: fmt.Sprintf("unknown setting %q", k), Params: map[string]any{"setting": k}}
		}
		v, err := r(raw)
		if err != nil {
			refused := &InvalidError{Code: "setting.value", Detail: fmt.Sprintf("%s must be %s", k, err), Params: map[string]any{"setting": k}}
			if bad := (*valueError)(nil); errors.As(err, &bad) {
				refused.Code = bad.code
				maps.Copy(refused.Params, bad.params)
			}
			return nil, refused
		}
		b, _ := json.Marshal(v)
		values[k] = string(b)
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	// Optimistic locking in one statement (revision 2.4 candidate 24).
	n, err := q.BumpSettingsVersion(ctx, *version)
	if err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, ErrConflict
	}
	// Compared with the settings of the version the caller read, in the
	// transaction.
	rows, err := q.ListGlobalSettings(ctx)
	if err != nil {
		return nil, err
	}
	cur := map[string]json.RawMessage{}
	for _, r := range rows {
		cur[r.Key] = json.RawMessage(r.Value)
	}
	// Switching the second factor on for everyone needs one of the caller's
	// own; checked last, so nothing is written (D-104).
	if values[auth.SettingTOTPRequired] == "true" && string(cur[auth.SettingTOTPRequired]) != "true" {
		u, err := q.GetUser(ctx, req.Actor.ID)
		if err != nil {
			return nil, err
		}
		if u.TotpEnabled == 0 {
			return nil, ErrOwnTOTPRequired
		}
	}
	changes := map[string]any{}
	for k, v := range values {
		if string(cur[k]) == v {
			continue
		}
		if err := q.SetGlobalSetting(ctx, sqlitedb.SetGlobalSettingParams{Value: v, UpdatedAt: store.Now(), Key: k}); err != nil {
			return nil, err
		}
		changes[k] = map[string]json.RawMessage{"from": cur[k], "to": json.RawMessage(v)}
	}
	if len(changes) > 0 {
		if err := s.auditOn(ctx, tx, req, "settings.update", "settings", "", changes); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	// The supporter switch changes rights live, sessions stay (D-129).
	s.perm.Invalidate()
	return s.Settings(ctx, req)
}
