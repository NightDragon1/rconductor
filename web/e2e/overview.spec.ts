// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test, rcd } from './fixtures';

// The stack has survival (running, sha256 image), creative (restart
// loop), lobby (stopped) and arena (container running, RCON password
// rejected) on agent host-1, outpost without agent, a disconnected agent
// host-2, an older agent host-legacy without servers and a locked user
// (internal/e2e/stack).
const card = (page: Page, name: string) => page.getByRole('article', { name, exact: true });

const tiles = ['Servers', 'Agents online', 'Waiting for you', 'Unread messages'];

// The overview of every role (UI-002, D-222): tiles by role, what needs
// the user, the latest messages and his servers as links; the cards are
// under Servers.
test('every role lands on its overview (UI-002, FB-11)', async ({ page, state }) => {
  const landing: Record<string, { tiles: string[]; servers: string[]; load: boolean }> = {
    admin: {
      tiles,
      servers: ['survival', 'creative', 'lobby', 'arena', 'outpost', 'hostile'],
      load: true,
    },
    sadmin: {
      tiles: ['Servers', 'Waiting for you', 'Unread messages'],
      servers: ['survival'],
      load: true,
    },
    mod: { tiles: ['Servers', 'Unread messages'], servers: ['survival'], load: false },
    sup: { tiles: ['Servers', 'Unread messages'], servers: ['survival'], load: false },
  };
  for (const [user, want] of Object.entries(landing)) {
    await page.context().clearCookies();
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    await expect(
      page.getByText('What needs you now. The full server list is under Consoles.'),
    ).toBeVisible();
    for (const name of tiles) {
      await expect(page.getByRole('region', { name, exact: true })).toHaveCount(
        want.tiles.includes(name) ? 1 : 0,
      );
    }
    await expect(page.getByRole('region', { name: 'Needs attention' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Latest messages' })).toBeVisible();
    const yours = page.getByRole('region', { name: 'Your servers' });
    await expect(yours.getByRole('link', { name: 'All consoles', exact: true })).toHaveAttribute(
      'href',
      /consoles$/,
    );
    await expect(yours.getByRole('link')).toHaveCount(want.servers.length + 1);
    for (const name of want.servers) {
      await expect(yours.getByRole('link', { name, exact: true })).toHaveAttribute(
        'href',
        new RegExp(`consoles/${state.servers[name]}$`),
      );
    }
    await expect(page.getByRole('article')).toHaveCount(0);

    // The cards with their load are under Servers.
    await page.goto('consoles');
    await expect(page.getByRole('article')).toHaveCount(want.servers.length);
    for (const name of want.servers) await expect(card(page, name)).toBeVisible();
    await expect(card(page, 'survival').getByText('CPU', { exact: true })).toHaveCount(
      want.load ? 1 : 0,
    );
  }
});

test('the overview names every problem with a link (UI-003, FB-11)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  const tile = (name: string) => page.getByRole('region', { name, exact: true });
  await expect(tile('Servers')).toContainText('6');
  await expect(tile('Servers')).toContainText('3 running · 1 stopped · 2 error');
  // host-1 and host-legacy connected, host-2 gone.
  await expect(tile('Agents online')).toContainText('2 / 3');

  // Approvals other tests asked for may wait as well.
  const notices = page
    .getByRole('region', { name: 'Needs attention' })
    .getByRole('listitem')
    .filter({ hasNotText: 'waits for approval' });
  const row = (name: string) => notices.filter({ hasText: name });
  await expect(notices).toHaveCount(4);
  await expect(row('creative')).toContainText('restarts again and again');
  await expect(row('creative')).toContainText(/since \d{1,2} [A-Z][a-z]{2} \d{4}, \d\d:\d\d/);
  await expect(row('creative').getByRole('link')).toHaveAttribute(
    'href',
    new RegExp(`consoles/${state.servers.creative}$`),
  );
  await expect(row('arena')).toContainText('RCON password rejected · container running');
  await expect(row('host-2')).toContainText('agent disconnected');
  await expect(row('host-2').getByRole('link')).toHaveAttribute('href', /admin\/agents#/);
  await expect(row('locked')).toContainText('account locked');
  await expect(row('locked').getByRole('link')).toHaveAttribute(
    'href',
    new RegExp(`admin/users#${state.locked_user_id}$`),
  );
  // The whole row is the link, no "Open …" beside it (FB-24).
  await expect(notices.getByRole('link')).toHaveCount(4);
  await expect(page.getByRole('link', { name: /^Open / })).toHaveCount(0);
  await expect(tile('Unread messages').getByRole('link')).toHaveCount(0);
  // The jump leads to the object.
  await row('arena').getByRole('link').click();
  await expect(page).toHaveURL(new RegExp(`consoles/${state.servers.arena}(/console)?$`));
});

test('a supporter sees no agents and no approvals (FB-11)', async ({ page, state }) => {
  await login(page, 'sup', secret(state, 'sup'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Unread messages' })).toBeVisible();
  await expect(page.getByRole('region', { name: 'Agents online' })).toHaveCount(0);
  await expect(page.getByRole('region', { name: 'Waiting for you' })).toHaveCount(0);
  const attention = page.getByRole('region', { name: 'Needs attention' });
  await expect(attention).toContainText('Nothing needs you right now.');
  await expect(attention.getByRole('link', { name: 'Review' })).toHaveCount(0);
  await page
    .getByRole('region', { name: 'Latest messages' })
    .getByRole('link', { name: 'All messages' })
    .click();
  await expect(page).toHaveURL(/messages$/);
});

test('cards show only fields with a source (UI-004)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('consoles');
  const survival = card(page, 'survival');
  // A bare sha256 image shows the profile instead.
  await expect(survival).toContainText('Profile: Minecraft (Java Edition)');
  await expect(survival).not.toContainText('sha256');
  await expect(survival.getByText('CPU', { exact: true }).locator('..')).toHaveText('CPU38 %');
  await expect(survival).toContainText('5.0 / 8.0 GB');
  // The status says since when, in the one date format (FB-15, FB-14).
  await expect(survival).toContainText(/running · since \d{1,2} [A-Z][a-z]{2} \d{4}, \d\d:\d\d/);
  await expect(survival).toHaveAttribute('data-status', 'running');
  // Players come live over servers.overview.
  await expect(survival).toContainText('Players 2');
  await expect(card(page, 'creative')).toContainText('itzg/minecraft-server:java21');
  await expect(card(page, 'creative')).toHaveAttribute('data-status', 'restartLoop');
  await expect(card(page, 'arena')).toHaveAttribute('data-status', 'rconError');
  // A running container with a healthcheck shows its result (UI-021, UI-011).
  await expect(card(page, 'hostile')).toHaveAttribute('data-status', 'healthy');
  await expect(card(page, 'hostile')).toContainText('healthy');
  const lobby = card(page, 'lobby');
  await expect(lobby).toHaveAttribute('data-status', 'stopped');
  await expect(lobby.getByText('CPU', { exact: true }).locator('..')).toHaveText('CPU–');
  await expect(lobby).toContainText(/stopped · since \d{1,2} [A-Z][a-z]{2} \d{4}, \d\d:\d\d/);
  // The game version comes from the agent's version search (AGT-006);
  // cards without a match show no field.
  await expect(survival).toContainText('Version 26.3');
  await expect(card(page, 'creative')).not.toContainText('Version');
  await expect(card(page, 'outpost')).not.toContainText('Version');
  // The zones frame the cards (UI-021); a server without a zone stands
  // under Unassigned, with or without an agent.
  await expect(page.getByRole('region').filter({ has: survival })).toHaveCount(1);
  await expect(
    page.getByRole('region', { name: 'core', exact: true }).getByRole('article', {
      name: 'survival',
    }),
  ).toBeVisible();
  await expect(
    page.getByRole('region', { name: 'Unassigned', exact: true }).getByRole('article', {
      name: 'outpost',
    }),
  ).toBeVisible();
});

test('moderator cards have no agent data (UI-006)', async ({ page, state }) => {
  for (const user of ['mod', 'sup']) {
    await page.context().clearCookies();
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    await page.goto('consoles');
    const survival = card(page, 'survival');
    await expect(survival).toHaveAttribute('data-status', 'running');
    await expect(survival).toContainText('running');
    await expect(survival).toContainText('Profile: Minecraft (Java Edition)');
    await expect(survival).toContainText('Players 2');
    await expect(survival.getByText('CPU', { exact: true })).toHaveCount(0);
    await expect(survival).toContainText('since');
    await expect(survival).not.toContainText('GB');
    // The game version is a server datum (UI-006, AGT-006).
    await expect(survival).toContainText('Version 26.3');
  }
});

test('the search narrows the cards', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('consoles');
  await page.getByRole('searchbox', { name: 'Search servers by name' }).fill('ARE');
  await expect(page.getByRole('article')).toHaveCount(1);
  await expect(card(page, 'arena')).toBeVisible();
});

test('a scope change reaches an open page, the session stays (D-044, AUTH-006)', async ({
  browser,
  page,
  state,
}) => {
  await login(page, 'sadmin', secret(state, 'sadmin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const card = page.getByRole('link', { name: 'outpost' });
  await expect(card).toHaveCount(0);

  const admin = await browser.newContext({ baseURL: state.base_url });
  const adminPage = await admin.newPage();
  await login(adminPage, 'admin', secret(state, 'admin'));
  await expect(adminPage.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const users = await (await adminPage.request.get('api/v1/users', { headers: rcd })).json();
  const id = users.items.find((u: { pseudonym: string }) => u.pseudonym === 'sadmin').id;
  const headers = { ...rcd, Origin: new URL(state.base_url).origin };
  // The admins of outpost change through preview and apply with the
  // default decisions (ROLE-012, M-4).
  const put = async (admin_ids: string[]) => {
    const servers = [{ server_id: state.servers.outpost, admin_ids }];
    const p = await adminPage.request.post('api/v1/server-admins/preview', {
      data: { servers },
      headers,
    });
    expect(p.status()).toBe(200);
    const preview = (await p.json()) as {
      base_version: string;
      decisions: { zone_id: string; default: string }[];
    };
    const r = await adminPage.request.post('api/v1/server-admins/apply', {
      data: {
        servers,
        decisions: preview.decisions.map((d) => ({ zone_id: d.zone_id, choice: d.default })),
      },
      headers: { ...headers, 'If-Match': `"${preview.base_version}"` },
    });
    expect(r.status()).toBe(200);
  };

  await put([id]);
  await expect(card).toBeVisible();
  await put([]);
  await expect(card).toHaveCount(0);
  await expect(page).not.toHaveURL(/login/);
  await admin.close();
});

// On a desktop the name of a notice stays beside its text, shortened if
// need be; only a phone wraps the row (FB-26).
test('a notice keeps name and text in one row on a desktop (FB-26)', async ({ page, state }) => {
  await page.setViewportSize({ width: 800, height: 900 });
  await login(page, 'admin', secret(state, 'admin'));
  const list = page.getByRole('list', { name: 'Needs attention' });
  await expect(list.getByRole('listitem').first()).toBeVisible();
  const rows = await list.getByRole('link').evaluateAll((links) =>
    links.map((a) => {
      const name = a.querySelector('.font-mono');
      const text = name?.nextElementSibling;
      return name && text
        ? Math.abs(name.getBoundingClientRect().top - text.getBoundingClientRect().top) < 4
        : false;
    }),
  );
  expect(rows.length).toBeGreaterThan(0);
  expect(rows.every(Boolean), JSON.stringify(rows)).toBe(true);
});
