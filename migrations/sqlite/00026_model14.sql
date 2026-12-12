-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- The tables and columns of the rights model 1.4 (Design 9.1), empty: the
-- Go migration 00027 moves the data of the old model into them, rebuilds
-- users, servers and settings with their final constraints, and 00028
-- drops the old tables. Until then the old model stays in use.

-- Zones of an area; the area is never stored, area_key names it (the
-- sorted admin IDs, empty for the servers without an admin).
CREATE TABLE zones (
    id            TEXT NOT NULL PRIMARY KEY,
    area_key      TEXT NOT NULL,
    name          TEXT NOT NULL,
    is_unassigned INTEGER NOT NULL DEFAULT 0 CHECK (is_unassigned IN (0, 1)),
    say_prefix    TEXT NOT NULL DEFAULT '',
    version       INTEGER NOT NULL DEFAULT 1,
    created_by    TEXT REFERENCES users (id),
    created_at    TEXT NOT NULL,
    deleted_at    TEXT
);
CREATE UNIQUE INDEX zones_name ON zones (area_key, name COLLATE NOCASE) WHERE deleted_at IS NULL;
CREATE UNIQUE INDEX zones_unassigned ON zones (area_key) WHERE is_unassigned = 1 AND deleted_at IS NULL;
CREATE TRIGGER zones_version AFTER UPDATE ON zones WHEN NEW.version = OLD.version
BEGIN UPDATE zones SET version = version + 1 WHERE id = NEW.id; END;

-- The zone of a server; NOT NULL and with its foreign key from 00027 on.
ALTER TABLE servers ADD COLUMN zone_id TEXT;
CREATE INDEX servers_zone ON servers (zone_id);

-- The admins of each server (ROLE-012); written only by the RCON admin,
-- and by an admin who leaves.
CREATE TABLE server_admins (
    server_id   TEXT NOT NULL REFERENCES servers (id) ON DELETE CASCADE,
    user_id     TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    assigned_by TEXT NOT NULL REFERENCES users (id),
    created_at  TEXT NOT NULL,
    PRIMARY KEY (server_id, user_id)
);
CREATE INDEX server_admins_user ON server_admins (user_id);
-- The version of the whole admin assignment, If-Match of apply (Design 9.8).
CREATE TABLE server_admins_version (
    id      INTEGER NOT NULL PRIMARY KEY CHECK (id = 1),
    version INTEGER NOT NULL
);
INSERT INTO server_admins_version (id, version) VALUES (1, 1);
CREATE TRIGGER server_admins_added AFTER INSERT ON server_admins
BEGIN UPDATE server_admins_version SET version = version + 1 WHERE id = 1; END;
CREATE TRIGGER server_admins_removed AFTER DELETE ON server_admins
BEGIN UPDATE server_admins_version SET version = version + 1 WHERE id = 1; END;

-- One assignment per user and zone (R1, ROLE-014).
CREATE TABLE assignments (
    id                    TEXT NOT NULL PRIMARY KEY,
    user_id               TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    zone_id               TEXT NOT NULL REFERENCES zones (id),
    role                  TEXT NOT NULL CHECK (role IN ('moderator', 'supporter')),
    command_list_id       TEXT NOT NULL REFERENCES command_lists (id),
    may_manage_supporters INTEGER NOT NULL DEFAULT 0 CHECK (may_manage_supporters IN (0, 1)),
    status                TEXT NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'pending_approval')),
    assigned_by           TEXT NOT NULL REFERENCES users (id),
    created_at            TEXT NOT NULL,
    version               INTEGER NOT NULL DEFAULT 1,
    UNIQUE (user_id, zone_id),
    CHECK (role = 'moderator' OR may_manage_supporters = 0)
);
CREATE INDEX assignments_zone ON assignments (zone_id);
CREATE INDEX assignments_list ON assignments (command_list_id);
CREATE TRIGGER assignments_version AFTER UPDATE ON assignments WHEN NEW.version = OLD.version
BEGIN UPDATE assignments SET version = version + 1 WHERE id = NEW.id; END;

-- The area of a list (M-9); NULL in the old model.
ALTER TABLE command_lists ADD COLUMN area_key TEXT;

