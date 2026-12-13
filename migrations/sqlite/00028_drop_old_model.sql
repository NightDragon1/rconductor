-- SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
-- SPDX-License-Identifier: AGPL-3.0-or-later

-- +goose Up
-- The tables of the old rights model (Design 9.1): 00027 moved their data
-- into server admins, zones and assignments. Their triggers go with them.
DROP TABLE supporter_grants;
DROP TABLE grants;
DROP TABLE user_group_members;
DROP TABLE user_groups;
DROP TABLE admin_scopes;
DROP TABLE server_group_members;
DROP TABLE server_groups;

-- +goose Down
-- The old model does not come back (00027 has no down either).
