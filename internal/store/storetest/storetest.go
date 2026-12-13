// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package storetest provides a migrated temporary database and test
// records for tests of other packages.
package storetest

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/NightDragon1/rconductor/internal/config"
	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store"
)

// New returns a store in a temporary directory with all migrations applied.
func New(t testing.TB) *store.Store {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "data"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	log := logging.New(io.Discard, "panel", config.Log{}).Module("db")
	if _, err := st.Migrate(ctx, log, store.MigrateOptions{}); err != nil {
		t.Fatal(err)
	}
	return st
}

// User describes a test user; empty fields get defaults.
type User struct {
	Pseudonym string
	// Role is rcon_admin or member (default). The roles of the old model
	// (server_admin, moderator, supporter) are stored as member: the role
	// on a server comes from ServerAdmin and Assign (Design 9.3).
	Role         string
	PasswordHash string // default "x", which matches no password
	Emergency    bool
	Disabled     bool
	CreatedBy    string
}

// CreateUser inserts u and returns its ID.
func CreateUser(t testing.TB, st *store.Store, u User) string {
	t.Helper()
	id, err := store.NewID()
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != "rcon_admin" {
		u.Role = "member"
	}
	if u.PasswordHash == "" {
		u.PasswordHash = "x"
	}
	now := store.Now()
	var disabled, createdBy any
	if u.Disabled {
		disabled = now
	}
	if u.CreatedBy != "" {
		createdBy = u.CreatedBy
	}
	if _, err := st.DB.ExecContext(context.Background(),
		`INSERT INTO users (id, pseudonym, role, password_hash, is_emergency, created_by, created_at, updated_at, disabled_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, u.Pseudonym, u.Role, u.PasswordHash, u.Emergency, createdBy, now, now, disabled,
	); err != nil {
		t.Fatalf("create user %s: %v", u.Pseudonym, err)
	}
	return id
}

// NoAdminZone returns the Unassigned zone of the servers without admin,
// added when it is missing: the zone of a new server (G2), for tests that
// insert servers themselves (servers.zone_id is NOT NULL).
func NoAdminZone(t testing.TB, st *store.Store) string {
	t.Helper()
	return unassignedZone(t, st, "")
}

func unassignedZone(t testing.TB, st *store.Store, area string) string {
	t.Helper()
	ctx := context.Background()
	var id string
	err := st.DB.QueryRowContext(ctx, `SELECT id FROM zones WHERE area_key = ? AND is_unassigned = 1 AND deleted_at IS NULL`, area).Scan(&id)
	if err == nil {
		return id
	}
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatal(err)
	}
	if id, err = store.NewID(); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, `INSERT INTO zones (id, area_key, name, is_unassigned, created_at) VALUES (?, ?, 'Unassigned', 1, ?)`,
		id, area, store.Now()); err != nil {
		t.Fatalf("add unassigned zone: %v", err)
	}
	return id
}

// CreateServer inserts a server without admin, in NoAdminZone, and
// returns its ID; id may be empty for a new one.
func CreateServer(t testing.TB, st *store.Store, id, name string) string {
	t.Helper()
	if id == "" {
		var err error
		if id, err = store.NewID(); err != nil {
			t.Fatal(err)
		}
	}
	now := store.Now()
	if _, err := st.DB.ExecContext(context.Background(), `INSERT INTO servers (id, name, zone_id, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		id, name, NoAdminZone(t, st), now, now); err != nil {
		t.Fatalf("create server %s: %v", name, err)
	}
	return id
}

// areaOf is the area key of a server: its admin IDs, sorted.
func areaOf(t testing.TB, st *store.Store, serverID string) string {
	t.Helper()
	rows, err := st.DB.QueryContext(context.Background(), `SELECT user_id FROM server_admins WHERE server_id = ? ORDER BY user_id`, serverID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	return strings.Join(ids, ",")
}

// ServerAdmin makes the user an admin of the servers (ROLE-012); each
// server moves to the Unassigned zone of its new area (M-1). Assign
// after ServerAdmin, as a change of the admins moves the servers.
func ServerAdmin(t testing.TB, st *store.Store, userID string, serverIDs ...string) {
	t.Helper()
	ctx := context.Background()
	for _, s := range serverIDs {
		if _, err := st.DB.ExecContext(ctx, `INSERT INTO server_admins (server_id, user_id, assigned_by, created_at) VALUES (?, ?, ?, ?)
			ON CONFLICT DO NOTHING`, s, userID, userID, store.Now()); err != nil {
			t.Fatalf("server admin: %v", err)
		}
		if _, err := st.DB.ExecContext(ctx, `UPDATE servers SET zone_id = ? WHERE id = ?`, unassignedZone(t, st, areaOf(t, st, s)), s); err != nil {
			t.Fatal(err)
		}
	}
}

// Assignment is a moderator or supporter on servers for Assign.
type Assignment struct {
	User string
	Role string // moderator (default) or supporter
	// List is the command list; empty for a new empty list.
	List string
	// Zone is an existing zone; empty for a new zone that takes Servers,
	// which must share one area.
	Zone                string
	Servers             []string
	MayManageSupporters bool
	Pending             bool // status pending_approval
}

// Assign gives a user a role with a list in a zone (ROLE-014) and returns
// the zone and the assignment.
func Assign(t testing.TB, st *store.Store, a Assignment) (zoneID, assignmentID string) {
	t.Helper()
	ctx := context.Background()
	if a.Role == "" {
		a.Role = "moderator"
	}
	now := store.Now()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := st.DB.ExecContext(ctx, q, args...); err != nil {
			t.Fatalf("assign: %v", err)
		}
	}
	newID := func() string {
		id, err := store.NewID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	zoneID = a.Zone
	area := ""
	if zoneID == "" {
		areas := []string{}
		for _, s := range a.Servers {
			areas = append(areas, areaOf(t, st, s))
		}
		if len(slices.Compact(slices.Sorted(slices.Values(areas)))) > 1 {
			t.Fatalf("assign: servers %v are in different areas", a.Servers)
		}
		if len(areas) > 0 {
			area = areas[0]
		}
		zoneID = newID()
		exec(`INSERT INTO zones (id, area_key, name, created_at) VALUES (?, ?, ?, ?)`, zoneID, area, "zone-"+zoneID[len(zoneID)-8:], now)
		for _, s := range a.Servers {
			exec(`UPDATE servers SET zone_id = ? WHERE id = ?`, zoneID, s)
		}
	} else if err := st.DB.QueryRowContext(ctx, `SELECT area_key FROM zones WHERE id = ?`, zoneID).Scan(&area); err != nil {
		t.Fatal(err)
	}
	if a.List == "" {
		a.List = newID()
		exec(`INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?)`,
			a.List, "list-"+a.List[len(a.List)-8:], a.User, area, now, now)
	}
	status := "active"
	if a.Pending {
		status = "pending_approval"
	}
	assignmentID = newID()
	exec(`INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, may_manage_supporters, status, assigned_by, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, assignmentID, a.User, zoneID, a.Role, a.List, a.MayManageSupporters, status, a.User, now)
	exec(`UPDATE users SET unassigned_since = NULL WHERE id = ?`, a.User)
	return zoneID, assignmentID
}
