// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// maxPathLen bounds a token path of a list entry.
const maxPathLen = 256

// Entry is a token path of a command list (CMD-004); passable entries may
// be passed on to supporters (ROLE-007).
type Entry struct {
	Path     string
	Passable bool
}

// CommandList is a list of allowed commands for a moderator group.
type CommandList struct {
	ID      string
	Name    string
	OwnerID string
	// AreaKey is the area of the list under the rights model 1.4 (M-9).
	AreaKey string
	Entries []Entry
}

// normalizePath trims a token path and joins its tokens with single
// spaces. Control characters are refused; the command pipeline removes
// them anyway (CMD-006).
func normalizePath(p string) (string, error) {
	for _, r := range p {
		if unicode.IsControl(r) && r != '\t' {
			return "", &InvalidError{Code: "list.path_control", Detail: "a command path must not contain control characters"}
		}
	}
	// The pipeline strips the prefix from a command, so an entry with it
	// would never match (CAT-002).
	p = strings.Join(strings.Fields(strings.TrimPrefix(strings.TrimSpace(p), "/")), " ")
	if p == "" || utf8.RuneCountInString(p) > maxPathLen {
		return "", &InvalidError{Code: "list.path_length", Detail: fmt.Sprintf("a command path has 1 to %d characters", maxPathLen), Params: map[string]any{"max": maxPathLen}}
	}
	return p, nil
}

// CommandLists returns the lists of the areas the caller reads (M-9).
func (s *Service) CommandLists(ctx context.Context, req Request) ([]CommandList, error) {
	return s.CommandListsOf(ctx, req, "", false)
}

// CommandListsOf is CommandLists of one area if given, and with unused
// only those no assignment or invitation uses (M-9).
func (s *Service) CommandListsOf(ctx context.Context, req Request, area string, unused bool) ([]CommandList, error) {
	ls, err := s.areaLists(ctx, req, area)
	if err != nil || !unused {
		return ls, err
	}
	out := []CommandList{}
	for _, l := range ls {
		n, err := s.st.Queries.CountListUses(ctx, l.ID)
		if err != nil {
			return nil, err
		}
		if n == 0 {
			out = append(out, l)
		}
	}
	return out, nil
}

func (s *Service) listDetails(ctx context.Context, r sqlitedb.GetCommandListRow) (CommandList, error) {
	rows, err := s.st.Queries.ListCommandListEntries(ctx, r.ID)
	if err != nil {
		return CommandList{}, err
	}
	l := CommandList{ID: r.ID, Name: r.Name, OwnerID: r.OwnerID, Entries: []Entry{}}
	for _, e := range rows {
		l.Entries = append(l.Entries, Entry{Path: e.Path, Passable: e.Passable == 1})
	}
	return l, nil
}

// CommandList returns a list of an area the caller reads.
func (s *Service) CommandList(ctx context.Context, req Request, id string) (CommandList, error) {
	return s.areaList(ctx, req, id, false)
}

func writeEntries(ctx context.Context, q *sqlitedb.Queries, listID string, entries []Entry) error {
	if err := q.DeleteCommandListEntries(ctx, listID); err != nil {
		return err
	}
	for _, e := range entries {
		id, err := store.NewID()
		if err != nil {
			return err
		}
		passable := int64(0)
		if e.Passable {
			passable = 1
		}
		if err := q.InsertCommandListEntry(ctx, sqlitedb.InsertCommandListEntryParams{ID: id, CommandListID: listID, Path: e.Path, Passable: passable}); err != nil {
			return err
		}
	}
	return nil
}

// CreateCommandList refuses a list that names no area (M-9).
func (s *Service) CreateCommandList(ctx context.Context, req Request) (CommandList, error) {
	if err := s.mayUseLists(ctx, req, "command_list.create", ""); err != nil {
		return CommandList{}, err
	}
	return CommandList{}, errAreaRequired
}

// CreateCommandListIn creates a list in the area (M-9); the empty key is
// the area of the servers without a server admin. Any command may be
// listed, also one that is not in a catalog (CAT-002).
func (s *Service) CreateCommandListIn(ctx context.Context, req Request, name, area string, entries []Entry) (CommandList, error) {
	return s.createAreaList(ctx, req, name, area, entries)
}

