// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { APIRequestContext, Page } from '@playwright/test';
import { expect, login, secret, test, type StackState, rcd } from './fixtures';

// Say with sender (CMD-020, D-082, D-131): the prefix of messages to the
// players is set per zone on the page Zones. survival (profile
// minecraft-java, in the zone moderation) answers every command with
// "Done: <command>" (internal/e2e/stack), so a say shows as the tellraw the
// panel sent. Every test puts the prefix back through the API, also when it
// fails.

type Playwright = { request: { newContext: (o: object) => Promise<APIRequestContext> } };
type Zone = {
  id: string;
  name: string;
  is_unassigned: boolean;
  say_prefix: string;
  version: string;
  server_ids: string[];
};

const dialog = (page: Page) => page.getByRole('dialog', { name: 'Rename and say prefix' });
const field = (page: Page) => dialog(page).getByLabel('say prefix');

async function as(page: Page, state: StackState, user: string) {
  await login(page, user, secret(state, user));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
}

// openZone opens the settings of the zone of survival on the page Zones.
async function openZone(page: Page) {
  await page.goto('admin/zones');
  await expect(page.getByRole('heading', { name: 'Zones', level: 1 })).toBeVisible();
  await page.getByRole('tab', { name: 'Zones by area' }).click();
  await page.getByRole('tab', { name: /sadmin/ }).click();
  await page.getByRole('button', { name: 'Zone moderation settings' }).click();
  await page.getByRole('menuitem', { name: 'Rename and say prefix' }).click();
  await expect(dialog(page)).toBeVisible();
}

// adminApi is an API session of the RCON admin for setup and cleanup.
async function adminApi(playwright: Playwright, state: StackState) {
  const api = await playwright.request.newContext({
    baseURL: state.base_url,
    extraHTTPHeaders: { ...rcd, Origin: new URL(state.base_url).origin },
  });
  const r = await api.post('api/v1/auth/login', {
    data: { pseudonym: 'admin', password: secret(state, 'admin') },
  });
  expect(r.status(), 'admin login').toBe(200);
  return api;
}

async function zoneOf(api: APIRequestContext, state: StackState): Promise<Zone> {
  const { items } = (await (await api.get('api/v1/zones')).json()) as { items: Zone[] };
  const z = items.find((x) => !x.is_unassigned && x.server_ids.includes(state.server_id));
  expect(z?.name, 'zone of survival').toBe('moderation');
  return z as Zone;
}

async function setPrefix(api: APIRequestContext, state: StackState, value: string) {
  const z = await zoneOf(api, state);
  const r = await api.patch(`api/v1/zones/${z.id}`, {
    data: { name: z.name, say_prefix: value },
    headers: { 'If-Match': z.version },
  });
  expect(r.status(), `set prefix ${value}`).toBe(200);
}

// cleanup clears the prefix of the zone moderation.
async function cleanup(playwright: Playwright, state: StackState) {
  const api = await adminApi(playwright, state);
  try {
    await setPrefix(api, state, '');
  } finally {
    await api.dispose();
  }
}

test.describe('say with sender on', () => {
  test('the RCON admin sets a prefix; a say reaches the server as tellraw', async ({
    page,
    playwright,
    state,
  }) => {
    try {
      await as(page, state, 'admin');
      await openZone(page);
      await expect(field(page)).toHaveValue('');
      await field(page).fill('[R]');
      await dialog(page).getByRole('button', { name: 'Save' }).click();
      await expect(dialog(page)).toHaveCount(0);
      await expect(page.getByText('say prefix [R]')).toBeVisible();

      await page.reload();
      await openZone(page);
      await expect(field(page)).toHaveValue('[R]');

      await page.goto(`servers/${state.server_id}/console`);
      const input = page.getByRole('textbox', { name: 'Command' });
      await input.fill('say hello e2e-say');
      await input.press('Enter');
      const block = page
        .getByRole('region', { name: 'Console' })
        .getByRole('article')
        .filter({ hasText: 'hello e2e-say' })
        .last();
      await expect(block).toContainText(
        'Done: tellraw @a {"text":"","extra":[{"text":"[R] "},{"text":"admin: "},{"text":"hello e2e-say"}]}',
      );

      // An empty prefix removes it again.
      await openZone(page);
      await field(page).fill('');
      await dialog(page).getByRole('button', { name: 'Save' }).click();
      await expect(dialog(page)).toHaveCount(0);
      await openZone(page);
      await expect(field(page)).toHaveValue('');
    } finally {
      await cleanup(playwright, state);
    }
  });

  test('misuse: § or 17 characters are refused and nothing is saved; no access for a moderator', async ({
    page,
    playwright,
    state,
  }) => {
    try {
      await as(page, state, 'admin');
      await openZone(page);
      const save = dialog(page).getByRole('button', { name: 'Save' });
      for (const bad of ['§a[R]', 'x'.repeat(17)]) {
        await field(page).fill(bad);
        await save.click();
        await expect(dialog(page).getByRole('alert')).toBeVisible();
        await expect(dialog(page)).toBeVisible();
      }
      const api = await adminApi(playwright, state);
      try {
        const z = await zoneOf(api, state);
        expect(z.say_prefix).toBe('');

        // A moderator has no zone administration and the API refuses him.
        const mod = await playwright.request.newContext({
          baseURL: state.base_url,
          extraHTTPHeaders: { ...rcd, Origin: new URL(state.base_url).origin },
        });
        try {
          await mod.post('api/v1/auth/login', {
            data: { pseudonym: 'mod', password: secret(state, 'mod') },
          });
          const patch = await mod.patch(`api/v1/zones/${z.id}`, {
            data: { name: z.name, say_prefix: '[X]' },
            headers: { 'If-Match': z.version },
          });
          expect(patch.status()).toBe(403);
        } finally {
          await mod.dispose();
        }
        expect((await zoneOf(api, state)).say_prefix).toBe('');
      } finally {
        await api.dispose();
      }
      await as(page, state, 'mod');
      await page.goto('admin/zones');
      await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible();
      await expect(page.getByLabel('say prefix')).toHaveCount(0);
    } finally {
      await cleanup(playwright, state);
    }
  });
});
