// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package users is the administration of users and their assignments
// (AUTH-001, AUTH-002, ROLE-003, ROLE-004, ROLE-008). Every decision about
// who may change what comes from the permission module.
package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/mail"
	"strings"
	"time"
	"unicode"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/features"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

var (
	// ErrNotFound means the user does not exist or is outside the
	// caller's scope; both look the same (Design 3.1).
	ErrNotFound = errors.New("not found")
	// ErrForbidden means the caller may see the user but not make this
	// change, for example raise a role to his own level.
	ErrForbidden = errors.New("not allowed")
	// ErrConflict means the object changed since the caller read it
	// (revision 2.4 candidate 24).
	ErrConflict = errors.New("changed by someone else")
	// ErrOwnTOTPRequired refuses requiring the second factor for everyone
	// while the caller has none of their own (D-104).
	ErrOwnTOTPRequired = errors.New("set up your own second factor first")
	// ErrPreconditionRequired means a versioned write named no version.
	ErrPreconditionRequired = errors.New("the version read before is required")
)

// InvalidError is a request that breaks a rule of the data.
type InvalidError struct{ Detail string }

func (e *InvalidError) Error() string { return e.Detail }

// Request identifies the caller of an administration request.
type Request struct {
	Actor      perm.Actor
	Pseudonym  string
	SessionRef string
	SessionID  string // session hash for the audit
	RequestID  string
	// BatchID ties the runs of one multi-server command together (CMD-010,
	// D-069); empty for everything else. The panel makes it.
	BatchID string
}

// SessionRevoker ends the sessions of a user (auth.Service.RevokeUser).
type SessionRevoker func(ctx context.Context, userID, reason, requestID string) error

// Service administers users.
type Service struct {
	st     *store.Store
	perm   *perm.Checker
	log    *slog.Logger
	revoke SessionRevoker
	// features are the flags whose settings keys the RCON admin may
	// change (NFR-019).
	features *features.Set
	// beforeTx runs between the checks before a write and its transaction;
	// tests only, to change the state in that window (nil in the panel).
	beforeTx func()
	// clock is the time of the countdown and of other deadlines of the
	// rights model 1.4; nil means time.Now (tests set a test clock).
	clock func() time.Time
	// zones is the structure of the rights model 1.4 (Design 9.8).
	zones Structure
}

// NewService returns the user administration.
func NewService(st *store.Store, c *perm.Checker, log *slog.Logger, revoke SessionRevoker) *Service {
	return &Service{st: st, perm: c, log: log, revoke: revoke}
}

// UseFeatures sets the feature flags whose keys UpdateSettings accepts.
func (s *Service) UseFeatures(f *features.Set) { s.features = f }

// User is a user as shown to someone who manages him (decision W4).
type User struct {
	ID                string
	Pseudonym         string
	Role              perm.Role
	RealName          string
	Contacts          map[string]string
	HasAvatar         bool
	Disabled          bool
	IsEmergency       bool
	SupportersAllowed bool
	CreatedAt         time.Time
	LastLoginAt       *time.Time
	// TOTPEnabled and EmailSet are what managers see of the second factor
	// and of the address, never the address itself (AUTH-008).
	TOTPEnabled bool
	EmailSet    bool
	// Version is raised by every change of a manager (ROLE-019).
	Version int64
	// UnassignedSince starts the countdown of an account without
	// assignment (ROLE-017); DeletionAt is its end, set by load under the
	// rights model 1.4 only.
	UnassignedSince *time.Time
	DeletionAt      *time.Time
	// ApproveSupporterInvites is the R2 switch of a server admin.
	ApproveSupporterInvites bool
}

