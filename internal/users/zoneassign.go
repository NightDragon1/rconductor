// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// Assignments of the rights model 1.4 (ROLE-014, ROLE-016, ROLE-019,
// Design 9.3): a user in a zone as moderator or supporter, with a list of
// the zone's area. Who manages a zone and its supporters comes only from
// the structure (internal/zones, Design 9.8).

// Structure is what the users package reads of internal/zones. Each read
// goes through the queries it is given: those of the store, or inside a
// writing transaction those of the transaction, which holds the only
// connection the write may use (Design 9.1).
type Structure interface {
	ZoneByIDIn(ctx context.Context, q *sqlitedb.Queries, id string) (zones.Zone, error)
	ActorAreasIn(ctx context.Context, q *sqlitedb.Queries, a zones.Actor) ([]string, error)
	CanManageZoneIn(ctx context.Context, q *sqlitedb.Queries, a zones.Actor, zoneID string) (bool, error)
	CanManageSupportersIn(ctx context.Context, q *sqlitedb.Queries, a zones.Actor, zoneID string) (bool, error)
	LeaveServerAdmin(ctx context.Context, tx *sql.Tx, a zones.Actor, serverIDs []string) error
}

// UseStructure sets the structure of zones and areas.
func (s *Service) UseStructure(z Structure) { s.zones = z }

// Status of an assignment.
const (
	StatusActive  = "active"
	StatusPending = "pending_approval"
)

// ZoneAssignment is an assignment as the API shows it.
type ZoneAssignment struct {
	ID, UserID, ZoneID, ZoneName, AreaKey string
	Role                                  perm.Role
	CommandListID                         string
	MayManageSupporters                   bool
	Status                                string
	AssignedBy                            string
	CreatedAt                             time.Time
	Version                               int64
	// KeepLastZone: the assignment came from an invitation to an account
	// its admin could not see before; its end keeps the last zone (D-282).
	KeepLastZone bool
}

func toZoneAssignment(r sqlitedb.GetZoneAssignmentRow) ZoneAssignment {
	a := ZoneAssignment{
		ID: r.ID, UserID: r.UserID, ZoneID: r.ZoneID, ZoneName: r.ZoneName, AreaKey: r.AreaKey, Role: perm.Role(r.Role),
		CommandListID: r.CommandListID, MayManageSupporters: r.MayManageSupporters == 1, Status: r.Status,
		AssignedBy: r.AssignedBy, Version: r.Version, KeepLastZone: r.KeepLastZone == 1,
	}
	a.CreatedAt, _ = time.Parse(store.TimeLayout, r.CreatedAt)
	return a
}

// AssignmentInput is a new assignment.
type AssignmentInput struct {
	UserID, ZoneID      string
	Role                perm.Role
	CommandListID       string
	MayManageSupporters bool
}

// AssignmentChange holds the changes of a PATCH; nil fields stay.
type AssignmentChange struct {
	Role                *perm.Role
	ZoneID              *string
	CommandListID       *string
	MayManageSupporters *bool
	// Version is the version read before (If-Match, ROLE-019).
	Version *int64
}

// ConflictError is a double assignment with its reason (ROLE-014 Rev 3);
// it counts as ErrConflict.
type ConflictError struct {
	reason string
	// Code names the reason as area.reason (NFR-007); Detail is the
	// English text.
	Code   string
	Detail string
}

func (e *ConflictError) Error() string { return e.Detail }

// Reason is the reason code of the answer.
func (e *ConflictError) Reason() string { return e.reason }

// Is makes a ConflictError an ErrConflict.
func (e *ConflictError) Is(target error) bool { return target == ErrConflict }

var (
	// ErrAlreadyAssigned is a second assignment of a user in a zone.
	ErrAlreadyAssigned = &ConflictError{reason: "already_assigned", Code: "assignment.already_assigned", Detail: "already assigned in this zone"}
	// ErrServerAdminOfArea is a server admin of the zone's area as
	// moderator or supporter there.
	ErrServerAdminOfArea = &ConflictError{reason: "server_admin_of_area", Code: "assignment.server_admin_of_area", Detail: "is server admin of this area"}
)

// assignError is the error of an insert or update of an assignment: the
// one assignment per user and zone is ErrAlreadyAssigned.
func assignError(err error) error {
	if strings.Contains(err.Error(), "UNIQUE") {
		return ErrAlreadyAssigned
	}
	return err
}

// adminOfArea refuses a server admin of the area as moderator or
// supporter in it (ROLE-014 Rev 3).
func adminOfArea(user, area string) error {
	if slices.Contains(zones.AdminsOf(area), user) {
		return ErrServerAdminOfArea
	}
	return nil
}

