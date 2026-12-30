// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { serversKey } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { managedUsersKey } from '@/api/users';
import { areasKey, serverAdminsKey, zoneAssignmentsKey, zonesKey } from '@/api/zones';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { entryFor } from '@/nav';
import { ZonesPage } from './Zones';

const now = new Date().toISOString();
const session = {
  user: { id: 'root', pseudonym: 'boss', role: 'rcon_admin' },
  expires_at: now,
  must_change_password: false,
  ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: false },
};
const user = (id: string, pseudonym: string, role = 'member') => ({
  id,
  pseudonym,
  role,
  contacts: {},
  has_avatar: false,
  disabled: false,
  is_emergency: false,
  supporters_allowed: false,
  created_at: now,
  totp_enabled: false,
  email_set: false,
});
const server = (id: string, name: string) => ({ id, name });
const data = (more: [readonly unknown[], unknown][] = []): [readonly unknown[], unknown][] => [
  [sessionKey, session],
  [serversKey, [server('s1', 'pvp-1'), server('s2', 'pvp-2'), server('s3', 'lone')]],
  [managedUsersKey, [user('root', 'boss', 'rcon_admin'), user('a', 'anna'), user('b', 'ben')]],
  [
    serverAdminsKey,
    {
      version: '7',
      servers: [
        { server_id: 's1', admin_ids: ['a'] },
        { server_id: 's2', admin_ids: ['a'] },
      ],
    },
  ],
  [
    areasKey,
    [
      { key: 'a', admins: [{ id: 'a', pseudonym: 'anna' }], server_ids: ['s1', 's2'] },
      { key: '', admins: [], server_ids: ['s3'] },
    ],
  ],
  [
    zonesKey,
    [
      {
        id: 'z1',
        area_key: 'a',
        name: 'PvP',
        is_unassigned: false,
        say_prefix: '[PvP]',
        version: '1',
        server_ids: ['s1', 's2'],
      },
      {
        id: 'z0',
        area_key: 'a',
        name: '',
        is_unassigned: true,
        say_prefix: '',
        version: '1',
        server_ids: [],
      },
    ],
  ],
  [zoneAssignmentsKey, []],
  ...more,
];

const preview = {
  base_version: '7',
  effects: [{ zone_id: 'z1', kind: 'zone_split', text: 'Only pvp-1 gets admin ben.' }],
  decisions: [
    {
      zone_id: 'z1',
      kind: 'partial',
      options: ['copy', 'unassigned', 'assign_all'],
      default: 'copy',
    },
  ],
};

const ok = (data: unknown) => ({ data, response: new Response(null, { status: 200 }) });

async function alsoAssign(server: string, to: string) {
  const card = screen.getByRole('article', { name: server });
  fireEvent.keyDown(within(card).getByRole('button', { name: `Actions for ${server}` }), {
    key: 'Enter',
  });
  const sub = await screen.findByRole('menuitem', { name: 'Also assign to …' });
  fireEvent.keyDown(sub, { key: 'ArrowRight' });
  fireEvent.click(await screen.findByRole('menuitem', { name: to }));
}

