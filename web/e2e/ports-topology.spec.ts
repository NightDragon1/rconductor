// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test, rcd } from './fixtures';

// survival runs on host-1 with the game port 25565 and the map port 8100
// published and the volume mc-survival-data (internal/e2e/stack).

test('ports and volumes per role (UI-005)', async ({ page, state }) => {
  const want: [string, string[]][] = [
    ['admin', ['game25565/tcp', 'RCON', 'port8100/tcp']],
    ['sadmin', ['game25565/tcp']],
  ];
  for (const [user, chips] of want) {
    await page.context().clearCookies();
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    await page.goto(`servers/${state.servers.survival}/overview`);
    const ports = page.getByRole('region', { name: 'Ports' }).getByRole('listitem');
    await expect(ports).toHaveCount(chips.length);
    for (const [i, chip] of chips.entries()) await expect(ports.nth(i)).toContainText(chip);
    const volumes = page.getByRole('region', { name: 'Volumes' });
    await expect(volumes).toContainText('mc-survival-data');
    await expect(volumes).toContainText(/7\.0 GB, measured/);
    // CPU of its four cores, as in the head (UI-030).
    await expect(page.getByRole('region', { name: 'Load', exact: true })).toContainText('CPU38 %');
  }
  // The card carries the game ports only.
  await page.goto('consoles');
  const card = page.getByRole('article', { name: 'survival', exact: true });
  await expect(card.getByRole('list', { name: 'Ports' }).getByRole('listitem')).toHaveCount(1);

  for (const user of ['mod', 'sup']) {
    await page.context().clearCookies();
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    await page.goto(`servers/${state.servers.survival}/overview`);
    await expect(page.getByRole('region', { name: 'Players online' })).toBeVisible();
    await expect(page.getByRole('region', { name: 'Ports' })).toHaveCount(0);
    await expect(page.getByRole('region', { name: 'Volumes' })).toHaveCount(0);
  }
});

// hostOf is the branch of the topology with the host of a server and its
// servers.
const hostOf = (page: Page, server: string) =>
  page
    .getByRole('list', { name: 'Hosts' })
    .locator(':scope > li')
    .filter({ has: page.getByRole('link', { name: server, exact: true }) });