func toUser(r sqlitedb.ListUsersRow) User {
	u := User{
		ID: r.ID, Pseudonym: r.Pseudonym, Role: perm.Role(r.Role), RealName: r.RealName.String,
		Contacts: map[string]string{}, HasAvatar: r.HasAvatar == 1, Disabled: r.DisabledAt.Valid,
		IsEmergency: r.IsEmergency == 1, SupportersAllowed: r.SupportersAllowed == 1,
		TOTPEnabled: r.TotpEnabled == 1, EmailSet: r.EmailSet == 1,
		Version: r.Version, ApproveSupporterInvites: r.ApproveSupporterInvites == 1,
	}
	if r.UnassignedSince.Valid {
		if t, err := time.Parse(store.TimeLayout, r.UnassignedSince.String); err == nil {
			u.UnassignedSince = &t
		}
	}
	_ = json.Unmarshal([]byte(r.Contacts), &u.Contacts)
	u.CreatedAt, _ = time.Parse(store.TimeLayout, r.CreatedAt)
	if r.LastLoginAt.Valid {
		if t, err := time.Parse(store.TimeLayout, r.LastLoginAt.String); err == nil {
			u.LastLoginAt = &t
		}
	}
	return u
}

// Filter narrows List.
type Filter struct {
	Role  perm.Role // empty: all
	Query string    // part of pseudonym or real name, ignoring case
}

// List returns the users the caller manages.
func (s *Service) List(ctx context.Context, req Request, f Filter) ([]User, error) {
	var rows []sqlitedb.ListUsersRow
	managed := map[string]bool{}
	if s.ModelV2() && s.zones != nil {
		visible, err := s.listV2(ctx, req, false)
		if err != nil {
			return nil, err
		}
		for _, r := range visible {
			managed[r.ID] = true
		}
		rows = visible
	} else {
		if err := s.mayManageUsers(ctx, req, "user.list"); err != nil {
			return nil, err
		}
		var err error
		if managed, err = s.perm.Managed(ctx, req.Actor); err != nil {
			return nil, err
		}
		if rows, err = s.st.Queries.ListUsers(ctx); err != nil {
			return nil, fmt.Errorf("list users: %w", err)
		}
	}
	q := strings.ToLower(f.Query)
	out := []User{}
	for _, r := range rows {
		if !managed[r.ID] || (f.Role != "" && perm.Role(r.Role) != f.Role) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Pseudonym), q) && !strings.Contains(strings.ToLower(r.RealName.String), q) {
			continue
		}
		out = append(out, s.present(toUser(r)))
	}
	return out, nil
}

// Get returns a managed user.
func (s *Service) Get(ctx context.Context, req Request, id string) (User, error) {
	if s.ModelV2() && s.zones != nil {
		return s.getV2(ctx, req, id)
	}
	if err := s.mustManage(ctx, req, id, "user.read"); err != nil {
		return User{}, err
	}
	return s.load(ctx, id)
}

func (s *Service) load(ctx context.Context, id string) (User, error) {
	return s.loadQ(ctx, s.st.Queries, id)
}

// loadQ is load read through q, such as the queries of a transaction.
func (s *Service) loadQ(ctx context.Context, q *sqlitedb.Queries, id string) (User, error) {
	r, err := q.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrNotFound
	}
	if err != nil {
		return User{}, fmt.Errorf("load user: %w", err)
	}
	u := s.present(toUser(sqlitedb.ListUsersRow(r)))
	if err := s.countdown(ctx, q, &u); err != nil {
		return User{}, err
	}
	return u, nil
}

// managedTx tells whether the caller still manages target, read through
// the queries of the writing transaction (Design 3.6).
func (s *Service) managedTx(ctx context.Context, q *sqlitedb.Queries, req Request, target string) (bool, error) {
	m, err := s.perm.ManagedTx(ctx, q, req.Actor)
	return m[target], err
}

// mayManageUsers rejects callers without user administration with
// ErrForbidden, logged as perm.denied and audited (Design 2.2, 3.6).
func (s *Service) mayManageUsers(ctx context.Context, req Request, action string) error {
	ok, err := s.perm.MayManageUsers(ctx, req.Actor)
	if err != nil {
		return err
	}
	if !ok {
		s.deniedOn(ctx, req, action, "user", "", "forbidden", nil)
		return ErrForbidden
	}
	return nil
}

