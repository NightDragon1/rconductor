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
	"log/slog"
	"slices"
	"strings"

	"github.com/NightDragon1/rconductor/internal/perm"
	"github.com/NightDragon1/rconductor/internal/store"
)

// ErrNotBuilt answers every function until its logic is built (contract
// first, plan 1.4 PR3).
var ErrNotBuilt = errors.New("zones: not built yet")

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

// Actor is who asks.
type Actor struct {
	UserID    string
	RCONAdmin bool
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
	return "", ErrNotBuilt
}

// ZonesOfArea lists the zones of an area, the Unassigned zone first.
func (s *Service) ZonesOfArea(ctx context.Context, areaKey string) ([]Zone, error) {
	return nil, ErrNotBuilt
}

// ZoneByID returns a zone that is not deleted.
func (s *Service) ZoneByID(ctx context.Context, id string) (Zone, error) {
	return Zone{}, ErrNotBuilt
}

// ActorAreas lists the areas in which the actor is a server admin; for
// the RCON admin all areas. Every check of visibility and every write in
// the users package starts here.
func (s *Service) ActorAreas(ctx context.Context, a Actor) ([]string, error) {
	return nil, ErrNotBuilt
}

// CanManageZone reports whether the actor manages the zone: RCON admin, or
// a server admin of its area.
func (s *Service) CanManageZone(ctx context.Context, a Actor, zoneID string) (bool, error) {
	return false, ErrNotBuilt
}

// CanManageSupporters reports whether the actor may manage supporters in
// the zone: as above, or a moderator with an active assignment there that
// may manage supporters while supporters are enabled (D-130).
func (s *Service) CanManageSupporters(ctx context.Context, a Actor, zoneID string) (bool, error) {
	return false, ErrNotBuilt
}

// LeaveServerAdmin takes the actor out as admin of the servers, as a
// change of the admin assignment by himself (M-2, M-6 a), in tx.
func (s *Service) LeaveServerAdmin(ctx context.Context, tx *sql.Tx, a Actor, serverIDs []string) error {
	return ErrNotBuilt
}

// OnZoneMoved registers a hook that runs in the transaction of every move
// of a zone into another area (M-8, D-140).
func (s *Service) OnZoneMoved(f func(ctx context.Context, tx *sql.Tx, ev ZoneMoved) error) {
	s.onMoved = append(s.onMoved, f)
}
