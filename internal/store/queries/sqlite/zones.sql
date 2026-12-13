-- name: GetZone :one
-- A zone of the model 1.4 that is not deleted (ROLE-013).
SELECT * FROM zones WHERE id = ? AND deleted_at IS NULL;

-- name: ListZonesOfArea :many
SELECT * FROM zones WHERE area_key = ? AND deleted_at IS NULL ORDER BY is_unassigned DESC, name COLLATE NOCASE;

-- name: ListZoneServers :many
SELECT id FROM servers WHERE zone_id = ? AND deleted_at IS NULL ORDER BY name COLLATE NOCASE;

-- name: ListLiveZones :many
-- Every zone that is not deleted, of all areas.
SELECT * FROM zones WHERE deleted_at IS NULL ORDER BY area_key, is_unassigned DESC, name COLLATE NOCASE;

-- name: ListZonedServers :many
-- The zone of every server that is not deleted.
SELECT id, zone_id FROM servers WHERE deleted_at IS NULL ORDER BY name COLLATE NOCASE;

-- name: GetLiveServerZone :one
SELECT id, zone_id FROM servers WHERE id = ? AND deleted_at IS NULL;

-- name: GetManagingAssignment :one
-- The active moderator assignment of a user in a zone (D-130).
SELECT may_manage_supporters FROM assignments
WHERE user_id = ? AND zone_id = ? AND role = 'moderator' AND status = 'active';

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
