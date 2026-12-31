// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { sessionKey } from '@/api/session';
import { commandListsKey } from '@/api/users';
import { areasKey, zonesKey } from '@/api/zones';
import { renderPage, setLanguage } from '@/test/render';
import { CommandListsPage } from './CommandLists';

const area = (key: string, admins: string[], server: string) => ({
  key,
  admins: admins.map((p) => ({ id: p, pseudonym: p })),
  server_ids: [server],
});
const zone = (id: string, areaKey: string, name: string, unassigned = false) => ({
  id,
  area_key: areaKey,
  name,
  is_unassigned: unassigned,
  say_prefix: '',
  version: '1',
  server_ids: [],
});
const annaBen = area('anna,ben', ['anna', 'ben'], 's1');
const carl = area('carl', ['carl'], 's2');
const noAdmin = area('', [], 's3');
const zones = [
  zone('z1', 'anna,ben', 'Survival'),
  zone('z2', 'anna,ben', 'Events'),
  zone('z3', 'anna,ben', 'Unassigned', true),
  zone('z4', 'carl', 'Unassigned', true),
];
const list = {
  id: 'l1',
  name: 'Mods',
  owner_id: 'anna',
  area_key: 'anna,ben',
  version: '1',
  entries: [{ path: 'kick', passable: false }],
};

function page(areas: unknown[], role = 'user', lists: unknown[] = [list]) {
  return renderPage(CommandListsPage, [
    [
      sessionKey,
      {
        user: { id: 'u0', pseudonym: 'boss', role },
        expires_at: '',
        ui: { shortcuts_enabled: false, supporters_enabled: true },
      },
    ],
    [areasKey, areas],
    [zonesKey, zones],
    [commandListsKey, lists],
  ]);
}

const made = { ...list, id: 'l2', name: 'New' };

function created() {
  vi.spyOn(api, 'GET').mockResolvedValue({
    data: { items: [list, made] },
    response: new Response(),
  } as never);
  return vi.spyOn(api, 'POST').mockResolvedValue({
    data: made,
    response: new Response(null, { status: 201 }),
  } as never);
}

// opened waits for the new list to open: then creating is at its end, and
// nothing of it runs on after the test.
const opened = () => screen.findByRole('complementary', { name: 'Details of New' });

const name = () => screen.getByRole('textbox', { name: 'Name of a new list' });
const create = () => screen.getByRole('button', { name: 'Create list' });