test('topology per role, live without reload (UI-010)', async ({ page, state, browser }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('topology');
  // Panel → hosts → servers from top to bottom (UI-010, FB-15).
  await expect(page.getByRole('main')).toContainText('Panel');
  await expect(page.getByRole('main')).toContainText(/ · :8080 web · :8443 agents/);
  const hosts = page.getByRole('list', { name: 'Hosts' });
  // The node of host-1 names display name, agent version and state, not
  // the agent's name (UI-010).
  const host1 = hostOf(page, 'survival').locator('a[href*="admin/agents"]');
  await expect(host1).toContainText(/Agent \S+ · connected/);
  await expect(host1).not.toContainText('host-1');
  await expect(host1).not.toContainText('older than panel');
  // The load of the host in its third line (AGT-018).
  await expect(host1).toContainText(/CPU\s*22 %/);
  await expect(host1).toContainText(/RAM\s*19\.0 \/ 32\.0 GB/);
  await expect(hosts.getByRole('link', { name: 'survival', exact: true })).toBeVisible();
  const rest = hosts.getByRole('listitem').filter({ hasText: 'Without agent' });
  const outpost = rest.getByRole('listitem').filter({ hasText: /^outpost/ });
  await expect(outpost).toContainText('online');

  // Another admin moves outpost to a closed port: the page follows.
  const other = await browser.newContext({ baseURL: state.base_url });
  const req = other.request;
  const headers = { Origin: new URL(state.base_url).origin };
  expect(
    (
      await req.post('api/v1/auth/login', {
        data: { pseudonym: 'admin', password: secret(state, 'admin') },
        headers: { ...rcd, ...headers },
      })
    ).status(),
  ).toBe(200);
  const before = await (
    await req.get(`api/v1/servers/${state.servers.outpost}`, { headers: rcd })
  ).json();
  const patch = async (port: number, version: string) => {
    const r = await req.patch(`api/v1/servers/${state.servers.outpost}`, {
      data: { port },
      headers: { ...rcd, ...headers, 'If-Match': version },
    });
    expect(r.status()).toBe(200);
    return (await r.json()).version as string;
  };
  const changed = await patch(1, before.version);
  try {
    await expect(outpost).toContainText('offline', { timeout: 15_000 });
  } finally {
    await patch(before.port, changed);
    await other.close();
  }
  await expect(outpost).toContainText('online', { timeout: 15_000 });

  // The server admin sees the agent without its name (F10).
  await page.context().clearCookies();
  await login(page, 'sadmin', secret(state, 'sadmin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('topology');
  await expect(page.getByRole('link', { name: 'survival' })).toBeVisible();
  await expect(hostOf(page, 'survival')).toContainText('Agent · connected');
  await expect(hostOf(page, 'survival')).toContainText(/CPU\s*22 %/);
  await expect(hostOf(page, 'survival')).toContainText(/RAM\s*19\.0 \/ 32\.0 GB/);
  await expect(page.getByRole('main')).not.toContainText('host-1');
  // No link to the agents for him.
  await expect(page.locator('a[href*="admin/agents"]')).toHaveCount(0);
});

// UI-010: a host opens its agent, a server its page.
test('the topology opens agent and server (UI-010)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('topology');
  const hosts = page.getByRole('list', { name: 'Hosts' });
  await hostOf(page, 'survival').locator('a[href*="admin/agents"]').click();
  await expect(page.getByRole('heading', { name: 'Agents', level: 1 })).toBeVisible();
  await expect(page).toHaveURL(/admin\/agents#/);
  await page.goBack();
  await hosts.getByRole('link', { name: 'survival' }).click();
  await expect(page).toHaveURL(new RegExp(`consoles/${state.servers.survival}`));
});

// FB-15: the servers stand straight below their host, the hosts in a row
// below the panel, at every width; a narrow view scrolls the row.
test('the topology puts the servers below their host (UI-010, FB-15)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('topology');
  const host = hostOf(page, 'survival').locator('a[href*="admin/agents"]');
  const card = hostOf(page, 'survival').getByRole('link', { name: 'survival', exact: true });
  const panel = page.locator('[data-node="panel"]');
  for (const width of [1280, 1000]) {
    await page.setViewportSize({ width, height: 900 });
    await expect(host).toBeVisible();
    const p = await panel.boundingBox();
    const h = await host.boundingBox();
    const c = await card.boundingBox();
    if (!p || !h || !c) throw new Error('topology node not laid out');
    expect(h.y).toBeGreaterThan(p.y + p.height);
    expect(c.y).toBeGreaterThan(h.y + h.height);
    expect(c.x).toBeGreaterThanOrEqual(h.x);
    expect(c.x).toBeLessThan(h.x + h.width);
  }
});

// O5: the cards on the server list carry the game ports for the roles that
// may see them (D-056): the RCON admin on every server, the server admin on
// those in his scope, the moderator and the supporter none. These pass on
// the code before them as well: in this stack the cards showed the game
// ports already.
for (const [user, servers] of [
  ['admin', ['survival', 'outpost', 'lobby']],
  ['sadmin', ['survival']],
] as const) {
  test(`O5: the server cards show the game ports to ${user} (UI-004, UI-005)`, async ({
    page,
    state,
  }) => {
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    await page.getByRole('navigation').getByRole('link', { name: 'Consoles', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Consoles', level: 1 })).toBeVisible();
    for (const name of servers) {
      const chips = page
        .getByRole('article', { name, exact: true })
        .getByRole('list', { name: 'Ports' })
        .getByRole('listitem');
      // Game ports only: no RCON port and no other port on a card.
      await expect(chips).toHaveCount(1);
      await expect(chips.first()).toContainText('game25565/tcp');
    }
    // survival publishes its game port: no "not published" mark.
    await expect(
      page.getByRole('article', { name: 'survival', exact: true }).getByRole('listitem'),
    ).not.toContainText('not published');
  });
}

for (const user of ['mod', 'sup']) {
  test(`O5: the server cards show no ports to ${user} (UI-004, UI-005)`, async ({
    page,
    state,
  }) => {
    await login(page, user, secret(state, user));
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
    await page.getByRole('navigation').getByRole('link', { name: 'Consoles', exact: true }).click();
    await expect(page.getByRole('heading', { name: 'Consoles', level: 1 })).toBeVisible();
    const card = page.getByRole('article', { name: 'survival', exact: true });
    await expect(card).toBeVisible();
    await expect(card.getByRole('list', { name: 'Ports' })).toHaveCount(0);
    await expect(card).not.toContainText('25565');
  });
}
