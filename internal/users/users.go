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
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/features"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
	"github.com/NightDragon1/rconductor/internal/zones"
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
type InvalidError struct {
	// Code names the reason as area.reason, Params the values in the text
	// (NFR-007); Detail is the English text.
	Code   string
	Detail string
	Params map[string]any
}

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
	// candidates counts the searches "Existing user" (ROLE-016 Rev 3).
	candidates candidateLimit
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
	FirstName         string
	LastName          string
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
		ID: r.ID, Pseudonym: r.Pseudonym, Role: perm.Role(r.Role), FirstName: r.FirstName.String, LastName: r.LastName.String,
		Contacts: map[string]string{}, HasAvatar: r.HasAvatar == 1, Disabled: r.DisabledAt.Valid,
		IsEmergency: r.IsEmergency == 1,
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
	Query string    // part of pseudonym, first or last name, ignoring case
}

// List returns the users the caller manages.
func (s *Service) List(ctx context.Context, req Request, f Filter) ([]User, error) {
	var rows []sqlitedb.ListUsersRow
	managed := map[string]bool{}
	visible, err := s.listV2(ctx, req, false)
	if err != nil {
		return nil, err
	}
	for _, r := range visible {
		managed[r.ID] = true
	}
	rows = visible
	// The account holds rcon_admin or member; the other roles come from
	// the servers (D-147), so the filter takes their holders.
	hasRole := func(r sqlitedb.ListUsersRow) bool { return f.Role == "" || perm.Role(r.Role) == f.Role }
	if f.Role != "" && f.Role != perm.RCONAdmin && f.Role != RoleMember {
		holders, err := s.perm.RoleHolders(ctx, s.st.Queries, nil, f.Role)
		if err != nil {
			return nil, err
		}
		hasRole = func(r sqlitedb.ListUsersRow) bool { return slices.Contains(holders, r.ID) }
	}
	q := strings.ToLower(f.Query)
	out := []User{}
	for _, r := range rows {
		if !managed[r.ID] || !hasRole(r) {
			continue
		}
		if q != "" && !strings.Contains(strings.ToLower(r.Pseudonym), q) &&
			!strings.Contains(strings.ToLower(r.FirstName.String), q) && !strings.Contains(strings.ToLower(r.LastName.String), q) {
			continue
		}
		out = append(out, s.present(toUser(r)))
	}
	return out, nil
}

