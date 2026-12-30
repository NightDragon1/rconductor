// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { APIRequestContext } from '@playwright/test';
import { expect, test, rcd } from './fixtures';
import { enter, fits, measure } from './phone';

// The phone view (UI-012, Design 6.6): at 390 px no page scrolls sideways,
// every control is a tap target of 44 px, and the administration works by touch.

test('the check finds text that is cut off', async ({ page }) => {
  await page.goto('login');
  await page.evaluate(() => {
    const text = 'a text far too long for the narrow box it has to live in';
    for (const css of [
      'width:80px;overflow:hidden;text-overflow:ellipsis;white-space:nowrap',
      'width:80px;overflow-x:auto;white-space:nowrap',
    ]) {
      const box = document.createElement('p');
      box.style.cssText = css;
      box.textContent = text;
      document.body.append(box);
    }
  });
  expect((await measure(page)).cut).toHaveLength(2);
});

test('the check finds a control outside the window', async ({ page }) => {
  await page.goto('login');
  await page.evaluate(() => {
    const button = document.createElement('button');
    button.style.cssText = 'position:fixed;left:380px;width:60px;height:44px';
    button.textContent = 'off';
    document.body.append(button);
  });
  expect((await measure(page)).outside).toHaveLength(1);
});

test('login fits a phone (UI-012)', async ({ page }) => {
  await page.goto('login');
  await expect(page.getByRole('button', { name: 'Sign in' })).toBeVisible();
  await fits(page);
});

for (const [user, tabs] of [
  ['admin', ['overview', 'console', 'logs', 'history']],
  ['sadmin', ['overview', 'console', 'logs', 'history']],
  ['mod', ['overview', 'console', 'history']],
  ['sup', ['overview', 'console', 'history']],
] as const) {
  test(`pages of ${user} fit a phone (UI-012)`, async ({ page, state }) => {
    await enter(page, state, user);
    await fits(page);
    for (const path of [
      'servers',
      'profile',
      'no-such-page',
      ...(user === 'admin' || user === 'sadmin' ? ['audit'] : []),
      ...tabs.map((t) => `servers/${state.servers.survival}/${t}`),
    ]) {
      await page.goto(path);
      await fits(page);
    }
  });
}

test('the head links to the own profile, signing out stays in the menu', async ({
  page,
  state,
}) => {
  await enter(page, state, 'mod');
  const banner = page.getByRole('banner');
  await expect(banner.getByRole('button', { name: 'Sign out' })).toHaveCount(0);
  await banner.getByRole('link', { name: 'Your profile' }).tap();
  await expect(page.getByRole('heading', { name: 'Your profile', level: 1 })).toBeVisible();
  await page.getByRole('button', { name: 'Menu' }).tap();
  const menu = page.getByRole('dialog', { name: 'Menu' });
  await menu.getByRole('button', { name: 'Sign out' }).tap();
  await expect(page).toHaveURL(/login/);
});

test('server actions sit in the menu and ask first (AGT-008)', async ({ page, state }) => {
  await enter(page, state, 'admin');
  await page.goto(`servers/${state.servers.survival}/overview`);
  await expect(page.getByRole('group', { name: 'Server actions' })).toHaveCount(0);
  await page.getByRole('button', { name: 'Server actions' }).tap();
  await expect(page.getByRole('menuitem')).toHaveText(['Start', 'Restart', 'Stop']);
  await fits(page);
  await page.getByRole('menuitem', { name: 'Stop' }).tap();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('survival');
  await dialog.getByRole('button', { name: 'Cancel' }).tap();
  await expect(dialog).toBeHidden();
  // Moderators get no actions (AGT-008).
  await page.context().clearCookies();
  await enter(page, state, 'mod');
  await page.goto(`servers/${state.servers.survival}/overview`);
  await expect(page.getByRole('heading', { name: 'survival', level: 1 })).toBeVisible();
  await expect(page.getByRole('button', { name: 'Server actions' })).toHaveCount(0);
});

