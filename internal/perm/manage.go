// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

package perm

import (
	"context"
	"fmt"

	"github.com/NightDragon1/rconductor/internal/store/sqlitedb"
)

type sqlitedbUser = sqlitedb.ListManageCandidatesRow

// Actor is the user who performs an administration request.
type Actor struct {
	ID   string
	Role Role
}

// Managed returns the IDs of the users actor may manage (Design 9.3,
// D-141): the RCON admin every account but RCON admins; a server admin the
// people with an assignment in a zone of his areas; a moderator who may
// manage supporters, while supporters are enabled, the supporters of the
// zones of that assignment. Soft-deleted users are never managed; disabled
// users are.
func (c *Checker) Managed(ctx context.Context, actor Actor) (map[string]bool, error) {
	return c.ManagedTx(ctx, c.st.Queries, actor)
}

// ManagedTx is Managed read through q, such as the queries of the writing
// transaction, so that a change in between cannot widen what is managed.
func (c *Checker) ManagedTx(ctx context.Context, q *sqlitedb.Queries, actor Actor) (map[string]bool, error) {
	users, err := q.ListManageCandidates(ctx)
	if err != nil {
		return nil, fmt.Errorf("load users: %w", err)
	}
	return c.managedV2(ctx, q, actor, users)
}

// MayManageUsers reports whether actor may use the user administration at
// all (Design 9.3): the RCON admin, a server admin of any server, a
// moderator with an assignment that may manage supporters while
// supporters are enabled (D-130, D-125).
func (c *Checker) MayManageUsers(ctx context.Context, actor Actor) (bool, error) {
	if actor.Role == RCONAdmin {
		return true, nil
	}
	return c.mayManageUsersV2(ctx, actor.ID)
}

// Manages reports whether actor may manage the user target.
func (c *Checker) Manages(ctx context.Context, actor Actor, target string) (bool, error) {
	m, err := c.Managed(ctx, actor)
	if err != nil {
		return false, err
	}
	return m[target], nil
}
