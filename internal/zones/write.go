// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package zones

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/NightDragon1/rconductor/internal/audit"
	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// Errors of the changes; the web layer maps them to 403, 409 and 428.
var (
	ErrForbidden    = errors.New("zones: forbidden")
	ErrConflict     = errors.New("zones: changed or in use")
	ErrPrecondition = errors.New("zones: If-Match required")
)

// InvalidError is input that cannot be stored (422).
type InvalidError struct {
	// Code names the reason as area.reason, Params the values in the text
	// (NFR-007); Detail is the English text.
	Code   string
	Detail string
	Params map[string]any
}

func (e *InvalidError) Error() string { return e.Detail }

// Limits of names and prefixes (Design 9.5, D-082).
const (
	MaxName      = 64
	MaxSayPrefix = 16
	// UnassignedName is the name of the Unassigned zone of an area.
	UnassignedName = "Unassigned"
)

// Effect is one consequence of a change, for the preview (M-4, M-5).
type Effect struct {
	ZoneID string
	Kind   string
	Text   string
	// Code is set where Kind alone does not name the text, Params holds
	// the values of the text, for its translation (D-339).
	Code      string
	Params    map[string]any
	UserIDs   []string
	ServerIDs []string
}

// Area is an area with its admins and servers (ROLE-012).
type Area struct {
	Key       string
	Admins    []UserRef
	ServerIDs []string
}

// UserRef names a user.
type UserRef struct{ ID, Pseudonym string }