// UpdateCommandList renames a list or replaces its entries. The rights of
// moderators and supporters follow on their next request; their sessions
// stay, because their own assignments did not change.
func (s *Service) UpdateCommandList(ctx context.Context, req Request, id string, name *string, entries *[]Entry, version *int64) (CommandList, error) {
	var l sqlitedb.GetCommandListRow
	cl, err := s.areaList(ctx, req, id, true)
	if err == nil {
		l, err = s.st.Queries.GetCommandList(ctx, id)
	}
	if err != nil {
		return CommandList{}, err
	}
	newName := l.Name
	if name != nil {
		if newName, err = validName(*name); err != nil {
			return CommandList{}, err
		}
	}
	var checked []Entry
	if entries != nil {
		if checked, err = normalizeEntries(*entries); err != nil {
			return CommandList{}, err
		}
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return CommandList{}, err
	}
	defer func() { _ = tx.Rollback() }()
	q := sqlitedb.New(tx)
	// Optimistic locking in one statement (revision 2.4 candidate 24);
	// the version is required, checked after role and scope.
	if version == nil {
		return CommandList{}, ErrPreconditionRequired
	}
	if err := s.listHolds(ctx, q, req, id, cl.AreaKey); err != nil {
		return CommandList{}, err
	}
	n, err := q.BumpCommandListVersion(ctx, sqlitedb.BumpCommandListVersionParams{ID: id, Version: *version})
	if err != nil {
		return CommandList{}, err
	}
	if n == 0 {
		return CommandList{}, ErrConflict
	}
	// Compared with the list of the version the caller read, in the
	// transaction.
	if l, err = q.GetCommandList(ctx, id); err != nil {
		return CommandList{}, err
	}
	if name == nil {
		newName = l.Name
	}
	changes := map[string]any{}
	if newName != l.Name {
		if err := q.RenameCommandList(ctx, sqlitedb.RenameCommandListParams{Name: newName, UpdatedAt: store.Now(), ID: id}); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return CommandList{}, &InvalidError{Code: "list.name_taken_owner", Detail: "the owner already has a list with this name"}
			}
			return CommandList{}, err
		}
		changes["name"] = newName
	}
	if entries != nil {
		if err := checkAreaListEntries(ctx, q, id, checked); err != nil {
			return CommandList{}, err
		}
		if err := writeEntries(ctx, q, id, checked); err != nil {
			return CommandList{}, err
		}
		changes["entries"] = checked
	}
	if len(changes) > 0 {
		if err := s.auditOn(ctx, tx, req, "command_list.update", "command_list", id, changes); err != nil {
			return CommandList{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return CommandList{}, err
	}
	s.perm.Invalidate()
	return s.CommandList(ctx, req, id)
}

// listUnused refuses a list that an assignment or an invitation not yet
// answered uses (D-156).
func listUnused(ctx context.Context, q *sqlitedb.Queries, id string) error {
	n, err := q.CountListUses(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return &InvalidError{Code: "list.in_use", Detail: "assignments or invitations use the list"}
	}
	return nil
}

// DeleteCommandList soft-deletes a list no assignment or invitation uses.
func (s *Service) DeleteCommandList(ctx context.Context, req Request, id string) error {
	cl, err := s.areaList(ctx, req, id, true)
	if err != nil {
		return err
	}
	if err := listUnused(ctx, s.st.Queries, id); err != nil {
		return err
	}
	l, err := s.st.Queries.GetCommandList(ctx, id)
	if err != nil {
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
	if err := s.listHolds(ctx, q, req, id, cl.AreaKey); err != nil {
		return err
	}
	// Lists are deleted soft, so no foreign key stops a use made since the
	// check: it is counted again under the write lock (D-156).
	if err := listUnused(ctx, q, id); err != nil {
		return err
	}
	now := store.Now()
	if err := q.SoftDeleteCommandList(ctx, sqlitedb.SoftDeleteCommandListParams{DeletedAt: sql.NullString{String: now, Valid: true}, UpdatedAt: now, ID: id}); err != nil {
		return err
	}
	if err := s.auditOn(ctx, tx, req, "command_list.delete", "command_list", id, map[string]string{"name": l.Name}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.perm.Invalidate()
	return nil
}