func actorOf(req Request) zones.Actor {
	return zones.Actor{UserID: req.Actor.ID, RCONAdmin: req.Actor.Role == perm.RCONAdmin}
}

// zoneRights are the rights of the caller in one zone: manage is the RCON
// admin or an admin of the area, supporters adds a moderator who may
// manage supporters there (D-130).
type zoneRights struct{ manage, supporters bool }

func (s *Service) rightsIn(ctx context.Context, q *sqlitedb.Queries, req Request, zoneID string) (zoneRights, error) {
	a := actorOf(req)
	m, err := s.zones.CanManageZoneIn(ctx, q, a, zoneID)
	if err != nil {
		return zoneRights{}, err
	}
	if m {
		return zoneRights{manage: true, supporters: true}, nil
	}
	sup, err := s.zones.CanManageSupportersIn(ctx, q, a, zoneID)
	return zoneRights{supporters: sup}, err
}

// sees reports whether the caller sees an assignment: his own, one in a
// zone he manages, or a supporter in a zone whose supporters he manages
// (ROLE-016).
func (r zoneRights) sees(req Request, a ZoneAssignment) bool {
	return a.UserID == req.Actor.ID || r.manage || (r.supporters && a.Role == perm.Supporter)
}

// edits reports whether the caller may change or remove the assignment.
func (r zoneRights) edits(a ZoneAssignment) bool {
	return r.manage || (r.supporters && a.Role == perm.Supporter)
}

func (s *Service) loadAssignment(ctx context.Context, q *sqlitedb.Queries, id string) (ZoneAssignment, error) {
	r, err := q.GetZoneAssignment(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return ZoneAssignment{}, ErrNotFound
	}
	if err != nil {
		return ZoneAssignment{}, err
	}
	return toZoneAssignment(r), nil
}

// visibleAssignment reads an assignment the caller sees, with his rights
// in its zone; any other is ErrNotFound (ROLE-016).
func (s *Service) visibleAssignment(ctx context.Context, req Request, id, action string) (ZoneAssignment, zoneRights, error) {
	a, err := s.loadAssignment(ctx, s.st.Queries, id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return a, zoneRights{}, err
	}
	var r zoneRights
	if err == nil {
		if r, err = s.rightsIn(ctx, s.st.Queries, req, a.ZoneID); err != nil {
			return a, r, err
		}
	}
	if err != nil || !r.sees(req, a) {
		s.deniedOn(ctx, req, action, "assignment", id, "not_found", nil)
		return ZoneAssignment{}, zoneRights{}, ErrNotFound
	}
	return a, r, nil
}

// Assignment returns an assignment the caller sees.
func (s *Service) Assignment(ctx context.Context, req Request, id string) (ZoneAssignment, error) {
	a, _, err := s.visibleAssignment(ctx, req, id, "assignment.read")
	return a, err
}

// AssignmentFilter narrows ListAssignments.
type AssignmentFilter struct{ UserID, ZoneID string }

// ListAssignments lists the assignments the caller sees.
func (s *Service) ListAssignments(ctx context.Context, req Request, f AssignmentFilter) ([]ZoneAssignment, error) {
	rows, err := s.st.Queries.ListZoneAssignments(ctx)
	if err != nil {
		return nil, err
	}
	rights := map[string]zoneRights{}
	out := []ZoneAssignment{}
	for _, row := range rows {
		a := toZoneAssignment(sqlitedb.GetZoneAssignmentRow(row))
		if (f.UserID != "" && a.UserID != f.UserID) || (f.ZoneID != "" && a.ZoneID != f.ZoneID) {
			continue
		}
		r, ok := rights[a.ZoneID]
		if !ok {
			if r, err = s.rightsIn(ctx, s.st.Queries, req, a.ZoneID); err != nil {
				return nil, err
			}
			rights[a.ZoneID] = r
		}
		if r.sees(req, a) {
			out = append(out, a)
		}
	}
	return out, nil
}

// targetZone reads a zone the caller manages or whose supporters he
// manages; a zone outside is ErrNotFound, one he only works in is
// ErrForbidden (D-125, D-130).
func (s *Service) targetZone(ctx context.Context, req Request, zoneID, action string) (zones.Zone, zoneRights, error) {
	z, err := s.zones.ZoneByIDIn(ctx, s.st.Queries, zoneID)
	if errors.Is(err, zones.ErrNotFound) {
		s.deniedOn(ctx, req, action, "zone", zoneID, "not_found", nil)
		return z, zoneRights{}, ErrNotFound
	}
	if err != nil {
		return z, zoneRights{}, err
	}
	r, err := s.rightsIn(ctx, s.st.Queries, req, z.ID)
	if err != nil {
		return z, r, err
	}
	if !r.supporters {
		in, err := s.st.Queries.UserInZone(ctx, sqlitedb.UserInZoneParams{UserID: req.Actor.ID, ZoneID: z.ID})
		if err != nil {
			return z, r, err
		}
		if in == 0 {
			s.deniedOn(ctx, req, action, "zone", zoneID, "not_found", nil)
			return z, r, ErrNotFound
		}
		s.deniedOn(ctx, req, action, "zone", zoneID, "forbidden", nil)
		return z, r, ErrForbidden
	}
	return z, r, nil
}

