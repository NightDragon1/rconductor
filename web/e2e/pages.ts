// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';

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
    'admin/backups',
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

export const serverTabs = ['', '/console', '/logs', '/history'];

// pagesOf reads the links of the navigation and of the tabs of Servers,
// My profile and the first server page.
export async function pagesOf(page: Page, base: string): Promise<string[]> {
  const hrefs = async () =>
    page.evaluate(() =>
      Array.from(document.querySelectorAll('nav a[href], [role="tablist"] a[href]')).map(
        (a) => new URL((a as HTMLAnchorElement).href).pathname,
      ),
    );
  const found = new Set<string>(await hrefs());
  for (const extra of ['consoles', 'profile']) {
    await page.goto(extra);
    await page.waitForLoadState('networkidle');
    for (const h of await hrefs()) found.add(h);
  }
  await page.goto('consoles');
  await page.waitForLoadState('networkidle');
  const server = page.locator('main a[href*="/consoles/"]').filter({ hasNotText: /^$/ });
  const ids = (
    await server.evaluateAll((as) => as.map((a) => (a as HTMLAnchorElement).href))
  ).filter((h) => /\/consoles\/[0-9a-f-]{36}/.test(h));
  if (ids.length) {
    await page.goto(new URL(ids[0]).pathname);
    await page.waitForLoadState('networkidle');
    for (const h of await hrefs()) found.add(h);
  }
  const prefix = base === '/' ? '/' : `${base}/`;
  return [...found]
    .filter((p) => p.startsWith(prefix))
    .map((p) => p.slice(prefix.length))
    .sort();
}
