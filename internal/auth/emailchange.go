// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package auth

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// The change of the own address in RC2 (AUTH-012): the link is confirmed
// without a session on the public page (D-211, D-218), sent again or
// canceled from the profile (D-215, D-221), and saved together with the
// other profile fields (D-219).

// ErrNoPendingEmail means no address waits for its link.
var ErrNoPendingEmail = errors.New("no address waits for its link")

// ConfirmGoneError answers every link that can't be used anymore: unknown,
// used, replaced or expired. ExpiredAt is set only for a known token that
// expired (D-218).
type ConfirmGoneError struct{ ExpiredAt *time.Time }

func (e *ConfirmGoneError) Error() string { return "the link can't be used anymore" }

// EmailConfirmation is what a valid link confirms.
type EmailConfirmation struct {
	Email     string
	Pseudonym string
	ExpiresAt time.Time
}

// The confirmation mail is plain text without tracking, fixed but for the
// account, the link and its validity (D-215). The token is in the fragment
// of the link and never logged.
const (
	confirmSubject = "Confirm your email address for RCONductor"
	confirmBody    = "Someone asked to use this address for the RCONductor account %s.\r\n\r\n" +
		"To confirm it, open this link:\r\n\r\n%s\r\n\r\n" +
		"The link is valid until %s and works once. A newer request replaces it.\r\n\r\n" +
		"If you did not ask for this, ignore this mail. Nothing changes without your confirmation.\r\n"
)

// confirmMail is the body of the mail for the account with the link,
// valid until the time in the panel's time zone.
func (ec *EmailConfirm) confirmMail(account, link string, until time.Time) string {
	zone := ec.Zone
	if zone == nil {
		zone = time.Local
	}
	at := until.In(zone)
	return fmt.Sprintf(confirmBody, account, link, at.Format("2 January 2006, 15:04")+" ("+at.Format("MST")+")")
}

// EmailChange is a checked change of the own address: built by
// CheckEmail, written by Write inside the caller's transaction, mailed by
// Send after the commit.
type EmailChange struct {
	s       *Service
	p       Principal
	email   string
	pending bool
	token   string
	created time.Time
	expires time.Time
	// prev is the pending change before, restored if the mail fails.
	prev *sqlitedb.GetEmailChangeOfUserRow
	// step is the code step to spend in Write (F-179); 0 without a code.
	step int64
	// Account is the username the mail names; the caller sets the new
	// one if the same save changes it.
	Account string
}

// Pending reports whether the address waits for its link.
func (e *EmailChange) Pending() bool { return e.pending }

// CheckEmail checks a new own address and confirms the change with the
// password and, with the second factor on, the code (AUTH-008). With SMTP
// set up a non-empty address will wait for its link (AUTH-012).
func (s *Service) CheckEmail(ctx context.Context, p Principal, c Client, email, pw, code string) (*EmailChange, error) {
	email = strings.TrimSpace(email)
	if email != "" {
		a, err := mail.ParseAddress(email)
		if len(email) > maxEmail || hasControl(email) || err != nil || a.Name != "" || a.Address != email {
			return nil, ErrInvalidEmail
		}
	}
	// The code is spent in Write, inside the save: a save refused for
	// another field keeps it (D-231, F-179).
	_, step, err := s.confirmSelfStep(ctx, p, c, pw, code, false)
	if err != nil {
		return nil, err
	}
	e := &EmailChange{s: s, p: p, email: email, Account: p.Pseudonym, step: step}
	ec := s.sf.cfg.EmailConfirm
	if ec == nil || email == "" || !ec.Configured(ctx) {
		return e, nil
	}
	token, err := newConfirmToken()
	if err != nil {
		return nil, err
	}
	e.pending, e.token, e.created = true, token, ec.Now().UTC()
	e.expires = e.created.Add(ec.Lifetime(ctx))
	return e, nil
}

func newConfirmToken() (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

// Write stores the change in tx with its audit entry: a pending address
// replaces the link before; a direct one ends a pending change.
func (e *EmailChange) Write(ctx context.Context, tx *sql.Tx) error {
	q := sqlitedb.New(tx)
	if e.step > 0 {
		n, err := q.UseTOTPStep(ctx, sqlitedb.UseTOTPStepParams{Step: e.step, ID: e.p.UserID})
		if err != nil {
			return err
		}
		if n != 1 {
			// Spent by a parallel save meanwhile.
			return ErrCodeUsed
		}
	}
	action, payload := "profile.email", any(map[string]bool{"set": e.email != ""})
	if e.pending {
		if prev, err := q.GetEmailChangeOfUser(ctx, e.p.UserID); err == nil {
			e.prev = &prev
		} else if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if err := q.UpsertEmailChange(ctx, sqlitedb.UpsertEmailChangeParams{
			UserID: e.p.UserID, NewEmail: e.email, TokenHash: HashToken(e.token),
			CreatedAt: e.created.Format(store.TimeLayout), ExpiresAt: e.expires.Format(store.TimeLayout),
		}); err != nil {
			return err
		}
		action, payload = "profile.email.requested", nil
	} else {
		if err := q.SetEmail(ctx, sqlitedb.SetEmailParams{Email: e.email, UpdatedAt: store.Now(), ID: e.p.UserID}); err != nil {
			return err
		}
		if _, err := q.CancelEmailChange(ctx, e.p.UserID); err != nil {
			return err
		}
	}
	_, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAuth, ActorID: e.p.UserID, ActorRole: e.p.Role, SessionID: e.p.SessionHash,
		TargetType: "user", TargetID: e.p.UserID, Action: action, Result: audit.ResultOK, Payload: payload,
	})
	return err
}

