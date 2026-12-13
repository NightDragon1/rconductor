-- Inputs of the permission module (Design 3.2, 4.3). Soft-deleted servers,
-- groups and lists and inactive owners never grant anything.

-- name: GetRightsUser :one
SELECT id, role, supporters_allowed, disabled_at, deleted_at FROM users WHERE id = ?;

-- name: ListActiveServerIDs :many
SELECT id FROM servers WHERE deleted_at IS NULL ORDER BY id;

-- name: ListAdminScopeServerIDs :many
SELECT s.id FROM admin_scopes a
JOIN servers s ON s.id = a.server_id AND s.deleted_at IS NULL
WHERE a.user_id = sqlc.arg(user_id)
UNION
SELECT s.id FROM admin_scopes a
JOIN server_groups g ON g.id = a.server_group_id AND g.deleted_at IS NULL
JOIN server_group_members m ON m.server_group_id = g.id
JOIN servers s ON s.id = m.server_id AND s.deleted_at IS NULL
WHERE a.user_id = sqlc.arg(user_id);

-- Servers a moderator reaches through grants of moderator groups he is a
-- member of: grants to the whole group, or to him by name. Each row names
-- the group's command list and owner, the responsible server admin.
-- name: ListModeratorGrants :many
SELECT DISTINCT s.id AS server_id, g.id AS group_id, g.command_list_id, g.owner_id
FROM grants gr
JOIN user_groups g ON g.id = gr.user_group_id AND g.kind = 'moderator' AND g.deleted_at IS NULL
JOIN user_group_members m ON m.user_group_id = g.id AND m.user_id = sqlc.arg(user_id)
JOIN servers s ON s.deleted_at IS NULL AND (
    s.id = gr.server_id OR s.id IN (
        SELECT sgm.server_id FROM server_group_members sgm
        JOIN server_groups sg ON sg.id = sgm.server_group_id AND sg.deleted_at IS NULL
        WHERE sgm.server_group_id = gr.server_group_id))
WHERE gr.user_id IS NULL OR gr.user_id = sqlc.arg(user_id);

-- name: ListCommandListEntries :many
SELECT e.path, e.passable FROM command_list_entries e
JOIN command_lists l ON l.id = e.command_list_id AND l.deleted_at IS NULL
WHERE e.command_list_id = ?
ORDER BY e.path;

-- name: ListSupporterGrants :many
SELECT moderator_id, server_id FROM supporter_grants WHERE supporter_id = ?;

-- Inputs of the management relation (Design 3.6).

-- name: ListManageCandidates :many
SELECT id, role, created_by, supporters_allowed FROM users WHERE deleted_at IS NULL;

-- name: ListModeratorGroupOwners :many
SELECT m.user_id, g.owner_id FROM user_group_members m
JOIN user_groups g ON g.id = m.user_group_id AND g.kind = 'moderator' AND g.deleted_at IS NULL;

-- name: ListSupporterLinks :many
SELECT DISTINCT supporter_id, moderator_id FROM supporter_grants;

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
