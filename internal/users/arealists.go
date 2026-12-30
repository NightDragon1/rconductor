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

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// Command lists of the rights model 1.4 belong to an area (M-9, Design
// 9.3): its admins and the RCON admin write them, a moderator reads the
// lists of the areas he works in. A supporter list holds only passable
// commands, so a list in use by a supporter keeps none locked.

// listAccess reports whether the caller reads (or writes) the lists of an
// area, read through q.
func (s *Service) listAccess(ctx context.Context, q *sqlitedb.Queries, req Request, area string, write bool) (bool, error) {
	if req.Actor.Role == perm.RCONAdmin {
		return true, nil
	}
	areas, err := s.zones.ActorAreasIn(ctx, q, actorOf(req))
	if err != nil || slices.Contains(areas, area) || write {
		return slices.Contains(areas, area), err
	}
	rows, err := q.ListZoneAssignments(ctx)
	if err != nil {
		return false, err
	}
	// A moderator reads the lists of his area; a supporter none: he would
	// see the locked commands of his moderator (Design 9.3).
	return slices.ContainsFunc(rows, func(r sqlitedb.ListZoneAssignmentsRow) bool {
		return r.UserID == req.Actor.ID && r.AreaKey == area && r.Status == StatusActive && r.Role == string(perm.Moderator)
	}), nil
}

// listHolds repeats inside a write transaction the check of a write to a
// list: it is still of the area and the caller still writes the lists of
// that area (Design 9.1); else ErrConflict.
func (s *Service) listHolds(ctx context.Context, q *sqlitedb.Queries, req Request, id, area string) error {
	r, err := q.GetAreaList(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && r.AreaKey.String != area) {
		return ErrConflict
	}
	if err != nil {
		return err
	}
	ok, err := s.listAccess(ctx, q, req, area, true)
	if err != nil {
		return err
	}
	if !ok {
		return ErrConflict
	}
	return nil
}

