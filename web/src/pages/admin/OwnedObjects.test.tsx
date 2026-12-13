// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { screen } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { sessionKey } from '@/api/session';
import { serverAdminsKey, zoneAssignmentsKey } from '@/api/zones';
import { renderPage, setLanguage } from '@/test/render';
import { OwnedObjects } from './OwnedObjects';

const now = new Date().toISOString();
const session = {
  user: { id: 'u0', pseudonym: 'boss', role: 'rcon_admin' },
  expires_at: now,
  must_change_password: false,
  ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: true },
};
const assignment = (id: string, user: string, zone: string, role: string) => ({
  id,
  user_id: user,
  zone_id: `z-${zone}`,
  zone_name: zone,
  area_key: 'sa',
  role,
  command_list_id: 'l1',
  may_manage_supporters: false,
  status: 'active',
  version: '1',
});
const data: [readonly unknown[], unknown][] = [
  [sessionKey, session],
  [
    zoneAssignmentsKey,
    [
      assignment('a1', 'u1', 'core', 'moderator'),
      assignment('a2', 'u1', 'east', 'supporter'),
      assignment('a3', 'u2', 'west', 'moderator'),
    ],
  ],
  [
    serverAdminsKey,
    {
      version: '1',
      servers: [
        { server_id: 's1', admin_ids: ['u1'] },
        { server_id: 's2', admin_ids: ['u1', 'u2'] },
        { server_id: 's3', admin_ids: ['u2'] },
      ],
    },
  ],
];

describe('what ends with a deleted user (D-106)', () => {
  it('names his assignments and server admin roles, not those of others', async () => {
    setLanguage('en');
    await renderPage(() => <OwnedObjects ids={['u1']} />, data);
    expect(screen.getByText('core')).toBeTruthy();
    expect(screen.getByText('east')).toBeTruthy();
    expect(screen.queryByText('west')).toBeNull();
    expect(screen.getByText(/Server admin of 2 servers/)).toBeTruthy();
    expect(screen.getByText(/command lists of the areas stay/)).toBeTruthy();
  });

  it('shows nothing for users without assignments', async () => {
    setLanguage('en');
    const { container } = await renderPage(() => <OwnedObjects ids={['u9']} />, data);
    expect(container.textContent).toBe('');
  });
});
