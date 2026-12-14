// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test, type StackState, rcd } from './fixtures';

const row = (page: Page, name: string) =>
  page.getByRole('row').filter({ has: page.getByRole('button', { name, exact: true }) });

async function openUsers(page: Page, state: StackState, user = 'admin') {
  await login(page, user, secret(state, user));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto('admin/users');
  await expect(page.getByRole('heading', { name: 'Users', level: 1 })).toBeVisible();
}

const afterUndo = { timeout: 9000 };

test('search and filters (UI-007)', async ({ page, state }) => {
  await openUsers(page, state);
  const search = page.getByRole('searchbox', { name: 'Search users' });
  await search.fill('mod');
  await expect(row(page, 'mod')).toBeVisible();
  await expect(row(page, 'mod2')).toBeVisible();
  await expect(row(page, 'sup')).toHaveCount(0);
  await search.fill('');
  await page.getByLabel('Filter by status').selectOption('locked');
  await expect(row(page, 'locked')).toBeVisible();
  await expect(row(page, 'sup')).toHaveCount(0);
  await page.getByLabel('Filter by status').selectOption('invited');
  // The stack's expired invitation shows as such.
  await expect(
    page
      .getByTestId('invite')
      .filter({ hasText: 'Invitation' })
      .filter({ hasText: 'expired' })
      .first(),
  ).toBeVisible();
  await page.getByLabel('Filter by status').selectOption('all');
  await page.getByLabel('Filter by role').selectOption('server_admin');
  await expect(row(page, 'sadmin')).toBeVisible();
  await expect(row(page, 'mod')).toHaveCount(0);
});

