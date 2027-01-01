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
      '',
      'Time',
      'Kind',
      'Size',
      'Actions',
    ]);
    expect(rows.map((r) => within(r).getAllByRole('cell')[2]?.textContent)).toEqual([
      'Automatic',
      'Manual',
      'Before update',
    ]);
    expect(within(rows[0] as HTMLElement).getByText('18.4 MB')).toBeTruthy();
    expect(
      within(rows[0] as HTMLElement)
        .getAllByRole('button')
        .map((b) => [b.title, b.getAttribute('aria-label')?.replace(/ of .*/, ''), b.textContent]),
    ).toEqual([
      ['Download', 'Download the backup', ''],
      ['Delete', 'Delete the backup', ''],
    ]);
    expect(
      await screen.findByText(
        /Automatic backups run every 24 hours, number kept: 7\..*including password hashes\. Keep the master key separately\./,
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

  it('says what a backup holds, what not and where it is (FB-2)', async () => {
    setLanguage('en');
    mock();
    await renderPage(BackupsPage);
    const facts = await screen.findByTestId('backup-facts');
    const terms = within(facts).getAllByRole('term');
    const said = within(facts).getAllByRole('definition');
    expect(terms.map((e) => e.textContent)).toEqual(['Included', 'Not included', 'Location']);
    for (const word of [
      'users',
      'servers',
      'zones',
      'rights',
      'command lists',
      'settings',
      'audit log',
    ])
      expect(said[0]?.textContent).toContain(word);
    for (const word of ['/secrets', 'master key', 'agent port', '/data/profiles', 'saves'])
      expect(said[1]?.textContent).toContain(word);
    for (const word of ['/backups', 'RCD_BACKUP_DIR', 'same host'])
      expect(said[2]?.textContent).toContain(word);
  });

  it('has no fixed texts', async () => {
    setLanguage('xx');
    mock([backup(0)]);
    const { container } = await renderPage(BackupsPage);
    await screen.findAllByTestId('backup');
    const row = screen.getByTestId('backup');
    row.querySelectorAll('td')[1]?.remove(); // the time is no text of the interface
    expect(unmarked(container)).toEqual([]);
  });
});

// Five backups: three automatic, two manual, none before an update.
const five = (['auto', 'manual', 'auto', 'manual', 'auto'] as const).map((kind, i) => ({
  name: `b${i}.db`,
  kind,
  created_at: `2026-12-2${9 - i}T10:00:00Z`,
  size: 1_000_000,
}));

