// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { zoneAssignmentsKey, zonesKey } from '@/api/zones';
import { renderPage, setLanguage } from '@/test/render';
import { UnassignedUsers, unassignedKey } from './UnassignedUsers';
import { UserZones } from './UserZones';

const now = new Date().toISOString();
const user = {
  id: 'u1',
  pseudonym: 'flo',
  role: 'member' as const,
  contacts: {},
  has_avatar: false,
  disabled: false,
  is_emergency: false,
  supporters_allowed: false,
  created_at: now,
  totp_enabled: false,
  email_set: false,
  version: '1',
};
const assignment = {
  id: 'as1',
  user_id: 'u1',
  zone_id: 'z1',
  zone_name: 'Survival',
  area_key: 'a',
  role: 'moderator',
  command_list_id: 'l1',
  may_manage_supporters: false,
  status: 'pending_approval',
  assigned_by: 'a',
  created_at: now,
  version: '5',
};
const data: [readonly unknown[], unknown][] = [
  [[...zoneAssignmentsKey, 'user', 'u1'], [assignment]],
  [zonesKey, []],
  [
    ['command-lists', 'area', 'a'],
    [{ id: 'l1', name: 'Survival mod', owner_id: 'a', version: '1', entries: [] }],
  ],
];
const ok = () => ({ data: {}, response: new Response(null, { status: 200 }) });

describe('assignments of a user in the side panel (UI-028, ROLE-019)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('changes with the version read before and removes', async () => {
    setLanguage('en');
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(ok() as never);
    const del = vi.spyOn(api, 'DELETE').mockResolvedValue(ok() as never);
    const post = vi.spyOn(api, 'POST').mockResolvedValue(ok() as never);
    await renderPage(() => <UserZones user={user} rconAdmin={false} />, data);
    expect(screen.getByText('Moderator · zone Survival')).toBeTruthy();
    fireEvent.click(screen.getByRole('checkbox', { name: 'May manage supporters' }));
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith('/assignments/{id}', {
        params: { path: { id: 'as1' }, header: { 'If-Match': '5' } },
        body: { may_manage_supporters: true },
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Approve' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/assignments/{id}/approve', {
        params: { path: { id: 'as1' } },
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Remove' }));
    await waitFor(() =>
      expect(del).toHaveBeenCalledWith('/assignments/{id}', { params: { path: { id: 'as1' } } }),
    );
  });

  it('offers the same changes on a phone (UI-012)', async () => {
    vi.stubGlobal('matchMedia', () => ({
      matches: true,
      addEventListener: () => undefined,
      removeEventListener: () => undefined,
    }));
    setLanguage('en');
    await renderPage(() => <UserZones user={user} rconAdmin={false} />, data);
    vi.unstubAllGlobals();
    expect(screen.getByRole('button', { name: 'Remove' })).toHaveProperty('disabled', false);
    expect(screen.getByRole('checkbox', { name: 'May manage supporters' })).toHaveProperty(
      'disabled',
      false,
    );
  });
});

describe('unassigned users (D-125, ROLE-017)', () => {
  it('lists them with Assign, and hides an empty list', async () => {
    setLanguage('en');
    await renderPage(
      () => <UnassignedUsers rconAdmin={false} />,
      [[unassignedKey, [{ ...user, deletion_at: '2027-03-05T10:00:00Z' }]]],
    );
    expect(screen.getByRole('region', { name: 'Unassigned' }).textContent).toContain('flo');
    expect(screen.getByRole('button', { name: 'Assign' })).toBeTruthy();
  });

  it('is absent without anyone', async () => {
    setLanguage('en');
    await renderPage(() => <UnassignedUsers rconAdmin={false} />, [[unassignedKey, []]]);
    expect(screen.queryByRole('region', { name: 'Unassigned' })).toBeNull();
  });
});
