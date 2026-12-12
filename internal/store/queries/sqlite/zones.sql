-- name: GetZone :one
-- A zone of the model 1.4 that is not deleted (ROLE-013).
SELECT * FROM zones WHERE id = ? AND deleted_at IS NULL;

-- name: ListZonesOfArea :many
SELECT * FROM zones WHERE area_key = ? AND deleted_at IS NULL ORDER BY is_unassigned DESC, name COLLATE NOCASE;

-- name: ListZoneServers :many
SELECT id FROM servers WHERE zone_id = ? AND deleted_at IS NULL ORDER BY name COLLATE NOCASE;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