// mustManage rejects callers without user administration with
// ErrForbidden and targets outside the caller's scope with ErrNotFound,
// logged as perm.denied and audited (ROLE-004, ROLE-008).
func (s *Service) mustManage(ctx context.Context, req Request, target, action string) error {
	if s.ModelV2() && s.zones != nil {
		return s.mustManageV2(ctx, req, target, action)
	}
	if err := s.mayManageUsers(ctx, req, action); err != nil {
		return err
	}
	ok, err := s.perm.Manages(ctx, req.Actor, target)
	if err != nil {
		return err
	}
	if !ok {
		s.denied(ctx, req, action, target, "not_found", nil)
		return ErrNotFound
	}
	return nil
}

func (s *Service) denied(ctx context.Context, req Request, action, target, reason string, payload any) {
	s.deniedOn(ctx, req, action, "user", target, reason, payload)
}

// deniedOn logs perm.denied and audits a refused action on any object.
func (s *Service) deniedOn(ctx context.Context, req Request, action, targetType, target, reason string, payload any) {
	perm.LogDenied(s.log, perm.Denial{
		RequestID: req.RequestID, SessionRef: req.SessionRef, User: req.Pseudonym,
		Role: req.Actor.Role, Reason: reason, Action: action,
	})
	if _, err := audit.Write(ctx, s.st.DB, audit.Entry{
		Kind: audit.KindAdmin, ActorID: req.Actor.ID, ActorRole: string(req.Actor.Role), SessionID: req.SessionID,
		TargetType: targetType, TargetID: target, Action: action, Payload: payload,
		Result: audit.ResultDenied, Reason: reason,
	}); err != nil {
		s.log.Error("audit entry not written", slog.String("action", action), slog.Any("err", err))
	}
}

// Update holds the changes of a PATCH; nil fields stay.
type Update struct {
	Role     *perm.Role
	Disabled *bool
	// SupportersAllowed releases supporters for a moderator; only a server
	// admin or the RCON admin sets it (ROLE-006).
	SupportersAllowed *bool
	// RealName and Email are account fields only the RCON admin sets
	// (D-141); an empty value removes them.
	RealName *string
	Email    *string
	// Version is the version read before, from If-Match (ROLE-019); a
	// write without it is refused (428), a stale one too (409).
	Version *int64
}

