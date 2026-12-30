// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import type { Page } from '@playwright/test';
import { expect, login, secret, test, type StackState, rcd } from './fixtures';

// onPage checks the page by its title; Manage servers is a page of its own
// under Administration since FB-18.
async function onPage(page: Page, title: string) {
  await expect(page.getByRole('heading', { name: title, level: 1 })).toBeVisible();
}

// serverRow is the row of a server; its name is plain text and Edit opens
// the details (FB-24, D-300).
function serverRow(page: Page, name: string) {
  return page.getByRole('row').filter({ has: page.getByText(name, { exact: true }) });
}

async function as(page: Page, state: StackState, user: string, path: string, title: string) {
  await login(page, user, secret(state, user));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  await page.goto(path);
  await onPage(page, title);
}

test('a server with profile, host, port, password and an agent container (SRV-001)', async ({
  page,
  state,
}) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  await page.getByRole('button', { name: 'New server' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of New server' });
  await panel.getByLabel('Name').fill('e2e-new');
  await panel.getByLabel('Add a game profile').selectOption({ label: 'Minecraft (Java Edition)' });
  await panel.getByLabel('Host').fill('mc.example');
  await panel.getByLabel('RCON port').fill('25575');
  await panel.getByLabel('RCON password').fill('a secret rcon password');
  // Agent and container are optional and chosen from the agent's list.
  await panel.getByLabel('Agent').selectOption({ label: 'host-1' });
  await expect(panel.getByLabel('Container').locator('option')).toContainText([
    'mc-lobby · exited',
  ]);
  // A container belongs to one server only (D-105): lobby has mc-lobby.
  await expect(panel.getByText('A container belongs to one server only.')).toBeVisible();
  await panel.getByLabel('Container').selectOption('mc-lobby');
  await panel.getByRole('button', { name: 'Create server' }).click();
  await expect(panel.getByText('This container already belongs to another server.')).toBeVisible();
  const row = page.getByRole('row').filter({ hasText: 'e2e-new' });
  await expect(row).toHaveCount(0);
  await panel.getByLabel('Container').selectOption('mc-spare');
  await panel.getByRole('button', { name: 'Create server' }).click();
  await expect(row).toContainText('mc.example:25575');
  await expect(row).toContainText('mc-spare');
  // The dialog closes after Create; the password is never shown again.
  const opened = page.getByRole('complementary', { name: 'Details of e2e-new' });
  await expect(panel).toHaveCount(0);
  await row.getByRole('button', { name: 'Edit' }).click();
  await expect(opened.getByLabel('New RCON password')).toHaveValue('');

  await opened.getByRole('button', { name: 'Delete server …' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete server …' }).click();
  await expect(row).toHaveCount(0);
});

test('servers and agents can be searched; a server shows its zone (UI-007, Design 9.6)', async ({
  page,
  state,
}) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  const server = (name: string) => serverRow(page, name);
  const search = page.getByRole('searchbox', { name: 'Search servers' });
  await search.fill('SURV');
  await expect(server('survival')).toBeVisible();
  await expect(server('arena')).toHaveCount(0);
  await expect(server('survival')).toContainText('core');
  // The name is no button; Edit is the main action of the row (D-300).
  await expect(page.getByRole('button', { name: 'survival', exact: true })).toHaveCount(0);
  await expect(server('survival').getByRole('button', { name: 'Edit' })).toBeVisible();
  await search.fill('');
  await expect(server('arena')).toBeVisible();

  await page.goto('admin/agents');
  const agents = page.getByRole('searchbox', { name: 'Search agents' });
  await agents.fill('host-1');
  await expect(page.getByRole('row').filter({ hasText: 'host-1' })).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: 'host-2' })).toHaveCount(0);
  await agents.fill('');
  await expect(page.getByRole('row').filter({ hasText: 'host-2' })).toBeVisible();
});

