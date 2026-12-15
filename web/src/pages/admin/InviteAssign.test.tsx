// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { sessionKey } from '@/api/session';
import { managedUsersKey } from '@/api/users';
import { areasKey, zoneAssignmentsKey, zonesKey } from '@/api/zones';
import { searchDelay } from '@/components/UserCombobox';
import { renderPage, setLanguage } from '@/test/render';
import { InviteAssignDialog } from './InviteAssign';

describe('invite or assign (UI-028, ROLE-015)', () => {
  afterEach(() => vi.restoreAllMocks());
  const zones = [
    {
      id: 'z1',
      area_key: 'a',
      name: 'PvP',
      is_unassigned: false,
      say_prefix: '',
      version: '1',
      server_ids: [],
    },
    {
      id: 'z2',
      area_key: 'b',
      name: 'Build',
      is_unassigned: false,
      say_prefix: '',
      version: '1',
      server_ids: [],
    },
  ];
  const dialogData: [readonly unknown[], unknown][] = [
    [sessionKey, null],
    [zonesKey, zones],
    [
      areasKey,
      [
        { key: 'a', admins: [{ id: 'a', pseudonym: 'anna' }], server_ids: [] },
        { key: 'b', admins: [{ id: 'b', pseudonym: 'ben' }], server_ids: [] },
      ],
    ],
    [managedUsersKey, []],
    [
      ['command-lists', 'area', 'a'],
      [{ id: 'l1', name: 'PvP mod', owner_id: 'a', version: '1', entries: [] }],
    ],
  ];

  it('creates a link for zones of one area only', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue({
      data: { url: 'https://panel/invite#t', token: 't', invite: {} },
      response: new Response(null, { status: 201 }),
    } as never);
    await renderPage(
      () => <InviteAssignDialog open rconAdmin={false} zoneID="z1" onClose={() => undefined} />,
      dialogData,
    );
    const dialog = screen.getByRole('dialog', { name: 'Invite or assign' });
    // The zone of the other area cannot be added (ROLE-015).
    expect(within(dialog).getByRole('checkbox', { name: 'Build' })).toHaveProperty(
      'disabled',
      true,
    );
    fireEvent.change(within(dialog).getByRole('combobox', { name: 'Command list' }), {
      target: { value: 'l1' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Create link' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/invites', {
        body: {
          role: 'moderator',
          zone_ids: ['z1'],
          command_list_id: 'l1',
          may_manage_supporters: false,
        },
      }),
    );
    expect(await within(dialog).findByText('https://panel/invite#t')).toBeTruthy();
  });

  // Required fields carry a red * and aria-required; the form explains
  // the * once (FB-14).
  it('marks the required fields', async () => {
    setLanguage('en');
    await renderPage(
      () => <InviteAssignDialog open rconAdmin={false} userID="u1" onClose={() => undefined} />,
      dialogData,
    );
    const dialog = screen.getByRole('dialog', { name: 'Invite or assign' });
    for (const name of ['User', 'Role', 'Command list']) {
      const field = within(dialog).getByRole('combobox', { name });
      expect(field.getAttribute('aria-required')).toBe('true');
      const star = within(field.parentElement as HTMLElement).getByText('*');
      expect(star.className).toContain('text-danger');
    }
    expect(dialog.textContent).toContain('*required');
  });

  // A user given first: the zones where he already is are grey and
  // named (ROLE-014 Rev 3); the information comes from /assignments.
  it('greys out the zones where the chosen user already is', async () => {
    setLanguage('en');
    await renderPage(
      () => <InviteAssignDialog open rconAdmin={false} userID="u1" onClose={() => undefined} />,
      [
        ...dialogData,
        [managedUsersKey, [{ id: 'u1', pseudonym: 'mia', has_avatar: false }]],
        [[...zoneAssignmentsKey, 'user', 'u1'], [{ id: 'as1', user_id: 'u1', zone_id: 'z1' }]],
      ],
    );
    const dialog = screen.getByRole('dialog', { name: 'Invite or assign' });
    expect(within(dialog).getByRole('combobox', { name: 'User' })).toHaveProperty('value', 'mia');
    expect(within(dialog).getByRole('checkbox', { name: /PvP/ })).toHaveProperty('disabled', true);
    expect(within(dialog).getByText('already assigned')).toBeTruthy();
    expect(within(dialog).getByRole('checkbox', { name: 'Build' })).toHaveProperty(
      'disabled',
      false,
    );
  });

  // The two reasons of a 409 read as such (ROLE-014 Rev 3).
  for (const [reason, text] of [
    ['server_admin_of_area', 'The user is server admin of this area'],
    ['already_assigned', 'The user already has an assignment in one of these zones.'],
  ] as const) {
    it(`shows the 409 ${reason}`, async () => {
      setLanguage('en');
      vi.useFakeTimers({ shouldAdvanceTime: true });
      vi.spyOn(api, 'GET').mockResolvedValue({
        data: { items: [{ id: 'u9', pseudonym: 'sam', has_avatar: false }] },
        response: new Response(null, { status: 200 }),
      } as never);
      const post = vi.spyOn(api, 'POST').mockResolvedValue({
        error: { title: 'Conflict', status: 409, reason },
        response: new Response(null, { status: 409 }),
      } as never);
      await renderPage(
        () => <InviteAssignDialog open rconAdmin={false} zoneID="z1" onClose={() => undefined} />,
        dialogData,
      );
      const dialog = screen.getByRole('dialog', { name: 'Invite or assign' });
      fireEvent.click(within(dialog).getByRole('tab', { name: 'Existing user' }));
      const box = within(dialog).getByRole('combobox', { name: 'User' });
      fireEvent.change(box, { target: { value: 'sa' } });
      await act(async () => {
        await vi.advanceTimersByTimeAsync(searchDelay);
      });
      fireEvent.mouseDown(await within(dialog).findByRole('option', { name: 'sam' }));
      fireEvent.change(within(dialog).getByRole('combobox', { name: 'Command list' }), {
        target: { value: 'l1' },
      });
      fireEvent.click(within(dialog).getByRole('button', { name: 'Assign' }));
      expect((await within(dialog).findByRole('alert')).textContent).toContain(text);
      expect(post).toHaveBeenCalledWith('/assignments', {
        body: {
          user_id: 'u9',
          zone_id: 'z1',
          role: 'moderator',
          command_list_id: 'l1',
          may_manage_supporters: false,
        },
      });
      vi.useRealTimers();
    });
  }

  // An existing user gets no account role: the RCON admin's default
  // "Account without role" of the link turns into moderator.
  it('switches the RCON admin to a zone role for an existing user', async () => {
    setLanguage('en');
    await renderPage(
      () => <InviteAssignDialog open rconAdmin onClose={() => undefined} />,
      dialogData,
    );
    const dialog = screen.getByRole('dialog', { name: 'Invite or assign' });
    fireEvent.click(within(dialog).getByRole('tab', { name: 'Existing user' }));
    expect(within(dialog).getByRole('combobox', { name: 'Role' })).toHaveProperty(
      'value',
      'moderator',
    );
    expect(within(dialog).getByRole('checkbox', { name: 'PvP' })).toBeTruthy();
  });
});
