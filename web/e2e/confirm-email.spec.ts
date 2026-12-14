// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, test } from './fixtures';

// The link of a new address opens without a session; a link that can't be
// used names no date it does not know (FB-3, D-211, D-218). The token
// leaves the address bar.
test('confirm email: an unusable link without a session (FB-3)', async ({ page }) => {
  await page.goto('confirm-email#made-up-token-of-some-length');
  await expect(
    page.getByRole('heading', { name: "This link can't be used anymore" }),
  ).toBeVisible();
  await expect(
    page.getByText('It expired, was used already, or a newer link replaced it.'),
  ).toBeVisible();
  await expect(page.getByRole('link', { name: 'Sign in' })).toBeVisible();
  expect(new URL(page.url()).hash).toBe('');
});
