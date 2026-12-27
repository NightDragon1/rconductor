// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/auth/password"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// Settings key of the invite lifetime and its default (decision M1).
const (
	SettingInviteLifetime = "invite.lifetime"
	DefaultInviteLifetime = 72 * time.Hour
)

// Pseudonym rules (AUTH-009): required and unique; letters, digits, space
// and . _ - only, so names render safely everywhere.
const (
	minPseudonym = 2
	maxPseudonym = 32
)

// ErrInviteInvalid answers every unusable token alike: unknown, expired or
// already used.
var ErrInviteInvalid = errors.New("the invitation is invalid or has expired")

// Invite is an invitation as shown to its creator.
type Invite struct {
	ID             string
	CreatedBy      string
	Role           perm.Role
	TemplateUserID string
	CreatedAt      time.Time
	ExpiresAt      time.Time
	UsedAt         *time.Time
	UsedBy         string
	// The rights model 1.4 (ROLE-015): status, zones, list, supporter
	// right and the account that claimed it.
	Status              string
	ZoneIDs             []string
	CommandListID       string
	MayManageSupporters bool
	ClaimedBy           string
	// ClaimedPseudonym is the username of the account it is bound to;
	// KeepLastZone marks one to an account its creator could not see
	// before (F-RC4-1, D-282).
	ClaimedPseudonym string
	KeepLastZone     bool
}

// Invites creates and redeems invitations.
type Invites struct {
	users  *Service
	hasher *password.Hasher
	now    func() time.Time
}

// NewInvites returns the invitation service.
func NewInvites(users *Service, h *password.Hasher) *Invites {
	return &Invites{users: users, hasher: h, now: users.Now}
}

// EnsureDefaults stores the default user settings unless they exist.
func EnsureDefaults(ctx context.Context, st *store.Store) error {
	_, err := st.EnsureDefault(ctx, SettingInviteLifetime, DefaultInviteLifetime.String())
	return err
}

func (iv *Invites) lifetime(ctx context.Context) time.Duration {
	var v string
	if err := iv.users.st.GuardedSetting(ctx, iv.users.log, SettingInviteLifetime, &v); err == nil {
		if d, err := time.ParseDuration(v); err == nil && d >= time.Minute {
			return d
		}
	}
	return DefaultInviteLifetime
}

// ValidPseudonym checks the pseudonym rules.
func ValidPseudonym(p string) (string, error) {
	p = strings.TrimSpace(p)
	n := utf8.RuneCountInString(p)
	if n < minPseudonym || n > maxPseudonym {
		return "", &InvalidError{Code: "user.pseudonym_length", Detail: fmt.Sprintf("a pseudonym has %d to %d characters", minPseudonym, maxPseudonym), Params: map[string]any{"min": minPseudonym, "max": maxPseudonym}}
	}
	for _, r := range p {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(" ._-", r) {
			return "", &InvalidError{Code: "user.pseudonym_characters", Detail: "a pseudonym has only letters, digits, space and . _ -"}
		}
	}
	if strings.EqualFold(p, auth.EmergencyPseudonym) {
		return "", &InvalidError{Code: "user.pseudonym_reserved", Detail: "this pseudonym is reserved"}
	}
	return p, nil
}

