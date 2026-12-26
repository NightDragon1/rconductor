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

-- name: ListZoneAssignmentRows :many
SELECT id, user_id, role, command_list_id, may_manage_supporters, status, keep_last_zone FROM assignments WHERE zone_id = ? ORDER BY id;

-- name: DeleteZoneAssignment :exec
-- An assignment that ends with a change of the structure (M-6, M-12).
DELETE FROM assignments WHERE id = ?;

-- name: InsertAssignmentCopy :exec
-- The copy of an assignment in a new zone (M-3 copy), with its mark to
-- keep the last zone (D-282).
INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, may_manage_supporters, status, assigned_by, created_at, keep_last_zone)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListAssignmentListAreas :many
-- Every assignment with the area of its zone and its list (M-9).
SELECT a.id, a.command_list_id, z.area_key, l.area_key AS list_area, l.owner_id, l.name AS list_name
FROM assignments a
JOIN zones z ON z.id = a.zone_id
JOIN command_lists l ON l.id = a.command_list_id
ORDER BY a.id;

-- name: ListInviteListAreas :many
-- Every invitation that is not settled, with the areas of its live zones
-- and its list (M-8, M-9).
SELECT DISTINCT i.id, l.id AS command_list_id, z.area_key, l.area_key AS list_area, l.owner_id, l.name AS list_name
FROM invites i
JOIN invite_zones iz ON iz.invite_id = i.id
JOIN zones z ON z.id = iz.zone_id AND z.deleted_at IS NULL
JOIN command_lists l ON l.id = i.command_list_id
WHERE i.status IN ('pending_approval', 'open', 'claimed')
ORDER BY i.id, z.area_key;

-- name: SetInviteList :exec
UPDATE invites SET command_list_id = ? WHERE id = ?;

-- name: SetListArea :exec
UPDATE command_lists SET area_key = ? WHERE id = ?;

-- name: SetAssignmentList :exec
UPDATE assignments SET command_list_id = ? WHERE id = ?;

-- name: ListNameTaken :one
SELECT count(*) FROM command_lists WHERE owner_id = ? AND name = ? COLLATE NOCASE AND deleted_at IS NULL;

-- name: InsertListCopy :exec
INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: InsertListEntryCopy :exec
INSERT INTO command_list_entries (id, command_list_id, path, passable) VALUES (?, ?, ?, ?);

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
