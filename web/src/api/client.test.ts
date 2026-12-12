// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { afterEach, expect, test, vi } from 'vitest';

afterEach(() => {
  vi.unstubAllGlobals();
});

// SEC-014, D-138: every request of the panel's own client carries the header.
test('every API request sends X-RCD-Request: 1', async () => {
  const seen: string[] = [];
  vi.stubGlobal(
    'fetch',
    vi.fn((req: Request) => {
      seen.push(req.headers.get('X-RCD-Request') ?? '');
      return Promise.resolve(
        new Response('{}', { status: 200, headers: { 'Content-Type': 'application/json' } }),
      );
    }),
  );
  vi.resetModules();
  const { api } = await import('./client');
  await api.GET('/me');
  await api.PATCH('/me', { body: {} });
  expect(seen).toEqual(['1', '1']);
});
