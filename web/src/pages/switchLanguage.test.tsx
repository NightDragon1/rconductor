// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { act, fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import i18n from '@/i18n';
import { formatDuration, parseDuration } from '@/lib/duration';
import { renderPage, setLanguage } from '@/test/render';
import { LoginPage } from './Login';

afterEach(async () => {
  vi.restoreAllMocks();
  await act(() => i18n.changeLanguage('en'));
});

// NFR-007: a change of the language also changes what is on the page
// already, without a reload.
describe('a change of the language at run time', () => {
  it('translates a message shown before', async () => {
    setLanguage('en');
    vi.spyOn(api, 'POST').mockResolvedValue({
      error: { reason: 'unauthenticated' },
      response: new Response(null, { status: 401 }),
    } as never);
    await renderPage(LoginPage);
    fireEvent.change(screen.getByLabelText('Username*'), { target: { value: 'kiwi' } });
    fireEvent.change(screen.getByLabelText('Password*'), { target: { value: 'wrong wrong' } });
    fireEvent.submit(screen.getByRole('button', { name: 'Sign in' }));
    expect((await screen.findByRole('alert')).textContent).toBe('Username or password is wrong.');
    await act(() => i18n.changeLanguage('xx'));
    expect(screen.getByRole('alert').textContent).toBe('⟦Username or password is wrong.⟧');
  });

  it('shows and reads durations with the units of the language', async () => {
    setLanguage('en');
    i18n.addResourceBundle('de', 'translation', { time: { hours: '{{count}} Std.' } });
    await i18n.changeLanguage('de');
    expect(formatDuration('72h0m0s')).toBe('72 Std.');
    expect(formatDuration('15m0s')).toBe('15 min');
    expect(parseDuration('72 Std.')).toBe('72h');
    expect(parseDuration('72 std')).toBe('72h');
    expect(parseDuration('72 h')).toBe('72h');
    expect(parseDuration('5 days')).toBeNull();
  });
});
