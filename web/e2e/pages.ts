// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

// The pages of the interface per test user (Design 6.2), for checks that
// walk through all of them.
export const pages: Record<string, string[]> = {
  admin: [
    '',
    'consoles',
    'consoles/topology',
    'audit',
    'profile',
    'admin/users',
    'admin/zones',
    'admin/command-lists',
    'admin/servers',
    'admin/agents',
    'admin/settings',
  ],
  sadmin: [
    '',
    'consoles/topology',
    'admin/users',
    'admin/zones',
    'admin/command-lists',
    'admin/servers',
  ],
  mod: ['', 'consoles', 'admin/users'],
  sup: ['', 'consoles'],
};

export const serverTabs = ['', '/console', '/commands', '/logs', '/history'];