// visibleZones are the zones of the actor's areas, and for anyone else
// the zones of his own active assignments (ROLE-016).
func (s *Service) visibleZones(ctx context.Context, a Actor) (map[string]bool, []string, error) {
	areas, err := s.ActorAreas(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	own := map[string]bool{}
	if !a.RCONAdmin {
		ids, err := s.st.Queries.ListOwnAssignmentZones(ctx, a.UserID)
		if err != nil {
			return nil, nil, fmt.Errorf("load own zones: %w", err)
		}
		for _, id := range ids {
			own[id] = true
		}
	}
	return own, areas, nil
}

// List returns the zones the actor sees, optionally of one area.
func (s *Service) List(ctx context.Context, a Actor, area *string) ([]Zone, error) {
	own, areas, err := s.visibleZones(ctx, a)
	if err != nil {
		return nil, err
	}
	rows, err := s.st.Queries.ListLiveZones(ctx)
	if err != nil {
		return nil, fmt.Errorf("load zones: %w", err)
	}
	out := []Zone{}
	for _, r := range rows {
		if (area != nil && r.AreaKey != *area) || (!slices.Contains(areas, r.AreaKey) && !own[r.ID]) {
			continue
		}
		z, err := zoneByID(ctx, s.st.Queries, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, nil
}

// Get returns a zone the actor sees; any other is ErrNotFound.
func (s *Service) Get(ctx context.Context, a Actor, id string) (Zone, error) {
	z, err := s.ZoneByID(ctx, id)
	if err != nil {
		return Zone{}, err
	}
	own, areas, err := s.visibleZones(ctx, a)
	if err != nil {
		return Zone{}, err
	}
	if !slices.Contains(areas, z.AreaKey) && !own[id] {
		return Zone{}, ErrNotFound
	}
	return z, nil
}

// Areas lists the areas the actor has a role in: as admin, or through an
// own assignment; the RCON admin all (ROLE-012).
func (s *Service) Areas(ctx context.Context, a Actor) ([]Area, error) {
	zs, err := s.List(ctx, a, nil)
	if err != nil {
		return nil, err
	}
	srv, err := serverAreas(ctx, s.st.Queries)
	if err != nil {
		return nil, err
	}
	areas, err := s.ActorAreas(ctx, a)
	if err != nil {
		return nil, err
	}
	for _, z := range zs {
		areas = append(areas, z.AreaKey)
	}
	slices.Sort(areas)
	out := []Area{}
	for _, k := range slices.Compact(areas) {
		ar := Area{Key: k, Admins: []UserRef{}, ServerIDs: []string{}}
		admins := AdminsOf(k)
		if !a.RCONAdmin && !slices.Contains(admins, a.UserID) {
			// Moderators and supporters get no names (UI-021).
			admins = nil
		}
		for _, id := range admins {
			p, err := s.st.Queries.GetUserPseudonym(ctx, id)
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return nil, fmt.Errorf("load admin: %w", err)
			}
			ar.Admins = append(ar.Admins, UserRef{ID: id, Pseudonym: p})
		}
		for id, key := range srv {
			if key == k {
				ar.ServerIDs = append(ar.ServerIDs, id)
			}
		}
		slices.Sort(ar.ServerIDs)
		out = append(out, ar)
	}
	return out, nil
}

// CheckName trims a zone name and checks its length.
func CheckName(n string) (string, error) {
	n = strings.TrimSpace(n)
	if n == "" || utf8.RuneCountInString(n) > MaxName || strings.ContainsFunc(n, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", &InvalidError{Code: "zone.name", Detail: "name: 1 to 64 printable characters", Params: map[string]any{"max": MaxName}}
	}
	return n, nil
}

// CheckSayPrefix checks a prefix: at most 16 printable characters without §; surrounding
// space is trimmed, "" removes the prefix (D-082, D-131).
func CheckSayPrefix(p string) (string, error) {
	p = strings.TrimSpace(p)
	bad := !utf8.ValidString(p) || utf8.RuneCountInString(p) > MaxSayPrefix || strings.ContainsRune(p, '§') ||
		strings.ContainsFunc(p, func(r rune) bool { return !unicode.IsPrint(r) && r != ' ' })
	if bad {
		return "", &InvalidError{Code: "zone.say_prefix", Detail: "say_prefix: at most 16 printable characters without §", Params: map[string]any{"max": MaxSayPrefix}}
	}
	return p, nil
}

// denied logs and audits a refused change.
func (s *Service) denied(ctx context.Context, a Actor, action, target, reason string) {
	perm.LogDenied(s.log, perm.Denial{RequestID: a.RequestID, SessionRef: a.SessionRef, User: a.Pseudonym,
		Role: perm.Role(a.Role), Reason: reason, Action: action})
	if _, err := audit.Write(ctx, s.st.DB, audit.Entry{
		Kind: audit.KindAdmin, ActorID: a.UserID, ActorRole: a.Role, SessionID: a.SessionID,
		TargetType: "zone", TargetID: target, Action: action, Result: audit.ResultDenied, Reason: reason,
	}); err != nil {
		s.log.Error("audit entry not written", slog.String("action", action), slog.Any("err", err))
	}
}

func auditOK(ctx context.Context, tx *sql.Tx, a Actor, action, target string, payload any) error {
	_, err := audit.Write(ctx, tx, audit.Entry{
		Kind: audit.KindAdmin, ActorID: a.UserID, ActorRole: a.Role, SessionID: a.SessionID,
		TargetType: "zone", TargetID: target, Action: action, Result: audit.ResultOK, Payload: payload,
	})
	return err
}

// write runs f in a writing transaction; after the commit the rights are
// dropped, which also checks the open WebSockets again (D-129).
func (s *Service) write(ctx context.Context, f func(q *sqlitedb.Queries, tx *sql.Tx) error) error {
	if s.beforeWrite != nil {
		s.beforeWrite()
	}
	tx, err := s.st.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := f(sqlitedb.New(tx), tx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.perm.Invalidate()
	return nil
}

// freeName returns name, or name (2), (3) … when the area has it already:
// zones of the same name are never merged (M-5).
func freeName(ctx context.Context, q *sqlitedb.Queries, area, name, self string) (string, error) {
	for i := 1; ; i++ {
		n := name
		if i > 1 {
			n = fmt.Sprintf("%s (%d)", name, i)
		}
		taken, err := q.ZoneNameTaken(ctx, sqlitedb.ZoneNameTakenParams{AreaKey: area, Name: n, ID: self})
		if err != nil {
			return "", err
		}
		if taken == 0 {
			return n, nil
		}
	}
}

// ensureUnassigned returns the Unassigned zone of an area and adds it the
// first time it is needed (M-1).
func ensureUnassigned(ctx context.Context, q *sqlitedb.Queries, area, by string) (string, error) {
	id, err := q.GetUnassignedZone(ctx, area)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return "", err
	}
	if id, err = store.NewID(); err != nil {
		return "", err
	}
	name, err := freeName(ctx, q, area, UnassignedName, id)
	if err != nil {
		return "", err
	}
	return id, q.InsertZone(ctx, sqlitedb.InsertZoneParams{ID: id, AreaKey: area, Name: name, IsUnassigned: 1,
		CreatedBy: sql.NullString{String: by, Valid: by != ""}, CreatedAt: store.Now()})
}

// NewServerZone is the zone of a new server: it has no admin yet, so the
// Unassigned zone of the servers without admin (G2, M-1), added in the
// transaction of q when it is missing.
func NewServerZone(ctx context.Context, q *sqlitedb.Queries, by string) (string, error) {
	return ensureUnassigned(ctx, q, "", by)
}

// Create adds an empty zone to an area the actor administers (ROLE-013);
// an area outside his own, or one without servers, is ErrNotFound. The
// area is checked in the transaction of the write (Design 9.1).
func (s *Service) Create(ctx context.Context, a Actor, area, name string) (Zone, error) {
	name, err := CheckName(name)
	if err != nil {
		return Zone{}, err
	}
	id, err := store.NewID()
	if err != nil {
		return Zone{}, err
	}
	err = s.write(ctx, func(q *sqlitedb.Queries, tx *sql.Tx) error {
		areas, err := serverAreas(ctx, q)
		if err != nil {
			return err
		}
		if !slices.Contains(slices.Collect(maps.Values(areas)), area) || !manages(a, area) {
			return ErrNotFound
		}
		if taken, err := q.ZoneNameTaken(ctx, sqlitedb.ZoneNameTakenParams{AreaKey: area, Name: name, ID: id}); err != nil {
			return err
		} else if taken > 0 {
			return ErrConflict
		}
		if err := q.InsertZone(ctx, sqlitedb.InsertZoneParams{ID: id, AreaKey: area, Name: name,
			CreatedBy: sql.NullString{String: a.UserID, Valid: true}, CreatedAt: store.Now()}); err != nil {
			return err
		}
		return auditOK(ctx, tx, a, "zone.create", id, map[string]string{"area_key": area, "name": name})
	})
	if errors.Is(err, ErrNotFound) {
		s.denied(ctx, a, "zone.create", "", "not_found")
	}
	if err != nil {
		return Zone{}, err
	}
	return s.ZoneByID(ctx, id)
}

// managed returns a zone the actor administers; one he only sees, as a
// moderator, is ErrForbidden, any other ErrNotFound (ROLE-016).
func (s *Service) managed(ctx context.Context, a Actor, id, action string) (Zone, error) {
	z, err := s.Get(ctx, a, id)
	if errors.Is(err, ErrNotFound) {
		s.denied(ctx, a, action, id, "not_found")
	}
	if err != nil {
		return Zone{}, err
	}
	if !manages(a, z.AreaKey) {
		s.denied(ctx, a, action, id, "forbidden")
		return Zone{}, ErrForbidden
	}
	return z, nil
}

// Update renames a zone or sets its say prefix (D-131), with the version
// read before (ROLE-019). The Unassigned zone keeps its name.
func (s *Service) Update(ctx context.Context, a Actor, id string, name, prefix *string, version *int64) (Zone, error) {
	z, err := s.managed(ctx, a, id, "zone.update")
	if err != nil {
		return Zone{}, err
	}
	if version == nil {
		return Zone{}, ErrPrecondition
	}
	newName, newPrefix := z.Name, z.SayPrefix
	if name != nil {
		if z.IsUnassigned {
			return Zone{}, &InvalidError{Code: "zone.unassigned_rename", Detail: "name: the Unassigned zone cannot be renamed"}
		}
		if newName, err = CheckName(*name); err != nil {
			return Zone{}, err
		}
	}
	if prefix != nil {
		if newPrefix, err = CheckSayPrefix(*prefix); err != nil {
			return Zone{}, err
		}
	}
	err = s.write(ctx, func(q *sqlitedb.Queries, tx *sql.Tx) error {
		if taken, err := q.ZoneNameTaken(ctx, sqlitedb.ZoneNameTakenParams{AreaKey: z.AreaKey, Name: newName, ID: id}); err != nil {
			return err
		} else if taken > 0 {
			return ErrConflict
		}
		n, err := q.UpdateZoneFields(ctx, sqlitedb.UpdateZoneFieldsParams{Name: newName, SayPrefix: newPrefix, ID: id, Version: *version})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrConflict
		}
		return auditOK(ctx, tx, a, "zone.update", id, map[string]any{"name": newName, "say_prefix": newPrefix})
	})
	if err != nil {
		return Zone{}, err
	}
	return s.ZoneByID(ctx, id)
}

// Delete removes an empty zone: no server, assignment or invitation; the
// Unassigned zone stays (ErrConflict).
func (s *Service) Delete(ctx context.Context, a Actor, id string) error {
	z, err := s.managed(ctx, a, id, "zone.delete")
	if err != nil {
		return err
	}
	if z.IsUnassigned {
		return ErrConflict
	}
	err = s.write(ctx, func(q *sqlitedb.Queries, tx *sql.Tx) error {
		if _, err := managedIn(ctx, q, a, id); err != nil {
			return err
		}
		n, err := q.ZoneInUse(ctx, id)
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrConflict
		}
		if err := q.DeleteZone(ctx, sqlitedb.DeleteZoneParams{DeletedAt: sql.NullString{String: store.Now(), Valid: true}, ID: id}); err != nil {
			return err
		}
		return auditOK(ctx, tx, a, "zone.delete", id, map[string]string{"name": z.Name})
	})
	if errors.Is(err, ErrNotFound) {
		s.denied(ctx, a, "zone.delete", id, "not_found")
	}
	return err
}

