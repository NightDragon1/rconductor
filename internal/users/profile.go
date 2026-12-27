// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/auth/password"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// Limits of the optional profile fields (AUTH-009).
const (
	maxName         = 64
	maxContacts     = 8
	maxContactValue = 128
)

var contactKey = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)

// ErrWrongPassword means the current password did not match.
var ErrWrongPassword = errors.New("the current password is wrong")

// ErrTooManyTries means the current password was wrong too often: a session
// cannot guess it without limit (#161).
var ErrTooManyTries = errors.New("too many wrong passwords")

// passwordTries counts wrong current passwords per user; only signed-in
// users get here, so the table stays small.
type passwordTries struct {
	mu    sync.Mutex
	users map[string]*tryWindow
}

type tryWindow struct {
	start time.Time
	count int
}

// take counts an attempt before its result is known, so that parallel
// requests cannot pass the limit.
func (p *passwordTries) take(user string, limit int, window time.Duration, now time.Time) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.users == nil {
		p.users = map[string]*tryWindow{}
	}
	w := p.users[user]
	if w == nil || now.Sub(w.start) >= window {
		w = &tryWindow{start: now}
		p.users[user] = w
	}
	if w.count >= limit {
		return false
	}
	w.count++
	return true
}

func (p *passwordTries) reset(user string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	delete(p.users, user)
}

// OtherSessionsRevoker ends all sessions of a user but one
// (auth.Service.RevokeOtherSessions).
type OtherSessionsRevoker func(ctx context.Context, userID, keepHash, reason, requestID string) error

// Profiles lets users maintain their own profile and password.
type Profiles struct {
	users        *Service
	hasher       *password.Hasher
	revokeOthers OtherSessionsRevoker
	tries        passwordTries
	now          func() time.Time
}

// NewProfiles returns the profile service.
func NewProfiles(users *Service, h *password.Hasher, revokeOthers OtherSessionsRevoker) *Profiles {
	return &Profiles{users: users, hasher: h, revokeOthers: revokeOthers, now: time.Now}
}

// ProfileUpdate holds the changes of PATCH /me; nil fields stay. An empty
// first or last name removes it (FB-12).
type ProfileUpdate struct {
	Pseudonym *string
	FirstName *string
	LastName  *string
	Contacts  *map[string]string
	// ApproveSupporterInvites is the R2 switch; it acts only for a server
	// admin, under the rights model 1.4.
	ApproveSupporterInvites *bool
	// Language is one of Languages (NFR-007).
	Language *string
	// Email checks a change of the own address with password and code and
	// returns what writes it (D-219); nil leaves the address. It runs after
	// the other checks, and the write joins the one transaction.
	Email func() (EmailWriter, error)
}

// EmailWriter writes a checked change of the own address in tx
// (auth.EmailChange).
type EmailWriter interface {
	Write(ctx context.Context, tx *sql.Tx) error
}

// ErrPseudonymLocked refuses an own change of the username within
// accounts.username_change_interval of the last one (D-214).
var ErrPseudonymLocked = errors.New("the username was changed lately; it can change again later")

// usernameInterval is accounts.username_change_interval.
func (p *Profiles) usernameInterval(ctx context.Context) time.Duration {
	return settingDuration(ctx, p.users.st, p.users.log, SettingUsernameChangeInterval, DefaultUsernameChangeInterval, MinUsernameChangeInterval)
}

