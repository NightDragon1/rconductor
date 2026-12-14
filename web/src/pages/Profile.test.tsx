// SPDX-FileCopyrightText: 2026 NightDragon · ShadowGhost.NET
// SPDX-License-Identifier: AGPL-3.0-or-later
import { fireEvent, screen, waitFor, within } from '@testing-library/react';
import { afterEach, describe, expect, it, vi } from 'vitest';
import { api } from '@/api/client';
import { meKey } from '@/api/me';
import { renderPage, setLanguage } from '@/test/render';
import { ProfilePage } from './Profile';

const base = {
  id: 'u1',
  pseudonym: 'kiwi',
  role: 'member',
  contacts: {},
  has_avatar: false,
  disabled: false,
  is_emergency: false,
  supporters_allowed: false,
  created_at: '2027-01-01T10:00:00Z',
  totp_enabled: false,
  email_set: true,
  email: 'old@example.org',
};
const sf = { enabled: false, required: false, email: 'old@example.org' };
const data = (me: object): [readonly unknown[], unknown][] => [
  [meKey, { ...base, ...me }],
  [['me', 'second-factor'], sf],
];
const reply = (status: number, error?: object) =>
  ({
    data: status < 300 ? base : undefined,
    error,
    response: new Response(null, { status }),
  }) as never;

function form() {
  return screen.getByRole('form', { name: 'Account details' });
}

describe('account details (FB-4, FB-5, FB-7, FB-9; D-212, D-213)', () => {
  afterEach(() => vi.restoreAllMocks());

  it('saves together without a password when the address stays', async () => {
    setLanguage('en');
    const patch = vi.spyOn(api, 'PATCH').mockResolvedValue(reply(200));
    await renderPage(ProfilePage, data({ pseudonym_change_interval: 14 * 86400 }));
    expect(
      screen.getByText(
        'Others see your username and picture. Your real name, email and contacts only those who manage you.',
      ),
    ).toBeTruthy();
    fireEvent.change(within(form()).getByLabelText('Real name (optional)'), {
      target: { value: 'Kim' },
    });
    fireEvent.change(within(form()).getByLabelText('Username'), { target: { value: 'kiwi2' } });
    expect(screen.getByText('2 unsaved changes')).toBeTruthy();
    // The date comes before the first change, too (D-214).
    expect(screen.getByText(/^Was kiwi\. After saving you can change it again on \S/)).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    await waitFor(() => expect(patch).toHaveBeenCalled());
    expect(patch.mock.calls[0]?.[1]).toEqual({ body: { pseudonym: 'kiwi2', first_name: 'Kim' } });
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(await screen.findByText('Changes saved.')).toBeTruthy();
  });

  it('asks for the password for a new address and names a wrong one', async () => {
    setLanguage('en');
    const patch = vi
      .spyOn(api, 'PATCH')
      .mockResolvedValueOnce(reply(422, { reason: 'password_wrong' }))
      .mockResolvedValueOnce(reply(422, { reason: 'code_used' }));
    await renderPage(ProfilePage, data({ totp_enabled: true }));
    fireEvent.change(within(form()).getByLabelText('Email address'), {
      target: { value: 'new@example.org' },
    });
    fireEvent.change(within(form()).getByLabelText('Real name (optional)'), {
      target: { value: 'Kim' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog', { name: 'Confirm with your password' });
    expect(patch).not.toHaveBeenCalled();
    expect(within(dialog).getByText('New email address')).toBeTruthy();
    expect(
      within(dialog).getByText('Your other changes are saved together with these.'),
    ).toBeTruthy();
    fireEvent.change(within(dialog).getByLabelText('Password'), { target: { value: 'pw' } });
    fireEvent.change(within(dialog).getByLabelText('Code from your authenticator app'), {
      target: { value: '123456' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply changes' }));
    expect((await within(dialog).findByRole('alert')).textContent).toBe('Password wrong.');
    expect(patch.mock.calls[0]?.[1]).toEqual({
      body: { first_name: 'Kim', email: 'new@example.org', password: 'pw', code: '123456' },
    });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply changes' }));
    await waitFor(() =>
      expect(within(dialog).getByRole('alert').textContent).toBe(
        'This code was used already. Wait for the next one.',
      ),
    );
  });

  it('shows a pending address with resend and cancel', async () => {
    setLanguage('en');
    const post = vi.spyOn(api, 'POST').mockResolvedValue(reply(202));
    const del = vi.spyOn(api, 'DELETE').mockResolvedValue(reply(204));
    await renderPage(
      ProfilePage,
      data({ pending_email: 'new@example.org', pending_expires_at: '2027-01-05T10:00:00Z' }),
    );
    const box = screen.getByRole('region', { name: 'Pending confirmation' });
    expect(
      within(box).getByText(
        /^We sent a link to new@example\.org\. Until you confirm it, old@example\.org stays in use\. The link is valid until .+\.$/,
      ),
    ).toBeTruthy();
    fireEvent.click(within(box).getByRole('button', { name: 'Resend link' }));
    await waitFor(() => expect(post).toHaveBeenCalledWith('/me/email/resend'));
    fireEvent.click(within(box).getByRole('button', { name: 'Cancel change' }));
    await waitFor(() => expect(del).toHaveBeenCalledWith('/me/email/pending'));
  });

  it('locks the username within the interval', async () => {
    setLanguage('en');
    await renderPage(
      ProfilePage,
      data({
        pseudonym_changed_at: '2027-01-01T10:00:00Z',
        pseudonym_change_after: '2027-01-15T10:00:00Z',
      }),
    );
    expect((within(form()).getByLabelText('Username') as HTMLInputElement).disabled).toBe(true);
    expect(screen.getByText(/^Changed on .+\. You can change it again on .+\.$/)).toBeTruthy();
  });

  it('discards all changes', async () => {
    setLanguage('en');
    await renderPage(ProfilePage, data({}));
    fireEvent.change(within(form()).getByLabelText('Real name (optional)'), {
      target: { value: 'Kim' },
    });
    expect(screen.getByText('1 unsaved change')).toBeTruthy();
    fireEvent.click(screen.getByRole('button', { name: 'Discard' }));
    expect(screen.queryByText('1 unsaved change')).toBeNull();
    expect((within(form()).getByLabelText('Real name (optional)') as HTMLInputElement).value).toBe(
      '',
    );
  });

  // FB-8: a mail that fails is told as such, never as a wrong password.
  it('tells a failed mail, not a wrong password', async () => {
    setLanguage('en');
    vi.spyOn(api, 'PATCH').mockResolvedValue(reply(503, { reason: 'busy' }));
    await renderPage(ProfilePage, data({}));
    fireEvent.change(within(form()).getByLabelText('Email address'), {
      target: { value: 'new@example.org' },
    });
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }));
    const dialog = await screen.findByRole('dialog');
    fireEvent.change(within(dialog).getByLabelText('Password'), { target: { value: 'pw' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Apply changes' }));
    expect((await screen.findByRole('alert')).textContent).toBe(
      'Your other changes are saved. The mail to new@example.org could not be sent, so the address did not change. Try again later.',
    );
    expect(screen.queryByText('Password wrong.')).toBeNull();
  });
});
