// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { APIRequestContext, Page } from '@playwright/test';
import { expect, login, rcd, secret, test, type StackState } from './fixtures';

// The console of moderator and supporter (CMD-002 rev 2, CMD-003 rev 2,
// D-263): free input that the backend checks against the own list, the
// list as cards and in the palette, and only the answers to the own
// commands.
//
// The spec keeps to a world of its own: a server on the game of survival
// in a zone of its own, with the lists of the stack and fresh users per
// test. The shared users keep their rate limits, and survival keeps its
// history for the other specs.

type Playwright = { request: { newContext: (o: object) => Promise<APIRequestContext> } };

const consoleOf = (page: Page) => page.getByRole('region', { name: 'Console', exact: true });
const latest = (page: Page) => consoleOf(page).getByRole('listitem').last();
const tabs = (page: Page) => page.getByRole('tablist', { name: 'Server tabs' }).getByRole('tab');

interface World {
  server: string;
  zone: string;
  modList: string;
  supList: string;
}
const worlds = new Map<string, { state: StackState; world: Promise<World> }>();

// The server goes again, so that the counts of the later specs hold; the
// users stay, as a deleted user would.
test.afterAll(async ({ playwright }) => {
  for (const { state, world: w } of worlds.values()) {
    const { server } = await w;
    const admin = await client(playwright, state, 'admin');
    try {
      expect((await admin.delete(`api/v1/servers/${server}`)).status()).toBe(204);
    } finally {
      await admin.dispose();
    }
  }
  worlds.clear();
});

async function client(pw: Playwright, state: StackState, user?: string) {
  const c = await pw.request.newContext({
    baseURL: state.base_url,
    extraHTTPHeaders: { ...rcd, Origin: new URL(state.base_url).origin },
  });
  if (user) {
    const r = await c.post('api/v1/auth/login', {
      data: { pseudonym: user, password: secret(state, user === 'admin' ? 'admin' : 'mod') },
    });
    expect(r.status(), `login ${user}`).toBe(200);
  }
  return c;
}

async function json<T>(
  r: Promise<{ status: () => number; url: () => string; text: () => Promise<string> }>,
  want: number,
) {
  const res = await r;
  const body = await res.text();
  expect(res.status(), `${res.url()}: ${body}`).toBe(want);
  return JSON.parse(body) as T;
}

// member invites a user with the password of the stack's users.
async function member(
  admin: APIRequestContext,
  anon: APIRequestContext,
  state: StackState,
  name: string,
) {
  const inv = await json<{ token: string }>(
    admin.post('api/v1/invites', { data: { role: 'member' } }),
    201,
  );
  return (
    await json<{ id: string }>(
      anon.post('api/v1/invites/redeem', {
        data: { token: inv.token, pseudonym: name, password: secret(state, 'mod') },
      }),
      201,
    )
  ).id;
}

// world builds the server, zone and lists once per stack.
function world(pw: Playwright, state: StackState): Promise<World> {
  let w = worlds.get(state.base_url)?.world;
  if (!w) {
    w = (async () => {
      const admin = await client(pw, state, 'admin');
      const anon = await client(pw, state);
      try {
        const survival = await json<{ host: string; port: number; profile_ids: string[] }>(
          admin.get(`api/v1/servers/${state.servers.survival}`),
          200,
        );
        const stamp = Date.now();
        const server = await json<{ id: string }>(
          admin.post('api/v1/servers', {
            data: {
              name: `cm-${stamp}`,
              profile_ids: survival.profile_ids,
              host: survival.host,
              port: survival.port,
              // The RCON password of the e2e stack (internal/e2e/stack).
              password: 'e2e-rcon',
            },
          }),
          201,
        );
        // A list needs an area with a server admin: the server gets one of
        // its own, who never logs in (as hostile in the stack).
        const owner = await member(admin, anon, state, `cm-admin-${stamp}`);
        const servers = [{ server_id: server.id, admin_ids: [owner] }];
        const preview = await json<{
          base_version: string;
          decisions: { zone_id: string; default: string }[];
        }>(admin.post('api/v1/server-admins/preview', { data: { servers } }), 200);
        const applied = await admin.post('api/v1/server-admins/apply', {
          headers: { 'If-Match': `"${preview.base_version}"` },
          data: {
            servers,
            decisions: preview.decisions.map((d) => ({ zone_id: d.zone_id, choice: d.default })),
          },
        });
        expect(applied.status(), await applied.text()).toBeLessThan(300);
        const zones = await json<{ items: { area_key: string; server_ids: string[] }[] }>(
          admin.get('api/v1/zones'),
          200,
        );
        const area = zones.items.find((z) => z.server_ids.includes(server.id))?.area_key;
        const zone = await json<{ id: string }>(
          admin.post('api/v1/zones', { data: { area_key: area, name: `cm-${stamp}` } }),
          201,
        );
        expect(
          (
            await admin.post(`api/v1/zones/${zone.id}/servers`, {
              data: { server_ids: [server.id] },
            })
          ).status(),
        ).toBe(200);
        const list = async (name: string, entries: { path: string; passable: boolean }[]) =>
          (
            await json<{ id: string }>(
              admin.post('api/v1/command-lists', {
                data: { name: `${name}-${stamp}`, area_key: area, entries },
              }),
              201,
            )
          ).id;
        const passable = ['list', 'whitelist add', 'say', 'time set'].map((path) => ({
          path,
          passable: true,
        }));
        return {
          server: server.id,
          zone: zone.id,
          modList: await list('member-console-mod', [
            ...passable,
            { path: 'kick', passable: false },
            { path: 'setidletimeout', passable: false },
          ]),
          supList: await list('member-console-sup', passable),
        };
      } finally {
        await admin.dispose();
        await anon.dispose();
      }
    })();
    worlds.set(state.base_url, { state, world: w });
  }
  return w;
}

