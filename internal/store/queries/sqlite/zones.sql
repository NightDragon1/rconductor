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

-- name: GetUnassignedZone :one
SELECT id FROM zones WHERE area_key = ? AND is_unassigned = 1 AND deleted_at IS NULL;

-- name: InsertZone :exec
INSERT INTO zones (id, area_key, name, is_unassigned, created_by, created_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: SetServerZone :exec
UPDATE servers SET zone_id = ? WHERE id = ?;

-- name: UpdateZoneFields :execrows
-- Name and prefix with the version read before (If-Match, ROLE-019).
UPDATE zones SET name = ?, say_prefix = ?, version = version + 1
WHERE id = ? AND version = ? AND deleted_at IS NULL;

-- name: SetZoneArea :exec
-- The zone moves into another area (M-2); the trigger raises the version.
UPDATE zones SET area_key = ?, name = ? WHERE id = ?;

-- name: DeleteZone :exec
UPDATE zones SET deleted_at = ? WHERE id = ?;

-- name: ZoneInUse :one
-- Servers, assignments and invitations of a zone: only an empty zone goes.
SELECT (SELECT count(*) FROM servers s WHERE s.zone_id = sqlc.arg(id) AND s.deleted_at IS NULL)
     + (SELECT count(*) FROM assignments a WHERE a.zone_id = sqlc.arg(id))
     + (SELECT count(*) FROM invite_zones i WHERE i.zone_id = sqlc.arg(id)) AS n;

-- name: ZoneNameTaken :one
SELECT count(*) FROM zones
WHERE area_key = ? AND name = ? COLLATE NOCASE AND deleted_at IS NULL AND id <> ?;

-- name: ListOwnAssignmentZones :many
-- The zones in which a user has an active assignment (ROLE-016).
SELECT zone_id FROM assignments WHERE user_id = ? AND status = 'active';

-- name: ListZoneAssignmentUsers :many
SELECT user_id FROM assignments WHERE zone_id = ? AND status = 'active' ORDER BY user_id;

-- name: GetUserPseudonym :one
SELECT pseudonym FROM users WHERE id = ?;

-- name: GetServerSayPrefix :one
-- The say prefix of the zone of a server (D-131).
SELECT z.say_prefix FROM servers s JOIN zones z ON z.id = s.zone_id AND z.deleted_at IS NULL
WHERE s.id = ?;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
