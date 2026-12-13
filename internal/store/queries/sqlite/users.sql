-- name: GetEmergencyAdmin :one
SELECT id, pseudonym FROM users WHERE is_emergency = 1;

-- name: InsertUser :exec
INSERT INTO users (
    id, pseudonym, role, password_hash, is_emergency, must_change_password, created_by, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetLoginUser :one
SELECT id, pseudonym, role, password_hash, is_emergency, disabled_at, must_change_password,
       totp_secret IS NOT NULL AS totp_enabled
FROM users
WHERE pseudonym = ? COLLATE NOCASE AND deleted_at IS NULL;

-- name: SetLastLogin :exec
UPDATE users SET last_login_at = ? WHERE id = ?;

-- name: ListUsers :many
SELECT id, pseudonym, role, real_name, contacts, CAST(avatar IS NOT NULL AS INTEGER) AS has_avatar,
       disabled_at, is_emergency, supporters_allowed, created_at, last_login_at,
       CAST(totp_secret IS NOT NULL AS INTEGER) AS totp_enabled, CAST(email != '' AS INTEGER) AS email_set,
       version, unassigned_since, approve_supporter_invites, last_zone_id
FROM users WHERE deleted_at IS NULL
ORDER BY pseudonym COLLATE NOCASE;

-- name: GetUser :one
SELECT id, pseudonym, role, real_name, contacts, CAST(avatar IS NOT NULL AS INTEGER) AS has_avatar,
       disabled_at, is_emergency, supporters_allowed, created_at, last_login_at,
       CAST(totp_secret IS NOT NULL AS INTEGER) AS totp_enabled, CAST(email != '' AS INTEGER) AS email_set,
       version, unassigned_since, approve_supporter_invites, last_zone_id
FROM users WHERE id = ? AND deleted_at IS NULL;

-- name: SetUserRole :exec
UPDATE users SET role = ?, updated_at = ? WHERE id = ?;

-- name: SetUserDisabled :exec
UPDATE users SET disabled_at = ?, updated_at = ? WHERE id = ?;

-- name: SetSupportersAllowed :exec
UPDATE users SET supporters_allowed = ?, updated_at = ? WHERE id = ?;

-- name: ListSupportersOfModerator :many
SELECT DISTINCT supporter_id FROM supporter_grants WHERE moderator_id = ?;

-- name: UpdateProfile :exec
UPDATE users SET pseudonym = ?, real_name = ?, contacts = ?, updated_at = ? WHERE id = ?;

-- name: GetPasswordHash :one
SELECT password_hash FROM users WHERE id = ? AND deleted_at IS NULL;

-- The user's own change clears a forced change (AUTH-010).
-- name: SetPasswordHash :exec
UPDATE users SET password_hash = ?, must_change_password = 0, updated_at = ? WHERE id = ?;

-- A reset sets a temporary password that must be changed (AUTH-010); a
-- lock stays.
-- name: ResetPassword :exec
UPDATE users SET password_hash = ?, must_change_password = 1, updated_at = ? WHERE id = ?;

-- Recovery of the emergency admin also lifts a lock (AUTH-011).
-- name: ResetEmergencyAdmin :exec
UPDATE users SET password_hash = ?, must_change_password = 1, disabled_at = NULL, updated_at = ?
WHERE id = ? AND is_emergency = 1;

-- name: SetAvatar :exec
UPDATE users SET avatar = ?, avatar_type = ?, updated_at = ? WHERE id = ?;

-- name: GetAvatar :one
SELECT avatar, avatar_type FROM users WHERE id = ? AND deleted_at IS NULL AND avatar IS NOT NULL;

-- name: SoftDeleteUser :execrows
UPDATE users SET deleted_at = ?, updated_at = ? WHERE id = ? AND deleted_at IS NULL;

-- Assignments belong to a role; a role change or deletion removes them.
-- name: DeleteUserScopes :exec
DELETE FROM admin_scopes WHERE user_id = ?;

-- name: DeleteUserMemberships :exec
DELETE FROM user_group_members WHERE user_id = ?;

-- name: DeleteUserGrants :exec
DELETE FROM grants WHERE user_id = ?;

-- name: DeleteUserSupporterGrants :exec
DELETE FROM supporter_grants WHERE supporter_id = sqlc.arg(user_id) OR moderator_id = sqlc.arg(user_id);


-- The rights model 1.4 (Design 9.1): the version of a user for If-Match
-- (ROLE-019), what only the RCON admin changes (D-141), and the R2 switch.
-- name: GetUserVersion :one
SELECT version FROM users WHERE id = ? AND deleted_at IS NULL;

-- name: SetUserRealName :exec
UPDATE users SET real_name = ?, updated_at = ? WHERE id = ?;

-- name: SetUserEmailByAdmin :exec
UPDATE users SET email = ?, updated_at = ? WHERE id = ?;

-- name: SetApproveSupporterInvites :exec
UPDATE users SET approve_supporter_invites = ?, updated_at = ? WHERE id = ?;

-- A new account starts the countdown before its deletion (ROLE-017).
-- name: SetUnassignedSince :exec
UPDATE users SET unassigned_since = ?, deletion_mails_sent = 0 WHERE id = ?;

-- An account that is server admin or has an active assignment.
-- name: UserHasRole :one
SELECT (SELECT count(*) FROM server_admins sa WHERE sa.user_id = ?1)
     + (SELECT count(*) FROM assignments a WHERE a.user_id = ?1 AND a.status = 'active') AS n;

-- A change of the own mail address waiting for its link (AUTH-012).
-- name: UpsertEmailChange :exec
INSERT INTO email_changes (user_id, new_email, token_hash, created_at, expires_at) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (user_id) DO UPDATE SET new_email = excluded.new_email, token_hash = excluded.token_hash,
    created_at = excluded.created_at, expires_at = excluded.expires_at;

-- name: GetEmailChangeByToken :one
SELECT user_id, new_email, expires_at FROM email_changes WHERE token_hash = ?;

-- name: DeleteEmailChange :exec
DELETE FROM email_changes WHERE user_id = ?;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
