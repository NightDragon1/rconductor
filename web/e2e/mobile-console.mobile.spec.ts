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
    // Tracks and filter open behind one button (CMD-014).
    const tracks = page.getByRole('group', { name: 'Tracks' });
    await expect(tracks).toHaveCount(0);
    await page.getByRole('button', { name: 'Filter', exact: true }).tap();
    for (const name of ['Own commands', "Others' commands", 'Logs']) {
      await expect(tracks.getByRole('button', { name, exact: true })).toBeInViewport({ ratio: 1 });
    }
    await expect(tracks.getByRole('searchbox', { name: 'Filter the console' })).toBeInViewport({
      ratio: 1,
    });
    await fits(page);
    await page.getByRole('button', { name: 'Filter', exact: true }).tap();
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

test('a hidden track shows at the filter button, tools in a menu (CMD-014)', async ({
  page,
  state,
}) => {
  await enter(page, state, 'admin');
  await page.goto(`servers/${state.servers.survival}/console`);
  await page.getByRole('button', { name: 'Filter', exact: true }).tap();
  const tracks = page.getByRole('group', { name: 'Tracks' });
  // Two columns, in the order of the desktop.
  const box = async (name: string) =>
    (await tracks.getByRole('button', { name }).boundingBox()) ?? { x: -1, y: -1, width: 0 };
  const [own, others, logs] = [
    await box('Own commands'),
    await box("Others' commands"),
    await box('Logs'),
  ];
  expect(others.y).toBe(own.y);
  expect(others.x).toBeGreaterThan(own.x);
  expect(logs.x).toBe(own.x);
  expect(logs.y).toBeGreaterThan(own.y);
  await tracks.getByRole('button', { name: 'Logs' }).tap();
  await tracks.getByRole('button', { name: "Others' commands" }).tap();
  const filter = page.getByRole('button', { name: 'Filter · 2 hidden' });
  await filter.tap();
  await expect(tracks).toHaveCount(0);
  await expect(filter).toBeVisible();

  const more = page.getByRole('button', { name: 'More: templates, several servers' });
  await more.tap();
  await page.getByRole('menuitem', { name: 'Several servers' }).tap();
  await expect(page.getByRole('dialog')).toBeVisible();
  await page.keyboard.press('Escape');
  await more.tap();
  await page.getByRole('menuitem', { name: 'Templates' }).tap();
  await expect(page.getByRole('dialog', { name: 'Templates' })).toBeVisible();
});

test('suggestions as rows above the input, the window filled (CMD-015, Design 11.2)', async ({
  page,
  state,
}) => {
  const entries = Array.from({ length: 6 }, (_, i) => ({
    name: `Jo ${i}`,
    id: `${i + 1}`,
    value: `${i + 1}`,
    ...(i === 0 ? {} : { ping: 60 + i }),
  }));
  await page.route('**/api/v1/servers/*/players', (r) =>
    r.fulfill({
      json: { available: true, stale: false, players: entries.map((e) => e.name), entries },
    }),
  );
  await enter(page, state, 'admin');
  await page.goto(`servers/${state.servers.survival}/console`);
  await expect(page.getByRole('navigation', { name: 'Timeline' })).toBeHidden();
  await expect(page.getByRole('button', { name: 'Blocks' })).toHaveCount(0);
  const input = page.getByRole('textbox', { name: 'Command' });
  // Below 16 px the phone would zoom in.
  expect(await input.evaluate((e) => getComputedStyle(e).fontSize)).toBe('16px');
  const palette = page.getByRole('button', { name: /^Command palette/ });
  expect((await palette.boundingBox())?.x).toBeLessThan((await input.boundingBox())?.x ?? 0);
  await input.tap();
  await input.fill('kick Jo');
  const rows = page.getByRole('list', { name: 'Suggestions' }).getByRole('button');
  await expect(rows).toHaveCount(4);
  await expect(rows.nth(0)).toHaveText('Jo 01');
  await expect(rows.nth(1)).toHaveText('Jo 1261 ms');
  const form = (await page.locator('form').filter({ has: input }).boundingBox()) ?? { width: 0 };
  const at = (await input.boundingBox())?.y ?? 0;
  let y = 0;
  for (const row of await rows.all()) {
    const b = (await row.boundingBox()) ?? { y: 0, height: 0, width: 0 };
    expect(b.height).toBeGreaterThanOrEqual(44);
    expect(b.width).toBeGreaterThan(form.width - 24);
    expect(b.y).toBeGreaterThan(y);
    expect(b.y + b.height).toBeLessThanOrEqual(at);
    y = b.y;
  }
  // The rows take room from the lines, which stay at their end.
  const left = () =>
    page
      .getByRole('region', { name: 'Console' })
      .locator('article')
      .first()
      .evaluate((e) => {
        let el: Element | null = e;
        while (el && !/auto|scroll/.test(getComputedStyle(el).overflowY)) el = el.parentElement;
        return el ? el.scrollHeight - el.scrollTop - el.clientHeight : -1;
      });
  await expect.poll(async () => Math.abs(await left())).toBeLessThan(20);
  await fits(page);
  await rows.nth(1).tap();
  await expect(input).toHaveValue('kick 2 ');
  await input.fill('list');
  await page.getByRole('button', { name: 'Send' }).tap();
  const console_ = page.getByRole('region', { name: 'Console' });
  await expect(console_.getByRole('article', { name: 'list', exact: true }).last()).toBeVisible();
  await fits(page);

  // The input stays on the screen, the console fills the window, and with
  // the keyboard open it keeps at least 320 px.
  await page.evaluate(() => window.scrollTo(0, 0));
  await expect(input).toBeInViewport({ ratio: 1 });
  const height = async () => Math.round((await console_.boundingBox())?.height ?? 0);
  const full = await height();
  await page.setViewportSize({ width: 390, height: 1000 });
  await expect.poll(height).toBeGreaterThan(full);
  await page.setViewportSize({ width: 390, height: 420 });
  await expect.poll(height).toBe(320);
  await input.focus();
  await expect(input).toBeInViewport({ ratio: 1 });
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
