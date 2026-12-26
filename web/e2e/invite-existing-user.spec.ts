// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test } from './fixtures';

// "Invite or assign" › "Existing user" (ROLE-014 Rev 3, ROLE-016 Rev 3,
// FB-20): a server admin finds a moderator of a foreign area with the
// keyboard and invites him into his own zone (F-RC4-1); once he accepts,
// the zone shows greyed out; the 409 of a server admin of the area reads
// as such.

const password = 'E2e-Member-Password-20!';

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
      return { status: r.status, body: (text ? JSON.parse(text) : null) as T };
    },
    [method, path, body, ifMatch] as const,
  );
}

const uniq = (p: string) => `${p}${Date.now() % 1000000}${Math.floor(Math.random() * 1000)}`;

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

const created: string[] = [];
test.afterEach(async ({ page }) => {
  for (const id of created.splice(0)) {
    expect((await api(page, 'DELETE', `/servers/${id}`)).status).toBe(204);
  }
});

// area makes a server with admin as its server admin, a zone of it and a
// moderator list there.
async function area(page: Page, admin: string) {
  const profiles = await api<{ items: { id: string; protocol: string }[] }>(
    page,
    'GET',
    '/profiles',
  );
  const pid = profiles.body.items.find((p) => p.protocol === 'source-rcon')?.id ?? '';
  const s = await api<{ id: string }>(page, 'POST', '/servers', {
    name: uniq('srv'),
    profile_ids: [pid],
    host: '127.0.0.1',
    port: 27015,
    password: 'e2e-rcon-20',
  });
  expect(s.status).toBe(201);
  created.push(s.body.id);
  const change = [{ server_id: s.body.id, admin_ids: [admin] }];
  const p = await api<{ base_version: number; decisions: { zone_id: string; default: string }[] }>(
    page,
    'POST',
    '/server-admins/preview',
    { servers: change },
  );
  expect(p.status).toBe(200);
  const decisions = p.body.decisions.map((d) => ({ zone_id: d.zone_id, choice: d.default }));
  const applied = await api(
    page,
    'POST',
    '/server-admins/apply',
    { servers: change, decisions },
    `"${p.body.base_version}"`,
  );
  expect(applied.status).toBe(200);
  const zones = await api<{ items: { id: string; area_key: string; server_ids: string[] }[] }>(
    page,
    'GET',
    '/zones',
  );
  const key = zones.body.items.find((z) => z.server_ids.includes(s.body.id))?.area_key;
  const name = uniq('Zone');
  const z = await api<{ id: string }>(page, 'POST', '/zones', { area_key: key, name });
  expect(z.status).toBe(201);
  expect(
    (await api(page, 'POST', `/zones/${z.body.id}/servers`, { server_ids: [s.body.id] })).status,
  ).toBe(200);
  const list = await api<{ id: string; name: string }>(page, 'POST', '/command-lists', {
    name: uniq('list'),
    area_key: key,
    entries: [{ path: 'say', passable: true }],
  });
  expect(list.status).toBe(201);
  return { zone: { id: z.body.id, name }, list: { id: list.body.id, name: list.body.name } };
}

async function openExistingUser(page: Page) {
  await page.goto('admin/users');
  await page.getByRole('button', { name: 'Invite or assign' }).first().click();
  const dialog = page.getByRole('dialog', { name: 'Invite or assign' });
  await dialog.getByRole('tab', { name: 'Existing user' }).click();
  return dialog;
}

// pick types the name, moves to the hit with the arrow key and chooses it
// with Enter.
async function pick(page: Page, name: string) {
  const box = page.getByRole('combobox', { name: 'User' });
  await box.fill(name);
  await expect(page.getByRole('option', { name })).toBeVisible();
  await box.press('ArrowDown');
  await expect(page.getByRole('option', { name })).toHaveAttribute('aria-selected', 'true');
  await box.press('Enter');
  await expect(box).toHaveValue(name);
  await expect(box).toHaveAttribute('aria-expanded', 'false');
}

test('a server admin assigns a moderator of a foreign area with the keyboard (FB-20)', async ({
  page,
  browser,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const sa = await member(page, 'sa');
  const other = await member(page, 'osa');
  const mod = await member(page, 'mod');
  const own = await area(page, sa.id);
  const foreign = await area(page, other.id);
  expect(
    (
      await api(page, 'POST', '/assignments', {
        user_id: mod.id,
        zone_id: foreign.zone.id,
        role: 'moderator',
        command_list_id: foreign.list.id,
      })
    ).status,
  ).toBe(201);

  const sp = await (await browser.newContext({ baseURL: state.base_url })).newPage();
  await login(sp, sa.name, password);
  await expect(sp.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  let dialog = await openExistingUser(sp);
  await pick(sp, mod.name);
  await dialog.getByRole('checkbox', { name: own.zone.name }).check();
  await dialog.getByRole('combobox', { name: 'Command list' }).selectOption(own.list.id);
  await dialog.getByRole('button', { name: 'Invite' }).click();
  await expect(dialog.getByRole('status')).toHaveText(`Invitation sent to ${mod.name}`);
  await sp.keyboard.press('Escape');

  // He could not see the moderator before: the moderator got an
  // invitation (F-RC4-1) and accepts it.
  const mp = await (await browser.newContext({ baseURL: state.base_url })).newPage();
  await login(mp, mod.name, password);
  await expect(mp.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const mine = await api<{ invites: { id: string; zone_ids: string[] }[] }>(
    mp,
    'GET',
    '/me/assignments',
  );
  const inv = mine.body.invites.find((i) => i.zone_ids.includes(own.zone.id));
  expect(inv).toBeDefined();
  expect((await api(mp, 'POST', `/me/invites/${inv?.id}/accept`)).status).toBe(200);

  // Chosen again, the zone where he is now is greyed out.
  dialog = await openExistingUser(sp);
  await pick(sp, mod.name);
  const zone = dialog.getByRole('checkbox', { name: new RegExp(own.zone.name) });
  await expect(zone).toBeDisabled();
  await expect(dialog.getByText('already assigned')).toBeVisible();
});

test('the RCON admin reads why a server admin of the area cannot be assigned (FB-20)', async ({
  page,
  state,
}) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const sa = await member(page, 'sa');
  const own = await area(page, sa.id);
  const dialog = await openExistingUser(page);
  await pick(page, sa.name);
  await dialog.getByRole('checkbox', { name: own.zone.name }).check();
  await dialog.getByRole('combobox', { name: 'Command list' }).selectOption(own.list.id);
  await dialog.getByRole('button', { name: 'Assign' }).click();
  await expect(dialog.getByRole('alert')).toHaveText(/server admin of this area/);
});