-- Accounts without assignment (ROLE-017, D-124, D-125), the R2 switch of a
-- server admin and the version of a user (ROLE-019). last_zone_id has no
-- foreign key: the zone may go.
ALTER TABLE users ADD COLUMN unassigned_since TEXT;
ALTER TABLE users ADD COLUMN deletion_mails_sent INTEGER NOT NULL DEFAULT 0 CHECK (deletion_mails_sent BETWEEN 0 AND 7);
ALTER TABLE users ADD COLUMN last_zone_id TEXT;
ALTER TABLE users ADD COLUMN approve_supporter_invites INTEGER NOT NULL DEFAULT 0 CHECK (approve_supporter_invites IN (0, 1));
ALTER TABLE users ADD COLUMN version INTEGER NOT NULL DEFAULT 1;
-- Only what an administrator changes raises the version, not a login.
CREATE TRIGGER users_version
AFTER UPDATE OF pseudonym, real_name, contacts, role, disabled_at, deleted_at, email, approve_supporter_invites ON users
WHEN NEW.version = OLD.version
BEGIN UPDATE users SET version = version + 1 WHERE id = NEW.id; END;

-- Invitations: role member (D-144), status, list and supporter right, the
-- account that claimed it (D-123), and the zones (M-8). Nothing refers to
-- invites, so the table is built again in this transaction.
CREATE TABLE invites_new (
    id                    TEXT NOT NULL PRIMARY KEY,
    token_hash            TEXT NOT NULL UNIQUE,
    created_by            TEXT NOT NULL REFERENCES users (id),
    role                  TEXT NOT NULL
        CHECK (role IN ('member', 'server_admin', 'moderator', 'supporter')),
    template_user_id      TEXT REFERENCES users (id),
    created_at            TEXT NOT NULL,
    expires_at            TEXT NOT NULL,
    used_at               TEXT,
    used_by               TEXT REFERENCES users (id),
    status                TEXT
        CHECK (status IS NULL OR status IN ('pending_approval', 'open', 'claimed', 'accepted', 'declined', 'revoked')),
    command_list_id       TEXT REFERENCES command_lists (id),
    may_manage_supporters INTEGER NOT NULL DEFAULT 0 CHECK (may_manage_supporters IN (0, 1)),
    claimed_by            TEXT REFERENCES users (id),
    CHECK ((used_at IS NULL) = (used_by IS NULL))
);
INSERT INTO invites_new (id, token_hash, created_by, role, template_user_id, created_at, expires_at, used_at, used_by)
    SELECT id, token_hash, created_by, role, template_user_id, created_at, expires_at, used_at, used_by FROM invites;
DROP TABLE invites;
ALTER TABLE invites_new RENAME TO invites;
CREATE INDEX invites_expires ON invites (expires_at);
CREATE TABLE invite_zones (
    invite_id TEXT NOT NULL REFERENCES invites (id) ON DELETE CASCADE,
    zone_id   TEXT NOT NULL REFERENCES zones (id) ON DELETE CASCADE,
    PRIMARY KEY (invite_id, zone_id)
);
CREATE INDEX invite_zones_zone ON invite_zones (zone_id);

-- +goose Down
DROP TABLE invite_zones;
CREATE TABLE invites_old (
    id               TEXT NOT NULL PRIMARY KEY,
    token_hash       TEXT NOT NULL UNIQUE,
    created_by       TEXT NOT NULL REFERENCES users (id),
    role             TEXT NOT NULL
        CHECK (role IN ('server_admin', 'moderator', 'supporter')),
    template_user_id TEXT REFERENCES users (id),
    created_at       TEXT NOT NULL,
    expires_at       TEXT NOT NULL,
    used_at          TEXT,
    used_by          TEXT REFERENCES users (id),
    CHECK ((used_at IS NULL) = (used_by IS NULL))
);
INSERT INTO invites_old (id, token_hash, created_by, role, template_user_id, created_at, expires_at, used_at, used_by)
    SELECT id, token_hash, created_by, role, template_user_id, created_at, expires_at, used_at, used_by FROM invites WHERE role <> 'member';
DROP TABLE invites;
ALTER TABLE invites_old RENAME TO invites;
CREATE INDEX invites_expires ON invites (expires_at);
DROP TRIGGER users_version;
ALTER TABLE users DROP COLUMN version;
ALTER TABLE users DROP COLUMN approve_supporter_invites;
ALTER TABLE users DROP COLUMN last_zone_id;
ALTER TABLE users DROP COLUMN deletion_mails_sent;
ALTER TABLE users DROP COLUMN unassigned_since;
ALTER TABLE command_lists DROP COLUMN area_key;
DROP TABLE assignments;
DROP TABLE server_admins_version;
DROP TABLE server_admins;
DROP INDEX servers_zone;
ALTER TABLE servers DROP COLUMN zone_id;
DROP TABLE zones;
