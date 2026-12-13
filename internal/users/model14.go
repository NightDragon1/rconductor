// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// The rights model 1.4 (Design 9) behind the flag model.v2: an account is
// rcon_admin or member, the role on a server comes from server admins and
// assignments (ROLE-011).

// RoleMember is how the API shows every account but the RCON admin under
// the rights model 1.4 (D-147).
const RoleMember perm.Role = "member"

// placeholderRole is what users.role stores for a member until the
// migration 00027 rebuilds the table (D-147): its CHECK knows no member
// yet. It is never shown and never read as a right.
const placeholderRole = perm.Supporter

// Settings of the rights model 1.4 (ROLE-017, AUTH-012, D-146): the
// countdown before an account without assignment is deleted, and the
// validity of the link that confirms a new mail address.
const (
	SettingUnassignedRetention  = "accounts.unassigned_retention"
	DefaultUnassignedRetention  = 90 * 24 * time.Hour
	MinUnassignedRetention      = 8 * 24 * time.Hour
	SettingEmailConfirmLifetime = "email.confirm_lifetime"
	DefaultEmailConfirmLifetime = 24 * time.Hour
	MinEmailConfirmLifetime     = 10 * time.Minute
)

// modelV2Rules are the settings that exist only with the rights model 1.4;
// they join settingRules when the flag goes.
var modelV2Rules = map[string]rule{
	SettingUnassignedRetention:  durationRule(MinUnassignedRetention, 10*365*24*time.Hour),
	SettingEmailConfirmLifetime: durationRule(MinEmailConfirmLifetime, 7*24*time.Hour),
}

// EnsureModelV2Defaults stores the defaults of the settings of the rights
// model 1.4 unless they exist; the panel calls it only with the flag.
func EnsureModelV2Defaults(ctx context.Context, st *store.Store) error {
	for key, d := range map[string]time.Duration{
		SettingUnassignedRetention:  DefaultUnassignedRetention,
		SettingEmailConfirmLifetime: DefaultEmailConfirmLifetime,
	} {
		if _, err := st.EnsureDefault(ctx, key, d.String()); err != nil {
			return err
		}
	}
	return nil
}

// SetClock sets the clock of the countdown and the deadlines of the
// rights model 1.4; for the test constructor of the panel.
func (s *Service) SetClock(now func() time.Time) { s.clock = now }

// Now is the time of the service's clock.
func (s *Service) Now() time.Time {
	if s.clock != nil {
		return s.clock().UTC()
	}
	return time.Now().UTC()
}

// ModelV2 reports whether the rights model 1.4 is on.
func (s *Service) ModelV2() bool { return s.perm != nil && s.perm.ModelV2() }

// settingDuration reads a duration setting with its minimum; a broken or
// too small value gives the default (D-109).
func settingDuration(ctx context.Context, st *store.Store, log *slog.Logger, key string, def, lo time.Duration) time.Duration {
	var v string
	if err := st.GuardedSetting(ctx, log, key, &v); err == nil {
		if d, err := time.ParseDuration(v); err == nil && d >= lo {
			return d
		}
	}
	return def
}

// UnassignedRetention is the countdown of an account without assignment.
func (s *Service) UnassignedRetention(ctx context.Context) time.Duration {
	return settingDuration(ctx, s.st, s.log, SettingUnassignedRetention, DefaultUnassignedRetention, MinUnassignedRetention)
}

// EmailConfirmLifetime is the validity of a confirmation link (AUTH-012).
func EmailConfirmLifetime(ctx context.Context, st *store.Store, log *slog.Logger) time.Duration {
	return settingDuration(ctx, st, log, SettingEmailConfirmLifetime, DefaultEmailConfirmLifetime, MinEmailConfirmLifetime)
}

// present shows a user as the rights model 1.4 has it: every account but
// the RCON admin is a member (D-147).
func (s *Service) present(u User) User {
	if s.ModelV2() && u.Role != perm.RCONAdmin {
		u.Role = RoleMember
	}
	return u
}

// countdown fills DeletionAt of a member who is neither server admin nor
// has an active assignment (ROLE-017): the start of his countdown, or now
// for one the job has not seen yet, plus the retention.
func (s *Service) countdown(ctx context.Context, q *sqlitedb.Queries, u *User) error {
	if !s.ModelV2() || u.Role == perm.RCONAdmin || u.IsEmergency {
		return nil
	}
	n, err := q.UserHasRole(ctx, u.ID)
	if err != nil {
		return fmt.Errorf("countdown: %w", err)
	}
	if n > 0 {
		return nil
	}
	since := s.Now()
	if u.UnassignedSince != nil {
		since = *u.UnassignedSince
	}
	at := since.Add(s.UnassignedRetention(ctx)).UTC()
	u.DeletionAt = &at
	return nil
}

// DeleteUnassigned deletes an account whose countdown ended (ROLE-017,
// D-124), like a deletion by the RCON admin (D-106, D-028), in the name of
// the panel. since is the start of the countdown the caller read: an
// account that got an assignment or a new countdown meanwhile stays. It
// reports whether the account went.
func (s *Service) DeleteUnassigned(ctx context.Context, id, since string) (bool, error) {
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	cur, err := q.GetUnassignedSince(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if n, err := q.UserHasRole(ctx, id); err != nil || n > 0 || !cur.Valid || cur.String != since {
		return false, err
	}
	req := Request{}
	affected, owned, err := s.removeTx(ctx, tx, req, id, store.Now())
	if err != nil {
		return false, err
	}
	if _, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAdmin, TargetType: "user", TargetID: id, Action: "user.delete",
		Payload: map[string]any{"cause": "unassigned", "unassigned_since": since, "owned": owned}, Result: audit.ResultOK,
	}); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, fmt.Errorf("delete user: %w", err)
	}
	return true, s.rightsChanged(ctx, req, "user.delete", affected...)
}
