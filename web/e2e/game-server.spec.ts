// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later

import type { APIRequestContext, Page } from '@playwright/test';
import { expect, login, rcd, secret, test, type StackState } from './fixtures';

// From the game to the page and back, without an answer made up in the
// browser: a Rust-like server of the stack that sends messages and whose
// players have an ID and a ping (PROT-004, SRV-010).

const consoleOf = (page: Page) => page.getByRole('region', { name: 'Console', exact: true });
const input = (page: Page) => page.getByRole('textbox', { name: 'Command' });

// withGame adds the server to the panel, opens its console and removes the
// server again, so that the counts of the other specs hold. It returns to
// the test once game, panel and page are connected.
async function withGame(page: Page, state: StackState, run: () => Promise<void>) {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const headers = { ...rcd, Origin: new URL(state.base_url).origin };
  const api = page.request;
  const profiles = (await (await api.get('api/v1/profiles', { headers })).json()) as {
    items: { id: string; slug: string }[];
  };
  const [host, port] = state.rust_addr.split(':');
  const made = await api.post('api/v1/servers', {
    headers,
    data: {
      name: `rust-${Date.now()}`,
      profile_ids: [profiles.items.find((p) => p.slug === 'rust')?.id],
      host,
      port: Number(port),
      // The RCON password of the e2e stack (internal/e2e/stack).
      password: 'e2e-rcon',
    },
  });
  expect(made.status(), await made.text()).toBe(201);
  const { id } = (await made.json()) as { id: string };
  try {
    await expect
      .poll(
        async () =>
          (
            (await (await api.get(`api/v1/servers/${id}`, { headers })).json()) as {
              status: string;
            }
          ).status,
        { timeout: 15_000 },
      )
      .toBe('connected');
    const topic = `server.${id}.feed`;
    const subscribed = new Promise<void>((done) => {
      page.on('websocket', (ws) =>
        ws.on('framereceived', ({ payload }) => {
          const m = JSON.parse(String(payload)) as { type: string; topic?: string };
          if (m.type === 'subscribed' && m.topic === topic) done();
        }),
      );
    });
    await page.goto(`servers/${id}/console`);
    await subscribed;
    await run();
  } finally {
    expect((await api.delete(`api/v1/servers/${id}`, { headers })).status()).toBe(204);
  }
}

const say = async (request: APIRequestContext, state: StackState, texts: string[]) =>
  expect((await request.post(`${state.control_url}/rust/messages`, { data: texts })).status()).toBe(
    204,
  );

test('messages of the game reach the console, what is left out is counted (PROT-004)', async ({
  page,
  request,
  state,
}) => {
  await withGame(page, state, async () => {
    const messages = consoleOf(page).getByRole('region', { name: 'Server messages' });
    await say(request, state, ['Jonas: hello <b>all</b>']);
    await expect(messages).toContainText('Jonas: hello <b>all</b>');
    await expect(messages.locator('b')).toHaveCount(0);

    // Far more at once than the panel lets through: every message is
    // either shown, in order, or counted in a gap.
    const all = 300;
    await say(
      request,
      state,
      Array.from({ length: all }, (_, i) => `flood ${i + 1}.`),
    );
    const read = async () => {
      const text = await consoleOf(page).innerText();
      const shown = [...text.matchAll(/flood (\d+)\./g)].map((m) => Number(m[1]));
      const gaps = [...text.matchAll(/⋯ (\d+) messages? omitted/g)].map((m) => Number(m[1]));
      return { shown, left: gaps.reduce((a, b) => a + b, 0) };
    };
    await expect
      .poll(async () => {
        const { shown, left } = await read();
        return shown.length + left;
      })
      .toBe(all);
    const { shown, left } = await read();
    expect(left).toBeGreaterThan(0);
    expect(shown.slice(0, 3)).toEqual([1, 2, 3]);
    expect(shown).toEqual([...shown].sort((a, b) => a - b));

    // Commands go on, and the next message comes through.
    await input(page).fill('status');
    await input(page).press('Enter');
    await expect(
      consoleOf(page).getByRole('article', { name: 'status', exact: true }),
    ).toContainText('Mira Holt');
    await say(request, state, ['after the flood']);
    await expect(consoleOf(page)).toContainText('after the flood');

    // Nothing is stored: a new page starts without them.
    await page.reload();
    await expect(
      consoleOf(page).getByRole('article', { name: 'status', exact: true }),
    ).toBeVisible();
    await expect(messages).toHaveCount(0);
  });
});

test('a player picked by name goes to the game as ID (SRV-010, CMD-015)', async ({
  page,
  request,
  state,
}) => {
  const kicks = async () =>
    ((await (await request.get(`${state.control_url}/rust/commands`)).json()) as string[]).filter(
      (c) => c.startsWith('kick'),
    );
  const before = (await kicks()).length;
  await withGame(page, state, async () => {
    const rows = page.getByRole('list', { name: 'Suggestions' }).getByRole('listitem');
    await input(page).fill('kick hol');
    await expect(rows).toHaveCount(1);
    await expect(rows).toContainText('Mira Holt');
    await expect(rows).toContainText('76561198000000012');
    await input(page).press('Tab');
    await expect(input(page)).toHaveValue('kick 76561198000000012 ');
    await input(page).press('Enter');
    await expect(consoleOf(page)).toContainText('Kicked: 76561198000000012');

    // The same from the blocks, which show the name.
    await page.getByRole('button', { name: 'Blocks', exact: true }).click();
    await input(page).fill('kick');
    await input(page).press('Space');
    const chain = page.getByRole('group', { name: 'Command', exact: true });
    await chain.getByRole('textbox', { name: 'player' }).fill('jon');
    await chain.getByRole('textbox', { name: 'player' }).press('Tab');
    await expect(chain.getByRole('button', { name: /^player Jonas/ })).toBeVisible();
    await chain.getByRole('textbox', { name: 'reason' }).press('Enter');
    await expect(consoleOf(page)).toContainText('Kicked: 76561198000000007');
    expect((await kicks()).slice(before)).toEqual([
      'kick 76561198000000012',
      'kick 76561198000000007',
    ]);
  });
});