// Send mails the link of a pending change to linkBase after the commit.
// If the mail fails, the link before comes back, or none (FB-8): a link
// that never went out must not replace one that did.
func (e *EmailChange) Send(ctx context.Context, linkBase string) error {
	if !e.pending {
		return nil
	}
	return e.s.sendLink(ctx, e.p.UserID, e.email, e.Account, e.token, e.expires, linkBase, e.prev)
}

func (s *Service) sendLink(ctx context.Context, userID, email, account, token string, expires time.Time, linkBase string, prev *sqlitedb.GetEmailChangeOfUserRow) error {
	ec := s.sf.cfg.EmailConfirm
	link := strings.TrimRight(linkBase, "/") + "/confirm-email#" + token
	category := ec.Send(ctx, email, confirmSubject, ec.confirmMail(account, link, expires))
	if category == "" {
		return nil
	}
	q := s.st.Queries
	var err error
	if prev != nil {
		_, err = q.ReplaceEmailChange(ctx, sqlitedb.ReplaceEmailChangeParams{
			NewEmail: prev.NewEmail, TokenHash: prev.TokenHash, CreatedAt: prev.CreatedAt, ExpiresAt: prev.ExpiresAt,
			UserID: userID, OldTokenHash: HashToken(token),
		})
	} else {
		_, err = q.DropEmailChangeToken(ctx, sqlitedb.DropEmailChangeTokenParams{UserID: userID, TokenHash: HashToken(token)})
	}
	return errors.Join(fmt.Errorf("%w: %s", ErrMailFailed, category), err)
}

// RequestEmail changes the own address alone (PUT /me/email): with SMTP
// set up a new address waits for its link to linkBase, pending is then
// true and the old address stays. Removing the address needs no link.
func (s *Service) RequestEmail(ctx context.Context, p Principal, c Client, email, pw, code, linkBase string) (pending bool, err error) {
	e, err := s.CheckEmail(ctx, p, c, email, pw, code)
	if err != nil {
		return false, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer func() { _ = tx.Rollback() }()
	if err := e.Write(ctx, tx); err != nil {
		return false, err
	}
	if err := tx.Commit(); err != nil {
		return false, err
	}
	return e.pending, e.Send(ctx, linkBase)
}

// PendingEmail returns the address of the user that waits for its link.
func (s *Service) PendingEmail(ctx context.Context, userID string) (email string, expires time.Time, err error) {
	r, err := s.st.Queries.GetEmailChangeOfUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", time.Time{}, nil
	}
	if err != nil {
		return "", time.Time{}, err
	}
	expires, _ = time.Parse(store.TimeLayout, r.ExpiresAt)
	return r.NewEmail, expires, nil
}

// limitConfirm holds one failed public call of the client (D-218,
// D-261); refused, it is a LockedError with the wait. The call counts only
// if it fails as gone (unknown, expired or used token): keep gives it back
// for any other end, so a valid link never counts.
func (s *Service) limitConfirm(ctx context.Context, c Client) (keep func(*error), _ error) {
	if s.sf == nil || s.sf.cfg.EmailConfirm == nil {
		return nil, &ConfirmGoneError{}
	}
	release, wait, ok := s.reserveConfirm(ctx, c.IP)
	if !ok {
		return nil, &LockedError{RetryAfter: wait}
	}
	return func(err *error) {
		var g *ConfirmGoneError
		if !errors.As(*err, &g) {
			release()
		}
	}, nil
}

// LookupEmail shows what a link would confirm; nothing changes, and
// without a valid token nothing is shown (D-218).
func (s *Service) LookupEmail(ctx context.Context, c Client, token string) (_ EmailConfirmation, err error) {
	keep, err := s.limitConfirm(ctx, c)
	if err != nil {
		return EmailConfirmation{}, err
	}
	defer keep(&err)
	r, err := s.usableLink(ctx, s.st.Queries, token)
	if err != nil {
		return EmailConfirmation{}, err
	}
	expires, _ := time.Parse(store.TimeLayout, r.ExpiresAt)
	return EmailConfirmation{Email: r.NewEmail, Pseudonym: r.Pseudonym, ExpiresAt: expires}, nil
}

