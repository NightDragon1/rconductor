-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- A change of the own mail address waiting for its confirmation link
-- (AUTH-012, D-134): one open change per user; the token is stored only as
-- its hash, like the tokens of invitations.
CREATE TABLE email_changes (
    user_id    TEXT NOT NULL PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    new_email  TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
CREATE INDEX email_changes_expires ON email_changes (expires_at);

-- +goose Down
DROP TABLE email_changes;