// managedIn reads a zone again in the transaction of q: one that went to
// an area the actor does not administer, or away, is ErrNotFound.
func managedIn(ctx context.Context, q *sqlitedb.Queries, a Actor, id string) (sqlitedb.Zone, error) {
	z, err := q.GetZone(ctx, id)
	if errors.Is(err, sql.ErrNoRows) || err == nil && !manages(a, z.AreaKey) {
		return z, ErrNotFound
	}
	return z, err
}

// Move puts servers of the zone's area into the zone (G2); with dryRun it
// only returns the effects (M-5). A zone or server outside the actor's
// areas is ErrNotFound, a server of another area InvalidError.
func (s *Service) Move(ctx context.Context, a Actor, zoneID string, serverIDs []string, dryRun bool) ([]Effect, error) {
	z, err := s.managed(ctx, a, zoneID, "zone.move")
	if err != nil {
		return nil, err
	}
	areas, err := serverAreas(ctx, s.st.Queries)
	if err != nil {
		return nil, err
	}
	ids := slices.Clone(serverIDs)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	for _, id := range ids {
		area, ok := areas[id]
		if !ok || !manages(a, area) {
			s.denied(ctx, a, "zone.move", zoneID, "not_found")
			return nil, ErrNotFound
		}
		if area != z.AreaKey {
			return nil, &InvalidError{Code: "zone.server_other_area", Detail: "server_ids: server " + id + " belongs to another area", Params: map[string]any{"id": id}}
		}
	}
	effects, err := s.moveEffects(ctx, z, ids)
	if err != nil || dryRun {
		return effects, err
	}
	err = s.write(ctx, func(q *sqlitedb.Queries, tx *sql.Tx) error {
		// The checks again in the transaction: the zone and the servers
		// may have gone to other admins since (Design 9.1).
		z, err := managedIn(ctx, q, a, zoneID)
		if err != nil {
			return err
		}
		areas, err := serverAreas(ctx, q)
		if err != nil {
			return err
		}
		for _, id := range ids {
			area, ok := areas[id]
			if !ok || !manages(a, area) {
				return ErrNotFound
			}
			if area != z.AreaKey {
				return ErrConflict
			}
		}
		for _, id := range ids {
			if err := q.SetServerZone(ctx, sqlitedb.SetServerZoneParams{ZoneID: zoneID, ID: id}); err != nil {
				return err
			}
		}
		return auditOK(ctx, tx, a, "zone.move", zoneID, map[string]any{"server_ids": ids})
	})
	if errors.Is(err, ErrNotFound) {
		s.denied(ctx, a, "zone.move", zoneID, "not_found")
	}
	return effects, err
}

