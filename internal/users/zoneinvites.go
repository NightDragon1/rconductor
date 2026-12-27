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
	"slices"
	"strings"
	"time"

	"github.com/NightDragon1/rconductor/internal/auth"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// Invitations of the rights model 1.4 (ROLE-015, D-123, R2): an invitation
// names a role, zones of one area, a list and the supporter right. A new
// account redeems it with the link; an existing one claims it signed in
// and accepts or declines it. One waiting for approval is invisible and
// cannot be used: it answers like an unknown one.

// Status of an invitation.
const (
	InviteOpen     = "open"
	InvitePending  = "pending_approval"
	InviteClaimed  = "claimed"
	InviteAccepted = "accepted"
	InviteDeclined = "declined"
)

// maxInviteZones bounds the zones of one invitation (field length of the
// contract).
const maxInviteZones = 100

// ZoneInviteInput is a new invitation into zones.
type ZoneInviteInput struct {
	Role                perm.Role
	ZoneIDs             []string
	CommandListID       string
	MayManageSupporters bool
	// UserID binds the invitation to an existing account from "Existing
	// user" (ROLE-014 Rev 3, F-RC4-1): no token, claimed by it at once.
	UserID string
}

func toZoneInvite(r sqlitedb.GetZoneInviteRow, zoneIDs []string) Invite {
	inv := toInvite(sqlitedb.ListInvitesRow{
		ID: r.ID, CreatedBy: r.CreatedBy, Role: r.Role, TemplateUserID: r.TemplateUserID, CreatedAt: r.CreatedAt,
		ExpiresAt: r.ExpiresAt, UsedAt: r.UsedAt, UsedBy: r.UsedBy,
	})
	inv.Status, inv.CommandListID, inv.ClaimedBy = r.Status.String, r.CommandListID.String, r.ClaimedBy.String
	inv.MayManageSupporters = r.MayManageSupporters == 1
	inv.ClaimedPseudonym, inv.KeepLastZone = r.ClaimedPseudonym, r.KeepLastZone == 1
	inv.ZoneIDs = zoneIDs
	if inv.ZoneIDs == nil {
		inv.ZoneIDs = []string{}
	}
	return inv
}

