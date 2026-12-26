-- name: GetEmailChangeForLink :one
SELECT ec.user_id, ec.new_email, ec.token_hash, ec.created_at, ec.expires_at, u.pseudonym
FROM email_changes ec JOIN users u ON u.id = ec.user_id
WHERE ec.token_hash = ? AND u.deleted_at IS NULL;

-- name: GetEmailChangeOfUser :one
SELECT new_email, token_hash, created_at, expires_at FROM email_changes WHERE user_id = ?;

-- A link holds once: whoever deletes it confirms.
-- name: TakeEmailChange :execrows
DELETE FROM email_changes WHERE token_hash = ? AND user_id = ?;

-- name: ReplaceEmailChange :execrows
UPDATE email_changes SET new_email = ?, token_hash = ?, created_at = ?, expires_at = ?
WHERE user_id = ? AND token_hash = sqlc.arg(old_token_hash);

-- name: CancelEmailChange :execrows
DELETE FROM email_changes WHERE user_id = ?;

-- name: DropEmailChangeToken :execrows
DELETE FROM email_changes WHERE user_id = ? AND token_hash = ?;

-- name: GetPseudonymChange :one
SELECT changed_at FROM pseudonym_changes WHERE user_id = ?;

-- The own change wins only if there was none or the last one is older
-- than the interval; of two parallel saves one gets no row (D-220).
-- name: InsertPseudonymChange :execrows
INSERT INTO pseudonym_changes (user_id, changed_at) VALUES (?, ?) ON CONFLICT (user_id) DO NOTHING;

-- name: RenewPseudonymChange :execrows
UPDATE pseudonym_changes SET changed_at = ? WHERE user_id = ? AND changed_at <= ?;

-- The own profile in RC2: the pending address and its public link
-- (AUTH-012, D-211, D-215), the own username (D-214, D-220).

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