describe('zones of the RCON admin (UI-026, D-132)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('shows a column per admin and one for servers without admin', async () => {
    setLanguage('en');
    await renderPage(ZonesPage, data());
    expect(screen.getByRole('heading', { name: 'Zones', level: 1 })).toBeTruthy();
    const anna = screen.getByRole('region', { name: 'anna' });
    expect(
      within(anna)
        .getAllByRole('article')
        .map((a) => a.getAttribute('aria-label')),
    ).toEqual(['pvp-1', 'pvp-2']);
    const none = screen.getByRole('region', { name: 'No admin' });
    expect(within(none).getByRole('article', { name: 'lone' })).toBeTruthy();
    // Nothing changed yet: no save.
    expect(screen.queryByRole('button', { name: 'Save changes' })).toBeNull();
  });

  it('saves a partial change only after the preview with the chosen decision (M-3, M-4)', async () => {
    setLanguage('en');
    const post = vi
      .spyOn(api, 'POST')
      .mockImplementation(((path: string) =>
        Promise.resolve(path === '/server-admins/preview' ? ok(preview) : ok({}))) as never);
    await renderPage(ZonesPage, data());
    await alsoAssign('pvp-1', 'ben');
    expect(screen.getByRole('status').textContent).toContain('1 unsaved change');
    // The card shows up in ben's column at once, locally.
    expect(
      within(screen.getByRole('region', { name: 'ben' })).getByRole('article', { name: 'pvp-1' }),
    ).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog', { name: 'Preview changes' });
    const zone = within(dialog).getByRole('region', { name: 'Zone PvP' });
    expect(zone.textContent).toContain('Only pvp-1 gets admin ben.');
    expect(within(zone).getByRole('radio', { name: /Copy as new zone/ })).toHaveProperty(
      'checked',
      true,
    );
    expect(post).toHaveBeenCalledWith('/server-admins/preview', {
      body: { servers: [{ server_id: 's1', admin_ids: ['a', 'b'] }] },
    });

    // Back stores nothing.
    fireEvent.click(within(dialog).getByRole('button', { name: 'Back' }));
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull());
    expect(post.mock.calls.map((c) => c[0])).not.toContain('/server-admins/apply');

    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    const again = await screen.findByRole('dialog', { name: 'Preview changes' });
    fireEvent.click(within(again).getByRole('radio', { name: /Put into Unassigned/ }));
    // Saving waits for the preview of the choice.
    const save = within(again).getByRole('button', { name: 'Save changes' });
    await waitFor(() => expect(save).toHaveProperty('disabled', false));
    fireEvent.click(save);
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/server-admins/apply', {
        params: { header: { 'If-Match': '"7"' } },
        body: {
          servers: [{ server_id: 's1', admin_ids: ['a', 'b'] }],
          decisions: [{ zone_id: 'z1', choice: 'unassigned' }],
        },
      }),
    );
  });

  // What a decision changes shows before saving: the panel is asked again
  // with the choice, and only the answer to the last one counts.
  it('names the withdrawn invitations of the chosen decision (M-4)', async () => {
    setLanguage('en');
    const withdrawn = (count: number) => ({
      ...preview,
      effects: [
        ...preview.effects,
        { kind: 'invites_withdrawn', text: 'english', params: { count } },
      ],
    });
    let late: (answer: unknown) => void = () => undefined;
    const post = vi.spyOn(api, 'POST').mockImplementation(((
      path: string,
      init: { body: { decisions?: { choice: string }[] } },
    ) => {
      if (path !== '/server-admins/preview') return Promise.resolve(ok({}));
      const choice = init.body.decisions?.[0]?.choice;
      if (choice === 'unassigned') return new Promise((r) => (late = r));
      return Promise.resolve(ok(choice === 'assign_all' ? withdrawn(2) : preview));
    }) as never);
    await renderPage(ZonesPage, data());
    await alsoAssign('pvp-1', 'ben');
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog', { name: 'Preview changes' });
    expect(dialog.textContent).not.toContain('withdrawn');
    const save = () => within(dialog).getByRole('button', { name: 'Save changes' });

    fireEvent.click(within(dialog).getByRole('radio', { name: /Put into Unassigned/ }));
    expect(save()).toHaveProperty('disabled', true);
    fireEvent.click(within(dialog).getByRole('radio', { name: /Assign to all servers/ }));
    await waitFor(() => expect(dialog.textContent).toContain('2 open invitations are withdrawn'));
    expect(post).toHaveBeenCalledWith('/server-admins/preview', {
      body: {
        servers: [{ server_id: 's1', admin_ids: ['a', 'b'] }],
        decisions: [{ zone_id: 'z1', choice: 'assign_all' }],
      },
    });
    late(ok(withdrawn(9)));
    await waitFor(() => expect(save()).toHaveProperty('disabled', false));
    expect(dialog.textContent).toContain('2 open invitations are withdrawn');
    expect(within(dialog).getByRole('radio', { name: /Assign to all servers/ })).toHaveProperty(
      'checked',
      true,
    );
  });

  it('keeps the changes and tells about a conflict (409)', async () => {
    setLanguage('en');
    vi.spyOn(api, 'POST').mockImplementation(((path: string) =>
      Promise.resolve(
        path === '/server-admins/preview'
          ? ok(preview)
          : {
              error: { title: 'Conflict', status: 409, reason: 'conflict' },
              response: new Response(null, { status: 409 }),
            },
      )) as never);
    await renderPage(ZonesPage, data());
    await alsoAssign('pvp-1', 'ben');
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog', { name: 'Preview changes' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Save changes' }));
    expect((await within(dialog).findByRole('alert')).textContent).toContain(
      'changed this meanwhile',
    );
  });

  it('opens the one invite dialog (UI-028)', async () => {
    setLanguage('en');
    await renderPage(ZonesPage, data());
    fireEvent.click(screen.getByRole('button', { name: 'Invite' }));
    expect(await screen.findByRole('dialog', { name: 'Invite or assign' })).toBeTruthy();
  });

  it('has no text outside the language files (NFR-007)', async () => {
    setLanguage('xx');
    const { container } = await renderPage(ZonesPage, data());
    const names = /^(aria-label=)?(pvp-1|pvp-2|lone|anna|ben|\+anna|\+ben)$/;
    expect(unmarked(container).filter((s) => !names.test(s))).toEqual([]);
    setLanguage('en');
  });
});

