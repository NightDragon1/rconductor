// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { serversKey } from '@/api/servers';
import { sessionKey } from '@/api/session';
import { invitesKey, managedUsersKey } from '@/api/users';
import { areasKey, zoneAssignmentsKey } from '@/api/zones';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { api } from '@/api/client';
import { formatDateTime } from '@/lib/datetime';
import { UsersPage } from './Users';

// menuItem opens the "More actions" menu of a row by the keyboard and
// picks an item (FB-24).
async function menuItem(row: HTMLElement, name: string) {
  fireEvent.keyDown(within(row).getByRole('button', { name: 'More actions' }), { key: 'Enter' });
  const item = await screen.findByRole('menuitem', { name });
  fireEvent.click(item);
  return item;
}

const now = new Date().toISOString();
const later = new Date(Date.now() + 3600_000).toISOString();
const users = [
  {
    id: 'u1',
    pseudonym: 'nyx',
    role: 'member',
    contacts: { telegram: '@nyx' },
    first_name: 'Nyx N',
    has_avatar: false,
    disabled: false,
    is_emergency: false,
    supporters_allowed: true,
    created_at: now,
    last_login_at: now,
  },
  {
    id: 'u2',
    pseudonym: 'kiwi',
    role: 'member',
    contacts: {},
    has_avatar: false,
    disabled: true,
    is_emergency: false,
    supporters_allowed: false,
    created_at: now,
  },
];
// nyx moderates the zone mods, kiwi supports there (ROLE-014).
const assignment = (id: string, user: string, role: string) => ({
  id,
  user_id: user,
  zone_id: 'z1',
  zone_name: 'mods',
  role,
  command_list_id: 'l1',
  may_manage_supporters: false,
  status: 'active',
  assigned_by: 'a',
  created_at: now,
  version: '1',
});
const assignments = [assignment('a1', 'u1', 'moderator'), assignment('a2', 'u2', 'supporter')];

const session = {
  user: { id: 'a', pseudonym: 'boss', role: 'rcon_admin' },
  expires_at: now,
  must_change_password: false,
  ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: false },
};

