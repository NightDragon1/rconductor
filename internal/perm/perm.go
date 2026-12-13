// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// Package perm is the only place that decides about permissions (Design
// 3.1, Architecture 4). Rights are computed from the database per user,
// cached in memory and dropped on every change; everything that is not
// explicitly allowed is denied.
package perm

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sync"

	"github.com/NightDragon1/rconductor/internal/logging"
	"github.com/NightDragon1/rconductor/internal/store"
	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// Role is one of the four fixed roles (ROLE-001).
type Role string

// The roles, from highest to lowest.
const (
	RCONAdmin   Role = "rcon_admin"
	ServerAdmin Role = "server_admin"
	Moderator   Role = "moderator"
	Supporter   Role = "supporter"
)

// Roles lists all roles from highest to lowest.
var Roles = []Role{RCONAdmin, ServerAdmin, Moderator, Supporter}

// Valid reports whether r is one of the four roles.
func (r Role) Valid() bool { return slices.Contains(Roles, r) }

// rank is 0 for the highest role and grows downwards; invalid roles rank
// below everything.
func (r Role) rank() int {
	if i := slices.Index(Roles, r); i >= 0 {
		return i
	}
	return len(Roles)
}

// Above reports whether r is strictly higher than o (ROLE-008).
func (r Role) Above(o Role) bool { return r.Valid() && r.rank() < o.rank() }

// SettingSupportersEnabled is the global supporter switch (ROLE-006); off
// by default, so supporters exist only after the RCON admin allows them.
const SettingSupportersEnabled = "supporters.enabled"

// EnsureDefaults stores the default permission settings unless they exist.
func EnsureDefaults(ctx context.Context, st *store.Store) error {
	_, err := st.EnsureDefault(ctx, SettingSupportersEnabled, false)
	return err
}

// ServerRights are the rights of one user on one server.
type ServerRights struct {
	// AllCommands allows any command (RCON admin and server admin).
	AllCommands bool
	// Commands are the allowed token paths otherwise, sorted.
	Commands []string
	// Passable are the paths a moderator may pass on to supporters.
	Passable []string
	// Agent allows start, stop, restart and logs via the agent (AGT-008).
	Agent bool
	// role is the role on this server in the model 1.4 (ROLE-011).
	role Role
}

// Rights are the computed rights of one user. Role is the role of the
// account in the old model; in the model 1.4 the highest role the user has
// on any server (RCONAdmin only for the account role rcon_admin), or none.
type Rights struct {
	UserID  string
	Role    Role
	servers map[string]ServerRights
}

// Server returns the rights on a server; ok is false if the server is
// outside the scope, which callers answer with 404 (Design 3.1).
func (r *Rights) Server(id string) (ServerRights, bool) {
	s, ok := r.servers[id]
	return s, ok
}

// RoleOn is the role of the user on a server (ROLE-011): with the old
// model the user's one role on every server of his scope, none outside.
// Code that asks for a role asks it here, per server, never users.role
// (Design 9.3).
func (r *Rights) RoleOn(serverID string) Role {
	if r.Role == RCONAdmin {
		return RCONAdmin
	}
	if s, ok := r.servers[serverID]; ok {
		if s.role != "" {
			return s.role
		}
		return r.Role
	}
	return ""
}

