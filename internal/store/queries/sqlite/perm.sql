-- Inputs of the permission module (Design 3.2, 4.3). Soft-deleted servers,
-- groups and lists and inactive owners never grant anything.

-- name: GetRightsUser :one
SELECT id, role, disabled_at, deleted_at FROM users WHERE id = ?;

-- name: ListActiveServerIDs :many
SELECT id FROM servers WHERE deleted_at IS NULL ORDER BY id;

-- name: ListCommandListEntries :many
SELECT e.path, e.passable FROM command_list_entries e
JOIN command_lists l ON l.id = e.command_list_id AND l.deleted_at IS NULL
WHERE e.command_list_id = ?
ORDER BY e.path;

-- Inputs of the management relation (Design 3.6).

-- name: ListManageCandidates :many
SELECT id, role, created_by FROM users WHERE deleted_at IS NULL;

-- Inputs of the rights model 1.4 (Design 9.3).

-- name: ListServerAdminServerIDs :many
-- The servers on which a user is server admin (ROLE-012).
SELECT s.id FROM server_admins sa
JOIN servers s ON s.id = sa.server_id AND s.deleted_at IS NULL
WHERE sa.user_id = ? ORDER BY s.id;

-- name: ListAssignmentServers :many
-- The servers of the active assignments of a user, with role and list
-- (ROLE-010, ROLE-011): through the zone of each server.
SELECT s.id AS server_id, a.role, a.command_list_id FROM assignments a
JOIN zones z ON z.id = a.zone_id AND z.deleted_at IS NULL
JOIN servers s ON s.zone_id = z.id AND s.deleted_at IS NULL
WHERE a.user_id = ? AND a.status = 'active'
ORDER BY s.id;

-- name: ListRoleHolders :many
-- Every active user with a role on a server of the model 1.4, for the
-- audiences of messages and the management relation (MSG-002, R3).
SELECT sa.user_id, sa.server_id, 'server_admin' AS role FROM server_admins sa
JOIN servers s ON s.id = sa.server_id AND s.deleted_at IS NULL
JOIN users u ON u.id = sa.user_id AND u.deleted_at IS NULL AND u.disabled_at IS NULL
UNION ALL
SELECT a.user_id, s.id AS server_id, a.role FROM assignments a
JOIN zones z ON z.id = a.zone_id AND z.deleted_at IS NULL
JOIN servers s ON s.zone_id = z.id AND s.deleted_at IS NULL
JOIN users u ON u.id = a.user_id AND u.deleted_at IS NULL AND u.disabled_at IS NULL
WHERE a.status = 'active';

-- name: ListZoneAssignees :many
-- Every assignment of a user who is not deleted, with the area of its
-- zone: the management relation of the model 1.4 (Design 9.3).
SELECT a.user_id, a.zone_id, z.area_key, a.role, a.status, a.may_manage_supporters FROM assignments a
JOIN zones z ON z.id = a.zone_id AND z.deleted_at IS NULL
JOIN users u ON u.id = a.user_id AND u.deleted_at IS NULL
ORDER BY a.user_id;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