describe('users page on a phone (UI-012, candidate 26)', () => {
  afterEach(() => vi.unstubAllGlobals());
  const open = async (name: string) => {
    vi.stubGlobal('matchMedia', () => ({
      matches: true,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    Element.prototype.scrollIntoView = () => undefined;
    setLanguage('en');
    await renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, users],
      [
        invitesKey,
        [{ id: 'i1', created_by: 'a', role: 'supporter', created_at: now, expires_at: later }],
      ],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
    fireEvent.click(screen.getByRole('button', { name }));
  };
  const names = () => screen.getAllByRole('button').map((b) => b.textContent);

  it('offers cards with the actions of the desktop, without mass actions', async () => {
    await open('nyx');
    expect(screen.queryAllByRole('table')).toHaveLength(0);
    expect(screen.queryAllByRole('checkbox', { name: /Select/ })).toHaveLength(0);
    expect(screen.queryByText('Read-only on a phone')).toBeNull();
    for (const name of ['Invite or assign', 'Reset password', 'Remove …', 'End sessions'])
      expect(names()).toContain(name);
    fireEvent.click(screen.getByRole('button', { name: 'End sessions' }));
    expect(screen.getByRole('dialog').textContent).toContain('End the sessions of nyx?');
    fireEvent.click(screen.getByRole('button', { name: 'Cancel' }));
    fireEvent.click(screen.getByRole('switch', { name: 'Locked' }));
    expect(screen.getByRole('dialog').textContent).toContain('Lock nyx?');
  });

  it('withdraws an invitation on its card after asking', async () => {
    await open('nyx');
    const del = vi
      .spyOn(api, 'DELETE')
      .mockResolvedValue({ data: {}, response: new Response(null, { status: 200 }) } as never);
    fireEvent.click(screen.getByRole('button', { name: 'Withdraw' }));
    expect(del).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Withdraw' }));
    await waitFor(() =>
      expect(del).toHaveBeenCalledWith('/invites/{id}', { params: { path: { id: 'i1' } } }),
    );
    del.mockRestore();
  });

  it('unlocks behind a dialog', async () => {
    await open('kiwi');
    expect(names()).toContain('End sessions');
    fireEvent.click(screen.getByRole('switch', { name: 'Locked' }));
    expect(screen.getByRole('dialog').textContent).toContain('Unlock kiwi?');
  });
});

describe('users page', () => {
  it('has no text outside the language files (NFR-007)', async () => {
    setLanguage('xx');
    const { container } = await renderPage(UsersPage, [
      [
        sessionKey,
        {
          user: { id: 'a', pseudonym: 'boss', role: 'rcon_admin' },
          expires_at: now,
          must_change_password: false,
          ui: { shortcuts_enabled: false, supporters_enabled: true, supporters_allowed: false },
        },
      ],
      [managedUsersKey, users],
      [
        invitesKey,
        [{ id: 'i1', created_by: 'a', role: 'supporter', created_at: now, expires_at: later }],
      ],
      [serversKey, [{ id: 's1', name: 'mc', groups: [], status: 'connected', status_since: now }]],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
    fireEvent.click(screen.getByRole('checkbox', { name: /nyx/ }));
    fireEvent.click(screen.getByRole('button', { name: /nyx/ }));
    // Data, not texts: pseudonyms, initials, names and contacts.
    const data = /^(nyx|kiwi|NY|KI|mods|mc|Nyx N|telegram|@nyx|···|aria-label=.*|title=.*)$/;
    expect(unmarked(container).filter((s) => !data.test(s))).toEqual([]);
  });
});

// The role of a member is the highest he has somewhere, his scope the
// servers he administers and the zones he is assigned to (ROLE-011, Design
// 9.6); the role filter goes by it.
describe('role and scope of members (ROLE-011)', () => {
  afterEach(() => vi.unstubAllGlobals());
  const dead = '01a1b140-97ff-7839-a109-32e7e13cc60d';
  const admin = { ...users[0], id: 'u3', pseudonym: 'sadm' };
  const render = async () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    setLanguage('en');
    await renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, [...users, admin]],
      [invitesKey, []],
      [
        serversKey,
        [
          { id: 's1', name: 'Alpha' },
          { id: 's3', name: 'MC GTNH 2.9.0' },
        ],
      ],
      [
        areasKey,
        [{ key: 'u3', admins: [{ id: 'u3', pseudonym: 'sadm' }], server_ids: ['s1', dead, 's3'] }],
      ],
      [zoneAssignmentsKey, assignments],
    ]);
  };
  const row = (name: string) =>
    screen.getByRole('button', { name: `Edit ${name}` }).closest('tr') as HTMLElement;

  it('shows the highest role and the scope; no ID of an unknown server (O1)', async () => {
    await render();
    expect(row('sadm').textContent).toContain('Server admin');
    expect(row('sadm').textContent).toContain('Alpha, unknown server, MC GTNH 2.9.0');
    expect(row('nyx').textContent).toContain('Moderator');
    expect(row('nyx').textContent).toContain('mods');
    expect(row('kiwi').textContent).toContain('Supporter');
    expect(document.body.textContent).not.toContain(dead);
  });

  it('filters by that role', async () => {
    await render();
    fireEvent.change(screen.getByRole('combobox', { name: 'Filter by role' }), {
      target: { value: 'supporter' },
    });
    expect(screen.queryByRole('button', { name: 'Edit nyx' })).toBeNull();
    expect(screen.queryByRole('button', { name: 'Edit sadm' })).toBeNull();
    expect(screen.getByRole('button', { name: 'Edit kiwi' })).toBeTruthy();
  });
});