// moveEffects: the people of the old zones lose the servers, those of the
// target zone gain them.
func (s *Service) moveEffects(ctx context.Context, z Zone, ids []string) ([]Effect, error) {
	q := s.st.Queries
	from := map[string][]string{}
	for _, id := range ids {
		r, err := q.GetLiveServerZone(ctx, id)
		if err != nil {
			return nil, err
		}
		if r.ZoneID != z.ID {
			from[r.ZoneID] = append(from[r.ZoneID], id)
		}
	}
	var out []Effect
	var moved []string
	for zone, srv := range from {
		moved = append(moved, srv...)
		users, err := q.ListZoneAssignmentUsers(ctx, zone)
		if err != nil {
			return nil, err
		}
		if len(users) > 0 {
			out = append(out, Effect{ZoneID: zone, Kind: "access_lost", UserIDs: users, ServerIDs: srv,
				Code: "effect.people_lose", Params: map[string]any{"count": len(users), "servers": len(srv)},
				Text: strconv.Itoa(len(users)) + " people of the old zone lose " + strconv.Itoa(len(srv)) + " servers"})
		}
	}
	slices.Sort(moved)
	users, err := q.ListZoneAssignmentUsers(ctx, z.ID)
	if err != nil {
		return nil, err
	}
	if len(users) > 0 && len(moved) > 0 {
		out = append(out, Effect{ZoneID: z.ID, Kind: "access_gained", UserIDs: users, ServerIDs: moved,
			Code: "effect.people_gain", Params: map[string]any{"count": len(users), "zone": z.Name, "servers": len(moved)},
			Text: strconv.Itoa(len(users)) + " people of " + z.Name + " gain " + strconv.Itoa(len(moved)) + " servers"})
	}
	slices.SortFunc(out, func(x, y Effect) int { return strings.Compare(x.ZoneID+x.Kind, y.ZoneID+y.Kind) })
	return out, nil
}
