// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Locator, Page } from '@playwright/test';
import { expect, login, secret, test, type StackState } from './fixtures';

const consoleOf = (page: Page) => page.getByRole('region', { name: 'Console' });
const input = (page: Page) => page.getByRole('textbox', { name: 'Command' });
const block = (page: Page, command: string) =>
  consoleOf(page).getByRole('article', { name: command, exact: true });

async function openConsole(page: Page, state: StackState, server: string) {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto(`servers/${state.servers[server]}/console`);
  await expect(consoleOf(page)).toBeVisible();
}

async function send(page: Page, command: string) {
  await input(page).fill(command);
  await input(page).press('Enter');
  await expect(block(page, command).last()).toBeVisible();
}

// CMD-012 with the measures and colours of Design 11.1 and 11.12, dark.
test.use({ colorScheme: 'dark' });
const colours = {
  own: 'rgb(125, 207, 180)',
  others: 'rgb(138, 175, 196)',
  answer: 'rgb(173, 180, 192)',
  error: 'rgb(248, 113, 113)',
  muted: 'rgb(154, 161, 174)',
};
const css = (el: Locator, name: string) =>
  el.evaluate((e, n) => getComputedStyle(e).getPropertyValue(n), name);

test('lines with symbol, answer behind the command, copy (CMD-012)', async ({
  page,
  state,
  context,
}) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write']);
  await openConsole(page, state, 'survival');
  // The history comes first (G1).
  const other = block(page, 'say hi from mod');
  await expect(other).toBeVisible();
  await send(page, 'list');
  const b = block(page, 'list').last();
  await expect(b).toContainText('list → There are 2 of a max of 20 players online');
  await expect(b.locator('time')).toHaveText(/^\d{2}:\d{2}:\d{2}$/);
  // Time, user and role are at the symbol; only others are named in the line.
  await expect(b.getByRole('img')).toHaveAttribute(
    'title',
    /^Own command · .+, \d{2}:\d{2} · admin · RCON admin$/,
  );
  await expect(b).not.toContainText('admin');
  await expect(other).toContainText('mod say hi from mod');
  await expect(other.getByRole('img')).toHaveAccessibleName(/^Command of mod · .+ · Moderator$/);

  // Order and measures: time, symbol, text; 13 px on 16 px, no bold.
  const code = b.locator('code');
  expect(await css(code, 'font-family')).toMatch(/^"?IBM Plex Mono/);
  expect(await css(code, 'font-size')).toBe('13px');
  expect(await css(code, 'line-height')).toBe('16px');
  expect(await css(code, 'font-weight')).toBe('400');
  const x = async (l: Locator) => (await l.boundingBox())?.x ?? -1;
  expect(await x(b.locator('time'))).toBeLessThan(await x(b.getByRole('img')));
  expect(await x(b.getByRole('img'))).toBeLessThan(await x(code));
  expect((await b.getByRole('img').locator('svg').boundingBox())?.width).toBe(15);
  expect(await css(code, 'color')).toBe(colours.own);
  expect(await css(b.locator('pre'), 'color')).toBe(colours.answer);
  expect(await css(other.locator('code'), 'color')).toBe(colours.others);
  expect(await css(b.locator('time'), 'color')).toBe(colours.muted);

  await b.getByRole('button', { name: 'Copy the block' }).click();
  await expect(b).toContainText('Copied');
  const copied = await page.evaluate(() => navigator.clipboard.readText());
  expect(copied).toContain('list\nThere are 2 of a max of 20 players online');
});

test('a long answer stands whole below its command, dense as a log (CMD-012)', async ({
  page,
  state,
}) => {
  const rows = Array.from({ length: 200 }, (_, i) => `#${i}   player ${i}`).join('\n');
  const item = (id: string, command: string, response: string) => ({
    request_id: id,
    ts: `2026-12-15T10:00:0${id}Z`,
    command,
    response,
    result: 'ok',
  });
  await page.route('**/history?*', (r) =>
    r.fulfill({
      json: {
        items: [item('3', 'save', ''), item('2', 'seed', 'Seed: 1'), item('1', 'players', rows)],
        next_cursor: '',
      },
    }),
  );
  await openConsole(page, state, 'outpost');
  const save = block(page, 'save');
  const seed = block(page, 'seed');
  await expect(save).toBeVisible();
  // One line each, without a gap between them.
  const [s, e] = [await save.boundingBox(), await seed.boundingBox()];
  expect(e?.height).toBe(16);
  expect((s?.y ?? 0) - (e?.y ?? 0)).toBe(16);
  const players = block(page, 'players');
  await expect(players.locator('pre')).toHaveText(rows, { useInnerText: true });
  // The command, then its 200 lines.
  expect((await players.boundingBox())?.height).toBe(201 * 16);
  await expect(players.getByRole('button', { name: /more lines/ })).toHaveCount(0);
});