// Update changes role or lock state of a managed user. A new role must
// stay below the caller's (ROLE-008); it drops the assignments of the old
// role. Locking ends the user's sessions.
func (s *Service) Update(ctx context.Context, req Request, id string, u Update) (User, error) {
	if err := s.mustManage(ctx, req, id, "user.update"); err != nil {
		return User{}, err
	}
	cur, err := s.load(ctx, id)
	if err != nil {
		return User{}, err
	}
	if err := s.checkUpdate(ctx, req, id, &u); err != nil {
		return User{}, err
	}
	if u.Role != nil && (!u.Role.Valid() || !req.Actor.Role.Above(*u.Role)) {
		s.denied(ctx, req, "user.update", id, "forbidden", map[string]string{"role": string(*u.Role)})
		return User{}, ErrForbidden
	}

	affected := []string{id}
	if u.SupportersAllowed != nil && *u.SupportersAllowed != cur.SupportersAllowed {
		if cur.Role != perm.Moderator || (req.Actor.Role != perm.ServerAdmin && req.Actor.Role != perm.RCONAdmin) {
			s.denied(ctx, req, "user.update", id, "forbidden", map[string]bool{"supporters_allowed": *u.SupportersAllowed})
			return User{}, ErrForbidden
		}
	}

	if err := checkValues(&u); err != nil {
		return User{}, err
	}
	changes := map[string]any{}
	if s.beforeTx != nil {
		s.beforeTx()
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	now := store.Now()
	// Managed and the user as they are inside the lock: a change of role,
	// lock or invitation in between decides, not the state read before.
	if ok, err := s.managedTx(ctx, q, req, id); err != nil {
		return User{}, err
	} else if !ok {
		_ = tx.Rollback()
		s.denied(ctx, req, "user.update", id, "not_found", nil)
		return User{}, ErrNotFound
	}
	if cur, err = s.loadQ(ctx, q, id); err != nil {
		return User{}, err
	}
	// The version decides inside the lock: a change since the read gives
	// 409 and writes nothing (ROLE-019).
	if u.Version != nil {
		if v, err := q.GetUserVersion(ctx, id); err != nil {
			return User{}, err
		} else if v != *u.Version {
			return User{}, ErrConflict
		}
	}
	if err := s.updateAccountFields(ctx, q, id, cur, u, now, changes); err != nil {
		return User{}, err
	}
	if u.SupportersAllowed != nil && *u.SupportersAllowed != cur.SupportersAllowed && cur.Role != perm.Moderator {
		_ = tx.Rollback()
		s.denied(ctx, req, "user.update", id, "forbidden", map[string]bool{"supporters_allowed": *u.SupportersAllowed})
		return User{}, ErrForbidden
	}
	// A moderator whose supporters lose what he passed on (the switch, a
	// new role, a lock): their sessions end too, read in the transaction
	// before the grants go (ROLE-006, AUTH-006).
	if cur.Role == perm.Moderator && ((u.SupportersAllowed != nil && *u.SupportersAllowed != cur.SupportersAllowed) ||
		(u.Role != nil && *u.Role != cur.Role) || (u.Disabled != nil && *u.Disabled && !cur.Disabled)) {
		sups, err := q.ListSupportersOfModerator(ctx, id)
		if err != nil {
			return User{}, err
		}
		affected = append(affected, sups...)
	}
	if u.SupportersAllowed != nil && *u.SupportersAllowed != cur.SupportersAllowed {
		v := int64(0)
		if *u.SupportersAllowed {
			v = 1
		}
		if err := q.SetSupportersAllowed(ctx, sqlitedb.SetSupportersAllowedParams{SupportersAllowed: v, UpdatedAt: now, ID: id}); err != nil {
			return User{}, err
		}
		changes["supporters_allowed"] = *u.SupportersAllowed
	}
	if u.Role != nil && *u.Role != cur.Role {
		if err := q.SetUserRole(ctx, sqlitedb.SetUserRoleParams{Role: string(*u.Role), UpdatedAt: now, ID: id}); err != nil {
			return User{}, err
		}
		if err := clearAssignments(ctx, q, id); err != nil {
			return User{}, err
		}
		changes["role"] = map[string]string{"from": string(cur.Role), "to": string(*u.Role)}
	}
	if u.Disabled != nil && *u.Disabled != cur.Disabled {
		at := sql.NullString{String: now, Valid: *u.Disabled}
		if err := q.SetUserDisabled(ctx, sqlitedb.SetUserDisabledParams{DisabledAt: at, UpdatedAt: now, ID: id}); err != nil {
			return User{}, err
		}
		changes["disabled"] = *u.Disabled
	}
	if len(changes) == 0 {
		return cur, nil
	}
	if err := s.audit(ctx, tx, req, "user.update", id, changes); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, fmt.Errorf("update user: %w", err)
	}
	// Account fields change no rights; under the model 1.4 only a lock
	// ends sessions (D-129).
	_, role := changes["role"]
	_, sups := changes["supporters_allowed"]
	locked, lock := changes["disabled"]
	switch {
	case s.ModelV2() && lock && locked == true:
		err = s.rightsChanged(ctx, req, "user.update", id)
	case !s.ModelV2() && (role || sups || lock):
		err = s.rightsChanged(ctx, req, "user.update", affected...)
	default:
		s.perm.Invalidate()
	}
	if err != nil {
		return User{}, err
	}
	return s.load(ctx, id)
}

