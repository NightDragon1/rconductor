-- Invitations (UI-008, AUTH-001); tokens only as SHA-256 hash.

-- name: InsertInvite :exec
INSERT INTO invites (id, token_hash, created_by, role, template_user_id, created_at, expires_at)
VALUES (?, ?, ?, ?, ?, ?, ?);

-- name: ListInvites :many
SELECT id, created_by, role, template_user_id, created_at, expires_at, used_at, used_by
FROM invites ORDER BY created_at DESC;

-- name: GetInvite :one
SELECT id, created_by, role, template_user_id, created_at, expires_at, used_at, used_by
FROM invites WHERE id = ?;

-- name: GetInviteByToken :one
SELECT id, created_by, role, template_user_id, expires_at, used_at FROM invites WHERE token_hash = ?;

-- name: UseInvite :execrows
UPDATE invites SET used_at = ?, used_by = ? WHERE id = ? AND used_at IS NULL;

-- name: DeleteInvite :exec
DELETE FROM invites WHERE id = ?;

-- A deleted user takes his unused invitations with him, those he made and
-- those he claimed (D-106).
-- name: DeleteUserOpenInvites :many
DELETE FROM invites WHERE used_at IS NULL AND (created_by = ?1 OR claimed_by = ?1) RETURNING id;

-- Invitations of the rights model 1.4 (ROLE-015, D-123, R2): status,
-- list, supporter right, the zones, and the account that claimed one.

-- name: InsertZoneInvite :exec
INSERT INTO invites (id, token_hash, created_by, role, created_at, expires_at, status, command_list_id, may_manage_supporters)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- An invitation bound to an existing account from "Existing user"
-- (ROLE-014 Rev 3, F-RC4-1): claimed by it from the start.
-- name: InsertBoundInvite :exec
INSERT INTO invites (id, token_hash, created_by, role, created_at, expires_at, status, command_list_id,
                     may_manage_supporters, claimed_by, keep_last_zone)
VALUES (?, ?, ?, ?, ?, ?, 'claimed', ?, ?, ?, ?);

-- The open invitations of an account into a zone: claimed, not answered,
-- not expired (no double booking, D-280).
-- name: CountOpenUserZoneInvites :one
SELECT count(*) FROM invites i JOIN invite_zones iz ON iz.invite_id = i.id
WHERE i.claimed_by = sqlc.arg(user_id) AND iz.zone_id = sqlc.arg(zone_id) AND i.status = 'claimed'
  AND i.used_at IS NULL AND i.expires_at > sqlc.arg(now);

-- name: InsertInviteZone :exec
INSERT INTO invite_zones (invite_id, zone_id) VALUES (?, ?);

-- name: ListInviteZoneRows :many
SELECT invite_id, zone_id FROM invite_zones ORDER BY invite_id, zone_id;

-- name: GetZoneInvite :one
SELECT i.id, i.created_by, i.role, i.template_user_id, i.created_at, i.expires_at, i.used_at, i.used_by,
       i.status, i.command_list_id, i.may_manage_supporters, i.claimed_by, i.keep_last_zone,
       coalesce(u.pseudonym, '') AS claimed_pseudonym
FROM invites i LEFT JOIN users u ON u.id = i.claimed_by WHERE i.id = ?;

-- name: GetZoneInviteByToken :one
SELECT i.id, i.created_by, i.role, i.template_user_id, i.created_at, i.expires_at, i.used_at, i.used_by,
       i.status, i.command_list_id, i.may_manage_supporters, i.claimed_by, i.keep_last_zone,
       coalesce(u.pseudonym, '') AS claimed_pseudonym
FROM invites i LEFT JOIN users u ON u.id = i.claimed_by WHERE i.token_hash = ?;

-- name: ListZoneInvites :many
SELECT i.id, i.created_by, i.role, i.template_user_id, i.created_at, i.expires_at, i.used_at, i.used_by,
       i.status, i.command_list_id, i.may_manage_supporters, i.claimed_by, i.keep_last_zone,
       coalesce(u.pseudonym, '') AS claimed_pseudonym
FROM invites i LEFT JOIN users u ON u.id = i.claimed_by ORDER BY i.created_at DESC;

-- name: ApproveZoneInvite :execrows
UPDATE invites SET status = 'open' WHERE id = ? AND status = 'pending_approval';

-- name: ClaimZoneInvite :execrows
UPDATE invites SET status = 'claimed', claimed_by = ? WHERE id = ? AND status = 'open' AND used_at IS NULL;

-- name: AcceptZoneInvite :execrows
UPDATE invites SET status = 'accepted', used_at = sqlc.arg(now), used_by = sqlc.arg(user_id)
WHERE id = sqlc.arg(id) AND status = 'claimed' AND claimed_by = sqlc.arg(user_id);

-- name: DeclineZoneInvite :execrows
UPDATE invites SET status = 'declined' WHERE id = ? AND status = 'claimed' AND claimed_by = ?;

-- name: RedeemZoneInvite :execrows
UPDATE invites SET status = 'accepted', used_at = ?, used_by = ? WHERE id = ? AND status = 'open' AND used_at IS NULL;

-- name: ListStrandedInvites :many
-- Invitations that are not settled and name a dissolved zone, or zones of
-- more than one area, after a change of the structure (M-6, M-2, Design 9.3).
SELECT i.id, CAST(max(z.deleted_at IS NOT NULL) AS INTEGER) AS dissolved
FROM invites i
JOIN invite_zones iz ON iz.invite_id = i.id
JOIN zones z ON z.id = iz.zone_id
WHERE i.status IN ('pending_approval', 'open', 'claimed')
GROUP BY i.id
HAVING max(z.deleted_at IS NOT NULL) = 1 OR count(DISTINCT z.area_key) > 1
ORDER BY i.id;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
