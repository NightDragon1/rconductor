-- name: ListServerAdmins :many
-- The admin assignment of every server that is not deleted (ROLE-012).
SELECT sa.server_id, sa.user_id
FROM server_admins sa JOIN servers s ON s.id = sa.server_id
WHERE s.deleted_at IS NULL
ORDER BY sa.server_id, sa.user_id;

-- name: ServerAdminsVersion :one
SELECT version FROM server_admins_version WHERE id = 1;

-- name: ListAdminsOfServer :many
SELECT user_id FROM server_admins WHERE server_id = ? ORDER BY user_id;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