test('zones are created, renamed and deleted on a phone (UI-012)', async ({ page, state }) => {
  await enter(page, state, 'admin');
  await page.goto('admin/zones');
  await expect(page.getByText('Read-only on a phone')).toHaveCount(0);
  await page.getByRole('button', { name: 'Invite', exact: true }).tap();
  await expect(page.getByRole('dialog')).toBeVisible();
  await fits(page);
  await page.keyboard.press('Escape');
  await page.getByRole('tab', { name: 'Zones by area' }).tap();
  await fits(page);

  await page.getByRole('button', { name: 'New zone' }).tap();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('textbox', { name: 'Name' }).fill('phone-zone');
  await fits(page);
  await dialog.getByRole('button', { name: 'Save' }).tap();
  await expect(dialog).toBeHidden();

  await page.getByRole('button', { name: 'Zone phone-zone settings' }).tap();
  await page.getByRole('menuitem', { name: 'Rename and say prefix' }).tap();
  await dialog.getByRole('textbox', { name: 'Name' }).fill('phone-zone-2');
  await dialog.getByRole('button', { name: 'Save' }).tap();
  await expect(dialog).toBeHidden();

  await page.getByRole('button', { name: 'Zone phone-zone-2 settings' }).tap();
  await page.getByRole('menuitem', { name: 'Delete zone' }).tap();
  await expect(dialog).toContainText('phone-zone-2');
  await fits(page);
  await dialog.getByRole('button', { name: 'Delete' }).tap();
  await expect(page.getByRole('button', { name: 'Zone phone-zone-2 settings' })).toHaveCount(0);
});

test('the menu leaves out the pages for the desktop, a direct call says so (UI-012)', async ({
  page,
  state,
}) => {
  await enter(page, state, 'admin');
  await page.getByRole('button', { name: 'Menu' }).tap();
  const menu = page.getByRole('dialog', { name: 'Menu' });
  await expect(menu.getByRole('navigation').getByRole('link')).toHaveText([
    'Overview',
    'Consoles',
    'Audit',
    /^Messages/,
    'Users',
    'Zones',
    'System log',
  ]);
  await expect(menu).toContainText(
    'Settings, agents, manage servers, game profiles, command lists and backups are on the desktop.',
  );
  await fits(page);
  for (const path of ['settings', 'agents', 'servers', 'command-lists', 'backups']) {
    await page.goto(`admin/${path}`);
    await expect(page.getByText('This page is made for the desktop')).toBeVisible();
    await fits(page);
  }
  await page.goto('profiles');
  await expect(page.getByText('This page is made for the desktop')).toBeVisible();
  await page.getByRole('link', { name: 'Back to Overview' }).tap();
  await expect(page.getByRole('heading', { name: 'Needs attention' })).toBeVisible();
  // Hiding is no right: another role gets no hint and still 403.
  await page.context().clearCookies();
  await enter(page, state, 'mod');
  await page.goto('admin/settings');
  await expect(page.getByText('This page is made for the desktop')).toHaveCount(0);
  const refused = await page.request.get(`${state.base_url}api/v1/settings`, { headers: rcd });
  expect(refused.status()).toBe(403);
});

test('the start lists what needs me and all my servers, a tap opens the console (UI-031)', async ({
  page,
  state,
}) => {
  await enter(page, state, 'admin');
  await expect(page.getByRole('main').getByRole('heading', { level: 2 })).toHaveText([
    /^Needs attention/,
    'Your servers',
  ]);
  const yours = page.getByRole('region', { name: 'Your servers' });
  const { items } = (await (
    await page.request.get(`${state.base_url}api/v1/servers`, { headers: rcd })
  ).json()) as { items: { name: string }[] };
  const rows = yours.getByRole('link');
  await expect(rows).toHaveCount(items.length);
  const survival = rows.filter({ hasText: 'survival' }).first();
  await expect(survival).toContainText('CPU');
  await expect(survival).toContainText('RAM');
  await fits(page);
  await survival.tap();
  await expect(page).toHaveURL(new RegExp(`/consoles/${state.servers.survival}/console$`));

  // A moderator: only his servers, without load (UI-006).
  await page.context().clearCookies();
  await enter(page, state, 'mod');
  await expect(rows.first()).toBeVisible();
  await expect(yours).not.toContainText('CPU');
  await fits(page);
});