// PseudonymChange returns the last own change of the username and from
// when the next one may follow; after is nil once it may (D-214).
func (p *Profiles) PseudonymChange(ctx context.Context, userID string) (changed, after *time.Time, err error) {
	v, err := p.users.st.Queries.GetPseudonymChange(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	at, perr := time.Parse(store.TimeLayout, v)
	if perr != nil {
		// A broken entry blocks nothing.
		return nil, nil, nil //nolint:nilerr
	}
	if next := at.Add(p.usernameInterval(ctx)); p.users.Now().Before(next) {
		after = &next
	}
	return &at, after, nil
}

// UsernameInterval is accounts.username_change_interval (D-214).
func (p *Profiles) UsernameInterval(ctx context.Context) time.Duration {
	return p.usernameInterval(ctx)
}

// claimPseudonym records the own change in tx; it fails if the last one
// is within the interval, also for a parallel save (D-220).
func (p *Profiles) claimPseudonym(ctx context.Context, q *sqlitedb.Queries, userID string) error {
	now := p.users.Now()
	n, err := q.InsertPseudonymChange(ctx, sqlitedb.InsertPseudonymChangeParams{UserID: userID, ChangedAt: now.Format(store.TimeLayout)})
	if err == nil && n == 0 {
		n, err = q.RenewPseudonymChange(ctx, sqlitedb.RenewPseudonymChangeParams{
			ChangedAt: now.Format(store.TimeLayout), UserID: userID,
			ChangedAt_2: now.Add(-p.usernameInterval(ctx)).Format(store.TimeLayout),
		})
	}
	if err == nil && n == 0 {
		return ErrPseudonymLocked
	}
	return err
}

// textField is a free text of an account: its name in the English texts and
// the codes of its refusals.
type textField struct{ name, lengthCode, controlCode string }

var (
	firstNameField = textField{name: "the first name", lengthCode: "user.first_name_length", controlCode: "user.first_name_control"}
	lastNameField  = textField{name: "the last name", lengthCode: "user.last_name_length", controlCode: "user.last_name_control"}
	contactField   = textField{name: "a contact", lengthCode: "user.contact_length", controlCode: "user.contact_control"}
)

func plainText(s string, maxLen int, field textField) (string, error) {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > maxLen {
		return "", &InvalidError{Code: field.lengthCode, Detail: fmt.Sprintf("%s has at most %d characters", field.name, maxLen), Params: map[string]any{"max": maxLen}}
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", &InvalidError{Code: field.controlCode, Detail: field.name + " must not contain control characters"}
		}
	}
	return s, nil
}

// Me returns the caller's own profile.
func (p *Profiles) Me(ctx context.Context, req Request) (User, error) {
	return p.users.load(ctx, req.Actor.ID)
}

// Update changes the caller's own profile. The emergency admin keeps his
// pseudonym (AUTH-003).
func (p *Profiles) Update(ctx context.Context, req Request, up ProfileUpdate) (User, error) {
	s := p.users
	me, err := s.load(ctx, req.Actor.ID)
	if err != nil {
		return User{}, err
	}
	pseudonym, firstName, lastName, contacts := me.Pseudonym, me.FirstName, me.LastName, me.Contacts
	if up.Pseudonym != nil && *up.Pseudonym != me.Pseudonym {
		if me.IsEmergency {
			return User{}, &InvalidError{Code: "user.emergency_pseudonym", Detail: "the emergency admin keeps his pseudonym"}
		}
		if pseudonym, err = ValidPseudonym(*up.Pseudonym); err != nil {
			return User{}, err
		}
		if _, after, err := p.PseudonymChange(ctx, me.ID); err != nil {
			return User{}, err
		} else if after != nil {
			return User{}, ErrPseudonymLocked
		}
	}
	renamed := pseudonym != me.Pseudonym
	if up.FirstName != nil {
		if firstName, err = plainText(*up.FirstName, maxName, firstNameField); err != nil {
			return User{}, err
		}
	}
	if up.LastName != nil {
		if lastName, err = plainText(*up.LastName, maxName, lastNameField); err != nil {
			return User{}, err
		}
	}
	if up.Contacts != nil {
		if len(*up.Contacts) > maxContacts {
			return User{}, &InvalidError{Code: "user.contact_count", Detail: fmt.Sprintf("at most %d contacts", maxContacts), Params: map[string]any{"max": maxContacts}}
		}
		contacts = map[string]string{}
		for k, v := range *up.Contacts {
			if !contactKey.MatchString(k) {
				return User{}, &InvalidError{Code: "user.contact_name", Detail: "a contact name has 1 to 32 characters a-z, 0-9 and _"}
			}
			if contacts[k], err = plainText(v, maxContactValue, contactField); err != nil {
				return User{}, err
			}
		}
	}
	if up.Language != nil {
		if err := validLanguage(*up.Language); err != nil {
			return User{}, err
		}
	}
	b, err := json.Marshal(contacts)
	if err != nil {
		return User{}, err
	}
	// The password comes last: a save refused for another field must not
	// spend the code (D-213).
	var email EmailWriter
	if up.Email != nil {
		if email, err = up.Email(); err != nil {
			return User{}, err
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	if renamed {
		if err := p.claimPseudonym(ctx, sqlitedb.New(tx), me.ID); err != nil {
			return User{}, err
		}
	}
	if email != nil {
		if err := email.Write(ctx, tx); err != nil {
			return User{}, err
		}
	}
	if err := sqlitedb.New(tx).UpdateProfile(ctx, sqlitedb.UpdateProfileParams{
		Pseudonym: pseudonym, FirstName: nullable(firstName), LastName: nullable(lastName),
		Contacts: string(b), UpdatedAt: store.Now(), ID: me.ID,
	}); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, &InvalidError{Code: "user.pseudonym_taken", Detail: "this pseudonym is taken"}
		}
		return User{}, err
	}
	if up.ApproveSupporterInvites != nil {
		if err := sqlitedb.New(tx).SetApproveSupporterInvites(ctx, sqlitedb.SetApproveSupporterInvitesParams{
			ApproveSupporterInvites: boolInt(*up.ApproveSupporterInvites), UpdatedAt: store.Now(), ID: me.ID,
		}); err != nil {
			return User{}, err
		}
	}
	if up.Language != nil {
		if err := sqlitedb.New(tx).SetUserLanguage(ctx, sqlitedb.SetUserLanguageParams{
			Language: nullable(*up.Language), UpdatedAt: store.Now(), ID: me.ID,
		}); err != nil {
			return User{}, err
		}
	}
	// The audit names the changed fields, not their content.
	fields := []string{}
	for name, changed := range map[string]bool{"pseudonym": up.Pseudonym != nil, "first_name": up.FirstName != nil, "last_name": up.LastName != nil,
		"contacts": up.Contacts != nil, "language": up.Language != nil,
		"approve_supporter_invites": up.ApproveSupporterInvites != nil} {
		if changed {
			fields = append(fields, name)
		}
	}
	payload := map[string]any{"fields": fields}
	if renamed {
		payload["pseudonym_old"], payload["pseudonym_new"] = me.Pseudonym, pseudonym
	}
	if err := s.audit(ctx, tx, req, "profile.update", me.ID, payload); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	return s.load(ctx, me.ID)
}

