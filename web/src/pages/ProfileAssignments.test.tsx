// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { meKey } from '@/api/me';
import { serversKey } from '@/api/servers';
import { ownAssignmentsKey } from '@/api/zones';
import { DeletionBanner } from '@/components/DeletionBanner';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { ProfileAssignmentsPage } from './ProfileAssignments';

const now = new Date().toISOString();
const own = {
  admin_areas: [{ id: 'area:a', area_key: 'a', server_ids: ['s1'] }],
  assignments: [
    {
      id: 'as1',
      user_id: 'me',
      zone_id: 'z1',
      zone_name: 'PvP',
      role: 'moderator',
      command_list_id: 'l1',
      may_manage_supporters: false,
      status: 'active',
      assigned_by: 'a',
      created_at: now,
      version: '1',
    },
  ],
  invites: [
    {
      id: 'i1',
      created_by: 'a',
      role: 'supporter',
      created_at: now,
      expires_at: now,
      status: 'claimed',
      zone_ids: ['z2'],
    },
  ],
};
const data: [readonly unknown[], unknown][] = [
  [ownAssignmentsKey, own],
  [serversKey, [{ id: 's1', name: 'survival-1' }]],
];
const ok = () => ({ data: undefined, response: new Response(null, { status: 204 }) });

describe('my assignments (UI-027, D-126)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('leaves a zone only after the confirmation', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue(ok() as never);
    await renderPage(ProfileAssignmentsPage, data);
    expect(screen.getByText('Invitation open')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Leave zone PvP' }));
    const dialog = await screen.findByRole('dialog', { name: 'Leave zone PvP?' });
    expect(post).not.toHaveBeenCalled();
    fireEvent.click(within(dialog).getByRole('button', { name: 'Leave' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/me/assignments/{id}/leave', {
        params: { path: { id: 'as1' } },
      }),
    );
  });

  it('leaves the server admin role of an area and answers an invitation', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue(ok() as never);
    await renderPage(ProfileAssignmentsPage, data);
    fireEvent.click(screen.getByRole('button', { name: 'Leave server admin role on survival-1' }));
    fireEvent.click(
      within(await screen.findByRole('dialog')).getByRole('button', { name: 'Leave' }),
    );
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/me/assignments/{id}/leave', {
        params: { path: { id: 'area:a' } },
      }),
    );
    fireEvent.click(screen.getByRole('button', { name: 'Decline invitation' }));
    await waitFor(() =>
      expect(post).toHaveBeenCalledWith('/me/invites/{id}/decline', {
        params: { path: { id: 'i1' } },
      }),
    );
  });

  it('shows an error of the panel, such as a foreign ID (404)', async () => {
    setLanguage('en');
    vi.spyOn(api, 'POST').mockResolvedValue({
      error: { title: 'Not Found', status: 404, reason: 'not_found' },
      response: new Response(null, { status: 404 }),
    } as never);
    await renderPage(ProfileAssignmentsPage, data);
    fireEvent.click(screen.getByRole('button', { name: 'Accept invitation' }));
    expect(await screen.findByRole('alert')).toBeTruthy();
  });

  it('F172 a server admin switches the approval of supporters (ROLE-014, ROLE-015)', async () => {
    setLanguage('en');
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(ok() as never);
    await renderPage(ProfileAssignmentsPage, [...data, [meKey, { id: 'me' }]]);
    const box = screen.getByRole('checkbox', {
      name: /Supporters added by moderators wait for my approval/,
    });
    expect((box as HTMLInputElement).checked).toBe(false);
    fireEvent.click(box);
    await waitFor(() =>
      expect(patch).toHaveBeenCalledWith('/me', { body: { approve_supporter_invites: true } }),
    );
  });

  it('offers the approval switch only to a server admin', async () => {
    setLanguage('en');
    await renderPage(ProfileAssignmentsPage, [
      [ownAssignmentsKey, { ...own, admin_areas: [] }],
      [serversKey, [{ id: 's1', name: 'survival-1' }]],
      [meKey, { id: 'me', approve_supporter_invites: true }],
    ]);
    expect(screen.queryByRole('checkbox')).toBeNull();
  });

  it('says so without any assignment', async () => {
    setLanguage('en');
    await renderPage(ProfileAssignmentsPage, [
      [ownAssignmentsKey, { admin_areas: [], assignments: [], invites: [] }],
    ]);
    expect(screen.getByText('You have no assignments.')).toBeTruthy();
  });

  it('has no text outside the language files (NFR-007)', async () => {
    setLanguage('xx');
    const { container } = await renderPage(ProfileAssignmentsPage, data);
    expect(unmarked(container).filter((s) => !/^(survival-1|–)$/.test(s))).toEqual([]);
    setLanguage('en');
  });
});

describe('countdown banner (ROLE-017, D-124)', () => {
  it('shows the deletion date only when the panel names one', async () => {
    setLanguage('en');
    const at = '2027-03-05T10:00:00Z';
    await renderPage(DeletionBanner, [[meKey, { deletion_at: at }]]);
    expect(screen.getByRole('alert').textContent).toContain(
      new Date(at).toLocaleDateString('en', { dateStyle: 'medium' }),
    );
  });

  it('is absent without a date', async () => {
    setLanguage('en');
    await renderPage(DeletionBanner, [[meKey, { id: 'x' }]]);
    expect(screen.queryByRole('alert')).toBeNull();
  });
});
