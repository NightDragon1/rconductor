// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { adminNav, shown, type Role } from '@/nav';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { BackupsPage } from './Backups';

const kinds = ['auto', 'manual', 'pre_migrate'] as const;
const backup = (i: number) => ({
  name: `panel-${i}.db`,
  kind: kinds[i],
  created_at: '2026-12-29T10:00:00Z',
  size: 18_400_000,
});

const reply = (status: number, body?: unknown) =>
  Promise.resolve({
    data: status < 400 ? body : undefined,
    error: status < 400 ? undefined : body,
    response: new Response(null, { status }),
  }) as never;

function mock(items = [0, 1, 2].map(backup)) {
  return vi.spyOn(api, 'GET').mockImplementation(((path: string) => {
    if (path === '/backups') return reply(200, { items });
    if (path === '/settings')
      return reply(200, { 'backup.interval': '24h0m0s', 'backup.keep_auto': 7 });
    if (path === '/backups/{name}/file') return reply(200, new Blob(['x']));
    throw new Error(`unexpected GET ${path}`);
  }) as never);
}

afterEach(() => {
  vi.restoreAllMocks();
});

describe('backups (NFR-022)', () => {
  it('is arranged as in the design', async () => {
    setLanguage('en');
    mock();
    await renderPage(BackupsPage);
    const rows = await screen.findAllByTestId('backup');
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Backups');
    expect(screen.getAllByRole('columnheader').map((h) => h.textContent)).toEqual([
      'Time',
      'Kind',
      'Size',
      'Actions',
    ]);
    expect(rows.map((r) => within(r).getAllByRole('cell')[1]?.textContent)).toEqual([
      'Automatic',
      'Manual',
      'Before update',
    ]);
    expect(within(rows[0] as HTMLElement).getByText('18.4 MB')).toBeTruthy();
    expect(
      within(rows[0] as HTMLElement)
        .getAllByRole('button')
        .map((b) => b.textContent),
    ).toEqual(['Download', 'Delete']);
    expect(
      await screen.findByText(
        /Automatic backups run every 24 hours, the last 7 are kept\..*including password hashes\./,
      ),
    ).toBeTruthy();
  });

  it('sits between the settings and the system log, for the RCON admin only', () => {
    const menu = (role: Role) =>
      adminNav
        .filter((e) => shown(e, role, { supportersEnabled: true, supportersAllowed: true }))
        .map((e) => e.key);
    expect(menu('rcon_admin').slice(-3)).toEqual(['settings', 'backups', 'systemLog']);
    for (const role of ['server_admin', 'moderator', 'member'] as const)
      expect(menu(role)).not.toContain('backups');
  });

  it('writes a backup and shows why one failed', async () => {
    setLanguage('en');
    const get = mock();
    const post = vi
      .spyOn(api, 'POST')
      .mockReturnValueOnce(reply(201, backup(1)))
      .mockReturnValueOnce(
        reply(409, { title: 'Conflict', status: 409, reason: 'conflict', code: 'backup.running' }),
      );
    await renderPage(BackupsPage);
    await screen.findAllByTestId('backup');
    const lists = () => get.mock.calls.filter((c) => (c[0] as string) === '/backups').length;
    expect(lists()).toBe(1);
    fireEvent.click(screen.getByRole('button', { name: 'Back up now' }));
    await screen.findByRole('status');
    expect(post).toHaveBeenCalledWith('/backups');
    await waitFor(() => expect(lists()).toBe(2));
    fireEvent.click(await screen.findByRole('button', { name: 'Back up now' }));
    expect((await screen.findByRole('alert')).textContent).toBe('A backup is running already.');
  });

  it('downloads the file of the row', async () => {
    setLanguage('en');
    const get = mock();
    URL.createObjectURL = () => 'blob:x';
    URL.revokeObjectURL = () => undefined;
    const saved: string[] = [];
    vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (
      this: HTMLAnchorElement,
    ) {
      saved.push(this.download);
    });
    await renderPage(BackupsPage);
    const rows = await screen.findAllByTestId('backup');
    fireEvent.click(within(rows[1] as HTMLElement).getByRole('button', { name: /download/i }));
    await waitFor(() => expect(saved).toEqual(['panel-1.db']));
    expect(get).toHaveBeenCalledWith(
      '/backups/{name}/file',
      expect.objectContaining({ params: { path: { name: 'panel-1.db' } } }),
    );
  });

  it('deletes only after the confirmation', async () => {
    setLanguage('en');
    mock();
    const del = vi.spyOn(api, 'DELETE').mockReturnValue(reply(204));
    await renderPage(BackupsPage);
    const rows = await screen.findAllByTestId('backup');
    fireEvent.click(within(rows[1] as HTMLElement).getByRole('button', { name: /delete/i }));
    const dialog = await screen.findByRole('dialog');
    expect(del).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
    await waitFor(() =>
      expect(del).toHaveBeenCalledWith('/backups/{name}', {
        params: { path: { name: 'panel-1.db' } },
      }),
    );
  });

  it('has no fixed texts', async () => {
    setLanguage('xx');
    mock([backup(0)]);
    const { container } = await renderPage(BackupsPage);
    await screen.findAllByTestId('backup');
    const row = screen.getByTestId('backup');
    row.querySelector('td')?.remove(); // the time is no text of the interface
    expect(unmarked(container)).toEqual([]);
  });
});