// Delete soft-deletes a managed user and ends his sessions. The record
// stays for the audit trail until the retention period ends (D-028).
func (s *Service) Delete(ctx context.Context, req Request, id string) error {
	if err := s.mustManage(ctx, req, id, "user.delete"); err != nil {
		return err
	}
	if s.beforeTx != nil {
		s.beforeTx()
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	now := store.Now()
	if ok, err := s.managedTx(ctx, q, req, id); err != nil {
		return err
	} else if !ok {
		_ = tx.Rollback()
		s.denied(ctx, req, "user.delete", id, "not_found", nil)
		return ErrNotFound
	}
	affected, owned, err := s.removeTx(ctx, tx, req, id, now)
	if err != nil {
		return err
	}
	if err := s.audit(ctx, tx, req, "user.delete", id, owned); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delete user: %w", err)
	}
	return s.rightsChanged(ctx, req, "user.delete", affected...)
}

// removeTx soft-deletes a user in tx with what hangs on him and returns
// the users whose sessions end and what was deleted with him (D-106).
func (s *Service) removeTx(ctx context.Context, tx *sql.Tx, req Request, id, now string) ([]string, map[string]any, error) {
	q := sqlitedb.New(tx)
	// Deleted meanwhile by another call: as for an unknown user (D-106).
	n, err := q.SoftDeleteUser(ctx, sqlitedb.SoftDeleteUserParams{DeletedAt: sql.NullString{String: now, Valid: true}, UpdatedAt: now, ID: id})
	if err != nil {
		return nil, nil, err
	}
	if n == 0 {
		return nil, nil, ErrNotFound
	}
	// The supporters of a moderator lose what he passed on: their sessions
	// end too (ROLE-006, AUTH-006).
	supporters, err := q.ListSupportersOfModerator(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if err := clearAssignments(ctx, q, id); err != nil {
		return nil, nil, err
	}
	// The counts of the last hour have no use for a removed user (MSG-001, MSG-003).
	if err := q.DeleteUserMessageSends(ctx, id); err != nil {
		return nil, nil, err
	}
	if err := q.DeleteUserCommentSends(ctx, id); err != nil {
		return nil, nil, err
	}
	if s.ModelV2() {
		// Lists belong to an area, not to the person who made them (M-9).
		if err := q.DeleteUserAssignments(ctx, id); err != nil {
			return nil, nil, err
		}
		return append([]string{id}, supporters...), map[string]any{}, nil
	}
	owned, members, err := deleteOwned(ctx, tx, req, id, now)
	if err != nil {
		return nil, nil, err
	}
	return append(append([]string{id}, members...), supporters...), owned, nil
}

// EndSessions ends all sessions of a managed user (AUTH-006, revision 2.4
// candidate 21); the revoker logs auth.session.revoked and closes his
// sockets.
func (s *Service) EndSessions(ctx context.Context, req Request, id string) error {
	if err := s.mustManage(ctx, req, id, "user.sessions.end"); err != nil {
		return err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := s.audit(ctx, tx, req, "user.sessions.end", id, nil); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("end sessions: %w", err)
	}
	if s.revoke == nil {
		return nil
	}
	return s.revoke(ctx, id, "user.sessions.end", req.RequestID)
}

func clearAssignments(ctx context.Context, q *sqlitedb.Queries, id string) error {
	grants := func(ctx context.Context, id string) error {
		return q.DeleteUserGrants(ctx, sql.NullString{String: id, Valid: true})
	}
	for _, f := range []func(context.Context, string) error{
		q.DeleteUserScopes, q.DeleteUserMemberships, grants, q.DeleteUserSupporterGrants,
	} {
		if err := f(ctx, id); err != nil {
			return fmt.Errorf("remove assignments: %w", err)
		}
	}
	return nil
}

func (s *Service) audit(ctx context.Context, tx *sql.Tx, req Request, action, target string, payload any) error {
	return s.auditOn(ctx, tx, req, action, "user", target, payload)
}

// auditOn writes the audit entry of a successful change inside tx.
func (s *Service) auditOn(ctx context.Context, tx *sql.Tx, req Request, action, targetType, target string, payload any) error {
	_, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAdmin, ActorID: req.Actor.ID, ActorRole: string(req.Actor.Role), SessionID: req.SessionID,
		TargetType: targetType, TargetID: target, Action: action, Payload: payload, Result: audit.ResultOK,
	})
	return err
}