// Open invitations stand in the list from the moment they are made (UI-008):
// role, age, expiry and, for the RCON admin, who made them; withdrawing one
// asks first (Design 6.1).
describe('open invitations in the user list (UI-008)', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
  const earlier = new Date(Date.now() - 7200_000).toISOString();
  const invites = [
    { id: 'i1', created_by: 'a', role: 'supporter', created_at: earlier, expires_at: later },
    { id: 'i2', created_by: 'u1', role: 'supporter', created_at: earlier, expires_at: earlier },
  ];
  const render = (who = session.user) =>
    renderPage(UsersPage, [
      [sessionKey, { ...session, user: who }],
      [managedUsersKey, users],
      [invitesKey, invites],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
  const rows = () => screen.getAllByTestId('invite') as [HTMLElement, HTMLElement];

  it('shows status, role, age, expiry and the inviter', async () => {
    setLanguage('en');
    await render();
    const [own, other] = rows();
    expect(own.textContent).toContain('Invitation open');
    expect(own.textContent).toContain('Supporter');
    expect(own.textContent).toContain('Created 2 h ago');
    expect(own.textContent).toContain('expires in');
    expect(own.textContent).not.toContain('Invited by');
    expect(other.textContent).toContain('expired');
    expect(other.textContent).toContain('Invited by nyx');
  });

  it('withdraws only after the question', async () => {
    setLanguage('en');
    const del = vi.spyOn(api, 'DELETE').mockResolvedValue({
      data: undefined,
      response: new Response(null, { status: 204 }),
    } as never);
    await render();
    await menuItem(rows()[0], 'Withdraw');
    expect(screen.getByRole('dialog').textContent).toContain('Withdraw the invitation?');
    expect(del).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Withdraw' }));
    await waitFor(() => expect(del).toHaveBeenCalledOnce());
  });

  // R2: an invitation of a moderator waits for an admin of the area, never
  // its creator (ROLE-014, ROLE-015); the backend decides.
  it('an admin approves an invitation waiting for approval', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: {},
      response: new Response('{}', { status: 200 }),
    } as never);
    await renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, users],
      [invitesKey, [{ ...invites[0], id: 'i3', created_by: 'u1', status: 'pending_approval' }]],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
    const [row] = screen.getAllByTestId('invite') as [HTMLElement];
    expect(row.textContent).toContain('Waiting for approval');
    fireEvent.click(within(row).getByRole('button', { name: 'Approve' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/invites/{id}/approve', {
        params: { path: { id: 'i3' } },
      }),
    );
  });

  it('the creator does not approve his own invitation', async () => {
    setLanguage('en');
    await renderPage(UsersPage, [
      [sessionKey, { ...session, user: { id: 'u1', pseudonym: 'nyx', role: 'member' } }],
      [managedUsersKey, users],
      [invitesKey, [{ ...invites[0], id: 'i3', created_by: 'u1', status: 'pending_approval' }]],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
    const [row] = screen.getAllByTestId('invite') as [HTMLElement];
    expect(within(row).queryByRole('button', { name: 'Approve' })).toBeNull();
  });

  it('a moderator withdraws his own, not those of others', async () => {
    setLanguage('en');
    await render({ id: 'u1', pseudonym: 'nyx', role: 'member' });
    const [foreign, own] = rows();
    expect(within(foreign).queryByRole('button', { name: 'More actions' })).toBeNull();
    expect(await menuItem(own, 'Withdraw')).toBeTruthy();
  });
});

