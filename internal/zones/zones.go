// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package zones holds the structure of the rights model 1.4 (Design 9):
// the admins of each server, the areas that follow from them and the zones
// of an area. Other packages read and check the structure only through
// this interface (Design 9.8); the logic of the admin assignment (M-1 to
// M-12) lives here too.
package zones

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// ErrNotFound is a zone or server outside the caller's areas, or none.
var ErrNotFound = errors.New("zones: not found")

// Zone is one zone of an area.
type Zone struct {
	ID           string
	AreaKey      string
	Name         string
	IsUnassigned bool
	SayPrefix    string
	Version      int64
	ServerIDs    []string
}

// Actor is who asks. Role, session and request only name him in the log
// and the audit of a change; rights follow from UserID and RCONAdmin.
type Actor struct {
	UserID    string
	RCONAdmin bool
	Role      string
	Pseudonym string
	SessionID string
	// SessionRef and RequestID tie a refusal in the log to the request.
	SessionRef string
	RequestID  string
}

// ZoneMoved tells that a zone went from one area to another (M-2, M-8):
// the invitations move with it, and the people affected get a message
// (D-140).
type ZoneMoved struct {
	ZoneID   string
	FromArea string
	ToArea   string
	ActorID  string
}

// Service reads and changes the structure.
type Service struct {
	st      *store.Store
	perm    *perm.Checker
	log     *slog.Logger
	onMoved []func(ctx context.Context, tx *sql.Tx, ev ZoneMoved) error
	// beforeWrite, set only by tests, runs before each writing transaction.
	beforeWrite func()
}

// New returns the service.
func New(st *store.Store, checker *perm.Checker, log *slog.Logger) *Service {
	return &Service{st: st, perm: checker, log: log}
}

// AreaKey is the canonical key of an admin set: the sorted user IDs,
// joined by commas; empty for no admin (Design 9.1).
func AreaKey(adminIDs []string) string {
	ids := slices.Clone(adminIDs)
	slices.Sort(ids)
	return strings.Join(slices.Compact(ids), ",")
}

// AdminsOf splits an area key into its admin IDs.
func AdminsOf(areaKey string) []string {
	if areaKey == "" {
		return nil
	}
	return strings.Split(areaKey, ",")
}

// AreaOf returns the area of a server.
func (s *Service) AreaOf(ctx context.Context, serverID string) (string, error) {
	return areaOf(ctx, s.st.Queries, serverID)
}

func areaOf(ctx context.Context, q *sqlitedb.Queries, serverID string) (string, error) {
	if _, err := q.GetLiveServerZone(ctx, serverID); errors.Is(err, sql.ErrNoRows) {
		return "", ErrNotFound
	} else if err != nil {
		return "", fmt.Errorf("load server: %w", err)
	}
	ids, err := q.ListAdminsOfServer(ctx, serverID)
	if err != nil {
		return "", fmt.Errorf("load admins: %w", err)
	}
	return AreaKey(ids), nil
}

// serverAreas maps every server that is not deleted to its area.
func serverAreas(ctx context.Context, q *sqlitedb.Queries) (map[string]string, error) {
	srv, err := q.ListZonedServers(ctx)
	if err != nil {
		return nil, fmt.Errorf("load servers: %w", err)
	}
	rows, err := q.ListServerAdmins(ctx)
	if err != nil {
		return nil, fmt.Errorf("load admins: %w", err)
	}
	admins := map[string][]string{}
	for _, r := range rows {
		admins[r.ServerID] = append(admins[r.ServerID], r.UserID)
	}
	out := make(map[string]string, len(srv))
	for _, r := range srv {
		out[r.ID] = AreaKey(admins[r.ID])
	}
	return out, nil
}

func toZone(z sqlitedb.Zone, serverIDs []string) Zone {
	return Zone{ID: z.ID, AreaKey: z.AreaKey, Name: z.Name, IsUnassigned: z.IsUnassigned == 1,
		SayPrefix: z.SayPrefix, Version: z.Version, ServerIDs: serverIDs}
}

func zoneByID(ctx context.Context, q *sqlitedb.Queries, id string) (Zone, error) {
	z, err := q.GetZone(ctx, id)
	if errors.Is(err, sql.ErrNoRows) {
		return Zone{}, ErrNotFound
	}
	if err != nil {
		return Zone{}, fmt.Errorf("load zone: %w", err)
	}
	ids, err := q.ListZoneServers(ctx, id)
	if err != nil {
		return Zone{}, fmt.Errorf("load zone servers: %w", err)
	}
	return toZone(z, ids), nil
}

