// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { expect, test } from './fixtures';
import { enter, fits } from './phone';

// The console on a phone (UI-012, CMD-003, Design 6.6).

// Toolbars break into further rows and keep every control in reach, down
// to the narrowest phones.
for (const width of [390, 320]) {
  test(`toolbars of console, logs and history fit ${width} px (UI-012)`, async ({
    page,
    state,
  }) => {
    await page.setViewportSize({ width, height: 844 });
    await enter(page, state, 'admin');
    const base = `servers/${state.servers.hostile}`;

    await page.goto(`${base}/console`);
    for (const name of ['Own commands', "Others' commands", 'Logs']) {
      await expect(page.getByRole('button', { name, exact: true })).toBeInViewport({ ratio: 1 });
    }
    const input = page.getByRole('textbox', { name: 'Command' });
    const said = `say ${width} ${Date.now()}`;
    await input.fill(said);
    await page.getByRole('button', { name: 'Send' }).tap();
    const block = page.getByRole('article', { name: said, exact: true });
    // The toolbar wraps to more rows; the console still brings the whole
    // new block into view by itself, above the input (C367, C427, CMD-012).
    await expect(block).toBeInViewport({ ratio: 1 });
    await expect(async () => {
      const b = await block.boundingBox();
      const f = await page.locator('form').filter({ has: input }).boundingBox();
      expect(b && f && b.y + b.height <= f.y + 1, 'block above the input').toBe(true);
    }).toPass();
    // A tap on the line brings the copy button, the time, user and role.
    const copy = block.getByRole('button', { name: 'Copy the block' });
    await expect(copy).toHaveCount(0);
    await block.getByText(said, { exact: true }).first().tap();
    await expect(copy).toBeVisible();
    await expect(block).toContainText(/, \d{2}:\d{2} · admin · RCON admin/);
    await fits(page);

    await page.goto(`${base}/logs`);
    for (const name of ['Follow', 'Wrap lines', 'Clear view', 'Copy the shown lines']) {
      await expect(page.getByRole('button', { name })).toBeInViewport({ ratio: 1 });
    }
    await fits(page);

    await page.goto(`${base}/history`);
    await page.getByText('Answer', { exact: true }).first().tap();
    await expect(page.getByRole('button', { name: 'Copy the answer' })).toBeVisible();
    await fits(page);
  });
}

test('the console works by touch and hides the timeline (Design 6.5)', async ({ page, state }) => {
  await enter(page, state, 'admin');
  await page.goto(`servers/${state.servers.survival}/console`);
  await expect(page.getByRole('navigation', { name: 'Timeline' })).toBeHidden();
  const input = page.getByRole('textbox', { name: 'Command' });
  await input.tap();
  await input.fill('whitelist');
  const chips = page.getByRole('list', { name: 'Suggestions' });
  await expect(chips).toBeVisible();
  await fits(page);
  await chips.getByRole('button').first().tap();
  await expect(input).toHaveValue(/^whitelist \S* ?$/);
  await input.fill('list');
  await page.getByRole('button', { name: 'Send' }).tap();
  const console_ = page.getByRole('region', { name: 'Console' });
  await expect(console_.getByRole('article', { name: 'list', exact: true }).last()).toBeVisible();
  await fits(page);
  // The input stays on the screen, however long the console is.
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(input).toBeInViewport();
});

test('member console: input like the admin console, one card open, players (Design 6.6, CMD-003)', async ({
  page,
  state,
}) => {
  await enter(page, state, 'mod');
  await page.goto(`servers/${state.servers.survival}/console`);
  // The input line and the palette are in reach as in the admin console.
  const input = page.getByRole('textbox', { name: 'Command' });
  await expect(input).toBeInViewport({ ratio: 1 });
  await expect(page.getByRole('button', { name: /^Command palette/ })).toBeInViewport({ ratio: 1 });
  const said = `say phone ${Date.now()}`;
  await input.fill(said);
  await page.getByRole('button', { name: 'Send' }).tap();
  const console = page.getByRole('region', { name: 'Console' });
  await expect(console.getByRole('listitem').filter({ hasText: said })).toBeInViewport();
  await fits(page);
  const commands = page.getByRole('region', { name: 'Commands' });
  const card = (path: string) => commands.getByRole('form', { name: path, exact: true });
  await expect(card('list').getByRole('button', { name: 'Run' })).toBeVisible();
  // The first card with fields is open, the next opens in its place.
  await expect(card('kick').getByLabel(/^player\*?$/)).toBeVisible();
  await expect(card('say').getByRole('button', { name: 'Run' })).toHaveCount(0);
  await card('say').getByRole('button', { expanded: false }).tap();
  await expect(card('say').getByRole('button', { name: 'Run' })).toBeVisible();
  await expect(card('kick').getByLabel(/^player\*?$/)).toHaveCount(0);
  await card('kick').getByRole('button', { expanded: false }).tap();
  await fits(page);
  // The search opens the first match that has fields.
  const search = page.getByRole('searchbox', { name: 'Search commands' });
  await search.fill('whitelist');
  await expect(card('whitelist add').getByLabel(/^player\*?$/)).toBeVisible();
  await search.fill('');

  const sheet = page.getByRole('region', { name: 'Players online' });
  await sheet.scrollIntoViewIfNeeded();
  await expect(sheet).toBeInViewport();
  await card('kick')
    .getByLabel(/^player\*?$/)
    .tap();
  await sheet.getByRole('button', { name: 'Steve' }).tap();
  await expect(card('kick').getByLabel(/^player\*?$/)).toHaveValue('Steve');
  await card('kick').getByRole('button', { name: 'Run' }).tap();
  await expect(console).toContainText('kick Steve');

  await sheet.getByRole('button', { expanded: true }).tap();
  await expect(sheet.getByRole('button', { name: 'Steve' })).toHaveCount(0);
  await sheet.getByRole('button', { expanded: false }).tap();
  await expect(sheet.getByRole('button', { name: 'Steve' })).toBeVisible();
});