test('a server needs no agent (SRV-001)', async ({ page, state }) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  await page.getByRole('button', { name: 'New server' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of New server' });
  await panel.getByLabel('Name').fill('e2e-plain');
  await panel.getByLabel('Add a game profile').selectOption({ label: 'Minecraft (Java Edition)' });
  await panel.getByLabel('Host').fill('mc.example');
  await panel.getByLabel('RCON port').fill('25575');
  await panel.getByLabel('RCON password').fill('a secret rcon password');
  await panel.getByRole('button', { name: 'Create server' }).click();
  const row = page.getByRole('row').filter({ hasText: 'e2e-plain' });
  await expect(row).toContainText('mc.example:25575');

  await row.getByRole('button', { name: 'Edit' }).click();
  const opened = page.getByRole('complementary', { name: 'Details of e2e-plain' });
  // Undo takes a change back, but not a new password (D-048); host and
  // port keep the stored password and can be undone (D-050).
  await opened.getByLabel('Name').fill('e2e-plain2');
  await opened.getByRole('button', { name: 'Save' }).click();
  const note = page.getByRole('status').filter({ hasText: 'Saved: Server e2e-plain2 changed' });
  await note.getByRole('button', { name: 'Undo' }).click();
  await expect(opened.getByLabel('Name')).toHaveValue('e2e-plain');
  await opened.getByLabel('New RCON password').fill('another rcon password');
  await opened.getByRole('button', { name: 'Save' }).click();
  const plain = page.getByRole('status').filter({ hasText: 'Saved: Server e2e-plain changed' });
  await expect(plain.last()).toBeVisible();
  await expect(plain.last().getByRole('button', { name: 'Undo' })).toHaveCount(0);
  await opened.getByLabel('Host').fill('mc2.example');
  await opened.getByRole('button', { name: 'Save' }).click();
  await expect(row).toContainText('mc2.example:25575');
  await plain.getByRole('button', { name: 'Undo' }).click();
  await expect(opened.getByLabel('Host')).toHaveValue('mc.example');
  await expect(row).toContainText('mc.example:25575');
  await opened.getByRole('button', { name: 'Delete server …' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete server …' }).click();
  await expect(row).toHaveCount(0);
});

test('the server admin changes only the profile list (Design 6.2, SRV-008)', async ({
  page,
  state,
}) => {
  await as(page, state, 'sadmin', 'servers/manage', 'Manage servers');
  await expect(page.getByRole('button', { name: 'New server' })).toHaveCount(0);
  await serverRow(page, 'survival').getByRole('button', { name: 'Edit' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of survival' });
  await expect(panel.getByLabel('Name')).toBeDisabled();
  await expect(panel.getByRole('button', { name: 'Save' })).toHaveCount(1);
  await expect(panel.getByRole('button', { name: 'Test connection' })).toHaveCount(0);
  await expect(panel.getByRole('button', { name: 'Delete server …' })).toHaveCount(0);
  await expect(panel.getByLabel('RCON password')).toHaveCount(0);
});

test('pairing dialog with token and Compose; approval by fingerprint (AGT-005)', async ({
  page,
  request,
  state,
}) => {
  // Each run approves a pairing of its own: an approved agent stays
  // paired, so the one seeded at the start of the stack serves only once.
  const started = await request.post(`${state.control_url}/pending-agent`, { headers: rcd });
  expect(started.ok()).toBe(true);
  const { name } = (await started.json()) as { name: string };
  await as(page, state, 'admin', 'admin/agents', 'Agents');
  // Pairing by fingerprint is off by default.
  await expect(page.getByLabel('Pairing by fingerprint')).not.toBeChecked();
  await page.getByRole('button', { name: 'Pair an agent' }).click();
  const dialog = page.getByRole('dialog');
  await dialog.getByRole('button', { name: 'Make token' }).click();
  const compose = dialog.getByLabel('Compose service', { exact: true });
  await expect(compose).toContainText('RCD_PAIRING_TOKEN');
  await expect(compose).toContainText(/rcd1\./);
  await dialog.getByRole('button', { name: 'Close' }).click();

  // The waiting pairing is approved here.
  const waiting = page
    .getByRole('row')
    .filter({ has: page.getByRole('cell', { name, exact: true }) });
  await expect(waiting).toContainText('waiting for approval');
  // Only Approve is a button; the rest is in the row menu (FB-24).
  await expect(waiting.getByRole('button')).toHaveCount(2);
  await expect(waiting.getByRole('button', { name: 'More actions' })).toBeVisible();
  await waiting.getByRole('button', { name: 'Approve' }).click();
  await expect(page.getByRole('status')).toHaveText(`${name} approved.`);
  await expect(waiting).not.toContainText('waiting for approval');
  await expect(waiting.getByRole('button', { name: 'Approve' })).toHaveCount(0);
});

test('the RCON admin reaches every administration page (ROLE-002)', async ({ page, state }) => {
  await login(page, 'admin', secret(state, 'admin'));
  await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible();
  for (const [path, title] of [
    ['admin/users', 'Users'],
    ['admin/zones', 'Zones'],
    ['admin/command-lists', 'Command lists'],
    ['servers/manage', 'Manage servers'],
    ['admin/agents', 'Agents'],
    ['admin/settings', 'Settings'],
    ['audit', 'Audit'],
  ]) {
    await page.goto(path);
    await onPage(page, title);
  }
  for (const id of Object.values(state.servers)) {
    await page.goto(`servers/${id}/overview`);
    await expect(page.getByRole('heading', { name: 'Page not found' })).toHaveCount(0);
  }
});

test('test connection reports the state without saving (SRV-007)', async ({ page, state }) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  await page.getByRole('button', { name: 'New server' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of New server' });
  await panel.getByLabel('Add a game profile').selectOption({ label: 'Minecraft (Java Edition)' });
  await panel.getByLabel('Host').fill('127.0.0.1');
  await panel.getByLabel('RCON port').fill('1');
  await panel.getByLabel('RCON password').fill('some password');
  await panel.getByRole('button', { name: 'Test connection' }).click();
  await expect(panel.getByText('cannot be reached')).toBeVisible();
  await expect(page.getByRole('row').filter({ hasText: '127.0.0.1:1' })).toHaveCount(0);

  // The running connection answers for unchanged data.
  await panel.getByRole('button', { name: 'Close the details' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Discard changes' }).click();
  await serverRow(page, 'survival').getByRole('button', { name: 'Edit' }).click();
  const open = page.getByRole('complementary', { name: 'Details of survival' });
  await open.getByRole('button', { name: 'Test connection' }).click();
  await expect(open.getByText('Connection works')).toBeVisible();
});

test('the form follows the profile: encrypted or not, token or password (PROT-004, PROT-006)', async ({
  page,
  state,
}) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  await page.getByRole('button', { name: 'New server' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of New server' });
  const hint = panel.getByText('This connection is not encrypted.');
  await panel.getByLabel('Add a game profile').selectOption({ label: 'Rust' });
  await expect(panel.getByLabel('RCON password')).toBeVisible();
  await expect(hint).toBeVisible();
  await panel.getByRole('button', { name: /^Remove Rust/ }).click();
  await panel.getByLabel('Add a game profile').selectOption({ label: 'Palworld (REST API)' });
  await expect(panel.getByLabel('Admin password')).toBeVisible();
  await expect(hint).toBeVisible();
  await expect(panel.getByText('Trusted certificate')).toHaveCount(0);
  await panel.getByRole('button', { name: /^Remove Palworld/ }).click();
  await panel.getByLabel('Add a game profile').selectOption({ label: 'Satisfactory' });
  await expect(panel.getByLabel('API token')).toBeVisible();
  await expect(hint).toHaveCount(0);
});

test('a refused input shows the reason of the backend (UI-016)', async ({ page, state }) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  const panel = page.getByRole('complementary', { name: 'Details of New server' });
  const row = page.getByRole('row').filter({ hasText: 'e2e-twice' });
  for (const first of [true, false]) {
    await page.getByRole('button', { name: 'New server' }).click();
    await panel.getByLabel('Name').fill('e2e-twice');
    await panel
      .getByLabel('Add a game profile')
      .selectOption({ label: 'Minecraft (Java Edition)' });
    await panel.getByLabel('Host').fill('twice.example');
    await panel.getByLabel('RCON port').fill('25575');
    await panel.getByLabel('RCON password').fill('a secret rcon password');
    await panel.getByRole('button', { name: 'Create server' }).click();
    if (first) {
      // The second server is made only once the first one exists.
      await expect(row).toHaveCount(1);
      await expect(panel).toHaveCount(0);
    }
  }
  await expect(panel.getByText('a server with this name exists')).toBeVisible();
  await expect(panel.getByText('Not possible this way')).toHaveCount(0);
  await panel.getByRole('button', { name: 'Close the details' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Discard changes' }).click();
  await row.getByRole('button', { name: 'Edit' }).click();
  const opened = page.getByRole('complementary', { name: 'Details of e2e-twice' });
  await opened.getByRole('button', { name: 'Delete server …' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete server …' }).click();
  await expect(row).toHaveCount(0);
});

// hold keeps every create request of a server back until release.
async function hold(page: Page) {
  let release!: () => void;
  const held = new Promise<void>((r) => (release = r));
  await page.route('**/api/v1/servers', async (route) => {
    if (route.request().method() === 'POST') await held;
    await route.continue();
  });
  const answered = page.waitForResponse(
    (r) => r.request().method() === 'POST' && r.url().endsWith('/api/v1/servers'),
  );
  return { release, answered };
}

async function fillNewServer(page: Page, name: string) {
  await page.getByRole('button', { name: 'New server' }).click();
  const panel = page.getByRole('complementary', { name: 'Details of New server' });
  await panel.getByLabel('Name').fill(name);
  await panel.getByLabel('Add a game profile').selectOption({ label: 'Minecraft (Java Edition)' });
  await panel.getByLabel('Host').fill('saving.example');
  await panel.getByLabel('RCON port').fill('25575');
  await panel.getByLabel('RCON password').fill('a secret rcon password');
  return panel;
}

test('leaving waits for a running save and goes on once saved (UI-008)', async ({
  page,
  state,
}) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  const { release, answered } = await hold(page);
  const panel = await fillNewServer(page, 'e2e-saving');
  await panel.getByRole('button', { name: 'Create server' }).click();
  // The next panel is asked for before the create is answered.
  await page.getByRole('button', { name: 'New server' }).click();
  const question = page.getByRole('dialog', { name: 'Leave without saving?' });
  await expect(question).toHaveCount(0);

  release();
  expect((await answered).status()).toBe(201);
  const row = page.getByRole('row').filter({ hasText: 'e2e-saving' });
  await expect(row).toHaveCount(1);
  await expect(panel.getByLabel('Name')).toHaveValue('');
  await expect(question).toHaveCount(0);
  await panel.getByRole('button', { name: 'Close the details' }).click();
  await expect(panel).toHaveCount(0);

  await row.getByRole('button', { name: 'Edit' }).click();
  const opened = page.getByRole('complementary', { name: 'Details of e2e-saving' });
  await opened.getByRole('button', { name: 'Delete server …' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Delete server …' }).click();
  await expect(row).toHaveCount(0);
});

test('a navigation during a save that fails asks with the reason (UI-008)', async ({
  page,
  state,
}) => {
  await as(page, state, 'admin', 'servers/manage', 'Manage servers');
  const { release, answered } = await hold(page);
  const panel = await fillNewServer(page, 'survival');
  await panel.getByRole('button', { name: 'Create server' }).click();
  // Another page is asked for before the create is answered.
  await page.getByRole('link', { name: 'Agents' }).click();
  const question = page.getByRole('dialog', { name: 'Leave without saving?' });
  await expect(question).toHaveCount(0);

  release();
  expect((await answered).ok()).toBe(false);
  await expect(question).toBeVisible();
  await expect(question.getByRole('alert')).toHaveText('A server with this name exists.');
  await question.getByRole('button', { name: 'Cancel' }).click();
  await expect(page.getByRole('heading', { name: 'Manage servers', level: 1 })).toBeVisible();
  await panel.getByRole('button', { name: 'Close the details' }).click();
  await page.getByRole('dialog').getByRole('button', { name: 'Discard changes' }).click();
  await expect(panel).toHaveCount(0);
});
