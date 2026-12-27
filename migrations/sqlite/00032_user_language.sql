-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- Language of the interface and of mails to the user (NFR-007); NULL until
-- the account has one. It does not raise the version of the user: only he
-- changes it, and nobody edits against it.
ALTER TABLE users ADD COLUMN language TEXT;

-- +goose Down
ALTER TABLE users DROP COLUMN language;
