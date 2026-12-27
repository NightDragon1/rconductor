// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test } from './fixtures';
import { pages } from './pages';

// FB-13 (UI-001, FB-14): every page with tabs has the same page head, a
// title, one line of description of fixed height and the tab bar. The tab
// bar stands at the same distance from the top on every tab of Consoles, My
// profile and the server page; Users, a page without tabs, keeps the place
// of the tab bar at that height too. Desktop and phone.

const tabPages = (server: string) => [
  'consoles',
  'consoles/topology',
  'profile',
  'profile/assignments',
  `consoles/${server}/overview`,
  `consoles/${server}/console`,
  `consoles/${server}/logs`,
  `consoles/${server}/history`,
];

// top reads the distance of an element from the top of the page, once
// the page has loaded: lines that arrive with the data must not move it.
async function top(page: Page, selector: string) {
  await page.waitForLoadState('networkidle').catch(() => undefined);
  const el = page.locator(selector).first();
  // The empty place of the tab bar has no height: attached, not visible.
  await expect(el).toBeAttached();
  await expect(page.getByRole('heading', { level: 1 })).toBeVisible();
  return Math.round(await el.evaluate((e) => e.getBoundingClientRect().top + window.scrollY));
}

const same = (tops: Record<string, number>) => {
  const first = Object.values(tops)[0];
  return Object.fromEntries(Object.keys(tops).map((p) => [p, first]));
};

// On a phone the description wraps (FB-26), so the tab bar follows it.
for (const [view, size] of [['desktop', { width: 1280, height: 800 }]] as const) {
  test(`the tab bar stands at one height on every page with tabs (${view}, FB-13)`, async ({
    page,
    state,
  }) => {
    await page.setViewportSize(size);
    await login(page, 'admin', secret(state, 'admin'));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    const bars: Record<string, number> = {};
    const places: Record<string, number> = {};
    const paths = tabPages(state.servers.survival ?? state.server_id);
    for (const path of paths) {
      await page.goto(path);
      bars[path] = await top(page, '[role=tablist]');
    }
    expect(bars).toEqual(same(bars));
    // The tab bar is the one in the page head; Users and Manage servers
    // (FB-18) have no tabs, the place of the tab bar in their head stands
    // at the same height.
    const without = ['admin/users', 'admin/servers'];
    for (const path of [...paths, ...without]) {
      await page.goto(path);
      places[path] = await top(page, '[data-page-tabs]');
      if (!without.includes(path))
        await expect(page.locator('[data-page-tabs] [role=tablist]')).toHaveCount(1);
    }
    expect(places).toEqual(same(places));
  });
}

// D-329: on a desktop the description of every page fits its one line
// without being cut; in a narrower view it wraps and shows in full.
test('no description is cut: one line on a desktop, wrapped below (FB-13)', async ({
  page,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const line = page.locator('[data-page-description]');
  const measure = () =>
    line.evaluate((e) => ({
      lines: Math.round(
        e.getBoundingClientRect().height / parseFloat(getComputedStyle(e).lineHeight),
      ),
      cut: e.scrollWidth > e.clientWidth || e.scrollHeight > e.clientHeight,
    }));
  for (const path of pages.admin ?? []) {
    await page.setViewportSize({ width: 1280, height: 800 });
    await page.goto(path || './');
    await expect(line).toBeVisible();
    expect.soft(await measure(), path).toEqual({ lines: 1, cut: false });
    await page.setViewportSize({ width: 768, height: 844 });
    expect.soft((await measure()).cut, `${path} at 768 px`).toBe(false);
  }
});

test('on a phone a long description wraps and shows in full (FB-26)', async ({ page, state }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await login(page, 'admin', secret(state, 'admin'));
  await page.goto('profile');
  const line = page.locator('[data-page-description]');
  await expect(line).toBeVisible();
  const { height, lineHeight, cut } = await line.evaluate((e) => ({
    height: e.getBoundingClientRect().height,
    lineHeight: parseFloat(getComputedStyle(e).lineHeight),
    cut: e.scrollWidth > e.clientWidth,
  }));
  expect(height).toBeGreaterThan(lineHeight + 1);
  expect(cut).toBe(false);
});
