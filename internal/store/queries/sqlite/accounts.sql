-- Accounts without assignment and their countdown (ROLE-017, D-124).

-- Accounts in the countdown before their deletion.
-- name: ListUnassignedSince :many
SELECT id, pseudonym, email, unassigned_since, deletion_mails_sent
FROM users
WHERE unassigned_since IS NOT NULL AND deleted_at IS NULL AND is_emergency = 0
ORDER BY unassigned_since;

-- An account that is server admin or has an active assignment leaves the
-- countdown (D-124).
-- name: ClearAssignedCountdowns :execrows
UPDATE users SET unassigned_since = NULL, deletion_mails_sent = 0
WHERE unassigned_since IS NOT NULL
  AND (EXISTS (SELECT 1 FROM server_admins sa WHERE sa.user_id = users.id)
    OR EXISTS (SELECT 1 FROM assignments a WHERE a.user_id = users.id AND a.status = 'active'));

-- A member without either enters the countdown; never the RCON admin or
-- the emergency admin (Design 9.1).
-- name: StartMissingCountdowns :execrows
UPDATE users SET unassigned_since = ?, deletion_mails_sent = 0
WHERE unassigned_since IS NULL AND deleted_at IS NULL AND is_emergency = 0 AND role <> 'rcon_admin'
  AND NOT EXISTS (SELECT 1 FROM server_admins sa WHERE sa.user_id = users.id)
  AND NOT EXISTS (SELECT 1 FROM assignments a WHERE a.user_id = users.id AND a.status = 'active');

-- name: MarkDeletionMails :exec
UPDATE users SET deletion_mails_sent = ? WHERE id = ? AND unassigned_since = ?;

-- name: GetUnassignedSince :one
SELECT unassigned_since FROM users WHERE id = ? AND deleted_at IS NULL;

-- Assignments of a deleted account, also those waiting for approval.
-- name: DeleteUserAssignments :exec
DELETE FROM assignments WHERE user_id = ?;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
