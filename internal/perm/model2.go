// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package perm

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

// computeV2 resolves the rights of the model 1.4 per server (Design 9.3,
// R1, G3): an entry in server_admins makes a server admin; otherwise the
// active assignment of the user in the zone of the server gives the role
// and the list, a supporter only the passable commands while supporters
// are enabled. users.role counts only as rcon_admin: any other value,
// such as the placeholder of a new account (D-147), grants nothing.
func (c *Checker) computeV2(ctx context.Context, q *sqlitedb.Queries, r *Rights) error {
	admin, err := q.ListServerAdminServerIDs(ctx, r.UserID)
	if err != nil {
		return fmt.Errorf("load server admins: %w", err)
	}
	r.Role = ""
	for _, id := range admin {
		r.servers[id] = ServerRights{AllCommands: true, Agent: true, role: ServerAdmin}
		r.Role = ServerAdmin
	}
	rows, err := q.ListAssignmentServers(ctx, r.UserID)
	if err != nil {
		return fmt.Errorf("load assignments: %w", err)
	}
	supporters := false
	lists := map[string]list{}
	for _, a := range rows {
		if _, ok := r.servers[a.ServerID]; ok {
			continue // server admin before a zone role (R1)
		}
		role := Role(a.Role)
		if role == Supporter {
			if !supporters {
				if !c.supportersOn(ctx, q) {
					continue
				}
				supporters = true
			}
		}
		l, ok := lists[a.CommandListID]
		if !ok {
			if l, err = listEntries(ctx, q, a.CommandListID); err != nil {
				return err
			}
			lists[a.CommandListID] = l
		}
		sr := ServerRights{Commands: l.paths(role == Supporter), role: role}
		if role == Moderator {
			sr.Passable = l.paths(true)
		}
		r.servers[a.ServerID] = sr
		if r.Role == "" || role.Above(r.Role) {
			r.Role = role
		}
	}
	return nil
}

func listEntries(ctx context.Context, q *sqlitedb.Queries, id string) (list, error) {
	rows, err := q.ListCommandListEntries(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("load command list: %w", err)
	}
	l := list{}
	for _, e := range rows {
		l[e.Path] = e.Passable == 1
	}
	return l, nil
}

// ServersWithRole lists the servers on which the user of r has the role,
// sorted; for the RCON admin with role RCONAdmin all of his servers. This
// is the scope of a role (R3, ROLE-009, AUD-004, MSG-002).
func (r *Rights) ServersWithRole(role Role) []string {
	var out []string
	for _, id := range r.ServerIDs() {
		if r.RoleOn(id) == role {
			out = append(out, id)
		}
	}
	return out
}

// RoleHolders returns the active users who have one of the roles on at
// least one of the servers, sorted; with servers nil on any server. It
// reads the model 1.4 and serves the audiences of messages (MSG-002): a
// server admin writes to the moderators and supporters on the servers
// where he is server admin (R3).
func (c *Checker) RoleHolders(ctx context.Context, q *sqlitedb.Queries, servers []string, roles ...Role) ([]string, error) {
	rows, err := q.ListRoleHolders(ctx)
	if err != nil {
		return nil, fmt.Errorf("load role holders: %w", err)
	}
	admins := map[[2]string]bool{}
	for _, h := range rows {
		if Role(h.Role) == ServerAdmin {
			admins[[2]string{h.UserID, h.ServerID}] = true
		}
	}
	supporters := !slices.Contains(roles, Supporter) || c.supportersOn(ctx, q)
	var out []string
	for _, h := range rows {
		role := Role(h.Role)
		// Server admin before a zone role (R1); supporters only while on.
		if role != ServerAdmin && admins[[2]string{h.UserID, h.ServerID}] {
			continue
		}
		if !slices.Contains(roles, role) || (role == Supporter && !supporters) {
			continue
		}
		if servers != nil && !slices.Contains(servers, h.ServerID) {
			continue
		}
		out = append(out, h.UserID)
	}
	slices.Sort(out)
	return slices.Compact(out), nil
}

// adminsOf splits an area key (zones.AreaKey) into its admin IDs.
func adminsOf(areaKey string) []string {
	if areaKey == "" {
		return nil
	}
	return strings.Split(areaKey, ",")
}

// managedV2 is the management relation of the model 1.4 (Design 9.3,
// D-141): the RCON admin every account but RCON admins; a server admin
// the people with an assignment in a zone of his areas; a moderator who
// may manage supporters, while supporters are enabled, the supporters of
// the zones of that assignment. Users without an assignment (D-125) are
// listed by the users module, not here.
func (c *Checker) managedV2(ctx context.Context, q *sqlitedb.Queries, actor Actor, users []sqlitedbUser) (map[string]bool, error) {
	out := map[string]bool{}
	for _, u := range users {
		if u.ID == actor.ID && Role(u.Role) == RCONAdmin {
			for _, o := range users {
				if Role(o.Role) != RCONAdmin {
					out[o.ID] = true
				}
			}
			return out, nil
		}
	}
	rows, err := q.ListZoneAssignees(ctx)
	if err != nil {
		return nil, fmt.Errorf("load assignments: %w", err)
	}
	supporterZones := map[string]bool{}
	for _, a := range rows {
		if a.UserID == actor.ID && a.Role == string(Moderator) && a.Status == "active" && a.MayManageSupporters == 1 {
			supporterZones[a.ZoneID] = true
		}
	}
	if len(supporterZones) > 0 && !c.supportersOn(ctx, q) {
		clear(supporterZones)
	}
	for _, a := range rows {
		if a.UserID == actor.ID {
			continue
		}
		if slices.Contains(adminsOf(a.AreaKey), actor.ID) || (a.Role == string(Supporter) && supporterZones[a.ZoneID]) {
			out[a.UserID] = true
		}
	}
	return out, nil
}

// mayManageUsersV2: in the model 1.4 a server admin of any server, or a
// moderator with an active assignment that may manage supporters while
// supporters are enabled (D-130, D-125).
func (c *Checker) mayManageUsersV2(ctx context.Context, userID string) (bool, error) {
	q := c.st.Queries
	if u, err := q.GetRightsUser(ctx, userID); err != nil || u.DisabledAt.Valid || u.DeletedAt.Valid {
		return false, nil //nolint:nilerr // an unknown user manages nobody
	}
	ids, err := q.ListServerAdminServerIDs(ctx, userID)
	if err != nil {
		return false, fmt.Errorf("load server admins: %w", err)
	}
	if len(ids) > 0 {
		return true, nil
	}
	rows, err := q.ListZoneAssignees(ctx)
	if err != nil {
		return false, fmt.Errorf("load assignments: %w", err)
	}
	for _, a := range rows {
		if a.UserID == userID && a.Role == string(Moderator) && a.Status == "active" && a.MayManageSupporters == 1 {
			return c.supportersOn(ctx, q), nil
		}
	}
	return false, nil
}

// TopRole is the role an action checks before it looks anything up
// (revision 2.4 candidate 14): the account role in the old model; in the
// model 1.4 the RCON admin, else the highest role the user has on any
// server. The role on the server itself comes with the scope (RoleOn).
func (c *Checker) TopRole(ctx context.Context, a Actor) (Role, error) {
	if a.Role == RCONAdmin || !c.ModelV2() {
		return a.Role, nil
	}
	r, err := c.For(ctx, a.ID)
	if err != nil {
		return "", err
	}
	return r.Role, nil
}

// IsAdmin reports whether a role administers servers: RCON admin or
// server admin.
func IsAdmin(r Role) bool { return r == RCONAdmin || r == ServerAdmin }
