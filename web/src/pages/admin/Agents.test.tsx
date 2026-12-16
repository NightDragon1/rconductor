// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { agentsKey } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { renderPage, setLanguage } from '@/test/render';
import { AgentsPage } from './Agents';

const clipboard = vi.hoisted(() => ({ copyText: vi.fn() }));
vi.mock('@/lib/clipboard', () => clipboard);

const now = new Date().toISOString();
const fingerprint = 'SHA256:0123456789abcdefghijklmnopqrstuvwxyzABCDEFG';
const agent = (id: string, name: string, status: string, extra: object = {}) => ({
  id,
  name,
  fingerprint: `${fingerprint}-${id}`,
  status,
  version: '1.2.0 (build 7)',
  capabilities: [],
  connected: status === 'active',
  created_at: now,
  last_seen_at: now,
  ...extra,
});
const agents = [
  agent('a1', 'host-1', 'active', { display_name: 'Rack 1' }),
  agent('a2', 'host-new', 'pending'),
  agent('a3', 'host-old', 'revoked'),
];
const data = () =>
  [
    [sessionKey, { user: { id: 'u0', pseudonym: 'boss', role: 'rcon_admin' }, expires_at: now }],
    [agentsKey, agents],
    [['settings'], { values: {}, etag: '' }],
  ] as [readonly unknown[], unknown][];

const row = (name: string) => screen.getByRole('row', { name: new RegExp(name) });
const key = (k: string) => fireEvent.keyDown(document.activeElement ?? document.body, { key: k });
async function menu(name: string) {
  within(row(name)).getByRole('button', { name: 'More actions' }).focus();
  key('Enter');
  await screen.findByRole('menu');
  return screen.getAllByRole('menuitem');
}

afterEach(() => vi.restoreAllMocks());

// FB-24: in a row only the main action is a button, everything else is in
// the row menu; the cells of short values do not wrap.
describe('agents table', () => {
  it('shows only Approve as a button, and only for a waiting agent', async () => {
    setLanguage('en');
    await renderPage(AgentsPage, data());
    const buttons = (name: string) =>
      within(row(name))
        .getAllByRole('button')
        .map((b) => b.getAttribute('aria-label') ?? b.textContent);
    expect(buttons('host-new')).toEqual(['Approve', 'More actions']);
    expect(buttons('host-1')).toEqual(['More actions']);
    expect(buttons('host-old')).toEqual(['More actions']);
    const approve = within(row('host-new')).getByRole('button', { name: 'Approve' });
    expect(approve.className).toContain('bg-accent');
  });

  it('puts display name, fingerprint and revoke into the menu', async () => {
    setLanguage('en');
    await renderPage(AgentsPage, data());
    const items = await menu('host-1');
    expect(items.map((i) => i.textContent)).toEqual([
      'Set display name',
      'Copy fingerprint',
      'Revoke',
    ]);
    expect(items[2]?.className).toContain('text-danger');
    key('Escape');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    expect((await menu('host-new')).map((i) => i.textContent)).toEqual([
      'Set display name',
      'Copy fingerprint',
      'Reject',
    ]);
    key('Escape');
    await waitFor(() => expect(screen.queryByRole('menu')).toBeNull());
    expect((await menu('host-old')).map((i) => i.textContent)).toEqual(['Copy fingerprint']);
  });

  it('asks before it revokes, as before', async () => {
    setLanguage('en');
    const del = vi.spyOn(api, 'DELETE').mockResolvedValue({
      data: undefined,
      response: new Response(null, { status: 204 }),
    } as never);
    await renderPage(AgentsPage, data());
    const items = await menu('host-1');
    await waitFor(() => expect(document.activeElement).toBe(items[0]));
    key('ArrowDown');
    await waitFor(() => expect(document.activeElement).toBe(items[1]));
    key('ArrowDown');
    await waitFor(() => expect(document.activeElement).toBe(items[2]));
    key('Enter');
    const dialog = await screen.findByRole('dialog');
    expect(dialog.textContent).toContain('Revoke host-1?');
    expect(del).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Revoke' }));
    await waitFor(() =>
      expect(del).toHaveBeenCalledWith('/agents/{id}', { params: { path: { id: 'a1' } } }),
    );
  });

  it('copies the full fingerprint', async () => {
    setLanguage('en');
    clipboard.copyText.mockResolvedValue('copied');
    await renderPage(AgentsPage, data());
    const items = await menu('host-1');
    await waitFor(() => expect(document.activeElement).toBe(items[0]));
    key('ArrowDown');
    await waitFor(() => expect(document.activeElement).toBe(items[1]));
    key('Enter');
    await waitFor(() =>
      expect(clipboard.copyText).toHaveBeenCalledWith(`${fingerprint}-a1`, expect.anything()),
    );
    expect((await screen.findByRole('status')).textContent).toBe('Fingerprint of host-1 copied.');
  });

  it('keeps name, version and last seen on one line and shortens the fingerprint', async () => {
    setLanguage('en');
    await renderPage(AgentsPage, data());
    const headers = screen.getAllByRole('columnheader').map((h) => h.textContent);
    const cell = (name: string, header: string) =>
      within(row(name)).getAllByRole('cell')[headers.indexOf(header)] as HTMLElement;
    for (const header of ['Name', 'Version', 'Last seen']) {
      expect(cell('host-1', header).className).toContain('whitespace-nowrap');
    }
    const fp = within(cell('host-1', 'Fingerprint')).getByTitle(`${fingerprint}-a1`);
    expect(fp.className).toContain('truncate');
    expect(fp.className).not.toContain('wrap-anywhere');
  });

  it('shows a dash for a missing display name', async () => {
    setLanguage('en');
    await renderPage(AgentsPage, data());
    const headers = screen.getAllByRole('columnheader').map((h) => h.textContent);
    const display = (name: string) =>
      within(row(name)).getAllByRole('cell')[headers.indexOf('Display name')]?.textContent;
    expect(display('host-1')).toBe('Rack 1');
    expect(display('host-new')).toBe('–');
  });
});