test('a mass action reports each user, also a refusal (UI-007)', async ({ page, state }) => {
  await openUsers(page, state);
  // A member who is gone by the time the action runs: his part fails, the
  // other user's goes through.
  const name = `gone-${Date.now() % 100000}`;
  const gone = await page.evaluate(async (pseudonym) => {
    const h = { 'X-RCD-Request': '1', 'Content-Type': 'application/json' };
    const inv = await fetch('api/v1/invites', {
      method: 'POST',
      headers: h,
      body: JSON.stringify({ role: 'member' }),
    }).then((r) => r.json() as Promise<{ token: string }>);
    const u = await fetch('api/v1/invites/redeem', {
      method: 'POST',
      headers: h,
      body: JSON.stringify({ token: inv.token, pseudonym, password: 'a fine member password' }),
    }).then((r) => r.json() as Promise<{ id: string }>);
    return u.id;
  }, name);
  await page.reload();
  await page.getByRole('checkbox', { name: 'Select sadmin', exact: true }).check();
  await page.getByRole('checkbox', { name: `Select ${name}`, exact: true }).check();
  const bar = page.getByRole('toolbar', { name: 'Mass actions' });
  await expect(bar).toContainText('2 selected');
  const deleted = await page.evaluate(
    (id) =>
      fetch(`api/v1/users/${id}`, { method: 'DELETE', headers: { 'X-RCD-Request': '1' } }).then(
        (r) => r.status,
      ),
    gone,
  );
  expect(deleted).toBe(204);
  await bar.getByRole('button', { name: 'Lock', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Lock' }).click();
  const results = page.getByRole('dialog');
  await expect(results).toContainText('1 done, 1 failed.', afterUndo);
  const list = results.getByRole('list', { name: 'Result per user' });
  await expect(list.getByRole('listitem').filter({ hasText: 'sadmin' })).toContainText('done');
  await expect(list.getByRole('listitem').filter({ hasNotText: 'sadmin' })).toContainText(
    'Not found or not managed by you',
  );
  await expect(results).not.toContainText('Done for every user.');
  await results.getByRole('button', { name: 'Close' }).click();
  await page.getByRole('checkbox', { name: 'Select sadmin', exact: true }).check();
  await bar.getByRole('button', { name: 'Unlock' }).click();
  await expect(page.getByRole('dialog')).toContainText('Done for every user.', afterUndo);
  await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  await expect(row(page, 'sadmin')).toContainText('active');

  // Lock and unlock two users: both change.
  for (const name of ['mod2', 'sup'])
    await page.getByRole('checkbox', { name: `Select ${name}`, exact: true }).check();
  await bar.getByRole('button', { name: 'Lock', exact: true }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Lock' }).click();
  await expect(page.getByRole('dialog')).toContainText('Done for every user.', afterUndo);
  await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  for (const name of ['mod2', 'sup']) await expect(row(page, name)).toContainText('locked');
  for (const name of ['mod2', 'sup'])
    await page.getByRole('checkbox', { name: `Select ${name}`, exact: true }).check();
  await bar.getByRole('button', { name: 'Unlock' }).click();
  await expect(page.getByRole('dialog')).toContainText('Done for every user.', afterUndo);
  await page.getByRole('dialog').getByRole('button', { name: 'Close' }).click();
  for (const name of ['mod2', 'sup']) await expect(row(page, name)).toContainText('active');
});

test('undo restores a change; shortcuts are off by default (UI-008)', async ({ page, state }) => {
  await openUsers(page, state);
  await row(page, 'mod2').getByRole('button', { name: 'mod2' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of mod2' });
  const locked = panel.getByRole('switch', { name: 'Locked' });
  await locked.click();
  await page.getByRole('dialog').getByRole('button', { name: 'Lock' }).click();
  await expect(row(page, 'mod2')).toContainText('locked', afterUndo);
  // An unlock goes at once; its Undo locks again, after the question.
  await locked.click();
  await expect(row(page, 'mod2')).toContainText('active', afterUndo);
  const note = page.getByRole('status').filter({ hasText: 'mod2 unlocked' });
  await note.getByRole('button', { name: 'Undo' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Lock' }).click();
  await expect(row(page, 'mod2')).toContainText('locked', afterUndo);
  await page.reload();
  await expect(row(page, 'mod2')).toContainText('locked');
  await row(page, 'mod2').getByRole('button', { name: 'mod2' }).click();
  await locked.click();
  await expect(row(page, 'mod2')).toContainText('active', afterUndo);

  // The supporter right of an assignment is stored at once (ROLE-014).
  const release = panel.getByRole('checkbox', { name: 'May manage supporters' });
  await expect(release).not.toBeChecked();
  await release.click();
  await expect(release).toBeChecked();
  await page.reload();
  await row(page, 'mod2').getByRole('button', { name: 'mod2' }).click();
  await expect(release).toBeChecked();
  await release.click();
  await expect(release).not.toBeChecked();
  await page.reload();
  await row(page, 'mod2').getByRole('button', { name: 'mod2' }).click();
  await expect(release).not.toBeChecked();

  // Shortcuts are off: "/" does not reach the search, "i" opens nothing.
  await page.locator('body').press('/');
  await expect(page.getByRole('searchbox', { name: 'Search users' })).not.toBeFocused();
  await page.locator('body').press('i');
  await expect(page.getByRole('dialog')).toHaveCount(0);
});

// Whoever invites sees the open invitation from the start and, once it is
// accepted, the new user as a normal row (UI-007, UI-008).
test('the server admin sees his invitation open, then the new user (UI-008)', async ({
  page,
  browser,
  state,
}) => {
  await openUsers(page, state, 'sadmin');
  const open = page
    .getByTestId('invite')
    .filter({ hasText: 'Invitation open' })
    .filter({ hasText: 'Moderator' });
  const before = await open.count();
  await page.getByRole('button', { name: 'Invite or assign' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByLabel('Role').selectOption('moderator');
  await dialog.getByRole('checkbox', { name: 'core' }).check();
  await dialog.getByLabel('Command list').selectOption({ label: 'moderation' });
  await dialog.getByRole('button', { name: 'Create link' }).click();
  const url = (await dialog.locator('p.font-mono').textContent()) ?? '';
  expect(url).toMatch(/\/invite#/);
  await dialog.getByRole('button', { name: 'Close' }).click();
  await expect(open).toHaveCount(before + 1);
  await expect(open.last()).toContainText('Created');
  await expect(open.last()).toContainText('expires in');

  const name = `k1-${Date.now() % 100000}`;
  const guest = await browser.newContext();
  const invitee = await guest.newPage();
  await invitee.goto(url);
  await invitee.getByLabel('Username').fill(name);
  await invitee.getByLabel('Password', { exact: true }).fill('a fine invited password');
  await invitee.getByLabel('Repeat the new password').fill('a fine invited password');
  await invitee.getByRole('button', { name: 'Create my account' }).click();
  await expect(invitee.getByRole('status')).toContainText('Your account is ready');
  await guest.close();

  await page.reload();
  await expect(row(page, name)).toContainText('Moderator');
  await expect(open).toHaveCount(before);
});

test('misuse: a moderator without supporter release has no users and no invitation', async ({
  page,
  state,
}) => {
  await login(page, 'mod2', secret(state, 'mod2'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await expect(page.getByRole('navigation').getByRole('link', { name: 'Users' })).toHaveCount(0);
  // Even into his own zone with a passable list (ROLE-015).
  const status = await page.evaluate(async () => {
    const h = { 'X-RCD-Request': '1', 'Content-Type': 'application/json' };
    const zones = (await fetch('api/v1/zones', { headers: h }).then((r) => r.json())) as {
      items: { id: string; name: string; area_key: string }[];
    };
    const zone = zones.items.find((z) => z.name === 'core');
    const lists = (await fetch(
      `api/v1/command-lists?area=${encodeURIComponent(zone?.area_key ?? '')}`,
      { headers: h },
    ).then((r) => r.json())) as { items: { id: string; name: string }[] };
    return fetch('api/v1/invites', {
      method: 'POST',
      headers: h,
      body: JSON.stringify({
        role: 'supporter',
        zone_ids: [zone?.id],
        command_list_id: lists.items.find((l) => l.name === 'support')?.id,
      }),
    }).then((r) => r.status);
  });
  expect(status).toBe(403);
});

test('profile data only for those who manage the user (AUTH-009)', async ({
  page,
  browser,
  state,
}) => {
  const sup = await browser.newContext();
  const supPage = await sup.newPage();
  await login(supPage, 'sup', secret(state, 'sup'));
  await expect(supPage.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const status = await supPage.evaluate(() =>
    fetch('api/v1/me', {
      method: 'PATCH',
      headers: { 'X-RCD-Request': '1', 'Content-Type': 'application/json' },
      body: JSON.stringify({ first_name: 'Sam Supporter' }),
    }).then((r) => r.status),
  );
  expect(status).toBe(200);
  await sup.close();

  await openUsers(page, state, 'mod');
  await row(page, 'sup').getByRole('button', { name: 'sup' }).click();
  await expect(page.getByRole('complementary', { name: 'Details of sup' })).toContainText(
    'Sam Supporter',
  );
  // The server admin of the zone manages him too (Design 9.3).
  await page.context().clearCookies();
  await openUsers(page, state, 'sadmin');
  await row(page, 'sup').getByRole('button', { name: 'sup' }).click();
  await expect(page.getByRole('complementary', { name: 'Details of sup' })).toContainText(
    'Sam Supporter',
  );
  // A moderator without the supporter right manages no one.
  await page.context().clearCookies();
  await login(page, 'mod2', secret(state, 'mod2'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  const seen = await page.evaluate(() =>
    fetch('api/v1/users', { headers: { 'X-RCD-Request': '1' } }).then(async (r) =>
      r.ok ? JSON.stringify(await r.json()) : String(r.status),
    ),
  );
  expect(seen).not.toContain('Sam Supporter');
});

test('locking ends the session at once, socket included (AUTH-006)', async ({
  page,
  browser,
  state,
}) => {
  const sup = await browser.newContext();
  const supPage = await sup.newPage();
  let closed = false;
  supPage.on('websocket', (ws) => ws.on('close', () => (closed = true)));
  await login(supPage, 'sup', secret(state, 'sup'));
  await expect(supPage.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();

  await openUsers(page, state);
  await row(page, 'sup').getByRole('button', { name: 'sup' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of sup' });
  await panel.getByRole('switch', { name: 'Locked' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Lock' }).click();
  await expect(row(page, 'sup')).toContainText('locked', afterUndo);
  await expect.poll(() => closed, { timeout: 5000 }).toBe(true);
  await supPage.reload();
  await expect(supPage.getByRole('heading', { name: 'Sign in' })).toBeVisible();
  await sup.close();

  await panel.getByRole('switch', { name: 'Locked' }).click();
  await expect(row(page, 'sup')).toContainText('active', afterUndo);
});

// O1: the scope of a server admin shows exactly what is stored, also after
// one of its servers was deleted, and never the ID of a server it does not
// know (ROLE-003, UI-007).
test('O1: the server scope shows the stored assignments (ROLE-003)', async ({
  page,
  browser,
  state,
}) => {
  await openUsers(page, state);
  const headers = { Origin: new URL(state.base_url).origin };
  const req = page.request;
  const tag = Date.now() % 100000;
  const outpost = await (
    await req.get(`api/v1/servers/${state.servers.outpost}`, { headers: rcd })
  ).json();
  const ids: Record<string, string> = {};
  for (const n of ['a', 'b', 'c']) {
    const created = await req.post('api/v1/servers', {
      data: {
        name: `o1-${n}-${tag}`,
        profile_ids: outpost.profile_ids,
        host: outpost.host,
        port: outpost.port,
        password: 'e2e-rcon',
      },
      headers: { ...rcd, ...headers },
    });
    expect(created.status()).toBe(201);
    ids[n] = (await created.json()).id as string;
  }

  // A server admin of his own, so that no other test sees the scope.
  const invite = await req.post('api/v1/invites', {
    data: { role: 'member' },
    headers: { ...rcd, ...headers },
  });
  const url = ((await invite.json()) as { url: string }).url;
  const name = `o1-${tag}`;
  const guest = await browser.newContext();
  const invitee = await guest.newPage();
  await invitee.goto(url);
  await invitee.getByLabel('Username').fill(name);
  await invitee.getByLabel('Password', { exact: true }).fill('a fine invited password');
  await invitee.getByLabel('Repeat the new password').fill('a fine invited password');
  await invitee.getByRole('button', { name: 'Create my account' }).click();
  await expect(invitee.getByRole('status')).toContainText('Your account is ready');
  await guest.close();
  const list = (await (await req.get('api/v1/users', { headers: rcd })).json()) as {
    items: { id: string; pseudonym: string }[];
  };
  const user = list.items.find((u) => u.pseudonym === name)?.id ?? '';
  expect(user).not.toBe('');

  try {
    // Server admin of a, b and c through preview and apply (ROLE-012).
    const servers = ['a', 'b', 'c'].map((n) => ({ server_id: ids[n], admin_ids: [user] }));
    const preview = await req.post('api/v1/server-admins/preview', {
      data: { servers },
      headers: { ...rcd, ...headers },
    });
    expect(preview.status()).toBe(200);
    const p = (await preview.json()) as {
      base_version: string;
      decisions: { zone_id: string; default: string }[];
    };
    const apply = await req.post('api/v1/server-admins/apply', {
      data: {
        servers,
        decisions: p.decisions.map((d) => ({ zone_id: d.zone_id, choice: d.default })),
      },
      headers: { ...rcd, ...headers, 'If-Match': `"${p.base_version}"` },
    });
    expect(apply.status()).toBe(200);
    expect(
      (await req.delete(`api/v1/servers/${ids.c}`, { headers: { ...rcd, ...headers } })).status(),
    ).toBe(204);

    await page.reload();
    await expect(row(page, name)).toContainText('Server admin');
    for (const n of ['a', 'b']) await expect(row(page, name)).toContainText(`o1-${n}-${tag}`);
    await expect(row(page, name)).not.toContainText(`o1-c-${tag}`);
    await expect(page.locator('body')).not.toContainText(ids.c);
    await row(page, name).getByRole('button', { name }).click();
    await expect(page.getByRole('complementary', { name: `Details of ${name}` })).not.toContainText(
      ids.c,
    );
  } finally {
    for (const n of ['a', 'b'])
      await req.delete(`api/v1/servers/${ids[n]}`, { headers: { ...rcd, ...headers } });
    await req.delete(`api/v1/users/${user}`, { headers: { ...rcd, ...headers } });
  }
});
