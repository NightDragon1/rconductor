// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
	"github.com/NightDragon1/rconductor/internal/zones"
)

// Who sees whom under the rights model 1.4 (ROLE-016, D-125, D-141, M-11):
// the RCON admin everyone; a server admin the users with an assignment in
// his areas, his co-admins (read only) and the accounts without
// assignment whose last zone is in his areas; a moderator who manages
// supporters the supporters of those zones and the accounts without
// assignment whose last zone is one of them; everyone himself. Only the
// RCON admin changes accounts (D-141).

// viewer is what the caller sees.
type viewer struct {
	all      bool
	self     string
	areas    map[string]bool
	supZones map[string]bool
	rows     []sqlitedb.ListZoneAssignmentsRow
	zoneArea map[string]string
	// q is what the viewer reads through, inside a writing transaction
	// its queries.
	q *sqlitedb.Queries
}

func (s *Service) viewerOf(ctx context.Context, q *sqlitedb.Queries, req Request) (viewer, error) {
	v := viewer{self: req.Actor.ID, areas: map[string]bool{}, supZones: map[string]bool{}, zoneArea: map[string]string{}, q: q}
	if req.Actor.Role == perm.RCONAdmin {
		v.all = true
		return v, nil
	}
	areas, err := s.zones.ActorAreasIn(ctx, q, actorOf(req))
	if err != nil {
		return v, err
	}
	for _, a := range areas {
		v.areas[a] = true
	}
	if v.rows, err = q.ListZoneAssignments(ctx); err != nil {
		return v, err
	}
	for _, r := range v.rows {
		v.zoneArea[r.ZoneID] = r.AreaKey
		if r.UserID != req.Actor.ID || r.Role != string(perm.Moderator) || r.Status != StatusActive || r.MayManageSupporters != 1 {
			continue
		}
		ok, err := s.zones.CanManageSupportersIn(ctx, q, actorOf(req), r.ZoneID)
		if err != nil {
			return v, err
		}
		if ok {
			v.supZones[r.ZoneID] = true
		}
	}
	return v, nil
}

// managesUnassigned reports whether the caller has the list Unassigned
// (D-125): the RCON admin, a server admin, a moderator who manages
// supporters.
func (v viewer) managesUnassigned() bool { return v.all || len(v.areas) > 0 || len(v.supZones) > 0 }

// lastZoneSeen reports whether the last zone of an account without
// assignment is one the caller manages.
func (s *Service) lastZoneSeen(ctx context.Context, v viewer, zoneID string) (bool, error) {
	if zoneID == "" {
		return false, nil
	}
	if v.supZones[zoneID] {
		return true, nil
	}
	area, ok := v.zoneArea[zoneID]
	if !ok {
		z, err := s.zones.ZoneByIDIn(ctx, v.q, zoneID)
		if errors.Is(err, zones.ErrNotFound) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		area = z.AreaKey
		v.zoneArea[zoneID] = area
	}
	return v.areas[area], nil
}

// sees reports whether the caller sees a user.
func (s *Service) sees(ctx context.Context, v viewer, id string, unassigned bool, lastZone string) (bool, error) {
	if v.all || id == v.self {
		return true, nil
	}
	for area := range v.areas {
		if slices.Contains(zones.AdminsOf(area), id) {
			return true, nil
		}
	}
	for _, r := range v.rows {
		if r.UserID == id && (v.areas[r.AreaKey] || (r.Role == string(perm.Supporter) && v.supZones[r.ZoneID])) {
			return true, nil
		}
	}
	if unassigned {
		return s.lastZoneSeen(ctx, v, lastZone)
	}
	return false, nil
}

// seesUser reads a user and reports whether the caller sees him.
func (s *Service) seesUser(ctx context.Context, req Request, id string) (bool, error) {
	v, err := s.viewerOf(ctx, s.st.Queries, req)
	if err != nil {
		return false, err
	}
	u, err := s.st.Queries.GetUser(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return s.sees(ctx, v, id, u.UnassignedSince.Valid, u.LastZoneID.String)
}

// mustManageV2 is mustManage under the model 1.4: the RCON admin as
// before; anyone else gets 403 for a user he sees and 404 for any other
// (D-141, ROLE-016).
func (s *Service) mustManageV2(ctx context.Context, req Request, target, action string) error {
	if req.Actor.Role == perm.RCONAdmin {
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
	ok, err := s.seesUser(ctx, req, target)
	if err != nil {
		return err
	}
	if !ok {
		s.denied(ctx, req, action, target, "not_found", nil)
		return ErrNotFound
	}
	s.denied(ctx, req, action, target, "forbidden", nil)
	return ErrForbidden
}

// getV2 returns a user the caller sees.
func (s *Service) getV2(ctx context.Context, req Request, id string) (User, error) {
	ok, err := s.seesUser(ctx, req, id)
	if err != nil {
		return User{}, err
	}
	if !ok {
		s.denied(ctx, req, "user.read", id, "not_found", nil)
		return User{}, ErrNotFound
	}
	return s.load(ctx, id)
}

// listV2 lists the users the caller sees; unassignedOnly gives the list
// Unassigned (D-125), ErrNotFound for whom it does not exist.
func (s *Service) listV2(ctx context.Context, req Request, unassignedOnly bool) ([]sqlitedb.ListUsersRow, error) {
	v, err := s.viewerOf(ctx, s.st.Queries, req)
	if err != nil {
		return nil, err
	}
	if unassignedOnly && !v.managesUnassigned() {
		s.denied(ctx, req, "user.unassigned", "", "not_found", nil)
		return nil, ErrNotFound
	}
	rows, err := s.st.Queries.ListUsers(ctx)
	if err != nil {
		return nil, err
	}
	out := []sqlitedb.ListUsersRow{}
	for _, r := range rows {
		if unassignedOnly && (!r.UnassignedSince.Valid || r.ID == req.Actor.ID) {
			continue
		}
		var ok bool
		if unassignedOnly && !v.all {
			ok, err = s.lastZoneSeen(ctx, v, r.LastZoneID.String)
		} else {
			ok, err = s.sees(ctx, v, r.ID, r.UnassignedSince.Valid, r.LastZoneID.String)
		}
		if err != nil {
			return nil, err
		}
		if ok {
			out = append(out, r)
		}
	}
	return out, nil
}

// Unassigned lists the accounts without assignment the caller manages
// (D-125).
func (s *Service) Unassigned(ctx context.Context, req Request) ([]User, error) {
	rows, err := s.listV2(ctx, req, true)
	if err != nil {
		return nil, err
	}
	out := make([]User, 0, len(rows))
	for _, r := range rows {
		out = append(out, s.present(toUser(r)))
	}
	return out, nil
}