// mayUseLists refuses who has no part in lists at all before anything is
// looked up (403 before 404, D-169): only the RCON admin, server admins and
// moderators read or write lists; a supporter does not (Design 9.3).
func (s *Service) mayUseLists(ctx context.Context, req Request, action, id string) error {
	if req.Actor.Role == perm.RCONAdmin {
		return nil
	}
	areas, err := s.zones.ActorAreasIn(ctx, s.st.Queries, actorOf(req))
	if err != nil {
		return err
	}
	if len(areas) > 0 {
		return nil
	}
	rows, err := s.st.Queries.ListZoneAssignments(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(rows, func(r sqlitedb.ListZoneAssignmentsRow) bool {
		return r.UserID == req.Actor.ID && r.Status == StatusActive && r.Role == string(perm.Moderator)
	}) {
		return nil
	}
	s.deniedOn(ctx, req, action, "command_list", id, "forbidden", nil)
	return ErrForbidden
}

// normalizeEntries checks the entries of an area list; unlike a list of
// the old model it may hold only passable commands (M-9).
func normalizeEntries(in []Entry) ([]Entry, error) {
	out := make([]Entry, 0, len(in))
	seen := map[string]bool{}
	for _, e := range in {
		p, err := normalizePath(e.Path)
		if err != nil {
			return nil, err
		}
		if seen[p] {
			return nil, &InvalidError{Code: "list.command_twice", Detail: fmt.Sprintf("the command %q is listed twice", p), Params: map[string]any{"command": p}}
		}
		seen[p] = true
		out = append(out, Entry{Path: p, Passable: e.Passable})
	}
	return out, nil
}

var errAreaRequired = &InvalidError{Code: "list.area_required", Detail: "area_key is required"}

// createAreaList creates a list in an area the caller manages; an area
// outside is ErrNotFound.
func (s *Service) createAreaList(ctx context.Context, req Request, name, area string, entries []Entry) (CommandList, error) {
	const action = "command_list.create"
	if err := s.mayUseLists(ctx, req, action, ""); err != nil {
		return CommandList{}, err
	}
	// The servers without a server admin are the RCON admin's.
	if area == "" && req.Actor.Role != perm.RCONAdmin {
		return CommandList{}, errAreaRequired
	}
	ok, err := s.listAccess(ctx, s.st.Queries, req, area, true)
	if err != nil {
		return CommandList{}, err
	}
	if !ok {
		s.deniedOn(ctx, req, action, "command_list", "", "not_found", map[string]string{"area_key": area})
		return CommandList{}, ErrNotFound
	}
	if name, err = validName(name); err != nil {
		return CommandList{}, err
	}
	if entries, err = normalizeEntries(entries); err != nil {
		return CommandList{}, err
	}
	id, err := store.NewID()
	if err != nil {
		return CommandList{}, err
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return CommandList{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	// The area again under the write lock (Design 9.1).
	if ok, err := s.listAccess(ctx, q, req, area, true); err != nil {
		return CommandList{}, err
	} else if !ok {
		return CommandList{}, ErrConflict
	}
	now := store.Now()
	if err := q.InsertAreaList(ctx, sqlitedb.InsertAreaListParams{
		ID: id, Name: name, OwnerID: req.Actor.ID, AreaKey: sql.NullString{String: area, Valid: true}, CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return CommandList{}, &InvalidError{Code: "list.name_taken", Detail: "you already have a list with this name"}
		}
		return CommandList{}, err
	}
	if err := writeEntries(ctx, q, id, entries); err != nil {
		return CommandList{}, err
	}
	if err := s.auditOn(ctx, tx, req, action, "command_list", id, map[string]any{"name": name, "area_key": area, "entries": entries}); err != nil {
		return CommandList{}, err
	}
	if err := tx.Commit(); err != nil {
		return CommandList{}, err
	}
	return s.areaList(ctx, req, id, false)
}

// areaList reads a list the caller reads (or writes); any other is
// ErrNotFound, one he only reads is ErrForbidden for a write.
func (s *Service) areaList(ctx context.Context, req Request, id string, write bool) (CommandList, error) {
	if err := s.mayUseLists(ctx, req, "command_list.read", id); err != nil {
		return CommandList{}, err
	}
	r, err := s.st.Queries.GetAreaList(ctx, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return CommandList{}, err
	}
	readable := false
	if err == nil && r.AreaKey.Valid {
		if readable, err = s.listAccess(ctx, s.st.Queries, req, r.AreaKey.String, false); err != nil {
			return CommandList{}, err
		}
	}
	if !readable {
		s.deniedOn(ctx, req, "command_list.read", "command_list", id, "not_found", nil)
		return CommandList{}, ErrNotFound
	}
	if write {
		ok, err := s.listAccess(ctx, s.st.Queries, req, r.AreaKey.String, true)
		if err != nil {
			return CommandList{}, err
		}
		if !ok {
			s.deniedOn(ctx, req, "command_list.update", "command_list", id, "forbidden", nil)
			return CommandList{}, ErrForbidden
		}
	}
	row, err := s.st.Queries.GetCommandList(ctx, id)
	if err != nil {
		return CommandList{}, err
	}
	l, err := s.listDetails(ctx, row)
	l.AreaKey = r.AreaKey.String
	return l, err
}

// areaLists lists the lists the caller reads, of one area if given.
func (s *Service) areaLists(ctx context.Context, req Request, area string) ([]CommandList, error) {
	if err := s.mayUseLists(ctx, req, "command_list.list", ""); err != nil {
		return nil, err
	}
	rows, err := s.st.Queries.ListAreaLists(ctx)
	if err != nil {
		return nil, err
	}
	access := map[string]bool{}
	out := []CommandList{}
	for _, r := range rows {
		if area != "" && r.AreaKey.String != area {
			continue
		}
		ok, seen := access[r.AreaKey.String]
		if !seen {
			if ok, err = s.listAccess(ctx, s.st.Queries, req, r.AreaKey.String, false); err != nil {
				return nil, err
			}
			access[r.AreaKey.String] = ok
		}
		if !ok {
			continue
		}
		l, err := s.listDetails(ctx, sqlitedb.GetCommandListRow{ID: r.ID, Name: r.Name, OwnerID: r.OwnerID})
		if err != nil {
			return nil, err
		}
		l.AreaKey = r.AreaKey.String
		out = append(out, l)
	}
	return out, nil
}

// checkAreaListEntries refuses a locked command in a list a supporter
// uses (ROLE-014).
func checkAreaListEntries(ctx context.Context, q *sqlitedb.Queries, id string, entries []Entry) error {
	if !slices.ContainsFunc(entries, func(e Entry) bool { return !e.Passable }) {
		return nil
	}
	n, err := q.CountSupporterListUses(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return &InvalidError{Code: "list.supporter_uses", Detail: "a supporter uses the list, so all its commands stay passable"}
	}
	return nil
}
