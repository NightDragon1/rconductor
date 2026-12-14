// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The pages of the interface per test user (Design 6.2), for checks that
// walk through all of them.
export const pages: Record<string, string[]> = {
  admin: [
    '',
    'servers',
    'servers/topology',
    'audit',
    'profile',
    'admin/users',
    'admin/zones',
    'admin/command-lists',
    'servers/manage',
    'admin/agents',
    'admin/settings',
  ],
  sadmin: [
    '',
    'servers/topology',
    'admin/users',
    'admin/zones',
    'admin/command-lists',
    'servers/manage',
  ],
  mod: ['', 'servers', 'admin/users'],
  sup: ['', 'servers'],
};

export const serverTabs = ['', '/console', '/commands', '/logs', '/history'];
