-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- For sqlc only: sqlc reads model14.sql after migrations/sqlite, so the
-- names of 00030 (FB-12) follow here once more. Migration 00027 does not
-- read this file.
ALTER TABLE users RENAME COLUMN real_name TO first_name;
ALTER TABLE users ADD COLUMN last_name TEXT;
-- The language of 00032 (NFR-007).
ALTER TABLE users ADD COLUMN language TEXT;