// ZonesOfArea lists the zones of an area, the Unassigned zone first.
func (s *Service) ZonesOfArea(ctx context.Context, areaKey string) ([]Zone, error) {
	rows, err := s.st.Queries.ListZonesOfArea(ctx, areaKey)
	if err != nil {
		return nil, fmt.Errorf("load zones: %w", err)
	}
	out := make([]Zone, 0, len(rows))
	for _, r := range rows {
		ids, err := s.st.Queries.ListZoneServers(ctx, r.ID)
		if err != nil {
			return nil, fmt.Errorf("load zone servers: %w", err)
		}
		out = append(out, toZone(r, ids))
	}
	return out, nil
}

// ZoneByID returns a zone that is not deleted.
func (s *Service) ZoneByID(ctx context.Context, id string) (Zone, error) {
	return zoneByID(ctx, s.st.Queries, id)
}

// ZoneByIDIn is ZoneByID read through q, such as the queries of a writing
// transaction: a check repeated under the write lock needs no second
// connection.
func (s *Service) ZoneByIDIn(ctx context.Context, q *sqlitedb.Queries, id string) (Zone, error) {
	return zoneByID(ctx, q, id)
}

// ActorAreas lists the areas in which the actor is a server admin; for
// the RCON admin all areas. Every check of visibility and every write in
// the users package starts here.
func (s *Service) ActorAreas(ctx context.Context, a Actor) ([]string, error) {
	return s.ActorAreasIn(ctx, s.st.Queries, a)
}

// ActorAreasIn is ActorAreas read through q.
func (s *Service) ActorAreasIn(ctx context.Context, q *sqlitedb.Queries, a Actor) ([]string, error) {
	areas, err := serverAreas(ctx, q)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, k := range areas {
		if a.RCONAdmin || slices.Contains(AdminsOf(k), a.UserID) {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// CanManageZone reports whether the actor manages the zone: RCON admin, or
// a server admin of its area. A zone that does not exist is ErrNotFound.
func (s *Service) CanManageZone(ctx context.Context, a Actor, zoneID string) (bool, error) {
	return s.CanManageZoneIn(ctx, s.st.Queries, a, zoneID)
}

// CanManageZoneIn is CanManageZone read through q.
func (s *Service) CanManageZoneIn(ctx context.Context, q *sqlitedb.Queries, a Actor, zoneID string) (bool, error) {
	z, err := q.GetZone(ctx, zoneID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, fmt.Errorf("load zone: %w", err)
	}
	return manages(a, z.AreaKey), nil
}

// manages reports whether the actor is an admin of the area (all admins of
// an area are equal, ROLE-013) or the RCON admin (R4).
func manages(a Actor, areaKey string) bool {
	return a.RCONAdmin || (a.UserID != "" && slices.Contains(AdminsOf(areaKey), a.UserID))
}

// CanManageSupporters reports whether the actor may manage supporters in
// the zone: as above, or a moderator with an active assignment there that
// may manage supporters while supporters are enabled (D-130).
func (s *Service) CanManageSupporters(ctx context.Context, a Actor, zoneID string) (bool, error) {
	return s.CanManageSupportersIn(ctx, s.st.Queries, a, zoneID)
}

// CanManageSupportersIn is CanManageSupporters read through q.
func (s *Service) CanManageSupportersIn(ctx context.Context, q *sqlitedb.Queries, a Actor, zoneID string) (bool, error) {
	ok, err := s.CanManageZoneIn(ctx, q, a, zoneID)
	if err != nil || ok {
		return ok, err
	}
	may, err := q.GetManagingAssignment(ctx, sqlitedb.GetManagingAssignmentParams{UserID: a.UserID, ZoneID: zoneID})
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("load assignment: %w", err)
	}
	return may == 1 && s.perm.SupportersOnTx(ctx, q), nil
}

// OnZoneMoved registers a hook that runs in the transaction of every move
// of a zone into another area (M-8, D-140).
func (s *Service) OnZoneMoved(f func(ctx context.Context, tx *sql.Tx, ev ZoneMoved) error) {
	s.onMoved = append(s.onMoved, f)
}