describe('zones of an area (UI-026)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('moves a server to another zone after showing the effects (M-5)', async () => {
    setLanguage('en');
    const post = vi
      .spyOn(api, 'POST')
      .mockResolvedValue(
        ok({ effects: [{ kind: 'access_lost', text: 'kai loses pvp-1.' }] }) as never,
      );
    await renderPage(ZonesPage, data());
    fireEvent.click(screen.getByRole('tab', { name: 'Zones by area' }));
    const card = await screen.findByRole('article', { name: 'pvp-1' });
    fireEvent.keyDown(within(card).getByRole('button', { name: 'Actions for pvp-1' }), {
      key: 'Enter',
    });
    fireEvent.keyDown(await screen.findByRole('menuitem', { name: 'Move to …' }), {
      key: 'ArrowRight',
    });
    fireEvent.click(await screen.findByRole('menuitem', { name: 'Unassigned' }));
    const dialog = await screen.findByRole('dialog', { name: 'Move to zone Unassigned?' });
    expect(dialog.textContent).toContain('kai loses pvp-1.');
    expect(post).toHaveBeenCalledWith('/zones/{id}/servers', {
      params: { path: { id: 'z0' } },
      body: { server_ids: ['s1'], dry_run: true },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Move' }));
    await waitFor(() =>
      expect(post).toHaveBeenLastCalledWith('/zones/{id}/servers', {
        params: { path: { id: 'z0' } },
        body: { server_ids: ['s1'] },
      }),
    );
  });
});

// The name of a zone is required: a red * and aria-required, the form
// explains the * (FB-14).
describe('zone form (FB-14)', () => {
  it('marks the name as required', async () => {
    setLanguage('en');
    await renderPage(ZonesPage, data());
    fireEvent.click(screen.getByRole('tab', { name: 'Zones by area' }));
    fireEvent.click(await screen.findByRole('button', { name: 'New zone' }));
    const dialog = await screen.findByRole('dialog', { name: 'New zone' });
    const name = within(dialog).getByRole('textbox', { name: 'Name' });
    expect(name.getAttribute('aria-required')).toBe('true');
    expect(within(name.parentElement as HTMLElement).getByText('*').className).toContain(
      'text-danger',
    );
    expect(dialog.textContent).toContain('*required');
  });
});

describe('the old model is gone (UI-028)', () => {
  it('no page of the groups is left, the zones page is in the navigation', () => {
    expect(entryFor('/admin/groups')).toBeUndefined();
    expect(entryFor('/user-groups')).toBeUndefined();
    expect(entryFor('/admin/zones')?.key).toBe('zones');
  });
});

describe('zones on a phone (UI-012)', () => {
  afterEach(() => {
    vi.unstubAllGlobals();
    vi.restoreAllMocks();
  });
  const open = async () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: true,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    setLanguage('en');
    await renderPage(ZonesPage, data());
  };

  it('invites, creates, renames and deletes as on the desktop', async () => {
    await open();
    expect(screen.queryByText('Read-only on a phone')).toBeNull();
    expect(screen.getByRole('button', { name: 'Invite' })).toBeTruthy();
    fireEvent.click(screen.getByRole('tab', { name: 'Zones by area' }));
    fireEvent.click(await screen.findByRole('button', { name: 'New zone' }));
    const dialog = await screen.findByRole('dialog', { name: 'New zone' });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Cancel' }));
    fireEvent.keyDown(screen.getByRole('button', { name: 'Zone PvP settings' }), { key: 'Enter' });
    const items = await screen.findAllByRole('menuitem');
    expect(items.map((i) => i.textContent)).toEqual([
      'Rename and say prefix',
      'Invite to this zone',
      'Delete zone',
    ]);
  });

  it('changes the admins of a server and asks for the preview before saving', async () => {
    await open();
    const post = vi.spyOn(api, 'POST').mockResolvedValue(ok(preview) as never);
    await alsoAssign('pvp-1', 'ben');
    fireEvent.click(await screen.findByRole('button', { name: 'Save changes' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/server-admins/preview', expect.anything()),
    );
    expect((await screen.findByRole('dialog')).textContent).toContain('Only pvp-1 gets admin ben.');
  });
});

// The menu of a zone (FB-24, D-302): its items in a "···" menu, Delete as
// danger and only after the question.
describe('zone menu (FB-24)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('marks Delete as danger and asks before it deletes', async () => {
    setLanguage('en');
    const del = vi.spyOn(api, 'DELETE');
    await renderPage(ZonesPage, data());
    fireEvent.click(screen.getByRole('tab', { name: 'Zones by area' }));
    const trigger = await screen.findByRole('button', { name: 'Zone PvP settings' });
    expect(trigger.textContent).toBe('···');
    fireEvent.keyDown(trigger, { key: 'Enter' });
    const items = await screen.findAllByRole('menuitem');
    expect(items.map((i) => i.textContent)).toEqual([
      'Rename and say prefix',
      'Invite to this zone',
      'Delete zone',
    ]);
    expect(items[2]?.className).toContain('text-danger');
    expect(items[0]?.className).not.toContain('text-danger');
    fireEvent.click(items[2] as HTMLElement);
    expect(await screen.findByRole('dialog', { name: 'Delete zone PvP?' })).toBeTruthy();
    expect(del).not.toHaveBeenCalled();
  });
});
