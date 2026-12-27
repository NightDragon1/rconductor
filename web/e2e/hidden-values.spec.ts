// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, rcd, secret, test, type StackState } from './fixtures';

// UI-032: the RCON admin switches CPU, memory and ports off for the server
// admins. Their open pages follow without a reload, on the card, the page
// of the server and the topology; the RCON admin keeps every value.
// survival has all three (internal/e2e/stack).

const views = ['consoles', 'server', 'topology'] as const;
type Views = Record<(typeof views)[number], Page>;

async function open(first: Page, state: StackState, user: string): Promise<Views> {
  await login(first, user, secret(state, user));
  await expect(first.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const context = first.context();
  const pages = {
    consoles: first,
    server: await context.newPage(),
    topology: await context.newPage(),
  };
  await pages.consoles.goto('consoles');
  await pages.server.goto(`servers/${state.servers.survival}/overview`);
  await pages.topology.goto('consoles/topology');
  return pages;
}

const card = (p: Views) => p.consoles.getByRole('article', { name: 'survival', exact: true });
const node = (p: Views) =>
  p.topology.locator('li[data-status]').filter({
    has: p.topology.getByRole('link', { name: 'survival', exact: true }),
  });
const load = (p: Views) => p.server.getByRole('region', { name: 'Load', exact: true });

// sees checks where the value stands, or that it stands nowhere: no dash
// and no empty line either.
async function sees(p: Views, value: 'CPU' | 'RAM' | 'Ports', shown: boolean) {
  const count = shown ? 1 : 0;
  if (value === 'Ports') {
    await expect(card(p).getByRole('list', { name: 'Ports' })).toHaveCount(count);
    await expect(p.server.getByRole('region', { name: 'Ports' })).toHaveCount(count);
    return;
  }
  for (const place of [card(p), node(p), load(p)]) {
    await expect(place.getByText(value, { exact: true })).toHaveCount(count);
  }
}

test('each switch hides its value from server admins in an open session (UI-032)', async ({
  page,
  browser,
  state,
}) => {
  const admin = await open(page, state, 'admin');
  const ctx = await browser.newContext({ baseURL: state.base_url });
  const sadmin = await open(await ctx.newPage(), state, 'sadmin');
  const values = ['CPU', 'RAM', 'Ports'] as const;
  for (const p of [admin, sadmin]) for (const v of values) await sees(p, v, true);

  // A reload would lose this mark.
  const pages = views.map((v) => sadmin[v]);
  for (const p of pages) await p.evaluate(() => document.body.setAttribute('data-kept', ''));

  const settings = await page.context().newPage();
  // A step that hangs names itself, before the time of the test is over.
  settings.setDefaultTimeout(10_000);
  await settings.goto('admin/settings');
  await settings
    .getByRole('navigation', { name: 'Settings groups' })
    .getByRole('button', { name: 'Servers and commands' })
    .click();
  const section = settings.getByRole('region', { name: 'Values for server admins' });
  const toggle = async (value: string, on: boolean) => {
    const box = section.getByRole('checkbox', { name: new RegExp(`^Show ${value}`, 'i') });
    await box.setChecked(on);
    const answer = settings.waitForResponse((r) => r.request().method() === 'PATCH');
    await settings.getByRole('button', { name: 'Save changes' }).click();
    expect((await answer).status()).toBe(200);
  };
  try {
    for (const value of values) {
      await toggle(value, false);
      await sees(sadmin, value, false);
      // The other two stay, and the RCON admin keeps all three.
      for (const v of values) if (v !== value) await sees(sadmin, v, true);
      for (const v of values) await sees(admin, v, true);
      await toggle(value, true);
      await sees(sadmin, value, true);
    }
    for (const p of pages) await expect(p.locator('body[data-kept]')).toHaveCount(1);
  } finally {
    const headers = { ...rcd, Origin: new URL(state.base_url).origin };
    const before = await page.request.get('api/v1/settings', { headers: rcd });
    const reset = await page.request.patch('api/v1/settings', {
      data: { 'display.cpu': true, 'display.mem': true, 'display.ports': true },
      headers: { ...headers, 'If-Match': before.headers()['etag'] },
    });
    expect(reset.status()).toBe(200);
    await ctx.close();
  }
});