// ServerIDs returns the servers in scope, sorted.
func (r *Rights) ServerIDs() []string {
	ids := make([]string, 0, len(r.servers))
	for id := range r.servers {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

// Checker computes and caches rights.
type Checker struct {
	st  *store.Store
	log *slog.Logger

	mu      sync.Mutex
	gen     uint64
	cache   map[string]*Rights
	watches []func()
	modelV2 bool
}

// OnInvalidate registers f to run after every Invalidate, for example to
// check open WebSocket subscriptions again (Design 2.3). f runs in its own
// goroutine.
func (c *Checker) OnInvalidate(f func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.watches = append(c.watches, f)
}

// RoleOn is the role of a user on a server, read through the cache.
func (c *Checker) RoleOn(ctx context.Context, userID, serverID string) (Role, error) {
	r, err := c.For(ctx, userID)
	if err != nil {
		return "", err
	}
	return r.RoleOn(serverID), nil
}

// UseModelV2 switches the rights model 1.4 on (flag model.v2, Design 9).
// Only the test constructor of the panel calls it, never a setting or the
// environment; the flag goes with the migration 00027.
func (c *Checker) UseModelV2() {
	c.mu.Lock()
	c.modelV2 = true
	c.mu.Unlock()
}

// ModelV2 reports whether the rights model 1.4 is on.
func (c *Checker) ModelV2() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.modelV2
}

// NewChecker returns a checker on st.
func NewChecker(st *store.Store, log *slog.Logger) *Checker {
	return &Checker{st: st, log: log, cache: map[string]*Rights{}}
}

// Invalidate drops all cached rights. Every change to users, groups,
// memberships, scopes, grants, lists, servers or the supporter switch must
// call it after commit; scopes shrink for everyone below at once (Design
// 3.2).
func (c *Checker) Invalidate() {
	c.mu.Lock()
	c.gen++
	clear(c.cache)
	watches := append([]func(){}, c.watches...)
	c.mu.Unlock()
	for _, f := range watches {
		go f()
	}
}

// FreshTx computes the rights of a user past the cache, read through q of
// a writing transaction: the transaction holds the write lock, so no change
// of a scope can come between the check and the commit, and the read needs
// no second connection (ROLE-003).
func (c *Checker) FreshTx(ctx context.Context, q *sqlitedb.Queries, userID string) (*Rights, error) {
	return c.compute(ctx, q, userID)
}

// For returns the rights of a user. Unknown, disabled and deleted users
// have no rights at all.
func (c *Checker) For(ctx context.Context, userID string) (*Rights, error) {
	c.mu.Lock()
	if r, ok := c.cache[userID]; ok {
		c.mu.Unlock()
		return r, nil
	}
	gen := c.gen
	c.mu.Unlock()

	r, err := c.compute(ctx, c.st.Queries, userID)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	if c.gen == gen {
		c.cache[userID] = r
	}
	c.mu.Unlock()
	c.log.Info("rights computed", logging.Event(logging.PermRecomputed),
		slog.String("user_id", userID), slog.String(logging.KeyRole, string(r.Role)),
		slog.Int("servers", len(r.servers)))
	return r, nil
}

func (c *Checker) compute(ctx context.Context, q *sqlitedb.Queries, userID string) (*Rights, error) {
	u, err := q.GetRightsUser(ctx, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return &Rights{UserID: userID, servers: map[string]ServerRights{}}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load user for rights: %w", err)
	}
	r := &Rights{UserID: userID, Role: Role(u.Role), servers: map[string]ServerRights{}}
	if u.DisabledAt.Valid || u.DeletedAt.Valid {
		return r, nil
	}
	// The model 1.4 knows no account role but rcon_admin (D-147).
	if r.Role != RCONAdmin && c.ModelV2() {
		if err := c.computeV2(ctx, q, r); err != nil {
			return nil, err
		}
		return r, nil
	}
	if !r.Role.Valid() {
		return r, nil
	}

	switch r.Role {
	case RCONAdmin, ServerAdmin:
		ids, err := c.adminServers(ctx, q, userID, r.Role)
		if err != nil {
			return nil, err
		}
		for _, id := range ids {
			r.servers[id] = ServerRights{AllCommands: true, Agent: true}
		}
	case Moderator:
		lists, err := c.moderatorLists(ctx, q, userID)
		if err != nil {
			return nil, err
		}
		for id, l := range lists {
			r.servers[id] = ServerRights{Commands: l.paths(false), Passable: l.paths(true)}
		}
	case Supporter:
		if err := c.supporterRights(ctx, q, userID, r); err != nil {
			return nil, err
		}
	}
	return r, nil
}

// adminServers returns all servers for the RCON admin and the scope of a
// server admin (ROLE-002, ROLE-003).
func (c *Checker) adminServers(ctx context.Context, q *sqlitedb.Queries, userID string, role Role) ([]string, error) {
	var ids []string
	var err error
	if role == RCONAdmin {
		ids, err = q.ListActiveServerIDs(ctx)
	} else {
		ids, err = q.ListAdminScopeServerIDs(ctx, userID)
	}
	if err != nil {
		return nil, fmt.Errorf("load admin scope: %w", err)
	}
	return ids, nil
}

// list is a command list as union of entries: path → passable.
type list map[string]bool

func (l list) paths(passableOnly bool) []string {
	out := []string{}
	for p, passable := range l {
		if !passableOnly || passable {
			out = append(out, p)
		}
	}
	slices.Sort(out)
	return out
}

// moderatorLists returns, per server, the union of the lists of all
// moderator groups through which the moderator has that server (ROLE-010),
// limited to the scope of each group's owner (Design 3.2).
func (c *Checker) moderatorLists(ctx context.Context, q *sqlitedb.Queries, userID string) (map[string]list, error) {
	grants, err := q.ListModeratorGrants(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("load grants: %w", err)
	}
	ownerScope := map[string]map[string]bool{}
	entries := map[string]list{}
	out := map[string]list{}
	for _, g := range grants {
		scope, ok := ownerScope[g.OwnerID]
		if !ok {
			if scope, err = c.ownerScope(ctx, q, g.OwnerID); err != nil {
				return nil, err
			}
			ownerScope[g.OwnerID] = scope
		}
		if !scope[g.ServerID] {
			continue
		}
		l := list{}
		if g.CommandListID.Valid {
			if l, ok = entries[g.CommandListID.String]; !ok {
				rows, err := q.ListCommandListEntries(ctx, g.CommandListID.String)
				if err != nil {
					return nil, fmt.Errorf("load command list: %w", err)
				}
				l = list{}
				for _, e := range rows {
					l[e.Path] = e.Passable == 1
				}
				entries[g.CommandListID.String] = l
			}
		}
		merged := out[g.ServerID]
		if merged == nil {
			merged = list{}
			out[g.ServerID] = merged
		}
		for p, passable := range l {
			merged[p] = merged[p] || passable
		}
	}
	return out, nil
}

// ownerScope is the server set of the owner of a moderator group: an
// active RCON admin or server admin; any other owner grants nothing.
func (c *Checker) ownerScope(ctx context.Context, q *sqlitedb.Queries, ownerID string) (map[string]bool, error) {
	o, err := q.GetRightsUser(ctx, ownerID)
	if errors.Is(err, sql.ErrNoRows) {
		return map[string]bool{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load group owner: %w", err)
	}
	role := Role(o.Role)
	if o.DisabledAt.Valid || o.DeletedAt.Valid || (role != RCONAdmin && role != ServerAdmin) {
		return map[string]bool{}, nil
	}
	ids, err := c.adminServers(ctx, q, ownerID, role)
	if err != nil {
		return nil, err
	}
	set := make(map[string]bool, len(ids))
	for _, id := range ids {
		set[id] = true
	}
	return set, nil
}

// supporterRights gives a supporter, per assigned server, the passable
// commands of the list that applies to his moderator there (ROLE-007).
// Nothing applies while the global switch is off or the moderator is not
// allowed to have supporters (ROLE-006).
func (c *Checker) supporterRights(ctx context.Context, q *sqlitedb.Queries, userID string, r *Rights) error {
	if !c.supportersOn(ctx, q) {
		return nil
	}
	grants, err := q.ListSupporterGrants(ctx, userID)
	if err != nil {
		return fmt.Errorf("load supporter grants: %w", err)
	}
	moderators := map[string]map[string]list{}
	for _, g := range grants {
		lists, ok := moderators[g.ModeratorID]
		if !ok {
			m, err := q.GetRightsUser(ctx, g.ModeratorID)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				lists = nil
			case err != nil:
				return fmt.Errorf("load moderator: %w", err)
			case m.DisabledAt.Valid || m.DeletedAt.Valid || Role(m.Role) != Moderator || m.SupportersAllowed != 1:
				lists = nil
			default:
				if lists, err = c.moderatorLists(ctx, q, g.ModeratorID); err != nil {
					return err
				}
			}
			moderators[g.ModeratorID] = lists
		}
		l, ok := lists[g.ServerID]
		if !ok {
			continue // the server left the moderator's scope
		}
		s := r.servers[g.ServerID]
		s.Commands = mergeSorted(s.Commands, l.paths(true))
		r.servers[g.ServerID] = s
	}
	return nil
}

func mergeSorted(a, b []string) []string {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// VisibleAuthors lists the roles whose commands a viewer sees in the
// history and the live console of a server in scope (ROLE-009, D-067):
// the RCON admin all; a server admin those of server admins, moderators
// and supporters; moderators and supporters those of each other, as one
// pool. Commands of RCON admins only RCON admins see.
func VisibleAuthors(viewer Role) []Role {
	switch viewer {
	case RCONAdmin:
		return []Role{RCONAdmin, ServerAdmin, Moderator, Supporter}
	case ServerAdmin:
		return []Role{ServerAdmin, Moderator, Supporter}
	case Moderator, Supporter:
		return []Role{Moderator, Supporter}
	}
	return nil
}

// AuthorRole is the role a command counts with: the role at the time of
// the command; for entries of 1.0 without it the role stored with the
// user, also of a deleted one (soft delete, D-028); only without any user
// record an RCON admin's, so that nobody else sees it (D-067).
func AuthorRole(atTime, current string, userExists bool) Role {
	switch {
	case atTime != "":
		return Role(atTime)
	case userExists && current != "":
		return Role(current)
	}
	return RCONAdmin
}

// CommandVisible reports whether the user of r may see a command of a
// role on a server: in scope, and the role among VisibleAuthors.
func (r *Rights) CommandVisible(serverID string, author Role) bool {
	if _, ok := r.Server(serverID); !ok {
		return false
	}
	return slices.Contains(VisibleAuthors(r.RoleOn(serverID)), author)
}

// AuthorRank and MinVisibleRank are VisibleAuthors as numbers, for the
// query of the history: a viewer sees the commands of authors whose rank
// is at least his minimum. A test keeps both equal.
func AuthorRank(author Role) int {
	switch author {
	case ServerAdmin:
		return 1
	case Moderator, Supporter:
		return 2
	}
	return 0
}

// MinVisibleRank is the lowest author rank a viewer sees; above every rank
// for an unknown viewer.
func MinVisibleRank(viewer Role) int {
	switch viewer {
	case RCONAdmin:
		return 0
	case ServerAdmin:
		return 1
	case Moderator, Supporter:
		return 2
	}
	return 3
}

// SupportersOnTx reads the switch supporters.enabled through q of a
// writing transaction: off when it is missing, broken or cannot be read,
// the failure logged (ROLE-006, D-109).
func (c *Checker) SupportersOnTx(ctx context.Context, q *sqlitedb.Queries) bool {
	return c.supportersOn(ctx, q)
}

func (c *Checker) supportersOn(ctx context.Context, q *sqlitedb.Queries) bool {
	var on bool
	return c.st.LoggedSettingQ(ctx, q, c.log, SettingSupportersEnabled, &on) == nil && on
}
