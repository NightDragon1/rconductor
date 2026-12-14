-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- First and last name apart (FB-12, D-239): the stored name becomes the
-- first name, the last name starts empty. Both raise the version of the
-- user like the name before (ROLE-019).
ALTER TABLE users RENAME COLUMN real_name TO first_name;
ALTER TABLE users ADD COLUMN last_name TEXT;
DROP TRIGGER users_version;
CREATE TRIGGER users_version
AFTER UPDATE OF pseudonym, first_name, last_name, contacts, role, disabled_at, deleted_at, email, approve_supporter_invites ON users
WHEN NEW.version = OLD.version
BEGIN UPDATE users SET version = version + 1 WHERE id = NEW.id; END;

-- +goose Down
DROP TRIGGER users_version;
ALTER TABLE users DROP COLUMN last_name;
ALTER TABLE users RENAME COLUMN first_name TO real_name;
CREATE TRIGGER users_version
AFTER UPDATE OF pseudonym, real_name, contacts, role, disabled_at, deleted_at, email, approve_supporter_invites ON users
WHEN NEW.version = OLD.version
BEGIN UPDATE users SET version = version + 1 WHERE id = NEW.id; END;