describe('several backups at once (FB-1, NFR-022)', () => {
  const box = (name: RegExp) => screen.getByRole<HTMLInputElement>('checkbox', { name });
  const all = () => box(/^Select all$/);
  const row = (i: number) => within(screen.getAllByTestId('backup')[i] as HTMLElement);
  const tick = (i: number) => fireEvent.click(row(i).getByRole('checkbox'));
  const ticked = () =>
    screen
      .getAllByTestId('backup')
      .map((r) => within(r).getByRole<HTMLInputElement>('checkbox').checked);
  const filter = (name: RegExp) =>
    within(screen.getByRole('group', { name: 'Filter by kind' })).getByRole('button', { name });
  const bar = () => screen.queryByRole('toolbar', { name: 'Mass actions' });
  const ask = async () => {
    fireEvent.click(within(bar() as HTMLElement).getByRole('button', { name: 'Delete' }));
    return screen.findByRole('dialog');
  };
  const confirm = (dialog: HTMLElement) =>
    fireEvent.click(within(dialog).getByRole('button', { name: 'Delete' }));
  const names = (del: { mock: { calls: unknown[][] } }) =>
    del.mock.calls.map((c) => (c[1] as { params: { path: { name: string } } }).params.path.name);

  // show renders the page over a list that loses what is deleted.
  async function show(answer: (name: string) => unknown = () => reply(204)) {
    setLanguage('en');
    let items = [...five];
    vi.spyOn(api, 'GET').mockImplementation(((path: string) =>
      reply(200, path === '/backups' ? { items } : {})) as never);
    const del = vi.spyOn(api, 'DELETE').mockImplementation((async (
      _: string,
      o: { params: { path: { name: string } } },
    ) => {
      const r = (await answer(o.params.path.name)) as { error?: unknown };
      if (!r.error) items = items.filter((b) => b.name !== o.params.path.name);
      return r;
    }) as never);
    await renderPage(BackupsPage);
    await screen.findAllByTestId('backup');
    return del;
  }

  it('filters by kind and tells how many there are', async () => {
    await show();
    const group = screen.getByRole('group', { name: 'Filter by kind' });
    expect(
      within(group)
        .getAllByRole('button')
        .map((b) => [b.textContent, b.getAttribute('aria-pressed')]),
    ).toEqual([
      ['All 5', 'true'],
      ['Automatic 3', 'false'],
      ['Manual 2', 'false'],
      ['Before update 0', 'false'],
    ]);
    fireEvent.click(filter(/^Manual/));
    expect(screen.getAllByTestId('backup')).toHaveLength(2);
    expect(filter(/^Manual/).getAttribute('aria-pressed')).toBe('true');
    fireEvent.click(filter(/^Before update/));
    expect(screen.queryAllByTestId('backup')).toHaveLength(0);
    expect(screen.getByText('No backups of this kind.')).toBeTruthy();
  });

  it('the box in the head takes the filtered rows and shows a part', async () => {
    await show();
    expect(bar()).toBeNull();
    tick(1);
    expect(all().indeterminate).toBe(true);
    expect(all().checked).toBe(false);
    expect(bar()?.textContent).toContain('1 selected');
    fireEvent.click(filter(/^Automatic/));
    expect(bar()).toBeNull();
    fireEvent.click(all());
    expect(ticked()).toEqual([true, true, true]);
    expect(all().checked).toBe(true);
    expect(all().indeterminate).toBe(false);
    expect(bar()?.textContent).toContain('3 selected');
    fireEvent.click(all());
    expect(ticked()).toEqual([false, false, false]);
  });

  it('a change of the filter drops the selection', async () => {
    await show();
    fireEvent.click(all());
    fireEvent.click(filter(/^Manual/));
    expect(ticked()).toEqual([false, false]);
    fireEvent.click(filter(/^All/));
    expect(ticked()).toEqual([false, false, false, false, false]);
  });

  it('deletes the chosen ones one after another, after one question', async () => {
    const waiting: (() => void)[] = [];
    const del = await show(
      () => new Promise((done) => waiting.push(() => done(reply(204) as unknown))),
    );
    tick(0);
    tick(1);
    tick(2);
    const dialog = await ask();
    expect(dialog.textContent).toContain('Delete 3 backups? This cannot be undone.');
    expect(dialog.textContent).toContain('Automatic: 2, Manual: 1');
    expect(dialog.textContent).not.toContain('all backups');
    expect(del).not.toHaveBeenCalled();
    confirm(dialog);
    for (const n of [1, 2, 3]) {
      await waitFor(() => expect(waiting).toHaveLength(n));
      expect(names(del)).toEqual(['b0.db', 'b1.db', 'b2.db'].slice(0, n));
      // What runs is not changed under way.
      expect(filter(/^Manual/)).toHaveProperty('disabled', true);
      expect(all().disabled).toBe(true);
      waiting[n - 1]?.();
    }
    expect((await screen.findByRole('status')).textContent).toBe('3 backups deleted.');
    await waitFor(() => expect(screen.getAllByTestId('backup')).toHaveLength(2));
    expect(bar()).toBeNull();
  });

  it('nothing is deleted without the yes', async () => {
    const del = await show();
    tick(0);
    fireEvent.click(within(await ask()).getByRole('button', { name: 'Cancel' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(del).not.toHaveBeenCalled();
    expect(bar()?.textContent).toContain('1 selected');
  });

  it('says so when the selection is every backup there is', async () => {
    await show();
    fireEvent.click(all());
    expect((await ask()).textContent).toContain('These are all backups there are.');
  });

  it('goes on after a failure, names it and keeps it chosen', async () => {
    const del = await show((name) =>
      name === 'b1.db'
        ? reply(409, {
            title: 'Conflict',
            status: 409,
            reason: 'conflict',
            code: 'backup.running',
          })
        : reply(204),
    );
    tick(0);
    tick(1);
    tick(2);
    confirm(await ask());
    const said = (await screen.findByRole('alert')).textContent;
    expect(names(del)).toEqual(['b0.db', 'b1.db', 'b2.db']);
    expect(said).toContain('Deleted: 2 of 3.');
    expect(said).toContain('28 Dec 2026');
    expect(said).not.toContain('29 Dec 2026');
    expect(said).toContain('A backup is running already.');
    await waitFor(() => expect(ticked()).toEqual([true, false, false]));
    expect(bar()?.textContent).toContain('1 selected');
  });
});
