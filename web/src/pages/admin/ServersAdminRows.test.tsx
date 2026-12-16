// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, within } from '@testing-library/react';
import { describe, expect, it } from 'vitest';
import { agentsKey, profilesKey, serversKey } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { renderPage, setLanguage } from '@/test/render';
import { ServersAdminPage } from './ServersAdmin';

const now = new Date().toISOString();
const data = (role: string): [readonly unknown[], unknown][] => [
  [
    sessionKey,
    {
      user: { id: 'a', pseudonym: 'boss', role },
      expires_at: now,
      must_change_password: false,
      ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: false },
    },
  ],
  [
    serversKey,
    [
      { id: 's1', name: 'mc', groups: [], status: 'connected', profile_ids: [] },
      { id: 's2', name: 'arena', groups: [], status: 'connected', profile_ids: [] },
    ],
  ],
  [profilesKey, []],
  [agentsKey, []],
];

// A server's name is plain text; the row's main action Edit opens its
// details in the actions column (FB-24, D-300).
describe('server rows (FB-24)', () => {
  for (const role of ['rcon_admin', 'server_admin']) {
    it(`the name is text and Edit opens the details for ${role}`, async () => {
      setLanguage('en');
      const { container } = await renderPage(ServersAdminPage, data(role));
      expect(screen.queryByRole('button', { name: 'mc' })).toBeNull();
      const row = screen.getByRole('row', { name: /mc/ });
      const edit = within(row).getByRole('button', { name: 'Edit' });
      expect(edit.closest('td')?.className).toContain('w-44');
      expect(within(row).getAllByRole('button')).toHaveLength(1);
      fireEvent.click(edit);
      expect(screen.getByRole('complementary', { name: 'Details of mc' })).toBeTruthy();
      // No action looks like a link (FB-24).
      for (const b of container.querySelectorAll('button'))
        expect(b.className).not.toMatch(/underline|text-accent(?!-)/);
    });
  }
});
