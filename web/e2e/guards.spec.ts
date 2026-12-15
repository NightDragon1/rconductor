// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, login, secret, test } from './fixtures';

// A URL outside the role shows page not found and sends no request but the
// session's: the interface only hides, the backend enforces every right
// (CLAUDE.md, Design 6.2).
const urls: Record<string, string> = {
  audit: 'Audit',
  'admin/users': 'Users',
  'admin/zones': 'Zones',
  'admin/command-lists': 'Command lists',
  'servers/manage': 'Manage servers',
  // The former address leads to Administration › Manage servers (FB-18).
  'admin/servers': 'Manage servers',
  'admin/agents': 'Agents',
  'admin/settings': 'Settings',
};
const allowed: Record<string, string[]> = {
  admin: Object.keys(urls),
  sadmin: [
    'audit',
    'admin/users',
    'admin/zones',
    'admin/command-lists',
    'servers/manage',
    'admin/servers',
  ],
  mod: ['admin/users'],
  mod2: [],
  sup: [],
};

for (const [user, ok] of Object.entries(allowed)) {
  test(`direct URLs of ${user}`, async ({ page, state }) => {
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { name: 'Overview' })).toBeVisible();
    for (const [url, title] of Object.entries(urls)) {
      const requests: string[] = [];
      const record = (r: { url(): string }) => {
        const u = new URL(r.url());
        if (u.pathname.includes('/api/v1/') && !u.pathname.endsWith('/api/v1/auth/session')) {
          requests.push(u.pathname);
        }
      };
      page.on('request', record);
      await page.goto(url);
      if (ok.includes(url)) {
        // The tabs of Servers carry the title Servers; the open tab names
        // the page (D-216).
        await expect(
          title === 'Manage servers'
            ? page.getByRole('tab', { name: title, selected: true })
            : page.getByRole('heading', { name: title }),
        ).toBeVisible();
      } else {
        await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
        await page.waitForLoadState('networkidle');
        expect(requests, `${user} ${url}`).toEqual([]);
      }
      page.off('request', record);
    }
  });
}