// checkAreaList checks the list of an assignment: of the zone's area, and for
// a supporter only passable commands (ROLE-014, M-9).
func (s *Service) checkAreaList(ctx context.Context, q *sqlitedb.Queries, listID, area string, role perm.Role) error {
	l, err := q.GetAreaList(ctx, listID)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && (!l.AreaKey.Valid || l.AreaKey.String != area)) {
		return &InvalidError{Code: "list.other_area", Detail: "the list must be one of the area of the zone"}
	}
	if err != nil {
		return err
	}
	if role == perm.Supporter && l.Locked > 0 {
		return &InvalidError{Code: "list.not_passable", Detail: "a supporter list holds only passable commands"}
	}
	return nil
}

// needsApproval reports whether an admin of the area wants to approve
// the supporters of moderators (R2).
func needsApproval(ctx context.Context, q *sqlitedb.Queries, area string) (bool, error) {
	for _, id := range zones.AdminsOf(area) {
		u, err := q.GetUser(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return false, err
		}
		if u.ApproveSupporterInvites == 1 {
			return true, nil
		}
	}
	return false, nil
}

// statusIn is the status of an assignment the caller writes in area: one
// of a caller who does not manage the zone waits when an admin of the
// area asks for it (R2); any other keeps cur.
func statusIn(ctx context.Context, q *sqlitedb.Queries, r zoneRights, area, cur string) (string, error) {
	if r.manage {
		return cur, nil
	}
	wait, err := needsApproval(ctx, q, area)
	if err != nil || !wait {
		return cur, err
	}
	return StatusPending, nil
}

// stillHolds repeats, inside a write transaction, the reads that decided
// the zone and the caller's rights in it (Design 9.1): the transaction
// holds the write lock from its start (_txlock=immediate), so what these
// reads see stays until the commit. They go through q of the transaction.
// A change since the check is ErrConflict; the caller retries and gets the
// answer of the new state.
func (s *Service) stillHolds(ctx context.Context, q *sqlitedb.Queries, req Request, zoneID, area string, r zoneRights) error {
	z, err := s.zones.ZoneByIDIn(ctx, q, zoneID)
	if errors.Is(err, zones.ErrNotFound) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	now, err := s.rightsIn(ctx, q, req, zoneID)
	if err != nil {
		return err
	}
	if z.AreaKey != area || now != r {
		return ErrConflict
	}
	return nil
}

// assignmentHolds repeats inside a write transaction what decided about
// an assignment: it is still in the same zone, and the zone and the
// caller's rights there are unchanged (Design 9.1); else ErrConflict.
func (s *Service) assignmentHolds(ctx context.Context, q *sqlitedb.Queries, req Request, a ZoneAssignment, r zoneRights) error {
	cur, err := s.loadAssignment(ctx, q, a.ID)
	if errors.Is(err, ErrNotFound) || (err == nil && cur.ZoneID != a.ZoneID) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	return s.stillHolds(ctx, q, req, a.ZoneID, a.AreaKey, r)
}

// assignable reports whether the caller may name a user in an assignment
// (ok) and whether he could see the account before (direct): a user he
// sees (ROLE-016), an account without any role and without a last zone
// (D-125, D-144). In a zone he manages he names any other account but
// RCON admins, the emergency account and locked ones too (ROLE-014 Rev 3);
// such an account gets an invitation bound to it instead of an assignment
// (F-RC4-1, D-280). The RCON admin and the emergency account are seen only
// by the RCON admin, so nobody else learns of them here. It reads through
// q.
func (s *Service) assignable(ctx context.Context, q *sqlitedb.Queries, req Request, id string, manage bool) (u sqlitedb.GetUserRow, ok, direct bool, err error) {
	u, err = q.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return u, false, false, nil
	}
	if err != nil {
		return u, false, false, err
	}
	v, err := s.viewerOf(ctx, q, req)
	if err != nil || v.all {
		return u, err == nil, err == nil, err
	}
	if perm.Role(u.Role) == perm.RCONAdmin || u.IsEmergency == 1 {
		return u, false, false, nil
	}
	if direct, err = s.seenBefore(ctx, q, v, u); direct || err != nil {
		return u, direct, direct, err
	}
	return u, manage && active(u.Role, u.IsEmergency, u.DisabledAt.Valid), false, nil
}

