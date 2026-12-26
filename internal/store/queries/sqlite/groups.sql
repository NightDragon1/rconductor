-- name: GetCommandListOwner :one
SELECT owner_id FROM command_lists WHERE id = ? AND deleted_at IS NULL;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