test('the console fills the window, only its lines scroll (CMD-012)', async ({ page, state }) => {
  await page.setViewportSize({ width: 1280, height: 940 });
  await openConsole(page, state, 'survival');
  for (let i = 0; i < 3; i++) await send(page, `say fill ${i}`);
  const bottom = async () => {
    const b = await consoleOf(page).boundingBox();
    return (b?.y ?? 0) + (b?.height ?? 0);
  };
  // The padding of the page is all that is left below.
  await expect.poll(bottom).toBe(940 - 32);
  expect(await page.evaluate(() => document.documentElement.scrollHeight)).toBe(940);
  await expect(input(page)).toBeInViewport({ ratio: 1 });
  // A low window: 320 px at least, then the page scrolls.
  await page.setViewportSize({ width: 1280, height: 420 });
  await expect.poll(async () => (await consoleOf(page).boundingBox())?.height).toBe(320);
});

test('timeline markers jump to their block; errors are red (CMD-013)', async ({ page, state }) => {
  await openConsole(page, state, 'arena');
  // arena rejects the RCON password: the command fails.
  await input(page).fill('list');
  await input(page).press('Enter');
  const failed = block(page, 'list').last();
  await expect(failed).toHaveAttribute('data-tone', 'error');
  // The reason in red, behind the command in its own colour (CMD-012).
  const why = failed.getByText('The server is not reachable');
  expect(await css(why, 'color')).toBe(colours.error);
  expect(await css(failed.locator('code'), 'color')).toBe(colours.own);
  const timeline = page.getByRole('navigation', { name: 'Timeline' });
  const markers = timeline.getByRole('button');
  // One marker per block: commands and log deliveries. Tick lines keep
  // coming, so both are counted at the same moment.
  await expect(consoleOf(page).getByRole('region', { name: 'Log lines' }).first()).toBeVisible();
  const counts = await page.evaluate(() => {
    const c = document.querySelector('[aria-label="Console"]');
    return {
      blocks: c?.querySelectorAll('article, section[aria-label="Log lines"]').length ?? -1,
      markers: c?.querySelectorAll('nav[aria-label="Timeline"] button').length ?? -2,
    };
  });
  expect(counts.markers).toBe(counts.blocks);
  await expect(markers.last()).toHaveAttribute('data-tone', 'error');
  await expect(markers.last()).toHaveClass(/bg-danger/);

  await page.goto(`servers/${state.servers.survival}/console`);
  for (let i = 0; i < 12; i++) await send(page, `say marker ${i}`);
  const first = page.getByRole('navigation', { name: 'Timeline' }).getByRole('button').first();
  const name = (await first.getAttribute('title')) ?? '';
  await first.click();
  await expect(block(page, name).first()).toBeInViewport();
});

