// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { QueryClient } from '@tanstack/react-query';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { sessionKey } from '@/api/session';
import i18n, { initI18n } from '@/i18n';
import { followSession } from '@/i18n/session';

// The browser asks for Polish; its file and the German one are there.
vi.mock('@/i18n', async (original) => ({
  ...(await original<typeof import('@/i18n')>()),
  browserLanguage: () => 'pl',
}));

const session = (user: object, more: object = {}) => ({
  user: { id: 'u1', pseudonym: 'kiwi', role: 'member', ...user },
  must_change_password: false,
  totp_setup_required: false,
  ...more,
});

// NFR-007: the interface follows the language of the signed-in user.
describe('followSession', () => {
  let qc: QueryClient;
  let stop: () => void;
  let patch: ReturnType<typeof vi.spyOn>;
  const answer = (status: number) =>
    vi.spyOn(api, 'PATCH').mockResolvedValue({ response: new Response(null, { status }) } as never);
  const language = (lng: string) => vi.waitFor(() => expect(i18n.language).toBe(lng));

  beforeEach(() => {
    initI18n('en');
    for (const l of ['de', 'pl']) i18n.addResourceBundle(l, 'translation', {});
    patch = answer(200);
    qc = new QueryClient();
    stop = followSession(qc);
  });
  afterEach(() => {
    stop();
    vi.restoreAllMocks();
  });

  it('takes the language of the user and that of the browser after the sign-out', async () => {
    qc.setQueryData(sessionKey, session({ language: 'de' }));
    await language('de');
    expect(patch).not.toHaveBeenCalled();
    qc.clear();
    await language('pl');
  });

  it('stores the language of the browser once for a user without one', async () => {
    qc.setQueryData(sessionKey, session({}));
    await language('pl');
    expect(patch).toHaveBeenCalledExactlyOnceWith('/me', { body: { language: 'pl' } });
    expect(qc.getQueryData<{ user: { language?: string } }>(sessionKey)?.user.language).toBe('pl');
  });

  it('does not ask again after a refusal', async () => {
    patch.mockRestore();
    patch = answer(500);
    qc.setQueryData(sessionKey, session({}));
    await vi.waitFor(() => expect(patch).toHaveBeenCalled());
    qc.setQueryData(sessionKey, session({ pseudonym: 'other' }));
    expect(patch).toHaveBeenCalledTimes(1);
  });

  it('waits while a password change or the second factor is due', async () => {
    qc.setQueryData(sessionKey, session({}, { must_change_password: true }));
    qc.setQueryData(sessionKey, session({}, { totp_setup_required: true }));
    expect(patch).not.toHaveBeenCalled();
    qc.setQueryData(sessionKey, session({}));
    await vi.waitFor(() => expect(patch).toHaveBeenCalledTimes(1));
  });
});