// seenBefore reports whether the viewer could see an account before any
// invitation to it: he sees it, or it has no role and no last zone.
func (s *Service) seenBefore(ctx context.Context, q *sqlitedb.Queries, v viewer, u sqlitedb.GetUserRow) (bool, error) {
	if ok, err := s.sees(ctx, v, u.ID, u.UnassignedSince.Valid, u.LastZoneID.String); ok || err != nil {
		return ok, err
	}
	if u.LastZoneID.String != "" || slices.ContainsFunc(v.rows, func(r sqlitedb.ListZoneAssignmentsRow) bool { return r.UserID == u.ID }) {
		return false, nil
	}
	areas, err := s.zones.ActorAreasIn(ctx, q, zones.Actor{UserID: u.ID})
	return len(areas) == 0, err
}

// boundOnly reports whether the caller sees an account only through
// assignments that keep its last zone (F-RC4-1, D-298): what he gives it
// next keeps the last zone as well, so it never takes the place of the
// zone the account had before.
func (s *Service) boundOnly(ctx context.Context, q *sqlitedb.Queries, req Request, u sqlitedb.GetUserRow) (bool, error) {
	v, err := s.viewerOf(ctx, q, req)
	if err != nil || v.all {
		return false, err
	}
	rows, bound := v.rows[:0:0], false
	for _, r := range v.rows {
		if r.UserID == u.ID && r.KeepLastZone == 1 {
			bound = true
			continue
		}
		rows = append(rows, r)
	}
	if !bound {
		return false, nil
	}
	v.rows = rows
	seen, err := s.seenBefore(ctx, q, v, u)
	return !seen, err
}

// errInviteInstead says that CreateAssignment would name an account the
// caller could not see before: it gets an invitation (F-RC4-1).
var errInviteInstead = errors.New("the account gets an invitation instead of an assignment")

func validRole(r perm.Role) bool { return r == perm.Moderator || r == perm.Supporter }

