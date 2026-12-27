// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test, type StackState, rcd } from './fixtures';

// Display name of a host (D-089): the RCON admin names the host of agent
// host-1 on the agents page, the topology shows that name as text, the
// servers without agent (outpost) apart. The cards stand by zone (UI-021):
// survival is in the zone core, and no card names the host.

const display = 'Rack <b>1</b>';

async function as(page: Page, state: StackState, user: string) {
  await login(page, user, secret(state, user));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
}

const headers = (state: StackState) => ({ Origin: new URL(state.base_url).origin });

async function hostOne(page: Page) {
  const { items } = (await (await page.request.get('api/v1/agents', { headers: rcd })).json()) as {
    items: { id: string; name: string }[];
  };
  return items.find((a) => a.name === 'host-1')?.id ?? '';
}

test.describe('display name of a host', () => {
  test('the RCON admin names a host; the topology shows it, the cards stand by zone', async ({
    page,
    state,
  }) => {
    await as(page, state, 'admin');
    const id = await hostOne(page);
    try {
      await page.goto('admin/agents');
      const row = page.getByRole('row').filter({ hasText: 'host-1' });
      await row.getByRole('button', { name: 'More actions' }).click();
      await page.getByRole('menuitem', { name: 'Set display name' }).click();
      const dialog = page.getByRole('dialog');
      // Too long: the backend refuses, the dialog says so.
      await dialog.getByLabel('Display name').fill('x'.repeat(65));
      await dialog.getByRole('button', { name: 'Save' }).click();
      await expect(dialog.getByRole('alert')).toBeVisible();
      await dialog.getByLabel('Display name').fill(display);
      await dialog.getByRole('button', { name: 'Save' }).click();
      await expect(dialog).toBeHidden();
      await expect(row).toContainText(display);
      await expect(row.locator('b')).toHaveCount(0);

      await page.goto('consoles/topology');
      const branch = page
        .getByRole('list', { name: 'Hosts' })
        .locator(':scope > li')
        .filter({ hasText: display });
      await expect(branch.getByRole('link', { name: 'survival', exact: true })).toBeVisible();
      await expect(branch.locator('b')).toHaveCount(0);

      await page.goto('consoles');
      const core = page.getByRole('region', { name: 'core', exact: true });
      await expect(core.getByRole('article', { name: 'survival' })).toBeVisible();
      await expect(core).toContainText(/\d+ servers? · running \d+ · stopped \d+ · error \d+/);
      await expect(page.getByRole('main')).not.toContainText(display);

      // Control characters are refused (SEC-006).
      const bad = await page.request.patch(`api/v1/agents/${id}`, {
        data: { display_name: 'Rack\u0007' },
        headers: { ...rcd, ...headers(state) },
      });
      expect(bad.status()).toBe(400);
    } finally {
      await page.request.patch(`api/v1/agents/${id}`, {
        data: { display_name: null },
        headers: { ...rcd, ...headers(state) },
      });
    }
  });

  test('a moderator gets the display name, never the host, and cannot set it', async ({
    page,
    state,
  }) => {
    await as(page, state, 'admin');
    const id = await hostOne(page);
    const set = (name: string | null) =>
      page.request.patch(`api/v1/agents/${id}`, {
        data: { display_name: name },
        headers: { ...rcd, ...headers(state) },
      });
    expect((await set(display)).status()).toBe(200);
    try {
      await page.context().clearCookies();
      await as(page, state, 'mod');
      await page.goto('consoles');
      const core = page.getByRole('region', { name: 'core', exact: true });
      await expect(core.getByRole('article', { name: 'survival' })).toBeVisible();
      const body = await (await page.request.get('api/v1/servers', { headers: rcd })).text();
      expect(body).toContain('"host_group"');
      expect(body).not.toContain('host-1');
      expect(body).not.toContain(id);
      expect((await set('Mine')).status()).toBe(403);
    } finally {
      await page.context().clearCookies();
      await as(page, state, 'admin');
      await set(null);
    }
  });
});