// Get returns a managed user.
func (s *Service) Get(ctx context.Context, req Request, id string) (User, error) {
	return s.getV2(ctx, req, id)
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

// mustManage rejects callers without user administration with
// ErrForbidden and targets outside the caller's scope with ErrNotFound,
// logged as perm.denied and audited (ROLE-004, ROLE-008).
func (s *Service) mustManage(ctx context.Context, req Request, target, action string) error {
	return s.mustManageV2(ctx, req, target, action)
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
	// SupportersAllowed is refused: the supporter release is set at the
	// assignment (D-130).
	SupportersAllowed *bool
	// FirstName, LastName and Email are account fields only the RCON
	// admin sets (D-141, FB-12); an empty value removes them.
	FirstName *string
	LastName  *string
	Email     *string
	// Version is the version read before, from If-Match (ROLE-019); a
	// write without it is refused (428), a stale one too (409).
	Version *int64
}

// Update changes account fields, lock state or the role of a managed
// user; the role only the RCON admin sets, and only to member (D-141).
// Locking ends the user's sessions.
func (s *Service) Update(ctx context.Context, req Request, id string, u Update) (User, error) {
	if err := s.mustManage(ctx, req, id, "user.update"); err != nil {
		return User{}, err
	}
	if _, err := s.load(ctx, id); err != nil {
		return User{}, err
	}
	var cur User
	if err := s.checkUpdate(ctx, req, id, &u); err != nil {
		return User{}, err
	}
	if u.Role != nil && req.Actor.Role != perm.RCONAdmin {
		s.denied(ctx, req, "user.update", id, "forbidden", map[string]string{"role": string(*u.Role)})
		return User{}, ErrForbidden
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
	if u.Role != nil && *u.Role != cur.Role {
		if err := q.SetUserRole(ctx, sqlitedb.SetUserRoleParams{Role: string(*u.Role), UpdatedAt: now, ID: id}); err != nil {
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
	if locked, lock := changes["disabled"]; lock && locked == true {
		err = s.rightsChanged(ctx, req, "user.update", id)
	} else {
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
	// The counts of the last hour have no use for a removed user (MSG-001, MSG-003).
	if err := q.DeleteUserMessageSends(ctx, id); err != nil {
		return nil, nil, err
	}
	if err := q.DeleteUserCommentSends(ctx, id); err != nil {
		return nil, nil, err
	}
	// Lists belong to an area, not to the person who made them (M-9).
	if err := q.DeleteUserAssignments(ctx, id); err != nil {
		return nil, nil, err
	}
	// His unused invitations go with him, as if withdrawn (D-106).
	invites, err := q.DeleteUserOpenInvites(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	// A deleted server admin leaves his servers as by Leave: co-admins
	// inherit his zones, a zone without admin is kept (M-2, M-6 a).
	admin, err := q.ListServerAdminServerIDs(ctx, id)
	if err != nil {
		return nil, nil, err
	}
	if len(admin) > 0 {
		if err := s.zones.LeaveServerAdmin(ctx, tx, zones.Actor{UserID: id, Role: string(RoleMember),
			SessionID: req.SessionID, RequestID: req.RequestID}, admin); err != nil {
			return nil, nil, err
		}
	}
	owned := map[string]any{}
	if len(invites) > 0 {
		owned["invites"] = invites
	}
	return []string{id}, owned, nil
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
	if (u.FirstName != nil || u.LastName != nil || u.Email != nil) && req.Actor.Role != perm.RCONAdmin {
		s.denied(ctx, req, "user.update", id, "forbidden", map[string]bool{"account_fields": true})
		return ErrForbidden
	}
	if u.SupportersAllowed != nil {
		return &InvalidError{Code: "user.supporter_release", Detail: "the supporter release is set at the assignment"}
	}
	if u.Role != nil {
		// Nobody makes an equal role (ROLE-008): no promotion to RCON admin.
		if *u.Role == perm.RCONAdmin {
			s.denied(ctx, req, "user.update", id, "forbidden", map[string]string{"role": string(*u.Role)})
			return ErrForbidden
		}
		if *u.Role != RoleMember {
			return &InvalidError{Code: "user.role", Detail: "role must be member"}
		}
		r, err := s.st.Queries.GetUser(ctx, id)
		if err != nil {
			return ErrNotFound
		}
		if perm.Role(r.Role) == perm.RCONAdmin {
			m := RoleMember
			u.Role = &m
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
	for _, f := range []struct {
		v     **string
		field textField
	}{{&u.FirstName, firstNameField}, {&u.LastName, lastNameField}} {
		if *f.v == nil {
			continue
		}
		v, err := plainText(**f.v, maxName, f.field)
		if err != nil {
			return err
		}
		*f.v = &v
	}
	if u.Email != nil {
		v := strings.TrimSpace(*u.Email)
		if v != "" || *u.Email != "" {
			a, err := mail.ParseAddress(v)
			if len(v) > 254 || err != nil || a.Name != "" || a.Address != v || strings.ContainsFunc(*u.Email, unicode.IsControl) {
				return &InvalidError{Code: "user.email", Detail: "email must be one plain address"}
			}
		}
		u.Email = &v
	}
	return nil
}

// updateAccountFields writes first and last name and mail address of a user in the
// transaction of Update and notes them in changes; the address itself
// stays out of the audit (AUTH-008).
func (s *Service) updateAccountFields(ctx context.Context, q *sqlitedb.Queries, id string, cur User, u Update, now string, changes map[string]any) error {
	first, last := cur.FirstName, cur.LastName
	if u.FirstName != nil {
		first = *u.FirstName
	}
	if u.LastName != nil {
		last = *u.LastName
	}
	if first != cur.FirstName || last != cur.LastName {
		if err := q.SetUserNames(ctx, sqlitedb.SetUserNamesParams{FirstName: nullable(first), LastName: nullable(last), UpdatedAt: now, ID: id}); err != nil {
			return err
		}
		if first != cur.FirstName {
			changes["first_name"] = true
		}
		if last != cur.LastName {
			changes["last_name"] = true
		}
	}
	if u.Email != nil {
		if err := q.SetUserEmailByAdmin(ctx, sqlitedb.SetUserEmailByAdminParams{Email: *u.Email, UpdatedAt: now, ID: id}); err != nil {
			return err
		}
		changes["email"] = map[string]bool{"set": *u.Email != ""}
	}
	return nil
}

// maxNameLen bounds names of lists.
const maxNameLen = 64

func validName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > maxNameLen {
		return "", &InvalidError{Code: "list.name_length", Detail: fmt.Sprintf("a name has 1 to %d characters", maxNameLen), Params: map[string]any{"max": maxNameLen}}
	}
	return name, nil
}

func keys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