// usableLink reads the pending change of a token that is known and not
// expired.
func (s *Service) usableLink(ctx context.Context, q *sqlitedb.Queries, token string) (sqlitedb.GetEmailChangeForLinkRow, error) {
	r, err := q.GetEmailChangeForLink(ctx, HashToken(token))
	if errors.Is(err, sql.ErrNoRows) {
		return r, &ConfirmGoneError{}
	}
	if err != nil {
		return r, err
	}
	expires, err := time.Parse(store.TimeLayout, r.ExpiresAt)
	if err != nil {
		return r, &ConfirmGoneError{}
	}
	if !s.sf.cfg.EmailConfirm.Now().Before(expires) {
		return r, &ConfirmGoneError{ExpiredAt: &expires}
	}
	return r, nil
}

// ConfirmEmail makes the address of the link the own one, without a
// session: once, before it expires, unless a newer link replaced it
// (AUTH-012, D-211). Audited as profile.email.confirmed.
func (s *Service) ConfirmEmail(ctx context.Context, c Client, token string) (_ EmailConfirmation, err error) {
	keep, err := s.limitConfirm(ctx, c)
	if err != nil {
		return EmailConfirmation{}, err
	}
	defer keep(&err)
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return EmailConfirmation{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	r, err := s.usableLink(ctx, q, token)
	if err != nil {
		return EmailConfirmation{}, err
	}
	if n, err := q.TakeEmailChange(ctx, sqlitedb.TakeEmailChangeParams{TokenHash: r.TokenHash, UserID: r.UserID}); err != nil {
		return EmailConfirmation{}, err
	} else if n != 1 {
		return EmailConfirmation{}, &ConfirmGoneError{}
	}
	if err := q.SetEmail(ctx, sqlitedb.SetEmailParams{Email: r.NewEmail, UpdatedAt: store.Now(), ID: r.UserID}); err != nil {
		return EmailConfirmation{}, err
	}
	if _, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAuth, ActorID: r.UserID, TargetType: "user", TargetID: r.UserID,
		Action: "profile.email.confirmed", Result: audit.ResultOK,
	}); err != nil {
		return EmailConfirmation{}, err
	}
	if err := tx.Commit(); err != nil {
		return EmailConfirmation{}, err
	}
	expires, _ := time.Parse(store.TimeLayout, r.ExpiresAt)
	return EmailConfirmation{Email: r.NewEmail, Pseudonym: r.Pseudonym, ExpiresAt: expires}, nil
}

// ResendEmail sends a new link for the pending address; the link before
// stops working. No password: the change was confirmed with it already;
// at most auth.recovery_per_hour per user and hour (D-221).
func (s *Service) ResendEmail(ctx context.Context, p Principal, linkBase string) error {
	ec := s.sf.cfg.EmailConfirm
	if ec == nil {
		return ErrNoPendingEmail
	}
	prev, err := s.st.Queries.GetEmailChangeOfUser(ctx, p.UserID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoPendingEmail
	}
	if err != nil {
		return err
	}
	if wait, ok := s.takeResendUser(ctx, p.UserID); !ok {
		return &LockedError{RetryAfter: wait}
	}
	token, err := newConfirmToken()
	if err != nil {
		return err
	}
	now := ec.Now().UTC()
	expires := now.Add(ec.Lifetime(ctx))
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if n, err := q.ReplaceEmailChange(ctx, sqlitedb.ReplaceEmailChangeParams{
		NewEmail: prev.NewEmail, TokenHash: HashToken(token), CreatedAt: now.Format(store.TimeLayout),
		ExpiresAt: expires.Format(store.TimeLayout), UserID: p.UserID, OldTokenHash: prev.TokenHash,
	}); err != nil {
		return err
	} else if n != 1 {
		return ErrNoPendingEmail
	}
	if _, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAuth, ActorID: p.UserID, ActorRole: p.Role, SessionID: p.SessionHash,
		TargetType: "user", TargetID: p.UserID, Action: "profile.email.resent", Result: audit.ResultOK,
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	return s.sendLink(ctx, p.UserID, prev.NewEmail, p.Pseudonym, token, expires, linkBase, &prev)
}

// CancelEmail ends the pending change; its link stops working (D-215).
func (s *Service) CancelEmail(ctx context.Context, p Principal) error {
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := sqlitedb.New(tx).CancelEmailChange(ctx, p.UserID)
	if err != nil || n == 0 {
		return err
	}
	if _, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAuth, ActorID: p.UserID, ActorRole: p.Role, SessionID: p.SessionHash,
		TargetType: "user", TargetID: p.UserID, Action: "profile.email.canceled", Result: audit.ResultOK,
	}); err != nil {
		return err
	}
	return tx.Commit()
}