async function userId(request: APIRequestContext, base: string, name: string) {
  const r = await request.get(`${base}api/v1/users`, { headers: rcd });
  const { items } = (await r.json()) as { items: { id: string; pseudonym: string }[] };
  const id = items.find((u) => u.pseudonym === name)?.id;
  if (!id) throw new Error(`no user ${name}`);
  return id;
}

test('users: the actions of the desktop on cards; lock and end sessions ask (UI-012)', async ({
  page,
  state,
}) => {
  await enter(page, state, 'admin');
  await page.goto('admin/users');
  await expect(page.getByRole('heading', { name: 'Users', level: 1 })).toBeVisible();
  await page.getByRole('button', { name: 'Invite or assign' }).tap();
  await expect(page.getByRole('dialog')).toBeVisible();
  await fits(page);
  await page.keyboard.press('Escape');
  await expect(page.getByRole('main').getByRole('table')).toHaveCount(0);
  const cards = page.getByRole('list', { name: 'Users' });
  await expect(cards.getByRole('listitem').first()).toContainText('Role');
  await expect(cards.getByRole('listitem').first()).toContainText('Status');
  await expect(page.getByRole('checkbox', { name: /Select/ })).toHaveCount(0);
  await page.getByRole('searchbox', { name: 'Search users' }).fill('sup');
  await expect(page.getByRole('button', { name: 'mod', exact: true })).toHaveCount(0);
  await fits(page);
  await page.getByRole('button', { name: 'sup', exact: true }).tap();
  const panel = page.getByRole('complementary');
  await expect(panel).toBeInViewport();
  for (const name of ['Reset password', 'Remove …']) {
    await expect(panel.getByRole('button', { name })).toBeVisible();
  }
  await fits(page);

  await panel.getByRole('button', { name: 'End sessions' }).tap();
  const dialog = page.getByRole('dialog');
  await expect(dialog).toContainText('End the sessions of sup?');
  await dialog.getByRole('button', { name: 'End sessions' }).tap();
  await expect(panel.getByRole('status')).toContainText('All sessions ended.');

  const id = await userId(page.request, state.base_url, 'sup');
  try {
    const locked = panel.getByRole('switch', { name: 'Locked' });
    await locked.tap();
    await expect(dialog).toContainText('Lock sup?');
    await dialog.getByRole('button', { name: 'Lock' }).tap();
    await expect(panel.getByRole('status')).toContainText('Saved');
    await locked.tap();
    await expect(dialog).toContainText('Unlock sup?');
    await dialog.getByRole('button', { name: 'Unlock' }).tap();
    await expect(locked).not.toBeChecked();
  } finally {
    const user = await page.request.get(`${state.base_url}api/v1/users/${id}`, { headers: rcd });
    const { version } = (await user.json()) as { version: string };
    const r = await page.request.patch(`${state.base_url}api/v1/users/${id}`, {
      headers: { ...rcd, Origin: new URL(state.base_url).origin, 'If-Match': version },
      data: { disabled: false },
    });
    expect(r.ok()).toBe(true);
  }
});

test('a long server name fits a phone (SEC-006)', async ({ page, state }) => {
  await enter(page, state, 'admin');
  const url = `${state.base_url}api/v1/servers/${state.servers.arena}`;
  // A change names the whole server and the version just read.
  const put = async (name: string) => {
    const now = (await (await page.request.get(url, { headers: rcd })).json()) as Record<
      string,
      unknown
    > & {
      version: string;
    };
    const r = await page.request.patch(url, {
      headers: { ...rcd, Origin: new URL(state.base_url).origin, 'If-Match': now.version },
      data: {
        name,
        profile_ids: now.profile_ids,
        host: now.host,
        port: now.port,
        agent_id: now.agent_id ?? '',
        container_name: now.container_name ?? '',
      },
    });
    expect(r.status(), await r.text()).toBe(200);
  };
  await put('x'.repeat(64));
  try {
    await page.goto('');
    await fits(page);
    await page.goto('consoles');
    await fits(page);
    await page.goto(`servers/${state.servers.arena}/console`);
    await fits(page);
  } finally {
    await put('arena');
  }
});
