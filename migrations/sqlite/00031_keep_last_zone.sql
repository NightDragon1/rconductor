-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- An invitation bound to an account the inviting admin could not see
-- before, and the assignment its accept creates, keep the account's last
-- zone when they end (ROLE-014 Rev 3, F-RC4-1, D-282).
ALTER TABLE invites ADD COLUMN keep_last_zone INTEGER NOT NULL DEFAULT 0 CHECK (keep_last_zone IN (0, 1));
ALTER TABLE assignments ADD COLUMN keep_last_zone INTEGER NOT NULL DEFAULT 0 CHECK (keep_last_zone IN (0, 1));

-- +goose Down
ALTER TABLE assignments DROP COLUMN keep_last_zone;
ALTER TABLE invites DROP COLUMN keep_last_zone;
