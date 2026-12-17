// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test } from './fixtures';

// The nodes of the topology hold their lines (FB-22): on a desktop the
// status with since and the agent line with the count are not cut off, and
// on a phone the status line stays inside its node.
async function topology(page: Page, width: number, height: number) {
  await page.setViewportSize({ width, height });
  await page.goto('consoles/topology');
  await expect(page.locator('li[data-status]').first()).toBeVisible();
  await page.waitForLoadState('networkidle');
}

test.beforeEach(async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
});

test('a desktop shows the whole status and agent line of each node (FB-22)', async ({ page }) => {
  await topology(page, 1440, 900);
  const cut = await page.evaluate(() =>
    Array.from(document.querySelectorAll('[aria-label="Hosts"] li p, [aria-label="Hosts"] span'))
      .filter((e) => e.clientWidth > 1 && e.scrollWidth > e.clientWidth + 1)
      .map((e) => e.textContent),
  );
  expect(cut).toEqual([]);
});

// A phone shows the cards instead (FB-26); the narrowest view with a
// topology is the next one up.
test('a narrow view keeps the status line inside its server node (FB-22)', async ({ page }) => {
  await topology(page, 768, 844);
  const out = await page.evaluate(() =>
    Array.from(document.querySelectorAll('li[data-status]')).flatMap((li) => {
      const node = li.getBoundingClientRect();
      const status = li.querySelector('p')?.getBoundingClientRect();
      return status && status.height > 0 && status.bottom <= node.bottom - 4
        ? []
        : [li.getAttribute('data-status')];
    }),
  );
  expect(out).toEqual([]);
  // The node stays one tap target of at least 44 px (UI-012).
  const link = page.locator('li[data-status] a').first();
  const box = await link.boundingBox();
  expect(box?.height ?? 0).toBeGreaterThanOrEqual(44);
});