// An invitation bound to an account the server admin could not see shows
// only its username, picture, "invited" and the expiry until it accepts
// (ROLE-016, F-RC4-1, FB-20); he can withdraw it.
describe('invitation bound to an account (ROLE-016, FB-20)', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
  const expires = new Date(Date.now() + 7 * 86400_000).toISOString();
  const bound = {
    id: 'i7',
    created_by: 'a',
    role: 'moderator',
    created_at: now,
    expires_at: expires,
    status: 'claimed',
    zone_ids: ['z1'],
    claimed_by: 'u7',
    claimed_pseudonym: 'ghost',
  };

  it('shows username, picture, invited and expiry, nothing more', async () => {
    setLanguage('en');
    URL.createObjectURL = vi.fn(() => 'blob:ghost');
    URL.revokeObjectURL = vi.fn();
    const fetch = vi.fn(async () => new Response(new Blob(['x']), { status: 200 }));
    vi.stubGlobal('fetch', fetch);
    await renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, users],
      [invitesKey, [bound]],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
    const [row] = screen.getAllByTestId('invite') as [HTMLElement];
    expect(row.textContent).toContain('ghost');
    expect(row.textContent).toContain('invited');
    expect(row.textContent).toContain(`expires ${formatDateTime(expires, 'en')}`);
    expect(row.textContent).not.toContain('Invitation open');
    expect(row.textContent).not.toContain('never');
    expect(row.textContent).not.toContain('@');
    await waitFor(() => expect(row.querySelector('img')?.getAttribute('src')).toBe('blob:ghost'));
    expect(fetch).toHaveBeenCalledWith(
      expect.stringContaining('/users/u7/avatar'),
      expect.anything(),
    );
  });

  it('shows a declined one as declined, not as invited, and does not count it as open', async () => {
    setLanguage('en');
    await renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, users],
      [invitesKey, [{ ...bound, status: 'declined' }]],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
    const [row] = screen.getAllByTestId('invite') as [HTMLElement];
    expect(row.textContent).toContain('ghost');
    expect(row.textContent).toContain('declined');
    expect(row.textContent).not.toContain('invited');
    expect(row.textContent).not.toContain('expires');
    expect(screen.getByText(/invitations? open/).textContent).toContain('0 invitations open');
  });

  it('withdraws it after the question', async () => {
    setLanguage('en');
    const del = vi.spyOn(api, 'DELETE').mockResolvedValue({
      data: undefined,
      response: new Response(null, { status: 204 }),
    } as never);
    await renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, users],
      [invitesKey, [bound]],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
    const [row] = screen.getAllByTestId('invite') as [HTMLElement];
    await menuItem(row, 'Withdraw');
    expect(screen.getByRole('dialog').textContent).toContain('Withdraw the invitation?');
    expect(del).not.toHaveBeenCalled();
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Withdraw' }));
    await waitFor(() =>
      expect(del).toHaveBeenCalledWith('/invites/{id}', { params: { path: { id: 'i7' } } }),
    );
  });
});

// The description under the heading stays true for the role (O4): the
// moderator sees his supporters only.
describe('page description (O4)', () => {
  // A member is server admin somewhere or manages supporters (UI-026).
  const render = (
    role: string,
    ui: { server_admin?: boolean; supporters_allowed?: boolean } = {},
  ) =>
    renderPage(UsersPage, [
      [sessionKey, { ...session, user: { ...session.user, role }, ui: { ...session.ui, ...ui } }],
      [managedUsersKey, users],
      [invitesKey, []],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, []],
    ]);

  it('names moderators and supporters for an admin', async () => {
    setLanguage('en');
    await render('member', { server_admin: true });
    expect(screen.getByRole('heading', { level: 1, name: 'Users' })).toBeTruthy();
    expect(
      screen.getByText(
        'Users with rights on your servers, such as moderators and supporters, and your open invitations. Invite new users with an invitation link.',
      ),
    ).toBeTruthy();
  });

  it('names every lower role and all invitations for the RCON admin', async () => {
    setLanguage('en');
    await render('rcon_admin');
    expect(
      screen.getByText(
        'Every user below your role and all open invitations. Invite new users with an invitation link.',
      ),
    ).toBeTruthy();
  });

  it('names only supporters for a moderator', async () => {
    setLanguage('en');
    await render('member', { supporters_allowed: true });
    expect(
      screen.getByText(
        'Your supporters and your open invitations. Invite new supporters with an invitation link.',
      ),
    ).toBeTruthy();
  });
});

// First and last name stand apart in the panel and the search finds a
// user by either (FB-12, AUTH-009, D-239).
describe('first and last name (FB-12)', () => {
  afterEach(() => vi.unstubAllGlobals());
  const named = [{ ...users[0], first_name: 'Ada', last_name: 'Lovelace' }, users[1]];
  const render = async () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    setLanguage('en');
    await renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, named],
      [invitesKey, []],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, []],
    ]);
  };
  const search = (q: string) =>
    fireEvent.change(screen.getByRole('searchbox', { name: 'Search users' }), {
      target: { value: q },
    });

  it('shows first and last name apart in the panel', async () => {
    await render();
    fireEvent.click(screen.getByRole('button', { name: 'Edit nyx' }));
    const panel = screen.getByRole('complementary', { name: /nyx/ });
    const fact = (term: string) =>
      within(panel).getByText(term).closest('div')?.querySelector('dd')?.textContent;
    expect(fact('First name')).toBe('Ada');
    expect(fact('Last name')).toBe('Lovelace');
  });

  it('finds a user by first and by last name', async () => {
    await render();
    for (const q of ['ada', 'LOVELACE']) {
      search(q);
      expect(screen.getByRole('button', { name: 'Edit nyx' })).toBeTruthy();
      expect(screen.queryByRole('button', { name: 'Edit kiwi' })).toBeNull();
    }
    search('nobody');
    expect(screen.queryByRole('button', { name: 'Edit nyx' })).toBeNull();
  });
});

