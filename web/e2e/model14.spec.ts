// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test } from './fixtures';

// The rights model 1.4 in the interface (UI-026, UI-027, UI-028,
// acceptance.md section 12).

const password = 'E2e-Member-Password-14!';

// api sends a request of the panel's own client from the page.
async function api<T>(page: Page, method: string, path: string, body?: unknown, ifMatch?: string) {
  return page.evaluate(
    async ([method, path, body, ifMatch]) => {
      const headers: Record<string, string> = { 'X-RCD-Request': '1' };
      if (body !== undefined) headers['Content-Type'] = 'application/json';
      if (ifMatch) headers['If-Match'] = ifMatch;
      const r = await fetch(`api/v1${path}`, {
        method,
        headers,
        body: body === undefined ? undefined : JSON.stringify(body),
      });
      const text = await r.text();
      return {
        status: r.status,
        etag: r.headers.get('ETag') ?? '',
        body: (text ? JSON.parse(text) : null) as T,
      };
    },
    [method, path, body, ifMatch] as const,
  );
}

const uniq = (p: string) => `${p}-${Date.now() % 1000000}-${Math.floor(Math.random() * 1000)}`;

// member creates an account without a role through the RCON admin's page.
async function member(page: Page, prefix: string) {
  const name = uniq(prefix);
  const inv = await api<{ token: string }>(page, 'POST', '/invites', { role: 'member' });
  expect(inv.status).toBe(201);
  const u = await api<{ id: string }>(page, 'POST', '/invites/redeem', {
    token: inv.body.token,
    pseudonym: name,
    password,
  });
  expect(u.status).toBe(201);
  return { name, id: u.body.id };
}

// The servers of a test go again afterwards, so that the counts of the
// other specs stay as the stack seeded them.
const created: string[] = [];
test.afterEach(async ({ page }) => {
  for (const id of created.splice(0)) {
    expect((await api(page, 'DELETE', `/servers/${id}`)).status).toBe(204);
  }
});

async function servers(page: Page, n: number) {
  const profiles = await api<{ items: { id: string; protocol: string }[] }>(
    page,
    'GET',
    '/profiles',
  );
  const pid = profiles.body.items.find((p) => p.protocol === 'source-rcon')?.id ?? '';
  const ids: string[] = [];
  for (let i = 0; i < n; i++) {
    const s = await api<{ id: string }>(page, 'POST', '/servers', {
      name: uniq('srv'),
      profile_ids: [pid],
      host: '127.0.0.1',
      port: 27015,
      password: 'e2e-rcon-14',
    });
    expect(s.status).toBe(201);
    ids.push(s.body.id);
    created.push(s.body.id);
  }
  return ids;
}

async function setAdmins(page: Page, serverIDs: string[], adminIDs: string[]) {
  const change = serverIDs.map((id) => ({ server_id: id, admin_ids: adminIDs }));
  const p = await api<{ base_version: number; decisions: { zone_id: string; default: string }[] }>(
    page,
    'POST',
    '/server-admins/preview',
    { servers: change },
  );
  expect(p.status).toBe(200);
  const decisions = p.body.decisions.map((d) => ({ zone_id: d.zone_id, choice: d.default }));
  const r = await api(
    page,
    'POST',
    '/server-admins/apply',
    { servers: change, decisions },
    `"${p.body.base_version}"`,
  );
  expect(r.status).toBe(200);
}

async function zoneWith(page: Page, name: string, serverIDs: string[]) {
  const all = await api<{ items: { id: string; area_key: string; server_ids: string[] }[] }>(
    page,
    'GET',
    '/zones',
  );
  const area = all.body.items.find((z) => z.server_ids.includes(serverIDs[0]))?.area_key;
  const z = await api<{ id: string }>(page, 'POST', '/zones', { area_key: area, name });
  expect(z.status).toBe(201);
  expect(
    (await api(page, 'POST', `/zones/${z.body.id}/servers`, { server_ids: serverIDs })).status,
  ).toBe(200);
  return { id: z.body.id, area };
}

