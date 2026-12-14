// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { renderPage, setLanguage, unmarked } from '@/test/render';
import { ConfirmEmailPage } from './ConfirmEmail';

const c = { email: 'new@example.org', pseudonym: 'kiwi', expires_at: '2027-01-04T11:00:00Z' };
const answer = (status: number, data?: unknown, error?: unknown) =>
  ({
    data: status < 300 ? data : undefined,
    error: status < 300 ? undefined : error,
    response: new Response(null, { status }),
  }) as never;

describe('the public confirmation of an address (FB-3, D-211)', () => {
  afterEach(() => {
    vi.restoreAllMocks();
    window.location.hash = '';
  });

  it('shows the address; only the button confirms; the token leaves the address bar', async () => {
    setLanguage('en');
    window.location.hash = '#tok-123';
    const post = vi.spyOn(api, 'POST').mockResolvedValue(answer(200, c));
    await renderPage(ConfirmEmailPage);
    expect(await screen.findByText('Confirm your email address')).toBeTruthy();
    expect(screen.getByText('new@example.org')).toBeTruthy();
    expect(
      screen.getByText(/^For the RCONductor account of kiwi\. The link is valid until /),
    ).toBeTruthy();
    expect(screen.getByText('Not you? Ignore this page; nothing changes.')).toBeTruthy();
    expect(window.location.hash).toBe('');
    expect(post.mock.calls.map((x) => x[0])).toEqual(['/email-confirmations/lookup']);
    expect(post.mock.calls[0]?.[1]).toEqual({ body: { token: 'tok-123' } });
    fireEvent.click(
      screen.getByRole('button', { name: 'I confirm this email address is correct' }),
    );
    expect(await screen.findByText('Email address confirmed')).toBeTruthy();
    expect(
      screen.getByText(
        'new@example.org is now the address of your account. Notifications and recovery links go there.',
      ),
    ).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Go to RCONductor' })).toBeTruthy();
    expect(post.mock.calls.map((x) => x[0])).toEqual([
      '/email-confirmations/lookup',
      '/email-confirmations/confirm',
    ]);
  });

  it('tells an expired link with its date, an unknown one without', async () => {
    setLanguage('en');
    window.location.hash = '#old';
    vi.spyOn(api, 'POST').mockResolvedValue(
      answer(410, undefined, { expired_at: '2027-01-04T11:00:00Z' }),
    );
    await renderPage(ConfirmEmailPage);
    expect(await screen.findByText("This link can't be used anymore")).toBeTruthy();
    expect(
      screen.getByText(/^It expired on .+, was used already, or a newer link replaced it\.$/),
    ).toBeTruthy();
    expect(screen.getByRole('link', { name: 'Sign in' })).toBeTruthy();
  });

  it('without a token asks nothing', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST');
    await renderPage(ConfirmEmailPage);
    expect(
      await screen.findByText('It expired, was used already, or a newer link replaced it.'),
    ).toBeTruthy();
    expect(post).not.toHaveBeenCalled();
  });

  it('names the wait when the limit is reached', async () => {
    setLanguage('en');
    window.location.hash = '#t';
    vi.spyOn(api, 'POST').mockResolvedValue({
      data: undefined,
      error: { reason: 'rate_limited' },
      response: new Response(null, { status: 429, headers: { 'Retry-After': '120' } }),
    } as never);
    await renderPage(ConfirmEmailPage);
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Too many attempts. Try again in 2 minutes.',
    );
  });

  it('has no text outside the language files', async () => {
    setLanguage('xx');
    window.location.hash = '#t';
    vi.spyOn(api, 'POST').mockResolvedValue(answer(200, c));
    const { container } = await renderPage(ConfirmEmailPage);
    await screen.findByRole('button');
    expect(unmarked(container).filter((s) => !s.includes('example.org') && s !== 'kiwi')).toEqual(
      [],
    );
  });
});
