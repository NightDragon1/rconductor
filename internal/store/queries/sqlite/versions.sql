-- name: BumpCommandListVersion :execrows
UPDATE command_lists SET version = version + 1 WHERE id = ? AND version = ? AND deleted_at IS NULL;

-- name: BumpServerVersion :execrows
UPDATE servers SET version = version + 1 WHERE id = ? AND version = ? AND deleted_at IS NULL;

-- name: BumpSettingsVersion :execrows
UPDATE settings_version SET version = version + 1 WHERE id = 1 AND version = ?;

-- name: ListCommandListVersions :many
SELECT id, version FROM command_lists WHERE deleted_at IS NULL;

-- name: ListServerVersions :many
SELECT id, version FROM servers WHERE deleted_at IS NULL;

-- name: GetSettingsVersion :one
SELECT version FROM settings_version WHERE id = 1;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