test('a partial change of a zone asks M-3 and saves only after the preview (UI-026)', async ({
  page,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const a = await member(page, 'anna');
  const b = await member(page, 'ben');
  const ids = await servers(page, 2);
  await setAdmins(page, ids, [a.id]);
  const zoneName = uniq('PvP');
  await zoneWith(page, zoneName, ids);
  const before = await api<unknown>(page, 'GET', '/server-admins');

  await page.goto('admin/zones');
  await expect(page.getByRole('heading', { name: 'Zones', level: 1 })).toBeVisible();
  const card = page
    .getByRole('article', { name: new RegExp(ids[0]) })
    .or(page.locator(`[data-server-id="${ids[0]}"]`));
  await card.getByRole('button', { name: /Actions for/ }).click();
  await page.getByRole('menuitem', { name: 'Also assign to …' }).click();
  await page.getByRole('menuitem', { name: b.name }).click();
  await page.getByRole('button', { name: 'Save changes' }).click();

  const dialog = page.getByRole('dialog', { name: 'Preview changes' });
  await expect(dialog).toBeVisible();
  await expect(dialog.getByRole('region', { name: `Zone ${zoneName}` })).toBeVisible();
  await expect(dialog.getByRole('radio', { name: /Copy as new zone/ })).toBeChecked();
  await expect(dialog.getByRole('radio', { name: /Put into Unassigned/ })).toBeVisible();
  await expect(dialog.getByRole('radio', { name: /Assign to all servers/ })).toBeVisible();

  // Abuse: without confirming the preview nothing is stored.
  await dialog.getByRole('button', { name: 'Back' }).click();
  await expect(dialog).toBeHidden();
  expect((await api<unknown>(page, 'GET', '/server-admins')).body).toEqual(before.body);

  await page.getByRole('button', { name: 'Save changes' }).click();
  await page
    .getByRole('dialog', { name: 'Preview changes' })
    .getByRole('button', { name: 'Save changes' })
    .click();
  await expect(page.getByRole('dialog', { name: 'Preview changes' })).toBeHidden();
  const after = await api<{ servers: { server_id: string; admin_ids: string[] }[] }>(
    page,
    'GET',
    '/server-admins',
  );
  expect(after.body.servers.find((s) => s.server_id === ids[0])?.admin_ids.sort()).toEqual(
    [a.id, b.id].sort(),
  );
});

test('leave with confirmation removes the own assignment and tells the managers (UI-027)', async ({
  page,
  browser,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await api(
    page,
    'PATCH',
    '/settings',
    { 'supporters.enabled': true },
    (await api(page, 'GET', '/settings')).etag,
  );
  const sa = await member(page, 'sa');
  const mod = await member(page, 'mod');
  const other = await member(page, 'other');
  const ids = await servers(page, 1);
  await setAdmins(page, ids, [sa.id]);
  const zone = await zoneWith(page, uniq('Survival'), ids);
  const list = await api<{ id: string }>(page, 'POST', '/command-lists', {
    name: uniq('l'),
    area_key: zone.area,
    entries: [{ path: 'list', passable: true }],
  });
  const own = await api<{ id: string }>(page, 'POST', '/assignments', {
    user_id: mod.id,
    zone_id: zone.id,
    role: 'moderator',
    command_list_id: list.body.id,
  });
  const foreign = await api<{ id: string }>(page, 'POST', '/assignments', {
    user_id: other.id,
    zone_id: zone.id,
    role: 'moderator',
    command_list_id: list.body.id,
  });
  expect(own.status).toBe(201);
  expect(foreign.status).toBe(201);

  const ctx = await browser.newContext({ baseURL: state.base_url });
  const mp = await ctx.newPage();
  await login(mp, mod.name, password);
  await mp.goto('profile/assignments');
  // Abuse: leave with a foreign assignment ID.
  expect((await api(mp, 'POST', `/me/assignments/${foreign.body.id}/leave`)).status).toBe(404);
  await mp
    .getByRole('button', { name: /^Leave/ })
    .first()
    .click();
  await mp.getByRole('dialog').getByRole('button', { name: 'Leave' }).click();
  await expect(mp.getByText('You have no assignments')).toBeVisible();
  await ctx.close();

  const sp = await (await browser.newContext({ baseURL: state.base_url })).newPage();
  await login(sp, sa.name, password);
  await expect(sp.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const msgs = await api<{ items: unknown[] }>(sp, 'GET', '/messages');
  expect(msgs.status).toBe(200);
  expect(msgs.body.items.length).toBeGreaterThan(0);
});

test('every invite entry opens the same dialog; old group routes are gone (UI-028)', async ({
  page,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();

  await page.goto('admin/users');
  await page.getByRole('button', { name: 'Invite or assign' }).click();
  await expect(page.getByRole('dialog', { name: 'Invite or assign' })).toBeVisible();
  await page.keyboard.press('Escape');

  await page.goto('admin/zones');
  await page.getByRole('button', { name: 'Invite' }).first().click();
  await expect(page.getByRole('dialog', { name: 'Invite or assign' })).toBeVisible();
  await page.keyboard.press('Escape');

  for (const old of ['admin/groups', 'user-groups']) {
    await page.goto(old);
    await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
  }
});

test('cards stand by zone: same names apart, no empty Unassigned (UI-021)', async ({
  page,
  browser,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const a = await member(page, 'anna');
  const b = await member(page, 'ben');
  const ids = await servers(page, 2);
  // Two areas: Anna alone, and Anna with Ben. Both have a zone of one name.
  await setAdmins(page, [ids[0]], [a.id]);
  await setAdmins(page, [ids[1]], [a.id, b.id]);
  const zoneName = uniq('PvP');
  await zoneWith(page, zoneName, [ids[0]]);
  await zoneWith(page, zoneName, [ids[1]]);

  const ctx = await browser.newContext({ baseURL: state.base_url });
  const ap = await ctx.newPage();
  await login(ap, a.name, password);
  await expect(ap.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();

  for (const p of [page, ap]) {
    await p.goto('consoles');
    const zones = p.getByRole('region', { name: zoneName, exact: true });
    await expect(zones).toHaveCount(2);
    // The names of the server admins tell the two apart.
    await expect(zones.filter({ hasText: a.name })).toHaveCount(2);
    await expect(zones.filter({ hasText: b.name })).toHaveCount(1);
    for (const zone of await zones.all()) {
      await expect(zone.getByRole('article')).toHaveCount(1);
      await expect(zone).toContainText('1 server ·');
    }
  }
  // The RCON admin has servers without a zone, they stand as Unassigned; Anna
  // has none without a zone, so she has no such frame.
  const unassigned = { name: 'Unassigned', exact: true };
  await expect(page.getByRole('region', unassigned)).toHaveCount(1);
  await expect(ap.getByRole('article')).toHaveCount(2);
  await expect(ap.getByRole('region', unassigned)).toHaveCount(0);
  await ctx.close();
});