// inviteZones maps each invitation to its zones.
func inviteZones(ctx context.Context, q *sqlitedb.Queries) (map[string][]string, error) {
	rows, err := q.ListInviteZoneRows(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, r := range rows {
		out[r.InviteID] = append(out[r.InviteID], r.ZoneID)
	}
	return out, nil
}

func (iv *Invites) loadZoneInvite(ctx context.Context, q *sqlitedb.Queries, r sqlitedb.GetZoneInviteRow) (Invite, error) {
	zs, err := inviteZones(ctx, q)
	if err != nil {
		return Invite{}, err
	}
	return toZoneInvite(r, zs[r.ID]), nil
}

// CreateInZones makes an invitation into zones (ROLE-015, Design 9.3):
// the zones first (404, 403), the fields the caller may not set (403),
// then the values (422); one of a moderator waits for approval when an
// admin of the area asks for it (R2).
func (iv *Invites) CreateInZones(ctx context.Context, req Request, in ZoneInviteInput) (Invite, string, error) {
	s := iv.users
	const action = "invite.create"
	if in.Role == RoleMember && in.UserID == "" {
		return iv.createMember(ctx, req)
	}
	if len(in.ZoneIDs) == 0 || len(in.ZoneIDs) > maxInviteZones {
		return Invite{}, "", &InvalidError{Code: "invite.zone_count", Detail: fmt.Sprintf("an invitation names 1 to %d zones", maxInviteZones), Params: map[string]any{"max": maxInviteZones}}
	}
	ids := slices.Compact(slices.Sorted(slices.Values(in.ZoneIDs)))
	area, manage := "", true
	rights := make([]zoneRights, len(ids))
	for i, id := range ids {
		z, r, err := s.targetZone(ctx, req, id, action)
		if err != nil {
			return Invite{}, "", err
		}
		rights[i] = r
		if i > 0 && z.AreaKey != area {
			return Invite{}, "", &InvalidError{Code: "invite.one_area", Detail: "the zones of an invitation are of one area"}
		}
		if z.IsUnassigned {
			return Invite{}, "", &InvalidError{Code: "invite.unassigned", Detail: "no invitation into the zone Unassigned"}
		}
		area, manage = z.AreaKey, manage && r.manage
	}
	// Only who manages the zones binds an invitation to an account; the
	// search "Existing user" is theirs alone (ROLE-016 Rev 3).
	if !manage && (in.UserID != "" || in.Role != perm.Supporter || in.MayManageSupporters) {
		s.deniedOn(ctx, req, action, "invite", "", "forbidden", map[string]any{"role": in.Role, "may_manage_supporters": in.MayManageSupporters})
		return Invite{}, "", ErrForbidden
	}
	if !validRole(in.Role) {
		return Invite{}, "", &InvalidError{Code: "invite.role", Detail: "role must be member, moderator or supporter"}
	}
	if in.Role == perm.Supporter && in.MayManageSupporters {
		return Invite{}, "", &InvalidError{Code: "assignment.manage_supporters", Detail: "only a moderator may manage supporters"}
	}
	if in.UserID != "" {
		if err := iv.bindable(ctx, s.st.Queries, req, in.UserID); err != nil {
			return Invite{}, "", err
		}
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
	q := sqlitedb.New(tx)
	for i, z := range ids {
		if err := s.stillHolds(ctx, q, req, z, area, rights[i]); err != nil {
			return Invite{}, "", err
		}
	}
	status := InviteOpen
	if !manage {
		if wait, err := needsApproval(ctx, q, area); err != nil {
			return Invite{}, "", err
		} else if wait {
			status = InvitePending
		}
	}
	if err := s.checkAreaList(ctx, q, in.CommandListID, area, in.Role); err != nil {
		return Invite{}, "", err
	}
	payload := map[string]any{
		"role": in.Role, "zone_ids": ids, "command_list_id": in.CommandListID, "may_manage_supporters": in.MayManageSupporters,
		"status": status, "expires_at": expires.Format(time.RFC3339),
	}
	if in.UserID == "" {
		err = q.InsertZoneInvite(ctx, sqlitedb.InsertZoneInviteParams{
			ID: id, TokenHash: auth.HashToken(token), CreatedBy: req.Actor.ID, Role: string(in.Role),
			CreatedAt: now.Format(store.TimeLayout), ExpiresAt: expires.Format(store.TimeLayout),
			Status:        sql.NullString{String: status, Valid: true},
			CommandListID: sql.NullString{String: in.CommandListID, Valid: true}, MayManageSupporters: boolInt(in.MayManageSupporters),
		})
	} else {
		// Bound to the account: it is claimed at once and its token is
		// never shown; the invitation is the same in all other respects.
		var keep bool
		if keep, err = iv.bindTx(ctx, q, req, in.UserID, area, ids, now); err != nil {
			return Invite{}, "", err
		}
		err = q.InsertBoundInvite(ctx, sqlitedb.InsertBoundInviteParams{
			ID: id, TokenHash: auth.HashToken(token), CreatedBy: req.Actor.ID, Role: string(in.Role),
			CreatedAt: now.Format(store.TimeLayout), ExpiresAt: expires.Format(store.TimeLayout),
			CommandListID: sql.NullString{String: in.CommandListID, Valid: true}, MayManageSupporters: boolInt(in.MayManageSupporters),
			ClaimedBy: sql.NullString{String: in.UserID, Valid: true}, KeepLastZone: boolInt(keep),
		})
		status, token = InviteClaimed, ""
		payload["status"], payload["bound"], payload["user_id"], payload["keep_last_zone"] = status, true, in.UserID, keep
	}
	if err != nil {
		return Invite{}, "", err
	}
	for _, z := range ids {
		if err := q.InsertInviteZone(ctx, sqlitedb.InsertInviteZoneParams{InviteID: id, ZoneID: z}); err != nil {
			return Invite{}, "", err
		}
	}
	// The audit names the invitation, never its token (ROLE-015).
	if err := s.auditOn(ctx, tx, req, action, "invite", id, payload); err != nil {
		return Invite{}, "", err
	}
	if err := tx.Commit(); err != nil {
		return Invite{}, "", err
	}
	r, err := s.st.Queries.GetZoneInvite(ctx, id)
	if err != nil {
		return Invite{}, "", err
	}
	inv, err := iv.loadZoneInvite(ctx, s.st.Queries, r)
	return inv, token, err
}

// bindable reads an account an invitation may be bound to (F-RC4-1): one
// the caller may name in a zone he manages; the RCON admin and the
// emergency account are ErrNotFound for everyone, as is any other.
func (iv *Invites) bindable(ctx context.Context, q *sqlitedb.Queries, req Request, user string) error {
	s := iv.users
	u, ok, _, err := s.assignable(ctx, q, req, user, true)
	if err != nil {
		return err
	}
	if !ok || perm.Role(u.Role) == perm.RCONAdmin || u.IsEmergency == 1 {
		s.deniedOn(ctx, req, "invite.create", "user", user, "not_found", nil)
		return ErrNotFound
	}
	return nil
}

// bindTx repeats inside the write transaction of an invitation bound to
// user what decides it: the account may still be named, is no server
// admin of the area and is neither assigned nor invited open in any of
// the zones (409, D-280). keep is set when the caller could not see the
// account before (D-282) or sees it only through such an assignment
// (D-298).
func (iv *Invites) bindTx(ctx context.Context, q *sqlitedb.Queries, req Request, user, area string, zoneIDs []string, now time.Time) (keep bool, err error) {
	s := iv.users
	u, ok, direct, err := s.assignable(ctx, q, req, user, true)
	if err != nil {
		return false, err
	}
	if !ok || perm.Role(u.Role) == perm.RCONAdmin || u.IsEmergency == 1 {
		return false, ErrConflict
	}
	if err := adminOfArea(user, area); err != nil {
		return false, err
	}
	for _, z := range zoneIDs {
		if err := notBooked(ctx, q, user, z, now); err != nil {
			return false, err
		}
	}
	if !direct {
		return true, nil
	}
	return s.boundOnly(ctx, q, req, u)
}

// AssignOrInvite assigns a user to a zone as CreateAssignment does; an
// account the caller could not see before gets an invitation bound to it
// for that zone instead (ROLE-014 Rev 3, F-RC4-1, D-281).
func (iv *Invites) AssignOrInvite(ctx context.Context, req Request, in AssignmentInput) (ZoneAssignment, *Invite, error) {
	a, err := iv.users.CreateAssignment(ctx, req, in)
	if !errors.Is(err, errInviteInstead) {
		return a, nil, err
	}
	inv, _, err := iv.CreateInZones(ctx, req, ZoneInviteInput{
		Role: in.Role, ZoneIDs: []string{in.ZoneID}, CommandListID: in.CommandListID,
		MayManageSupporters: in.MayManageSupporters, UserID: in.UserID,
	})
	if err != nil {
		return ZoneAssignment{}, nil, err
	}
	return ZoneAssignment{}, &inv, nil
}

// managesInvite reports whether the caller manages all zones of an
// invitation, read through q. A zone deleted since is one he does not
// manage, so the invitation is not his to see or answer.
func (iv *Invites) managesInvite(ctx context.Context, q *sqlitedb.Queries, req Request, inv Invite) (bool, error) {
	if req.Actor.Role == perm.RCONAdmin {
		return true, nil
	}
	for _, z := range inv.ZoneIDs {
		ok, err := iv.users.zones.CanManageZoneIn(ctx, q, actorOf(req), z)
		if errors.Is(err, zones.ErrNotFound) {
			return false, nil
		}
		if err != nil || !ok {
			return false, err
		}
	}
	return len(inv.ZoneIDs) > 0, nil
}

// stillManages repeats inside a write transaction what decided about an
// invitation: its zones are the same and the caller still manages them
// (Design 9.1); else ErrConflict.
func (iv *Invites) stillManages(ctx context.Context, q *sqlitedb.Queries, req Request, inv Invite) error {
	zs, err := inviteZones(ctx, q)
	if err != nil {
		return err
	}
	if !slices.Equal(zs[inv.ID], inv.ZoneIDs) {
		return ErrConflict
	}
	ok, err := iv.managesInvite(ctx, q, req, inv)
	if err != nil {
		return err
	}
	if !ok {
		return ErrConflict
	}
	return nil
}

// ListZoneInvites lists the invitations the caller made or whose zones he
// manages; the RCON admin sees all.
func (iv *Invites) ListZoneInvites(ctx context.Context, req Request) ([]Invite, error) {
	s := iv.users
	rows, err := s.st.Queries.ListZoneInvites(ctx)
	if err != nil {
		return nil, err
	}
	zs, err := inviteZones(ctx, s.st.Queries)
	if err != nil {
		return nil, err
	}
	out := []Invite{}
	for _, r := range rows {
		inv := toZoneInvite(sqlitedb.GetZoneInviteRow(r), zs[r.ID])
		ok := inv.CreatedBy == req.Actor.ID
		if !ok {
			if ok, err = iv.managesInvite(ctx, s.st.Queries, req, inv); err != nil {
				return nil, err
			}
		}
		if ok {
			out = append(out, inv)
		}
	}
	return out, nil
}

// ApproveInvite opens an invitation waiting for approval: the RCON admin
// or an admin of its area, never its creator (R2).
func (iv *Invites) ApproveInvite(ctx context.Context, req Request, id string) (Invite, error) {
	s := iv.users
	const action = "invite.approve"
	r, err := s.st.Queries.GetZoneInvite(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		s.deniedOn(ctx, req, action, "invite", id, "not_found", nil)
		return Invite{}, ErrNotFound
	}
	if err != nil {
		return Invite{}, err
	}
	inv, err := iv.loadZoneInvite(ctx, s.st.Queries, r)
	if err != nil {
		return Invite{}, err
	}
	manages, err := iv.managesInvite(ctx, s.st.Queries, req, inv)
	if err != nil {
		return Invite{}, err
	}
	if !manages && inv.CreatedBy != req.Actor.ID {
		s.deniedOn(ctx, req, action, "invite", id, "not_found", nil)
		return Invite{}, ErrNotFound
	}
	if !manages || (inv.CreatedBy == req.Actor.ID && req.Actor.Role != perm.RCONAdmin) {
		s.deniedOn(ctx, req, action, "invite", id, "forbidden", nil)
		return Invite{}, ErrForbidden
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return Invite{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if err := iv.stillManages(ctx, q, req, inv); err != nil {
		return Invite{}, err
	}
	n, err := q.ApproveZoneInvite(ctx, id)
	if err != nil {
		return Invite{}, err
	}
	if n == 0 {
		return Invite{}, ErrConflict
	}
	if err := s.auditOn(ctx, tx, req, action, "invite", id, nil); err != nil {
		return Invite{}, err
	}
	if err := tx.Commit(); err != nil {
		return Invite{}, err
	}
	inv.Status = InviteOpen
	return inv, nil
}

// usable reports whether an invitation into zones can still be used now.
func (iv *Invites) usable(r sqlitedb.GetZoneInviteRow) bool {
	expires, err := time.Parse(store.TimeLayout, r.ExpiresAt)
	return err == nil && !r.UsedAt.Valid && iv.now().Before(expires) && r.Role != string(RoleMember)
}

// Claim binds an open invitation to the signed-in account (D-123): it
// shows as "Invitation open" there. Unknown, expired, used, waiting and
// foreign invitations are all ErrNotFound.
func (iv *Invites) Claim(ctx context.Context, req Request, token string) (Invite, error) {
	s := iv.users
	const action = "invite.claim"
	r, err := s.st.Queries.GetZoneInviteByToken(ctx, auth.HashToken(token))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Invite{}, err
	}
	row := sqlitedb.GetZoneInviteRow(r)
	mine := row.Status.String == InviteClaimed && row.ClaimedBy.String == req.Actor.ID
	if err != nil || !iv.usable(row) || (row.Status.String != InviteOpen && !mine) || req.Actor.Role == perm.RCONAdmin {
		s.deniedOn(ctx, req, action, "invite", "", "not_found", nil)
		return Invite{}, ErrNotFound
	}
	if !mine {
		tx, err := s.st.DB.BeginTx(ctx, nil)
		if err != nil {
			return Invite{}, err
		}
		defer func() { _ = tx.Rollback() }()
		q := sqlitedb.New(tx)
		// An open invitation or an assignment in a zone of it blocks the
		// claim as any other booking (409, D-280).
		zs, err := inviteZones(ctx, q)
		if err != nil {
			return Invite{}, err
		}
		for _, z := range zs[row.ID] {
			if err := notBooked(ctx, q, req.Actor.ID, z, iv.now()); err != nil {
				return Invite{}, err
			}
		}
		n, err := q.ClaimZoneInvite(ctx, sqlitedb.ClaimZoneInviteParams{ClaimedBy: sql.NullString{String: req.Actor.ID, Valid: true}, ID: row.ID})
		if err != nil {
			return Invite{}, err
		}
		if n == 0 {
			// Claimed by another account at the same time.
			return Invite{}, ErrNotFound
		}
		if err := s.auditOn(ctx, tx, req, action, "invite", row.ID, nil); err != nil {
			return Invite{}, err
		}
		if err := tx.Commit(); err != nil {
			return Invite{}, err
		}
		row.Status = sql.NullString{String: InviteClaimed, Valid: true}
		row.ClaimedBy = sql.NullString{String: req.Actor.ID, Valid: true}
	}
	return iv.loadZoneInvite(ctx, s.st.Queries, row)
}

// claimed reads an invitation the caller claimed; any other is
// ErrNotFound.
func (iv *Invites) claimed(ctx context.Context, req Request, id, action string) (Invite, error) {
	s := iv.users
	r, err := s.st.Queries.GetZoneInvite(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return Invite{}, err
	}
	if err != nil || r.ClaimedBy.String != req.Actor.ID {
		s.deniedOn(ctx, req, action, "invite", id, "not_found", nil)
		return Invite{}, ErrNotFound
	}
	return iv.loadZoneInvite(ctx, s.st.Queries, r)
}

// assignInviteTx creates the assignments of an invitation for user in tx,
// in the name of its creator; the user leaves the countdown (ROLE-017).
// The list must still be one of the current area of each zone (M-9).
func (s *Service) assignInviteTx(ctx context.Context, q *sqlitedb.Queries, inv Invite, user string) error {
	for _, z := range inv.ZoneIDs {
		zone, err := q.GetZone(ctx, z)
		if errors.Is(err, sql.ErrNoRows) {
			return &InvalidError{Code: "invite.target_gone", Detail: "a zone or the list of the invitation is gone"}
		}
		if err != nil {
			return err
		}
		if err := s.checkAreaList(ctx, q, inv.CommandListID, zone.AreaKey, inv.Role); err != nil {
			return err
		}
		if err := adminOfArea(user, zone.AreaKey); err != nil {
			return err
		}
		id, err := store.NewID()
		if err != nil {
			return err
		}
		if err := q.InsertZoneAssignment(ctx, sqlitedb.InsertZoneAssignmentParams{
			ID: id, UserID: user, ZoneID: z, Role: string(inv.Role), CommandListID: inv.CommandListID,
			MayManageSupporters: boolInt(inv.MayManageSupporters), Status: StatusActive, AssignedBy: inv.CreatedBy, CreatedAt: store.Now(),
			KeepLastZone: boolInt(inv.KeepLastZone),
		}); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrAlreadyAssigned
			}
			if strings.Contains(err.Error(), "FOREIGN KEY") {
				return &InvalidError{Code: "invite.target_gone", Detail: "a zone or the list of the invitation is gone"}
			}
			return err
		}
	}
	return q.ClearCountdown(ctx, user)
}

// Accept creates the assignments of an invitation the caller claimed
// (D-123); a second accept is ErrConflict.
func (iv *Invites) Accept(ctx context.Context, req Request, id string) error {
	s := iv.users
	const action = "invite.accept"
	inv, err := iv.claimed(ctx, req, id, action)
	if err != nil {
		return err
	}
	if inv.Status != InviteClaimed {
		return ErrConflict
	}
	if inv.ExpiresAt.Before(iv.now()) {
		s.deniedOn(ctx, req, action, "invite", id, "not_found", nil)
		return ErrNotFound
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	n, err := q.AcceptZoneInvite(ctx, sqlitedb.AcceptZoneInviteParams{
		Now: sql.NullString{String: store.Now(), Valid: true}, UserID: sql.NullString{String: req.Actor.ID, Valid: true}, ID: id,
	})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	if err := s.assignInviteTx(ctx, q, inv, req.Actor.ID); err != nil {
		return err
	}
	if err := s.auditOn(ctx, tx, req, action, "invite", id, map[string]any{"zone_ids": inv.ZoneIDs, "role": inv.Role}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.perm.Invalidate()
	return nil
}

// Decline declines an invitation the caller claimed.
func (iv *Invites) Decline(ctx context.Context, req Request, id string) error {
	s := iv.users
	const action = "invite.decline"
	inv, err := iv.claimed(ctx, req, id, action)
	if err != nil {
		return err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	n, err := sqlitedb.New(tx).DeclineZoneInvite(ctx, sqlitedb.DeclineZoneInviteParams{ID: id, ClaimedBy: sql.NullString{String: req.Actor.ID, Valid: true}})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrConflict
	}
	if err := s.auditOn(ctx, tx, req, action, "invite", id, map[string]any{"zone_ids": inv.ZoneIDs}); err != nil {
		return err
	}
	return tx.Commit()
}

// ownInvites are the invitations the caller claimed and has not answered
// and that have not expired.
func (s *Service) ownInvites(ctx context.Context, req Request) ([]Invite, error) {
	now := s.Now()
	rows, err := s.st.Queries.ListZoneInvites(ctx)
	if err != nil {
		return nil, err
	}
	zs, err := inviteZones(ctx, s.st.Queries)
	if err != nil {
		return nil, err
	}
	out := []Invite{}
	for _, r := range rows {
		if r.ClaimedBy.String != req.Actor.ID || r.Status.String != InviteClaimed {
			continue
		}
		if inv := toZoneInvite(sqlitedb.GetZoneInviteRow(r), zs[r.ID]); inv.ExpiresAt.After(now) {
			out = append(out, inv)
		}
	}
	return out, nil
}