// A command list belongs to an area (M-9); creating one without failed
// with "area_key is required" (FB-1).
describe('command lists and their area (FB-1)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('shows each list with its area by admins and zones', async () => {
    setLanguage('en');
    await page([annaBen, carl]);
    const row = screen.getByRole('row', { name: /Mods/ });
    expect(within(row).getAllByRole('cell')[1]?.textContent).toBe('anna + ben (Survival, Events)');
    expect(screen.getByRole('columnheader', { name: 'Area' })).toBeTruthy();
  });

  it('shows a dash for a list without commands', async () => {
    setLanguage('en');
    await page([annaBen, carl], 'user', [{ ...list, entries: [] }]);
    const row = screen.getByRole('row', { name: /Mods/ });
    expect(within(row).getAllByRole('cell')[2]?.textContent).toBe('–');
  });

  it('lets choose among several areas and sends the chosen one', async () => {
    setLanguage('en');
    const post = created();
    await page([annaBen, carl, noAdmin]);
    const select = screen.getByRole('combobox', { name: 'Area of the new list' });
    // Only the RCON admin creates one for the servers without an admin.
    expect(
      within(select)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Choose an area …', 'anna + ben (Survival, Events)', 'carl']);
    fireEvent.change(name(), { target: { value: 'New' } });
    expect((create() as HTMLButtonElement).disabled).toBe(true);
    fireEvent.change(select, { target: { value: 'carl' } });
    fireEvent.click(create());
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/command-lists', {
        body: { name: 'New', area_key: 'carl', entries: [] },
      }),
    );
    await opened();
  });

  // Name and area of a new list are required: a red * and aria-required,
  // the form explains the * (FB-14).
  it('marks name and area as required', async () => {
    setLanguage('en');
    await page([annaBen, carl]);
    for (const field of [name(), screen.getByRole('combobox', { name: 'Area of the new list' })]) {
      expect(field.getAttribute('aria-required')).toBe('true');
      expect(within(field.parentElement as HTMLElement).getByText('*').className).toContain(
        'text-danger',
      );
    }
    expect(create().closest('form')?.textContent).toContain('*required');
  });

  it('sends the one area without a choice', async () => {
    setLanguage('en');
    const post = created();
    await page([annaBen, noAdmin]);
    expect(screen.queryByRole('combobox', { name: 'Area of the new list' })).toBeNull();
    fireEvent.change(name(), { target: { value: 'New' } });
    fireEvent.click(create());
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/command-lists', {
        body: { name: 'New', area_key: 'anna,ben', entries: [] },
      }),
    );
    await opened();
  });

  // The servers without a server admin have the empty key: it is sent, not
  // taken for a missing choice, and the list shows where it belongs.
  it('offers the servers without a server admin to the RCON admin', async () => {
    setLanguage('en');
    const post = created();
    await page([annaBen, noAdmin], 'rcon_admin', [{ ...list, area_key: '' }]);
    const row = screen.getByRole('row', { name: /Mods/ });
    expect(within(row).getAllByRole('cell')[1]?.textContent).toBe('No admin');
    const select = screen.getByRole('combobox', { name: 'Area of the new list' });
    expect(
      within(select)
        .getAllByRole('option')
        .map((o) => o.textContent),
    ).toEqual(['Choose an area …', 'anna + ben (Survival, Events)', 'No admin']);
    fireEvent.change(name(), { target: { value: 'New' } });
    expect((create() as HTMLButtonElement).disabled).toBe(true);
    const option = within(select).getByRole('option', { name: 'No admin' }) as HTMLOptionElement;
    fireEvent.change(select, { target: { value: option.value } });
    expect((select as HTMLSelectElement).selectedOptions[0]?.textContent).toBe('No admin');
    fireEvent.click(create());
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/command-lists', {
        body: { name: 'New', area_key: '', entries: [] },
      }),
    );
    await opened();
  });

  it('creates nothing without an area', async () => {
    setLanguage('en');
    const post = created();
    await page([noAdmin]);
    fireEvent.change(name(), { target: { value: 'New' } });
    expect((create() as HTMLButtonElement).disabled).toBe(true);
    expect(post).not.toHaveBeenCalled();
  });
});

// A list's name is plain text; the row's main action Edit opens its
// details, and an entry's remove sits in a fixed actions column (FB-24,
// D-300).
describe('list rows (FB-24)', () => {
  it('opens a list with Edit, not by its name', async () => {
    setLanguage('en');
    const { container } = await page([annaBen, carl]);
    expect(screen.queryByRole('button', { name: 'Mods' })).toBeNull();
    const row = screen.getByRole('row', { name: /Mods/ });
    const edit = within(row).getByRole('button', { name: 'Edit' });
    expect(edit.closest('td')?.className).toContain('w-44');
    expect(within(row).getAllByRole('button')).toHaveLength(1);
    fireEvent.click(edit);
    const panel = screen.getByRole('complementary', { name: 'Details of Mods' });
    const remove = within(panel).getByRole('button', { name: 'Remove kick' });
    expect(remove.closest('td')?.className).toContain('w-44');
    fireEvent.click(remove);
    expect(within(panel).queryByRole('button', { name: 'Remove kick' })).toBeNull();
    for (const b of container.querySelectorAll('button'))
      expect(b.className).not.toMatch(/underline|text-accent(?!-)/);
  });
});
