// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Locator } from '@playwright/test';
import { expect, login, secret, test } from './fixtures';

// The backups page (NFR-022, FB-1): filter, selection, one delete for
// several, and the colors of the symbols of a row in both designs.

const color = (e: Locator) => e.evaluate((x) => getComputedStyle(x).color);

test('several manual backups are filtered, chosen and deleted', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await page.goto('admin/backups');
  const create = page.getByRole('button', { name: 'Back up now' });
  const manual = page.getByRole('button', { name: /^Manual \d+$/ });
  await expect(manual).toHaveText('Manual 0');
  for (const n of [1, 2]) {
    await create.click();
    await expect(manual).toHaveText(`Manual ${n}`);
  }
  await manual.click();
  const rows = page.getByTestId('backup');
  await expect(rows).toHaveCount(2);

  const row = rows.first();
  const download = row.getByRole('button', { name: /^Download the backup of/ });
  const remove = row.getByRole('button', { name: /^Delete the backup of/ });
  const theme = (name: string) =>
    page.evaluate((n) => document.documentElement.setAttribute('data-theme', n), name);
  // #9aa1ae and #f87171, #4d5563 and #b91c1c (Design 11.10).
  await theme('dark');
  await expect.poll(() => color(download)).toBe('rgb(154, 161, 174)');
  await expect.poll(() => color(remove)).toBe('rgb(248, 113, 113)');
  await theme('light');
  await expect.poll(() => color(download)).toBe('rgb(77, 85, 99)');
  await expect.poll(() => color(remove)).toBe('rgb(185, 28, 28)');

  const saved = page.waitForEvent('download');
  await download.click();
  expect((await saved).suggestedFilename()).toMatch(/^rconductor-.*-manual\.db$/);

  const all = page.getByRole('checkbox', { name: 'Select all' });
  await row.getByRole('checkbox').check();
  await expect(all).toHaveJSProperty('indeterminate', true);
  await all.click();
  await expect(page.getByText('2 selected')).toBeVisible();
  await page
    .getByRole('toolbar', { name: 'Mass actions' })
    .getByRole('button', { name: 'Delete' })
    .click();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('Delete 2 backups? This cannot be undone.');
  await expect(dialog).toContainText('Manual: 2');
  await dialog.getByRole('button', { name: 'Delete' }).click();
  await expect(page.getByRole('status')).toHaveText('2 backups deleted.');
  await expect(manual).toHaveText('Manual 0');

  await page.goto('audit');
  await expect(page.getByText('backup.delete').first()).toBeVisible();
});
