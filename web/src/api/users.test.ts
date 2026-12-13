// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api, ApiError } from './client';
import { patchUser } from './users';

describe('patchUser (ROLE-019)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('sends the version read before as If-Match', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue({
      data: { id: 'u1', version: '4' },
      response: new Response(null, { status: 200 }),
    } as never);
    const u = await patchUser('u1', '3', { disabled: true });
    expect(u.version).toBe('4');
    expect(patch).toHaveBeenCalledWith('/users/{id}', {
      params: { path: { id: 'u1' }, header: { 'If-Match': '3' } },
      body: { disabled: true },
    });
  });

  it('goes without the header when no version is known', async () => {
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue({
      data: { id: 'u1' },
      response: new Response(null, { status: 200 }),
    } as never);
    await patchUser('u1', undefined, { disabled: false });
    expect(patch).toHaveBeenCalledWith('/users/{id}', {
      params: { path: { id: 'u1' } },
      body: { disabled: false },
    });
  });

  it('reports a stale version as conflict and overwrites nothing (409)', async () => {
    vi.spyOn(api, 'PATCH').mockResolvedValue({
      error: { title: 'Conflict', status: 409, reason: 'conflict' },
      response: new Response(null, { status: 409 }),
    } as never);
    await expect(patchUser('u1', '2', { disabled: true })).rejects.toMatchObject({ status: 409 });
    await expect(patchUser('u1', '2', { disabled: true })).rejects.toBeInstanceOf(ApiError);
  });
});