// CreateAssignment assigns a user to a zone (ROLE-014, field rights
// Design 9.3): the zone first (404, 403), then the fields the caller may
// not set (403), then the values (422), then the one assignment per user
// and zone (409).
func (s *Service) CreateAssignment(ctx context.Context, req Request, in AssignmentInput) (ZoneAssignment, error) {
	const action = "assignment.create"
	z, r, err := s.targetZone(ctx, req, in.ZoneID, action)
	if err != nil {
		return ZoneAssignment{}, err
	}
	if !r.manage && (in.Role != perm.Supporter || in.MayManageSupporters) {
		s.deniedOn(ctx, req, action, "zone", z.ID, "forbidden", map[string]any{"role": in.Role, "may_manage_supporters": in.MayManageSupporters})
		return ZoneAssignment{}, ErrForbidden
	}
	if !validRole(in.Role) {
		return ZoneAssignment{}, &InvalidError{Code: "assignment.role", Detail: "role must be moderator or supporter"}
	}
	if in.Role == perm.Supporter && in.MayManageSupporters {
		return ZoneAssignment{}, &InvalidError{Code: "assignment.manage_supporters", Detail: "only a moderator may manage supporters"}
	}
	if z.IsUnassigned {
		return ZoneAssignment{}, &InvalidError{Code: "assignment.unassigned", Detail: "no assignment to the zone Unassigned"}
	}
	target, ok, direct, err := s.assignable(ctx, s.st.Queries, req, in.UserID, r.manage)
	if err != nil {
		return ZoneAssignment{}, err
	}
	if !ok {
		s.deniedOn(ctx, req, action, "user", in.UserID, "not_found", nil)
		return ZoneAssignment{}, ErrNotFound
	}
	if perm.Role(target.Role) == perm.RCONAdmin || target.IsEmergency == 1 {
		return ZoneAssignment{}, &InvalidError{Code: "assignment.rcon_admin", Detail: "the RCON admin needs no assignment"}
	}
	if !direct {
		return ZoneAssignment{}, errInviteInstead
	}
	id, err := store.NewID()
	if err != nil {
		return ZoneAssignment{}, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return ZoneAssignment{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if err := s.stillHolds(ctx, q, req, z.ID, z.AreaKey, r); err != nil {
		return ZoneAssignment{}, err
	}
	target, ok, direct, err = s.assignable(ctx, q, req, in.UserID, r.manage)
	if err != nil {
		return ZoneAssignment{}, err
	} else if !ok || !direct {
		return ZoneAssignment{}, ErrConflict
	}
	keep, err := s.boundOnly(ctx, q, req, target)
	if err != nil {
		return ZoneAssignment{}, err
	}
	status, err := statusIn(ctx, q, r, z.AreaKey, StatusActive)
	if err != nil {
		return ZoneAssignment{}, err
	}
	if err := s.checkAreaList(ctx, q, in.CommandListID, z.AreaKey, in.Role); err != nil {
		return ZoneAssignment{}, err
	}
	if err := adminOfArea(in.UserID, z.AreaKey); err != nil {
		return ZoneAssignment{}, err
	}
	if err := notBooked(ctx, q, in.UserID, z.ID, s.Now()); err != nil {
		return ZoneAssignment{}, err
	}
	if err := q.InsertZoneAssignment(ctx, sqlitedb.InsertZoneAssignmentParams{
		ID: id, UserID: in.UserID, ZoneID: z.ID, Role: string(in.Role), CommandListID: in.CommandListID,
		MayManageSupporters: boolInt(in.MayManageSupporters), Status: status, AssignedBy: req.Actor.ID, CreatedAt: store.Now(),
		KeepLastZone: boolInt(keep),
	}); err != nil {
		return ZoneAssignment{}, assignError(err)
	}
	if status == StatusActive {
		if err := q.ClearCountdown(ctx, in.UserID); err != nil {
			return ZoneAssignment{}, err
		}
	}
	if err := s.auditOn(ctx, tx, req, action, "assignment", id, map[string]any{
		"user_id": in.UserID, "zone_id": z.ID, "role": in.Role, "command_list_id": in.CommandListID,
		"may_manage_supporters": in.MayManageSupporters, "status": status,
	}); err != nil {
		return ZoneAssignment{}, err
	}
	if err := tx.Commit(); err != nil {
		return ZoneAssignment{}, fmt.Errorf("create assignment: %w", err)
	}
	s.perm.Invalidate()
	return s.loadAssignment(ctx, s.st.Queries, id)
}

// notBooked refuses, inside a write transaction, a user in a zone where he
// has an assignment or an open invitation (409 already_assigned, D-280).
func notBooked(ctx context.Context, q *sqlitedb.Queries, user, zone string, now time.Time) error {
	n, err := q.CountUserZoneAssignments(ctx, sqlitedb.CountUserZoneAssignmentsParams{UserID: user, ZoneID: zone})
	if err != nil {
		return err
	}
	if n == 0 {
		n, err = q.CountOpenUserZoneInvites(ctx, sqlitedb.CountOpenUserZoneInvitesParams{
			UserID: sql.NullString{String: user, Valid: true}, ZoneID: zone, Now: now.UTC().Format(store.TimeLayout),
		})
		if err != nil {
			return err
		}
	}
	if n > 0 {
		return ErrAlreadyAssigned
	}
	return nil
}

func boolInt(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

// UpdateAssignment changes role, zone, list or supporter right (ROLE-014,
// ROLE-019): an assignment outside the caller's view is 404, a field he
// may not set 403, a missing version 428, a stale one 409.
func (s *Service) UpdateAssignment(ctx context.Context, req Request, id string, c AssignmentChange) (ZoneAssignment, error) {
	const action = "assignment.update"
	a, r, err := s.visibleAssignment(ctx, req, id, action)
	if err != nil {
		return ZoneAssignment{}, err
	}
	forbidden := !r.edits(a) ||
		(!r.manage && ((c.Role != nil && *c.Role != perm.Supporter) || c.MayManageSupporters != nil))
	if forbidden {
		s.deniedOn(ctx, req, action, "assignment", id, "forbidden", nil)
		return ZoneAssignment{}, ErrForbidden
	}
	next := a
	if c.Role != nil {
		next.Role = *c.Role
	}
	if c.CommandListID != nil {
		next.CommandListID = *c.CommandListID
	}
	if c.MayManageSupporters != nil {
		next.MayManageSupporters = *c.MayManageSupporters
	}
	if next.Role == perm.Supporter && c.MayManageSupporters == nil {
		next.MayManageSupporters = false
	}
	// tr are the caller's rights in the zone the assignment ends up in.
	tr := r
	if c.ZoneID != nil && *c.ZoneID != a.ZoneID {
		z, zr, err := s.targetZone(ctx, req, *c.ZoneID, action)
		if err != nil {
			return ZoneAssignment{}, err
		}
		// A manager moves only between zones he manages; a moderator moves
		// a supporter only between zones whose supporters he manages.
		if r.manage && !zr.manage {
			s.deniedOn(ctx, req, action, "zone", z.ID, "forbidden", nil)
			return ZoneAssignment{}, ErrForbidden
		}
		if z.IsUnassigned {
			return ZoneAssignment{}, &InvalidError{Code: "assignment.unassigned", Detail: "no assignment to the zone Unassigned"}
		}
		next.ZoneID, next.AreaKey, tr = z.ID, z.AreaKey, zr
	}
	if c.Version == nil {
		return ZoneAssignment{}, ErrPreconditionRequired
	}
	if !validRole(next.Role) {
		return ZoneAssignment{}, &InvalidError{Code: "assignment.role", Detail: "role must be moderator or supporter"}
	}
	if next.Role == perm.Supporter && next.MayManageSupporters {
		return ZoneAssignment{}, &InvalidError{Code: "assignment.manage_supporters", Detail: "only a moderator may manage supporters"}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return ZoneAssignment{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	cur, err := s.loadAssignment(ctx, q, id)
	if err != nil {
		return ZoneAssignment{}, err
	}
	if cur.Version != *c.Version || cur.ZoneID != a.ZoneID {
		return ZoneAssignment{}, ErrConflict
	}
	if err := s.stillHolds(ctx, q, req, a.ZoneID, a.AreaKey, r); err != nil {
		return ZoneAssignment{}, err
	}
	if next.ZoneID != a.ZoneID {
		if err := s.stillHolds(ctx, q, req, next.ZoneID, next.AreaKey, tr); err != nil {
			return ZoneAssignment{}, err
		}
	}
	if next.Status, err = statusIn(ctx, q, tr, next.AreaKey, cur.Status); err != nil {
		return ZoneAssignment{}, err
	}
	if err := s.checkAreaList(ctx, q, next.CommandListID, next.AreaKey, next.Role); err != nil {
		return ZoneAssignment{}, err
	}
	if next.ZoneID != a.ZoneID {
		if err := adminOfArea(next.UserID, next.AreaKey); err != nil {
			return ZoneAssignment{}, err
		}
		if err := notBooked(ctx, q, next.UserID, next.ZoneID, s.Now()); err != nil {
			return ZoneAssignment{}, err
		}
	}
	if err := q.UpdateZoneAssignment(ctx, sqlitedb.UpdateZoneAssignmentParams{
		Role: string(next.Role), ZoneID: next.ZoneID, CommandListID: next.CommandListID,
		MayManageSupporters: boolInt(next.MayManageSupporters), Status: next.Status, ID: id,
	}); err != nil {
		return ZoneAssignment{}, assignError(err)
	}
	if cur.Status == StatusActive && next.Status == StatusPending {
		// Waiting for approval, the user may hold no role any more (ROLE-017).
		if err := startCountdown(ctx, q, next, s.Now()); err != nil {
			return ZoneAssignment{}, err
		}
	}
	if err := s.auditOn(ctx, tx, req, action, "assignment", id, map[string]any{
		"role": next.Role, "zone_id": next.ZoneID, "command_list_id": next.CommandListID, "may_manage_supporters": next.MayManageSupporters,
		"status": next.Status,
	}); err != nil {
		return ZoneAssignment{}, err
	}
	if err := tx.Commit(); err != nil {
		return ZoneAssignment{}, fmt.Errorf("update assignment: %w", err)
	}
	s.perm.Invalidate()
	return s.loadAssignment(ctx, s.st.Queries, id)
}

// removeAssignmentTx deletes an assignment in tx; a user who keeps no role
// starts his countdown with the zone as his last one (ROLE-017, D-125).
func removeAssignmentTx(ctx context.Context, q *sqlitedb.Queries, a ZoneAssignment, now time.Time) error {
	n, err := q.DeleteAssignment(ctx, a.ID)
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	return startCountdown(ctx, q, a, now)
}

// startCountdown records the zone of an assignment that ended or waits as
// the last zone of its user, also when he keeps other assignments, unless
// the assignment keeps the last zone (F-RC4-1, D-282, FB-20); the
// countdown starts if he holds no role any more.
func startCountdown(ctx context.Context, q *sqlitedb.Queries, a ZoneAssignment, now time.Time) error {
	if !a.KeepLastZone {
		if err := q.SetLastZone(ctx, sqlitedb.SetLastZoneParams{ZoneID: sql.NullString{String: a.ZoneID, Valid: true}, UserID: a.UserID}); err != nil {
			return err
		}
	}
	at := sql.NullString{String: now.Format(store.TimeLayout), Valid: true}
	return q.StartCountdownKeepZone(ctx, sqlitedb.StartCountdownKeepZoneParams{Now: at, UserID: a.UserID})
}

// DeleteAssignment removes an assignment the caller manages (D-141); the
// user keeps his account.
func (s *Service) DeleteAssignment(ctx context.Context, req Request, id string) error {
	const action = "assignment.delete"
	a, r, err := s.visibleAssignment(ctx, req, id, action)
	if err != nil {
		return err
	}
	if !r.edits(a) {
		s.deniedOn(ctx, req, action, "assignment", id, "forbidden", nil)
		return ErrForbidden
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if err := s.assignmentHolds(ctx, q, req, a, r); err != nil {
		return err
	}
	if err := removeAssignmentTx(ctx, q, a, s.Now()); err != nil {
		return err
	}
	if err := s.auditOn(ctx, tx, req, action, "assignment", id, map[string]any{"user_id": a.UserID, "zone_id": a.ZoneID, "role": a.Role}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("delete assignment: %w", err)
	}
	s.perm.Invalidate()
	return nil
}

// ApproveAssignment makes an assignment waiting for approval active: the
// RCON admin or an admin of the area, never the moderator who made it
// (R2).
func (s *Service) ApproveAssignment(ctx context.Context, req Request, id string) (ZoneAssignment, error) {
	const action = "assignment.approve"
	a, r, err := s.visibleAssignment(ctx, req, id, action)
	if err != nil {
		return ZoneAssignment{}, err
	}
	if !r.manage || (a.AssignedBy == req.Actor.ID && req.Actor.Role != perm.RCONAdmin) {
		s.deniedOn(ctx, req, action, "assignment", id, "forbidden", nil)
		return ZoneAssignment{}, ErrForbidden
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return ZoneAssignment{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if err := s.assignmentHolds(ctx, q, req, a, r); err != nil {
		return ZoneAssignment{}, err
	}
	n, err := q.ApproveZoneAssignment(ctx, id)
	if err != nil {
		return ZoneAssignment{}, err
	}
	if n == 0 {
		return ZoneAssignment{}, ErrConflict
	}
	if err := q.ClearCountdown(ctx, a.UserID); err != nil {
		return ZoneAssignment{}, err
	}
	if err := s.auditOn(ctx, tx, req, action, "assignment", id, map[string]any{"user_id": a.UserID, "zone_id": a.ZoneID}); err != nil {
		return ZoneAssignment{}, err
	}
	if err := tx.Commit(); err != nil {
		return ZoneAssignment{}, fmt.Errorf("approve assignment: %w", err)
	}
	s.perm.Invalidate()
	return s.loadAssignment(ctx, s.st.Queries, id)
}

// Notices writes the system messages of the model 1.4 (D-140): in the
// transaction of the change, announced after its commit.
type Notices interface {
	SystemTx(ctx context.Context, tx *sql.Tx, to []string, code, text string, params map[string]any) (string, error)
	Announce(to []string, id string)
}

// managersOf are the users told about a change in a zone: the admins of
// its area, for a supporter also the moderators who manage the zone's
// supporters, and the RCON admins when nobody else is there (D-140).
func managersOf(ctx context.Context, q *sqlitedb.Queries, a ZoneAssignment, self string) ([]string, error) {
	to := zones.AdminsOf(a.AreaKey)
	if a.Role == perm.Supporter {
		mods, err := q.ListSupporterManagers(ctx, a.ZoneID)
		if err != nil {
			return nil, err
		}
		to = append(to, mods...)
	}
	to = slices.DeleteFunc(to, func(id string) bool { return id == self })
	if len(to) == 0 {
		return q.ListRCONAdmins(ctx)
	}
	return to, nil
}

// LeaveAssignment takes the caller out of his own assignment (UI-027,
// D-126); the managers get a panel message (D-140). An assignment of
// someone else is 404.
func (s *Service) LeaveAssignment(ctx context.Context, req Request, id string, notices Notices) error {
	const action = "assignment.leave"
	if area, ok := strings.CutPrefix(id, "area:"); ok {
		return s.leaveArea(ctx, req, area, notices)
	}
	a, err := s.loadAssignment(ctx, s.st.Queries, id)
	if errors.Is(err, ErrNotFound) || (err == nil && a.UserID != req.Actor.ID) {
		s.deniedOn(ctx, req, action, "assignment", id, "not_found", nil)
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if err := removeAssignmentTx(ctx, q, a, s.Now()); err != nil {
		return err
	}
	to, err := managersOf(ctx, q, a, req.Actor.ID)
	if err != nil {
		return err
	}
	code := "notice.moderator_left"
	if a.Role == perm.Supporter {
		code = "notice.supporter_left"
	}
	msg, err := notices.SystemTx(ctx, tx, to, code, fmt.Sprintf("%s left the zone %s as %s.", req.Pseudonym, a.ZoneName, a.Role),
		map[string]any{"name": req.Pseudonym, "zone": a.ZoneName})
	if err != nil {
		return err
	}
	if err := s.auditOn(ctx, tx, req, action, "assignment", id, map[string]any{"zone_id": a.ZoneID, "role": a.Role, "message_id": msg}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("leave: %w", err)
	}
	s.perm.Invalidate()
	notices.Announce(to, msg)
	return nil
}

// leaveArea takes the caller out as server admin of all servers of one of
// his areas, as a change of the admin assignment by himself (M-2, M-6 a);
// was he the last admin there, the RCON admins get a panel message.
func (s *Service) leaveArea(ctx context.Context, req Request, area string, notices Notices) error {
	const action = "server_admin.leave"
	areas, err := s.zones.ActorAreasIn(ctx, s.st.Queries, actorOf(req))
	if err != nil {
		return err
	}
	if req.Actor.Role == perm.RCONAdmin || !slices.Contains(areas, area) {
		s.deniedOn(ctx, req, action, "area", area, "not_found", nil)
		return ErrNotFound
	}
	rows, err := s.st.Queries.ListServersOfAreas(ctx)
	if err != nil {
		return err
	}
	var servers []string
	for _, r := range rows {
		if r.AreaKey == area {
			servers = append(servers, r.ID)
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	if err := s.zones.LeaveServerAdmin(ctx, tx, actorOf(req), servers); err != nil {
		if errors.Is(err, zones.ErrNotFound) {
			// A server of the area deleted since it was read; the audit of
			// the refusal needs the write lock, so the transaction ends first.
			_ = tx.Rollback()
			s.deniedOn(ctx, req, action, "area", area, "not_found", nil)
			return ErrNotFound
		}
		return err
	}
	to := slices.DeleteFunc(zones.AdminsOf(area), func(id string) bool { return id == req.Actor.ID })
	code, text := "notice.admin_left", fmt.Sprintf("%s is no longer server admin of %d servers.", req.Pseudonym, len(servers))
	if len(to) == 0 {
		if to, err = q.ListRCONAdmins(ctx); err != nil {
			return err
		}
		code, text = "notice.last_admin_left", fmt.Sprintf("%s left as the last server admin of %d servers; they have no server admin now.", req.Pseudonym, len(servers))
	}
	msg, err := notices.SystemTx(ctx, tx, to, code, text, map[string]any{"name": req.Pseudonym, "count": len(servers)})
	if err != nil {
		return err
	}
	// The countdown keeps a last zone recorded from an earlier assignment
	// (ROLE-017, F-RC4-1).
	if err := q.StartCountdownKeepZone(ctx, sqlitedb.StartCountdownKeepZoneParams{
		Now: sql.NullString{String: s.Now().Format(store.TimeLayout), Valid: true}, UserID: req.Actor.ID,
	}); err != nil {
		return err
	}
	if err := s.auditOn(ctx, tx, req, action, "area", area, map[string]any{"servers": servers, "message_id": msg}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("leave: %w", err)
	}
	s.perm.Invalidate()
	notices.Announce(to, msg)
	return nil
}

// AdminArea is an area in which the caller is a server admin, with its
// servers; its ID for leave is area:<area_key> (Design 9.8).
type AdminArea struct {
	AreaKey   string
	ServerIDs []string
}

// Own is what the caller holds: his assignments, his areas as server
// admin and his claimed invitations (UI-027, D-126).
type Own struct {
	Assignments []ZoneAssignment
	AdminAreas  []AdminArea
	Invites     []Invite
}

// OwnAssignments lists what the caller holds.
func (s *Service) OwnAssignments(ctx context.Context, req Request) (Own, error) {
	out := Own{Assignments: []ZoneAssignment{}, AdminAreas: []AdminArea{}, Invites: []Invite{}}
	rows, err := s.st.Queries.ListZoneAssignments(ctx)
	if err != nil {
		return out, err
	}
	for _, r := range rows {
		if r.UserID == req.Actor.ID {
			out.Assignments = append(out.Assignments, toZoneAssignment(sqlitedb.GetZoneAssignmentRow(r)))
		}
	}
	if out.Invites, err = s.ownInvites(ctx, req); err != nil {
		return out, err
	}
	if req.Actor.Role == perm.RCONAdmin {
		return out, nil
	}
	areas, err := s.zones.ActorAreasIn(ctx, s.st.Queries, actorOf(req))
	if err != nil {
		return out, err
	}
	servers, err := s.st.Queries.ListServersOfAreas(ctx)
	if err != nil {
		return out, err
	}
	for _, area := range areas {
		a := AdminArea{AreaKey: area, ServerIDs: []string{}}
		for _, sv := range servers {
			if sv.AreaKey == area {
				a.ServerIDs = append(a.ServerIDs, sv.ID)
			}
		}
		out.AdminAreas = append(out.AdminAreas, a)
	}
	return out, nil
}