// rightsChanged drops cached rights and ends the sessions of the affected
// users, because their rights changed (AUTH-006, decision W2).
func (s *Service) rightsChanged(ctx context.Context, req Request, cause string, userIDs ...string) error {
	s.perm.Invalidate()
	if s.revoke == nil {
		return nil
	}
	for _, id := range userIDs {
		if err := s.revoke(ctx, id, cause, req.RequestID); err != nil {
			return err
		}
	}
	return nil
}

// checkUpdate checks what the rights model 1.4 adds to a change of a
// user, after the check of scope: account fields only for the RCON admin
// (D-141); under the model 1.4 the role is rcon_admin or member, and the
// supporter release lives at the assignment (D-130).
func (s *Service) checkUpdate(ctx context.Context, req Request, id string, u *Update) error {
	if (u.RealName != nil || u.Email != nil) && req.Actor.Role != perm.RCONAdmin {
		s.denied(ctx, req, "user.update", id, "forbidden", map[string]bool{"account_fields": true})
		return ErrForbidden
	}
	if !s.ModelV2() {
		return nil
	}
	if u.SupportersAllowed != nil {
		return &InvalidError{Detail: "the supporter release is set at the assignment"}
	}
	if u.Role != nil {
		if *u.Role != RoleMember {
			return &InvalidError{Detail: "role must be member"}
		}
		r, err := s.st.Queries.GetUser(ctx, id)
		if err != nil {
			return ErrNotFound
		}
		if perm.Role(r.Role) == perm.RCONAdmin {
			ph := placeholderRole
			u.Role = &ph
		} else {
			u.Role = nil
		}
	}
	return nil
}

// checkValues checks the version (428) and the account fields (422) of a
// change, after role and scope.
func checkValues(u *Update) error {
	if u.Version == nil {
		return ErrPreconditionRequired
	}
	if u.RealName != nil {
		v, err := plainText(*u.RealName, maxRealName, "the real name")
		if err != nil {
			return err
		}
		u.RealName = &v
	}
	if u.Email != nil {
		v := strings.TrimSpace(*u.Email)
		if v != "" || *u.Email != "" {
			a, err := mail.ParseAddress(v)
			if len(v) > 254 || err != nil || a.Name != "" || a.Address != v || strings.ContainsFunc(*u.Email, unicode.IsControl) {
				return &InvalidError{Detail: "email must be one plain address"}
			}
		}
		u.Email = &v
	}
	return nil
}

// updateAccountFields writes real name and mail address of a user in the
// transaction of Update and notes them in changes; the address itself
// stays out of the audit (AUTH-008).
func (s *Service) updateAccountFields(ctx context.Context, q *sqlitedb.Queries, id string, cur User, u Update, now string, changes map[string]any) error {
	if u.RealName != nil && *u.RealName != cur.RealName {
		if err := q.SetUserRealName(ctx, sqlitedb.SetUserRealNameParams{RealName: sql.NullString{String: *u.RealName, Valid: *u.RealName != ""}, UpdatedAt: now, ID: id}); err != nil {
			return err
		}
		changes["real_name"] = true
	}
	if u.Email != nil {
		if err := q.SetUserEmailByAdmin(ctx, sqlitedb.SetUserEmailByAdminParams{Email: *u.Email, UpdatedAt: now, ID: id}); err != nil {
			return err
		}
		changes["email"] = map[string]bool{"set": *u.Email != ""}
	}
	return nil
}