// people invites a fresh moderator and a supporter he assigns, with the
// password of the stack's users.
async function people(pw: Playwright, state: StackState, w: World) {
  const stamp = `${Date.now()}${Math.floor(Math.random() * 1000)}`;
  const admin = await client(pw, state, 'admin');
  const anon = await client(pw, state);
  const names = { mod: `cm-mod-${stamp}`, sup: `cm-sup-${stamp}` };
  const ids: Record<string, string> = {};
  try {
    for (const [key, name] of Object.entries(names)) {
      ids[key] = await member(admin, anon, state, name);
    }
    const assign = (
      c: APIRequestContext,
      user: string,
      role: string,
      list: string,
      manage: boolean,
    ) =>
      c.post('api/v1/assignments', {
        data: {
          user_id: user,
          zone_id: w.zone,
          role,
          command_list_id: list,
          may_manage_supporters: manage,
        },
      });
    expect((await assign(admin, ids.mod ?? '', 'moderator', w.modList, true)).status()).toBe(201);
    const mod = await client(pw, state, names.mod);
    try {
      expect((await assign(mod, ids.sup ?? '', 'supporter', w.supList, false)).status()).toBe(201);
    } finally {
      await mod.dispose();
    }
  } finally {
    await admin.dispose();
    await anon.dispose();
  }
  return names;
}

async function open(page: Page, state: StackState, w: World, user: string) {
  await login(page, user, secret(state, 'mod'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto(`consoles/${w.server}`);
  await expect(page).toHaveURL(/\/console$/);
}

async function type(page: Page, command: string) {
  await page.getByRole('textbox', { name: 'Command' }).fill(command);
  await page.getByRole('button', { name: 'Send' }).click();
}

for (const role of ['mod', 'sup'] as const) {
  test(`${role}: the console replaces the commands; the backend checks every command (CMD-002, CMD-003)`, async ({
    page,
    playwright,
    state,
  }) => {
    const w = await world(playwright, state);
    const user = (await people(playwright, state, w))[role];
    await open(page, state, w, user);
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

    // The former tab leads to the console (D-272).
    await page.goto(`consoles/${w.server}/commands`);
    await expect(page).toHaveURL(new RegExp(`consoles/${w.server}/console$`));
    await expect(page.getByRole('heading', { name: 'Page not found' })).toHaveCount(0);
  });
}

test('palette, completion and cards offer the own list with players (CMD-003)', async ({
  page,
  playwright,
  state,
}) => {
  const w = await world(playwright, state);
  const { sup } = await people(playwright, state, w);
  // The supporter: kick and setidletimeout are on the moderator list only.
  await open(page, state, w, sup);
  // The palette offers what the backend returned for the supporter.
  await page.getByRole('button', { name: /^Command palette/ }).click();
  const search = page.getByRole('combobox', { name: 'Search commands, templates and favorites' });
  for (const other of ['kick', 'setidletimeout', 'stop']) {
    await search.fill(other);
    await expect(page.getByRole('dialog')).toContainText('Nothing matches.');
  }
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
  await expect(cards.getByRole('form', { name: 'kick', exact: true })).toHaveCount(0);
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
  playwright,
  state,
}) => {
  const stamp = Date.now();
  const w = await world(playwright, state);
  const { mod, sup: supName } = await people(playwright, state, w);
  await open(page, state, w, mod);
  await type(page, `say mod before ${stamp}`);
  await expect(latest(page)).toContainText(`say mod before ${stamp}`);

  // The supporter sends while the console of the moderator is open.
  const sup = await browser.newContext();
  try {
    const supPage = await sup.newPage();
    await login(supPage, supName, secret(state, 'mod'));
    await expect(supPage.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    const status = await supPage.evaluate(
      ({ id, command }) =>
        fetch(`api/v1/servers/${id}/commands`, {
          method: 'POST',
          headers: { 'X-RCD-Request': '1', 'Content-Type': 'application/json' },
          body: JSON.stringify({ command }),
        }).then((r) => r.status),
      { id: w.server, command: `say sup live ${stamp}` },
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