// passwordLength refuses a password of the wrong length (password.Validate).
func passwordLength(err error) error {
	return &InvalidError{Code: "password.length", Detail: err.Error(), Params: map[string]any{"min": password.MinLength, "max": password.MaxLength}}
}

// ChangePassword replaces the caller's password after checking the current
// one. The old password, including the initial password of the emergency
// admin, is invalid at once (AUTH-007), and all other sessions end.
func (p *Profiles) ChangePassword(ctx context.Context, req Request, current, next string) error {
	s := p.users
	if !p.tries.take(req.Actor.ID, p.maxTries(ctx), p.triesWindow(ctx), p.now()) {
		return ErrTooManyTries
	}
	hash, err := s.st.Queries.GetPasswordHash(ctx, req.Actor.ID)
	if err != nil {
		return fmt.Errorf("load password: %w", err)
	}
	ok, err := p.hasher.Verify(ctx, hash, current)
	if err != nil {
		return err
	}
	if !ok {
		s.denied(ctx, req, "password.change", req.Actor.ID, "unauthenticated", nil)
		return ErrWrongPassword
	}
	p.tries.reset(req.Actor.ID)
	if err := password.Validate(next); err != nil {
		return passwordLength(err)
	}
	// An initial or temporary password is known to someone else (AUTH-010).
	if next == current {
		return &InvalidError{Code: "password.same", Detail: "the new password must differ from the current one"}
	}
	newHash, err := p.hasher.Hash(ctx, next)
	if err != nil {
		return err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := sqlitedb.New(tx).SetPasswordHash(ctx, sqlitedb.SetPasswordHashParams{PasswordHash: newHash, UpdatedAt: store.Now(), ID: req.Actor.ID}); err != nil {
		return err
	}
	if err := s.audit(ctx, tx, req, "password.change", req.Actor.ID, nil); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	if p.revokeOthers != nil {
		return p.revokeOthers(ctx, req.Actor.ID, req.SessionID, "password.change", req.RequestID)
	}
	return nil
}

// maxTries and triesWindow follow the login protection.
func (p *Profiles) maxTries(ctx context.Context) int {
	n := 5
	var v int
	if err := p.users.st.GuardedSetting(ctx, p.users.log, "login.max_failures", &v); err == nil && v > 0 {
		n = v
	}
	return n
}

func (p *Profiles) triesWindow(ctx context.Context) time.Duration {
	var v string
	if err := p.users.st.GuardedSetting(ctx, p.users.log, "login.lockout_duration", &v); err == nil {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Minute {
			return d
		}
	}
	return 15 * time.Minute
}

// SetAvatar stores the caller's profile picture; nil data removes it.
func (p *Profiles) SetAvatar(ctx context.Context, req Request, data []byte) error {
	s := p.users
	var img []byte
	var typ sql.NullString
	if data != nil {
		out, mediaType, err := processAvatar(ctx, data)
		if err != nil {
			return err
		}
		img, typ = out, sql.NullString{String: mediaType, Valid: true}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := sqlitedb.New(tx).SetAvatar(ctx, sqlitedb.SetAvatarParams{Avatar: img, AvatarType: typ, UpdatedAt: store.Now(), ID: req.Actor.ID}); err != nil {
		return err
	}
	action := "avatar.set"
	if data == nil {
		action = "avatar.remove"
	}
	if err := s.audit(ctx, tx, req, action, req.Actor.ID, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// Avatar returns a profile picture for the user himself, the RCON admin
// and whoever manages him (decision W4); everyone else gets ErrNotFound.
func (p *Profiles) Avatar(ctx context.Context, req Request, id string) ([]byte, string, error) {
	s := p.users
	if id != req.Actor.ID && req.Actor.Role != perm.RCONAdmin {
		ok, err := s.perm.Manages(ctx, req.Actor, id)
		if err == nil && !ok {
			// A server admin sees the picture of a candidate (ROLE-016 Rev 3).
			ok, err = s.candidateFor(ctx, req, id)
		}
		if err != nil {
			return nil, "", err
		}
		if !ok {
			return nil, "", ErrNotFound
		}
	}
	a, err := s.st.Queries.GetAvatar(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, "", ErrNotFound
	}
	if err != nil {
		return nil, "", err
	}
	return a.Avatar, a.AvatarType.String, nil
}

// tempPasswordLen gives about 119 bits, like the initial password.
const tempPasswordLen = 20

// ResetPassword sets a random temporary password for a managed user and
// returns it once for the managing user (AUTH-010). The user must change
// it at the next login, and all his sessions end. The password never goes
// to log or audit.
func (p *Profiles) ResetPassword(ctx context.Context, req Request, id string) (string, error) {
	s := p.users
	if err := s.mustManage(ctx, req, id, "password.reset"); err != nil {
		return "", err
	}
	u, err := s.load(ctx, id)
	if err != nil {
		return "", err
	}
	if u.IsEmergency {
		s.denied(ctx, req, "password.reset", id, "forbidden", nil)
		return "", ErrForbidden
	}
	pw, err := auth.RandomPassword(tempPasswordLen)
	if err != nil {
		return "", err
	}
	hash, err := p.hasher.Hash(ctx, pw)
	if err != nil {
		return "", err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback() }()
	if err := sqlitedb.New(tx).ResetPassword(ctx, sqlitedb.ResetPasswordParams{PasswordHash: hash, UpdatedAt: store.Now(), ID: id}); err != nil {
		return "", err
	}
	if err := s.audit(ctx, tx, req, "password.reset", id, nil); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	if err := s.rightsChanged(ctx, req, "password.reset", id); err != nil {
		return "", err
	}
	return pw, nil
}

// ResetSecondFactor resets the second factor of a user for whoever manages
// the user (AUTH-008), also with an address on file and without further
// input (D-050); audited, and all sessions of the user end. The emergency
// admin is reset only by RCD_EMERGENCY_ADMIN_RESET (AUTH-011).
func (p *Profiles) ResetSecondFactor(ctx context.Context, req Request, id string) error {
	s := p.users
	if err := s.mustManage(ctx, req, id, "totp.reset"); err != nil {
		return err
	}
	u, err := s.load(ctx, id)
	if err != nil {
		return err
	}
	if u.IsEmergency {
		s.denied(ctx, req, "totp.reset", id, "forbidden", nil)
		return ErrForbidden
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := sqlitedb.New(tx).ClearTOTP(ctx, sqlitedb.ClearTOTPParams{UpdatedAt: store.Now(), ID: id})
	if err != nil {
		return err
	}
	if err := s.audit(ctx, tx, req, "totp.reset", id, map[string]bool{"was_on": n > 0}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.log.Info("second factor off", logging.Event(logging.AuthTOTPDisabled), slog.String(logging.KeyRequestID, req.RequestID),
		slog.String(logging.KeyUser, u.Pseudonym), slog.String("cause", "admin_reset"))
	return s.rightsChanged(ctx, req, "totp.reset", id)
}

// nullable stores an empty name as NULL, as before.
func nullable(v string) sql.NullString {
	return sql.NullString{String: v, Valid: v != ""}
}
