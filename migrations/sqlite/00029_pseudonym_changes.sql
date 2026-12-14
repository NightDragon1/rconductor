-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- The last own change of a pseudonym (D-214): the next one waits for
-- accounts.username_change_interval. A table of its own, because users is
-- built from migrations/sqlite_final for sqlc (D-182, D-220).
CREATE TABLE pseudonym_changes (
    user_id    TEXT NOT NULL PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    changed_at TEXT NOT NULL
);

-- +goose Down
DROP TABLE pseudonym_changes;
