// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test } from './fixtures';

// A command list belongs to an area (M-9, FB-1): the RCON admin chooses
// one of the areas he sees, a server admin with one area creates in it
// without a choice. The stack makes sadmin (with reset) the admin of
// survival, in the zone core of his area; the area shows as its admins
// with its zones.
const sadminArea = /^sadmin( \+ \S+)* \(.*\bcore\b.*\)$/;

const uniq = (p: string) => `${p}-${Date.now() % 1000000}-${Math.floor(Math.random() * 1000)}`;

const row = (page: Page, name: string) =>
  page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });

async function create(page: Page, name: string) {
  await page.getByLabel('Name of a new list').fill(name);
  await page.getByRole('button', { name: 'Create list' }).click();
  await expect(page.getByRole('alert')).toHaveCount(0);
  await expect(page.getByRole('complementary', { name: `Details of ${name}` })).toBeVisible();
}

test('the RCON admin creates a list in the area he chooses (FB-1)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await page.goto('admin/command-lists');
  await expect(page.getByRole('columnheader', { name: 'Area' })).toBeVisible();
  const area = page.getByRole('combobox', { name: 'Area of the new list' });
  // No list without an area: Create waits for the choice.
  await page.getByLabel('Name of a new list').fill('Mods');
  await expect(page.getByRole('button', { name: 'Create list' })).toBeDisabled();
  // The servers without a server admin are an area of the RCON admin too.
  await expect(area.getByRole('option', { name: 'No admin', exact: true })).toHaveCount(1);
  const value = await area.getByRole('option', { name: sadminArea }).getAttribute('value');
  await area.selectOption(value ?? '');

  const name = uniq('Mods');
  await create(page, name);
  await expect(row(page, name).getByRole('cell').nth(1)).toHaveText(sadminArea);
  // The name is no button; Edit is the main action of the row (D-300).
  await expect(row(page, name).getByRole('button', { name, exact: true })).toHaveCount(0);
  await page.getByRole('button', { name: 'Close the details' }).click();
  await row(page, name).getByRole('button', { name: 'Edit' }).click();
  await expect(page.getByRole('complementary', { name: `Details of ${name}` })).toBeVisible();

  // A list for the servers without a server admin shows it in its row.
  await page.getByRole('button', { name: 'Close the details' }).click();
  await area.selectOption({ label: 'No admin' });
  const unassigned = uniq('Spare');
  await create(page, unassigned);
  await expect(row(page, unassigned).getByRole('cell').nth(1)).toHaveText('No admin');
});

test('a server admin with one area creates without a choice (FB-1)', async ({ page, state }) => {
  await login(page, 'sadmin', secret(state, 'sadmin'));
  await page.goto('admin/command-lists');
  await expect(page.getByLabel('Name of a new list')).toBeVisible();
  await expect(page.getByRole('combobox', { name: 'Area of the new list' })).toHaveCount(0);

  const name = uniq('Mods');
  await create(page, name);
  await expect(row(page, name).getByRole('cell').nth(1)).toHaveText(sadminArea);
});
