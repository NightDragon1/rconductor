// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test, type StackState } from './fixtures';

// The console of moderator and supporter (CMD-002 rev 2, CMD-003 rev 2,
// D-263): free input that the backend checks against the own list, the
// list as cards and in the palette, and only the answers to the own
// commands.

const consoleOf = (page: Page) => page.getByRole('region', { name: 'Console' });
const latest = (page: Page) => consoleOf(page).getByRole('listitem').last();
const tabs = (page: Page) => page.getByRole('tablist', { name: 'Server tabs' }).getByRole('tab');

async function open(page: Page, state: StackState, user: string) {
  await login(page, user, secret(state, user));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto(`consoles/${state.servers.survival}`);
  await expect(page).toHaveURL(/\/console$/);
}

async function type(page: Page, command: string) {
  await page.getByRole('textbox', { name: 'Command' }).fill(command);
  await page.getByRole('button', { name: 'Send' }).click();
}

for (const user of ['mod', 'sup']) {
  test(`${user}: the console replaces the commands; the backend checks every command (CMD-002, CMD-003)`, async ({
    page,
    state,
  }) => {
    await open(page, state, user);
    await expect(tabs(page)).toHaveText(['Overview', 'Console', 'History']);
    // No tracks and no logs of the admin console.
    for (const name of ['Logs', "Others' commands"]) {
      await expect(page.getByRole('button', { name, exact: true })).toHaveCount(0);
    }
    await expect(page.getByRole('region', { name: 'Log lines' })).toHaveCount(0);

    await type(page, 'list');
    await expect(latest(page)).toContainText('There are 2 of a max of 20');
    // Refusals in words, the input stays free.
    await type(page, 'op Steve');
    await expect(latest(page)).toContainText('op Steve');
    await expect(latest(page)).toContainText('Not in your command list');
    await type(page, 'execute run say hi');
    await expect(latest(page)).toContainText('This command is blocked for your role');
    await type(page, 'whitelist add Steve two');
    await expect(latest(page)).toContainText('The command does not fit its fields');
    await type(page, 'say a\u0007b');
    await expect(latest(page)).toContainText('say ab');

    // The answer is in the history too.
    await page.getByRole('link', { name: 'Show all' }).click();
    await expect(page.getByRole('region', { name: 'History' })).toContainText(
      'There are 2 of a max of 20',
    );

    // The former tab does not exist.
    await page.goto(`consoles/${state.servers.survival}/commands`);
    await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
  });
}

test('palette, completion and cards offer the own list with players (CMD-003)', async ({
  page,
  state,
}) => {
  // The moderator: the supporter's burst of three is spent above.
  await open(page, state, 'mod');
  // The palette offers what the backend returned for the moderator.
  await page.getByRole('button', { name: /^Command palette/ }).click();
  const search = page.getByRole('combobox', { name: 'Search commands, templates and favorites' });
  await search.fill('stop');
  await expect(page.getByRole('dialog')).toContainText('Nothing matches.');
  await search.fill('time set');
  await page
    .getByRole('listbox', { name: 'Results' })
    .getByRole('option')
    .filter({ has: page.locator('code', { hasText: /^time set$/ }) })
    .click();
  const input = page.getByRole('textbox', { name: 'Command' });
  await expect(input).toHaveValue('time set ');

  // Completion of the list on Tab.
  await input.fill('whi');
  await expect(page.getByRole('list', { name: 'Suggestions' })).toContainText('whitelist add');
  await input.press('Tab');
  await expect(input).toHaveValue('whitelist add ');
  await input.fill('');

  // Cards with the fields of the profile and the players online.
  const cards = page.getByRole('region', { name: 'Commands' });
  const wl = cards.getByRole('form', { name: 'whitelist add', exact: true });
  await wl.getByLabel(/^player\*?$/).click();
  await page
    .getByRole('region', { name: 'Players online' })
    .getByRole('button', { name: 'Steve' })
    .click();
  await expect(wl.getByLabel(/^player\*?$/)).toHaveValue('Steve');
  await wl.getByRole('button', { name: 'Run' }).click();
  await expect(latest(page)).toContainText('whitelist add Steve');
  // The own commands on the arrow keys.
  await input.press('ArrowUp');
  await expect(input).toHaveValue('whitelist add Steve');
});

test('nothing of other users reaches the console, not even of the own supporter', async ({
  page,
  browser,
  state,
}) => {
  const stamp = Date.now();
  await open(page, state, 'mod');
  await type(page, `say mod before ${stamp}`);
  await expect(latest(page)).toContainText(`say mod before ${stamp}`);

  // The supporter sends while the console of the moderator is open.
  const sup = await browser.newContext();
  try {
    const supPage = await sup.newPage();
    await login(supPage, 'sup', secret(state, 'sup'));
    await expect(supPage.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    const status = await supPage.evaluate(
      ({ id, command }) =>
        fetch(`api/v1/servers/${id}/commands`, {
          method: 'POST',
          headers: { 'X-RCD-Request': '1', 'Content-Type': 'application/json' },
          body: JSON.stringify({ command }),
        }).then((r) => r.status),
      { id: state.servers.survival, command: `say sup live ${stamp}` },
    );
    expect(status).toBe(200);
  } finally {
    await sup.close();
  }
  // An own command after it arrives; the other one does not.
  await type(page, `say mod after ${stamp}`);
  await expect(latest(page)).toContainText(`say mod after ${stamp}`);
  await expect(consoleOf(page)).not.toContainText(`sup live ${stamp}`);

  // The moderator may read it in the history (ROLE-009), not in the console.
  await page.getByRole('link', { name: 'Show all' }).click();
  await expect(page.getByRole('region', { name: 'History' })).toContainText(
    `say sup live ${stamp}`,
  );
  await page.getByRole('tab', { name: 'Console' }).click();
  await expect(consoleOf(page)).toContainText(`say mod after ${stamp}`);
  await expect(consoleOf(page)).not.toContainText(`sup live ${stamp}`);
  await page.reload();
  await expect(consoleOf(page)).toContainText(`say mod after ${stamp}`);
  await expect(consoleOf(page)).not.toContainText(`sup live ${stamp}`);
});
