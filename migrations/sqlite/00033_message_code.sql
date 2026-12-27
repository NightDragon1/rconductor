-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- Code and values (JSON) of a system message, for its text in the language
-- of the reader (NFR-007, D-339). Older messages keep NULL and show text.
ALTER TABLE messages ADD COLUMN code TEXT;
ALTER TABLE messages ADD COLUMN params TEXT;

-- +goose Down
ALTER TABLE messages DROP COLUMN params;
ALTER TABLE messages DROP COLUMN code;
