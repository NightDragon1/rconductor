-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- The final form of the tables the Go migration 00027 builds again
-- (Design 9.1): users.role knows only rcon_admin and member, the supporter
-- switch is gone (it is may_manage_supporters of an assignment, D-130),
-- every server has a zone, and settings know no scope server_group.
--
-- sqlc reads this file after migrations/sqlite (sqlc.yaml), the migration
-- runs each CREATE TABLE as <table>_new and copies the rows. The DROP
-- statements are for sqlc only.

DROP TABLE users;
CREATE TABLE users (
    id                        TEXT NOT NULL PRIMARY KEY,
    pseudonym                 TEXT NOT NULL,
    real_name                 TEXT,
    contacts                  TEXT NOT NULL DEFAULT '{}',
    avatar                    BLOB,
    avatar_type               TEXT,
    role                      TEXT NOT NULL CHECK (role IN ('rcon_admin', 'member')),
    auth_source               TEXT NOT NULL DEFAULT 'local' CHECK (auth_source IN ('local')),
    password_hash             TEXT NOT NULL,
    is_emergency              INTEGER NOT NULL DEFAULT 0 CHECK (is_emergency IN (0, 1)),
    created_by                TEXT REFERENCES users (id),
    created_at                TEXT NOT NULL,
    updated_at                TEXT NOT NULL,
    last_login_at             TEXT,
    disabled_at               TEXT,
    deleted_at                TEXT,
    must_change_password      INTEGER NOT NULL DEFAULT 0 CHECK (must_change_password IN (0, 1)),
    totp_secret               BLOB,
    totp_pending              BLOB,
    totp_last_step            INTEGER NOT NULL DEFAULT 0,
    email                     TEXT NOT NULL DEFAULT '',
    unassigned_since          TEXT,
    deletion_mails_sent       INTEGER NOT NULL DEFAULT 0 CHECK (deletion_mails_sent BETWEEN 0 AND 7),
    last_zone_id              TEXT,
    approve_supporter_invites INTEGER NOT NULL DEFAULT 0 CHECK (approve_supporter_invites IN (0, 1)),
    version                   INTEGER NOT NULL DEFAULT 1,
    CHECK ((avatar IS NULL) = (avatar_type IS NULL)),
    CHECK (is_emergency = 0 OR role = 'rcon_admin')
);

DROP TABLE servers;
CREATE TABLE servers (
    id              TEXT NOT NULL PRIMARY KEY,
    name            TEXT NOT NULL,
    created_at      TEXT NOT NULL,
    updated_at      TEXT NOT NULL,
    deleted_at      TEXT,
    protocol        TEXT NOT NULL DEFAULT 'source-rcon',
    host            TEXT NOT NULL DEFAULT '',
    port            INTEGER NOT NULL DEFAULT 0 CHECK (port BETWEEN 0 AND 65535),
    secret          BLOB,
    agent_id        TEXT REFERENCES agents (id) ON DELETE SET NULL,
    container_name  TEXT,
    game_ports      TEXT,
    version         INTEGER NOT NULL DEFAULT 1,
    tls_fingerprint TEXT NOT NULL DEFAULT '',
    tls_not_after   TEXT,
    number          INTEGER,
    zone_id         TEXT NOT NULL REFERENCES zones (id)
);

DROP TABLE settings;
CREATE TABLE settings (
    id         TEXT NOT NULL PRIMARY KEY,
    key        TEXT NOT NULL,
    value      TEXT NOT NULL,
    scope_type TEXT NOT NULL DEFAULT 'global' CHECK (scope_type IN ('global', 'server')),
    scope_id   TEXT NOT NULL DEFAULT '',
    updated_at TEXT NOT NULL,
    CHECK ((scope_type = 'global') = (scope_id = '')),
    UNIQUE (key, scope_type, scope_id)
);