// createMember makes an invitation for an account without a role, which
// only the RCON admin makes (D-144), and returns it with its token, which
// is shown only now.
func (iv *Invites) createMember(ctx context.Context, req Request) (Invite, string, error) {
	s := iv.users
	if req.Actor.Role != perm.RCONAdmin {
		s.deniedOn(ctx, req, "invite.create", "invite", "", "forbidden", map[string]string{"role": string(RoleMember)})
		return Invite{}, "", ErrForbidden
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return Invite{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	id, err := store.NewID()
	if err != nil {
		return Invite{}, "", err
	}
	now := iv.now().UTC()
	expires := now.Add(iv.lifetime(ctx))
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return Invite{}, "", err
	}
	defer func() { _ = tx.Rollback() }()
	if err := sqlitedb.New(tx).InsertInvite(ctx, sqlitedb.InsertInviteParams{
		ID: id, TokenHash: auth.HashToken(token), CreatedBy: req.Actor.ID, Role: string(RoleMember),
		CreatedAt: now.Format(store.TimeLayout), ExpiresAt: expires.Format(store.TimeLayout),
	}); err != nil {
		return Invite{}, "", err
	}
	if err := s.auditOn(ctx, tx, req, "invite.create", "invite", id, map[string]string{
		"role": string(RoleMember), "expires_at": expires.Format(time.RFC3339),
	}); err != nil {
		return Invite{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return Invite{}, "", err
	}
	return Invite{ID: id, CreatedBy: req.Actor.ID, Role: RoleMember, CreatedAt: now, ExpiresAt: expires}, token, nil
}

func toInvite(r sqlitedb.ListInvitesRow) Invite {
	inv := Invite{ID: r.ID, CreatedBy: r.CreatedBy, Role: perm.Role(r.Role), TemplateUserID: r.TemplateUserID.String, UsedBy: r.UsedBy.String}
	inv.CreatedAt, _ = time.Parse(store.TimeLayout, r.CreatedAt)
	inv.ExpiresAt, _ = time.Parse(store.TimeLayout, r.ExpiresAt)
	if r.UsedAt.Valid {
		if t, err := time.Parse(store.TimeLayout, r.UsedAt.String); err == nil {
			inv.UsedAt = &t
		}
	}
	return inv
}

// Delete withdraws an unused invitation of the caller (any for the RCON
// admin).
func (iv *Invites) Delete(ctx context.Context, req Request, id string) error {
	s := iv.users
	r, err := s.st.Queries.GetInvite(ctx, id)
	allowed := err == nil && (req.Actor.Role == perm.RCONAdmin || r.CreatedBy == req.Actor.ID)
	// byZones: an admin of the area withdraws an invitation into his zones.
	var byZones *Invite
	if err == nil && !allowed {
		zr, err := s.st.Queries.GetZoneInvite(ctx, id)
		if err != nil {
			return err
		}
		inv, err := iv.loadZoneInvite(ctx, s.st.Queries, zr)
		if err != nil {
			return err
		}
		if allowed, err = iv.managesInvite(ctx, s.st.Queries, req, inv); err != nil {
			return err
		}
		byZones = &inv
	}
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !allowed) {
		s.deniedOn(ctx, req, "invite.delete", "invite", id, "not_found", nil)
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if r.UsedAt.Valid {
		return &InvalidError{Code: "invite.used", Detail: "the invitation has been used"}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if byZones != nil {
		if err := iv.stillManages(ctx, q, req, *byZones); err != nil {
			return err
		}
	}
	if err := q.DeleteInvite(ctx, id); err != nil {
		return err
	}
	if err := s.auditOn(ctx, tx, req, "invite.delete", "invite", id, nil); err != nil {
		return err
	}
	return tx.Commit()
}

// Redeem creates the invited user with his own pseudonym and password. The
// token is checked before any password work, so invalid tokens cost
// nothing. The user takes the template's assignments as far as the
// inviter controls them. language is that of the account (NFR-007), nil
// for none.
func (iv *Invites) Redeem(ctx context.Context, token, pseudonym, pw, requestID string, language *string) (User, error) {
	s := iv.users
	inv, err := s.st.Queries.GetInviteByToken(ctx, auth.HashToken(token))
	if errors.Is(err, sql.ErrNoRows) {
		return User{}, ErrInviteInvalid
	}
	if err != nil {
		return User{}, err
	}
	expires, err := time.Parse(store.TimeLayout, inv.ExpiresAt)
	if err != nil || inv.UsedAt.Valid || !iv.now().Before(expires) {
		return User{}, ErrInviteInvalid
	}
	// Under the model 1.4 an invitation into zones is used by its
	// registration (ROLE-015); one waiting for approval or claimed by an
	// account answers like an unknown one.
	var zoneInv *Invite
	{
		r, err := s.st.Queries.GetZoneInvite(ctx, inv.ID)
		if err != nil {
			return User{}, err
		}
		if r.Status.Valid && r.Status.String != InviteOpen {
			return User{}, ErrInviteInvalid
		}
		if r.Status.Valid {
			z, err := iv.loadZoneInvite(ctx, s.st.Queries, r)
			if err != nil {
				return User{}, err
			}
			zoneInv = &z
		}
	}
	if pseudonym, err = ValidPseudonym(pseudonym); err != nil {
		return User{}, err
	}
	if err := password.Validate(pw); err != nil {
		return User{}, passwordLength(err)
	}
	if language != nil {
		if err := validLanguage(*language); err != nil {
			return User{}, err
		}
	}
	hash, err := iv.hasher.Hash(ctx, pw)
	if err != nil {
		return User{}, err
	}
	id, err := store.NewID()
	if err != nil {
		return User{}, err
	}

	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return User{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	now := store.Now()
	// Every account but the RCON admin is a member; the rights come from
	// server admins and assignments only (D-147).
	role := string(RoleMember)
	if err := q.InsertUser(ctx, sqlitedb.InsertUserParams{
		ID: id, Pseudonym: pseudonym, Role: role, PasswordHash: hash,
		CreatedBy: sql.NullString{String: inv.CreatedBy, Valid: true}, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return User{}, &InvalidError{Code: "user.pseudonym_taken", Detail: "this pseudonym is taken"}
		}
		return User{}, err
	}
	if language != nil {
		if err := q.SetUserLanguage(ctx, sqlitedb.SetUserLanguageParams{Language: nullable(*language), UpdatedAt: now, ID: id}); err != nil {
			return User{}, err
		}
	}
	var n int64
	if zoneInv != nil {
		n, err = q.RedeemZoneInvite(ctx, sqlitedb.RedeemZoneInviteParams{
			UsedAt: sql.NullString{String: now, Valid: true}, UsedBy: sql.NullString{String: id, Valid: true}, ID: inv.ID,
		})
	} else {
		n, err = q.UseInvite(ctx, sqlitedb.UseInviteParams{
			UsedAt: sql.NullString{String: now, Valid: true}, UsedBy: sql.NullString{String: id, Valid: true}, ID: inv.ID,
		})
	}
	if err != nil {
		return User{}, err
	}
	if n != 1 {
		return User{}, ErrInviteInvalid // redeemed concurrently
	}
	if zoneInv != nil {
		// The registration accepts the invitation (Design 9.4).
		if err := s.assignInviteTx(ctx, q, *zoneInv, id); err != nil {
			return User{}, err
		}
	} else {
		// A new account without assignment starts its countdown (ROLE-017).
		if err := q.SetUnassignedSince(ctx, sqlitedb.SetUnassignedSinceParams{
			UnassignedSince: sql.NullString{String: s.Now().Format(store.TimeLayout), Valid: true}, ID: id,
		}); err != nil {
			return User{}, err
		}
	}
	if _, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAuth, ActorID: id, ActorRole: inv.Role, TargetType: "invite", TargetID: inv.ID,
		Action: "invite.redeem", Result: audit.ResultOK, Payload: map[string]string{"request_id": requestID},
	}); err != nil {
		return User{}, err
	}
	if err := tx.Commit(); err != nil {
		return User{}, err
	}
	s.log.Info("invitation used", logging.Event(logging.AuthInviteUsed), slog.String(logging.KeyRequestID, requestID),
		slog.String(logging.KeyUser, pseudonym), slog.String(logging.KeyRole, inv.Role))

	return s.load(ctx, id)
}