// Row actions after FB-24 (D-300, D-302): the name is plain text, the main
// action of a row is a button in the actions column, the rest sits in the
// menu "More actions"; destructive actions are danger.
describe('row actions (FB-24)', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });
  const earlier = new Date(Date.now() - 7200_000).toISOString();
  const render = (invites: unknown[] = []) => {
    vi.stubGlobal('matchMedia', () => ({
      matches: false,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    setLanguage('en');
    return renderPage(UsersPage, [
      [sessionKey, session],
      [managedUsersKey, users],
      [invitesKey, invites],
      [serversKey, []],
      [areasKey, []],
      [zoneAssignmentsKey, assignments],
    ]);
  };

  it('shows the name as text; the button Edit of the row opens the panel', async () => {
    await render();
    expect(screen.queryByRole('button', { name: 'nyx' })).toBeNull();
    const row = screen.getByRole('row', { name: /nyx/ });
    expect(within(row).getByText('nyx').closest('button')).toBeNull();
    const edit = within(row).getByRole('button', { name: 'Edit nyx' });
    expect(edit.textContent).toBe('Edit');
    expect(edit.closest('td')?.className).toContain('whitespace-nowrap');
    fireEvent.click(edit);
    expect(screen.getByRole('complementary', { name: /nyx/ })).toBeTruthy();
  });

  it('no button on the page looks like a link', async () => {
    const { container } = await render();
    fireEvent.click(screen.getByRole('button', { name: 'Edit nyx' }));
    for (const b of container.querySelectorAll('button')) {
      expect(b.className).not.toMatch(/underline|text-accent(\s|$)/);
    }
  });

  it('an invitation shows Approve as its button and Withdraw only in the menu, as danger', async () => {
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: {},
      response: new Response('{}', { status: 200 }),
    } as never);
    await render([
      {
        id: 'i3',
        created_by: 'u1',
        role: 'supporter',
        created_at: earlier,
        expires_at: later,
        status: 'pending_approval',
      },
    ]);
    const [row] = screen.getAllByTestId('invite') as [HTMLElement];
    expect(within(row).queryByRole('button', { name: 'Withdraw' })).toBeNull();
    const approve = within(row).getByRole('button', { name: 'Approve' });
    expect(approve.closest('td')?.className).toContain('whitespace-nowrap');
    fireEvent.keyDown(within(row).getByRole('button', { name: 'More actions' }), {
      key: 'Enter',
    });
    const items = await screen.findAllByRole('menuitem');
    expect(items.map((i) => i.textContent)).toEqual(['Withdraw']);
    expect(items[0]?.className).toContain('text-danger');
    fireEvent.keyDown(items[0] as HTMLElement, { key: 'Escape' });
    fireEvent.click(approve);
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/invites/{id}/approve', {
        params: { path: { id: 'i3' } },
      }),
    );
  });

  it('removing is a danger button, in the bar of the selection and in the panel', async () => {
    await render();
    fireEvent.click(screen.getByRole('checkbox', { name: /nyx/ }));
    const bar = screen.getByRole('toolbar');
    expect(within(bar).getByRole('button', { name: /^Remove/ }).className).toContain('bg-danger');
    fireEvent.click(screen.getByRole('button', { name: 'Edit nyx' }));
    const panel = screen.getByRole('complementary', { name: /nyx/ });
    expect(within(panel).getByRole('button', { name: /^Remove/ }).className).toContain('bg-danger');
  });
});
