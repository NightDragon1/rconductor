-- name: ServerExists :one
SELECT count(*) FROM servers WHERE id = ? AND deleted_at IS NULL;

-- The assignments of the rights model 1.4 (ROLE-014, ROLE-019, Design
-- 9.1): one per user and zone, with role, list and supporter right.

-- name: InsertZoneAssignment :exec
INSERT INTO assignments (id, user_id, zone_id, role, command_list_id, may_manage_supporters, status, assigned_by, created_at, keep_last_zone)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetZoneAssignment :one
SELECT a.id, a.user_id, a.zone_id, z.name AS zone_name, z.area_key, a.role, a.command_list_id,
       a.may_manage_supporters, a.status, a.assigned_by, a.created_at, a.version, a.keep_last_zone
FROM assignments a JOIN zones z ON z.id = a.zone_id
WHERE a.id = ?;

-- name: ListZoneAssignments :many
SELECT a.id, a.user_id, a.zone_id, z.name AS zone_name, z.area_key, a.role, a.command_list_id,
       a.may_manage_supporters, a.status, a.assigned_by, a.created_at, a.version, a.keep_last_zone
FROM assignments a JOIN zones z ON z.id = a.zone_id
JOIN users u ON u.id = a.user_id AND u.deleted_at IS NULL
ORDER BY a.created_at, a.id;

-- name: UpdateZoneAssignment :exec
UPDATE assignments SET role = ?, zone_id = ?, command_list_id = ?, may_manage_supporters = ?, status = ?, version = version + 1
WHERE id = ?;

-- name: ApproveZoneAssignment :execrows
UPDATE assignments SET status = 'active', version = version + 1 WHERE id = ? AND status = 'pending_approval';

-- name: DeleteAssignment :execrows
DELETE FROM assignments WHERE id = ?;

-- An account that loses its last role starts the countdown (ROLE-017) and
-- shows up in the list Unassigned of its last zone (D-125).
-- name: StartCountdownIfUnassigned :exec
UPDATE users SET unassigned_since = sqlc.arg(now), deletion_mails_sent = 0, last_zone_id = sqlc.arg(zone_id)
WHERE users.id = sqlc.arg(user_id) AND role <> 'rcon_admin' AND is_emergency = 0 AND unassigned_since IS NULL
  AND NOT EXISTS (SELECT 1 FROM server_admins sa WHERE sa.user_id = users.id)
  AND NOT EXISTS (SELECT 1 FROM assignments a WHERE a.user_id = users.id AND a.status = 'active');

-- The zone of an ended assignment becomes the last zone of its account,
-- also while other assignments remain (F-RC4-1, FB-20).
-- name: SetLastZone :exec
UPDATE users SET last_zone_id = sqlc.arg(zone_id) WHERE id = sqlc.arg(user_id);

-- The countdown with the last zone as it is: after SetLastZone, or for an
-- assignment from an invitation to an account its admin could not see
-- before, whose zone is never recorded (F-RC4-1, D-282).
-- name: StartCountdownKeepZone :exec
UPDATE users SET unassigned_since = sqlc.arg(now), deletion_mails_sent = 0
WHERE users.id = sqlc.arg(user_id) AND role <> 'rcon_admin' AND is_emergency = 0 AND unassigned_since IS NULL
  AND NOT EXISTS (SELECT 1 FROM server_admins sa WHERE sa.user_id = users.id)
  AND NOT EXISTS (SELECT 1 FROM assignments a WHERE a.user_id = users.id AND a.status = 'active');

-- Any assignment of an account in a zone, also one waiting for approval.
-- name: CountUserZoneAssignments :one
SELECT count(*) FROM assignments WHERE user_id = ? AND zone_id = ?;

-- name: ClearCountdown :exec
UPDATE users SET unassigned_since = NULL, deletion_mails_sent = 0 WHERE id = ?;

-- A list of an area (M-9) and how many of its commands are not passable.
-- name: GetAreaList :one
SELECT l.id, l.area_key,
       (SELECT count(*) FROM command_list_entries e WHERE e.command_list_id = l.id AND e.passable = 0) AS locked
FROM command_lists l WHERE l.id = ? AND l.deleted_at IS NULL;

-- name: InsertAreaList :exec
INSERT INTO command_lists (id, name, owner_id, area_key, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?);

-- name: ListAreaLists :many
SELECT id, name, owner_id, area_key, version FROM command_lists
WHERE deleted_at IS NULL AND area_key IS NOT NULL ORDER BY name COLLATE NOCASE;

-- The servers with the area of their zone.
-- name: ListServersOfAreas :many
SELECT s.id, z.area_key FROM servers s JOIN zones z ON z.id = s.zone_id
WHERE s.deleted_at IS NULL AND z.deleted_at IS NULL ORDER BY s.id;

-- name: UserInZone :one
SELECT count(*) FROM assignments WHERE user_id = ? AND zone_id = ? AND status = 'active';

-- The moderators of a zone who manage its supporters (D-130).
-- name: ListSupporterManagers :many
SELECT user_id FROM assignments WHERE zone_id = ? AND role = 'moderator' AND status = 'active' AND may_manage_supporters = 1;

-- name: ListRCONAdmins :many
SELECT id FROM users WHERE role = 'rcon_admin' AND deleted_at IS NULL AND disabled_at IS NULL;

-- Assignments and invitations that use a list (M-9): by supporters, and
-- in all.
-- name: CountListUses :one
SELECT (SELECT count(*) FROM assignments a WHERE a.command_list_id = ?1)
     + (SELECT count(*) FROM invites i WHERE i.command_list_id = ?1 AND i.status IN ('pending_approval', 'open', 'claimed')) AS n;

-- name: CountSupporterListUses :one
SELECT (SELECT count(*) FROM assignments a WHERE a.command_list_id = ?1 AND a.role = 'supporter')
     + (SELECT count(*) FROM invites i WHERE i.command_list_id = ?1 AND i.role = 'supporter' AND i.status IN ('pending_approval', 'open', 'claimed')) AS n;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