test('tracks and filter; others live (CMD-014)', async ({ page, state, browser }) => {
  await openConsole(page, state, 'survival');
  // Logs of the agent arrive while the track is on (G2).
  const logs = consoleOf(page).getByRole('region', { name: 'Log lines' });
  await expect(logs.first()).toContainText('Steve joined the game');
  await expect(logs.first()).toContainText('Done (1.2s)!');
  await expect(logs.first()).not.toContainText('§');

  // A moderator's command shows up live.
  const mod = await browser.newContext();
  const modPage = await mod.newPage();
  await login(modPage, 'mod', secret(state, 'mod'));
  await expect(modPage.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const status = await modPage.evaluate(
    (id) =>
      fetch(`api/v1/servers/${id}/commands`, {
        method: 'POST',
        headers: { 'X-RCD-Request': '1', 'Content-Type': 'application/json' },
        body: JSON.stringify({ command: 'say live from mod' }),
      }).then((r) => r.status),
    state.servers.survival,
  );
  expect(status).toBe(200);
  await mod.close();
  const live = block(page, 'say live from mod');
  await expect(live).toBeVisible();
  await expect(live).toHaveAttribute('data-tone', 'others');

  const track = (name: string) => consoleOf(page).getByRole('button', { name, exact: true });
  await track("Others' commands").click();
  await expect(live).toHaveCount(0);
  await track("Others' commands").click();
  await track('Logs').click();
  await expect(logs).toHaveCount(0);
  await track('Logs').click();
  const own = consoleOf(page).locator('article[data-tone="own"]');
  await expect(own.first()).toBeVisible();
  await track('Own commands').click();
  await expect(own).toHaveCount(0);
  await track('Own commands').click();

  await page.getByRole('searchbox', { name: 'Filter the console' }).fill('live from');
  await expect(consoleOf(page).getByRole('article')).toHaveCount(1);
});

test('an answer stays with its server across a switch (CMD-001)', async ({ page, state }) => {
  await openConsole(page, state, 'creative');
  const star = page.getByRole('button', { name: 'Add to favorites' });
  await page.waitForLoadState('networkidle');
  if (await star.count()) await star.click();
  await page.goto(`servers/${state.servers.survival}/console`);
  const star2 = page.getByRole('button', { name: 'Add to favorites' });
  await page.waitForLoadState('networkidle');
  if (await star2.count()) await star2.click();
  const bar = page.getByRole('navigation', { name: 'Favorites' });

  // The answer comes after a second, the user is on another server by then.
  await input(page).fill('say slowly to survival');
  await input(page).press('Enter');
  await bar.getByRole('link', { name: 'creative' }).click();
  await expect(page.getByRole('heading', { name: 'creative', level: 1 })).toBeVisible();

  // A draft stays with its server, and the input here is free at once.
  await expect(input(page)).toHaveValue('');
  await input(page).fill('a draft for creative');
  await page.waitForTimeout(1500);
  await expect(block(page, 'say slowly to survival')).toHaveCount(0);

  await bar.getByRole('link', { name: 'survival' }).click();
  await expect(block(page, 'say slowly to survival').last()).toContainText('Done:');
  await expect(input(page)).toHaveValue('');
  await bar.getByRole('link', { name: 'creative' }).click();
  await expect(input(page)).toHaveValue('a draft for creative');
  await input(page).fill('');
});

test('suggestions, hint and own commands on arrow up (CMD-015)', async ({ page, state }) => {
  await openConsole(page, state, 'survival');
  await send(page, 'say first');
  await input(page).fill('whi');
  const list = page.getByRole('list', { name: 'Suggestions' });
  await expect(list.getByRole('listitem').first()).toContainText('whitelist add');
  await input(page).press('Tab');
  await expect(input(page)).toHaveValue('whitelist add ');
  await expect(input(page)).toBeFocused();
  // Then the players, the one chosen with the arrow keys on Enter.
  await expect(list.getByRole('listitem')).toHaveText([/^Steve/, /^<b>Alex<\/b>/]);
  await input(page).pressSequentially('ste');
  await input(page).press('ArrowDown');
  await input(page).press('Enter');
  await expect(input(page)).toHaveValue('whitelist add Steve');
  await expect(list).toHaveCount(0);
  // Fixed values, and in grey what is missing.
  await input(page).fill('time set');
  const hint = page.getByText('time', { exact: true }).and(page.locator('[aria-hidden] span'));
  await expect(hint).toBeVisible();
  expect(await css(hint, 'color')).toBe(colours.muted);
  expect(await css(input(page), 'color')).toBe('rgb(214, 218, 226)');
  await input(page).fill('time set n');
  await expect(list.getByRole('listitem')).toHaveText([/^noon/, /^night/]);
  await list.getByRole('button', { name: 'night' }).click();
  await expect(input(page)).toHaveValue('time set night');
  // No room for the hint in a full line.
  await input(page).fill(`kick ${'x'.repeat(200)}`);
  const cut = page.getByText('[reason]');
  const [h, f] = [await cut.boundingBox(), await input(page).boundingBox()];
  expect(h && f && h.y >= f.y + f.height - 2, 'the hint is below the line').toBe(true);
  await input(page).fill('');
  await input(page).press('ArrowUp');
  await expect(input(page)).toHaveValue('say first');
  await input(page).press('ArrowDown');
  await expect(input(page)).toHaveValue('');
});

test('favorites switch servers without a reload (CMD-001)', async ({ page, state }) => {
  await openConsole(page, state, 'creative');
  const star = page.getByRole('button', { name: 'Add to favorites' });
  await page.waitForLoadState('networkidle');
  if (await star.count()) await star.click();
  await expect(page.getByRole('button', { name: 'Remove from favorites' })).toBeVisible();
  await page.goto(`servers/${state.servers.survival}/console`);
  const star2 = page.getByRole('button', { name: 'Add to favorites' });
  await page.waitForLoadState('networkidle');
  if (await star2.count()) await star2.click();
  await send(page, 'say on survival');
  await page.evaluate(() => {
    (window as unknown as { marker: number }).marker = 42;
  });
  const bar = page.getByRole('navigation', { name: 'Favorites' });
  await bar.getByRole('link', { name: 'creative' }).click();
  await expect(page).toHaveURL(new RegExp(`consoles/${state.servers.creative}/console$`));
  await expect(page.getByRole('heading', { name: 'creative', level: 1 })).toBeVisible();
  await send(page, 'say on creative');
  await expect(block(page, 'say on survival')).toHaveCount(0);
  await bar.getByRole('link', { name: 'survival' }).click();
  await expect(block(page, 'say on survival').last()).toBeVisible();
  await bar.getByRole('link', { name: 'creative' }).click();
  await expect(block(page, 'say on creative').last()).toBeVisible();
  // No reload happened: the page's state is still there.
  expect(await page.evaluate(() => (window as unknown as { marker?: number }).marker)).toBe(42);
});
