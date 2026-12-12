-- name: ListUnassignedSince :many
-- Accounts in the countdown before their deletion (ROLE-017, D-124).
SELECT id, pseudonym, email, unassigned_since, deletion_mails_sent
FROM users
WHERE unassigned_since IS NOT NULL AND deleted_at IS NULL AND is_emergency = 0
ORDER BY unassigned_since;

-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later
